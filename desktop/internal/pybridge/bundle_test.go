package pybridge

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// The packaged runtime stores site-packages as a zip which the app expands on
// first launch. These tests start the source-tree Python directly, so expand it
// for the test process (and remove it again afterwards).
func TestMain(m *testing.M) {
	base, _ := filepath.Abs("../..")
	site := filepath.Join(base, "bundled", "python", "Lib", "site-packages")
	zipPath := site + ".zip"
	expanded := false
	if _, err := os.Stat(site); os.IsNotExist(err) {
		if _, zerr := os.Stat(zipPath); zerr == nil {
			if err := unzipTo(zipPath, site); err != nil {
				panic(err)
			}
			expanded = true
		}
	}
	code := m.Run()
	if expanded {
		_ = os.RemoveAll(site)
	}
	os.Exit(code)
}

func unzipTo(zipPath, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		target := filepath.Join(dest, filepath.FromSlash(f.Name))
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(target, 0o700)
			continue
		}
		_ = os.MkdirAll(filepath.Dir(target), 0o700)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return err
		}
		_, cpErr := io.Copy(out, rc)
		rc.Close()
		closeErr := out.Close()
		if cpErr != nil {
			return cpErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
