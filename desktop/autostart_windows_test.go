//go:build windows

package main

import (
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestRunEntryIsWrittenAndRemoved(t *testing.T) {
	path := fmt.Sprintf("Software\\EddyPortTest\\%d", os.Getpid())
	if _, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE); err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, path)
	exe := "C:\\Program Files\\Eddy\\eddy.exe"
	if err := setRunEntry(path, "EddyTest", exe, true); err != nil {
		t.Fatal(err)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := k.GetStringValue("EddyTest")
	k.Close()
	if err != nil {
		t.Fatal(err)
	}
	if got != "\""+exe+"\"" {
		t.Fatalf("Run value = %q", got)
	}
	if err := setRunEntry(path, "EddyTest", exe, false); err != nil {
		t.Fatal(err)
	}
	k, _ = registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	_, _, err = k.GetStringValue("EddyTest")
	k.Close()
	if err == nil {
		t.Fatal("Run value still present after disable")
	}
}
