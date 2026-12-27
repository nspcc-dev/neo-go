package oracle

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	json "github.com/nspcc-dev/go-ordered-json"
	"github.com/nspcc-dev/neo-go/pkg/core/state"
	"github.com/nspcc-dev/neo-go/pkg/services/oracle/jsonpath"
)

func filter(value []byte, path string) ([]byte, error) {
	if !utf8.Valid(value) {
		return nil, errors.New("not an UTF-8")
	}

	value, err := skipComments(value)
	if err != nil {
		return nil, err
	}

	buf := bytes.NewBuffer(value)
	d := json.NewDecoder(buf)
	d.UseOrderedObject()

	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after JSON value")
	}
	if err := checkDuplicates(v); err != nil {
		return nil, err
	}

	result, ok := jsonpath.Get(path, v)
	if !ok {
		return nil, errors.New("invalid filter")
	}
	return json.Marshal(result)
}

// skipComments returns a copy of data with `/* */` and `//` comments outside
// of string literals replaced by spaces, the same way C# node skips them.
func skipComments(data []byte) ([]byte, error) {
	if bytes.IndexByte(data, '/') < 0 {
		return data, nil
	}
	res := bytes.Clone(data)
	var inString bool
	for i := 0; i < len(res); i++ {
		c := res[i]
		if inString {
			switch c {
			case '\\':
				i++
			case '"':
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			continue
		}
		if c != '/' || i+1 >= len(res) {
			continue
		}
		var end int
		switch res[i+1] {
		case '/':
			end = bytes.IndexAny(res[i+2:], "\r\n")
			if end < 0 {
				end = len(res)
			} else {
				end += i + 2
			}
		case '*':
			end = bytes.Index(res[i+2:], []byte("*/"))
			if end < 0 {
				return nil, errors.New("unterminated comment")
			}
			end += i + 4
		default:
			continue
		}
		for j := i; j < end; j++ {
			res[j] = ' '
		}
		i = end - 1
	}
	return res, nil
}

// checkDuplicates returns an error if any object in v contains the same
// property name more than once.
func checkDuplicates(v any) error {
	switch t := v.(type) {
	case json.OrderedObject:
		keys := make(map[string]struct{}, len(t))
		for _, m := range t {
			if _, ok := keys[m.Key]; ok {
				return fmt.Errorf("duplicate property name: %s", m.Key)
			}
			keys[m.Key] = struct{}{}
			if err := checkDuplicates(m.Value); err != nil {
				return err
			}
		}
	case []any:
		for _, e := range t {
			if err := checkDuplicates(e); err != nil {
				return err
			}
		}
	}
	return nil
}

func filterRequest(result []byte, req *state.OracleRequest) ([]byte, error) {
	if req.Filter != nil {
		return filter(result, *req.Filter)
	}
	return result, nil
}
