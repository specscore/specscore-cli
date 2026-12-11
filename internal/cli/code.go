package cli

// Features implemented: cli/code

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/specscore/specscore-cli/pkg/exitcode"
	"github.com/specscore/specscore-cli/pkg/feature"
	"github.com/specscore/specscore-cli/pkg/projectdef"
	"github.com/specscore/specscore-cli/pkg/sourceref"
	"github.com/spf13/cobra"
)

// codeCommand returns the "code" command group.
func codeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "code",
		Short: "Query source code relationships to SpecsCore resources",
		Long: `Commands for querying source code relationships to SpecsCore resources.
Scans source files for specscore: annotations and URLs embedded in comments,
showing the resources (features, plans, docs) that code depends on.`,
	}
	cmd.AddCommand(
		codeDepsCommand(),
	)
	return cmd
}

func codeDepsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deps [flags]",
		Short: "Show SpecsCore resources that source files depend on",
		Long: `Shows the SpecsCore resources (features, plans, docs) that source files
depend on. Scans source files for specscore: annotations and URLs in comments
and lists the referenced resources.

This is a read-only command that scans the working tree and does not mutate anything.`,
		Args: cobra.NoArgs,
		RunE: runCodeDeps,
	}
	cmd.Flags().String("path", "**/*", "glob pattern to select files (e.g., pkg/**/*.go). Defaults to **/*: every file git does not ignore, or every file outside git")
	cmd.Flags().String("type", "", "filter results to a specific resource type: feature, plan, or doc")
	cmd.Flags().Bool("check", false, "validate typed relations and Feature #REQ/#AC citations against local configured repositories (offline; no fetch)")
	return cmd
}

// specscore:implements https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#req:offline-typed-source-link-check
func runCodeDeps(cmd *cobra.Command, _ []string) error {
	pathPattern, _ := cmd.Flags().GetString("path")
	typeFilter, _ := cmd.Flags().GetString("type")
	check, _ := cmd.Flags().GetBool("check")

	if typeFilter != "" && typeFilter != "feature" && typeFilter != "plan" && typeFilter != "doc" {
		return exitcode.InvalidArgsErrorf("invalid --type value: %s (must be feature, plan, or doc)", typeFilter)
	}

	files, err := sourceref.ExpandGlobPattern(pathPattern)
	if err != nil {
		return exitcode.InvalidArgsErrorf("invalid glob pattern %q: %v", pathPattern, err)
	}
	root, rootErr := feature.FindSpecRepoRoot(".")
	if check {
		// With no project at or above the working directory, nested projects
		// are still found from the scanned files.
		formalRoot := root
		if rootErr != nil {
			formalRoot = "."
		}
		if err := checkFormalConfigs(formalRoot, files); err != nil {
			return err
		}
	}
	if len(files) == 0 {
		return nil
	}

	result, err := sourceref.ScanFiles(files)
	if err != nil {
		return exitcode.UnexpectedErrorf("scanning files: %v", err)
	}
	warnSkippedFiles(cmd, result.Skipped)
	var resolverFor func(file string) *sourceref.LocalResolver
	if rootErr == nil {
		resolverFor = projectResolvers(root)
	}
	if check {
		if rootErr != nil {
			return exitcode.UnexpectedErrorf("resolving project for --check: %v", rootErr)
		}
		files := make([]string, 0, len(result.FileRefs)+len(result.ParseErrors))
		seenFiles := map[string]bool{}
		for file := range result.FileRefs {
			files = append(files, file)
			seenFiles[file] = true
		}
		for file := range result.ParseErrors {
			if !seenFiles[file] {
				files = append(files, file)
			}
		}
		sort.Strings(files)
		var failures []string
		for _, file := range files {
			for _, parseErr := range result.ParseErrors[file] {
				failures = append(failures, fmt.Sprintf("%s:%d: %s: %v", file, parseErr.Line, parseErr.Token, parseErr.Err))
			}
			resolver := resolverFor(file)
			refs := append([]*sourceref.Reference(nil), result.FileRefs[file]...)
			sort.Slice(refs, func(i, j int) bool { return refs[i].Canonical() < refs[j].Canonical() })
			for _, ref := range refs {
				if typeFilter != "" && ref.Type != typeFilter {
					continue
				}
				// --check makes an anchor-liveness claim for Feature, REQ, and AC
				// citations. Plan and doc references stay visible in the listing but
				// have no address model to validate yet.
				if ref.Type != "feature" {
					continue
				}
				if _, validateErr := resolver.ValidateFeatureCitation(ref); validateErr != nil {
					failures = append(failures, fmt.Sprintf("%s: %s: %v", formalizesLocation(result, file, ref), ref.Canonical(), validateErr))
				}
			}
		}
		if len(failures) > 0 {
			return exitcode.InvalidStateError("source citation validation failed:\n" + strings.Join(failures, "\n"))
		}
	}

	singleFile := len(result.FileRefs) == 1

	w := cmd.OutOrStdout()
	output := sourceref.FormatOutput(result, singleFile, typeFilter)
	if output != "" {
		_, _ = fmt.Fprint(w, output)
	}
	// The formalizes reverse index follows the listing. It concerns Feature
	// REQs and ACs only, so a --type of plan or doc leaves it out.
	if typeFilter == "" || typeFilter == "feature" {
		var keyOf func(file string, ref *sourceref.Reference) string
		if resolverFor != nil {
			keyOf = func(file string, ref *sourceref.Reference) string { return resolverFor(file).TargetKey(ref) }
		}
		if index := sourceref.FormatFormalizesIndex(result, keyOf); index != "" {
			// A formalizes link is a Feature citation, so the listing above
			// is never empty when the index exists.
			_, _ = fmt.Fprintln(w)
			_, _ = fmt.Fprint(w, index)
		}
	}

	return nil
}

// formalizesLocation is the file, followed by the lines of its formalizes
// directives that name ref ("file:3,8"), so a missing REQ or AC is reported where
// each formal proposition cites it. A reference no formalizes directive names is
// reported by file alone, as every citation always was.
func formalizesLocation(result *sourceref.ScanResult, file string, ref *sourceref.Reference) string {
	var lines []string
	for _, link := range result.Formalizes[file] {
		if link.Target.Canonical() == ref.Canonical() {
			lines = append(lines, strconv.Itoa(link.Line))
		}
	}
	if len(lines) == 0 {
		return file
	}
	return file + ":" + strings.Join(lines, ",")
}

// checkFormalConfigs fails when the specscore.yaml of any project the scan
// visits carries a malformed `formal:` block
// (repo-config#req:formal-block-shape): the working directory's project and the
// nearest project of every scanned file, nested ones included, whichever
// directory the command runs from. Any other config problem is left to the
// checks that already report it, and a project with no `formal:` block is
// untouched (repo-config#req:formal-block-optional).
// specscore:implements https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#req:formal-config-checked
func checkFormalConfigs(root string, files []string) error {
	rootOf := projectRootFinder(root)
	roots := []string{root}
	seen := map[string]bool{root: true}
	for _, file := range files {
		if r := rootOf(file); !seen[r] {
			seen[r] = true
			roots = append(roots, r)
		}
	}
	for _, r := range roots {
		_, err := projectdef.ReadFormalConfig(r)
		// A specscore.yaml that cannot be parsed fails the check, naming the
		// file and, when YAML reports one, its line. origin/main ignored that read error; a missing
		// brace is an ordinary typo and must not pass.
		_, formal := projectdef.AsFormalConfigError(err)
		if formal || errors.Is(err, projectdef.ErrSpecConfigSyntax) {
			return exitcode.InvalidStateErrorf("%s: %v", filepath.Join(r, projectdef.SpecConfigFile), err)
		}
	}
	return nil
}

// projectResolvers returns, for a scanned file, the resolver of the nearest
// project enclosing it: the closest directory between the file and the
// working directory with a specscore.yaml, or fallback (the working
// directory's project) when none has one. Scanned paths are relative to the
// working directory. A nested project's links thus resolve against that
// project, from wherever code deps runs.
// specscore:implements https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#req:nested-project-resolution
func projectResolvers(fallback string) func(file string) *sourceref.LocalResolver {
	rootOf := projectRootFinder(fallback)
	byRoot := map[string]*sourceref.LocalResolver{}
	return func(file string) *sourceref.LocalResolver {
		root := rootOf(file)
		if byRoot[root] == nil {
			byRoot[root] = sourceref.NewLocalResolver(filepath.Join(root, "spec"))
		}
		return byRoot[root]
	}
}

// projectRootFinder returns, for a scanned file, the root of the nearest
// project enclosing it: the closest directory between the file and the working
// directory with a specscore.yaml, else fallback.
func projectRootFinder(fallback string) func(file string) string {
	rootOf := map[string]string{} // a file's directory → its project's root
	return func(file string) string {
		dir := filepath.Dir(file)
		root, known := rootOf[dir]
		if !known {
			root = fallback
			for d := dir; d != "." && d != string(filepath.Separator); d = filepath.Dir(d) {
				if _, err := os.Stat(filepath.Join(d, projectdef.SpecConfigFile)); err == nil {
					root = d
					break
				}
			}
			rootOf[dir] = root
		}
		return root
	}
}

// warnSkippedFiles reports each file the scan skipped on stderr, in path
// order. A skipped file is a warning: it changes neither stdout nor the exit
// code (cli/code/deps#req:oversized-line-skipped).
// specscore:implements https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#req:oversized-line-skipped
func warnSkippedFiles(cmd *cobra.Command, skipped map[string]string) {
	paths := make([]string, 0, len(skipped))
	for path := range skipped {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: skipped: %s\n", path, skipped[path])
	}
}
