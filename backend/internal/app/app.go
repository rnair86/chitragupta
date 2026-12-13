// Package app implements the application use cases shared by CLI, REST and MCP transports.
package app

import (
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	DefaultSessionTTL      = 720 * time.Hour
	DefaultProfileTokenTTL = 24 * time.Hour
	DefaultLoginRate       = 5
)

// Options configures optional runtime parameters for App.
type Options struct {
	SessionTTL      time.Duration
	ProfileTokenTTL time.Duration
	LoginRate       int
}

// App coordinates use cases over the domain ports.
type App struct {
	store             domain.Store
	hasher            domain.PasswordHasher
	now               func() time.Time
	sessionTTL        time.Duration
	profileTokenTTL   time.Duration
	loginIPThrottle   *Throttle
	loginUserThrottle *Throttle
}

// New constructs an App with its required ports and default options.
func New(store domain.Store, hasher domain.PasswordHasher) *App {
	return NewWithOptions(store, hasher, Options{})
}

// NewWithOptions constructs an App with explicit runtime options.
func NewWithOptions(store domain.Store, hasher domain.PasswordHasher, opts Options) *App {
	sessionTTL := opts.SessionTTL
	if sessionTTL <= 0 {
		sessionTTL = DefaultSessionTTL
	}
	profileTokenTTL := opts.ProfileTokenTTL
	if profileTokenTTL <= 0 {
		profileTokenTTL = DefaultProfileTokenTTL
	}
	loginRate := opts.LoginRate
	if loginRate <= 0 {
		loginRate = DefaultLoginRate
	}
	a := &App{
		store:           store,
		hasher:          hasher,
		now:             time.Now,
		sessionTTL:      sessionTTL,
		profileTokenTTL: profileTokenTTL,
	}
	clock := func() time.Time { return a.now() }
	a.loginIPThrottle = NewThrottle(loginRate, defaultThrottleCapacity, clock)
	a.loginUserThrottle = NewThrottle(loginRate, defaultThrottleCapacity, clock)
	return a
}

// SessionTTL returns the configured session lifetime.
func (a *App) SessionTTL() time.Duration {
	return a.sessionTTL
}

// ProfileTokenTTL returns the configured default and maximum lifetime for tokens with profile:write.
func (a *App) ProfileTokenTTL() time.Duration {
	return a.profileTokenTTL
}
