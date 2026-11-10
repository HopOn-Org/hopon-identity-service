package bootstrap

import (
	"net/http"

	apphttp "hopon-identity-service/internal/adapter/inbound/http"
)

func NewApp() http.Handler {
	router := apphttp.NewRouter()

	return router
}
