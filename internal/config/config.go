package config

import (
	"log/slog"
	"os"
	"strings"
)

type Config struct {
	DatabaseURL           string
	RedisAddr             string
	KafkaBrokers          []string
	TemporalHostPort      string
	HTTPAddr              string
	JWTSecret             string
	MockPSPSecret         string
	RazorpayKeyID         string
	RazorpayKeySecret     string
	RazorpayWebhookSecret string
	CashfreeAppID         string
	CashfreeSecret        string
	PayUKey               string
	PayUSalt              string
	LogLevel              slog.Level
	OTLPEndpoint          string
}

func Load() Config {
	return Config{
		DatabaseURL:           get("DATABASE_URL", "postgres://payments:payments@localhost:5432/payments?sslmode=disable"),
		RedisAddr:             get("REDIS_ADDR", "localhost:6379"),
		KafkaBrokers:          strings.Split(get("KAFKA_BROKERS", "localhost:9092"), ","),
		TemporalHostPort:      get("TEMPORAL_HOSTPORT", "localhost:7233"),
		HTTPAddr:              get("HTTP_ADDR", ":8080"),
		JWTSecret:             get("JWT_SECRET", "dev-secret-change-me"),
		MockPSPSecret:         get("MOCK_PSP_SECRET", "dev-mock-secret"),
		RazorpayKeyID:         os.Getenv("RAZORPAY_KEY_ID"),
		RazorpayKeySecret:     os.Getenv("RAZORPAY_KEY_SECRET"),
		RazorpayWebhookSecret: os.Getenv("RAZORPAY_WEBHOOK_SECRET"),
		CashfreeAppID:         os.Getenv("CASHFREE_APP_ID"),
		CashfreeSecret:        os.Getenv("CASHFREE_SECRET"),
		PayUKey:               os.Getenv("PAYU_KEY"),
		PayUSalt:              os.Getenv("PAYU_SALT"),
		LogLevel:              parseLevel(get("LOG_LEVEL", "info")),
		OTLPEndpoint:          os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
	}
}

func get(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func parseLevel(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
