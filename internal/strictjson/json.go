// Package strictjson checks JSON syntax, UTF-8 and key uniqueness before decoding.
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// Decode borrows data and decodes one document into the caller’s destination pointer.
// Invalid UTF-8, duplicate names and trailing data fail before assignment.
// A type error during assignment can leave out partially populated.
func Decode(data []byte, out any) error {
	if !utf8.Valid(data) {
		return errors.New("invalid UTF-8 in JSON document")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := checkValue(dec); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("trailing JSON data")
	}
	dec = json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(out)
}
func checkValue(dec *json.Decoder) error {
	token, err := dec.Token()
	if err != nil {
		return err
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delimiter {
	case '{':
		keys := map[string]bool{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			name, ok := key.(string)
			if !ok || keys[name] {
				return errors.New("invalid or duplicate JSON key")
			}
			keys[name] = true
			if err := checkValue(dec); err != nil {
				return err
			}
		}
	case '[':
		for dec.More() {
			if err := checkValue(dec); err != nil {
				return err
			}
		}
	default:
		return errors.New("unexpected JSON delimiter")
	}
	_, err = dec.Token()
	return err
}

// Fields holds an object parsed by Decode.
// The enclosing strict decoder has already rejected identical keys.
type Fields map[string]json.RawMessage

// Read decodes the exact key into dst. It returns false for missing, null,
// ambiguous or incompatible values. Discard dst after a failed decode.
func (f Fields) Read(key string, dst any) bool {
	return f.decode(key, dst, true)
}

// Optional follows Read but succeeds without assigning dst when the key is absent.
func (f Fields) Optional(key string, dst any) bool {
	return f.decode(key, dst, false)
}

func (f Fields) decode(key string, dst any, required bool) bool {
	for name := range f {
		if name != key && strings.EqualFold(name, key) {
			return false
		}
	}
	raw, ok := f[key]
	if !ok {
		return !required
	}
	return !bytes.Equal(raw, []byte("null")) && json.Unmarshal(raw, dst) == nil
}
