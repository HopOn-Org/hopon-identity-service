package handler

import "net/http"

func VehicleSample(w http.ResponseWriter, r *http.Request) {
	writeSampleResponse(w, "vehicle")
}