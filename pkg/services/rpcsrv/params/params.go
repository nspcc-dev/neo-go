package params

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

type (
	// Params represents the JSON-RPC params.
	Params []Param
)

// maxLoggedParamLen is the maximum number of bytes of a single parameter
// included into the Params string representation.
const maxLoggedParamLen = 100

// FromAny allows to create Params for a slice of abstract values (by
// JSON-marshaling them).
func FromAny(arr []any) (Params, error) {
	var res Params
	for i := range arr {
		b, err := json.Marshal(arr[i])
		if err != nil {
			return nil, fmt.Errorf("wrong parameter %d: %w", i, err)
		}
		res = append(res, Param{RawMessage: json.RawMessage(b)})
	}
	return res, nil
}

// Value returns the param struct for the given
// index if it exists.
func (p Params) Value(index int) *Param {
	if len(p) > index {
		return &p[index]
	}

	return nil
}

// String implements the fmt.Stringer interface. It returns a list of JSON
// representations of parameters, each one is cropped to maxLoggedParamLen
// bytes. It's intended to be used for logging.
func (p Params) String() string {
	var b strings.Builder
	b.WriteByte('[')
	for i := range p {
		if i != 0 {
			b.WriteString(", ")
		}
		raw := p[i].RawMessage
		if len(raw) <= maxLoggedParamLen {
			b.Write(raw)
			continue
		}
		n := maxLoggedParamLen
		for n > 0 && !utf8.RuneStart(raw[n]) {
			n--
		}
		b.Write(raw[:n])
		b.WriteString("...")
	}
	b.WriteByte(']')
	return b.String()
}
