package engine

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kinged007/jigz/internal/dirs"
)

// The engine is the sortie binary this tool drives. The default fork is
// required: upstream sortie-ai/sortie ships neither the pi agent adapter
// nor the github-pr tracker in every release, and the generated workflows
// depend on both. A repository set in machine.yaml or JIG_ENGINE_REPO must
// still carry both adapters.

const (
	DefaultRepo = "kinged007/sortie"
	// DefaultTag is the engine release the workflows are written for. The
	// version in asset and cache names is the tag without its leading "v".
	// "latest" resolves the repository's latest release, which is how an
	// engine upgrade reaches an existing install.
	DefaultTag = "latest"
	Binary     = "sortie"
	// maxEngineBytes caps what a release archive may expand to, so a
	// corrupt or hostile download cannot fill the disk.
	maxEngineBytes = 512 << 20
	// engineHTTPTimeout is generous: a release archive is ~8MB.
	engineHTTPTimeout = 10 * time.Minute
)

var engineHTTP = &http.Client{Timeout: engineHTTPTimeout}

// supportedTargets are the platforms with a tar.gz release asset.
// Windows releases ship a .zip, which nothing here unpacks.
var supportedTargets = []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64"}

// AssetName is the release asset holding the engine for one target. The
// name is the engine's own release layout (sortie_<ver>_<os>_<arch>.tar.gz)
// and, failing that, the jigz layout (jig_<ver>_<os>_<arch>), which carries
// the engine beside the tool, so either repository shape installs.
func AssetName(goos, goarch, version string) (string, error) {
	target := goos + "/" + goarch
	if !slices.Contains(supportedTargets, target) {
		return "", fmt.Errorf("no engine release for %s (supported: %s)", target, strings.Join(supportedTargets, ", "))
	}
	return fmt.Sprintf("%s_%s_%s_%s.tar.gz", Binary, version, goos, goarch), nil
}

// assetNames lists every archive name a release may use for one target,
// in order of preference.
func assetNames(goos, goarch, version string) ([]string, error) {
	first, err := AssetName(goos, goarch, version)
	if err != nil {
		return nil, err
	}
	return []string{first, fmt.Sprintf("jig_%s_%s_%s.tar.gz", version, goos, goarch)}, nil
}

// CachePath is the file holding the engine for one repository and
// version. The repository is part of the name, so a fork and upstream at
// the same version do not share a file, and a new pin cannot disturb a
// loop still running the old one. "+" cannot occur in a GitHub owner or
// repository name, so two repositories never produce the same name.
func (s Spec) CachePath(dir string) string {
	return filepath.Join(dir, s.CacheName())
}

// CacheName is the file name of the engine in a share directory.
func (s Spec) CacheName() string {
	return Binary + "-" + strings.Replace(s.Repo, "/", "+", 1) + "-" + s.Version()
}

// DataDir is $XDG_DATA_HOME/jigz, or ~/.local/share/jigz.
func DataDir() string {
	return dirs.Data()
}

// releaseBase is the download root for one engine release. It is a
// variable so tests can point it at a stub server.
var releaseBase = func(repo, version string) string {
	return fmt.Sprintf("https://github.com/%s/releases/download/%s", repo, version)
}

// latestAPI is the root of the release lookup. It is a variable so tests
// can point it at a stub server.
var latestAPI = func(repo string) string {
	return "https://api.github.com/repos/" + repo + "/releases/latest"
}

// Ensure returns a path to the engine for spec, downloading it when it is
// not cached. A freshly installed engine is also linked onto PATH, so a
// bare `sortie` works in any new shell. A spec whose tag is "latest"
// resolves to the release the repository currently marks latest, so the
// engine follows the repository instead of a pin inside the binary.
func Ensure(spec Spec) (string, error) {
	bin, err := Fetch(spec)
	if err != nil {
		return "", fmt.Errorf("%w%s", err, releaseHint(spec, err))
	}
	LinkOnPath(bin)
	return bin, nil
}

// Fetch returns a path to the engine for spec, downloading it when the
// cache is empty. A cached file is trusted: it was verified when written and
// the directory is the user's own, so re-verifying would cost a network round
// trip on every start.
func Fetch(spec Spec) (string, error) {
	spec, err := ResolveTag(spec)
	if err != nil {
		return "", err
	}
	dest := spec.CachePath(DataDir())
	if fi, err := os.Stat(dest); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
		return dest, nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	archive, err := downloadEngine(spec)
	if err != nil {
		return "", err
	}
	defer os.Remove(archive)
	return dest, extractEngine(archive, dest)
}

// ResolveTag replaces a "latest" tag with the release tag the repository
// marks latest. Any other tag is returned unchanged, so a pinned engine
// never costs a network round trip. A resolved repository is remembered
// for the life of the process, so the many callers of the run path make
// one request.
func ResolveTag(spec Spec) (Spec, error) {
	if spec.Tag != "latest" {
		return spec, nil
	}
	latestMu.Lock()
	defer latestMu.Unlock()
	if tag, ok := latestTags[spec.Repo]; ok {
		spec.Tag = tag
		return spec, nil
	}
	tag, err := latestTag(spec.Repo)
	if err != nil {
		return spec, err
	}
	if latestTags == nil {
		latestTags = map[string]string{}
	}
	latestTags[spec.Repo] = tag
	spec.Tag = tag
	return spec, nil
}

var (
	latestMu   sync.Mutex
	latestTags = map[string]string{}
)

// latestTag asks the GitHub API for the latest release tag of repo. A
// repository whose latest release is a pre-release answers 404, which is
// reported as is: the release is missing, not the network.
func latestTag(repo string) (string, error) {
	url := latestAPI(repo)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if tok := githubToken(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := engineHTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch %s: %s", url, resp.Status)
	}
	var body struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return "", fmt.Errorf("read %s: %w", url, err)
	}
	if body.TagName == "" {
		return "", fmt.Errorf("%s names no release tag", url)
	}
	return body.TagName, nil
}

// githubToken is the first token of the chain the loops authenticate
// with, so a private repository's release resolves for a user who set one.
func githubToken() string {
	for _, k := range []string{"JIG_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

// downloadEngine fetches the release archive into a temp file, verified
// against the release's checksums.txt, and returns the archive path.
func downloadEngine(spec Spec) (string, error) {
	url := os.Getenv("JIG_ENGINE_URL")
	want := strings.ToLower(os.Getenv("JIG_ENGINE_SHA256"))
	if url == "" {
		names, err := assetNames(runtime.GOOS, runtime.GOARCH, spec.Version())
		if err != nil {
			return "", err
		}
		base := releaseBase(spec.Repo, spec.Tag)
		asset, sum, err := releasedAsset(base, names)
		if err != nil {
			return "", err
		}
		url, want = base+"/"+asset, sum
	} else if want == "" {
		fmt.Fprintln(os.Stderr, "jig: warning: JIG_ENGINE_URL is set without JIG_ENGINE_SHA256; this download is unverified")
	}
	return fetchVerified(url, want)
}

// SetReleaseBaseForTest points the release download and lookup at a stub
// server and returns the restore function. It is exported for the update
// tests, which fetch the jig binary's own release.
func SetReleaseBaseForTest(base func(repo, tag string) string, latest string) (restore func()) {
	oldBase, oldLatest := releaseBase, latestAPI
	releaseBase = base
	latestAPI = func(string) string { return latest }
	return func() { releaseBase, latestAPI = oldBase, oldLatest }
}

// FetchToolArchive is the jig binary's release archive: the latest release
// of repo, or the release named by tag, downloaded and verified against
// that release's checksums.txt. The caller removes the file.
func FetchToolArchive(repo, tag string) (ToolArchive, error) {
	if tag == "latest" {
		resolved, err := latestTag(repo)
		if err != nil {
			return ToolArchive{}, err
		}
		tag = resolved
	}
	version := strings.TrimPrefix(tag, "v")
	names, err := toolAssetNames(runtime.GOOS, runtime.GOARCH, version)
	if err != nil {
		return ToolArchive{}, err
	}
	base := releaseBase(repo, tag)
	asset, sum, err := releasedAsset(base, names)
	if err != nil {
		return ToolArchive{}, err
	}
	path, err := fetchVerified(base+"/"+asset, sum)
	if err != nil {
		return ToolArchive{}, err
	}
	return ToolArchive{Path: path, Tag: tag}, nil
}

// ToolArchive is one downloaded release archive of the jig binary.
type ToolArchive struct {
	Path string
	Tag  string
}

// toolAssetNames lists the archive names a jigz release may use for one
// target: the current jig_<ver>_<os>_<arch>, then the pre-rename
// sortie-loop_ name every release up to v0.4.0 shipped under.
func toolAssetNames(goos, goarch, version string) ([]string, error) {
	if !slices.Contains(supportedTargets, goos+"/"+goarch) {
		return nil, fmt.Errorf("no release for %s/%s (supported: %s)", goos, goarch, strings.Join(supportedTargets, ", "))
	}
	return []string{
		fmt.Sprintf("jig_%s_%s_%s.tar.gz", version, goos, goarch),
		fmt.Sprintf("sortie-loop_%s_%s_%s.tar.gz", version, goos, goarch),
	}, nil
}

// releasedAsset picks the archive of a release for one target: the first
// candidate name the release's checksums.txt lists, so a release that does
// not use the engine's own asset layout still installs. It returns the
// name and the digest to verify it against.
func releasedAsset(base string, names []string) (string, string, error) {
	sums, err := releaseChecksums(base)
	if err != nil {
		return "", "", err
	}
	for _, name := range names {
		if sum, ok := sums[name]; ok {
			if len(sum) != sha256.Size*2 {
				return "", "", fmt.Errorf("%s/checksums.txt: %q is not a sha256 digest", base, sum)
			}
			return name, sum, nil
		}
	}
	return "", "", fmt.Errorf("%s/checksums.txt lists none of %s; refusing to install an unverifiable engine", base, strings.Join(names, ", "))
}

// releaseHint turns a missing checksums.txt into something the user
// can act on. A release published by hand — one bare binary and nothing
// else — has no checksums.txt, and "404 Not Found" alone sends people
// looking for a network problem that is not there.
func releaseHint(spec Spec, err error) string {
	repo := spec.Repo
	if !strings.Contains(err.Error(), "checksums.txt") {
		return ""
	}
	asset, aerr := AssetName(runtime.GOOS, runtime.GOARCH, spec.Version())
	if aerr != nil {
		asset = "sortie_" + spec.Version() + "_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	}
	return fmt.Sprintf(`; %s release %s has no checksums.txt, so its engine cannot be verified.
  It needs %s and checksums.txt, which a GoReleaser release produces.
  Meanwhile: build the engine from source and point JIG_ENGINE_BIN at it, or set
  JIG_ENGINE_URL and JIG_ENGINE_SHA256 to fetch a verified archive.`,
		repo, spec.Tag, asset)
}

// releaseChecksums reads a release's checksums.txt, whose lines are
// "<hex>  <name>", as name to digest.
func releaseChecksums(base string) (map[string]string, error) {
	url := base + "/checksums.txt"
	resp, err := engineHTTP.Get(url)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: %s", url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", url, err)
	}
	sums := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			sums[fields[1]] = fields[0]
		}
	}
	return sums, nil
}

// releaseChecksum reads one asset's sha256 out of a release's
// checksums.txt. A name the file does not list is an error, not a skip.
func releaseChecksum(base, asset string) (string, error) {
	sums, err := releaseChecksums(base)
	if err != nil {
		return "", err
	}
	sum, ok := sums[asset]
	if !ok {
		return "", fmt.Errorf("%s/checksums.txt lists no %s; refusing to install an unverifiable engine", base, asset)
	}
	if len(sum) != sha256.Size*2 {
		return "", fmt.Errorf("%s/checksums.txt: %q is not a sha256 digest", base, sum)
	}
	return sum, nil
}

// fetchVerified streams url into a temp file, hashing as it goes, and
// returns its path. A wanted digest must match, so an interrupted or
// tampered download is discarded rather than kept. An empty wantSHA
// skips the check and leaves that to the caller to have warned about.
func fetchVerified(url, wantSHA string) (path string, err error) {
	resp, err := engineHTTP.Get(url)
	if err != nil {
		return "", fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch %s: %s", url, resp.Status)
	}
	f, err := os.CreateTemp("", "sortie-engine-*.tar.gz")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	h := sha256.New()
	if _, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxEngineBytes+1)); err != nil {
		return "", fmt.Errorf("download %s: %w", url, err)
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	if wantSHA != "" {
		if got := hex.EncodeToString(h.Sum(nil)); got != wantSHA {
			err = fmt.Errorf("checksum mismatch for %s: got %s, want %s", url, got, wantSHA)
			return "", err
		}
	}
	return f.Name(), nil
}

// extractEngine writes the engine binary out of a release archive and
// moves it into place at dest. Only the `sortie` entry is read, so a
// crafted archive cannot place a file anywhere else on disk.
func extractEngine(archivePath, dest string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("read archive: %w", err)
	}
	defer gz.Close()
	out, err := os.CreateTemp(filepath.Dir(dest), ".sortie-engine-*")
	if err != nil {
		return err
	}
	defer func() {
		out.Close()
		os.Remove(out.Name())
	}()
	if err := copyEngineEntry(tar.NewReader(gz), out); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Chmod(out.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(out.Name(), dest)
}

// engineEntry reports whether a tar header names the engine binary.
// GoReleaser produces two shapes depending on its archive config: a flat
// archive with the binary at the root, and one wrapped in a per-platform
// directory (`linux_amd64/sortie`). The name is the engine's (`sortie`), or
// `jig` when the binary comes from a jigz release that carries the engine
// beside the tool. Both are accepted. A deeper path or a traversal segment
// is not, so a tampered archive cannot reach the match through
// `../../sortie` or `a/b/sortie`.
//
// The archive is already digest-verified before it gets here, so this
// locates the file rather than establishing trust; it does not need to be
// strict enough to reject every name a real release would never use.
func engineEntry(name string) bool {
	for _, base := range []string{Binary, "jig"} {
		if name == base {
			return true
		}
		dir, file, ok := strings.Cut(name, "/")
		if ok && file == base && dir != "" && dir != "." && dir != ".." && !strings.ContainsAny(dir, `/\`) {
			return true
		}
	}
	return false
}

// copyEngineEntry finds the engine in the archive and copies it to w.
// Reading stops at the first match, so the licence and readme entries
// that share the archive are never decompressed.
func copyEngineEntry(tr *tar.Reader, w io.Writer) error {
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("archive holds no %q", Binary)
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg || !engineEntry(hdr.Name) {
			continue
		}
		if hdr.Size > maxEngineBytes {
			return fmt.Errorf("%s expands to %d bytes, over the %d limit", hdr.Name, hdr.Size, int64(maxEngineBytes))
		}
		_, err = io.Copy(w, io.LimitReader(tr, maxEngineBytes))
		return err
	}
}

// LinkOnPath exposes the engine under its plain name in a
// directory on the user's PATH, so `sortie validate` and `sortie stats`
// work in any new shell without an alias or the version in the path. It
// prefers the directory holding the jig binary when that
// directory is on PATH — the `go install` layout, where one PATH entry
// covers both tools — and falls back to ~/.local/bin.
func LinkOnPath(src string) {
	dir, onPath := bindir()
	if LinkAt(src, dir) == "" {
		return
	}
	if !onPath {
		fmt.Fprintf(os.Stderr, "jig: note: add %s to PATH to run the engine by name\n", dir)
	}
}

// LinkAt links src into dir under the engine's plain name and
// returns the link path, or "" when dir cannot be used. Every failure is
// reported and then ignored: the engine is already usable by absolute
// path, and a working loop matters more than a convenient command name.
func LinkAt(src, dir string) string {
	link := filepath.Join(dir, Binary)
	if cur, err := os.Readlink(link); err == nil {
		if cur == src {
			return link
		}
		// Only a link into our own cache is ours to refresh. A link
		// anywhere else is the user's, and replacing it silently would
		// break a hand-built engine they point it at.
		if !strings.HasPrefix(cur, DataDir()+string(filepath.Separator)) {
			fmt.Fprintf(os.Stderr, "jig: warning: %s points at %s, which Jigz did not install; left alone (the engine runs from %s)\n", link, cur, src)
			return ""
		}
	} else if _, err := os.Lstat(link); err == nil {
		fmt.Fprintf(os.Stderr, "jig: warning: %s exists and was not installed by Jigz; left alone (the engine runs from %s)\n", link, src)
		return ""
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "jig: warning: cannot create %s: %v\n", dir, err)
		return ""
	}
	// Rename a fresh symlink into place so a shell starting mid-install
	// never sees the link missing.
	tmp := link + ".new"
	os.Remove(tmp)
	if err := os.Symlink(src, tmp); err != nil {
		fmt.Fprintf(os.Stderr, "jig: warning: cannot link %s: %v\n", link, err)
		return ""
	}
	if err := os.Rename(tmp, link); err != nil {
		os.Remove(tmp)
		fmt.Fprintf(os.Stderr, "jig: warning: cannot link %s: %v\n", link, err)
		return ""
	}
	return link
}

// bindir is where the engine is linked, and whether that directory
// is already on PATH.
func bindir() (dir string, onPath bool) {
	local := filepath.Join(homeDir(), ".local", "bin")
	if self, err := os.Executable(); err == nil {
		if d := filepath.Dir(self); dirOnPath(d) {
			return d, true
		}
	}
	return local, dirOnPath(local)
}

func dirOnPath(dir string) bool {
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if p == dir {
			return true
		}
	}
	return false
}
