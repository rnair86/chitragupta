// Package app implements the application use cases shared by CLI, REST and MCP transports.
package app

import (
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// App coordinates use cases over the domain ports.
type App struct {
	store  domain.Store
	hasher domain.PasswordHasher
	now    func() time.Time
}

// New constructs an App with its required ports.
func New(store domain.Store, hasher domain.PasswordHasher) *App {
	return &App{
		store:  store,
		hasher: hasher,
		now:    func() time.Time { return time.Now().UTC() },
	}
}
