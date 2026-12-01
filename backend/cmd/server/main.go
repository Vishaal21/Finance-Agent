package main

import (
	"context"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"portfoliolens/backend/internal/broker/angelone"
	"portfoliolens/backend/internal/config"
	"portfoliolens/backend/internal/controller"
	"portfoliolens/backend/internal/repository"
	"portfoliolens/backend/internal/service"
)

func main() {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatal("Could not load the backend .env. Check its syntax and file permissions.")
	}
	cfg := config.Load()
	router := controller.NewRouter(service.Health{})
	research := service.NewResearch().WithMarketNews(os.Getenv("TAVILY_API_KEY"))
	controller.RegisterResearchRoutes(router, research)
	groqKey := os.Getenv("GROQ_API_KEY")
	questions := service.NewQuestions(research, service.NewGroq(groqKey))
	controller.RegisterSpeechRoutes(router, cfg.Address, service.NewPiperSpeech(os.Getenv("PIPER_BINARY"), os.Getenv("PIPER_VOICE")))
	controller.RegisterTranscriptionRoute(router, cfg.Address, service.NewGroqTranscription(groqKey))
	client := angelone.NewClient(angelone.Config{
		APIKey: os.Getenv("ANGEL_ONE_API_KEY"), LocalIP: os.Getenv("ANGEL_ONE_LOCAL_IP"),
		PublicIP: os.Getenv("ANGEL_ONE_PUBLIC_IP"), MACAddress: os.Getenv("ANGEL_ONE_MAC_ADDRESS"),
	})
	var accounts *service.Accounts
	if databaseURL := os.Getenv("DATABASE_URL"); databaseURL != "" {
		if !controller.IsLoopbackAddress(cfg.Address) {
			log.Fatal("Postgres account mode requires a loopback HTTP address")
		}
		key, err := base64.StdEncoding.DecodeString(os.Getenv("PORTFOLIO_LENS_ENCRYPTION_KEY"))
		if err != nil || len(key) != 32 {
			log.Fatal("Set PORTFOLIO_LENS_ENCRYPTION_KEY to a base64-encoded 32-byte key")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		repo, err := repository.Open(ctx, databaseURL, key)
		cancel()
		clear(key)
		if err != nil {
			log.Fatal("Could not open Portfolio Lens Postgres repository: ", err)
		}
		defer repo.Close()
		accounts, err = service.NewAccounts(repo)
		if err != nil {
			log.Fatal("Could not initialize Portfolio Lens accounts")
		}
	}
	if err := controller.RegisterAccountRoutes(router, accounts, client, cfg.Address, questions); err != nil {
		log.Fatal("Could not initialize signed account sessions")
	}
	if frontendDir := os.Getenv("FRONTEND_DIST_DIR"); frontendDir != "" {
		router.Handle("/", http.FileServer(http.Dir(frontendDir)))
	}
	server := &http.Server{
		Addr:              cfg.Address,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	stopped := make(chan struct{})
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("Server shutdown: %v", err)
			_ = server.Close()
		}
		close(stopped)
	}()
	log.Printf("Portfolio Lens API listening on %s", cfg.Address)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-stopped
}
