package cli

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"io"

	"gopkg.in/yaml.v3"
)

// yamlEnc is a minimal interface covering yaml.Encoder for testable error injection.
type yamlEnc interface {
	Encode(v any) error
	Close() error
}

// jsonEnc is a minimal interface covering json.Encoder for testable error injection.
type jsonEnc interface {
	Encode(v any) error
}

// Testable encoder factories. Tests replace these to inject failures.
var newYAMLEnc = func(w io.Writer) yamlEnc {
	enc := yaml.NewEncoder(w)
	enc.SetIndent(2)
	return enc
}

type v2JSONEncoder struct {
	enc *jsontext.Encoder
}

func (e v2JSONEncoder) Encode(v any) error {
	return jsonv2.MarshalEncode(e.enc, v, jsonv1.DefaultOptionsV1())
}

var newJSONEnc = func(w io.Writer) jsonEnc {
	return v2JSONEncoder{enc: jsontext.NewEncoder(w, jsontext.WithIndent("  "))}
}

func marshalIndentV1(v any, prefix, indent string) ([]byte, error) {
	return jsonv2.Marshal(v, jsonv1.DefaultOptionsV1(), jsontext.WithIndentPrefix(prefix), jsontext.WithIndent(indent))
}
