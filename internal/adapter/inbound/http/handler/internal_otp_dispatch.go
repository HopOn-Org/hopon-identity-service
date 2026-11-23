package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

func DispatchInternalOTP(passenger, driver *InternalAuthHandler, verify bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
		if err != nil {
			internalError(w, 400, "invalid_request")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(data))
		var input struct {
			Client string `json:"client_id"`
		}
		_ = json.Unmarshal(data, &input)
		target := passenger
		if input.Client == DriverClientID {
			target = driver
		}
		if target == nil {
			internalError(w, 400, "invalid_request")
			return
		}
		if verify {
			target.VerifyOTP(w, r)
		} else {
			target.RequestOTP(w, r)
		}
	}
}
