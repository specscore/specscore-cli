package sourceref

import (
	"fmt"
	"regexp"
	"strings"
)

// OpenFlangeRelation is the semantic relationship between a source location
// and an OpenFlange pipe, pipeline, descriptive flow, or contract clause.
type OpenFlangeRelation string

const (
	OpenFlangeProduces   OpenFlangeRelation = "produces"
	OpenFlangeConsumes   OpenFlangeRelation = "consumes"
	OpenFlangeTransforms OpenFlangeRelation = "transforms"
	OpenFlangeImplements OpenFlangeRelation = "implements"
)

// OpenFlangeFragmentKind identifies the intra-flow contract element addressed
// by an OpenFlange URI fragment.
type OpenFlangeFragmentKind string

const (
	OpenFlangeFragmentNone        OpenFlangeFragmentKind = ""
	OpenFlangeFragmentSystem      OpenFlangeFragmentKind = "system"
	OpenFlangeFragmentPort        OpenFlangeFragmentKind = "port"
	OpenFlangeFragmentGuarantee   OpenFlangeFragmentKind = "guarantee"
	OpenFlangeFragmentExpectation OpenFlangeFragmentKind = "expectation"
	OpenFlangeFragmentFlow        OpenFlangeFragmentKind = "flow"
)

// OpenFlangeTarget represents a parsed openflange:///{id} or
// openflange://{host}/{org}/{repo}/{id} reference, with optional ?ref= pin and
// optional #port:, #guarantee:, #expectation:, or #flow: fragment.
type OpenFlangeTarget struct {
	Host         string                 `json:"host,omitempty"`
	Org          string                 `json:"org,omitempty"`
	Repo         string                 `json:"repo,omitempty"`
	ID           string                 `json:"id"`
	Ref          string                 `json:"ref,omitempty"`
	FragmentKind OpenFlangeFragmentKind `json:"fragment_kind,omitempty"`
	FragmentID   string                 `json:"fragment_id,omitempty"`
	Fragment     string                 `json:"fragment,omitempty"`
}

// OpenFlangeDirective is a parsed openflange:(produces|consumes|transforms|implements)
// source annotation.
type OpenFlangeDirective struct {
	Relation OpenFlangeRelation `json:"relation"`
	Target   *OpenFlangeTarget  `json:"target"`
	Line     int                `json:"line,omitempty"`
}

var (
	openFlangeCommentRe    = regexp.MustCompile(`^\s*(//|#|--|/\*|\*|%|;)\s*openflange:`)
	openFlangeDirectiveRe  = regexp.MustCompile(`\bopenflange:(produces|consumes|transforms|implements)\s+([^\s]+)`)
	openFlangeAnyRe        = regexp.MustCompile(`\bopenflange:([A-Za-z][A-Za-z0-9-]*)`)
	openFlangeIDRe         = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	openFlangeFragmentIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// DetectOpenFlangeDirective reports whether line contains an openflange:
// directive preceded by a recognized comment prefix.
func DetectOpenFlangeDirective(line string) bool {
	return openFlangeCommentRe.MatchString(line)
}

// ScanOpenFlangeDirective scans one source line and returns nil when it has no
// valid comment-prefixed OpenFlange directive or fails relation/target validation.
func ScanOpenFlangeDirective(line string) *OpenFlangeDirective {
	if !DetectOpenFlangeDirective(line) {
		return nil
	}
	d, err := ParseOpenFlangeDirective(line)
	if err != nil {
		return nil
	}
	if err := ValidateOpenFlangeDirective(d); err != nil {
		return nil
	}
	return d
}

// ParseOpenFlangeDirective parses one openflange:(produces|consumes|transforms|implements)
// directive from a line. Lines with no openflange: marker return (nil, nil).
func ParseOpenFlangeDirective(line string) (*OpenFlangeDirective, error) {
	if m := openFlangeDirectiveRe.FindStringSubmatch(line); m != nil {
		target, err := ParseOpenFlangeTarget(m[2])
		if err != nil {
			return nil, err
		}
		return &OpenFlangeDirective{
			Relation: OpenFlangeRelation(m[1]),
			Target:   target,
		}, nil
	}
	if m := openFlangeAnyRe.FindStringSubmatch(line); m != nil {
		rel := OpenFlangeRelation(m[1])
		if isKnownOpenFlangeRelation(rel) {
			return nil, fmt.Errorf("malformed openflange directive: expected relation and target")
		}
		return nil, fmt.Errorf("unknown openflange relation %q", m[1])
	}
	if strings.Contains(line, "openflange:") {
		return nil, fmt.Errorf("malformed openflange directive: expected openflange:(produces|consumes|transforms|implements) <target>")
	}
	return nil, nil
}

// ParseOpenFlangeTarget parses an openflange:///{id} or
// openflange://{host}/{org}/{repo}/{id} target URI with optional ?ref= pin and
// optional #port:, #guarantee:, #expectation:, or #flow: fragment.
func ParseOpenFlangeTarget(raw string) (*OpenFlangeTarget, error) {
	if !strings.HasPrefix(raw, "openflange://") {
		return nil, fmt.Errorf("invalid openflange target %q: expected openflange:// URI", raw)
	}
	rest := strings.TrimPrefix(raw, "openflange://")
	body, gitRef, fragment, err := splitReferenceParts(rest)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(strings.TrimSpace(gitRef), "HEAD") {
		return nil, fmt.Errorf("symbolic ?ref=%s is not allowed in %q; pin an immutable commit", gitRef, raw)
	}
	kind, fragID, err := parseOpenFlangeFragment(fragment)
	if err != nil {
		return nil, err
	}
	canonicalFrag := ""
	if kind != OpenFlangeFragmentNone {
		canonicalFrag = string(kind) + ":" + fragID
	}

	if strings.HasPrefix(body, "/") {
		if gitRef != "" {
			return nil, fmt.Errorf("same-repository openflange reference %q must not carry ?ref=", raw)
		}
		id := strings.TrimPrefix(body, "/")
		if !openFlangeIDRe.MatchString(id) {
			return nil, fmt.Errorf("invalid openflange target id %q in %q", id, raw)
		}
		return &OpenFlangeTarget{
			ID:           id,
			FragmentKind: kind,
			FragmentID:   fragID,
			Fragment:     canonicalFrag,
		}, nil
	}

	parts := strings.Split(body, "/")
	if len(parts) != 4 {
		return nil, fmt.Errorf("invalid cross-repo openflange target %q: expected openflange://{host}/{org}/{repo}/{id}", raw)
	}
	host, org, repo, id := parts[0], parts[1], parts[2], parts[3]
	for _, seg := range []string{host, org, repo} {
		if !isSafePathSegment(seg) {
			return nil, fmt.Errorf("invalid cross-repo openflange target %q: unsafe authority segment", raw)
		}
	}
	if !openFlangeIDRe.MatchString(id) {
		return nil, fmt.Errorf("invalid openflange target id %q in %q", id, raw)
	}
	return &OpenFlangeTarget{
		Host:         host,
		Org:          org,
		Repo:         repo,
		ID:           id,
		Ref:          gitRef,
		FragmentKind: kind,
		FragmentID:   fragID,
		Fragment:     canonicalFrag,
	}, nil
}

// IsLocal reports whether the target refers to an OpenFlange artifact in the
// current repository (`openflange:///{id}`).
func (t OpenFlangeTarget) IsLocal() bool {
	return t.Host == ""
}

// RepoIdentity returns `{host}/{org}/{repo}` for cross-repository targets, or
// an empty string for same-repository targets.
func (t OpenFlangeTarget) RepoIdentity() string {
	if t.Host == "" {
		return ""
	}
	return t.Host + "/" + t.Org + "/" + t.Repo
}

// Canonical returns the canonical openflange:// URI with lowercase fragment
// prefix normalization (`#port:`, `#guarantee:`, `#expectation:`, `#flow:`).
func (t OpenFlangeTarget) Canonical() string {
	var b strings.Builder
	b.WriteString("openflange://")
	if t.Host != "" {
		b.WriteString(t.Host)
		b.WriteByte('/')
		b.WriteString(t.Org)
		b.WriteByte('/')
		b.WriteString(t.Repo)
	}
	b.WriteByte('/')
	b.WriteString(t.ID)
	if t.Ref != "" {
		b.WriteString("?ref=")
		b.WriteString(t.Ref)
	}
	if frag := canonicalOpenFlangeFragment(t.FragmentKind, t.FragmentID, t.Fragment); frag != "" {
		b.WriteByte('#')
		b.WriteString(frag)
	}
	return b.String()
}

// Canonical returns the canonical `openflange:<relation> <target>` directive
// string, or an empty string if the directive has no relation or target.
func (d OpenFlangeDirective) Canonical() string {
	if d.Target == nil || d.Relation == "" {
		return ""
	}
	return "openflange:" + string(d.Relation) + " " + d.Target.Canonical()
}

// ValidateOpenFlangeTarget validates the structural fields of an OpenFlangeTarget.
func ValidateOpenFlangeTarget(t *OpenFlangeTarget) error {
	_, err := validateOpenFlangeTarget(t)
	return err
}

func validateOpenFlangeTarget(t *OpenFlangeTarget) (OpenFlangeFragmentKind, error) {
	if t == nil {
		return OpenFlangeFragmentNone, fmt.Errorf("openflange target is nil")
	}
	if t.Host != "" || t.Org != "" || t.Repo != "" {
		for _, seg := range []string{t.Host, t.Org, t.Repo} {
			if !isSafePathSegment(seg) {
				return OpenFlangeFragmentNone, fmt.Errorf("invalid cross-repo openflange target: incomplete or unsafe authority")
			}
		}
	} else if t.Ref != "" {
		return OpenFlangeFragmentNone, fmt.Errorf("same-repository openflange reference must not carry ?ref=")
	}
	if strings.EqualFold(strings.TrimSpace(t.Ref), "HEAD") {
		return OpenFlangeFragmentNone, fmt.Errorf("symbolic ?ref=%s is not allowed; pin an immutable commit", t.Ref)
	}
	if !openFlangeIDRe.MatchString(t.ID) {
		return OpenFlangeFragmentNone, fmt.Errorf("invalid openflange target id %q", t.ID)
	}
	kind, _, err := resolveOpenFlangeFragment(t)
	return kind, err
}

// ValidateOpenFlangeRelationTarget checks that relation and target are valid
// and compatible under openflange-references#req:relation-targets.
func ValidateOpenFlangeRelationTarget(relation OpenFlangeRelation, target *OpenFlangeTarget) error {
	kind, err := validateOpenFlangeTarget(target)
	if err != nil {
		return err
	}
	switch relation {
	case OpenFlangeProduces:
		if kind == OpenFlangeFragmentExpectation {
			return fmt.Errorf("openflange produces target must not be an expectation")
		}
	case OpenFlangeConsumes:
		if kind == OpenFlangeFragmentGuarantee {
			return fmt.Errorf("openflange consumes target must not be a guarantee")
		}
	case OpenFlangeTransforms:
		if kind == OpenFlangeFragmentGuarantee || kind == OpenFlangeFragmentExpectation {
			return fmt.Errorf("openflange transforms target must be a flow, system, or port")
		}
	case OpenFlangeImplements:
		return nil
	default:
		return fmt.Errorf("unknown openflange relation %q", relation)
	}
	return nil
}

// ValidateOpenFlangeDirective validates a parsed OpenFlangeDirective.
func ValidateOpenFlangeDirective(d *OpenFlangeDirective) error {
	if d == nil {
		return fmt.Errorf("nil openflange directive")
	}
	return ValidateOpenFlangeRelationTarget(d.Relation, d.Target)
}

// ValidateOpenFlangeRelationTargetString parses raw and validates it against
// relation in one step.
func ValidateOpenFlangeRelationTargetString(relation OpenFlangeRelation, raw string) error {
	target, err := ParseOpenFlangeTarget(raw)
	if err != nil {
		return err
	}
	return ValidateOpenFlangeRelationTarget(relation, target)
}

func isKnownOpenFlangeRelation(rel OpenFlangeRelation) bool {
	switch rel {
	case OpenFlangeProduces, OpenFlangeConsumes, OpenFlangeTransforms, OpenFlangeImplements:
		return true
	default:
		return false
	}
}

func parseOpenFlangeFragment(fragment string) (OpenFlangeFragmentKind, string, error) {
	if fragment == "" {
		return OpenFlangeFragmentNone, "", nil
	}
	colon := strings.IndexByte(fragment, ':')
	if colon <= 0 {
		return OpenFlangeFragmentNone, "", fmt.Errorf("unsupported openflange fragment %q; expected #system:<id>, #port:<id>, #guarantee:<id>, #expectation:<id>, or #flow:<id>", fragment)
	}
	prefix := strings.ToLower(fragment[:colon])
	id := fragment[colon+1:]
	switch OpenFlangeFragmentKind(prefix) {
	case OpenFlangeFragmentSystem, OpenFlangeFragmentPort, OpenFlangeFragmentGuarantee, OpenFlangeFragmentExpectation, OpenFlangeFragmentFlow:
		if !openFlangeFragmentIDRe.MatchString(id) {
			return OpenFlangeFragmentNone, "", fmt.Errorf("malformed openflange #%s fragment id %q", prefix, id)
		}
		return OpenFlangeFragmentKind(prefix), id, nil
	default:
		return OpenFlangeFragmentNone, "", fmt.Errorf("unsupported openflange fragment %q; expected #system:<id>, #port:<id>, #guarantee:<id>, #expectation:<id>, or #flow:<id>", fragment)
	}
}

func resolveOpenFlangeFragment(t *OpenFlangeTarget) (OpenFlangeFragmentKind, string, error) {
	if t.FragmentKind != OpenFlangeFragmentNone || t.FragmentID != "" {
		switch t.FragmentKind {
		case OpenFlangeFragmentSystem, OpenFlangeFragmentPort, OpenFlangeFragmentGuarantee, OpenFlangeFragmentExpectation, OpenFlangeFragmentFlow:
			if !openFlangeFragmentIDRe.MatchString(t.FragmentID) {
				return OpenFlangeFragmentNone, "", fmt.Errorf("malformed openflange #%s fragment id %q", t.FragmentKind, t.FragmentID)
			}
			return t.FragmentKind, t.FragmentID, nil
		default:
			return OpenFlangeFragmentNone, "", fmt.Errorf("unsupported openflange fragment kind %q", t.FragmentKind)
		}
	}
	return parseOpenFlangeFragment(t.Fragment)
}

func canonicalOpenFlangeFragment(kind OpenFlangeFragmentKind, id, raw string) string {
	if kind != OpenFlangeFragmentNone && id != "" {
		return string(kind) + ":" + encodeFragment(id)
	}
	if raw == "" {
		return ""
	}
	if parsedKind, parsedID, err := parseOpenFlangeFragment(raw); err == nil && parsedKind != OpenFlangeFragmentNone {
		return string(parsedKind) + ":" + encodeFragment(parsedID)
	}
	return encodeFragment(raw)
}

// LocatedOpenFlangeRef records one openflange:// URL found in Markdown text.
type LocatedOpenFlangeRef struct {
	Raw    string            `json:"raw"`
	Line   int               `json:"line"`
	Target *OpenFlangeTarget `json:"target,omitempty"`
	Err    error             `json:"-"`
}

var (
	openFlangeURLRe = regexp.MustCompile(`openflange:(?://|/)[^\s<>"'` + "`" + `()\[\]]*`)
	inlineCodeRe    = regexp.MustCompile("`+[^`]*`+")
)

// ExtractOpenFlangeURLs scans Markdown for openflange: URLs (bare or inside
// Markdown links), skipping fenced code blocks, HTML comments, and inline code spans.
func ExtractOpenFlangeURLs(markdown string) []LocatedOpenFlangeRef {
	var out []LocatedOpenFlangeRef
	scanMarkdownLinesSkippingCodeAndComments(markdown, func(lineNo int, cleanedLine string) {
		for _, raw := range openFlangeURLRe.FindAllString(cleanedLine, -1) {
			tok := strings.TrimRight(raw, ".,;:")
			target, err := ParseOpenFlangeTarget(tok)
			out = append(out, LocatedOpenFlangeRef{
				Raw:    tok,
				Line:   lineNo,
				Target: target,
				Err:    err,
			})
		}
	})
	return out
}

// scanMarkdownLinesSkippingCodeAndComments invokes fn(lineNo, cleanedLine) for
// every Markdown line outside fenced code blocks and HTML comments, with inline
// code spans stripped.
func scanMarkdownLinesSkippingCodeAndComments(markdown string, fn func(lineNo int, cleanedLine string)) {
	inComment := false
	var fence byte
	fenceLength := 0
	for i, line := range strings.Split(markdown, "\n") {
		lineNo := i + 1
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if fence != 0 {
			if marker, length := fenceMarker(trimmed); marker == fence && length >= fenceLength && strings.TrimSpace(trimmed[length:]) == "" {
				fence, fenceLength = 0, 0
			}
			continue
		}
		if inComment {
			if strings.Contains(trimmed, "-->") {
				inComment = false
			}
			continue
		}
		if strings.Contains(trimmed, "<!--") {
			if !strings.Contains(trimmed[strings.Index(trimmed, "<!--")+4:], "-->") {
				inComment = true
			}
			continue
		}
		if marker, length := fenceMarker(trimmed); marker != 0 {
			fence, fenceLength = marker, length
			continue
		}
		cleaned := inlineCodeRe.ReplaceAllString(strings.TrimSuffix(line, "\r"), "")
		fn(lineNo, cleaned)
	}
}
