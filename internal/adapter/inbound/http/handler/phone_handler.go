package handler

import "net/http"

func PhoneSample(w http.ResponseWriter, r *http.Request) {
	writeSampleResponse(w, "phone verification")
}