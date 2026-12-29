package typst

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var fontExtensions = []string{".otc", ".otf", ".ttc", ".ttf"}

// fontSet is the resolved font path and fingerprint the renderer reads: the bundled directory
// and, when present, the symlink-resolved custom directory.
type fontSet struct {
	paths       []string // --font-path values, bundled first, then custom when present
	customDir   string   // resolved custom directory, "" when absent
	fingerprint string
}

// resolveFontSet validates the bundled fonts and includes custom fonts when they contain any.
// A missing or empty custom directory is absent, so the bundled-only fingerprint stays unchanged.
func resolveFontSet(bundledDir, customDir string) (fontSet, error) {
	bundledRoot, bundledNames, err := fontFiles(bundledDir, false)
	if err != nil {
		return fontSet{}, err
	}
	if len(bundledNames) == 0 {
		return fontSet{}, fmt.Errorf("no font files in %s", bundledDir)
	}
	customRoot, customNames, err := fontFiles(customDir, true)
	if err != nil {
		return fontSet{}, err
	}
	set := fontSet{paths: []string{bundledDir}}
	if len(customNames) > 0 {
		set.paths = append(set.paths, customRoot)
		set.customDir = customRoot
	}
	if set.fingerprint, err = fingerprintFiles(bundledRoot, bundledNames, customRoot, customNames); err != nil {
		return fontSet{}, err
	}
	return set, nil
}

// fontFiles resolves dir's symlinks and returns its root and sorted slash-separated font file
// paths relative to it. When optional is true, a missing directory or one with no font files
// gives no files and no error.
func fontFiles(dir string, optional bool) (root string, names []string, err error) {
	if dir == "" {
		if optional {
			return "", nil, nil
		}
		return "", nil, fmt.Errorf("reading the font directory: %w", fs.ErrNotExist)
	}
	root, err = filepath.EvalSymlinks(dir)
	if err != nil {
		if optional && errors.Is(err, fs.ErrNotExist) {
			return "", nil, nil
		}
		return "", nil, fmt.Errorf("reading the font directory: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", nil, fmt.Errorf("reading the font directory: %w", err)
	}
	if !info.IsDir() {
		if optional {
			return "", nil, nil
		}
		return "", nil, fmt.Errorf("font path %s is not a directory", dir)
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !slices.Contains(fontExtensions, strings.ToLower(filepath.Ext(path))) {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", nil, fmt.Errorf("reading the font directory: %w", err)
	}
	slices.Sort(names)
	return root, names, nil
}

// fingerprintFiles hashes the sorted (relative path, SHA-256) list of every bundled font file,
// followed by the custom font files when any exist (design 7.4). With no custom fonts the bytes
// hashed are exactly those of the pre-Phase 11 bundled-only fingerprint.
func fingerprintFiles(bundledRoot string, bundledNames []string, customRoot string, customNames []string) (string, error) {
	list := sha256.New()
	for _, name := range bundledNames {
		if err := hashFont(list, bundledRoot, name); err != nil {
			return "", err
		}
	}
	if len(customNames) > 0 {
		fmt.Fprint(list, "\x00custom\x00")
		for _, name := range customNames {
			if err := hashFont(list, customRoot, name); err != nil {
				return "", err
			}
		}
	}
	return fmt.Sprintf("%x", list.Sum(nil)), nil
}

func hashFont(w io.Writer, root, name string) error {
	sum, err := fileSum(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return fmt.Errorf("hashing a font: %w", err)
	}
	fmt.Fprintf(w, "%s\x00%x\n", name, sum)
	return nil
}

// fontFingerprint is the SHA-256 of the sorted (relative path, SHA-256) list of every font file
// under dir, plus the font files under customDir when that directory has any (design 7.4).
func fontFingerprint(dir, customDir string) (string, error) {
	set, err := resolveFontSet(dir, customDir)
	if err != nil {
		return "", err
	}
	return set.fingerprint, nil
}

func fileSum(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}
