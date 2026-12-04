// Package update checks GitHub for a newer ember release. The check runs in
// the background with a short timeout, so a slow or missing network never
// delays ember; the last answer is kept in ~/.ember/update.json and used
// when GitHub can't be reached.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/StefanoFibbi/ember/internal/events"
)

// Repo is the GitHub repository ember's releases are published from.
const Repo = "StefanoFibbi/ember"

// Timeout bounds one check, so ember never waits long on the network.
const Timeout = 3 * time.Second

// MinInterval is the shortest time between two checks that reach GitHub.
// Starting ember several times within it reuses the last answer. It keeps
// well under GitHub's limit of 60 unauthenticated requests an hour.
const MinInterval = 10 * time.Minute

// LatestURL is GitHub's "latest release" endpoint. Tests replace it.
var LatestURL = "https://api.github.com/repos/" + Repo + "/releases/latest"

// Result is what a check found.
type Result struct {
	Current   string    `json:"-"`
	Latest    string    `json:"latest"`
	URL       string    `json:"url"`
	CheckedAt time.Time `json:"checked_at"`
}

// Newer reports whether Latest is a newer version than Current.
func (r Result) Newer() bool { return Newer(r.Latest, r.Current) }

// Disabled reports whether update checks are turned off by the environment
// (EMBER_NO_UPDATE_CHECK set to anything but "" or "0").
func Disabled() bool {
	v := os.Getenv("EMBER_NO_UPDATE_CHECK")
	return v != "" && v != "0" && !strings.EqualFold(v, "false")
}

func cachePath() string { return filepath.Join(events.Dir(), "update.json") }

func readCache() (Result, bool) {
	raw, err := os.ReadFile(cachePath())
	if err != nil {
		return Result{}, false
	}
	var r Result
	if json.Unmarshal(raw, &r) != nil || r.Latest == "" {
		return Result{}, false
	}
	return r, true
}

func writeCache(r Result) {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(cachePath()), 0o700) != nil {
		return
	}
	tmp := cachePath() + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, cachePath())
	}
}

// Check asks GitHub for the latest release of ember. When the last check
// is recent, or GitHub can't be reached, it answers from the cache. A
// development build ("dev") is never checked.
func Check(ctx context.Context, current string) (Result, error) {
	if !IsRelease(current) {
		return Result{}, errors.New("not a release build")
	}
	cached, ok := readCache()
	if ok && time.Since(cached.CheckedAt) < MinInterval && time.Since(cached.CheckedAt) >= 0 {
		cached.Current = current
		return cached, nil
	}
	r, err := fetch(ctx, current)
	if err != nil {
		if ok {
			cached.Current = current
			return cached, nil
		}
		return Result{}, err
	}
	writeCache(r)
	r.Current = current
	return r, nil
}

func fetch(ctx context.Context, current string) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, LatestURL, nil)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ember/"+current)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return Result{}, err
	}
	if rel.TagName == "" {
		return Result{}, errors.New("GitHub's answer has no release tag")
	}
	return Result{Latest: rel.TagName, URL: rel.HTMLURL, CheckedAt: time.Now()}, nil
}

// IsRelease reports whether v looks like a released version (like 0.2.0 or
// v0.2.0), as opposed to "dev" or a snapshot build.
func IsRelease(v string) bool {
	_, ok := parse(v)
	return ok && !strings.Contains(v, "SNAPSHOT")
}

// Newer reports whether version a is newer than version b. Versions look
// like v1.2.3 or 1.2.3; a pre-release (1.2.3-rc1) is older than 1.2.3.
func Newer(a, b string) bool {
	pa, okA := parse(a)
	pb, okB := parse(b)
	if !okA || !okB {
		return false
	}
	for i := 0; i < 3; i++ {
		if pa.n[i] != pb.n[i] {
			return pa.n[i] > pb.n[i]
		}
	}
	switch {
	case pa.pre == pb.pre:
		return false
	case pa.pre == "":
		return true
	case pb.pre == "":
		return false
	}
	return comparePre(pa.pre, pb.pre) > 0
}

// comparePre orders two pre-release labels the way semver does: each
// dot-separated part in turn, numeric parts as numbers (beta.12 is newer
// than beta.9), numeric parts before other parts, and a label that runs
// out first is older (beta < beta.1).
func comparePre(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, errA := strconv.ParseUint(pa[i], 10, 64)
		nb, errB := strconv.ParseUint(pb[i], 10, 64)
		switch {
		case errA == nil && errB == nil:
			if na != nb {
				if na > nb {
					return 1
				}
				return -1
			}
		case errA == nil:
			return -1
		case errB == nil:
			return 1
		default:
			if c := strings.Compare(pa[i], pb[i]); c != 0 {
				return c
			}
		}
	}
	return len(pa) - len(pb)
}

type semver struct {
	n   [3]int
	pre string
}

func parse(v string) (semver, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	var s semver
	if i := strings.IndexByte(v, '-'); i >= 0 {
		v, s.pre = v[:i], v[i+1:]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return s, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return s, false
		}
		s.n[i] = n
	}
	return s, true
}
