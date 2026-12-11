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
// Links resolve offline (sourceref.LocalResolver, which never fetches) from
// the declaration's side, as `specscore code deps` resolves the same link in
// the Lean file that carries it: against the nearest SpecScore project
// enclosing the formal project the provider output names
// (sourceref.ProjectResolvers), honouring its specscore.yaml identity and
// projects: mirrors. The scenario file's location plays no part. The output
// carries no per-declaration source path, so the formal project's directory
// stands for each declaration's file. A link that does not resolve to exactly
// one such heading gets the empty digest, which is unknown and never matches:
// the approval then needs re-confirmation.
//
// Known limit (a design question, not settled here): the baseline these
// digests are compared with is the previous report's record. A text change is
// flagged only against previously recorded evidence. A fresh model run
// records the current text as its new baseline and does not carry an earlier
// pending re-approval forward, so a successful rerun clears it.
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
// AC it formalizes, resolved in the SpecScore project nearest the formal
// project (repository-relative) in the repository at root. Each link is
// resolved once per call; with no links no resolver is built.
func requirementDigests(root, project string, links map[string][]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(links))
	if len(links) == 0 {
		return out
	}
	if !insideRepository(project) {
		project = "." // a record that names no usable project: the root's
	}
	// A file directly in the formal project, as code deps scans its sources.
	resolver := sourceref.ProjectResolvers(root, root)(filepath.Join(filepath.FromSlash(project), "_"))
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
