package handler

import "net/http"

func PassengerSample(w http.ResponseWriter, r *http.Request) {
	writeSampleResponse(w, "passenger")
}