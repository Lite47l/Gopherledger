package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"gopherledger/internal/auth"
	"gopherledger/internal/config"
	"log"
	"math/rand"
	"sync"
	"time"

	"gopherledger/internal/domain"

	"golang.org/x/sync/errgroup"
)

// Service реализует бизнес-логику приложения.
// processingOrders хранит номера заказов, которые сейчас обрабатываются воркером.

type Stats struct {
	UsersCount     int
	OrdersCount    int
	Statuses       map[string]int
	TotalAccrued   float64
	TotalWithdrawn float64
}

type Repo interface {
	CreateUser(login, passwordHash string) (*domain.User, error)
	GetUserByLogin(login string) (*domain.User, error)
	CreateOrder(userID int64, number string) (*domain.Order, error)
	GetUserOrders(userID int64) ([]domain.Order, error)
	GetOrdersForProcessing() ([]domain.Order, error)
	UpdateOrderStatus(number, status string, accrual float64) error
	GetBalance(userID int64) (domain.Balance, error)
	Withdraw(userID int64, orderNumber string, sum float64) error
	GetWithdrawals(userID int64) ([]domain.Withdrawal, error)
	GetStats() (Stats, error)
}

type TokenGenerator interface {
	GenerateToken(userID int64) (string, error)
	ValidateToken(token string) (int64, error)
}
type authWrapper struct{}

func (a *authWrapper) GenerateToken(userID int64) (string, error) {
	return auth.GenerateToken(userID)
}

func (a *authWrapper) ValidateToken(token string) (int64, error) {
	return auth.ValidateToken(token)
}

type Service struct {
	repo             Repo
	auth             TokenGenerator
	cfg              *config.Config
	processingOrders map[string]bool
	procesMu         sync.Mutex
}

// New создаёт Service.
func New(repo Repo, cfg *config.Config) *Service {
	return &Service{
		repo:             repo,
		auth:             &authWrapper{},
		cfg:              cfg,
		processingOrders: make(map[string]bool),
	}
}


// RegisterUser регистрирует нового пользователя и возвращает токен аутентификации.
// Хешируйте пароль перед сохранением с помощью crypto/sha256.
// Хешируйте пароль перед сохранением с помощью crypto/sha256.
func (s *Service) RegisterUser(login, password string) (string, error) {
	hash := sha256.Sum256([]byte(password))
	passwordHash := hex.EncodeToString(hash[:])

	user, err := s.repo.CreateUser(login, passwordHash)
	if err != nil {
		return "", err
	}

	return s.auth.GenerateToken(user.ID)
}

// LoginUser проверяет учётные данные и возвращает токен аутентификации.
func (s *Service) LoginUser(login, password string) (string, error) {
	user, err := s.repo.GetUserByLogin(login)
	if err != nil {
		return "", err
	}

	hash := sha256.Sum256([]byte(password))
	passwordHash := hex.EncodeToString(hash[:])

	if user.PasswordHash != passwordHash {
		return "", domain.ErrInvalidPassword
	}

	return s.auth.GenerateToken(user.ID)
}

// CreateOrder проверяет номер заказа по алгоритму Луна и сохраняет заказ.
func (s *Service) CreateOrder(userID int64, number string) (*domain.Order, error) {
	if !validateLuhn(number) {
		return nil, domain.ErrInvalidOrder
	}
	return s.repo.CreateOrder(userID, number)
}

// GetUserOrders возвращает все заказы пользователя.
func (s *Service) GetUserOrders(userID int64) ([]domain.Order, error) {
	return s.repo.GetUserOrders(userID)
}

// GetBalance возвращает текущий баланс пользователя.
func (s *Service) GetBalance(userID int64) (domain.Balance, error) {
	return s.repo.GetBalance(userID)
}

func (s *Service) GetStats() (Stats, error) {
	return s.repo.GetStats()
}

// Withdraw проверяет номер заказа по алгоритму Луна и списывает сумму с баланса.
func (s *Service) Withdraw(userID int64, orderNumber string, sum float64) error {
	if !validateLuhn(orderNumber) {
		return domain.ErrInvalidOrder
	}
	return s.repo.Withdraw(userID, orderNumber, sum)
}

// GetWithdrawals возвращает историю списаний пользователя.
func (s *Service) GetWithdrawals(userID int64) ([]domain.Withdrawal, error) {
	return s.repo.GetWithdrawals(userID)
}

// validateLuhn проверяет контрольную сумму номера заказа по алгоритму Луна.
// Вызывается при загрузке заказа и при списании баллов.
func validateLuhn(number string) bool {
	var digits []int
	for _, r := range number {
		if r < '0' || r > '9' {
			return false
		}
		digits = append(digits, int(r-'0'))
	}

	if len(digits) == 0 {
		return false
	}

	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := digits[i]
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}

	return sum%10 == 0
}



// StartAccrualWorker запускает фоновый цикл, который каждые 3 секунды
// передаёт необработанные заказы в processAllPendingOrders.
// Останавливается при отмене ctx.
func (s *Service) StartAccrualWorker(ctx context.Context) {
	ticker := time.NewTicker(time.Duration(s.cfg.AccrualIntervalSeconds) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.processAllPendingOrders(ctx)
		}
	}
}

// processAllPendingOrders получает заказы для обработки и запускает горутины.
func (s *Service) processAllPendingOrders(ctx context.Context) {
	orders, err := s.repo.GetOrdersForProcessing()
	if err != nil {
		log.Printf("Error getting orders for processing: %v", err)
		return
	}

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(s.cfg.WorkerConcurrency)

	for _, order := range orders {
		s.procesMu.Lock()
		if s.processingOrders[order.Number] {
			s.procesMu.Unlock()
			continue
		}
		s.processingOrders[order.Number] = true
		s.procesMu.Unlock()

		number := order.Number
		g.Go(func() error {
			defer func() {
				s.procesMu.Lock()
				delete(s.processingOrders, number)
				s.procesMu.Unlock()
			}()
			s.processOrder(gctx, number)
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		log.Printf("воркер: ошибка группы: %v", err)
	}
}

// processOrder обрабатывает один заказ.
func (s *Service) processOrder(ctx context.Context, number string) {
	delay := randomDelay()
	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return
	}

	if isInvalid() {
		_ = s.repo.UpdateOrderStatus(number, domain.OrderStatusInvalid, 0)
	} else {
		accrual := randomAccrual()
		_ = s.repo.UpdateOrderStatus(number, domain.OrderStatusProcessed, accrual)
	}
}

// randomAccrual возвращает случайное начисление от 10 до 500 баллов.
func randomAccrual() float64 {
	return float64(rand.Intn(491) + 10)
}

// randomDelay возвращает случайную задержку от 2 до 6 секунд.
func randomDelay() time.Duration {
	return time.Duration(rand.Intn(5)+2) * time.Second
}

// isInvalid возвращает true примерно в 10% случаев.
func isInvalid() bool {
	return rand.Intn(10) == 0
}
