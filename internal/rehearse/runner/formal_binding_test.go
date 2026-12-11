package runner

// Review of #265 (Codex Sol): a provider output counts only for the scenario's
// configured formal project (major 1), and its links resolve from the
// declaration's side, never from the scenario file (major 2).

import (
	jsonv1 "encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/cci"
	"github.com/specscore/specscore-cli/pkg/projectdef"
)

// formalizesLine is a Lean doc-comment `formalizes` directive line, built by
// concatenation so `code deps --check` does not read it as a citation here.
const formalizesLine = "-- " + "specscore:formalizes "

// leanLinks writes dir/name, a Lean source whose propositions formalize links.
func leanLinks(t *testing.T, dir, name string, links ...string) {
	t.Helper()
	var b strings.Builder
	for i, l := range links {
		fmt.Fprintf(&b, "/-- Proposition %d.\n%s%s\n-/\ntheorem p%d : True := trivial\n\n", i, formalizesLine, l, i)
	}
	writeFile(t, filepath.Join(dir, name), b.String())
}

// writeFormalConfig writes dir/specscore.yaml with a formal block listing
// projects, or no formal block when there are none.
func writeFormalConfig(t *testing.T, dir string, projects ...string) {
	t.Helper()
	body := projectdef.SchemaHeader + "\n"
	if len(projects) > 0 {
		body += "formal:\n  lean4:\n    projects:\n"
		for _, p := range projects {
			body += "      - " + p + "\n"
		}
	}
	writeFile(t, filepath.Join(dir, "specscore.yaml"), body)
}

// outputLinks returns every link the provider output's declarations claim.
func outputLinks(t *testing.T, data []byte) []string {
	t.Helper()
	var out providerOutput
	if err := jsonv1.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	var links []string
	for _, d := range out.Declarations {
		links = append(links, d.Formalizes...)
	}
	return links
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:output-bound-to-configured-project — a provider output counts only for the formal project configured for the scenario: two configured projects, models/reference checked and models/current claimed (review of #265, major 1)
func TestFormalProjectBinding(t *testing.T) {
	noGit(t)
	claimed := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) { m["project"] = "models/current" })
	links := outputLinks(t, claimed)
	setup := func(t *testing.T, configured []string, linked ...string) string {
		root := t.TempDir()
		for _, p := range []string{"models/reference", "models/current"} {
			dir := makeLeanProject(t, root, p)
			if err := os.Remove(filepath.Join(dir, "Links.lean")); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
		for _, p := range linked {
			leanLinks(t, filepath.Join(root, p), "Links.lean", links...)
		}
		writeFormalConfig(t, root, configured...)
		return root
	}
	both := []string{"models/reference", "models/current"}
	for name, c := range map[string]struct {
		configured, linked []string
		detail             string
	}{
		"both hold the declarations":     {both, both, "2 configured formal projects"},
		"only reference holds them":      {both, []string{"models/reference"}, `is not the scenario's formal project "models/reference"`},
		"only reference is configured":   {[]string{"models/reference"}, both, `is not the scenario's formal project "models/reference"`},
		"no formal block":                {nil, both, "no formal: block"},
		"no project holds them":          {both, nil, "no configured formal project"},
		"claimed project not configured": {[]string{"models/reference"}, []string{"models/current"}, "no configured formal project"},
	} {
		root := setup(t, c.configured, c.linked...)
		rep, status := runModel(t, claimed, root, formalOpts(root, false), StatusPass)
		if status != StatusInconclusive || rep.EvidenceClass == cci.EvidenceModelProved || !strings.Contains(rep.Detail, c.detail) {
			t.Errorf("%s: status %s class %s detail %q", name, status, rep.EvidenceClass, rep.Detail)
		}
	}

	// The configured project that holds the declarations is the one claimed.
	root := setup(t, both, "models/current")
	if rep, status := runModel(t, claimed, root, formalOpts(root, false), StatusPass); status != StatusPass || rep.EvidenceClass != cci.EvidenceModelProved {
		t.Fatalf("bound project: status %s class %s detail %q", status, rep.EvidenceClass, rep.Detail)
	}
	// Compared after resolving symbolic links: an alias of it is the same project.
	if err := os.Symlink(filepath.Join(root, "models", "current"), filepath.Join(root, "models", "alias")); err != nil {
		t.Fatal(err)
	}
	alias := mutateJSON(t, claimed, func(m map[string]any) { m["project"] = "models/alias" })
	if rep, status := runModel(t, alias, root, formalOpts(root, false), StatusPass); status != StatusPass || rep.EvidenceClass != cci.EvidenceModelProved {
		t.Fatalf("aliased project: status %s class %s detail %q", status, rep.EvidenceClass, rep.Detail)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — a link resolves in the project of the declaration that carries it, as code deps resolves it from the Lean file, not from the scenario file: the same short link in the root project and in services/payments (review of #265, major 2)
func TestReqTextDeclarationSide(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:acme/mono.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	const link = "feature/wallet#req:reserve"
	const section = "#### REQ: reserve\n\nPayments reserve the paid balance first."
	writeFile(t, filepath.Join(root, "spec", "features", "wallet", "README.md"), "# Feature: wallet\n\n## Requirements\n\n#### REQ: reserve\n\nThe root text.\n")
	payments := filepath.Join(root, "services", "payments")
	writeFile(t, filepath.Join(payments, "spec", "features", "wallet", "README.md"), "# Feature: wallet\n\n## Requirements\n\n"+section+"\n")
	model := makeLeanProject(t, root, "services/payments/model")
	leanLinks(t, model, "Reserve.lean", link)
	writeFormalConfig(t, payments, "services/payments/model")
	gitAt(t, root, "c1")
	check := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) {
		m["project"] = "services/payments/model"
		for _, d := range m["declarations"].([]any) {
			d.(map[string]any)["formalizes"] = []any{link}
		}
	})
	rep, _ := runModel(t, check, root, RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true}, StatusPass)
	if rep.ModelEvidence == nil {
		t.Fatalf("no model record: %+v", rep)
	}
	want := "sha256:" + sha256Hex([]byte(section))
	if got := rep.ModelEvidence.Inputs.RequirementDigests["Wallet.Credits.cashOut_forfeits_bonus"][link]; got != want {
		t.Fatalf("digest %q, want the services/payments section %q (detail %q)", got, want, rep.Detail)
	}
}

// runNamed is runModel for a scenario that names its formal project.
func runNamed(t *testing.T, data []byte, root, named string) (ScenarioReport, string) {
	t.Helper()
	work := t.TempDir()
	writeFile(t, filepath.Join(work, "check.json"), string(data))
	sc := &scenario.Scenario{Formal: scenario.FormalModel, EvidenceOutput: "check.json", FormalProject: named}
	var rep ScenarioReport
	status := applyFormalEvidence(&rep, sc, formalRun{file: filepath.Join(root, "s.md"), workDir: work, opts: formalOpts(root, false)}, StatusPass)
	rep.EvidenceClass = finishModelEvidence(&rep, status)
	return rep, status
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:output-bound-to-configured-project — **Formal-Project:** names the scenario's formal project when several configured projects hold the linked declarations; the output must then name that one
func TestFormalProjectNamed(t *testing.T) {
	noGit(t)
	claimed := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) { m["project"] = "models/current" })
	root := t.TempDir()
	makeLeanProject(t, root, "models/reference")
	makeLeanProject(t, root, "models/current")
	for named, detail := range map[string]string{
		"models/reference": `is not the scenario's formal project "models/reference"`,
		"models/other":     `**Formal-Project:** "models/other" is not a lean4 project`,
		"models":           `**Formal-Project:** "models" is not a lean4 project`,
	} {
		if named == "models/other" {
			if err := os.MkdirAll(filepath.Join(root, named), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		rep, status := runNamed(t, claimed, root, named)
		if status != StatusInconclusive || rep.EvidenceClass == cci.EvidenceModelProved || !strings.Contains(rep.Detail, detail) {
			t.Errorf("named %s: status %s class %s detail %q", named, status, rep.EvidenceClass, rep.Detail)
		}
	}
	if rep, status := runNamed(t, claimed, root, "models/missing"); status != StatusInconclusive || !strings.Contains(rep.Detail, "is not a lean4 project") {
		t.Errorf("named missing: %s %q", status, rep.Detail)
	}
	if rep, status := runNamed(t, claimed, root, "models/current"); status != StatusPass || rep.EvidenceClass != cci.EvidenceModelProved {
		t.Fatalf("named current: status %s class %s detail %q", status, rep.EvidenceClass, rep.Detail)
	}

	// A malformed formal block is named, and binds nothing.
	writeFormalConfig(t, root, "models/current", "models/missing")
	if rep, status := runModel(t, claimed, root, formalOpts(root, false), StatusPass); status != StatusInconclusive || !strings.Contains(rep.Detail, "invalid formal block") {
		t.Errorf("malformed block: %s %q", status, rep.Detail)
	}
}

// A link that does not parse is held by no project; an unreadable directory
// holds no link but hides none of the others.
func TestHoldsLinks(t *testing.T) {
	if canonicalFormalizes("https://specscore.org/x") != "unparsed:https://specscore.org/x" {
		t.Fatal("an unparsable link has a canonical form")
	}
	dir := t.TempDir()
	leanLinks(t, dir, "A.lean", recordedLinks[0])
	locked := filepath.Join(dir, "locked")
	writeFile(t, filepath.Join(locked, "B.lean"), "")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	exts := []string{".lean"}
	if !holdsLinks(dir, exts, []string{canonicalFormalizes(recordedLinks[0])}) ||
		holdsLinks(dir, exts, []string{canonicalFormalizes("https://specscore.org/x")}) || holdsLinks(dir, exts, nil) {
		t.Fatal("holdsLinks misreports")
	}
}

// The wallet example's layout: the formal project is itself a nested SpecScore
// project, whose own specscore.yaml lists it by its repository-relative path,
// with no configuration at the repository root.
func TestFormalProjectBindingNestedProjectIsFormalProject(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:acme/mono.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	makeLeanProject(t, root, "examples/lean-wallet")
	if err := os.Remove(filepath.Join(root, "specscore.yaml")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "examples", "lean-wallet", "specscore.yaml"),
		"project:\n  title: Lean wallet example\nformal:\n  lean4:\n    projects:\n      - examples/lean-wallet\n")
	gitAt(t, root, "c1")
	check := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) { m["project"] = "examples/lean-wallet" })
	rep, status := runModel(t, check, root, RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true}, StatusPass)
	if status != StatusPass || rep.EvidenceClass != cci.EvidenceModelProved {
		t.Fatalf("nested formal project: status %s class %s detail %q", status, rep.EvidenceClass, rep.Detail)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:stale-evidence-shown-stale — a link resolves from the Lean file that carries it, as code deps resolves it: one formal project, models, with a SpecScore project at models and another at models/Wallet, each with its own text for the same short link, and the theorem in models/Wallet/Reserve.lean (second review of #265, major 2)
func TestReqTextCarryingFile(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:acme/mono.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	const link = "feature/wallet#req:reserve"
	const walletSection = "#### REQ: reserve\n\nThe Wallet project's reserve text."
	models := makeLeanProject(t, root, "models")
	writeFile(t, filepath.Join(models, "specscore.yaml"), "project:\n  title: models\nformal:\n  lean4:\n    projects:\n      - models\n")
	writeFile(t, filepath.Join(models, "spec", "features", "wallet", "README.md"), "# Feature: wallet\n\n## Requirements\n\n#### REQ: reserve\n\nThe models project's reserve text.\n")
	writeFile(t, filepath.Join(models, "Wallet", "specscore.yaml"), "project:\n  title: wallet\n")
	writeFile(t, filepath.Join(models, "Wallet", "spec", "features", "wallet", "README.md"), "# Feature: wallet\n\n## Requirements\n\n"+walletSection+"\n")
	leanLinks(t, filepath.Join(models, "Wallet"), "Reserve.lean", link)
	gitAt(t, root, "c1")
	check := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) {
		m["project"] = "models"
		for _, d := range m["declarations"].([]any) {
			d.(map[string]any)["formalizes"] = []any{link}
		}
	})
	digest := func() string {
		rep, _ := runModel(t, check, root, RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true}, StatusPass)
		if rep.ModelEvidence == nil {
			t.Fatalf("no model record: %+v", rep)
		}
		return rep.ModelEvidence.Inputs.RequirementDigests["Wallet.Credits.cashOut_forfeits_bonus"][link]
	}
	if got, want := digest(), "sha256:"+sha256Hex([]byte(walletSection)); got != want {
		t.Fatalf("digest %q, want the models/Wallet section %q", got, want)
	}
	// A second carrier that resolves to the same section changes nothing.
	leanLinks(t, filepath.Join(models, "Wallet", "Sub"), "More.lean", link)
	if got, want := digest(), "sha256:"+sha256Hex([]byte(walletSection)); got != want {
		t.Fatalf("two carriers, one section: %q, want %q", got, want)
	}
	// A carrier that resolves to another section makes the text unknown.
	leanLinks(t, models, "Other.lean", link)
	if got := digest(); got != "" {
		t.Fatalf("carriers resolving to different sections: %q, want unknown", got)
	}
}

// bindingRepo lays out models/reference, models/current and models/next, all
// listed in the root's formal: block, with the recorded links carried by
// current and next, and records a check of current that the scenario at
// root/m.md names. It returns the root and the persisted report.
func bindingRepo(t *testing.T) (string, RunReport) {
	t.Helper()
	noGit(t)
	root := t.TempDir()
	for _, p := range []string{"models/reference", "models/current", "models/next"} {
		dir := makeLeanProject(t, root, p)
		if p == "models/reference" {
			if err := os.Remove(filepath.Join(dir, "Links.lean")); err != nil {
				t.Fatal(err)
			}
		}
	}
	scenarioFile(t, root, "models/current")
	claimed := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) { m["project"] = "models/current" })
	rep, status := runNamed(t, claimed, root, "models/current")
	if status != StatusPass {
		t.Fatalf("record: %s %q", status, rep.Detail)
	}
	rep.File, rep.Formal = filepath.Join(root, "m.md"), "model"
	return root, roundTrip(t, RunReport{Scenarios: []ScenarioReport{rep}})
}

// scenarioFile writes root/m.md, a model scenario naming project ("" for none).
func scenarioFile(t *testing.T, root, project string) {
	t.Helper()
	body := "# Rehearse: m\n\n**Formal:** model\n**Evidence-Output:** check.json\n"
	if project != "" {
		body += "**Formal-Project:** " + project + "\n"
	}
	writeFile(t, filepath.Join(root, "m.md"), body+"\n```bash\ntrue\n```\n")
}

// judgedBinding judges root/m.md's prior evidence as an excluded run does.
func judgedBinding(t *testing.T, root string, prior RunReport) FormalStaleness {
	t.Helper()
	got := []ScenarioReport{{File: filepath.Join(root, "m.md"), Status: StatusNotRun}}
	AttachPriorEvidence(got, prior, root, nil)
	return got[0].PriorEvidence[0].Staleness
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:output-bound-to-configured-project — carried-forward model evidence is bound again: once the scenario names another project, or the formal: block binds another one, the record is stale (third review of #265, major 1)
func TestPriorEvidenceRebinds(t *testing.T) {
	root, prior := bindingRepo(t)
	if st := judgedBinding(t, root, prior); st.Status != FormalCurrent {
		t.Fatalf("unchanged binding: %+v", st)
	}
	scenarioFile(t, root, "models/next")
	if st := judgedBinding(t, root, prior); st.Status != FormalStale || st.Reason != "formal_project_not_bound" {
		t.Errorf("label names models/next: %+v", st)
	}

	root, prior = bindingRepo(t)
	scenarioFile(t, root, "")
	writeFormalConfig(t, root, "models/reference", "models/next")
	if st := judgedBinding(t, root, prior); st.Status != FormalStale || st.Reason != "formal_project_not_bound" {
		t.Fatalf("formal: block binds models/next: %+v", st)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:output-bound-to-configured-project — the carrier scan reads the files code deps reads: a Git-ignored copy of a carrier, under its own specscore.yaml, neither carries the link nor changes its digest (third review of #265, major 2)
func TestCarriersSkipGitIgnored(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:acme/mono.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	const link = "feature/wallet#req:reserve"
	const section = "#### REQ: reserve\n\nThe models project's reserve text."
	models := makeLeanProject(t, root, "models")
	writeFile(t, filepath.Join(models, "specscore.yaml"), "project:\n  title: models\nformal:\n  lean4:\n    projects:\n      - models\n")
	writeFile(t, filepath.Join(models, "spec", "features", "wallet", "README.md"), "# Feature: wallet\n\n## Requirements\n\n"+section+"\n")
	leanLinks(t, models, "Reserve.lean", link)
	scratch := filepath.Join(models, ".scratch")
	writeFile(t, filepath.Join(models, ".gitignore"), ".scratch/\n")
	writeFile(t, filepath.Join(scratch, "specscore.yaml"), "project:\n  title: scratch\n")
	writeFile(t, filepath.Join(scratch, "spec", "features", "wallet", "README.md"), "# Feature: wallet\n\n## Requirements\n\n#### REQ: reserve\n\nScratch text.\n")
	leanLinks(t, scratch, "Reserve.lean", link)
	gitAt(t, root, "c1")
	check := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) {
		m["project"] = "models"
		for _, d := range m["declarations"].([]any) {
			d.(map[string]any)["formalizes"] = []any{link}
		}
	})
	rep, _ := runModel(t, check, root, RunOptions{Dir: root, GitSHA: "c1", ProvenanceResolved: true}, StatusPass)
	if rep.ModelEvidence == nil {
		t.Fatalf("no model record: %+v", rep)
	}
	if got, want := rep.ModelEvidence.Inputs.RequirementDigests["Wallet.Credits.cashOut_forfeits_bonus"][link], "sha256:"+sha256Hex([]byte(section)); got != want {
		t.Fatalf("digest %q, want the tracked carrier's %q", got, want)
	}
	// Binding selects the same files: once only the ignored copy carries the
	// link, the project no longer holds it.
	claimed := []string{canonicalFormalizes(link)}
	if !holdsLinks(models, []string{".lean"}, claimed) {
		t.Fatal("the tracked carrier does not hold the link")
	}
	if err := os.Remove(filepath.Join(models, "Reserve.lean")); err != nil {
		t.Fatal(err)
	}
	if holdsLinks(models, []string{".lean"}, claimed) {
		t.Fatal("a Git-ignored copy holds the link")
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:output-bound-to-configured-project — Sol's input: the check ran through the alias models/current → reference and recorded the canonical models/reference; once the alias points to models/next, the carried-forward record is stale (third review of #265, major 1)
func TestPriorEvidenceRebindsAlias(t *testing.T) {
	noGit(t)
	root := t.TempDir()
	makeLeanProject(t, root, "models/reference")
	makeLeanProject(t, root, "models/next")
	alias := filepath.Join(root, "models", "current")
	if err := os.Symlink("reference", alias); err != nil {
		t.Fatal(err)
	}
	writeFormalConfig(t, root, "models/current", "models/next")
	scenarioFile(t, root, "models/current")
	claimed := mutateJSON(t, readFixture(t, fixturePass), func(m map[string]any) { m["project"] = "models/reference" })
	rep, status := runNamed(t, claimed, root, "models/current")
	if status != StatusPass {
		t.Fatalf("record: %s %q", status, rep.Detail)
	}
	rep.File, rep.Formal = filepath.Join(root, "m.md"), "model"
	prior := roundTrip(t, RunReport{Scenarios: []ScenarioReport{rep}})
	if st := judgedBinding(t, root, prior); st.Status != FormalCurrent {
		t.Fatalf("alias unchanged: %+v", st)
	}
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("next", alias); err != nil {
		t.Fatal(err)
	}
	if st := judgedBinding(t, root, prior); st.Status != FormalStale || st.Reason != "formal_project_not_bound" {
		t.Fatalf("alias switched to models/next: %+v", st)
	}
}
