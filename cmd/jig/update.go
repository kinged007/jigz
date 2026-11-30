package main

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kinged007/jigz/internal/engine"
)

// toolRepo is the repository the jig binary is released from.
const toolRepo = "kinged007/jigz"

// runUpdate replaces the running jig binary with the latest release, then
// runs the same steps setup does on every repo root it is given, so an
// upgrade needs no separate setup: the engine, prompts, generated
// documents, .gitignore and labels are brought up to date here. A repo
// root that has no config is skipped, because running setup is what
// creates one.
func runUpdate(args []string) {
	var roots []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			fatal(fmt.Errorf("unknown flag %q for update", a))
		}
		roots = append(roots, a)
	}
	if len(roots) == 0 {
		roots = []string{"."}
	}
	if err := updateTool(); err != nil {
		// A failed self-update is not fatal: the installed binary works,
		// and the repos are still brought up to date with it.
		fmt.Fprintln(os.Stderr, "warning: jig not updated:", err)
	}
	for _, root := range roots {
		abs, err := filepath.Abs(root)
		if err != nil {
			fatal(err)
		}
		if !isSetupRoot(abs) {
			fmt.Println("no .jigz/config.yaml in", abs, "- run `jig setup` there first")
			continue
		}
		runSetup(abs, "", false, false)
	}
}

// isSetupRoot reports whether root is already set up: only then does an
// update touch it, so a repository that never ran setup is left alone.
func isSetupRoot(root string) bool {
	_, err := os.Stat(filepath.Join(root, ".jigz", "config.yaml"))
	return err == nil
}

// updateTool downloads the latest release archive of toolRepo, verifies it
// against the release's checksums.txt, and replaces the running binary.
// The replacement is written beside the binary and renamed into place, so
// an interrupted update leaves the working binary untouched.
func updateTool() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self, err = filepath.EvalSymlinks(self)
	if err != nil {
		return err
	}
	src, err := engine.FetchToolArchive(toolRepo, "latest")
	if err != nil {
		return err
	}
	defer os.Remove(src.Path)

	if sameVersion(version, src.Tag) {
		fmt.Println("jig", version, "is the latest release")
		return nil
	}
	bin, err := extractTool(src.Path, "jig")
	if err != nil {
		return err
	}
	defer os.Remove(bin)
	if err := replaceSelf(self, bin); err != nil {
		return err
	}
	fmt.Println("updated", self, "to", src.Tag)
	return nil
}

// sameVersion reports whether a running binary is the tag's release.
// GoReleaser stamps main.version without the tag's leading "v", so the
// two spellings describe one release and updating again must not happen.
func sameVersion(running, tag string) bool {
	if running == "" || running == "dev" || tag == "" {
		return false
	}
	return strings.TrimPrefix(running, "v") == strings.TrimPrefix(tag, "v")
}

// replaceSelf moves bin over self. The old binary is left in place until
// the rename, so a running jig keeps executing the old file.
func replaceSelf(self, bin string) error {
	staged := self + ".new"
	if err := os.MkdirAll(filepath.Dir(staged), 0o755); err != nil {
		return err
	}
	os.Remove(staged)
	data, err := os.ReadFile(bin)
	if err != nil {
		return err
	}
	if err := os.WriteFile(staged, data, 0o755); err != nil {
		return err
	}
	if err := os.Chmod(staged, 0o755); err != nil {
		os.Remove(staged)
		return err
	}
	if err := os.Rename(staged, self); err != nil {
		os.Remove(staged)
		return fmt.Errorf("replace %s: %w", self, err)
	}
	return nil
}

// extractTool copies one binary entry out of a release archive into a temp
// file, next to nothing else, so a crafted archive writes only there.
func extractTool(archivePath, name string) (string, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("read archive: %w", err)
	}
	defer gz.Close()
	out, err := os.CreateTemp("", "jig-update-*")
	if err != nil {
		return "", err
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			out.Close()
			os.Remove(out.Name())
			return "", fmt.Errorf("archive holds no %q", name)
		}
		if err != nil {
			out.Close()
			os.Remove(out.Name())
			return "", fmt.Errorf("read archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg || !toolEntry(hdr.Name, name) {
			continue
		}
		if _, err := io.Copy(out, tr); err != nil {
			out.Close()
			os.Remove(out.Name())
			return "", err
		}
		return out.Name(), out.Close()
	}
}

// toolEntry reports whether a tar header names the tool binary: at the
// archive root or inside one wrapper directory, never a nested path.
func toolEntry(header, name string) bool {
	if header == name {
		return true
	}
	dir, file, ok := strings.Cut(header, "/")
	return ok && file == name && dir != "" && dir != "." && dir != ".." &&
		!strings.ContainsAny(dir, `/\`)
}
