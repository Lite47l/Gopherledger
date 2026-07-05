package store

import (
	"errors"
	"gopherledger/internal/domain"
	"gopherledger/internal/service"
	"sort"
	"sync"
	"time"
)

// Store хранит все данные приложения в памяти.
type Store struct {
	// users хранит пользователей по их ID
	users map[int64]*domain.User

	// usersByLogin хранит пользователей по логину - для быстрого поиска при авторизации
	usersByLogin map[string]*domain.User

	// orders хранит заказы по номеру заказа
	orders map[string]*domain.Order

	// balances хранит текущий баланс каждого пользователя по его ID
	balances map[int64]*domain.Balance

	// withdrawals хранит историю списаний для каждого пользователя по его ID
	withdrawals map[int64][]*domain.Withdrawal

	// nextID используется для генерации уникальных числовых ID
	nextID int64

	usMu     sync.RWMutex
	ordMu    sync.RWMutex
	finMutex sync.RWMutex
}

// New создаёт и возвращает новое пустое хранилище.
func New() *Store {
	return &Store{
		users:        make(map[int64]*domain.User),
		usersByLogin: make(map[string]*domain.User),
		orders:       make(map[string]*domain.Order),
		balances:     make(map[int64]*domain.Balance),
		withdrawals:  make(map[int64][]*domain.Withdrawal),
	}
}

// CreateUser добавляет нового пользователя.
// Возвращает domain.ErrUserExists если логин уже занят.
func (s *Store) CreateUser(login, passwordHash string) (*domain.User, error) {
	s.usMu.Lock()
	defer s.usMu.Unlock()

	if _, exists := s.usersByLogin[login]; exists {
		return nil, domain.ErrUserExists
	}

	user := &domain.User{
		ID:           s.nextID,
		Login:        login,
		PasswordHash: passwordHash,
	}
	s.nextID++

	s.users[user.ID] = user
	s.usersByLogin[login] = user

	s.balances[user.ID] = &domain.Balance{
		Current:   0,
		Withdrawn: 0,
	}

	return user, nil
}

// GetUserByLogin возвращает пользователя по логину.
// Возвращает domain.ErrUserNotFound если пользователь не найден.
func (s *Store) GetUserByLogin(login string) (*domain.User, error) {
	s.usMu.RLock()
	defer s.usMu.RUnlock()

	user, exists := s.usersByLogin[login]
	if !exists {
		return nil, domain.ErrUserNotFound
	}
	return user, nil
}

// CreateOrder добавляет новый заказ для пользователя.
// Возвращает domain.ErrOrderOwnedByUser если этот пользователь уже загружал этот номер.
// Возвращает domain.ErrOrderExists если номер принадлежит другому пользователю.
func (s *Store) CreateOrder(userID int64, number string) (*domain.Order, error) {
	s.ordMu.Lock()
	defer s.ordMu.Unlock()

	order, exists := s.orders[number]
	if exists {
		if order.UserID == userID {
			return order, domain.ErrOrderOwnedByUser
		}

		return nil, domain.ErrOrderExists
	}

	newOrder := &domain.Order{
		UserID:     userID,
		Number:     number,
		Status:     domain.OrderStatusNew,
		Accrual:    0,
		UploadedAt: time.Now(),
	}

	s.orders[number] = newOrder
	return newOrder, nil
}

// GetUserOrders возвращает все заказы пользователя, сначала новые.
func (s *Store) GetUserOrders(userID int64) ([]domain.Order, error) {
	s.ordMu.RLock()
	defer s.ordMu.RUnlock()

	var result []domain.Order
	for _, order := range s.orders {
		if order.UserID == userID {
			result = append(result, *order)
		}
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].UploadedAt.After(result[j].UploadedAt)
	})

	return result, nil
}

// GetOrdersForProcessing возвращает все заказы в статусе NEW или PROCESSING.
func (s *Store) GetOrdersForProcessing() ([]domain.Order, error) {
	s.ordMu.RLock()
	defer s.ordMu.RUnlock()

	var result []domain.Order
	for _, order := range s.orders {
		if order.Status == domain.OrderStatusNew || order.Status == domain.OrderStatusProcessing {
			result = append(result, *order)
		}
	}
	return result, nil
}

// UpdateOrderStatus обновляет статус и начисление заказа.
// Если статус PROCESSED и accrual > 0, баланс пользователя пополняется.
func (s *Store) UpdateOrderStatus(number, status string, accrual float64) error {
	s.ordMu.Lock()
	defer s.ordMu.Unlock()

	order, exists := s.orders[number]
	if !exists {
		return errors.New("order not found")
	}

	if status == domain.OrderStatusProcessed && accrual > 0 {
		s.finMutex.Lock()
		if balance, ok := s.balances[order.ID]; ok {
			balance.Current += accrual
		}
		s.finMutex.Unlock()
	}

	order.Status = status
	order.Accrual = accrual
	return nil
}

// GetBalance возвращает баланс пользователя.
func (s *Store) GetBalance(userID int64) (domain.Balance, error) {
	s.finMutex.RLock()
	defer s.finMutex.RUnlock()

	balance, exists := s.balances[userID]
	if !exists {
		return domain.Balance{}, errors.New("balance not found")
	}

	return *balance, nil
}

// Withdraw списывает сумму с баланса и записывает операцию.
// Возвращает domain.ErrInsufficientFunds если баланса не хватает.
func (s *Store) Withdraw(userID int64, orderNumber string, sum float64) error {
	s.finMutex.Lock()
	defer s.finMutex.Unlock()

	balance, exists := s.balances[userID]
	if !exists {
		return errors.New("balance not found")
	}

	if balance.Current < sum {
		return domain.ErrInsufficientFunds
	}

	balance.Current -= sum
	balance.Withdrawn += sum

	withdraw := &domain.Withdrawal{
		UserID:      userID,
		OrderNumber: orderNumber,
		Sum:         sum,
		ProcessedAt: time.Now(),
	}

	s.withdrawals[userID] = append(s.withdrawals[userID], withdraw)

	return nil
}

// GetWithdrawals возвращает историю списаний пользователя, сначала новые.
func (s *Store) GetWithdrawals(userID int64) ([]domain.Withdrawal, error) {
	s.finMutex.RLock()
	defer s.finMutex.RUnlock()

	withdrawals, exists := s.withdrawals[userID]
	if !exists || len(withdrawals) == 0 {
		return nil, nil
	}

	result := make([]domain.Withdrawal, len(withdrawals))
	for i, withdraw := range withdrawals {
		result[i] = *withdraw
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].ProcessedAt.After(result[j].ProcessedAt)
	})

	return result, nil
}

func (s *Store) GetStats() (service.Stats, error) {
	stats := service.Stats{
		Statuses: make(map[string]int),
	}

	s.usMu.RLock()
	stats.UsersCount = len(s.users)
	s.usMu.RUnlock()

	s.ordMu.RLock()
	stats.OrdersCount = len(s.orders)
	for _, order := range s.orders {
		stats.Statuses[order.Status]++
		if order.Status == domain.OrderStatusProcessed {
			stats.TotalAccrued += order.Accrual
		}
	}
	s.ordMu.RUnlock()

	s.finMutex.RLock()
	for _, balance := range s.balances {
		stats.TotalWithdrawn += balance.Withdrawn
	}
	s.finMutex.RUnlock()

	return stats, nil
}
