package cli

// Client for formal/'s lifecycle-oracle, the executable Lean model of the
// SpecsCore status lifecycle (formal/README.md, "Oracle protocol"). The
// differential test (lcmodel_differential_test.go) sends every case to one
// oracle process and compares its answers with what the real `change-status`
// commands do. Nothing in this file knows a transition rule: rules come only
// from the oracle (the model) or from running production code.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"testing"
)

// lcOracleEnv names the built oracle binary. Unset: the differential test is
// skipped, so a plain `go test ./...` needs no Lean toolchain. Set but missing:
// the test fails, never skips.
const lcOracleEnv = "SPECSCORE_LIFECYCLE_ORACLE"

// lcRequest is one oracle request. Optional protocol fields are pointers so an
// absent flag and a blank one stay distinct (README: "Present means the flag
// was given, even with a blank value").
type lcRequest struct {
	Op                    string   `json:"op"`
	Kind                  string   `json:"kind,omitempty"`
	From                  string   `json:"from,omitempty"`
	To                    string   `json:"to,omitempty"`
	Note                  *string  `json:"note,omitempty"`
	Successor             *string  `json:"successor,omitempty"`
	SuccessorExists       *bool    `json:"successorExists,omitempty"`
	Evidence              *string  `json:"evidence,omitempty"`
	Repo                  *string  `json:"repo,omitempty"`
	Commit                *string  `json:"commit,omitempty"`
	Branch                *string  `json:"branch,omitempty"`
	CurrentSeverity       *string  `json:"currentSeverity,omitempty"`
	Severity              *string  `json:"severity,omitempty"`
	Reason                *string  `json:"reason,omitempty"`
	Notes                 *string  `json:"notes,omitempty"`
	IdeaType              string   `json:"ideaType,omitempty"`
	PromotesTo            string   `json:"promotesTo,omitempty"`
	FeatureStatuses       []string `json:"featureStatuses,omitempty"`
	AmendedFrom           *string  `json:"amendedFrom,omitempty"`
	ReceiptDisproved      *bool    `json:"receiptDisproved,omitempty"`
	ControlNamesMechanism *bool    `json:"controlNamesMechanism,omitempty"`
}

// lcEffect is one effect as the oracle reports it. Index is a pointer so the
// protocol's `"index": null` (an index sync the spec names no path for) stays
// distinct from a named index.
type lcEffect struct {
	Effect    string  `json:"effect"`
	Surface   string  `json:"surface,omitempty"`
	From      string  `json:"from,omitempty"`
	To        string  `json:"to,omitempty"`
	Dir       string  `json:"dir,omitempty"`
	Key       string  `json:"key,omitempty"`
	Value     string  `json:"value,omitempty"`
	Successor string  `json:"successor,omitempty"`
	Text      string  `json:"text,omitempty"`
	Field     string  `json:"field,omitempty"`
	Index     *string `json:"index"`
}

// lcResult is one `transition` answer.
type lcResult struct {
	OK            bool       `json:"ok"`
	Error         string     `json:"error,omitempty"`
	Allowed       bool       `json:"allowed"`
	Kind          string     `json:"kind"`
	From          string     `json:"from"`
	To            string     `json:"to"`
	Status        string     `json:"status"`
	Exit          int        `json:"exit"`
	Effects       []lcEffect `json:"effects"`
	Reason        string     `json:"reason"`
	Detail        string     `json:"detail"`
	LegalTargets  []string   `json:"legalTargets"`
	DerivedStatus *string    `json:"derivedStatus"`
}

// lcArc is one legal transition in the oracle's `list` answer.
type lcArc struct {
	From              string     `json:"from"`
	To                string     `json:"to"`
	NoteRequired      bool       `json:"noteRequired"`
	SuccessorRequired bool       `json:"successorRequired"`
	Effects           []lcEffect `json:"effects"`
}

// lcKindTable is one kind's whole table in the oracle's `list` answer.
type lcKindTable struct {
	Kind                string   `json:"kind"`
	Statuses            []string `json:"statuses"`
	Targets             []string `json:"targets"`
	DerivedTargets      []string `json:"derivedTargets"`
	Derived             []string `json:"derived"`
	Initial             string   `json:"initial"`
	InitialOnly         []string `json:"initialOnly"`
	Terminal            []string `json:"terminal"`
	NoteFlag            string   `json:"noteFlag"`
	SuccessorFlag       bool     `json:"successorFlag"`
	StatusSurface       string   `json:"statusSurface"`
	FromCaseInsensitive bool     `json:"fromCaseInsensitive"`
	Transitions         []lcArc  `json:"transitions"`
}

// lcOraclePath returns the oracle binary named by the environment, or "" when
// the variable is unset. A set variable naming a missing file fails the test.
func lcOraclePath(t *testing.T) string {
	t.Helper()
	path := os.Getenv(lcOracleEnv)
	if path == "" {
		return ""
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("INCONCLUSIVE: %s=%s is not available (%v); build it with `cd formal && lake build lifecycle-oracle`", lcOracleEnv, path, err)
	}
	return path
}

// lcAsk sends every request to one oracle process and returns the raw answer
// lines, one per request. The process must answer every line with ok:true and
// exit 0, or the test fails: a broken harness never passes.
func lcAsk(t *testing.T, oracle string, reqs []lcRequest) []json.RawMessage {
	t.Helper()
	var in bytes.Buffer
	enc := json.NewEncoder(&in)
	for _, r := range reqs {
		if err := enc.Encode(r); err != nil {
			t.Fatalf("encoding oracle request: %v", err)
		}
	}
	cmd := exec.Command(oracle)
	cmd.Stdin = &in
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("oracle failed: %v\n%s", err, stderr.String())
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	var lines []json.RawMessage
	for sc.Scan() {
		line := append([]byte(nil), sc.Bytes()...)
		var probe struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(line, &probe); err != nil {
			t.Fatalf("oracle line %d is not JSON: %q: %v", len(lines), line, err)
		}
		if !probe.OK {
			req, _ := json.Marshal(reqs[len(lines)])
			t.Fatalf("oracle refused request %s: %s", req, probe.Error)
		}
		lines = append(lines, line)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("reading oracle output: %v", err)
	}
	if len(lines) != len(reqs) {
		t.Fatalf("oracle answered %d of %d requests", len(lines), len(reqs))
	}
	return lines
}

// lcOracleTransitions asks the oracle to decide every request.
func lcOracleTransitions(t *testing.T, oracle string, reqs []lcRequest) []lcResult {
	t.Helper()
	lines := lcAsk(t, oracle, reqs)
	out := make([]lcResult, len(lines))
	for i, line := range lines {
		if err := json.Unmarshal(line, &out[i]); err != nil {
			t.Fatalf("decoding oracle answer %d %q: %v", i, line, err)
		}
	}
	return out
}

// lcOracleTables asks the oracle for every kind's whole table.
func lcOracleTables(t *testing.T, oracle string) map[string]lcKindTable {
	t.Helper()
	lines := lcAsk(t, oracle, []lcRequest{{Op: "list"}})
	var answer struct {
		Kinds []lcKindTable `json:"kinds"`
	}
	if err := json.Unmarshal(lines[0], &answer); err != nil {
		t.Fatalf("decoding oracle list: %v", err)
	}
	out := map[string]lcKindTable{}
	for _, k := range answer.Kinds {
		out[k.Kind] = k
	}
	return out
}

// lcEnvUint reads an unsigned setting. A malformed value fails the test rather
// than silently running with a different seed or case count.
func lcEnvUint(t *testing.T, name string, def uint64) uint64 {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	n, err := strconv.ParseUint(v, 10, 64)
	if err != nil {
		t.Fatalf("%s=%q is not an unsigned integer: %v", name, v, err)
	}
	return n
}

func lcStr(s string) *string { return &s }
func lcBool(b bool) *bool    { return &b }
