package router

import (
	"gopherledger/internal/middleware"
	"net/http"

	"gopherledger/internal/handler"
)

// New создаёт и возвращает HTTP-обработчик со всеми маршрутами.
//
// Публичные маршруты (без авторизации):
//
//	POST /api/user/register
//	POST /api/user/login
//
// Защищённые маршруты (требуют токен):
//
//	POST /api/user/orders
//	GET  /api/user/orders
//	GET  /api/user/balance
//	POST /api/user/balance/withdraw
//	GET  /api/user/withdrawals
//	POST /api/stats/export
func New(h *handler.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/user/register", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		middleware.Recover(middleware.Logging(http.HandlerFunc(h.Register))).ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/user/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		middleware.Recover(middleware.Logging(http.HandlerFunc(h.Login))).ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/user/orders", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			middleware.Recover(middleware.Logging(middleware.Auth(http.HandlerFunc(h.CreateOrder)))).ServeHTTP(w, r)
		case http.MethodGet:
			middleware.Recover(middleware.Logging(middleware.Auth(http.HandlerFunc(h.GetOrders)))).ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/api/user/balance", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		middleware.Recover(middleware.Logging(middleware.Auth(http.HandlerFunc(h.GetBalance)))).ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/user/balance/withdraw", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		middleware.Recover(middleware.Logging(middleware.Auth(http.HandlerFunc(h.Withdraw)))).ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/user/withdrawals", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		middleware.Recover(middleware.Logging(middleware.Auth(http.HandlerFunc(h.GetWithdrawals)))).ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/stats/export", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		middleware.Recover(middleware.Logging(middleware.Auth(http.HandlerFunc(h.ExportStats)))).ServeHTTP(w, r)
	})
	return mux
}
