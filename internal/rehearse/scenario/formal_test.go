package scenario

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseFormalMetadata(t *testing.T) {
	sc, err := ParseBytes("m.md", []byte("**Verifies:** x#ac:y\n**Formal:** Model\n**Evidence-Output:** out/check.json\n**Tags:** Lean, slow, lean\n"))
	if err != nil {
		t.Fatal(err)
	}
	if sc.Formal != FormalModel {
		t.Errorf("Formal = %q, want %q", sc.Formal, FormalModel)
	}
	if sc.EvidenceOutput != filepath.Join("out", "check.json") {
		t.Errorf("EvidenceOutput = %q", sc.EvidenceOutput)
	}
	if want := []string{"lean", "slow", FormalTag}; !slices.Equal(sc.Tags, want) {
		t.Errorf("Tags = %v, want %v", sc.Tags, want)
	}
	if !sc.HasTag(" FORMAL ") || sc.HasTag("other") {
		t.Errorf("HasTag misreports tags %v", sc.Tags)
	}
}

func TestParseWithoutFormalMetadataHasNoTags(t *testing.T) {
	sc, err := ParseBytes("p.md", []byte("**Verifies:** x#ac:y\n\n```bash\ntrue\n```\n"))
	if err != nil {
		t.Fatal(err)
	}
	if sc.Formal != "" || sc.EvidenceOutput != "" || sc.Tags == nil || len(sc.Tags) != 0 || sc.HasTag(FormalTag) {
		t.Errorf("plain scenario has formal metadata: %+v", sc)
	}
}

func TestParseRejectsMalformedFormalMetadata(t *testing.T) {
	for name, meta := range map[string]string{
		"unknown kind":      "**Formal:** proof\n**Evidence-Output:** a.json\n",
		"no output":         "**Formal:** conformance\n",
		"output, no formal": "**Evidence-Output:** a.json\n",
		"absolute":          "**Formal:** model\n**Evidence-Output:** /tmp/a.json\n",
		"escapes":           "**Formal:** model\n**Evidence-Output:** ../a.json\n",
		"dot":               "**Formal:** model\n**Evidence-Output:** ./\n",
	} {
		if _, err := ParseBytes("bad.md", []byte(meta)); err == nil || !strings.Contains(err.Error(), "bad.md") {
			t.Errorf("%s: err = %v, want a parse error naming the file", name, err)
		}
	}
}
