package handler

import (
	"encoding/json"
	"net/http"
)

func writeSampleResponse(w http.ResponseWriter, resource string) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{
		"message": "Sample " + resource + " endpoint",
	}); err != nil {
		http.Error(w, "failed to encode sample response", http.StatusInternalServerError)
	}
}
