package main

import (
	"fmt"
	"time"

	"payments/internal/modules/auth"
)

func main() {
	// We use the default secret from your config
	authSvc := auth.New("dev-secret-change-me")

	// Generate a token for a fake user with the "customer" role
	token, err := authSvc.Issue("550e8400-e29b-41d4-a716-446655440000", "customer", 24*time.Hour)
	if err != nil {
		panic(err)
	}

	fmt.Println(token)
}
