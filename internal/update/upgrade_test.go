package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func tarGz(t *testing.T, name string, body []byte) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct {
		name string
		body []byte
	}{{"README.md", []byte("readme")}, {name, body}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write(f.body)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func zipped(t *testing.T, name string, body []byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create(name)
	w.Write(body)
	zw.Close()
	return buf.Bytes()
}

func TestReplaceFromRelease(t *testing.T) {
	newBin := []byte("new ember")
	name := AssetName("v0.3.0", runtime.GOOS, runtime.GOARCH)
	var archive []byte
	if runtime.GOOS == "windows" {
		archive = zipped(t, "ember.exe", newBin)
	} else {
		archive = tarGz(t, "ember", newBin)
	}
	sum := sha256.Sum256(archive)
	good := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), name)
	sums := good
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v0.3.0/checksums.txt":
			io.WriteString(w, sums)
		case "/v0.3.0/" + name:
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := DownloadBase
	DownloadBase = srv.URL + "/"
	defer func() { DownloadBase = old }()

	exe := filepath.Join(t.TempDir(), "ember")
	os.WriteFile(exe, []byte("old ember"), 0o755)

	// A download that doesn't match its checksum changes nothing.
	sums = "0000  " + name + "\n"
	if err := Upgrade(context.Background(), Direct, "v0.3.0", exe, io.Discard); err == nil {
		t.Fatal("a bad checksum should fail")
	}
	if got, _ := os.ReadFile(exe); string(got) != "old ember" {
		t.Fatalf("exe changed after a failed update: %q", got)
	}

	sums = good
	if err := Upgrade(context.Background(), Direct, "v0.3.0", exe, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new ember" {
		t.Fatalf("exe = %q, want the new ember", got)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(exe); fi.Mode()&0o111 == 0 {
			t.Error("the new ember isn't executable")
		}
	}
}

func TestExtractZip(t *testing.T) {
	got, err := extract(zipped(t, "ember.exe", []byte("win")), true)
	if err != nil || string(got) != "win" {
		t.Fatalf("extract zip = %q, %v", got, err)
	}
}

func TestDetect(t *testing.T) {
	cases := map[string]Method{
		"/opt/homebrew/Caskroom/ember/0.1.0/ember":          Homebrew,
		"/home/linuxbrew/.linuxbrew/Caskroom/ember/1/ember": Homebrew,
		`C:\Users\ste\scoop\apps\ember\0.1.0\ember.exe`:     Scoop,
		"/Users/ste/go/bin/ember":                           Source,
		"/usr/bin/ember":                                    Package,
		"/usr/local/bin/ember":                              Direct,
		`C:\tools\ember.exe`:                                Direct,
	}
	for exe, want := range cases {
		if got := Detect(exe); got != want {
			t.Errorf("Detect(%q) = %s, want %s", exe, got, want)
		}
	}
	if Source.CanUpgrade() || Package.CanUpgrade() || !Direct.CanUpgrade() {
		t.Error("CanUpgrade is wrong")
	}
}
