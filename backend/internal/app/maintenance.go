package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	maintenanceBatchSize       = 500
	DefaultMaintenanceInterval = time.Hour
)

// CleanupExpiredSessions deletes expired browser sessions in bounded 500-row transactions
// until no expired rows remain.
func (a *App) CleanupExpiredSessions(ctx context.Context) (int64, error) {
	total, err := a.deleteInBatches(ctx, func(tx domain.Tx) (int64, error) {
		return tx.DeleteExpiredSessions(ctx, a.now().UTC(), maintenanceBatchSize)
	})
	if err != nil {
		return total, fmt.Errorf("cleaning expired sessions: %w", err)
	}
	return total, nil
}

// deleteInBatches repeats one bounded delete, each in its own transaction, until a batch is short.
func (a *App) deleteInBatches(ctx context.Context, batch func(domain.Tx) (int64, error)) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		var deleted int64
		err := a.store.InTx(ctx, func(tx domain.Tx) error {
			n, err := batch(tx)
			if err != nil {
				return err
			}
			deleted = n
			return nil
		})
		if err != nil {
			return total, err
		}
		total += deleted
		if deleted < maintenanceBatchSize {
			return total, nil
		}
	}
}

// RunMaintenance runs periodic cleanup on interval until ctx is canceled.
func (a *App) RunMaintenance(ctx context.Context, interval time.Duration, logger *slog.Logger) {
	if interval <= 0 {
		interval = DefaultMaintenanceInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	tasks := []struct {
		name    string
		cleanup func(context.Context) (int64, error)
	}{
		{"expired sessions", a.CleanupExpiredSessions},
		{"expired idempotency keys", a.CleanupExpiredIdempotencyKeys},
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, task := range tasks {
				deleted, err := task.cleanup(ctx)
				switch {
				case logger == nil || ctx.Err() != nil:
				case err != nil:
					logger.Warn("maintenance failed", "task", task.name, "error", err)
				case deleted > 0:
					logger.Info("maintenance cleaned rows", "task", task.name, "deleted", deleted)
				}
			}
		}
	}
}
