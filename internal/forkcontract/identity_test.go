package forkcontract_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"cpa-usage-keeper/internal/version"
)

// fork-requirement: KEEPER-12
func TestCompiledVersionMatchesVersionFile(t *testing.T) {
	value, err := os.ReadFile(filepath.Join("..", "..", "VERSION"))
	must(t, err)
	// VERSION stores one line; don't hide mismatches by trimming spaces or
	// stripping any extra blank lines from the file.
	value = bytes.TrimSuffix(bytes.TrimSuffix(value, []byte("\n")), []byte("\r"))
	if string(value) != version.Version {
		t.Fatalf("compiled version %q differs from VERSION %q", version.Version, value)
	}
}

// fork-requirement: KEEPER-14
func TestForkReadmeKeepsUpstreamDocumentationAndBrandSeparate(t *testing.T) {
	read := func(path string) []byte {
		t.Helper()
		body, err := os.ReadFile(filepath.Join("..", "..", path))
		must(t, err)
		if len(bytes.TrimSpace(body)) == 0 {
			t.Fatalf("%s is empty", path)
		}
		return body
	}
	home, english, chinese := read("README.md"), read("README-source.md"), read("README.zh.md")
	if bytes.Equal(bytes.TrimSpace(home), bytes.TrimSpace(english)) || bytes.Equal(bytes.TrimSpace(home), bytes.TrimSpace(chinese)) {
		t.Fatal("an upstream usage guide replaced the fork homepage")
	}
	for _, text := range []string{"# CPA-Usage-Keeper-ex", "## 使用本库的改进", "## 相对上游的主要改进", "](README.zh.md)"} {
		if !bytes.Contains(home, []byte(text)) {
			t.Errorf("fork homepage missing %q", text)
		}
	}
	for _, path := range []string{"assets/keeper-logo-dark.svg", "assets/keeper-logo-light.svg", "ex-badge.svg"} {
		body := read(path)
		if !bytes.Contains(body, []byte("<svg")) {
			t.Errorf("%s no longer contains an SVG brand asset", path)
		}
	}
}
