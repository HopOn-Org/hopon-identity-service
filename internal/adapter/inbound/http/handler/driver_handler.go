package handler

import "net/http"

func DriverSample(w http.ResponseWriter, r *http.Request) {
	writeSampleResponse(w, "driver")
}