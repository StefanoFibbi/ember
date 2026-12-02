package warm

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLogoConfig(t *testing.T) {
	for _, c := range []struct {
		file      string
		logo      string
		hideFlame bool
	}{
		{`{}`, LogoAnimated, false},
		{`{"logo": "still", "hide_flame": true}`, LogoStill, true},
		{`{"still_logo": true}`, LogoStill, false},
		{`{"hide_logo": true}`, LogoHidden, false},
		{`{"logo_flame": "hidden", "logo_text": "still"}`, LogoStill, true},
		{`{"logo_flame": "animated", "logo_text": "animated"}`, LogoAnimated, false},
		{`{"logo_flame": "hidden", "logo_text": "hidden"}`, LogoHidden, true},
		{`{"logo": "bogus", "still_logo": true}`, LogoStill, false},
	} {
		dir := t.TempDir()
		t.Setenv("EMBER_HOME", dir)
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Logo != c.logo || cfg.HideFlame != c.hideFlame || cfg.LogoFlame != "" || cfg.LogoText != "" || cfg.StillLogo || cfg.HideLogo {
			t.Errorf("%s: got logo %q hide_flame %v, want %q %v", c.file, cfg.Logo, cfg.HideFlame, c.logo, c.hideFlame)
		}
	}
}
