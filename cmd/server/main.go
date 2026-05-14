package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"todoapi/internal/auth"
	"todoapi/internal/httpapi"
	"todoapi/internal/store"
)

func main() {
	// Read local-development defaults, while still allowing production overrides.
	addr := env("ADDR", ":8080")
	dbDSN := env("DB_DSN", "root:@tcp(localhost:3306)/todoapi?parseTime=true")
	tokenSecret := env("TOKEN_SECRET", "change-me-in-production")

	// Open the MySQL store and run migrations before serving requests.
	db, err := store.Open(dbDSN)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()

	authenticator := auth.NewAuthenticator([]byte(tokenSecret), 24*time.Hour)
	api := httpapi.NewServer(db, authenticator)

	// Start the HTTP API. The default address is :8080.
	log.Printf("todo API listening on %s", addr)
	if err := http.ListenAndServe(addr, api.Routes()); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}

// env returns an environment variable value or a fallback when it is not set.
func env(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}
