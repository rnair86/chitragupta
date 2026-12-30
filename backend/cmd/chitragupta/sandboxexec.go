package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/rnair86/chitragupta/backend/internal/adapters/typst"
	"github.com/rnair86/chitragupta/backend/internal/sandbox"
)

// sandboxExecCommand is hidden: only the renderer runs it (design 7.3).
const sandboxExecCommand = "sandbox-exec"

// sandboxExec runs Typst under the sandbox. Typst writes to the process's own stdout.
func sandboxExec(args []string, stderr io.Writer) int {
	return sandbox.Main(args, os.Environ(), stderr)
}

// newRenderer points the renderer at this binary's helper and reports what it will render with.
// A missing toolchain costs rendering and document saves, which check fonts, so the server still starts.
func newRenderer(ctx context.Context, cfg typst.Config, logger *slog.Logger) (*typst.Renderer, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("finding this binary for the render sandbox: %w", err)
	}
	cfg.HelperPath, cfg.HelperArgs, cfg.Logger = self, []string{sandboxExecCommand}, logger
	renderer := typst.New(cfg)
	if toolchain, err := renderer.Toolchain(ctx); err != nil {
		logger.Warn("PDF rendering is unavailable", "error", err)
	} else {
		logger.Info("renderer ready", "typst_version", toolchain.TypstVersion, "font_fingerprint", toolchain.FontFingerprint)
		if fonts, err := renderer.Fonts(ctx); err != nil {
			logger.Warn("discovering fonts failed", "error", err)
		} else {
			logger.Info("discovered fonts", "count", len(fonts))
		}
	}
	return renderer, nil
}
