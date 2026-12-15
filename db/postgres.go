package db

import (
	"context"
	"fmt"
	"net/url"

	"demo-unique-id-generator/config"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ShardRouter holds connection pools for all PostgreSQL shards.
type ShardRouter struct {
	pools []*pgxpool.Pool
}

// NewShardRouter connects to each configured PostgreSQL shard and pings it.
func NewShardRouter(ctx context.Context, configs []config.DatabaseConfig) (*ShardRouter, error) {
	if len(configs) == 0 {
		return nil, fmt.Errorf("no database shards configured")
	}

	pools := make([]*pgxpool.Pool, 0, len(configs))
	for i, cfg := range configs {
		pool, err := NewPool(ctx, cfg)
		if err != nil {
			for _, p := range pools {
				p.Close()
			}
			return nil, fmt.Errorf("shard %d (%s): %w", i, cfg.Host, err)
		}
		pools = append(pools, pool)
	}

	return &ShardRouter{pools: pools}, nil
}

// NewPool creates a PostgreSQL connection pool and verifies connectivity.
func NewPool(ctx context.Context, cfg config.DatabaseConfig) (*pgxpool.Pool, error) {
	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.Username, cfg.Password),
		Host:     fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
		Path:     cfg.Name,
		RawQuery: "sslmode=disable",
	}

	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	return pool, nil
}

// ShardFor returns the pool responsible for the given shard key.
func (r *ShardRouter) ShardFor(key int64) *pgxpool.Pool {
	idx := key % int64(len(r.pools))
	if idx < 0 {
		idx += int64(len(r.pools))
	}
	return r.pools[idx]
}

// All returns all shard pools.
func (r *ShardRouter) All() []*pgxpool.Pool {
	return r.pools
}

// Close closes all shard connection pools.
func (r *ShardRouter) Close() {
	for _, p := range r.pools {
		p.Close()
	}
}
