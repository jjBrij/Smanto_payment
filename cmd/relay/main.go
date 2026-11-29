package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"payments/internal/config"
	"payments/internal/outbox"
	"payments/internal/platform/db"
	"payments/internal/platform/logging"
)

func main() {
	cfg := config.Load()
	log := logging.New(cfg.LogLevel)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("db", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	relay := outbox.NewRelay(pool, cfg.KafkaBrokers)
	log.Info("relay started")
	relay.Run(ctx)
}
