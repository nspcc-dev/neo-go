package params

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/smartcontract"
	"github.com/stretchr/testify/require"
)

func TestParamsFromAny(t *testing.T) {
	str := "jajaja"

	ps, err := FromAny([]any{str, smartcontract.Parameter{Type: smartcontract.StringType, Value: str}})
	require.NoError(t, err)
	require.Equal(t, 2, len(ps))

	resStr, err := ps[0].GetString()
	require.NoError(t, err)
	require.Equal(t, resStr, str)

	resFP, err := ps[1].GetFuncParam()
	require.NoError(t, err)
	require.Equal(t, resFP.Type, smartcontract.StringType)
	resStr, err = resFP.Value.GetString()
	require.NoError(t, err)
	require.Equal(t, resStr, str)

	// Invalid item.
	_, err = FromAny([]any{smartcontract.Parameter{Type: smartcontract.IntegerType, Value: str}})
	require.Error(t, err)
}

func TestParamsString(t *testing.T) {
	var ps Params
	require.NoError(t, json.Unmarshal([]byte(`["transaction_executed", {"state": "HALT"}, 5, null, true]`), &ps))
	require.Equal(t, `["transaction_executed", {"state": "HALT"}, 5, null, true]`, ps.String())

	require.Equal(t, `[]`, Params(nil).String())

	long := `"` + strings.Repeat("a", maxLoggedParamLen+1) + `"`
	require.NoError(t, json.Unmarshal([]byte(`[`+long+`, 1]`), &ps))
	require.Equal(t, `[`+long[:maxLoggedParamLen]+`..., 1]`, ps.String())

	// Multibyte characters are not split, the whole ones fitting into the
	// limit are kept.
	long = `"` + strings.Repeat("€", maxLoggedParamLen) + `"`
	require.NoError(t, json.Unmarshal([]byte(`[`+long+`]`), &ps))
	require.Equal(t, `["`+strings.Repeat("€", (maxLoggedParamLen-1)/len("€"))+`...]`, ps.String())
}
