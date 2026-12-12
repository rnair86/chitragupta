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
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		var deleted int64
		err := a.store.InTx(ctx, func(tx domain.Tx) error {
			n, err := tx.DeleteExpiredSessions(ctx, a.now().UTC(), maintenanceBatchSize)
			if err != nil {
				return err
			}
			deleted = n
			return nil
		})
		if err != nil {
			return total, fmt.Errorf("cleaning expired sessions: %w", err)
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

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			deleted, err := a.CleanupExpiredSessions(ctx)
			if err != nil {
				if ctx.Err() == nil && logger != nil {
					logger.Warn("session maintenance failed", "error", err)
				}
				continue
			}
			if deleted > 0 && logger != nil {
				logger.Info("expired sessions cleaned", "deleted", deleted)
			}
		}
	}
}
