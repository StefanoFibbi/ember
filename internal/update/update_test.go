package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.2.0", "0.1.0", true},
		{"v0.1.0", "v0.1.0", false},
		{"0.1.0", "0.2.0", false},
		{"v1.0.0", "v0.9.9", true},
		{"v0.10.0", "v0.9.0", true},
		{"v1.2.3", "v1.2.3-rc1", true},
		{"v1.2.3-rc1", "v1.2.3", false},
		{"v1.2.3-rc2", "v1.2.3-rc1", true},
		{"v0.0.1-beta.12", "v0.0.1-beta.9", true},
		{"v0.0.1-beta.9", "v0.0.1-beta.12", false},
		{"0.0.1-beta.12", "v0.0.1-beta.12", false},
		{"v0.0.1-beta.10", "0.0.1-beta.2", true},
		{"v1.0.0-beta.1", "v1.0.0-beta", true},
		{"v1.0.0-beta", "v1.0.0-alpha.5", true},
		{"v1.0.0-alpha.beta", "v1.0.0-alpha.1", true},
		{"v1.2", "v1.1.9", true},
		{"dev", "v0.1.0", false},
		{"v0.1.0", "dev", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestIsRelease(t *testing.T) {
	for v, want := range map[string]bool{"0.1.0": true, "v1.2.3": true, "dev": false, "": false, "0.1.1-SNAPSHOT-abc123": false} {
		if got := IsRelease(v); got != want {
			t.Errorf("IsRelease(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestCheckCachesAndFallsBack(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	var hits atomic.Int32
	up := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !up {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"tag_name":"v0.3.0","html_url":"https://example.com/v0.3.0"}`))
	}))
	defer srv.Close()
	old := LatestURL
	LatestURL = srv.URL
	defer func() { LatestURL = old }()

	r, err := Check(context.Background(), "0.2.0")
	if err != nil || !r.Newer() || r.Latest != "v0.3.0" {
		t.Fatalf("first check: %+v, %v", r, err)
	}
	// A second start soon after answers from the cache.
	if _, err := Check(context.Background(), "0.2.0"); err != nil || hits.Load() != 1 {
		t.Fatalf("second check: hits=%d err=%v, want the cache", hits.Load(), err)
	}
	// Later, with GitHub down, the cached answer still shows.
	r.CheckedAt = time.Now().Add(-2 * MinInterval)
	writeCache(r)
	up = false
	r, err = Check(context.Background(), "0.2.0")
	if err != nil || r.Latest != "v0.3.0" || hits.Load() != 2 {
		t.Fatalf("offline check: %+v hits=%d err=%v", r, hits.Load(), err)
	}
	// Already up to date.
	r, _ = Check(context.Background(), "0.3.0")
	if r.Newer() {
		t.Errorf("0.3.0 should be up to date with %s", r.Latest)
	}
}

func TestCheckSkipsDevBuilds(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	old := LatestURL
	LatestURL = "http://127.0.0.1:1/never"
	defer func() { LatestURL = old }()
	if _, err := Check(context.Background(), "dev"); err == nil {
		t.Error("a dev build should not check")
	}
}

func TestHowToUpgrade(t *testing.T) {
	cases := map[string]string{
		"/opt/homebrew/Caskroom/ember/0.1.0/ember":        "brew upgrade ember",
		"/home/linuxbrew/.linuxbrew/bin/ember":            "brew upgrade ember",
		`C:\Users\ste\scoop\apps\ember\current\ember.exe`: "scoop update ember",
		"/Users/ste/go/bin/ember":                         "go install github.com/StefanoFibbi/ember/cmd/ember@latest",
	}
	for exe, want := range cases {
		if got := HowToUpgrade(exe, ""); got != want {
			t.Errorf("HowToUpgrade(%q) = %q, want %q", exe, got, want)
		}
	}
}
