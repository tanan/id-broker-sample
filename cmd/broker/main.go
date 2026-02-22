package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tanan/id-broker-sample/id-broker/database"
	"github.com/tanan/id-broker-sample/id-broker/database/uow"
	"github.com/tanan/id-broker-sample/id-broker/handler"
	api "github.com/tanan/id-broker-sample/id-broker/handler/generated"
	"github.com/tanan/id-broker-sample/id-broker/hydra"
	"github.com/tanan/id-broker-sample/id-broker/kratos"
	"github.com/tanan/id-broker-sample/id-broker/service"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// DB 接続
	dsn := envOrDefault("DATABASE_URL", "postgres://broker:broker@localhost:5432/broker_db?sslmode=disable")
	db, err := database.Open(dsn)
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}

	// Kratos クライアント初期化
	kratosAdminURL := envOrDefault("KRATOS_ADMIN_URL", "http://localhost:4434")
	kratosPublicURL := envOrDefault("KRATOS_PUBLIC_URL", "http://localhost:4433")
	kratosClient := kratos.NewClient(kratosAdminURL, kratosPublicURL)

	// Hydra クライアント初期化
	hydraAdminURL := envOrDefault("HYDRA_ADMIN_URL", "http://localhost:4445")
	hydraClient := hydra.NewClient(hydraAdminURL)

	// UnitOfWork 初期化
	unitOfWork := uow.NewUnitOfWork(db)

	// State エンコーダー初期化 (外部 IdP コールバック用 HMAC 署名鍵)
	stateSecret := envOrDefault("STATE_SECRET", "default-dev-secret-change-in-production")
	stateEncoder := service.NewStateEncoder(stateSecret)

	// Service 初期化
	userService := service.NewUserService(unitOfWork, kratosClient)
	authService := service.NewAuthService(unitOfWork, kratosClient, hydraClient, stateEncoder)
	consentService := service.NewConsentService(unitOfWork, hydraClient)

	// Handler 初期化
	h := handler.NewHandler(userService, authService, consentService)

	// ogen Server 作成
	ogenServer, err := api.NewServer(h)
	if err != nil {
		log.Fatalf("Failed to create ogen server: %v", err)
	}

	port := envOrDefault("PORT", "8080")
	srv := &http.Server{
		Addr:         fmt.Sprintf(":%s", port),
		Handler:      ogenServer,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Starting ID Broker on :%s", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("Shutdown error: %v", err)
	}
}

func envOrDefault(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}
