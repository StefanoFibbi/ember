package main

import (
	"runtime/debug"
	"testing"
)

func TestDescribeVersion(t *testing.T) {
	bi := func(main string, settings ...string) *debug.BuildInfo {
		b := &debug.BuildInfo{Main: debug.Module{Version: main}}
		for i := 0; i+1 < len(settings); i += 2 {
			b.Settings = append(b.Settings, debug.BuildSetting{Key: settings[i], Value: settings[i+1]})
		}
		return b
	}
	for _, c := range []struct {
		v    string
		info *debug.BuildInfo
		want string
	}{
		{"0.4.0", nil, "v0.4.0"},
		{"v0.4.0", nil, "v0.4.0"},
		{"0.4.1-SNAPSHOT-1a2b3c4", nil, "v0.4.1-SNAPSHOT-1a2b3c4"},
		{"dev", nil, "dev"},
		{"dev", bi("v0.4.0"), "v0.4.0"},
		{"dev", bi("v0.4.1-0.20261204153000-1a2b3c4d5e6f"), "dev 1a2b3c4"},
		{"dev", bi("v0.4.1-0.20261204153000-1a2b3c4d5e6f+dirty"), "dev 1a2b3c4+"},
		{"dev", bi("(devel)", "vcs.revision", "1a2b3c4d5e6f7890", "vcs.modified", "false"), "dev 1a2b3c4"},
		{"dev", bi("(devel)", "vcs.revision", "1a2b3c4d5e6f7890", "vcs.modified", "true"), "dev 1a2b3c4+"},
		{"dev", bi("(devel)"), "dev"},
	} {
		if got := describeVersion(c.v, c.info); got != c.want {
			t.Errorf("describeVersion(%q, %v) = %q, want %q", c.v, c.info, got, c.want)
		}
	}
}
