package typst

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func legacyFingerprint(files map[string]string) string {
	var names []string
	for name := range files {
		if slices.Contains(fontExtensions, strings.ToLower(filepath.Ext(name))) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var list strings.Builder
	for _, name := range names {
		fmt.Fprintf(&list, "%s\x00%x\n", name, sha256.Sum256([]byte(files[name])))
	}
	sum := sha256.Sum256([]byte(list.String()))
	return hex.EncodeToString(sum[:])
}

func TestFontFingerprintHashesSortedPathsAndContents(t *testing.T) {
	files := map[string]string{
		"b/Two.OTF": "two", "a/One.ttf": "one", "c.ttc": "three", "d.otc": "four",
		"a/LICENSE.txt": "not a font",
	}
	got, err := fontFingerprint(writeFiles(t, files), "")
	if want := legacyFingerprint(files); err != nil || got != want {
		t.Errorf("fingerprint = %s, %v; want %s", got, err, want)
	}
}

func TestFontFingerprintChangesWithAnyFontFile(t *testing.T) {
	base := map[string]string{"a.ttf": "one"}
	before, err := fontFingerprint(writeFiles(t, base), "")
	if err != nil {
		t.Fatal(err)
	}
	for name, files := range map[string]map[string]string{
		"content": {"a.ttf": "uno"},
		"name":    {"b.ttf": "one"},
		"added":   {"a.ttf": "one", "b.ttf": "two"},
	} {
		if got, err := fontFingerprint(writeFiles(t, files), ""); err != nil || got == before {
			t.Errorf("%s: fingerprint unchanged (%v)", name, err)
		}
	}
}

func TestFontFingerprintNeedsFonts(t *testing.T) {
	for _, dir := range []string{writeFiles(t, map[string]string{"LICENSE.txt": "x"}), filepath.Join(t.TempDir(), "none")} {
		if got, err := fontFingerprint(dir, ""); err == nil {
			t.Errorf("fingerprint of %s = %s, want an error", dir, got)
		}
	}
}

func TestFontFingerprintUnchangedWhenCustomFontsAreAbsent(t *testing.T) {
	bundledFiles := map[string]string{"a/One.ttf": "one", "b/Two.otf": "two"}
	dir := writeFiles(t, bundledFiles)
	want := legacyFingerprint(bundledFiles)
	notADirectory := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(notADirectory, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, custom := range map[string]string{
		"unset":         "",
		"missing":       filepath.Join(t.TempDir(), "missing"),
		"empty dir":     t.TempDir(),
		"no font files": writeFiles(t, map[string]string{"LICENSE.txt": "x", "nested/README": "y"}),
		"not a dir":     notADirectory,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := fontFingerprint(dir, custom)
			if err != nil || got != want {
				t.Errorf("fingerprint = %s, %v; want the bundled-only %s", got, err, want)
			}
		})
	}
}

func TestFontFingerprintIncludesCustomFonts(t *testing.T) {
	bundledDir := writeFiles(t, map[string]string{"a/One.ttf": "one"})
	base, err := fontFingerprint(bundledDir, "")
	if err != nil {
		t.Fatal(err)
	}

	// The same relative path and bytes in the custom directory still changes the fingerprint.
	if got, err := fontFingerprint(bundledDir, writeFiles(t, map[string]string{"a/One.ttf": "one"})); err != nil || got == base {
		t.Errorf("a custom copy left the fingerprint unchanged: %s, %v", got, err)
	}

	customDir := writeFiles(t, map[string]string{"nested/Custom.otf": "custom-one", "Custom.ttc": "custom-two"})
	withCustom, err := fontFingerprint(bundledDir, customDir)
	if err != nil || withCustom == base {
		t.Fatalf("custom fonts: fingerprint = %s, %v; want change from %s", withCustom, err, base)
	}

	link := filepath.Join(t.TempDir(), "fonts-link")
	if err := os.Symlink(customDir, link); err != nil {
		t.Logf("skipping symlink fingerprint check: %v", err)
	} else if linked, err := fontFingerprint(bundledDir, link); err != nil || linked != withCustom {
		t.Errorf("fingerprint through symlink = %s, %v; want %s", linked, err, withCustom)
	}

	for name, files := range map[string]map[string]string{
		"content changed": {"nested/Custom.otf": "changed", "Custom.ttc": "custom-two"},
		"font added":      {"nested/Custom.otf": "custom-one", "Custom.ttc": "custom-two", "Extra.ttf": "three"},
		"font removed":    {"nested/Custom.otf": "custom-one"},
		"renamed":         {"nested/Renamed.otf": "custom-one", "Custom.ttc": "custom-two"},
	} {
		t.Run(name, func(t *testing.T) {
			if changed, err := fontFingerprint(bundledDir, writeFiles(t, files)); err != nil || changed == withCustom {
				t.Errorf("fingerprint = %s, %v; want change from %s", changed, err, withCustom)
			}
		})
	}
}
