package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Method is how ember was installed, which decides how it upgrades.
type Method int

const (
	// Direct is a binary downloaded from a release: ember replaces it.
	Direct Method = iota
	// Homebrew upgrades with `brew upgrade`.
	Homebrew
	// Scoop upgrades with `scoop update`.
	Scoop
	// Package is a .deb or .rpm, which needs the system package manager
	// (and sudo), so ember only says how.
	Package
	// Source is built with Go: ember only says how.
	Source
)

func (m Method) String() string {
	return [...]string{"download", "Homebrew", "Scoop", ".deb/.rpm package", "built from source"}[m]
}

// CanUpgrade reports whether ember can upgrade itself installed this way.
func (m Method) CanUpgrade() bool { return m == Direct || m == Homebrew || m == Scoop }

// Detect judges how ember was installed from where the running binary
// lives (symlinks resolved).
func Detect(exe string) Method {
	p := strings.ReplaceAll(exe, `\`, "/")
	switch {
	case strings.Contains(p, "/Caskroom/"), strings.Contains(p, "/Cellar/"), strings.Contains(p, "/homebrew/"), strings.Contains(p, "/linuxbrew/"):
		return Homebrew
	case strings.Contains(strings.ToLower(p), "/scoop/"):
		return Scoop
	case strings.Contains(p, "/go/bin/"):
		return Source
	case strings.HasPrefix(p, "/usr/bin/"):
		return Package
	}
	return Direct
}

// HowToUpgrade is the command (or page) that upgrades ember, judged from
// where the running binary lives.
func HowToUpgrade(exe, url string) string {
	if url == "" {
		url = "https://github.com/" + Repo + "/releases/latest"
	}
	switch Detect(exe) {
	case Homebrew:
		return "brew upgrade ember"
	case Scoop:
		return "scoop update ember"
	case Source:
		return "go install github.com/" + Repo + "/cmd/ember@latest"
	case Package:
		return "get the new .deb or .rpm from " + url
	}
	return "ember update"
}

// DownloadBase is where release files are downloaded from. Tests replace it.
var DownloadBase = "https://github.com/" + Repo + "/releases/download/"

// Upgrade installs version latest (a tag like v0.3.0) the way ember was
// installed, writing progress to out. exe is the running binary, symlinks
// resolved. Scoop on Windows is not handled here: see main.
func Upgrade(ctx context.Context, m Method, latest, exe string, out io.Writer) error {
	switch m {
	case Homebrew:
		brew, err := findBrew()
		if err != nil {
			return err
		}
		return run(ctx, out, brew, "upgrade", "stefanofibbi/tap/ember")
	case Scoop:
		return run(ctx, out, "scoop", "update", "ember")
	case Direct:
		return replaceFromRelease(ctx, latest, exe, out)
	}
	return fmt.Errorf("ember can't update itself when it was installed as a %s", m)
}

func run(ctx context.Context, out io.Writer, name string, args ...string) error {
	fmt.Fprintf(out, "Running %s %s\n", filepath.Base(name), strings.Join(args, " "))
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = out, out, os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s failed: %w", filepath.Base(name), strings.Join(args, " "), err)
	}
	return nil
}

func findBrew() (string, error) {
	if p, err := exec.LookPath("brew"); err == nil {
		return p, nil
	}
	for _, p := range []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew", "/home/linuxbrew/.linuxbrew/bin/brew"} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("can't find the brew command")
}

// AssetName is the release archive for this platform, like
// ember_0.3.0_darwin_arm64.tar.gz.
func AssetName(tag, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("ember_%s_%s_%s%s", strings.TrimPrefix(tag, "v"), goos, goarch, ext)
}

// replaceFromRelease downloads the release archive for this platform,
// checks it against checksums.txt and replaces exe with the ember inside.
func replaceFromRelease(ctx context.Context, tag, exe string, out io.Writer) error {
	name := AssetName(tag, runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(out, "Downloading %s\n", name)
	sums, err := download(ctx, DownloadBase+tag+"/checksums.txt", 1<<20)
	if err != nil {
		return err
	}
	want := ""
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && f[1] == name {
			want = f[0]
		}
	}
	if want == "" {
		return fmt.Errorf("release %s has no download for %s/%s", tag, runtime.GOOS, runtime.GOARCH)
	}
	archive, err := download(ctx, DownloadBase+tag+"/"+name, 200<<20)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(archive)
	if hex.EncodeToString(sum[:]) != want {
		return fmt.Errorf("%s doesn't match its checksum; nothing was changed", name)
	}
	bin, err := extract(archive, strings.HasSuffix(name, ".zip"))
	if err != nil {
		return err
	}
	if err := replaceExe(exe, bin); err != nil {
		return err
	}
	fmt.Fprintf(out, "Replaced %s\n", exe)
	return nil
}

func download(ctx context.Context, url string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ember-updater")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// extract returns the ember binary inside a release archive.
func extract(archive []byte, isZip bool) ([]byte, error) {
	want := map[string]bool{"ember": true, "ember.exe": true}
	if isZip {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if want[filepath.Base(f.Name)] {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(rc)
			}
		}
		return nil, errors.New("no ember binary in the download")
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, errors.New("no ember binary in the download")
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && want[filepath.Base(h.Name)] {
			return io.ReadAll(tr)
		}
	}
}

// replaceExe swaps exe for bin. The new file is written next to exe and
// renamed over it, so a failure leaves the old ember in place. Windows
// can't overwrite a running program but can rename it, so the old one is
// moved aside to ember.exe.old first.
func replaceExe(exe string, bin []byte) error {
	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".ember-update-*")
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("no permission to write to %s: run the update with sudo, or move ember to a folder you own (like ~/.local/bin)", dir)
		}
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		_ = os.Remove(old) // left by an earlier update; fails only if still running
		if err := os.Rename(exe, old); err != nil {
			return err
		}
		if err := os.Rename(tmp.Name(), exe); err != nil {
			_ = os.Rename(old, exe)
			return err
		}
		return nil
	}
	return os.Rename(tmp.Name(), exe)
}
