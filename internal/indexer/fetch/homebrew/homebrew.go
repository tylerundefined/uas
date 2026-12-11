// Package homebrew fetches apps from Homebrew's core formulae and casks.
//
// Homebrew's formula API has no notion of "app" versus "library", so the fetcher keeps formulae that people
// install on purpose: those with a Linux bottle and at least MinInstalls installs-on-request in the past year
// (from Homebrew's public analytics). Keg-only, deprecated and disabled formulae are skipped.
//
// Casks are prebuilt apps from their developers. Most are macOS-only; the fetcher keeps those that support
// this architecture's Linux and install a command (a binary or command wrapper) or an AppImage, with at least
// MinInstalls installs in the past year. Font casks are left out: fonts come from the font sources. A cask's
// listing ref and package are "cask/<token>", so they never collide with a formula of the same name.
package homebrew

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/tyler-builds/uas/internal/catalog"
	"github.com/tyler-builds/uas/internal/indexer/fetch"
)

// API endpoints.
const (
	FormulaURL       = "https://formulae.brew.sh/api/formula.json"
	AnalyticsURL     = "https://formulae.brew.sh/api/analytics/install-on-request/365d.json"
	CaskURL          = "https://formulae.brew.sh/api/cask.json"
	CaskAnalyticsURL = "https://formulae.brew.sh/api/analytics/cask-install/365d.json"
)

// CaskPrefix starts the listing ref and package of a cask: "cask/codex".
const CaskPrefix = "cask/"

// DefaultMinInstalls keeps about 2,700 formulae and 190 casks as of late 2026.
const DefaultMinInstalls = 1000

// Fetcher reads Homebrew's formula and cask APIs and analytics.
type Fetcher struct {
	Client      *http.Client
	CacheDir    string
	Arch        string // "x86_64" or "aarch64"
	MinInstalls int
}

// Source implements fetch.Fetcher.
func (f *Fetcher) Source() catalog.SourceID { return catalog.SourceHomebrew }

// Fetch implements fetch.Fetcher.
func (f *Fetcher) Fetch(ctx context.Context) ([]catalog.Listing, error) {
	bottle := map[string]string{"x86_64": "x86_64_linux", "aarch64": "arm64_linux"}[f.Arch]
	if bottle == "" {
		return nil, fmt.Errorf("homebrew: unsupported architecture %q", f.Arch)
	}
	formulaPath, err := fetch.Get(ctx, f.Client, FormulaURL, f.CacheDir)
	if err != nil {
		return nil, fmt.Errorf("homebrew: %w", err)
	}
	analyticsPath, err := fetch.Get(ctx, f.Client, AnalyticsURL, f.CacheDir)
	if err != nil {
		return nil, fmt.Errorf("homebrew: %w", err)
	}
	caskPath, err := fetch.Get(ctx, f.Client, CaskURL, f.CacheDir)
	if err != nil {
		return nil, fmt.Errorf("homebrew: %w", err)
	}
	caskAnalyticsPath, err := fetch.Get(ctx, f.Client, CaskAnalyticsURL, f.CacheDir)
	if err != nil {
		return nil, fmt.Errorf("homebrew: %w", err)
	}
	installs, err := readAnalytics(analyticsPath, "formula")
	if err != nil {
		return nil, fmt.Errorf("homebrew: %w", err)
	}
	caskInstalls, err := readAnalytics(caskAnalyticsPath, "cask")
	if err != nil {
		return nil, fmt.Errorf("homebrew: %w", err)
	}
	minInstalls := f.MinInstalls
	if minInstalls <= 0 {
		minInstalls = DefaultMinInstalls
	}
	r, err := os.Open(formulaPath)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	listings, err := Parse(r, installs, bottle, minInstalls)
	if err != nil {
		return nil, err
	}
	cr, err := os.Open(caskPath)
	if err != nil {
		return nil, err
	}
	defer cr.Close()
	casks, err := ParseCasks(cr, caskInstalls, bottle, minInstalls)
	if err != nil {
		return nil, err
	}
	return append(listings, casks...), nil
}

type formula struct {
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	Tap      string `json:"tap"`
	Desc     string `json:"desc"`
	License  string `json:"license"`
	Homepage string `json:"homepage"`
	Versions struct {
		Stable string `json:"stable"`
	} `json:"versions"`
	URLs struct {
		Head struct {
			URL string `json:"url"`
		} `json:"head"`
	} `json:"urls"`
	Bottle struct {
		Stable struct {
			Files map[string]json.RawMessage `json:"files"`
		} `json:"stable"`
	} `json:"bottle"`
	KegOnly    bool `json:"keg_only"`
	Deprecated bool `json:"deprecated"`
	Disabled   bool `json:"disabled"`
}

// formulaName matches core formula names, such as "htop" or "python@3.13".
var formulaName = regexp.MustCompile(`^[a-z0-9][a-z0-9@._+-]*$`)

// Parse turns the formula API's JSON into listings, keeping popular formulae with a bottle for bottleTag.
func Parse(r io.Reader, installs map[string]int, bottleTag string, minInstalls int) ([]catalog.Listing, error) {
	var formulae []formula
	if err := json.NewDecoder(r).Decode(&formulae); err != nil {
		return nil, fmt.Errorf("homebrew: formula.json: %w", err)
	}
	var listings []catalog.Listing
	for _, fm := range formulae {
		_, hasBottle := fm.Bottle.Stable.Files[bottleTag]
		if _, all := fm.Bottle.Stable.Files["all"]; all {
			hasBottle = true
		}
		n := installs[fm.Name]
		if !hasBottle || fm.KegOnly || fm.Deprecated || fm.Disabled || n < minInstalls ||
			fm.Tap != "homebrew/core" || !formulaName.MatchString(fm.Name) {
			continue
		}
		listings = append(listings, catalog.Listing{
			Source:   catalog.SourceHomebrew,
			Ref:      fm.Name,
			Kind:     catalog.KindConsoleApp,
			Name:     fm.Name,
			Summary:  fm.Desc,
			License:  fm.License,
			Homepage: fm.Homepage,
			VCSURL:   repoURL(fm.URLs.Head.URL),
			Version:  fm.Versions.Stable,
			Package:  fm.Name,
			Installs: n,
		})
	}
	return listings, nil
}

type cask struct {
	Token     string     `json:"token"`
	Tap       string     `json:"tap"`
	Name      []string   `json:"name"`
	Desc      string     `json:"desc"`
	Homepage  string     `json:"homepage"`
	URL       string     `json:"url"`
	Version   string     `json:"version"`
	Artifacts []artifact `json:"artifacts"`
	// Variations override fields for one platform, such as "x86_64_linux": its download and, when they
	// differ from macOS's, its artifacts.
	Variations map[string]struct {
		URL       string     `json:"url"`
		Artifacts []artifact `json:"artifacts"`
	} `json:"variations"`
	SupportedPlatforms []string `json:"supported_platforms"`
	Deprecated         bool     `json:"deprecated"`
	Disabled           bool     `json:"disabled"`
}

// An artifact is one thing a cask installs, keyed by its kind: {"binary": [...]}, {"app_image": [...]}.
type artifact map[string]json.RawMessage

// ParseCasks turns the cask API's JSON into listings, keeping popular casks that support platform (such as
// "x86_64_linux") and install a command or an AppImage there.
func ParseCasks(r io.Reader, installs map[string]int, platform string, minInstalls int) ([]catalog.Listing, error) {
	var casks []cask
	if err := json.NewDecoder(r).Decode(&casks); err != nil {
		return nil, fmt.Errorf("homebrew: cask.json: %w", err)
	}
	var listings []catalog.Listing
	for _, c := range casks {
		n := installs[c.Token]
		if c.Deprecated || c.Disabled || n < minInstalls || c.Tap != "homebrew/cask" ||
			!formulaName.MatchString(c.Token) || !slices.Contains(c.SupportedPlatforms, platform) {
			continue
		}
		arts, url := c.Artifacts, c.URL
		if v, ok := c.Variations[platform]; ok {
			if v.Artifacts != nil {
				arts = v.Artifacts
			}
			if v.URL != "" {
				url = v.URL
			}
		}
		kind, ok := caskKind(arts)
		if !ok {
			continue
		}
		name := c.Token
		if len(c.Name) > 0 && strings.TrimSpace(c.Name[0]) != "" {
			name = strings.TrimSpace(c.Name[0])
		}
		vcs := homeRepo(c.Homepage)
		if vcs == "" {
			vcs = releaseRepo(url)
		}
		listings = append(listings, catalog.Listing{
			Source:   catalog.SourceHomebrew,
			Ref:      CaskPrefix + c.Token,
			Kind:     kind,
			Name:     name,
			Summary:  c.Desc,
			Homepage: c.Homepage,
			VCSURL:   vcs,
			Version:  c.Version,
			Package:  CaskPrefix + c.Token,
			Installs: n,
		})
	}
	return listings, nil
}

// caskKind says what a cask's artifacts install: an AppImage is a desktop app, a binary or command wrapper a
// console app. Anything else (fonts, installer scripts, macOS bundles) is not listed.
func caskKind(arts []artifact) (catalog.Kind, bool) {
	var console bool
	for _, a := range arts {
		switch {
		case a["font"] != nil:
			return "", false
		case a["app_image"] != nil:
			return catalog.KindDesktopApp, true
		case a["binary"] != nil, a["command_wrapper"] != nil:
			console = true
		}
	}
	if console {
		return catalog.KindConsoleApp, true
	}
	return "", false
}

// homeRepo returns a homepage that is a repo on a known code forge ("https://github.com/openai/codex"), or "".
func homeRepo(home string) string {
	u := repoURL(home)
	if u == "" || strings.Count(strings.TrimPrefix(u, "https://"), "/") != 2 {
		return ""
	}
	return u
}

// releaseRepo returns the repo of a GitHub release download URL
// ("https://github.com/owner/repo/releases/download/v1/file"), or "".
func releaseRepo(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 4 || parts[2] != "releases" || parts[3] != "download" {
		return ""
	}
	return "https://github.com/" + parts[0] + "/" + parts[1]
}

// repoURL turns a git clone URL on a known forge into its web address.
func repoURL(clone string) string {
	u, err := url.Parse(clone)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	switch u.Host {
	case "github.com", "gitlab.com", "codeberg.org":
		return "https://" + u.Host + strings.TrimSuffix(u.Path, ".git")
	}
	return ""
}

// readAnalytics reads an analytics file into install counts by name. key is the field items name their
// formula or cask by: "formula" or "cask".
func readAnalytics(path, key string) (map[string]int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var a struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("analytics: %w", err)
	}
	installs := make(map[string]int, len(a.Items))
	for _, it := range a.Items {
		item, _ := it[key].(string)
		count, _ := it["count"].(string)
		// Counts are formatted like "3,090,775". Entries such as "htop --HEAD" count toward the formula.
		n, err := strconv.Atoi(strings.ReplaceAll(count, ",", ""))
		if err != nil || item == "" {
			continue
		}
		name, _, _ := strings.Cut(item, " ")
		installs[name] += n
	}
	return installs, nil
}
