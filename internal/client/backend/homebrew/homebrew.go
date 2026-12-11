// Package homebrew installs formulae and casks with Homebrew. Homebrew installs into its own prefix
// (/home/linuxbrew/.linuxbrew), needs no root and no restart, and is the usual way to add CLI tools on Bazzite.
//
// A cask's listing ref and package are "cask/<token>" (see the indexer's homebrew fetcher); a formula's are
// its name.
package homebrew

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/tyler-builds/uas/internal/catalog"
	"github.com/tyler-builds/uas/internal/client/backend"
	"github.com/tyler-builds/uas/internal/client/run"
)

var formulaName = regexp.MustCompile(`^[a-z0-9][a-z0-9@._+-]*$`)

const caskPrefix = "cask/"

// target splits a package into the brew flag and name to pass: "--formula", "gh" or "--cask", "codex". ok is
// false for a malformed name, which is never passed to brew.
func target(pkg string) (flag, name string, ok bool) {
	flag, name = "--formula", pkg
	if token, isCask := strings.CutPrefix(pkg, caskPrefix); isCask {
		flag, name = "--cask", token
	}
	return flag, name, formulaName.MatchString(name)
}

// Backend drives the brew command.
type Backend struct {
	Runner run.Runner
	Path   string // the brew binary
}

// Source implements backend.Backend.
func (b *Backend) Source() catalog.SourceID { return catalog.SourceHomebrew }

// Supports implements backend.Backend.
func (b *Backend) Supports(l catalog.Listing) bool {
	_, _, ok := target(l.Package)
	return l.Source == catalog.SourceHomebrew && ok
}

// Installed implements backend.Backend. It lists formulae installed on request, and every cask; dependencies
// pulled in by other formulae are left out.
func (b *Backend) Installed(ctx context.Context) ([]backend.InstalledApp, error) {
	out, err := b.Runner.Run(ctx, b.Path, []string{"info", "--json=v2", "--installed"}, nil)
	if err != nil {
		return nil, err
	}
	var info struct {
		Formulae []struct {
			Name      string `json:"name"`
			Installed []struct {
				Version            string `json:"version"`
				InstalledOnRequest bool   `json:"installed_on_request"`
			} `json:"installed"`
		} `json:"formulae"`
		Casks []struct {
			Token     string   `json:"token"`
			Name      []string `json:"name"`
			Installed string   `json:"installed"`
		} `json:"casks"`
	}
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		return nil, fmt.Errorf("brew info: %w", err)
	}
	var apps []backend.InstalledApp
	for _, f := range info.Formulae {
		if len(f.Installed) == 0 || !f.Installed[0].InstalledOnRequest {
			continue
		}
		apps = append(apps, backend.InstalledApp{
			Source: catalog.SourceHomebrew, Ref: f.Name, AppID: f.Name, Name: f.Name, Package: f.Name,
			Version: f.Installed[0].Version, Scope: "user", Origin: "homebrew",
		})
	}
	for _, c := range info.Casks {
		if c.Installed == "" {
			continue
		}
		name := c.Token
		if len(c.Name) > 0 && c.Name[0] != "" {
			name = c.Name[0]
		}
		ref := caskPrefix + c.Token
		apps = append(apps, backend.InstalledApp{
			Source: catalog.SourceHomebrew, Ref: ref, AppID: ref, Name: name, Package: ref,
			Version: c.Installed, Scope: "user", Origin: "homebrew",
		})
	}
	return apps, nil
}

// Updates implements backend.UpdateChecker.
func (b *Backend) Updates(ctx context.Context) ([]backend.AvailableUpdate, error) {
	out, err := b.Runner.Run(ctx, b.Path, []string{"outdated", "--json=v2"}, nil)
	if err != nil {
		return nil, err
	}
	type outdated struct {
		Name    string `json:"name"`
		Current string `json:"current_version"`
		Pinned  bool   `json:"pinned"`
	}
	var res struct {
		Formulae []outdated `json:"formulae"`
		Casks    []outdated `json:"casks"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		return nil, fmt.Errorf("brew outdated: %w", err)
	}
	var ups []backend.AvailableUpdate
	for _, f := range res.Formulae {
		if !f.Pinned {
			ups = append(ups, backend.AvailableUpdate{Ref: f.Name, Scope: "user", Version: f.Current})
		}
	}
	for _, c := range res.Casks {
		ups = append(ups, backend.AvailableUpdate{Ref: caskPrefix + c.Name, Scope: "user", Version: c.Current})
	}
	return ups, nil
}

// Install implements backend.Backend.
func (b *Backend) Install(ctx context.Context, l catalog.Listing, progress func(backend.Progress)) error {
	if l.Source != catalog.SourceHomebrew {
		return backend.ErrWrongSource
	}
	flag, name, ok := target(l.Package)
	if !ok {
		return fmt.Errorf("homebrew: refusing malformed package name %q", l.Package)
	}
	return b.run(ctx, progress, "install", flag, name)
}

// Update implements backend.Backend.
func (b *Backend) Update(ctx context.Context, a backend.InstalledApp, progress func(backend.Progress)) error {
	flag, name, err := check(a)
	if err != nil {
		return err
	}
	return b.run(ctx, progress, "upgrade", flag, name)
}

// Remove implements backend.Backend.
func (b *Backend) Remove(ctx context.Context, a backend.InstalledApp, progress func(backend.Progress)) error {
	flag, name, err := check(a)
	if err != nil {
		return err
	}
	return b.run(ctx, progress, "uninstall", flag, name)
}

func check(a backend.InstalledApp) (flag, name string, err error) {
	if a.Source != catalog.SourceHomebrew {
		return "", "", backend.ErrWrongSource
	}
	flag, name, ok := target(a.Package)
	if !ok {
		return "", "", fmt.Errorf("homebrew: refusing malformed package name %q", a.Package)
	}
	return flag, name, nil
}

func (b *Backend) run(ctx context.Context, progress func(backend.Progress), args ...string) error {
	_, err := b.Runner.Run(ctx, b.Path, args, func(line string) {
		if progress != nil {
			progress(backend.Progress{Message: line})
		}
	})
	return err
}
