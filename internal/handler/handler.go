package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gopherledger/internal/domain"
	"gopherledger/internal/service"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

type Service interface {
	RegisterUser(login, password string) (string, error)
	LoginUser(login, password string) (string, error)
	CreateOrder(userID int64, number string) (*domain.Order, error)
	GetUserOrders(userID int64) ([]domain.Order, error)
	GetBalance(userID int64) (domain.Balance, error)
	Withdraw(userID int64, orderNumber string, sum float64) error
	GetWithdrawals(userID int64) ([]domain.Withdrawal, error)
	GetStats() (service.Stats, error)
}

// Handler хранит зависимость от бизнес-логики.
type Handler struct {
	svc Service
}

// New создаёт Handler.
func New(svc Service) *Handler {
	return &Handler{svc: svc}
}


type errorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// writeError записывает JSON-ответ с ошибкой.
// Клиент видит только userMsg. Внутренние детали пишутся только в лог.

func writeError(w http.ResponseWriter, status int, code, userMsg string, internalErr error) {
	if internalErr != nil {
		log.Printf("ошибка code=%s status=%d: %v", code, status, internalErr)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorResponse{
		Code:    code,
		Message: userMsg,
	})
}

// writeJSON записывает успешный JSON-ответ.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("writeJSON: %v", err)
	}
}


// Register обрабатывает POST /api/user/register.
// При успехе: 200 OK, заголовок Authorization с токеном.
// При дублировании логина: 409 Conflict.
// При некорректных данных: 400 Bad Request.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "метод не разрешён", nil)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "ошибка чтения тела запроса", err)
		return
	}
	defer r.Body.Close()
	var req struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "некорректный формат запроса", err)
		return
	}

	if req.Login == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "логин и пароль обязательны", nil)
		return
	}
	token, err := h.svc.RegisterUser(req.Login, req.Password)
	if err != nil {
		if errors.Is(err, domain.ErrUserExists) {
			writeError(w, http.StatusConflict, "CONFLICT", "пользователь уже существует", err)
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "ошибка регистрации", err)
		return
	}

	w.Header().Set("Authorization", token)
	w.WriteHeader(http.StatusOK)
}

// Login обрабатывает POST /api/user/login.
// При успехе: 200 OK, заголовок Authorization с токеном.
// При неверных данных: 401 Unauthorized.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusBadRequest, "METHOD_NOT_ALLOWED", "метод не разрешён", nil)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "ошибка чтения тела запроса", err)
		return
	}
	defer r.Body.Close()
	var req struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "некорректный формат запроса", err)
		return
	}
	token, err := h.svc.LoginUser(req.Login, req.Password)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) || errors.Is(err, domain.ErrInvalidPassword) {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "неверный логин или пароль", err)
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "ошибка входа", err)
		return
	}

	w.Header().Set("Authorization", token)
	w.WriteHeader(http.StatusOK)
}

// CreateOrder обрабатывает POST /api/user/orders.
// Тело запроса: номер заказа в виде обычного текста.
// 202 Accepted  - новый заказ принят в обработку.
// 200 OK        - заказ уже загружен этим пользователем.
// 409 Conflict  - заказ принадлежит другому пользователю.
// 422 Unprocessable Entity - номер не прошёл проверку Луна.
func (h *Handler) CreateOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "метод не разрешён", nil)
		return
	}

	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "требуется аутентификация", nil)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "ошибка чтения тела запроса", err)
		return
	}
	defer r.Body.Close()
	number := strings.TrimSpace(string(body))
	if number == "" {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "номер заказа не может быть пустым", nil)
		return
	}
	order, err := h.svc.CreateOrder(userID, number)
	if err != nil {
		if errors.Is(err, domain.ErrInvalidOrder) {
			writeError(w, http.StatusUnprocessableEntity, "INVALID_ORDER", "номер не прошёл проверку", err)
			return
		}
		if errors.Is(err, domain.ErrOrderOwnedByUser) {
			writeJSON(w, http.StatusOK, order)
			return
		}
		if errors.Is(err, domain.ErrOrderExists) {
			writeError(w, http.StatusConflict, "CONFLICT", "заказ принадлежит другому пользователю", err)
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "ошибка создания заказа", err)
		return
	}

	writeJSON(w, http.StatusAccepted, order)
}

// GetOrders обрабатывает GET /api/user/orders.
// 200 OK с JSON-массивом заказов или 204 No Content если заказов нет.
func (h *Handler) GetOrders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "метод не разрешён", nil)
		return
	}

	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "требуется аутентификация", nil)
		return
	}
	orders, err := h.svc.GetUserOrders(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "ошибка получения заказов", err)
		return
	}
	if len(orders) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	writeJSON(w, http.StatusOK, orders)
}

// GetBalance обрабатывает GET /api/user/balance.
func (h *Handler) GetBalance(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "метод не разрешён", nil)
		return
	}

	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "требуется аутентификация", nil)
		return
	}
	balance, err := h.svc.GetBalance(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "ошибка получения баланса", err)
		return
	}

	writeJSON(w, http.StatusOK, balance)
}

// Withdraw обрабатывает POST /api/user/balance/withdraw.
// 200 OK при успехе.
// 402 Payment Required при нехватке баллов.
// 422 Unprocessable Entity при неверном номере заказа.
func (h *Handler) Withdraw(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "метод не разрешён", nil)
		return
	}

	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "требуется аутентификация", nil)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "ошибка чтения тела запроса", err)
		return
	}
	defer r.Body.Close()

	var req struct {
		Order string  `json:"order"`
		Sum   float64 `json:"sum"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "некорректный формат запроса", err)
		return
	}
	if req.Order == "" || req.Sum <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "некорректные параметры списания", nil)
		return
	}
	err = h.svc.Withdraw(userID, req.Order, req.Sum)
	if err != nil {
		if errors.Is(err, domain.ErrInvalidOrder) {
			writeError(w, http.StatusUnprocessableEntity, "INVALID_ORDER", "номер заказа не прошёл проверку", err)
			return
		}
		if errors.Is(err, domain.ErrInsufficientFunds) {
			writeError(w, http.StatusPaymentRequired, "INSUFFICIENT_FUNDS", "недостаточно баллов", err)
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "ошибка списания", err)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// GetWithdrawals обрабатывает GET /api/user/withdrawals.
// 200 OK с массивом или 204 No Content если списаний нет.
func (h *Handler) GetWithdrawals(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "метод не разрешён", nil)
		return
	}
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "требуется аутентификация", nil)
		return
	}
	withdrawals, err := h.svc.GetWithdrawals(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "ошибка получения истории", err)
		return
	}
	if len(withdrawals) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, withdrawals)
}

// ExportStats обрабатывает POST /api/stats/export.
// Собирает статистику системы и записывает её в текстовый файл stats.txt
// в корне проекта. Возвращает 200 OK при успехе.
func (h *Handler) ExportStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "метод не разрешён", nil)
		return
	}

	stats, err := h.svc.GetStats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "ошибка сбора статистики", err)
		return
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Generated at: %s\n", time.Now().Format(time.RFC3339)))
	b.WriteString(fmt.Sprintf("Total users: %d\n", stats.UsersCount))
	b.WriteString(fmt.Sprintf("Total orders: %d\n", stats.OrdersCount))

	b.WriteString("Orders by status:\n")
	for status, count := range stats.Statuses {
		b.WriteString(fmt.Sprintf("  %s: %d\n", status, count))
	}

	b.WriteString(fmt.Sprintf("Total accrued: %.2f\n", stats.TotalAccrued))
	b.WriteString(fmt.Sprintf("Total withdrawn: %.2f\n", stats.TotalWithdrawn))

	if err := os.WriteFile("stats.txt", []byte(b.String()), 0644); err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "ошибка записи файла", err)
		return
	}

	w.WriteHeader(http.StatusOK)
}
type contextKey string

const CtxKeyUserID contextKey = "userID"

// UserIDFromContext извлекает ID аутентифицированного пользователя из контекста.
// Возвращает 0, false если значение отсутствует.
func UserIDFromContext(ctx context.Context) (int64, bool) {
	v := ctx.Value(CtxKeyUserID)
	if v == nil {
		return 0, false
	}
	userID, ok := v.(int64)
	return userID, ok
}
