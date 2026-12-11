package homebrew

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/tyler-builds/uas/internal/catalog"
	"github.com/tyler-builds/uas/internal/client/backend"
)

type fakeRunner struct {
	calls  []string
	output string
}

func (f *fakeRunner) Run(_ context.Context, name string, args []string, _ func(string)) (string, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return f.output, nil
}

func TestInstalled(t *testing.T) {
	r := &fakeRunner{output: `{"formulae": [
		{"name": "gh", "installed": [{"version": "2.103.3", "installed_on_request": true}]},
		{"name": "openssl@3", "installed": [{"version": "3.6.0", "installed_on_request": false}]}
	], "casks": [
		{"token": "codex", "name": ["Codex"], "installed": "0.177.1"},
		{"token": "gone", "name": ["Gone"], "installed": null}
	]}`}
	b := &Backend{Runner: r, Path: "brew"}
	apps, err := b.Installed(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []backend.InstalledApp{{Source: catalog.SourceHomebrew, Ref: "gh", AppID: "gh", Name: "gh",
		Package: "gh", Version: "2.103.3", Scope: "user", Origin: "homebrew"},
		{Source: catalog.SourceHomebrew, Ref: "cask/codex", AppID: "cask/codex", Name: "Codex",
			Package: "cask/codex", Version: "0.177.1", Scope: "user", Origin: "homebrew"}}
	if !reflect.DeepEqual(apps, want) {
		t.Errorf("apps = %+v", apps)
	}
}

func TestCommands(t *testing.T) {
	r := &fakeRunner{}
	b := &Backend{Runner: r, Path: "brew"}
	ctx := context.Background()
	l := catalog.Listing{Source: catalog.SourceHomebrew, Ref: "tree", Package: "tree"}
	a := backend.InstalledApp{Source: catalog.SourceHomebrew, Ref: "tree", Package: "tree"}
	if err := b.Install(ctx, l, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Update(ctx, a, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Remove(ctx, a, nil); err != nil {
		t.Fatal(err)
	}
	l = catalog.Listing{Source: catalog.SourceHomebrew, Ref: "cask/codex", Package: "cask/codex"}
	a = backend.InstalledApp{Source: catalog.SourceHomebrew, Ref: "cask/codex", Package: "cask/codex"}
	if err := b.Install(ctx, l, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Update(ctx, a, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Remove(ctx, a, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"brew install --formula tree", "brew upgrade --formula tree", "brew uninstall --formula tree",
		"brew install --cask codex", "brew upgrade --cask codex", "brew uninstall --cask codex"}
	if !reflect.DeepEqual(r.calls, want) {
		t.Errorf("calls = %q", r.calls)
	}
	for _, bad := range []string{"--force", "Tree", "user/tap/tree", "", "cask/", "cask/--force", "cask/a/b"} {
		if b.Supports(catalog.Listing{Source: catalog.SourceHomebrew, Package: bad}) {
			t.Errorf("Supports(%q)", bad)
		}
		if err := b.Remove(ctx, backend.InstalledApp{Source: catalog.SourceHomebrew, Package: bad}, nil); err == nil {
			t.Errorf("Remove(%q) succeeded", bad)
		}
		l.Package = bad
		if err := b.Install(ctx, l, nil); err == nil {
			t.Errorf("Install(%q) succeeded", bad)
		}
	}
}

func TestUpdates(t *testing.T) {
	r := &fakeRunner{output: `{"formulae": [
		{"name": "pipx", "installed_versions": ["1.18.11"], "current_version": "1.18.12", "pinned": false},
		{"name": "held", "installed_versions": ["1.0"], "current_version": "2.0", "pinned": true}],
		"casks": [{"name": "codex", "installed_versions": ["0.177.1"], "current_version": "0.178.0"}]}`}
	ups, err := (&Backend{Runner: r, Path: "brew"}).Updates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []backend.AvailableUpdate{{Ref: "pipx", Scope: "user", Version: "1.18.12"},
		{Ref: "cask/codex", Scope: "user", Version: "0.178.0"}}
	if !reflect.DeepEqual(ups, want) {
		t.Errorf("updates = %+v", ups)
	}
	if r.calls[0] != "brew outdated --json=v2" {
		t.Errorf("call = %q", r.calls[0])
	}
}
