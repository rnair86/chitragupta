// Package app implements the application use cases shared by CLI, REST and MCP transports.
package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	DefaultSessionTTL      = 720 * time.Hour
	DefaultProfileTokenTTL = 24 * time.Hour
	DefaultLoginRate       = 5
	DefaultWriteRate       = 60
	DefaultRenderRate      = 30
	DefaultRenderQueue     = 8
	DefaultRenderWorkers   = 2
	DefaultLinkTTL         = 15 * time.Minute
	// DefaultDownloadSlots bounds PDFs held in memory for open downloads at once (20 MB each at most).
	DefaultDownloadSlots = 8
)

// Options configures optional runtime parameters for App.
type Options struct {
	SessionTTL      time.Duration
	ProfileTokenTTL time.Duration
	LoginRate       int
	WriteRate       int
	IdempotencyTTL  time.Duration
	RenderRate      int
	RenderQueue     int
	RenderWorkers   int
	LinkTTL         time.Duration
	DownloadSlots   int
	// Renderer compiles exports; without one, Export fails.
	Renderer domain.Renderer
	// BaseURL is the normalized scheme and host that signed links start with.
	BaseURL string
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
	writeThrottle     *Throttle
	idempotencyTTL    time.Duration
	renderThrottle    *Throttle
	admission         *admission
	// transfers has one token per open PDF download.
	transfers  chan struct{}
	linkTTL    time.Duration
	renderer   domain.Renderer
	baseURL    string
	signingKey []byte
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
	writeRate := opts.WriteRate
	if writeRate <= 0 {
		writeRate = DefaultWriteRate
	}
	idempotencyTTL := opts.IdempotencyTTL
	if idempotencyTTL <= 0 {
		idempotencyTTL = DefaultIdempotencyTTL
	}
	renderRate := opts.RenderRate
	if renderRate <= 0 {
		renderRate = DefaultRenderRate
	}
	renderQueue := opts.RenderQueue
	if renderQueue <= 0 {
		renderQueue = DefaultRenderQueue
	}
	renderWorkers := opts.RenderWorkers
	if renderWorkers <= 0 {
		renderWorkers = DefaultRenderWorkers
	}
	downloadSlots := opts.DownloadSlots
	if downloadSlots <= 0 {
		downloadSlots = DefaultDownloadSlots
	}
	linkTTL := opts.LinkTTL
	if linkTTL <= 0 {
		linkTTL = DefaultLinkTTL
	}
	a := &App{
		store:           store,
		hasher:          hasher,
		now:             time.Now,
		sessionTTL:      sessionTTL,
		profileTokenTTL: profileTokenTTL,
		idempotencyTTL:  idempotencyTTL,
		admission:       newAdmission(renderWorkers, renderQueue),
		linkTTL:         linkTTL,
		transfers:       make(chan struct{}, downloadSlots),
		renderer:        opts.Renderer,
		baseURL:         strings.TrimRight(opts.BaseURL, "/"),
	}
	clock := func() time.Time { return a.now() }
	a.loginIPThrottle = NewThrottle(loginRate, defaultThrottleCapacity, clock)
	a.loginUserThrottle = NewThrottle(loginRate, defaultThrottleCapacity, clock)
	a.writeThrottle = NewThrottle(writeRate, defaultThrottleCapacity, clock)
	a.renderThrottle = NewThrottle(renderRate, defaultThrottleCapacity, clock)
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

// ListFonts returns the font families available to templates, sorted by family.
func (a *App) ListFonts(ctx context.Context) ([]domain.FontFamily, error) {
	if a.renderer == nil {
		return nil, errors.New("listing fonts: no renderer is configured")
	}
	fonts, err := a.renderer.Fonts(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing fonts: %w", err)
	}
	return fonts, nil
}
