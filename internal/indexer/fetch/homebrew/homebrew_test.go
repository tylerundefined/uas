package homebrew

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tyler-builds/uas/internal/catalog"
)

const formulaJSON = `[
 {"name": "htop", "full_name": "htop", "tap": "homebrew/core", "desc": "Improved top", "license": "GPL-2.0-or-later",
  "homepage": "https://htop.dev/", "versions": {"stable": "3.5.3"},
  "urls": {"head": {"url": "https://github.com/htop-dev/htop.git"}},
  "bottle": {"stable": {"files": {"x86_64_linux": {}, "arm64_sonoma": {}}}}, "keg_only": false},
 {"name": "macos-only", "tap": "homebrew/core", "versions": {"stable": "1"},
  "bottle": {"stable": {"files": {"arm64_sonoma": {}}}}},
 {"name": "unpopular", "tap": "homebrew/core", "versions": {"stable": "1"},
  "bottle": {"stable": {"files": {"x86_64_linux": {}}}}},
 {"name": "zlib", "tap": "homebrew/core", "versions": {"stable": "1"}, "keg_only": true,
  "bottle": {"stable": {"files": {"x86_64_linux": {}}}}},
 {"name": "scripty", "tap": "homebrew/core", "desc": "Pure script", "versions": {"stable": "2.0"},
  "bottle": {"stable": {"files": {"all": {}}}}}
]`

func TestParse(t *testing.T) {
	installs := map[string]int{"htop": 50000, "macos-only": 9000, "unpopular": 3, "zlib": 90000, "scripty": 2000}
	ls, err := Parse(strings.NewReader(formulaJSON), installs, "x86_64_linux", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 2 || ls[0].Name != "htop" || ls[1].Name != "scripty" {
		t.Fatalf("listings = %+v", ls)
	}
	h := ls[0]
	if h.Ref != "htop" || h.Package != "htop" || h.Version != "3.5.3" || h.Installs != 50000 ||
		h.VCSURL != "https://github.com/htop-dev/htop" || h.Homepage != "https://htop.dev/" {
		t.Errorf("htop = %+v", h)
	}
}

func TestReadAnalytics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	os.WriteFile(path, []byte(`{"items": [{"formula": "gh", "count": "3,090,775"},
		{"formula": "htop", "count": "10"}, {"formula": "htop --HEAD", "count": "5"}]}`), 0o644)
	got, err := readAnalytics(path, "formula")
	if err != nil {
		t.Fatal(err)
	}
	if got["gh"] != 3090775 || got["htop"] != 15 {
		t.Errorf("installs = %v", got)
	}
}

func TestReadCaskAnalytics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	os.WriteFile(path, []byte(`{"items": [{"number": 1, "cask": "codex", "count": "1,743,123", "percent": "6.07"}]}`), 0o644)
	got, err := readAnalytics(path, "cask")
	if err != nil {
		t.Fatal(err)
	}
	if got["codex"] != 1743123 || len(got) != 1 {
		t.Errorf("installs = %v", got)
	}
}

const caskJSON = `[
 {"token": "codex", "tap": "homebrew/cask", "name": ["Codex"], "desc": "OpenAI's coding agent",
  "homepage": "https://github.com/openai/codex", "version": "0.177.1",
  "url": "https://github.com/openai/codex/releases/download/v1/codex-aarch64-apple-darwin.tar.gz",
  "artifacts": [{"binary": ["bin/codex"]}, {"zap": [{"rmdir": "~/.codex"}]}],
  "supported_platforms": ["sequoia", "arm64_sequoia", "x86_64_linux", "arm64_linux"]},
 {"token": "actual", "tap": "homebrew/cask", "name": ["Actual"], "homepage": "https://actualbudget.org/",
  "version": "26.12.0", "url": "https://github.com/actualbudget/actual/releases/download/v26.12.0/Actual-mac.dmg",
  "artifacts": [{"app": ["Actual.app"]}],
  "variations": {"x86_64_linux": {
    "url": "https://github.com/actualbudget/actual/releases/download/v26.12.0/Actual-linux-x86_64.AppImage",
    "artifacts": [{"app_image": ["Actual-linux-x86_64.AppImage"]}]}},
  "supported_platforms": ["sequoia", "x86_64_linux"]},
 {"token": "firefox", "tap": "homebrew/cask", "name": ["Mozilla Firefox"], "version": "1",
  "artifacts": [{"app": ["Firefox.app"]}], "supported_platforms": ["sequoia"]},
 {"token": "font-fira-code", "tap": "homebrew/cask", "name": ["Fira Code"], "version": "6",
  "artifacts": [{"font": ["FiraCode.ttf"]}], "supported_platforms": ["sequoia", "x86_64_linux"]},
 {"token": "old-tool", "tap": "homebrew/cask", "version": "1", "deprecated": true,
  "artifacts": [{"binary": ["old"]}], "supported_platforms": ["x86_64_linux"]},
 {"token": "rare-tool", "tap": "homebrew/cask", "version": "1",
  "artifacts": [{"binary": ["rare"]}], "supported_platforms": ["x86_64_linux"]},
 {"token": "arm-only", "tap": "homebrew/cask", "version": "1",
  "artifacts": [{"binary": ["arm"]}], "supported_platforms": ["arm64_linux"]}
]`

func TestParseCasks(t *testing.T) {
	installs := map[string]int{"codex": 1743123, "actual": 5000, "firefox": 900000, "font-fira-code": 40000,
		"old-tool": 9000, "rare-tool": 10, "arm-only": 9000}
	ls, err := ParseCasks(strings.NewReader(caskJSON), installs, "x86_64_linux", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 2 {
		t.Fatalf("listings = %+v", ls)
	}
	c, a := ls[0], ls[1]
	if c.Ref != "cask/codex" || c.Package != "cask/codex" || c.Name != "Codex" || c.Kind != catalog.KindConsoleApp ||
		c.Version != "0.177.1" || c.Installs != 1743123 || c.VCSURL != "https://github.com/openai/codex" {
		t.Errorf("codex = %+v", c)
	}
	if a.Ref != "cask/actual" || a.Kind != catalog.KindDesktopApp ||
		a.VCSURL != "https://github.com/actualbudget/actual" || a.Homepage != "https://actualbudget.org/" {
		t.Errorf("actual = %+v", a)
	}
}
