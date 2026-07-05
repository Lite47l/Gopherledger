package service

import (
	"errors"
	"gopherledger/internal/domain"
	"testing"
)

// Напишите тесты для бизнес-логики.
//
// Для тестирования без реального хранилища реализуйте fakeStore -
// структуру, которая реализует интерфейс, определённый вами в пакете service.
// (domain.Repository в проекте отсутствует - интерфейс определяете вы сами)
//
// Покройте тестами минимум:
//   - RegisterUser: успех, повторная регистрация
//   - LoginUser: успех, неверный пароль, несуществующий пользователь
//   - CreateOrder: успех, неверный номер Луна, повторная загрузка тем же пользователем, другим пользователем
//   - Withdraw: успех, нехватка баллов, неверный номер Луна
type fakeStore struct {
	createUserFn     func(string, string) (*domain.User, error)
	getUserByLoginFn func(string) (*domain.User, error)
	createOrderFn    func(int64, string) (*domain.Order, error)
	withdrawFn       func(int64, string, float64) error
}

func (f *fakeStore) CreateUser(l, h string) (*domain.User, error) {
	if f.createUserFn != nil {
		return f.createUserFn(l, h)
	}
	return &domain.User{ID: 1, Login: l, PasswordHash: h}, nil
}
func (f *fakeStore) GetUserByLogin(l string) (*domain.User, error) {
	if f.getUserByLoginFn != nil {
		return f.getUserByLoginFn(l)
	}
	return nil, domain.ErrUserNotFound
}
func (f *fakeStore) CreateOrder(u int64, n string) (*domain.Order, error) {
	if f.createOrderFn != nil {
		return f.createOrderFn(u, n)
	}
	return &domain.Order{UserID: u, Number: n, Status: "NEW"}, nil
}
func (f *fakeStore) GetUserOrders(int64) ([]domain.Order, error)     { return nil, nil }
func (f *fakeStore) GetOrdersForProcessing() ([]domain.Order, error) { return nil, nil }
func (f *fakeStore) UpdateOrderStatus(string, string, float64) error { return nil }
func (f *fakeStore) GetBalance(int64) (domain.Balance, error)        { return domain.Balance{}, nil }
func (f *fakeStore) Withdraw(u int64, o string, s float64) error {
	if f.withdrawFn != nil {
		return f.withdrawFn(u, o, s)
	}
	return nil
}
func (f *fakeStore) GetWithdrawals(int64) ([]domain.Withdrawal, error) { return nil, nil }

func (f *fakeStore) GetStats() (Stats, error) {
	return Stats{
		Statuses: make(map[string]int),
	}, nil
}

func TestService_RegisterUser(t *testing.T) {
	{
		s := New(&fakeStore{createUserFn: func(_, _ string) (*domain.User, error) {
			return &domain.User{ID: 1}, nil
		}}, nil)
		tok, err := s.RegisterUser("a", "b")
		if err != nil || tok == "" {
			t.Errorf("Регистрация успешна: ожидается отсутсвие ошибки  получено %v, %q", err, tok)
		}
	}
	{
		s := New(&fakeStore{createUserFn: func(_, _ string) (*domain.User, error) {
			return nil, domain.ErrUserExists
		}}, nil)
		_, err := s.RegisterUser("a", "b")
		if !errors.Is(err, domain.ErrUserExists) {
			t.Errorf("Повторная регистрация: ожидалась ErrUserExistserr получено %v", err)
		}
	}
}

func TestService_LoginUser(t *testing.T) {
	{
		s := New(&fakeStore{getUserByLoginFn: func(_ string) (*domain.User, error) {
			return &domain.User{ID: 1, PasswordHash: "2bb80d537b1da3e38bd30361aa855686bde0eacd7162fef6a25fe97bf527a25b"}, nil
		}}, nil)
		tok, err := s.LoginUser("a", "secret")
		if err != nil || tok == "" {
			t.Errorf("Успешная авторизация: ожидается отсутсвие ошибки получено %v, %q", err, tok)
		}
	}
	{
		s := New(&fakeStore{getUserByLoginFn: func(_ string) (*domain.User, error) {
			return &domain.User{ID: 1, PasswordHash: "wrong"}, nil
		}}, nil)
		_, err := s.LoginUser("a", "secret")
		if !errors.Is(err, domain.ErrInvalidPassword) {
			t.Errorf("Неверный пароль: ожидается ErrInvalidPassword получеео %v", err)
		}
	}
	{
		s := New(&fakeStore{getUserByLoginFn: func(_ string) (*domain.User, error) {
			return nil, domain.ErrUserNotFound
		}}, nil)
		_, err := s.LoginUser("a", "secret")
		if !errors.Is(err, domain.ErrUserNotFound) {
			t.Errorf("Пользователь не найден при входе: ожидается ErrUserNotFound получено %v", err)
		}
	}
}

func TestService_CreateOrder(t *testing.T) {
	{
		s := New(&fakeStore{createOrderFn: func(_ int64, n string) (*domain.Order, error) {
			return &domain.Order{Number: n}, nil
		}}, nil)
		_, err := s.CreateOrder(1, "79927398713")
		if err != nil {
			t.Errorf("Заказ создан: ожидается отсутсвие ошибки получено %v", err)
		}
	}
	{
		s := New(&fakeStore{}, nil)
		_, err := s.CreateOrder(1, "12345")
		if !errors.Is(err, domain.ErrInvalidOrder) {
			t.Errorf("Заказ с луной: ожидается ErrInvalidOrdererr получено %v", err)
		}
	}
	{
		s := New(&fakeStore{createOrderFn: func(_ int64, _ string) (*domain.Order, error) {
			return &domain.Order{}, domain.ErrOrderOwnedByUser
		}}, nil)
		_, err := s.CreateOrder(1, "79927398713")
		if !errors.Is(err, domain.ErrOrderOwnedByUser) {
			t.Errorf("Повторный заказ: ожиадется ErrOrderOwnedByUser получено %v", err)
		}
	}
	{
		s := New(&fakeStore{createOrderFn: func(_ int64, _ string) (*domain.Order, error) {
			return nil, domain.ErrOrderExists
		}}, nil)
		_, err := s.CreateOrder(1, "79927398713")
		if !errors.Is(err, domain.ErrOrderExists) {
			t.Errorf("Чужой заказ: ожидается ErrOrderExists получено %v", err)
		}
	}
}

func TestService_Withdraw(t *testing.T) {
	{
		s := New(&fakeStore{withdrawFn: func(_ int64, _ string, _ float64) error { return nil }}, nil)
		err := s.Withdraw(1, "79927398713", 10)
		if err != nil {
			t.Errorf("Списание: ожидается отсутсвие ошибки получено %v", err)
		}
	}
	{
		s := New(&fakeStore{withdrawFn: func(_ int64, _ string, _ float64) error { return domain.ErrInsufficientFunds }}, nil)
		err := s.Withdraw(1, "79927398713", 1000)
		if !errors.Is(err, domain.ErrInsufficientFunds) {
			t.Errorf("Списание при нехватке средств: ожидается ErrInsufficientFunds получено %v", err)
		}
	}
	{
		s := New(&fakeStore{}, nil)
		err := s.Withdraw(1, "123", 10)
		if !errors.Is(err, domain.ErrInvalidOrder) {
			t.Errorf("Списание с луной luhn: ожидается ErrInvalidOrder получено %v", err)
		}
	}
}

func TestService_validateLuhn(t *testing.T) {
	for _, tt := range []struct {
		n string
		w bool
	}{
		{"79927398713", true},
		{"12345", false},
		{"", false},
	} {
		if got := validateLuhn(tt.n); got != tt.w {
			t.Errorf("Луна(%q) ожидаелось %v, получено %v", tt.n, got, tt.w)
		}
	}
}
