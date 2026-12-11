package planstore

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// A project nested in a subdirectory with its own specscore.yaml is its own
// source project: the enclosing repository's committed routing and spec/plans
// are not its own. Its own plans_repo routes to <nested>/spec/plans.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/plan#ac:nested-project-has-own-plans
func TestResolveNestedProjectUsesItsOwnConfigAndPlans(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "acme", "app")
	initRepo(t, repo, "git@github.com:acme/app.git")
	t.Setenv("HOME", t.TempDir())
	write(t, filepath.Join(repo, RepoConfigFile), "plans_repo: acme/app\n")
	nested := filepath.Join(repo, "examples", "w")
	write(t, filepath.Join(nested, RepoConfigFile), "project:\n  title: W\n")

	got, err := Resolve(repo, ReadOnly)
	if err != nil || got.PlansDir != filepath.Join(realPath(t, repo), "spec", "plans") {
		t.Fatalf("root project = %#v, %v", got, err)
	}
	if _, err := Resolve(nested, ReadOnly); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("a nested project must not inherit the root's plans_repo: %v", err)
	}
	// Resolving from a subdirectory of the nested project finds the same project.
	write(t, filepath.Join(nested, "go", "credits.go"), "package credits\n")
	if _, err := Resolve(filepath.Join(nested, "go"), ReadOnly); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("a subdirectory of the nested project resolves as that project: %v", err)
	}
	// A relative source root names the same project.
	t.Chdir(repo)
	if _, err := Resolve(filepath.Join("examples", "w"), ReadOnly); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("a relative nested source root resolves as that project: %v", err)
	}

	write(t, filepath.Join(nested, RepoConfigFile), "project:\n  title: W\nplans_repo: acme/app\n")
	got, err = Resolve(nested, Write)
	if err != nil {
		t.Fatal(err)
	}
	want := realPath(t, nested)
	if got.SourceRoot != want || got.PlansCheckout != want || got.PlansDir != filepath.Join(want, "spec", "plans") || got.External || got.SourceRepo != "github.com/acme/app" {
		t.Fatalf("nested same-repo resolution = %#v, want root %s", got, want)
	}

	// A user-layer route that sends the repository to itself also lands in the
	// nested project's own spec/plans, even before that directory exists.
	write(t, filepath.Join(nested, RepoConfigFile), "project:\n  title: W\n")
	home := t.TempDir()
	t.Setenv("HOME", home)
	write(t, filepath.Join(home, UserConfigFile), "plan_repos:\n  acme/app: [acme/app]\n")
	got, err = Resolve(nested, ReadOnly)
	if err != nil || got.PlansDir != filepath.Join(want, "spec", "plans") {
		t.Fatalf("user-routed nested resolution = %#v, %v", got, err)
	}
}

// An external route keys its namespace by the checkout's identity, which a
// nested project shares with the root project, so the two would mix their
// Plans in one spec/plans/{host}/{org}/{repo}/. The route is refused,
// naming the fix, before any checkout is looked up (specscore-cli#260).
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/plan#ac:nested-project-external-route-refused
func TestResolveNestedProjectRefusesExternalRoute(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "acme", "app")
	initRepo(t, repo, "git@github.com:acme/app.git")
	home := t.TempDir()
	t.Setenv("HOME", home)
	write(t, filepath.Join(home, UserConfigFile), "plan_repos:\n  acme/plans: [acme/app]\n")
	nested := filepath.Join(repo, "examples", "w")
	write(t, filepath.Join(nested, RepoConfigFile), "project:\n  title: W\n")

	want := realPath(t, nested)
	_, err := Resolve(nested, ReadOnly)
	if !errors.Is(err, ErrRouteUnresolved) || !strings.Contains(err.Error(), want+" is a project nested") || !strings.Contains(err.Error(), "plans_repo: github.com/acme/app in "+filepath.Join(want, RepoConfigFile)) {
		t.Fatalf("a nested project's external route must be refused with the fix: %v", err)
	}

	// A route set in the nested project's own local file outranks
	// specscore.yaml, so the fix names the local file.
	write(t, filepath.Join(nested, LocalConfigFile), "plans_repo: acme/plans\n")
	_, err = Resolve(nested, ReadOnly)
	if !errors.Is(err, ErrRouteUnresolved) || !strings.Contains(err.Error(), "plans_repo: github.com/acme/app in "+filepath.Join(want, LocalConfigFile)) {
		t.Fatalf("a local external route must name the local file as the fix: %v", err)
	}
	write(t, filepath.Join(nested, LocalConfigFile), "{}\n")

	// Its own self-route resolves to its own spec/plans.
	write(t, filepath.Join(nested, RepoConfigFile), "project:\n  title: W\nplans_repo: acme/app\n")
	got, err := Resolve(nested, ReadOnly)
	if err != nil || got.External || got.PlansDir != filepath.Join(want, "spec", "plans") {
		t.Fatalf("a nested self-route = %#v, %v", got, err)
	}
}
