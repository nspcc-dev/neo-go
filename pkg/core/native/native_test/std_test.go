package native

import (
	"math/big"
	"strings"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/compiler"
	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativehashes"
	"github.com/nspcc-dev/neo-go/pkg/io"
	"github.com/nspcc-dev/neo-go/pkg/neotest"
	"github.com/nspcc-dev/neo-go/pkg/neotest/chain"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/callflag"
	"github.com/nspcc-dev/neo-go/pkg/vm/emit"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
)

func TestStd_HexEncodeDecodeCompat(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFFaun.String(): 2,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)
	p := e.CommitteeInvoker(nativehashes.StdLib)

	expectedBytes := []byte{0x00, 0x01, 0x02, 0x03}
	expectedString := "00010203"

	p.InvokeFail(t, "method not found: hexEncode/1", "hexEncode", expectedBytes)

	e.AddNewBlock(t)

	p.Invoke(t, expectedString, "hexEncode", expectedBytes)
	p.Invoke(t, expectedBytes, "hexDecode", expectedString)
}

func TestStd_HexEncodeDecodeInteropAPI(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFFaun.String(): 0,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)

	src := `package teststd
		import (
			"github.com/nspcc-dev/neo-go/pkg/interop/native/std"
		)
		func Encode(args []any) string {
			return std.HexEncode(args[0].([]byte))
		}
		func Decode(args []any) []byte {
			return std.HexDecode(args[0].(string))
		}`

	ctr := neotest.CompileSource(t, e.Validator.ScriptHash(), strings.NewReader(src), &compiler.Options{
		Name: "teststd_contract",
	})
	e.DeployContract(t, ctr, nil)

	expectedBytes := []byte{0x00, 0x01, 0x02, 0x03}
	expectedString := "00010203"

	ctrInvoker := e.NewInvoker(ctr.Hash, e.Committee)

	ctrInvoker.Invoke(t, stackitem.Make(expectedString), "encode", []any{expectedBytes})
	ctrInvoker.Invoke(t, stackitem.Make(expectedBytes), "decode", []any{expectedString})
}

// Ref. https://github.com/neo-project/neo/pull/4563.
func TestStd_Itoa_Culture(t *testing.T) {
	bc, acc := chain.NewSingle(t)
	e := neotest.NewExecutor(t, bc, acc, acc)
	p := e.CommitteeInvoker(nativehashes.StdLib)

	p.Invoke(t, stackitem.NewByteArray([]byte("-1")), "itoa", big.NewInt(-1))
}

// Data taken from https://github.com/nspcc-dev/neo-go/issues/4381.
func TestStd_JSONDeserializeCompat(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFBasilisk.String(): 0, // enable explicitly to test post-Basilisk behaviour.
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)
	std := e.CommitteeInvoker(nativehashes.StdLib)

	std.InvokeAndCheck(t, func(t testing.TB, stack []stackitem.Item) {
		require.Equal(t, "43893649166666670000000000000000000", stack[0].Value().(*big.Int).String())
	}, "jsonDeserialize", stackitem.Make("4.389364916666667e+34"))

	std.InvokeAndCheck(t, func(t testing.TB, stack []stackitem.Item) {
		require.Equal(t, "2221811666666666600000", stack[0].Value().(*big.Int).String())
	}, "jsonDeserialize", stackitem.Make("2.2218116666666666e+21"))

	std.InvokeAndCheck(t, func(t testing.TB, stack []stackitem.Item) {
		require.Equal(t, "11039175000000000000", stack[0].Value().(*big.Int).String())
	}, "jsonDeserialize", stackitem.Make("11039175000000000000"))

	std.InvokeAndCheck(t, func(t testing.TB, stack []stackitem.Item) {
		require.Equal(t, "90719925474099300000000000000000000", stack[0].Value().(*big.Int).String())
	}, "jsonDeserialize", stackitem.Make("9.07199254740993e+34"))

	std.InvokeAndCheck(t, func(t testing.TB, stack []stackitem.Item) {
		require.Equal(t, "90071992547409940000000000000000000", stack[0].Value().(*big.Int).String())
	}, "jsonDeserialize", stackitem.Make("9.007199254740993e+34"))

	std.InvokeAndCheck(t, func(t testing.TB, stack []stackitem.Item) {
		require.Equal(t, "90071992547409930000000000000000000000000000000000", stack[0].Value().(*big.Int).String())
	}, "jsonDeserialize", stackitem.Make("9007199254740993e+34"))
}

// Ref. https://github.com/neo-project/neo/pull/4809.
func TestStd_JSONSerialize_CircularReference_Compat(t *testing.T) {
	bc, acc := chain.NewSingle(t)
	e := neotest.NewExecutor(t, bc, acc, acc)

	t.Run("array", func(t *testing.T) {
		buf := io.NewBufBinWriter()
		emit.Opcodes(buf.BinWriter, opcode.NEWARRAY0, opcode.DUP, opcode.DUP, opcode.APPEND, opcode.PUSH1, opcode.PACK)
		emit.AppCallNoArgs(buf.BinWriter, nativehashes.StdLib, "jsonSerialize", callflag.All)
		e.InvokeScriptCheckFAULT(t, buf.Bytes(), []neotest.Signer{acc}, "recursive item")
	})
	t.Run("map", func(t *testing.T) {
		buf := io.NewBufBinWriter()
		emit.Opcodes(buf.BinWriter, opcode.NEWMAP, opcode.DUP, opcode.DUP)
		emit.String(buf.BinWriter, "k")
		emit.Opcodes(buf.BinWriter, opcode.SWAP, opcode.SETITEM, opcode.PUSH1, opcode.PACK)
		emit.AppCallNoArgs(buf.BinWriter, nativehashes.StdLib, "jsonSerialize", callflag.All)
		e.InvokeScriptCheckFAULT(t, buf.Bytes(), []neotest.Signer{acc}, "recursive item")
	})
}

func TestStd_JSONSerialize_NonByteStringKey_Compat(t *testing.T) {
	bc, acc := chain.NewSingle(t)
	e := neotest.NewExecutor(t, bc, acc, acc)

	for _, tc := range []struct {
		name string
		key  opcode.Opcode
	}{
		{"integer", opcode.PUSH1},
		{"boolean true", opcode.PUSHT},
		{"boolean false", opcode.PUSHF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buf := io.NewBufBinWriter()
			emit.Opcodes(buf.BinWriter, opcode.NEWMAP, opcode.DUP, tc.key, opcode.PUSH1, opcode.SETITEM, opcode.PUSH1, opcode.PACK)
			emit.AppCallNoArgs(buf.BinWriter, nativehashes.StdLib, "jsonSerialize", callflag.All)
			e.InvokeScriptCheckFAULT(t, buf.Bytes(), []neotest.Signer{acc}, "invalid type: key is not a ByteString")
		})
	}
}

func TestStd_Deserialize_InvalidBoolean_Compat(t *testing.T) {
	bc, acc := chain.NewSingle(t)
	e := neotest.NewExecutor(t, bc, acc, acc)
	std := e.CommitteeInvoker(nativehashes.StdLib)

	std.Invoke(t, false, "deserialize", []byte{byte(stackitem.BooleanT), 0})
	std.Invoke(t, true, "deserialize", []byte{byte(stackitem.BooleanT), 1})
	std.InvokeFail(t, "invalid boolean value: 2", "deserialize", []byte{byte(stackitem.BooleanT), 2})
	std.InvokeFail(t, "invalid boolean value: 255", "deserialize", []byte{byte(stackitem.BooleanT), 0xff})
}
