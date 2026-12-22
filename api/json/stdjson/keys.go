package stdjson

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"strings"
	"unicode"
)

// marshalLeaf encodes v and, when naming is provided, rewrites the object
// member names of the result exactly once.
func marshalLeaf(v any, naming KeyNaming) ([]byte, error) {
	byt, err := json.Marshal(v, encodeDefaults)
	if err != nil || naming == nil {
		return byt, err
	}
	return renameMembers(byt, naming)
}

// renameMembers rewrites every object member name in data.  Unlike a
// regular expression over the raw bytes, it is token aware so string
// values that merely look like members are never touched.
func renameMembers(data []byte, naming KeyNaming) ([]byte, error) {
	var out bytes.Buffer
	out.Grow(len(data))
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	enc := jsontext.NewEncoder(&out)
	for {
		switch kind := dec.PeekKind(); kind {
		case 0:
			if _, err := dec.ReadToken(); err != io.EOF {
				return nil, err
			}
			return out.Bytes(), nil
		case '{', '}', '[', ']':
			tok, err := dec.ReadToken()
			if err == nil {
				err = enc.WriteToken(tok)
			}
			if err != nil {
				return nil, err
			}
		case '"':
			if isMemberName(dec) {
				tok, err := dec.ReadToken()
				if err == nil {
					err = enc.WriteToken(jsontext.String(naming(tok.String())))
				}
				if err != nil {
					return nil, err
				}
				continue
			}
			fallthrough
		default:
			// scalar values are copied verbatim
			val, err := dec.ReadValue()
			if err == nil {
				err = enc.WriteValue(val)
			}
			if err != nil {
				return nil, err
			}
		}
	}
}

// isMemberName reports whether the next string is an object member name.
func isMemberName(dec *jsontext.Decoder) bool {
	kind, n := dec.StackIndex(dec.StackDepth())
	return kind == '{' && n%2 == 0
}

// camelCase converts hyphenated, snake_case and PascalCase names to camelCase.
func camelCase(key string) string {
	if key == "" {
		return key
	}
	rs := []rune(strings.ReplaceAll(key, "-", "_"))
	out := make([]rune, 0, len(rs))
	for i := 0; i < len(rs); i++ {
		if rs[i] == '_' && i > 0 && rs[i-1] != '_' && i+1 < len(rs) {
			i++
			out = append(out, unicode.ToUpper(rs[i]))
			continue
		}
		out = append(out, rs[i])
	}
	out[0] = unicode.ToLower(out[0])
	return string(out)
}
