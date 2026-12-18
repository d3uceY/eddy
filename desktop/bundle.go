package main

import (
	"archive/zip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// bundled contains the Rust brain sidecar and (when the packaging step has
// run) the Python runtime + provider bridge. Go's embed puts all of them in
// this one executable; first launch unpacks them to LocalAppData.
//
//go:embed all:bundled
var bundledFS embed.FS

var (
	bundleOnce sync.Once
	bundleDir  string
	bundleErr  error
)

func bundleDigest() (string, bool) {
	h := sha256.New()
	anyFile := false
	_ = fs.WalkDir(bundledFS, "bundled", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, e := bundledFS.ReadFile(path)
		if e != nil {
			return nil
		}
		fmt.Fprintf(h, "%s:%d\n", path, len(b))
		h.Write(b)
		anyFile = true
		return nil
	})
	if !anyFile {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil))[:16], true
}

// ensureBundle extracts the embedded runtime once into a content-addressed
// folder. A marker written last turns an interrupted extraction into a
// retry, not a permanent half-bundle.
func ensureBundle() (string, error) {
	bundleOnce.Do(func() {
		digest, ok := bundleDigest()
		if !ok {
			bundleErr = fmt.Errorf("no bundled runtime assets")
			return
		}
		cache, err := os.UserCacheDir()
		if err != nil {
			bundleErr = err
			return
		}
		root := filepath.Join(cache, "Eddy", "runtime", digest)
		marker := filepath.Join(root, ".ready")
		if _, err := os.Stat(marker); err == nil {
			bundleDir = root
			return
		}
		if err := os.MkdirAll(root, 0o700); err != nil {
			bundleErr = err
			return
		}
		err = fs.WalkDir(bundledFS, "bundled", func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			dest := filepath.Join(root, filepath.FromSlash(path))
			if d.IsDir() {
				return os.MkdirAll(dest, 0o700)
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
				return err
			}
			src, err := bundledFS.Open(path)
			if err != nil {
				return err
			}
			defer src.Close()
			tmp, err := os.CreateTemp(filepath.Dir(dest), ".bundle-*.tmp")
			if err != nil {
				return err
			}
			name := tmp.Name()
			_, cpErr := io.Copy(tmp, src)
			closeErr := tmp.Close()
			if cpErr != nil {
				os.Remove(name)
				return cpErr
			}
			if closeErr != nil {
				os.Remove(name)
				return closeErr
			}
			if err := os.Rename(name, dest); err != nil {
				os.Remove(name)
				if _, st := os.Stat(dest); st == nil {
					return nil
				}
				return err
			}
			return nil
		})
		if err == nil {
			err = expandSitePackages(root)
		}
		if err != nil {
			bundleErr = fmt.Errorf("extract bundled runtime: %w", err)
			return
		}
		_ = os.WriteFile(marker, []byte(digest+"\n"), 0o600)
		bundleDir = root
	})
	return bundleDir, bundleErr
}

// bundledFile returns a path inside the extracted bundle, or empty if the
// bundle does not include that file. It never fails the caller: development
// builds without the Python runtime still work with a system interpreter.
func bundledFile(rel string) string {
	root, err := ensureBundle()
	if err != nil || root == "" {
		return ""
	}
	p := filepath.Join(root, "bundled", filepath.FromSlash(rel))
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

func bundleHasPython() bool {
	return bundledFile("python/python.exe") != "" || bundledFile("python/bin/python3") != ""
}

func bundledPython() string {
	if p := bundledFile("python/python.exe"); p != "" {
		return p
	}
	return bundledFile("python/bin/python3")
}

// bundleSummary is used in diagnostics without exposing environment secrets.
func bundleSummary() string {
	root, err := ensureBundle()
	if err != nil {
		return "no embedded bundle (" + err.Error() + ")"
	}
	return "runtime " + root + "; python=" + strings.TrimSpace(fmt.Sprint(bundleHasPython()))
}

// expandSitePackages unpacks the compressed site-packages archive used to keep
// the embedded runtime small. The zip is deleted after a complete extraction
// so a later retry of an interrupted run starts from the embedded copy again.
func expandSitePackages(root string) error {
	zipPath := filepath.Join(root, "bundled", "python", "Lib", "site-packages.zip")
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	dest := strings.TrimSuffix(zipPath, ".zip")
	ok := false
	defer func() {
		if !ok {
			_ = zr.Close()
		}
	}()
	for _, f := range zr.File {
		rel := filepath.Clean(filepath.FromSlash(f.Name))
		if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
			return fmt.Errorf("zip entry escapes site-packages: %q", f.Name)
		}
		target := filepath.Join(dest, rel)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		tmp, err := os.CreateTemp(filepath.Dir(target), ".bundle-*.tmp")
		if err != nil {
			rc.Close()
			return err
		}
		name := tmp.Name()
		_, cpErr := io.Copy(tmp, rc)
		rc.Close()
		closeErr := tmp.Close()
		if cpErr != nil {
			os.Remove(name)
			return cpErr
		}
		if closeErr != nil {
			os.Remove(name)
			return closeErr
		}
		if err := os.Rename(name, target); err != nil {
			os.Remove(name)
			return err
		}
	}
	if err := zr.Close(); err != nil {
		return err
	}
	ok = true
	if err := os.Remove(zipPath); err != nil {
		return err
	}
	return nil
}
