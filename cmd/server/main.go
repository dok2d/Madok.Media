package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dok/streaming-media-service/internal/config"
	"github.com/dok/streaming-media-service/internal/db"
	"github.com/dok/streaming-media-service/internal/handler"
	"github.com/dok/streaming-media-service/internal/logging"
	"github.com/dok/streaming-media-service/internal/scanner"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func main() {
	cfg := config.Load()

	log := logging.New(cfg.LogLevel)

	ctx := context.Background()

	appDB, err := db.New(ctx, cfg.DatabaseURL, log)
	if err != nil {
		log.Error("failed to initialize database", "error", err)
		os.Exit(1)
	}
	defer appDB.Close()

	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(middleware.RealIP)
	router.Use(logging.Middleware(log))
	router.Use(middleware.Recoverer)
	router.Use(middleware.Timeout(60 * time.Second))

	rh := handler.NewHealthHandler(appDB.Pool(), log)
	router.Get("/healthz", rh.Healthz)
	router.Get("/readyz", rh.Readyz)

	// ── Scanner engine (stage 03) ────────────────────────────────
	scanCfg := scanner.Config{
		AudioRoot: cfg.MediaAudioRoot,
		VideoRoot: cfg.MediaVideoRoot,
		Workers:   cfg.ScanWorkers,
		Interval:  cfg.ScanInterval,
	}

	engine, err := scanner.NewEngine(scanCfg, appDB.Pool(), log)
	if err != nil {
		log.Warn("scanner engine init failed", "error", err)
	} else {
		scannerHandler := scanner.NewHandler(engine, log)
		router.Group(func(r chi.Router) {
			r.Get("/api/v1/admin/scan/status", scannerHandler.Status)
			r.Post("/api/v1/admin/scan/start", scannerHandler.Start)
		})
		engine.Start(ctx)
		log.Info("media scanner started", "interval", cfg.ScanInterval.String())
	}

	addr := cfg.ListenAddr
	if addr == "" {
		addr = ":8080"
	}

	srv := &http.Server{
		Addr:    addr,
		Handler: router,
	}

	go func() {
		log.Info("starting http server", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, syscall.SIGINT)
	sig := <-quit

	log.Info("shutting down server", "signal", sig)

	ctx2, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Stop the media scanner before shutting down HTTP
	if engine != nil {
		engine.Stop()
		log.Info("scanner stopped")
	}

	if err := srv.Shutdown(ctx2); err != nil {
		log.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}

	log.Info("server stopped")
}
