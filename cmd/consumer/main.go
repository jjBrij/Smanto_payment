package main

import (
	"context"
	"fmt"
	"log"
	"os/signal"
	"syscall"

	"payments/internal/config"

	"github.com/segmentio/kafka-go"
)

func main() {
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Listen to the order.created topic
	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:     cfg.KafkaBrokers,
		GroupID:     "notification-service-v2", // <--- Changed from v1 to v2
		Topic:       "order.created",
		MinBytes:    10e3,
		MaxBytes:    10e6,
		StartOffset: kafka.FirstOffset, // <--- Force it to read from the very beginning
	})
	defer reader.Close()

	fmt.Println("🎧 Listening for order.created events...")

	for {
		m, err := reader.ReadMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return // graceful shutdown
			}
			log.Printf("error reading message: %v", err)
			continue
		}
		fmt.Printf("\n📦 Received Event on Kafka!\nKey: %s\nValue: %s\n", string(m.Key), string(m.Value))
	}
}
