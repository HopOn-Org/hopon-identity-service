package handler

import "net/http"

func UserSample(w http.ResponseWriter, r *http.Request) {
	writeSampleResponse(w, "user")
}