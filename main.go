package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"demo-unique-id-generator/config"
	"demo-unique-id-generator/db"
	"demo-unique-id-generator/handler"
	"demo-unique-id-generator/logger"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

const serviceName = "blog-service"

func main() {
	viper.SetConfigName("server")
	viper.SetConfigType("yaml")
	viper.AddConfigPath("./config")

	if err := viper.ReadInConfig(); err != nil {
		panic(err)
	}

	var cfg config.Config
	if err := viper.Unmarshal(&cfg); err != nil {
		panic(err)
	}
	if cfg.Server.Port == 0 {
		cfg.Server.Port = 7070
	}

	logger.InitLogger(cfg.Log.Level)
	defer logger.Sync()

	config.Conf = &cfg

	if cfg.Server.DatacenterID < 0 || cfg.Server.DatacenterID > 31 {
		logger.Logger.Fatal("datacenter_id must be in 5-bit range 0..31",
			zap.Int64("datacenter_id", cfg.Server.DatacenterID),
		)
	}

	shards, err := db.NewShardRouter(context.Background(), cfg.Databases)
	if err != nil {
		logger.Logger.Fatal("failed to connect to database shards", zap.Error(err))
	}
	defer shards.Close()

	primaryPool := shards.ShardFor(0)
	serverID, workerID, err := db.RegisterServer(context.Background(), primaryPool, serviceName)
	if err != nil {
		logger.Logger.Fatal("failed to register server id", zap.Error(err))
	}
	cfg.Server.WorkerID = workerID

	authorHandler := handler.NewAuthorHandler(shards)
	blogHandler := handler.NewBlogHandler(shards)

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":        "ok",
			"server_id":     serverID,
			"worker_id":     cfg.Server.WorkerID,
			"datacenter_id": cfg.Server.DatacenterID,
		})
	})

	r.Route("/authors", func(r chi.Router) {
		r.Post("/", authorHandler.Create)
		r.Get("/", authorHandler.List)
		r.Get("/{id}", authorHandler.Get)
		r.Put("/{id}", authorHandler.Update)
		r.Delete("/{id}", authorHandler.Delete)
	})

	r.Route("/blogs", func(r chi.Router) {
		r.Post("/", blogHandler.Create)
		r.Get("/", blogHandler.List)
		r.Get("/{id}", blogHandler.Get)
		r.Put("/{id}", blogHandler.Update)
		r.Delete("/{id}", blogHandler.Delete)
	})

	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Server.Port),
		Handler: r,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Logger.Info("starting HTTP server",
			zap.String("addr", srv.Addr),
			zap.Int64("server_id", serverID),
			zap.Int64("worker_id", cfg.Server.WorkerID),
			zap.Int64("datacenter_id", cfg.Server.DatacenterID),
			zap.Int("shards", len(cfg.Databases)),
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Logger.Fatal("server failed", zap.Error(err))
		}
	}()

	<-ctx.Done()
	logger.Logger.Info("shutting down server", zap.Int64("server_id", serverID))

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Logger.Error("http shutdown error", zap.Error(err))
	}
	if err := db.ReleaseServer(shutdownCtx, primaryPool, serverID); err != nil {
		logger.Logger.Error("failed to release server id", zap.Error(err))
	}
}
