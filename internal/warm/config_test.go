package warm

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLogoConfig(t *testing.T) {
	for _, c := range []struct{ file, flame, text string }{
		{`{}`, LogoAnimated, LogoAnimated},
		{`{"still_logo": true}`, LogoStill, LogoStill},
		{`{"hide_logo": true}`, LogoHidden, LogoHidden},
		{`{"still_logo": true, "logo_text": "hidden"}`, LogoStill, LogoHidden},
		{`{"logo_flame": "still", "logo_text": "bogus"}`, LogoStill, LogoAnimated},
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
		if cfg.LogoFlame != c.flame || cfg.LogoText != c.text || cfg.StillLogo || cfg.HideLogo {
			t.Errorf("%s: flame %q text %q (still %v hide %v), want %q %q", c.file, cfg.LogoFlame, cfg.LogoText, cfg.StillLogo, cfg.HideLogo, c.flame, c.text)
		}
	}
}
