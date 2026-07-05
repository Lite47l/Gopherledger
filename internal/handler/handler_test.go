package handler

import (
	"context"
	"gopherledger/internal/domain"
	"gopherledger/internal/service"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type fakeService struct {
	registerUserFn   func(string, string) (string, error)
	loginUserFn      func(string, string) (string, error)
	createOrderFn    func(int64, string) (*domain.Order, error)
	getOrdersFn      func(int64) ([]domain.Order, error)
	getBalanceFn     func(int64) (domain.Balance, error)
	withdrawFn       func(int64, string, float64) error
	getWithdrawalsFn func(int64) ([]domain.Withdrawal, error)
	getStatsFn       func() (service.Stats, error)
}

func (f *fakeService) RegisterUser(l, p string) (string, error) { return f.registerUserFn(l, p) }
func (f *fakeService) LoginUser(l, p string) (string, error)    { return f.loginUserFn(l, p) }
func (f *fakeService) CreateOrder(u int64, n string) (*domain.Order, error) {
	return f.createOrderFn(u, n)
}
func (f *fakeService) GetUserOrders(u int64) ([]domain.Order, error) { return f.getOrdersFn(u) }
func (f *fakeService) GetBalance(u int64) (domain.Balance, error)    { return f.getBalanceFn(u) }
func (f *fakeService) Withdraw(u int64, o string, s float64) error   { return f.withdrawFn(u, o, s) }
func (f *fakeService) GetWithdrawals(u int64) ([]domain.Withdrawal, error) {
	return f.getWithdrawalsFn(u)
}
func (f *fakeService) GetStats() (service.Stats, error) {
	if f.getStatsFn != nil {
		return f.getStatsFn()
	}
	return service.Stats{
		Statuses: make(map[string]int),
	}, nil
}

func ctxWithUser(r *http.Request, id int64) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), CtxKeyUserID, id))
}

func TestHandler_Register(t *testing.T) {
	{
		svc := &fakeService{registerUserFn: func(_, _ string) (string, error) { return "tok", nil }}
		h := New(svc)
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/user/register", strings.NewReader(`{"login":"a","password":"b"}`))
		h.Register(w, r)
		if w.Code != http.StatusOK || w.Header().Get("Authorization") != "tok" {
			t.Errorf("Регистрация: ожидается %d, получено=%q", w.Code, w.Header().Get("Authorization"))
		}
	}
	{
		svc := &fakeService{registerUserFn: func(_, _ string) (string, error) { return "", domain.ErrUserExists }}
		h := New(svc)
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/user/register", strings.NewReader(`{"login":"a","password":"b"}`))
		h.Register(w, r)
		if w.Code != http.StatusConflict {
			t.Errorf("Дублирование регистрации: ожидается 409, получено %d", w.Code)
		}
	}
	{
		h := New(&fakeService{})
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/user/register", strings.NewReader(`{"login":"","password":""}`))
		h.Register(w, r)
		if w.Code != http.StatusBadRequest {
			t.Errorf("Регистрация с пустыми полями: ожидается 400 получено %d", w.Code)
		}
	}
}

func TestHandler_Login(t *testing.T) {
	{
		svc := &fakeService{loginUserFn: func(_, _ string) (string, error) { return "tok", nil }}
		h := New(svc)
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/user/login", strings.NewReader(`{"login":"a","password":"b"}`))
		h.Login(w, r)
		if w.Code != http.StatusOK || w.Header().Get("Authorization") != "tok" {
			t.Errorf("Авторизация: ожидается 200 получено %d", w.Code)
		}
	}
	{
		svc := &fakeService{loginUserFn: func(_, _ string) (string, error) { return "", domain.ErrInvalidPassword }}
		h := New(svc)
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/user/login", strings.NewReader(`{"login":"a","password":"wrong"}`))
		h.Login(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("Ошибка авторизации: ожидается 401 получено %d", w.Code)
		}
	}
}

func TestHandler_CreateOrder(t *testing.T) {
	{
		svc := &fakeService{createOrderFn: func(_ int64, n string) (*domain.Order, error) {
			return &domain.Order{Number: n, Status: "NEW"}, nil
		}}
		h := New(svc)
		w := httptest.NewRecorder()
		r := ctxWithUser(httptest.NewRequest("POST", "/api/user/orders", strings.NewReader("79927398713")), 1)
		h.CreateOrder(w, r)
		if w.Code != http.StatusAccepted {
			t.Errorf("Успешный заказ: ожидается 202 получено %d", w.Code)
		}
	}
	{
		svc := &fakeService{createOrderFn: func(_ int64, _ string) (*domain.Order, error) {
			return nil, domain.ErrInvalidOrder
		}}
		h := New(svc)
		w := httptest.NewRecorder()
		r := ctxWithUser(httptest.NewRequest("POST", "/api/user/orders", strings.NewReader("123")), 1)
		h.CreateOrder(w, r)
		if w.Code != http.StatusUnprocessableEntity {
			t.Errorf("Заказ с луной ожидается 422 получено %d", w.Code)
		}
	}
	{
		svc := &fakeService{createOrderFn: func(_ int64, _ string) (*domain.Order, error) {
			return nil, domain.ErrOrderExists
		}}
		h := New(svc)
		w := httptest.NewRecorder()
		r := ctxWithUser(httptest.NewRequest("POST", "/api/user/orders", strings.NewReader("79927398713")), 1)
		h.CreateOrder(w, r)
		if w.Code != http.StatusConflict {
			t.Errorf("Заказ с конфликтом: ожидается 409 получено %d", w.Code)
		}
	}
}

func TestHandler_GetOrders(t *testing.T) {
	{
		svc := &fakeService{getOrdersFn: func(_ int64) ([]domain.Order, error) {
			return []domain.Order{{Number: "79927398713"}}, nil
		}}
		h := New(svc)
		w := httptest.NewRecorder()
		r := ctxWithUser(httptest.NewRequest("GET", "/api/user/orders", nil), 1)
		h.GetOrders(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("Список заказов: ожидается 200 получено %d", w.Code)
		}
	}
	{
		svc := &fakeService{getOrdersFn: func(_ int64) ([]domain.Order, error) { return nil, nil }}
		h := New(svc)
		w := httptest.NewRecorder()
		r := ctxWithUser(httptest.NewRequest("GET", "/api/user/orders", nil), 1)
		h.GetOrders(w, r)
		if w.Code != http.StatusNoContent {
			t.Errorf("Пустой список заказов: ожидается 204 получено %d", w.Code)
		}
	}
}

func TestHandler_GetBalance(t *testing.T) {
	svc := &fakeService{getBalanceFn: func(_ int64) (domain.Balance, error) {
		return domain.Balance{Current: 100, Withdrawn: 50}, nil
	}}
	h := New(svc)
	w := httptest.NewRecorder()
	r := ctxWithUser(httptest.NewRequest("GET", "/api/user/balance", nil), 1)
	h.GetBalance(w, r)
	if w.Code != http.StatusOK {
		t.Errorf("Баланс: ожидается 200 получено %d", w.Code)
	}
}

func TestHandler_Withdraw(t *testing.T) {
	{
		svc := &fakeService{withdrawFn: func(_ int64, _ string, _ float64) error { return nil }}
		h := New(svc)
		w := httptest.NewRecorder()
		r := ctxWithUser(httptest.NewRequest("POST", "/api/user/balance/withdraw",
			strings.NewReader(`{"order":"79927398713","sum":10}`)), 1)
		h.Withdraw(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("Удачное списание: ожидается 200 получено %d", w.Code)
		}
	}
	{
		svc := &fakeService{withdrawFn: func(_ int64, _ string, _ float64) error { return domain.ErrInsufficientFunds }}
		h := New(svc)
		w := httptest.NewRecorder()
		r := ctxWithUser(httptest.NewRequest("POST", "/api/user/balance/withdraw",
			strings.NewReader(`{"order":"79927398713","sum":1000}`)), 1)
		h.Withdraw(w, r)
		if w.Code != http.StatusPaymentRequired {
			t.Errorf("Списание привышает баланс: ожидается 402 получено %d", w.Code)
		}
	}
}

func TestHandler_GetWithdrawals(t *testing.T) {
	{
		svc := &fakeService{getWithdrawalsFn: func(_ int64) ([]domain.Withdrawal, error) {
			return []domain.Withdrawal{{OrderNumber: "79927398713", Sum: 10}}, nil
		}}
		h := New(svc)
		w := httptest.NewRecorder()
		r := ctxWithUser(httptest.NewRequest("GET", "/api/user/withdrawals", nil), 1)
		h.GetWithdrawals(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("История списания ожидается 200 получено %d", w.Code)
		}
	}
	{
		svc := &fakeService{getWithdrawalsFn: func(_ int64) ([]domain.Withdrawal, error) { return nil, nil }}
		h := New(svc)
		w := httptest.NewRecorder()
		r := ctxWithUser(httptest.NewRequest("GET", "/api/user/withdrawals", nil), 1)
		h.GetWithdrawals(w, r)
		if w.Code != http.StatusNoContent {
			t.Errorf("Историся списания с пустыми данными: ожидается 204 получено %d", w.Code)
		}
	}
}

func TestHandler_ExportStats(t *testing.T) {
	_ = os.Remove("stats.txt")
	defer os.Remove("stats.txt")

	h := New(&fakeService{})
	w := httptest.NewRecorder()
	r := ctxWithUser(httptest.NewRequest("POST", "/api/stats/export", nil), 1)
	h.ExportStats(w, r)

	if w.Code != http.StatusOK {
		t.Errorf("Экспорт статы: ожидается 200 получено %d", w.Code)
	}
	if _, err := os.Stat("stats.txt"); os.IsNotExist(err) {
		t.Error("Экспорт статы, файл был не создан")
	}
}
