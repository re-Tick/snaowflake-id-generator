package db

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const maxWorkerID = (1 << 5) - 1 // 5-bit server/worker ID: 0..31

// RegisterServer claims an inactive server row (or inserts a new one) on the
// primary registry database and returns (serverID, workerID).
func RegisterServer(ctx context.Context, pool *pgxpool.Pool, serviceName string) (int64, int64, error) {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "unknown"
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("begin server registration tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var serverID int64
	err = tx.QueryRow(ctx, `
		SELECT id
		FROM servers
		WHERE active = FALSE AND service_name = $1
		ORDER BY id
		LIMIT 1
		FOR UPDATE SKIP LOCKED
	`, serviceName).Scan(&serverID)

	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `
			INSERT INTO servers (name, service_name, active)
			VALUES ($1, $2, TRUE)
			RETURNING id
		`, hostname, serviceName).Scan(&serverID)
	} else if err == nil {
		_, err = tx.Exec(ctx, `
			UPDATE servers
			SET active = TRUE, name = $1, last_heartbeat = NOW()
			WHERE id = $2
		`, hostname, serverID)
	}
	if err != nil {
		return 0, 0, fmt.Errorf("register server row: %w", err)
	}

	workerID := serverID - 1
	if workerID < 0 || workerID > maxWorkerID {
		return 0, 0, fmt.Errorf("worker id %d (from server id %d) exceeds 5-bit range 0..%d", workerID, serverID, maxWorkerID)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, 0, fmt.Errorf("commit server registration tx: %w", err)
	}

	return serverID, workerID, nil
}

// ReleaseServer marks the server row inactive on graceful shutdown so another
// instance can reuse its ID.
func ReleaseServer(ctx context.Context, pool *pgxpool.Pool, serverID int64) error {
	if _, err := pool.Exec(ctx, `UPDATE servers SET active = FALSE WHERE id = $1`, serverID); err != nil {
		return fmt.Errorf("release server id %d: %w", serverID, err)
	}
	return nil
}
