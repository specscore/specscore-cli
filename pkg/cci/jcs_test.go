package cci

import (
	"encoding/json"
	"math"
	"testing"
)

func TestCanonicalize_RFC8785Vectors(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "key-order-invariance",
			raw:  `{"z": 1, "a": 2, "m": {"d": 4, "b": 3}}`,
			want: `{"a":2,"m":{"b":3,"d":4},"z":1}`,
		},
		{
			name: "integers-and-negative-zero",
			raw:  `{"neg":-42,"pos":42,"zero":0,"negzero":-0,"big":18446744073709551615}`,
			want: `{"big":18446744073709551615,"neg":-42,"negzero":0,"pos":42,"zero":0}`,
		},
		{
			name: "strings-and-escapes-rfc8785",
			raw:  `{"ctrl":"\u0000\u001f\b\f\n\r\t\"\\","html":"<>&","utf8":"€😀"}`,
			want: `{"ctrl":"\u0000\u001f\b\f\n\r\t\"\\","html":"<>&","utf8":"€😀"}`,
		},
		{
			name: "arrays-booleans-null",
			raw:  `[ true , false , null , [ 1 , "x" ] ]`,
			want: `[true,false,null,[1,"x"]]`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CanonicalizeJSON([]byte(tc.raw))
			if err != nil {
				t.Fatalf("CanonicalizeJSON(%s) error: %v", tc.raw, err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %s, want %s", string(got), tc.want)
			}
		})
	}
}

func TestCanonicalize_GoTypesAndStructs(t *testing.T) {
	if got, err := Canonicalize(nil); err != nil || string(got) != "null" {
		t.Fatalf("Canonicalize(nil) = (%q, %v)", got, err)
	}
	type emptyStruct struct{}
	type sample struct {
		Untagged  string
		Zebra     int            `json:"zebra"`
		Alpha     string         `json:"alpha"`
		OmitEmpty string         `json:"omit_empty,omitempty"`
		Ignored   string         `json:"-"`
		Default   bool           `json:",omitempty"`
		ZeroBool  bool           `json:"zero_bool,omitempty"`
		ZeroInt   int64          `json:"zero_int,omitempty"`
		ZeroUint  uint64         `json:"zero_uint,omitempty"`
		ZeroFloat float64        `json:"zero_float,omitempty"`
		NilPtr    *int           `json:"nil_ptr,omitempty"`
		NullPtr   *int           `json:"null_ptr"`
		NilSlice  []string       `json:"nil_slice"`
		NilMap    map[string]int `json:"nil_map"`
		Nested    emptyStruct    `json:"nested,omitempty"`
		Arr       [2]int         `json:"arr"`
		unexp     string
	}
	v := sample{
		Untagged: "u",
		Zebra:    7,
		Alpha:    "ok",
		Ignored:  "secret",
		Default:  true,
		Arr:      [2]int{1, 2},
		unexp:    "hidden",
	}
	got, err := Canonicalize(v)
	if err != nil {
		t.Fatalf("Canonicalize error: %v", err)
	}
	want := `{"Default":true,"Untagged":"u","alpha":"ok","arr":[1,2],"nested":{},"nil_map":null,"nil_slice":null,"null_ptr":null,"zebra":7}`
	if string(got) != want {
		t.Fatalf("got %s, want %s", string(got), want)
	}

	// Also test uint, float64(-0.0), float64(42.0), nil interface, pointer, and array/slice errors.
	got2, err := Canonicalize(map[string]any{
		"nil":      nil,
		"uint":     uint(9),
		"negzero":  math.Copysign(0, -1),
		"intfloat": float64(42),
		"false":    false,
		"nonempty": []int{3, 4},
	})
	if err != nil {
		t.Fatalf("Canonicalize map error: %v", err)
	}
	want2 := `{"false":false,"intfloat":42,"negzero":0,"nil":null,"nonempty":[3,4],"uint":9}`
	if string(got2) != want2 {
		t.Fatalf("got2 %s, want %s", string(got2), want2)
	}
}

func TestCanonicalize_RejectsInvalidInputs(t *testing.T) {
	badInputs := []struct {
		name string
		val  any
	}{
		{"float64-fractional", 1.5},
		{"float32-fractional", float32(2.25)},
		{"nan", math.NaN()},
		{"pos-inf", math.Inf(1)},
		{"neg-inf", math.Inf(-1)},
		{"float-out-of-range-pos", float64(1e20)},
		{"float-out-of-range-neg", float64(-1e20)},
		{"non-ascii-map-key", map[string]int{"café": 1}},
		{"non-ascii-struct-key", struct {
			Bad int `json:"café"`
		}{Bad: 1}},
		{"non-string-map-key", map[int]string{1: "a"}},
		{"invalid-utf8-string", string([]byte{0xff, 0xfe})},
		{"unsupported-func", func() {}},
		{"bad-element-in-slice", []any{1.5}},
		{"bad-element-in-map", map[string]any{"ok": 1.5}},
		{"bad-element-in-struct", struct {
			X float64 `json:"x"`
		}{X: 1.5}},
		{"bad-json-number-float", json.Number("1.5")},
		{"bad-json-number-exp", json.Number("1e2")},
		{"bad-json-number-neg-overflow", json.Number("-99999999999999999999999")},
		{"bad-json-number-pos-overflow", json.Number("99999999999999999999999")},
	}
	for _, tc := range badInputs {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := Canonicalize(tc.val); err == nil {
				t.Fatalf("expected error for %s, got %s", tc.name, string(got))
			}
		})
	}

	badJSON := []string{
		`{`,
		`{"a":1}{"b":2}`,
		`{"a":1.5}`,
		`{"a":1e3}`,
		`{"über":1}`,
	}
	for _, raw := range badJSON {
		if got, err := CanonicalizeJSON([]byte(raw)); err == nil {
			t.Fatalf("CanonicalizeJSON(%q) succeeded with %s, want error", raw, string(got))
		}
	}
}
