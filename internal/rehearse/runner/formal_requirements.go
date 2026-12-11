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
// the declaration's side, exactly as `specscore code deps` resolves them: from
// each provider source file in the formal project the output names (the files
// code deps scans there, see formalizesCarriers) that carries a `specscore:formalizes` line for the link, against the
// nearest SpecScore project enclosing that file (sourceref.ProjectResolvers),
// honouring its specscore.yaml identity and projects: mirrors. The scenario
// file's location plays no part. A link that no file carries, that resolves
// to no single heading, or whose carrying files resolve to different sections
// gets the empty digest, which is unknown and never matches: the approval
// then needs re-confirmation.
//
// Baseline: a model record keeps the digests its run read, which name the
// declarations and links it is judged for. They are judged against the
// digests the committed approval record holds (formal_approvals.go), never
// against an earlier run's, so neither a rerun nor a fresh checkout clears a
// pending re-approval (specscore/specscore-cli#266).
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
// AC it formalizes, resolved from the provider's source files that carry the
// link in the formal project (repository-relative) of the repository at root.
// Each link is resolved once per call; with no links nothing is scanned.
func requirementDigests(root, provider, project string, links map[string][]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(links))
	if len(links) == 0 {
		return out
	}
	root = canonicalPath(root)
	var carriers map[string][]string
	if insideRepository(project) {
		carriers = formalizesCarriers(canonicalPath(filepath.Join(root, filepath.FromSlash(project))), formalProviders[provider].sourceExts)
	}
	resolverFor := sourceref.ProjectResolvers(root, root)
	digests := map[string]string{}
	for decl, ls := range links {
		out[decl] = make(map[string]string, len(ls))
		for _, link := range ls {
			d, ok := digests[link]
			if !ok {
				d = carriedDigest(root, resolverFor, carriers[canonicalFormalizes(link)], link)
				digests[link] = d
			}
			out[decl][link] = d
		}
	}
	return out
}

// carriedDigest is the digest of the section link names, resolved from each
// of files (the provider sources that carry it) as code deps resolves it:
// "" when no file carries it, when it does not resolve, or when two files
// resolve it to different sections.
func carriedDigest(root string, resolverFor func(file string) *sourceref.LocalResolver, files []string, link string) string {
	ref, err := parseLink(link)
	if err != nil {
		return ""
	}
	digest, key := "", ""
	for i, file := range files {
		rel, err := filepath.Rel(root, file)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "" // a carrier outside the repository resolves nowhere here
		}
		resolver := resolverFor(rel)
		d, k := requirementDigest(resolver, ref), resolver.TargetKey(ref)
		if i > 0 && (d != digest || k != key) {
			return ""
		}
		digest, key = d, k
	}
	return digest
}

// parseLink parses a formalizes link, a short one included.
func parseLink(link string) (*sourceref.Reference, error) {
	raw := link
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "specscore:") {
		raw = "specscore:" + raw
	}
	return sourceref.ParseReference(raw)
}

// requirementDigest is the digest of the section link names, or "" when it
// does not resolve to exactly one REQ or AC heading.
func requirementDigest(resolver *sourceref.LocalResolver, ref *sourceref.Reference) string {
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

// requirementTextStatus compares, for each declaration and link of a record,
// the approved digest (baseline, built by baselineFor) with the current one.
// changed: an approved digest differs from the current one (the text changed,
// is gone or no longer resolves). missing: there is nothing approved to
// compare with (no baseline at all, as in a record written before requirement
// digests existed, a declaration holding none, or a link without one).
func requirementTextStatus(baseline, current map[string]map[string]string) (changed, missing bool) {
	if len(baseline) == 0 {
		return false, true
	}
	for decl, byLink := range baseline {
		if len(byLink) == 0 {
			missing = true
		}
		for link, digest := range byLink {
			switch {
			case digest == "":
				missing = true
			case current[decl][link] != digest:
				changed = true
			}
		}
	}
	return changed, missing
}
