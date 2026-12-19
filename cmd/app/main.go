package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/VsemoGosi-Adventure/events/internal/config"
	"github.com/VsemoGosi-Adventure/events/internal/consumer"
	"github.com/VsemoGosi-Adventure/events/internal/delivery/http/middleware"
	v1 "github.com/VsemoGosi-Adventure/events/internal/delivery/http/v1"
	"github.com/VsemoGosi-Adventure/events/internal/service"
	"github.com/VsemoGosi-Adventure/events/internal/storage"
	"github.com/VsemoGosi-Adventure/events/internal/storage/postgres"
	"github.com/gin-gonic/gin"
	"github.com/segmentio/kafka-go"
)

// @title          Avantyura Events Service API
// @version        1.0
// @description    Микросервис управления событиями и гео-поиском.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	cfg, err := config.NewConfig()
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) > 1 && os.Args[1] == "classify-timepad" {
		if err := runCategoryWorker(ctx, cfg); err != nil {
			log.Fatal(err)
		}
		return
	}

	pool, err := postgres.NewPostgresPool(ctx, cfg.PostgresConfig)
	if err != nil {
		log.Fatal(err)
	}

	db := storage.NewStorage(pool)
	defer func() {
		if err := db.Close(); err != nil {
			log.Println("Error of close database connection", err)
		}
	}()
	lifecycleWriter := &kafka.Writer{
		Addr: kafka.TCP(cfg.ConsumerConfig.Brokers...), Topic: "event.finished",
		Balancer: &kafka.Hash{}, RequiredAcks: kafka.RequireAll, AllowAutoTopicCreation: true,
	}
	defer lifecycleWriter.Close()
	go runEventLifecycle(ctx, db, lifecycleWriter)
	var recipients service.RecipientLookup
	if cfg.NotificationTopic != "" {
		if cfg.TimepadNotificationRadius < 100 || cfg.TimepadNotificationRadius > 10000 {
			log.Fatal("TIMEPAD_NOTIFICATION_RADIUS_METERS must be between 100 and 10000")
		}
		recipients = service.NearbyRecipients(&http.Client{Timeout: 4 * time.Second}, cfg.PersonalURL)
		db.EnableNewTimepadNotifications()
		writer := &kafka.Writer{Addr: kafka.TCP(cfg.ConsumerConfig.Brokers...), Topic: cfg.NotificationTopic,
			Balancer: &kafka.Hash{}, RequiredAcks: kafka.RequireAll}
		defer writer.Close()
		go runNotificationOutbox(ctx, db, writer)
		go runEventReminders(ctx, db)
		go runTimepadNotifications(ctx, db, cfg.TimepadNotificationRadius, recipients)
	}
	eventService := service.NewEventService(db, recipients)
	eventHandler := v1.NewEventHandler(eventService)
	eventConsumer := consumer.NewConsumer(cfg.ConsumerConfig, db)
	defer func() {
		if err := eventConsumer.Close(); err != nil {
			slog.Error("close event consumer failed", "error", err)
		}
	}()
	go func() {
		if err := eventConsumer.Run(ctx); err != nil {
			slog.Error("event consumer stopped", "error", err)
			stop()
		}
	}()

	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(middleware.RequestID())
	router.Use(middleware.SlogLogger())

	eventHandler.RegisterRoutes(router)

	port := "8080"
	slog.Info("starting events-service", slog.String("port", port))
	server := &http.Server{Addr: ":" + port, Handler: router}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			slog.Error("server shutdown failed", "error", err)
		}
	}()
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server stopped with error", slog.Any("error", err))
		log.Fatalf("server stopped: %v", err)
	}
}

func runNotificationOutbox(ctx context.Context, db *storage.Storage, writer *kafka.Writer) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	publish := func(ctx context.Context, recipient string, payload []byte) error {
		return writer.WriteMessages(ctx, kafka.Message{Key: []byte(recipient), Value: payload})
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for ctx.Err() == nil {
				more, err := db.PublishNotification(ctx, publish)
				if err != nil {
					slog.Error("publish event notification", "error", err)
					break
				}
				if !more {
					break
				}
			}
		}
	}
}

func runEventReminders(ctx context.Context, store *storage.Storage) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := store.Queries.QueueEventReminders(ctx); err != nil && ctx.Err() == nil {
			slog.Error("enqueue event reminders", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
