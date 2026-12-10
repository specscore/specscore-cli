// Package cci implements the stdlib-only Content-Addressed Invocation
// (cci/action-envelope/v0.1) contract, RFC 8785 JSON Canonicalization Scheme
// (JCS) over ASCII-key/integer-only values, local/worktree object store and
// PrincipalID resolution, and the append-only BLK-06 empirical ledger.
package cci

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Canonicalize serializes v using RFC 8785 JCS restricted to integer-only
// numbers and ASCII-only object keys.
func Canonicalize(v any) ([]byte, error) {
	var buf bytes.Buffer
	if err := writeCanonical(&buf, reflect.ValueOf(v)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CanonicalizeJSON parses raw JSON using integer-preserving numbers and
// re-emits it via Canonicalize, rejecting floats (`.`, `e`, `E`) and
// non-ASCII object keys.
func CanonicalizeJSON(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("jcs decode: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, fmt.Errorf("jcs decode: unexpected trailing JSON data")
	}
	return Canonicalize(v)
}

func writeCanonical(buf *bytes.Buffer, rv reflect.Value) error {
	if !rv.IsValid() {
		buf.WriteString("null")
		return nil
	}
	for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			buf.WriteString("null")
			return nil
		}
		rv = rv.Elem()
	}

	if num, ok := rv.Interface().(json.Number); ok {
		return writeCanonicalJSONNumber(buf, string(num))
	}

	switch rv.Kind() {
	case reflect.Bool:
		if rv.Bool() {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		buf.WriteString(strconv.FormatInt(rv.Int(), 10))
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		buf.WriteString(strconv.FormatUint(rv.Uint(), 10))
		return nil
	case reflect.Float32, reflect.Float64:
		return writeCanonicalFloat(buf, rv.Float())
	case reflect.String:
		return writeJCSString(buf, rv.String())
	case reflect.Slice:
		if rv.IsNil() {
			buf.WriteString("null")
			return nil
		}
		return writeCanonicalArray(buf, rv)
	case reflect.Array:
		return writeCanonicalArray(buf, rv)
	case reflect.Map:
		return writeCanonicalMap(buf, rv)
	case reflect.Struct:
		return writeCanonicalStruct(buf, rv)
	default:
		return fmt.Errorf("jcs: unsupported type %s", rv.Type())
	}
}

func writeCanonicalJSONNumber(buf *bytes.Buffer, raw string) error {
	if raw == "" || strings.ContainsAny(raw, ".eE") {
		return fmt.Errorf("jcs: non-integer JSON number %q is not allowed", raw)
	}
	if raw == "-0" || raw == "0" {
		buf.WriteByte('0')
		return nil
	}
	if strings.HasPrefix(raw, "-") {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return fmt.Errorf("jcs: invalid integer JSON number %q: %w", raw, err)
		}
		buf.WriteString(strconv.FormatInt(n, 10))
		return nil
	}
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return fmt.Errorf("jcs: invalid integer JSON number %q: %w", raw, err)
	}
	buf.WriteString(strconv.FormatUint(n, 10))
	return nil
}

func writeCanonicalFloat(buf *bytes.Buffer, f float64) error {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Errorf("jcs: non-finite number %v is not allowed", f)
	}
	if math.Trunc(f) != f {
		return fmt.Errorf("jcs: non-integer float %v is not allowed", f)
	}
	if f == 0 {
		buf.WriteByte('0')
		return nil
	}
	// Reject floats outside int64 range where float64 loses integer precision.
	const minInt64Float = -9223372036854775808.0
	const maxInt64Bound = 9223372036854775808.0
	if f < minInt64Float || f >= maxInt64Bound {
		return fmt.Errorf("jcs: float %v out of int64 integer range", f)
	}
	buf.WriteString(strconv.FormatInt(int64(f), 10))
	return nil
}

func writeCanonicalArray(buf *bytes.Buffer, rv reflect.Value) error {
	buf.WriteByte('[')
	for i := 0; i < rv.Len(); i++ {
		if i > 0 {
			buf.WriteByte(',')
		}
		if err := writeCanonical(buf, rv.Index(i)); err != nil {
			return err
		}
	}
	buf.WriteByte(']')
	return nil
}

type jcsKV struct {
	key string
	val reflect.Value
}

func writeCanonicalMap(buf *bytes.Buffer, rv reflect.Value) error {
	if rv.IsNil() {
		buf.WriteString("null")
		return nil
	}
	if rv.Type().Key().Kind() != reflect.String {
		return fmt.Errorf("jcs: map key type %s must be string", rv.Type().Key())
	}
	entries := make([]jcsKV, 0, rv.Len())
	iter := rv.MapRange()
	for iter.Next() {
		k := iter.Key().String()
		if err := validateASCIIKey(k); err != nil {
			return err
		}
		entries = append(entries, jcsKV{key: k, val: iter.Value()})
	}
	return writeCanonicalObjectEntries(buf, entries)
}

func writeCanonicalStruct(buf *bytes.Buffer, rv reflect.Value) error {
	rt := rv.Type()
	entries := make([]jcsKV, 0, rt.NumField())
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		if !sf.IsExported() {
			continue
		}
		name, omitEmpty, skip := parseJSONTag(sf)
		if skip {
			continue
		}
		fv := rv.Field(i)
		if omitEmpty && isEmptyValue(fv) {
			continue
		}
		if err := validateASCIIKey(name); err != nil {
			return err
		}
		entries = append(entries, jcsKV{key: name, val: fv})
	}
	return writeCanonicalObjectEntries(buf, entries)
}

func writeCanonicalObjectEntries(buf *bytes.Buffer, entries []jcsKV) error {
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].key < entries[j].key
	})
	buf.WriteByte('{')
	for i, e := range entries {
		if i > 0 {
			buf.WriteByte(',')
		}
		_ = writeJCSString(buf, e.key)
		buf.WriteByte(':')
		if err := writeCanonical(buf, e.val); err != nil {
			return err
		}
	}
	buf.WriteByte('}')
	return nil
}

func validateASCIIKey(k string) error {
	for i := 0; i < len(k); i++ {
		if k[i] > 0x7f {
			return fmt.Errorf("jcs: non-ASCII object key %q is not allowed", k)
		}
	}
	return nil
}

func parseJSONTag(sf reflect.StructField) (name string, omitEmpty, skip bool) {
	tag := sf.Tag.Get("json")
	if tag == "-" {
		return "", false, true
	}
	if tag == "" {
		return sf.Name, false, false
	}
	parts := strings.Split(tag, ",")
	name = parts[0]
	if name == "" {
		name = sf.Name
	}
	for _, opt := range parts[1:] {
		if opt == "omitempty" {
			omitEmpty = true
		}
	}
	return name, omitEmpty, false
}

func isEmptyValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Interface, reflect.Pointer:
		return v.IsNil()
	}
	return false
}

func writeJCSString(buf *bytes.Buffer, s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("jcs: string contains invalid UTF-8")
	}
	buf.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(buf, `\u%04x`, r)
			} else {
				buf.WriteRune(r)
			}
		}
	}
	buf.WriteByte('"')
	return nil
}
