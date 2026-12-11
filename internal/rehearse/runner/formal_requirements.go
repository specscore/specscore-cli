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
//   - the section is the anchor's heading line (`#### REQ: <id>`, or an
//     `### AC: <id>` heading as spec lint reads it) and every line after it
//     up to, not including, the next Markdown ATX heading of any level
//     outside fenced code and HTML comments, or the end of the file;
//   - it is normalized by removing a trailing carriage return and trailing
//     spaces and tabs from each line, then the blank lines at its end (it
//     starts with its heading), and joining the lines with "\n";
//   - the digest is "sha256:" followed by the lowercase hex SHA-256 of the
//     normalized text.
//
// A link Rehearse cannot resolve offline to exactly one such heading
// (sourceref.LocalResolver, which never fetches) gets the empty digest, which
// is unknown and never matches: the approval then needs re-confirmation.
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

	"github.com/specscore/specscore-cli/pkg/feature"
	"github.com/specscore/specscore-cli/pkg/sourceref"
)

// atxHeading matches a Markdown ATX heading line of any level.
var atxHeading = regexp.MustCompile(`^ {0,3}#{1,6}(?:[ \t]|$)`)

// requirementDigests returns, for each declaration, the digest of each REQ or
// AC it formalizes, resolved from the repository at root.
func requirementDigests(root string, links map[string][]string) map[string]map[string]string {
	resolver := sourceref.NewLocalResolver(filepath.Join(root, "spec"))
	out := make(map[string]map[string]string, len(links))
	for decl, ls := range links {
		out[decl] = make(map[string]string, len(ls))
		for _, link := range ls {
			out[decl][link] = requirementDigest(resolver, link)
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
	kind, id, found := strings.Cut(fragment, ":")
	if !found {
		return "", false
	}
	var isAnchor func(string) bool
	switch strings.ToLower(kind) {
	case "req":
		isAnchor = func(line string) bool { return line == "#### REQ: "+id }
	case "ac":
		isAnchor = func(line string) bool { got, ok := feature.ACHeadingID(line); return ok && got == id }
	default:
		return "", false
	}
	var section []string
	in := false
	scanMarkdownHeadings(content, func(line string, heading bool) bool {
		switch {
		case !in && heading && isAnchor(line):
			in = true
		case in && heading:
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

// scanMarkdownHeadings calls fn for each line of content, with whether the
// line is an ATX heading outside fenced code and HTML comments, until fn
// returns false.
func scanMarkdownHeadings(content string, fn func(line string, heading bool) bool) {
	var fence string
	inComment := false
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimSpace(line)
		heading := false
		switch {
		case fence != "":
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
				fence = ""
			}
		case inComment:
			inComment = !strings.Contains(trimmed, "-->")
		case strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~"):
			fence = trimmed[:len(trimmed)-len(strings.TrimLeft(trimmed, trimmed[:1]))]
		case strings.HasPrefix(trimmed, "<!--"):
			inComment = !strings.Contains(trimmed[4:], "-->")
		default:
			heading = atxHeading.MatchString(line)
		}
		if !fn(line, heading) {
			return
		}
	}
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
// record without requirement digests (written before they existed) is
// unknown, never current.
func requirementTextChanged(recorded, current map[string]map[string]string) bool {
	if len(recorded) == 0 {
		return true
	}
	for decl, byLink := range recorded {
		for link, digest := range byLink {
			if digest == "" || current[decl][link] != digest {
				return true
			}
		}
	}
	return false
}
