package typst

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var fontExtensions = []string{".otc", ".otf", ".ttc", ".ttf"}

// fontFingerprint is the SHA-256 of the sorted (relative path, SHA-256) list of every font file
// under dir (design 7.4). Linked directories are not followed; the bundled fonts have none.
func fontFingerprint(dir string) (string, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("reading the font directory: %w", err)
	}
	var names []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !slices.Contains(fontExtensions, strings.ToLower(filepath.Ext(path))) {
			return err
		}
		rel, err := filepath.Rel(root, path)
		names = append(names, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		return "", fmt.Errorf("reading the font directory: %w", err)
	}
	if len(names) == 0 {
		return "", fmt.Errorf("no font files in %s", dir)
	}
	slices.Sort(names)
	list := sha256.New()
	for _, name := range names {
		sum, err := fileSum(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			return "", fmt.Errorf("hashing a font: %w", err)
		}
		fmt.Fprintf(list, "%s\x00%x\n", name, sum)
	}
	return fmt.Sprintf("%x", list.Sum(nil)), nil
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
