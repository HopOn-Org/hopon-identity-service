package main

import (
	"log"
	"net/http"

	"hopon-identity-service/internal/bootstrap"
	"hopon-identity-service/internal/platform/banner"
)

func main() {
	banner.Print()
	app := bootstrap.NewApp()

	log.Println("Server running on port 8080")

	err := http.ListenAndServe(":8080", app)

	if err != nil {
		log.Fatal(err)
	}
}
