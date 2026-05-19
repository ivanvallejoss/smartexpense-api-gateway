package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/gateway"
	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/handler"
	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/idempotency"
	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/middleware"
	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/queue"
	"github.com/redis/go-redis/v9"
)

func main() {
	// =========================================================================
	// 1. Configuration from environment
	// =========================================================================
	port := getEnv("PORT", "8080")
	redisAddr := getEnv("REDIS_ADDR", "localhost:6379")
	queueName := getEnv("REDIS_QUEUE", "smartexpense:incoming")
	webhookSecret := mustGetEnv("TELEGRAM_WEBHOOK_SECRET")

	// =========================================================================
	// 2. Redis client — fail fast before accepting traffic
	//
	// db:0 - Jobs queue
	// db:2 - Idempotency keys
	// This respects Redis partitioning scheme
	// Defined in SmartExpense:/backend/services/infrastructure/redis_client.py
	// =========================================================================
	rdbQueue := redis.NewClient(&redis.Options{
		Addr: redisAddr,
		DB:   0,
	})
	rdbCache := redis.NewClient(&redis.Options{
		Addr: redisAddr,
		DB:   2,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := rdbQueue.Ping(ctx).Err(); err != nil {
		slog.Error("startup failed: cannot reach Redis db:0", "error", err)
		os.Exit(1)
	}
	if err := rdbCache.Ping(ctx).Err(); err != nil {
		slog.Error("startup failed: cannot reach Redis db:2", "error", err)
		os.Exit(1)
	}
	slog.Info("Redis connection established", "addr", redisAddr)

	// =========================================================================
	// 3. Dependency graph
	// =========================================================================
	redisQueue := queue.NewRedisQueue(rdbQueue, queueName)
	idempotencyChecker := idempotency.NewRedisChecker(rdbCache)
	telegramValidator := gateway.NewValidator(webhookSecret)

	webhookHandler := handler.NewWebhookHandler(
		telegramValidator,
		idempotencyChecker,
		redisQueue,
	)

	// HealthHandler needs a Slice of Pingers types
	// wrapped by namedPinger's constructor to add a name on every service
	healthHandler := handler.NewHealthHandler(
		handler.NewNamedPinger("redis:queue", redisQueue),
		handler.NewNamedPinger("redis:cache", idempotencyChecker),
	)

	// =========================================================================
	// 4. Routes
	// =========================================================================
	mux := http.NewServeMux()
	mux.HandleFunc("/webhook/telegram", middleware.LoggingMiddleware(webhookHandler.HandleTelegram))
	mux.HandleFunc("/health", healthHandler.Check)

	muxWithTimeout := http.TimeoutHandler(
		mux,
		3*time.Second,
		`{"status":"error","message":"request timeout"}`,
	)

	// =========================================================================
	// 5. Server
	// =========================================================================
	ln, err := net.Listen("tcp", ":"+port)
	if err != nil {
		slog.Error("failed to bind port", "port", port, "error", err)
		os.Exit(1)
	}
	slog.Info("server ready", "port", port)

	srv := &http.Server{
		Handler:      muxWithTimeout,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		slog.Error("server failed", "error", err)
		os.Exit(1)
	}
}

// getEnv returns the value of key or fallback if not set.
func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

// mustGetEnv returns the value of key or exits if not set.
// Used for required configuration that has no safe default.
func mustGetEnv(key string) string {
	val := os.Getenv(key)
	if val == "" {
		slog.Error("required environment variable not set", "key", key)
		os.Exit(1)
	}
	return val
}
