package runner

// Feature: cli/rehearse/formal-evidence — the requirement-text baseline is the
// committed approval record (specscore/specscore-cli#266, option 2; the
// founder's ruling of 2026-12-11).
//
// The approval record (formal-approvals.json) is written by the Lean
// checker's --write-approvals and pins, per declaration, the statement
// fingerprint, the model digest, the statement and the links. Lean cannot read
// Markdown as Rehearse does, so `specscore rehearse requirement-digests` adds
// to each declaration the digest of each REQ or AC it formalizes:
//
//	"approved": {
//	  "Wallet.reserve_le_balance": {
//	    "fingerprint": "…", "model": "…", "statement": "…",
//	    "formalizes": ["<REQ or AC URL>"],
//	    "requirement_digests": {"<REQ or AC URL>": "sha256:…"}
//	  }
//	}
//
// The digests are the ones formal_requirements.go defines and resolves, never
// a second definition. The Lean checker reads the record by key, so it ignores
// the extra field; --write-approvals rewrites the record without it, which
// fails closed: statement approval reads reconfirm until the digests are
// recorded again.
//
// When a check runs, Rehearse reads the record it names, wherever it is (the
// reusable workflow passes a trusted copy outside the checkout), and keeps a
// snapshot of the approved digests, for declarations whose approved
// fingerprint is the check's, in the record's inputs. The run judges its
// requirement text against that snapshot. A carried-forward record is judged
// against the record as committed (git show <HEAD>:<path>; on disk only
// outside Git) when it lies in the repository, gone or unreadable there being
// no baseline; a record outside the repository is judged against the
// snapshot. The baseline only ever comes from the approval record, never
// from the current text, so a rerun cannot clear a pending re-approval. A
// link with no approved digest, a declaration approved for another
// statement, or no record at all, is no baseline: statement approval reads
// reconfirm (requirement_baseline_missing).

import (
	"bytes"
	jsonv1 "encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
)

// approvalsFile returns the approval record a check output names, as a path
// on this machine: relative to the formal project (the directory the check
// ran in) or absolute, inside the repository at root or not (the reusable
// workflow's trusted copy). It is "" when the output names none.
func approvalsFile(root, project string, named *string) string {
	if named == nil || strings.TrimSpace(*named) == "" {
		return ""
	}
	p := filepath.FromSlash(*named)
	if !filepath.IsAbs(p) {
		if !insideRepository(project) {
			return ""
		}
		p = filepath.Join(root, filepath.FromSlash(project), p)
	}
	return p
}

// repoRelative returns path relative to root, slash-separated, both with
// symbolic links resolved (the file's directory when the file does not
// exist), or "" when path is empty or lies outside root.
func repoRelative(root, path string) string {
	if path == "" {
		return ""
	}
	resolved := canonicalPath(filepath.Join(canonicalPath(filepath.Dir(path)), filepath.Base(path)))
	rel, _ := filepath.Rel(canonicalPath(root), resolved) // both absolute
	rel = filepath.ToSlash(rel)
	if !insideRepository(rel) {
		return ""
	}
	return rel
}

// approvedEntry is the part of one approved declaration Rehearse reads.
type approvedEntry struct {
	Fingerprint        string            `json:"fingerprint"`
	RequirementDigests map[string]string `json:"requirement_digests"`
}

// parseApproved returns an approval record's approved declarations, or nil
// when data is not one.
func parseApproved(data []byte, err error) map[string]approvedEntry {
	if err != nil {
		return nil
	}
	var rec struct {
		Approved map[string]approvedEntry `json:"approved"`
	}
	if jsonv1.Unmarshal(data, &rec) != nil {
		return nil
	}
	return rec.Approved
}

// readApprovalFile reads the approval record at path as the check read it,
// from disk; nil when there is none.
func readApprovalFile(path string) map[string]approvedEntry {
	if path == "" {
		return nil
	}
	return parseApproved(osReadFileFn(path))
}

// readApprovalRecord returns the approved declarations of the record at rel
// (repository-relative) as committed at sha, or on disk when sha is empty (no
// Git); nil when there is no such record or it cannot be read.
func readApprovalRecord(root, sha, rel string) map[string]approvedEntry {
	if sha == "" {
		return parseApproved(osReadFileFn(filepath.Join(root, filepath.FromSlash(rel))))
	}
	return parseApproved(ExecCommandFn(root, "git", "show", sha+":"+rel))
}

// snapshotApproved returns, for each declaration whose approved fingerprint
// is the check's (fingerprints), the digest approved for each of its links
// that has one. A declaration approved for another statement contributes
// nothing.
func snapshotApproved(approved map[string]approvedEntry, fingerprints map[string]string, links map[string][]string) map[string]map[string]string {
	out := map[string]map[string]string{}
	for decl, ls := range links {
		entry, ok := approved[decl]
		if !ok || entry.Fingerprint == "" || entry.Fingerprint != fingerprints[decl] {
			continue
		}
		for _, link := range ls {
			if d := entry.RequirementDigests[link]; d != "" {
				if out[decl] == nil {
					out[decl] = map[string]string{}
				}
				out[decl][link] = d
			}
		}
	}
	return out
}

// baselineFor returns the approved digest for each declaration and link the
// record holds (recorded), "" where approved has none.
func baselineFor(approved, recorded map[string]map[string]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(recorded))
	for decl, byLink := range recorded {
		out[decl] = make(map[string]string, len(byLink))
		for link := range byLink {
			out[decl][link] = approved[decl][link]
		}
	}
	return out
}

// liveStaleness is a live check's judgement of statement approval, in the
// form an excluded run reports it: its requirement text against the approved
// baseline it just read, and reconfirm when a declaration is not approved as
// it stands.
func liveStaleness(out providerOutput, inputs FormalInputs) *FormalStaleness {
	baseline := inputs
	baseline.RequirementDigests = baselineFor(inputs.ApprovedRequirementDigests, inputs.RequirementDigests)
	st := EvaluateFormalStaleness(scenario.FormalModel, baseline, inputs)
	if !slices.ContainsFunc(out.Declarations, func(d providerDeclaration) bool { return !d.approved() }) {
		return &st
	}
	st.StatementApproval = ApprovalReconfirm
	if st.Reason == "" {
		st.Reason = ReasonDeclarationNotApproved
	}
	return &st
}

// RecordRequirementDigests adds to (or refreshes in) each declaration of the
// Lean approval record at file the digest of each REQ or AC its `formalizes`
// links name, resolved as a Rehearse run resolves them from the formal
// project at project (repository-relative; "" for the record's directory).
// It records the current text for a person to review and commit; it approves
// nothing. Every other value is kept as written; the file is laid out again
// (indented, keys sorted). When a link does not
// resolve, it writes nothing and returns the declaration and link pairs
// ("<declaration> <link>"), sorted.
func RecordRequirementDigests(file, project string) (unresolved []string, err error) {
	data, err := osReadFileFn(file)
	if err != nil {
		return nil, fmt.Errorf("cannot read the approval record: %w", err)
	}
	var top map[string]jsonv1.RawMessage
	var approved map[string]map[string]jsonv1.RawMessage
	if jsonv1.Unmarshal(data, &top) != nil || jsonv1.Unmarshal(top["approved"], &approved) != nil || approved == nil {
		return nil, fmt.Errorf("%s is not an approval record: no \"approved\" object", file)
	}
	if abs, err := filepath.Abs(file); err == nil {
		file = abs // a path relative to the working directory
	}
	dir := filepath.Dir(file)
	root := repoRootForDir(dir)
	if root == "" {
		root = dir
	}
	if project == "" {
		project = repoRelative(root, dir)
	}
	if !insideRepository(project) {
		return nil, fmt.Errorf("the formal project %q must be a path inside the repository %s", project, root)
	}
	links := make(map[string][]string, len(approved))
	for decl, entry := range approved {
		var ls []string
		if jsonv1.Unmarshal(entry["formalizes"], &ls) != nil || ls == nil {
			return nil, fmt.Errorf("approved declaration %q has no \"formalizes\" list", decl)
		}
		links[decl] = ls
	}
	digests := requirementDigests(root, "lean4", filepath.ToSlash(project), links)
	for decl, byLink := range digests {
		for link, d := range byLink {
			if d == "" {
				unresolved = append(unresolved, decl+" "+link)
			}
		}
		approved[decl]["requirement_digests"] = marshalKeepingText(byLink)
	}
	if len(unresolved) > 0 {
		slices.Sort(unresolved)
		return unresolved, nil
	}
	top["approved"] = marshalKeepingText(approved)
	return nil, osWriteFileFn(file, marshalKeepingText(top), 0o644)
}

// marshalKeepingText encodes v as indented JSON with a final newline,
// without escaping <, > and &, so the values a person reviews read as written.
func marshalKeepingText(v any) []byte {
	var buf bytes.Buffer
	enc := jsonv1.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v) // maps of strings and valid raw JSON always encode
	return buf.Bytes()
}
