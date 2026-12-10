package sourceref

import "testing"

func TestParseAndCanonicalizeOpenFlangeDirective(t *testing.T) {
	tests := []struct {
		name         string
		line         string
		relation     OpenFlangeRelation
		canonical    string
		wantLocal    bool
		wantRepo     string
		wantFragKind OpenFlangeFragmentKind
		wantFragID   string
	}{
		{
			name:         "produces local port uppercase prefix",
			line:         "// openflange:produces openflange:///banking-transaction-feed#PORT:transactions",
			relation:     OpenFlangeProduces,
			canonical:    "openflange:produces openflange:///banking-transaction-feed#port:transactions",
			wantLocal:    true,
			wantRepo:     "",
			wantFragKind: OpenFlangeFragmentPort,
			wantFragID:   "transactions",
		},
		{
			name:         "consumes local expectation with trailing comment",
			line:         "# openflange:consumes openflange:///banking-transaction-feed#Expectation:require-zero-values -- audit",
			relation:     OpenFlangeConsumes,
			canonical:    "openflange:consumes openflange:///banking-transaction-feed#expectation:require-zero-values",
			wantLocal:    true,
			wantRepo:     "",
			wantFragKind: OpenFlangeFragmentExpectation,
			wantFragID:   "require-zero-values",
		},
		{
			name:         "transforms cross-repo flow with ref",
			line:         "-- openflange:transforms openflange://github.com/acme/banking-flows/banking-transaction-feed?ref=main#Flow:ledger-to-auditor",
			relation:     OpenFlangeTransforms,
			canonical:    "openflange:transforms openflange://github.com/acme/banking-flows/banking-transaction-feed?ref=main#flow:ledger-to-auditor",
			wantLocal:    false,
			wantRepo:     "github.com/acme/banking-flows",
			wantFragKind: OpenFlangeFragmentFlow,
			wantFragID:   "ledger-to-auditor",
		},
		{
			name:         "implements cross-repo guarantee",
			line:         "/* openflange:implements openflange://github.com/acme/banking-flows/banking-transaction-feed#Guarantee:zero-included */",
			relation:     OpenFlangeImplements,
			canonical:    "openflange:implements openflange://github.com/acme/banking-flows/banking-transaction-feed#guarantee:zero-included",
			wantLocal:    false,
			wantRepo:     "github.com/acme/banking-flows",
			wantFragKind: OpenFlangeFragmentGuarantee,
			wantFragID:   "zero-included",
		},
		{
			name:         "implements system fragment uppercase prefix",
			line:         "// openflange:implements openflange:///banking-transaction-feed#System:producer",
			relation:     OpenFlangeImplements,
			canonical:    "openflange:implements openflange:///banking-transaction-feed#system:producer",
			wantLocal:    true,
			wantRepo:     "",
			wantFragKind: OpenFlangeFragmentSystem,
			wantFragID:   "producer",
		},
		{
			name:         "produces system-qualified dotted port",
			line:         "// openflange:produces openflange:///banking-transaction-feed#PORT:producer.outputs.events",
			relation:     OpenFlangeProduces,
			canonical:    "openflange:produces openflange:///banking-transaction-feed#port:producer.outputs.events",
			wantLocal:    true,
			wantRepo:     "",
			wantFragKind: OpenFlangeFragmentPort,
			wantFragID:   "producer.outputs.events",
		},
		{
			name:         "implements whole local flow without fragment",
			line:         "; openflange:implements openflange:///banking-transaction-feed",
			relation:     OpenFlangeImplements,
			canonical:    "openflange:implements openflange:///banking-transaction-feed",
			wantLocal:    true,
			wantRepo:     "",
			wantFragKind: OpenFlangeFragmentNone,
			wantFragID:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := ParseOpenFlangeDirective(tt.line)
			if err != nil {
				t.Fatalf("ParseOpenFlangeDirective(%q) error = %v", tt.line, err)
			}
			if d == nil {
				t.Fatalf("ParseOpenFlangeDirective(%q) = nil", tt.line)
			}
			if d.Relation != tt.relation {
				t.Fatalf("Relation = %q, want %q", d.Relation, tt.relation)
			}
			if got := d.Canonical(); got != tt.canonical {
				t.Fatalf("Canonical() = %q, want %q", got, tt.canonical)
			}
			if d.Target.IsLocal() != tt.wantLocal {
				t.Fatalf("IsLocal() = %v, want %v", d.Target.IsLocal(), tt.wantLocal)
			}
			if d.Target.RepoIdentity() != tt.wantRepo {
				t.Fatalf("RepoIdentity() = %q, want %q", d.Target.RepoIdentity(), tt.wantRepo)
			}
			if d.Target.FragmentKind != tt.wantFragKind || d.Target.FragmentID != tt.wantFragID {
				t.Fatalf("fragment = (%q, %q), want (%q, %q)", d.Target.FragmentKind, d.Target.FragmentID, tt.wantFragKind, tt.wantFragID)
			}
			if err := ValidateOpenFlangeDirective(d); err != nil {
				t.Fatalf("ValidateOpenFlangeDirective() = %v", err)
			}
		})
	}
}

func TestScanAndDetectOpenFlangeDirective(t *testing.T) {
	if got := ScanOpenFlangeDirective(`var s = "openflange:produces openflange:///feed"`); got != nil {
		t.Fatalf("string literal unexpectedly scanned: %+v", got)
	}
	if got := ScanOpenFlangeDirective("// openflange:unknown openflange:///feed"); got != nil {
		t.Fatalf("invalid directive unexpectedly scanned: %+v", got)
	}
	if got := ScanOpenFlangeDirective("// openflange:produces openflange:///feed#expectation:req-zero"); got != nil {
		t.Fatalf("incompatible produces->expectation directive unexpectedly scanned: %+v", got)
	}
	if got := ScanOpenFlangeDirective("% openflange:produces openflange:///feed#port:out"); got == nil || got.Relation != OpenFlangeProduces {
		t.Fatalf("valid comment directive not scanned: %+v", got)
	}
	if got, err := ParseOpenFlangeDirective("// regular comment"); err != nil || got != nil {
		t.Fatalf("plain comment = (%+v, %v), want (nil, nil)", got, err)
	}
}

func TestParseOpenFlangeErrors(t *testing.T) {
	badDirectives := []string{
		"// openflange:produces",
		"// openflange:depends openflange:///feed",
		"// openflange: openflange:///feed",
		"// openflange:produces https://example.com/feed",
		"// openflange:produces openflange:///feed?ref=main",
		"// openflange:produces openflange:///feed?foo=bar",
		"// openflange:produces openflange:///",
		"// openflange:produces openflange:///bad/nested",
		"// openflange:produces openflange://github.com/acme/repo",
		"// openflange:produces openflange://github.com/../repo/feed",
		"// openflange:produces openflange://github.com/acme/repo/BadID",
		"// openflange:produces openflange:///feed#bare",
		"// openflange:produces openflange:///feed#unknown:x",
		"// openflange:produces openflange:///feed#port:",
		"// openflange:produces openflange:///feed#port:%ZZ",
	}
	for _, raw := range badDirectives {
		if d, err := ParseOpenFlangeDirective(raw); err == nil {
			t.Fatalf("ParseOpenFlangeDirective(%q) succeeded with %+v, want error", raw, d)
		}
	}
}

func TestOpenFlangeValidationAndCanonicalFallbacks(t *testing.T) {
	if err := ValidateOpenFlangeDirective(nil); err == nil {
		t.Fatal("nil directive should fail")
	}
	if err := ValidateOpenFlangeTarget(nil); err == nil {
		t.Fatal("nil target should fail")
	}
	if got := (OpenFlangeDirective{}).Canonical(); got != "" {
		t.Fatalf("empty directive Canonical() = %q, want empty", got)
	}
	if got := (OpenFlangeTarget{ID: "feed", Fragment: "PORT:out"}).Canonical(); got != "openflange:///feed#port:out" {
		t.Fatalf("raw fragment Canonical() = %q", got)
	}
	if got := (OpenFlangeTarget{ID: "feed", Fragment: "custom-raw"}).Canonical(); got != "openflange:///feed#custom-raw" {
		t.Fatalf("opaque raw fragment Canonical() = %q", got)
	}

	invalidTargets := []*OpenFlangeTarget{
		{Host: "github.com", Org: "acme", Repo: "", ID: "feed"},
		{ID: "feed", Ref: "main"},
		{ID: "BadID"},
		{ID: "feed", FragmentKind: OpenFlangeFragmentPort, FragmentID: ""},
		{ID: "feed", FragmentKind: OpenFlangeFragmentKind("unknown"), FragmentID: "x"},
		{ID: "feed", Fragment: "unknown:x"},
	}
	for i, target := range invalidTargets {
		if err := ValidateOpenFlangeTarget(target); err == nil {
			t.Fatalf("case %d: ValidateOpenFlangeTarget(%+v) = nil, want error", i, target)
		}
		if err := ValidateOpenFlangeRelationTarget(OpenFlangeImplements, target); err == nil {
			t.Fatalf("case %d: ValidateOpenFlangeRelationTarget = nil, want error", i)
		}
	}

	// Relation-to-fragment rules.
	badRelations := []struct {
		rel OpenFlangeRelation
		raw string
	}{
		{OpenFlangeProduces, "openflange:///feed#expectation:require-zero"},
		{OpenFlangeConsumes, "openflange:///feed#guarantee:zero-included"},
		{OpenFlangeTransforms, "openflange:///feed#guarantee:zero-included"},
		{OpenFlangeTransforms, "openflange:///feed#expectation:require-zero"},
		{OpenFlangeRelation("unknown"), "openflange:///feed"},
	}
	for _, tc := range badRelations {
		if err := ValidateOpenFlangeRelationTargetString(tc.rel, tc.raw); err == nil {
			t.Fatalf("ValidateOpenFlangeRelationTargetString(%q, %q) = nil, want error", tc.rel, tc.raw)
		}
	}
	if err := ValidateOpenFlangeRelationTargetString(OpenFlangeProduces, "not-a-uri"); err == nil {
		t.Fatal("invalid URI string should fail")
	}
	if err := ValidateOpenFlangeRelationTargetString(OpenFlangeProduces, "openflange:///feed#guarantee:zero-included"); err != nil {
		t.Fatalf("valid produces guarantee failed: %v", err)
	}
	if _, err := ParseOpenFlangeTarget("openflange://github.com/acme/repo/feed?ref=HEAD"); err == nil {
		t.Fatal("symbolic ?ref=HEAD must be rejected")
	}
	if err := ValidateOpenFlangeTarget(&OpenFlangeTarget{Host: "github.com", Org: "acme", Repo: "repo", ID: "feed", Ref: "head"}); err == nil {
		t.Fatal("symbolic ?ref=head in struct must be rejected")
	}
}

func TestExtractOpenFlangeURLs(t *testing.T) {
	md := "# Feature: Demo\n\n" +
		"**Flows:** openflange:///local-flow, [ext](openflange://github.com/acme/flows/ext-flow#port:sys.outputs.out)\n\n" +
		"Inline example `openflange:///{id}` and `openflange:///ignored`.\n\n" +
		"<!-- openflange:///in-comment -->\n" +
		"<!--\nopenflange:///in-multiline-comment\n-->\n\n" +
		"```yaml\nurl: openflange:///in-fence\n```\n\n" +
		"Bad ref: openflange:///BadID.\n"

	refs := ExtractOpenFlangeURLs(md)
	if len(refs) != 3 {
		t.Fatalf("extracted %d refs, want 3: %+v", len(refs), refs)
	}
	if refs[0].Target == nil || refs[0].Target.ID != "local-flow" || refs[0].Line != 3 {
		t.Fatalf("ref[0] = %+v", refs[0])
	}
	if refs[1].Target == nil || refs[1].Target.ID != "ext-flow" || refs[1].Target.FragmentID != "sys.outputs.out" {
		t.Fatalf("ref[1] = %+v", refs[1])
	}
	if refs[2].Err == nil || refs[2].Raw != "openflange:///BadID" {
		t.Fatalf("ref[2] should fail parse: %+v", refs[2])
	}
}
