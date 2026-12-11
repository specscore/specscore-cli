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
// A carried-forward model record is judged against the record as committed
// (git show <HEAD>:<path>; on disk only outside Git), for the declarations and
// links the check reported. A link the record holds no digest for, a record
// that approves another statement (fingerprint) for the declaration, or no
// readable record at all, is unknown: statement approval reads reconfirm.

import (
	"bytes"
	jsonv1 "encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// approvalsPath returns the repository-relative path of the approval record a
// check output names (relative to the formal project, the directory the check
// ran in, or absolute), or "" when it names none, or one outside the
// repository at root.
func approvalsPath(root, project string, named *string) string {
	if named == nil || strings.TrimSpace(*named) == "" || !insideRepository(project) {
		return ""
	}
	p := filepath.FromSlash(*named)
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, filepath.FromSlash(project), p)
	}
	return repoRelative(root, p)
}

// repoRelative returns path relative to root, slash-separated, both with
// symbolic links resolved (the file's directory when the file does not
// exist), or "" when it lies outside root.
func repoRelative(root, path string) string {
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

// readApprovalRecord returns the approved declarations of the record at rel
// (repository-relative) as committed at sha, or on disk when sha is empty (no
// Git). It returns nil when there is no record or it cannot be read.
func readApprovalRecord(root, sha, rel string) map[string]approvedEntry {
	if rel == "" {
		return nil
	}
	var data []byte
	var err error
	if sha == "" {
		data, err = osReadFileFn(filepath.Join(root, filepath.FromSlash(rel)))
	} else {
		data, err = ExecCommandFn(root, "git", "show", sha+":"+rel)
	}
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

// approvedRequirementDigests returns, for each declaration and link of the
// recorded check, the digest the approval record at sha holds for it, or ""
// when it holds none or approves another statement for the declaration.
func approvedRequirementDigests(root, sha string, recorded FormalInputs) map[string]map[string]string {
	approved := readApprovalRecord(root, sha, recorded.Approvals)
	out := make(map[string]map[string]string, len(recorded.RequirementDigests))
	for decl, byLink := range recorded.RequirementDigests {
		entry, ok := approved[decl]
		ok = ok && entry.Fingerprint != "" && entry.Fingerprint == recorded.Fingerprints[decl]
		out[decl] = make(map[string]string, len(byLink))
		for link := range byLink {
			if ok {
				out[decl][link] = entry.RequirementDigests[link]
			} else {
				out[decl][link] = ""
			}
		}
	}
	return out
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
