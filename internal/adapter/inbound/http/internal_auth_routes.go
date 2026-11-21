package http

import (
	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"net/http"
)

func RegisterInternalAuthRoutes(mux *http.ServeMux, h *handler.InternalAuthHandler, authenticate func(http.Handler) http.Handler) {
	internal := http.NewServeMux()
	if h != nil {
		internal.HandleFunc("POST /internal/auth/otp/request", h.RequestOTP)
		internal.HandleFunc("POST /internal/auth/otp/verify", h.VerifyOTP)
		internal.HandleFunc("POST /internal/auth/passenger/register", h.RegisterPassenger)
	}
	if authenticate == nil {
		mux.HandleFunc("/internal/", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
		})
		return
	}
	mux.Handle("/internal/", authenticate(internal))
}
