package sourceref

import (
	"os"
	"path/filepath"

	"github.com/specscore/specscore-cli/pkg/projectdef"
)

// ProjectResolvers returns, for a file, the resolver of the nearest project
// enclosing it: the closest directory between the file and base with a
// specscore.yaml, or fallback when none has one. file is relative to base
// ("" for the working directory); base itself is not searched, its project
// is fallback. A nested project's links thus resolve against that project.
// Resolvers are built once per project root. `specscore code deps` and
// Rehearse's requirement digests both resolve links this way.
// specscore:implements https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#req:nested-project-resolution
func ProjectResolvers(base, fallback string) func(file string) *LocalResolver {
	rootOf := ProjectRootFinder(base, fallback)
	byRoot := map[string]*LocalResolver{}
	return func(file string) *LocalResolver {
		root := rootOf(file)
		if byRoot[root] == nil {
			byRoot[root] = NewLocalResolver(filepath.Join(root, "spec"))
		}
		return byRoot[root]
	}
}

// ProjectRootFinder returns, for a file relative to base, the root of the
// nearest project enclosing it: the closest directory between the file and
// base with a specscore.yaml, joined to base, else fallback. Roots are
// remembered per directory.
func ProjectRootFinder(base, fallback string) func(file string) string {
	rootOf := map[string]string{} // a file's directory → its project's root
	return func(file string) string {
		dir := filepath.Dir(file)
		root, known := rootOf[dir]
		if !known {
			root = fallback
			for d := dir; d != "." && d != string(filepath.Separator); d = filepath.Dir(d) {
				if _, err := os.Stat(filepath.Join(base, d, projectdef.SpecConfigFile)); err == nil {
					root = filepath.Join(base, d)
					break
				}
			}
			rootOf[dir] = root
		}
		return root
	}
}
