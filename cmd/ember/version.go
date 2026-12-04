package main

import (
	"regexp"
	"runtime/debug"
	"strings"
)

// pseudoRev matches the commit at the end of a Go pseudo-version, like
// v0.4.1-0.20261204153000-1a2b3c4d5e6f.
var pseudoRev = regexp.MustCompile(`\d{14}-([0-9a-f]{12})$`)

// shownVersion is the version the header shows. Releases set version when
// they're built (v0.4.0). Other builds have "dev": `go install ...@v0.4.0`
// still knows its tag, and a build from a checkout knows its commit, so
// those show "v0.4.0" or "dev 1a2b3c4".
func shownVersion() string {
	info, _ := debug.ReadBuildInfo()
	return describeVersion(version, info)
}

func describeVersion(v string, info *debug.BuildInfo) string {
	if v != "" && v != "dev" {
		if !strings.HasPrefix(v, "v") {
			v = "v" + v
		}
		return v
	}
	if info == nil {
		return "dev"
	}
	if mv := info.Main.Version; mv != "" && mv != "(devel)" {
		// Go 1.24 stamps builds from a checkout with a pseudo-version,
		// "+dirty" when there are uncommitted changes.
		dirty := ""
		if strings.HasSuffix(mv, "+dirty") {
			mv, dirty = strings.TrimSuffix(mv, "+dirty"), "+"
		}
		if m := pseudoRev.FindStringSubmatch(mv); m != nil {
			return "dev " + m[1][:7] + dirty
		}
		return mv + dirty
	}
	rev, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if len(rev) >= 7 {
		v := "dev " + rev[:7]
		if dirty {
			v += "+"
		}
		return v
	}
	return "dev"
}
