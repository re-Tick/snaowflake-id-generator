package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"

	"demo-unique-id-generator/config"
	"demo-unique-id-generator/db"
	"demo-unique-id-generator/handler"
	"demo-unique-id-generator/logger"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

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

	if raw := os.Getenv("WORKER_ID"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			panic(fmt.Errorf("invalid WORKER_ID %q: %w", raw, err))
		}
		cfg.Server.WorkerID = id
	}
	if cfg.Server.Port == 0 {
		cfg.Server.Port = 7070
	}

	logger.InitLogger(cfg.Log.Level)
	defer logger.Sync()

	shards, err := db.NewShardRouter(context.Background(), cfg.Databases)
	if err != nil {
		logger.Logger.Fatal("failed to connect to database shards", zap.Error(err))
	}
	defer shards.Close()

	authorHandler := handler.NewAuthorHandler(shards)
	blogHandler := handler.NewBlogHandler(shards)

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":    "ok",
			"worker_id": cfg.Server.WorkerID,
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

	logger.Logger.Info("starting HTTP server",
		zap.String("addr", srv.Addr),
		zap.Int64("worker_id", cfg.Server.WorkerID),
		zap.Int("shards", len(cfg.Databases)),
	)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Logger.Fatal("server failed", zap.Error(err))
	}
}
