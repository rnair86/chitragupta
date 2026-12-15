package typst

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestFontFingerprintHashesSortedPathsAndContents(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"b/Two.OTF": "two", "a/One.ttf": "one", "c.ttc": "three", "d.otc": "four",
		"a/LICENSE.txt": "not a font",
	})
	list := ""
	for _, f := range [][2]string{{"a/One.ttf", "one"}, {"b/Two.OTF", "two"}, {"c.ttc", "three"}, {"d.otc", "four"}} {
		list += fmt.Sprintf("%s\x00%x\n", f[0], sha256.Sum256([]byte(f[1])))
	}
	sum := sha256.Sum256([]byte(list))
	got, err := fontFingerprint(dir)
	if want := hex.EncodeToString(sum[:]); err != nil || got != want {
		t.Errorf("fingerprint = %s, %v; want %s", got, err, want)
	}
}

func TestFontFingerprintChangesWithAnyFontFile(t *testing.T) {
	base := map[string]string{"a.ttf": "one"}
	before, err := fontFingerprint(writeFiles(t, base))
	if err != nil {
		t.Fatal(err)
	}
	for name, files := range map[string]map[string]string{
		"content": {"a.ttf": "uno"},
		"name":    {"b.ttf": "one"},
		"added":   {"a.ttf": "one", "b.ttf": "two"},
	} {
		if got, err := fontFingerprint(writeFiles(t, files)); err != nil || got == before {
			t.Errorf("%s: fingerprint unchanged (%v)", name, err)
		}
	}
}

func TestFontFingerprintNeedsFonts(t *testing.T) {
	for _, dir := range []string{writeFiles(t, map[string]string{"LICENSE.txt": "x"}), filepath.Join(t.TempDir(), "none")} {
		if got, err := fontFingerprint(dir); err == nil {
			t.Errorf("fingerprint of %s = %s, want an error", dir, got)
		}
	}
}
