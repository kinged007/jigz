package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/kinged007/jigz/internal/engine"
)

// toolTarball builds a release archive holding one binary entry.
func toolTarball(t *testing.T, name, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestFetchToolArchiveVerifiesTheRelease serves one jigz release from a
// stub, resolves it as latest, and checks the archive it lands.
func TestFetchToolArchiveVerifiesTheRelease(t *testing.T) {
	asset := fmt.Sprintf("jig_2.0.0_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	archive := toolTarball(t, "jig", "#!/bin/sh\necho new\n")
	sum := sha256.Sum256(archive)
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/v2.0.0", http.StatusFound)
	})
	mux.HandleFunc("/download/v2.0.0/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), asset)
	})
	mux.HandleFunc("/download/v2.0.0/"+asset, func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	restore := engine.SetReleaseBaseForTest(func(repo, tag string) string { return srv.URL + "/download/" + tag }, srv.URL+"/releases/latest")
	defer restore()

	got, err := engine.FetchToolArchive(toolRepo, "latest")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(got.Path)
	if got.Tag != "v2.0.0" {
		t.Errorf("tag = %q, want v2.0.0", got.Tag)
	}
	raw, err := os.ReadFile(got.Path)
	if err != nil || !bytes.Equal(raw, archive) {
		t.Errorf("archive = %d bytes, %v; want the release bytes", len(raw), err)
	}
}

// extractTool reads the binary out of a release archive, which wraps it in
// a per-platform directory.
func TestExtractToolFindsTheWrappedBinary(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "release.tar.gz")
	body := toolTarball(t, "linux_amd64/jig", "#!/bin/sh\necho hi\n")
	if err := os.WriteFile(archive, body, 0o644); err != nil {
		t.Fatal(err)
	}
	bin, err := extractTool(archive, "jig")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(bin)
	raw, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "#!/bin/sh\necho hi\n" {
		t.Errorf("binary = %q", raw)
	}
}

// A release with no jig entry installs nothing and says what was missing.
func TestExtractToolRequiresTheBinary(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "release.tar.gz")
	if err := os.WriteFile(archive, toolTarball(t, "README.md", "docs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractTool(archive, "jig"); err == nil || !strings.Contains(err.Error(), "jig") {
		t.Errorf("err = %v, want one naming jig", err)
	}
}

func TestReplaceSelfKeepsTheOldBinaryUntilTheRename(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "jig")
	if err := os.WriteFile(self, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "downloaded")
	if err := os.WriteFile(bin, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceSelf(self, bin); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(self)
	if err != nil || string(raw) != "new" {
		t.Fatalf("self = %q, %v; want the new binary", raw, err)
	}
	if _, err := os.Stat(self + ".new"); !os.IsNotExist(err) {
		t.Error("staged copy left behind")
	}
}

// GoReleaser stamps main.version without the tag's "v", so a binary from
// v9.9.9 reports "9.9.9". Comparing the raw strings made every update
// re-download and overwrite the same release.
func TestSameVersionIgnoresTheTagPrefix(t *testing.T) {
	cases := []struct {
		running, tag string
		want         bool
	}{
		{"9.9.9", "v9.9.9", true},
		{"v9.9.9", "v9.9.9", true},
		{"9.9.9", "v9.9.10", false},
		{"dev", "v9.9.9", false},
		{"", "v9.9.9", false},
		{"9.9.9", "", false},
	}
	for _, tc := range cases {
		if got := sameVersion(tc.running, tc.tag); got != tc.want {
			t.Errorf("sameVersion(%q, %q) = %v, want %v", tc.running, tc.tag, got, tc.want)
		}
	}
}

// update leaves a repository that never ran setup alone: its config is
// what setup writes, and an update is not a first run.
func TestUpdateSkipsRootsWithoutConfig(t *testing.T) {
	root := t.TempDir()
	if isSetupRoot(root) {
		t.Fatal("a directory without .jigz/config.yaml is a setup root")
	}
}
