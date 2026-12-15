package typst

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// On Windows Typst is the helper's child, so a timeout has to end the grandchild too.
func TestTimeoutKillsTheWholeTree(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "survived")
	t.Setenv("CHITRAGUPTA_TEST_MARKER", marker)
	cfg := fake(t, "parent")
	cfg.Timeout = time.Second
	_, err := render(t, cfg, input())
	assertCategory(t, err, domain.RenderTimeout)
	time.Sleep(3 * time.Second)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the helper's child outlived the timeout")
	}
}
