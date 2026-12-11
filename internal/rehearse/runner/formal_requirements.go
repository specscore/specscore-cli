package runner

// Feature: cli/rehearse/formal-evidence — requirement text in formal
// staleness (formal-specifications invalidation-rules, row "requirement text
// (REQ/AC) changes": statement approval re-confirm, fidelity review invalid,
// proof status and conformance unaffected).
//
// A model record holds, per declaration, a digest of the text of each REQ or
// AC the declaration formalizes, taken from the `formalizes` links of the
// provider check output (the Lean checker reports them as written in the
// `-- specscore:formalizes` lines). The digest is defined over the section of
// the Feature README the link resolves to:
//
//   - the section is the anchor's heading line (`#### REQ: <id>`, level 4,
//     or an `### AC: <id>` heading as spec lint reads it, level 3) and every
//     line after it up to, not including, the next Markdown ATX heading of
//     the anchor's level or higher (level 4 or less for a REQ, 3 or less for
//     an AC), or the end of the file; deeper sub-headings belong to the
//     section. Fenced code and HTML comments are read by
//     sourceref.ScanMarkdownLines, the scanner anchor validation uses, so a
//     heading inside them neither starts nor ends a section;
//   - it is normalized by removing a trailing carriage return and trailing
//     spaces and tabs from each line, then the blank lines at its end (it
//     starts with its heading), and joining the lines with "\n";
//   - the digest is "sha256:" followed by the lowercase hex SHA-256 of the
//     normalized text.
//
// Links resolve offline (sourceref.LocalResolver, which never fetches) as
// `specscore code deps` resolves citations: against the nearest project
// enclosing the scenario file (sourceref.ProjectResolvers), honouring its
// specscore.yaml identity and projects: mirrors. A link that does not resolve
// to exactly one such heading gets the empty digest, which is unknown and
// never matches: the approval then needs re-confirmation.
//
// Fidelity review: the MVP keeps no fidelity-review record, so Rehearse has
// nothing to mark invalid for that column; only statement approval is
// reported.

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/specscore/specscore-cli/pkg/sourceref"
)

// atxHeading matches a Markdown ATX heading line; its group is the markers.
var atxHeading = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]|$)`)

// requirementDigests returns, for each declaration, the digest of each REQ or
// AC it formalizes, resolved in the project nearest the scenario file in the
// repository at root. Each link is resolved once per call; with no links no
// resolver is built.
func requirementDigests(root, file string, links map[string][]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(links))
	if len(links) == 0 {
		return out
	}
	// Both paths are made absolute and symlink-free first: git reports the
	// repository root resolved (/private/var for /var on macOS), while a
	// scenario path may be relative or keep the symlink.
	root = resolvedPath(root)
	rel, err := filepath.Rel(root, resolvedPath(file))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		rel = filepath.Base(file) // outside the repository: the root's project
	}
	resolver := sourceref.ProjectResolvers(root, root)(rel)
	digests := map[string]string{}
	for decl, ls := range links {
		out[decl] = make(map[string]string, len(ls))
		for _, link := range ls {
			d, ok := digests[link]
			if !ok {
				d = requirementDigest(resolver, link)
				digests[link] = d
			}
			out[decl][link] = d
		}
	}
	return out
}

// resolvedPath returns path absolute, with the symbolic links of its longest
// existing ancestor resolved: a scenario file need not exist for its project
// to be found.
func resolvedPath(path string) string {
	path, _ = filepath.Abs(path)
	if resolved, err := evalSymlinksFn(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(resolvedPath(parent), filepath.Base(path))
}

// requirementDigest is the digest of the section link names, or "" when it
// does not resolve to exactly one REQ or AC heading.
func requirementDigest(resolver *sourceref.LocalResolver, link string) string {
	raw := link
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "specscore:") {
		raw = "specscore:" + raw
	}
	ref, err := sourceref.ParseReference(raw)
	if err != nil {
		return ""
	}
	content, err := resolver.ValidateFeatureCitation(ref)
	if err != nil {
		return ""
	}
	section, ok := requirementSection(string(content), ref.Fragment)
	if !ok {
		return ""
	}
	sum := sha256.Sum256([]byte(section))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// requirementSection returns the normalized section of content the fragment
// (req:<id> or ac:<id>, any case) names.
func requirementSection(content, fragment string) (string, bool) {
	isAnchor, anchorLevel, ok := sourceref.FeatureAnchorHeading(fragment)
	if !ok {
		return "", false
	}
	var section []string
	in := false
	sourceref.ScanMarkdownLines(content, func(line string, live bool) bool {
		level := 0
		if m := atxHeading.FindStringSubmatch(line); live && m != nil {
			level = len(m[1])
		}
		switch {
		case !in && level > 0 && isAnchor(line):
			in = true
		case in && level > 0 && level <= anchorLevel:
			return false
		}
		if in {
			section = append(section, line)
		}
		return true
	})
	if !in {
		return "", false
	}
	return normalizeSection(section), true
}

// normalizeSection removes trailing whitespace from each line and the blank
// lines at the end, and joins the lines with "\n". A section starts with its
// heading, so it has no leading blank line.
func normalizeSection(lines []string) string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimRight(l, " \t")
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// declarationLinks returns each declaration's formalizes links from a
// record's requirement digests.
func declarationLinks(digests map[string]map[string]string) map[string][]string {
	out := make(map[string][]string, len(digests))
	for decl, byLink := range digests {
		for link := range byLink {
			out[decl] = append(out[decl], link)
		}
	}
	return out
}

// requirementTextChanged reports whether the text of a REQ or AC a record's
// declarations formalize changed, is gone, or is unknown on either side. A
// record without requirement digests (written before they existed), or with
// a declaration holding none, is unknown, never current.
func requirementTextChanged(recorded, current map[string]map[string]string) bool {
	if len(recorded) == 0 {
		return true
	}
	for decl, byLink := range recorded {
		if len(byLink) == 0 {
			return true
		}
		for link, digest := range byLink {
			if digest == "" || current[decl][link] != digest {
				return true
			}
		}
	}
	return false
}
