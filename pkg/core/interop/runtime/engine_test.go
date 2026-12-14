package runtime

import (
	"encoding/json"
	"math/big"
	"testing"

	"github.com/nspcc-dev/neo-go/internal/random"
	"github.com/nspcc-dev/neo-go/pkg/core/block"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
	"github.com/nspcc-dev/neo-go/pkg/crypto/hash"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/callflag"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/trigger"
	"github.com/nspcc-dev/neo-go/pkg/util"
	"github.com/nspcc-dev/neo-go/pkg/vm"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest"
)

func checkStack(t *testing.T, v *vm.VM, args ...any) {
	require.Equal(t, len(args), v.Estack().Len())
	for i := range args {
		require.Equal(t, stackitem.Make(args[i]), v.Estack().Pop().Item(), "%d", i)
	}
}

func TestGetTrigger(t *testing.T) {
	triggers := []trigger.Type{trigger.Application, trigger.Verification}
	for _, tr := range triggers {
		ic := &interop.Context{Trigger: tr, VM: vm.New()}
		require.NoError(t, GetTrigger(ic))
		checkStack(t, ic.VM, int64(tr))
	}
}

func TestPlatform(t *testing.T) {
	ic := &interop.Context{VM: vm.New()}
	require.NoError(t, Platform(ic))
	checkStack(t, ic.VM, "NEO")
}

func TestGetTime(t *testing.T) {
	b := block.New(false)
	b.Timestamp = 1725021259
	ic := &interop.Context{VM: vm.New(), Block: b}
	require.NoError(t, GetTime(ic))
	checkStack(t, ic.VM, new(big.Int).SetUint64(1725021259))
}

func TestGetScriptHash(t *testing.T) {
	scripts := []struct {
		s []byte
		h util.Uint160
	}{
		{[]byte{1, 2, 3, 4}, hash.Hash160([]byte{1, 2, 3, 4})},
		{[]byte{1, 2, 3}, util.Uint160{4, 8, 15, 16}},
		{[]byte{1, 2}, hash.Hash160([]byte{1, 2})},
		{[]byte{1}, hash.Hash160([]byte{1})},
	}

	ic := &interop.Context{VM: vm.New()}
	ic.VM.LoadScriptWithFlags(scripts[0].s, callflag.All)
	require.NoError(t, GetEntryScriptHash(ic))
	checkStack(t, ic.VM, scripts[0].h.BytesBE())
	require.NoError(t, GetCallingScriptHash(ic))
	checkStack(t, ic.VM, stackitem.Null{})
	require.NoError(t, GetExecutingScriptHash(ic))
	checkStack(t, ic.VM, scripts[0].h.BytesBE())

	ic.VM.Call(0)
	require.Len(t, ic.VM.Istack(), 2)
	require.NoError(t, GetEntryScriptHash(ic))
	checkStack(t, ic.VM, scripts[0].h.BytesBE())
	require.NoError(t, GetCallingScriptHash(ic))
	checkStack(t, ic.VM, stackitem.Null{})
	require.NoError(t, GetExecutingScriptHash(ic))
	checkStack(t, ic.VM, scripts[0].h.BytesBE())

	ic.VM.LoadScriptWithHash(scripts[1].s, scripts[1].h, callflag.All)
	require.NoError(t, GetEntryScriptHash(ic))
	checkStack(t, ic.VM, scripts[0].h.BytesBE())
	require.NoError(t, GetCallingScriptHash(ic))
	checkStack(t, ic.VM, scripts[0].h.BytesBE())
	require.NoError(t, GetExecutingScriptHash(ic))
	checkStack(t, ic.VM, scripts[1].h.BytesBE())

	ic.VM.LoadScript(scripts[2].s)
	require.NoError(t, GetEntryScriptHash(ic))
	checkStack(t, ic.VM, scripts[0].h.BytesBE())
	require.NoError(t, GetCallingScriptHash(ic))
	checkStack(t, ic.VM, scripts[1].h.BytesBE())
	require.NoError(t, GetExecutingScriptHash(ic))
	checkStack(t, ic.VM, scripts[2].h.BytesBE())

	ic.VM.LoadScript(scripts[3].s)
	require.NoError(t, GetEntryScriptHash(ic))
	checkStack(t, ic.VM, scripts[0].h.BytesBE())
	require.NoError(t, GetCallingScriptHash(ic))
	checkStack(t, ic.VM, scripts[2].h.BytesBE())
	require.NoError(t, GetExecutingScriptHash(ic))
	checkStack(t, ic.VM, scripts[3].h.BytesBE())
}

func TestLog(t *testing.T) {
	newL := func(l zapcore.Level) (*zap.Logger, *zaptest.Buffer) {
		enc := zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig())
		w := &zaptest.Buffer{}
		zc := zapcore.NewCore(enc, w, l)
		return zap.New(zc, zap.ErrorOutput(w)), w
	}
	h := random.Uint160()

	t.Run("big message", func(t *testing.T) {
		ic := &interop.Context{Log: zap.NewNop(), VM: vm.New()}
		ic.VM.LoadScriptWithHash([]byte{1}, h, callflag.All)
		ic.VM.Estack().PushVal(string(make([]byte, MaxNotificationSize+1)))
		require.Error(t, Log(ic))
	})

	t.Run("good", func(t *testing.T) {
		log, buf := newL(zapcore.InfoLevel)
		ic := &interop.Context{Log: log, VM: vm.New()}
		ic.VM.LoadScriptWithHash([]byte{1}, h, callflag.All)
		ic.VM.Estack().PushVal("hello")
		require.NoError(t, Log(ic))

		ls := buf.Lines()
		require.Equal(t, 1, len(ls))

		var logMsg map[string]any
		require.NoError(t, json.Unmarshal([]byte(ls[0]), &logMsg))
		require.Equal(t, "info", logMsg["level"])
		require.Equal(t, "hello", logMsg["msg"])
		require.Equal(t, h.StringLE(), logMsg["script"])
	})
}

func TestCurrentSigners(t *testing.T) {
	t.Run("container is block", func(t *testing.T) {
		b := block.New(false)
		ic := &interop.Context{VM: vm.New(), Container: b, Block: b}
		require.NoError(t, CurrentSigners(ic))
		checkStack(t, ic.VM, stackitem.Null{})
	})

	t.Run("container is transaction", func(t *testing.T) {
		tx := &transaction.Transaction{
			Signers: []transaction.Signer{
				{
					Account: util.Uint160{1},
					Scopes:  transaction.None,
				},
				{
					Account: util.Uint160{2},
					Scopes:  transaction.CalledByEntry,
				},
			},
		}
		ic := &interop.Context{VM: vm.New(), Container: tx, Block: block.New(false)}
		require.NoError(t, CurrentSigners(ic))
		checkStack(t, ic.VM, stackitem.NewArray([]stackitem.Item{
			stackitem.NewArray([]stackitem.Item{
				stackitem.NewByteArray(util.Uint160{1}.BytesBE()),
				stackitem.NewBigInteger(big.NewInt(int64(transaction.None))),
				stackitem.NewArray([]stackitem.Item{}),
				stackitem.NewArray([]stackitem.Item{}),
				stackitem.NewArray([]stackitem.Item{}),
			}),
			stackitem.NewArray([]stackitem.Item{
				stackitem.NewByteArray(util.Uint160{2}.BytesBE()),
				stackitem.NewBigInteger(big.NewInt(int64(transaction.CalledByEntry))),
				stackitem.NewArray([]stackitem.Item{}),
				stackitem.NewArray([]stackitem.Item{}),
				stackitem.NewArray([]stackitem.Item{}),
			}),
		}))
	})
}

func TestDeepCopy(t *testing.T) {
	t.Run("Buffer", func(t *testing.T) {
		actual, count := deepCopy(stackitem.NewBuffer([]byte{1, 2, 3}))
		require.Equal(t, stackitem.NewByteArray([]byte{1, 2, 3}), actual)
		require.Equal(t, 1, count)
	})

	t.Run("not deeply copied", func(t *testing.T) {
		for _, item := range []stackitem.Item{
			stackitem.NewBigInteger(big.NewInt(1)),
			stackitem.NewByteArray([]byte{1, 2, 3}),
			stackitem.NewBool(true),
			stackitem.NewPointer(1, []byte{1, 2, 3}),
			stackitem.NewInterop(&[]byte{1, 2}),
		} {
			actual, count := deepCopy(item)
			require.True(t, item == actual)
			require.Equal(t, 1, count)
		}
	})

	t.Run("Null", func(t *testing.T) {
		actual, count := deepCopy(stackitem.Null{})
		require.Equal(t, stackitem.Null{}, actual)
		require.Equal(t, 1, count)
	})

	t.Run("Array", func(t *testing.T) {
		arr := stackitem.NewArray(make([]stackitem.Item, 2))
		items := arr.Value().([]stackitem.Item)
		items[0] = stackitem.NewBool(true)
		items[1] = arr

		actual, count := deepCopy(arr)
		arr.MarkAsReadOnly() // tiny hack for test to be able to compare object references.
		require.Equal(t, arr, actual)
		require.Equal(t, 3, count)
		require.False(t, arr == actual)
		require.True(t, actual == actual.Value().([]stackitem.Item)[1])
	})

	t.Run("Struct", func(t *testing.T) {
		st := stackitem.NewStruct(make([]stackitem.Item, 2))
		items := st.Value().([]stackitem.Item)
		items[0] = stackitem.NewBool(true)
		items[1] = st

		actual, count := deepCopy(st)
		st.MarkAsReadOnly() // tiny hack for test to be able to compare object references.
		require.Equal(t, st, actual)
		require.Equal(t, 3, count)
		require.False(t, st == actual)
		require.True(t, actual == actual.Value().([]stackitem.Item)[1])
	})

	t.Run("Map", func(t *testing.T) {
		m := stackitem.NewMap()
		m.Add(stackitem.NewBool(true), m)
		m.Add(stackitem.NewBigInteger(big.NewInt(1)), stackitem.NewByteArray([]byte{1, 2, 3}))

		actual, count := deepCopy(m)
		m.MarkAsReadOnly() // tiny hack for test to be able to compare object references.
		require.Equal(t, m, actual)
		require.Equal(t, 3, count)
		require.False(t, m == actual)
		require.True(t, actual == actual.Value().([]stackitem.MapElement)[0].Value)
	})

	t.Run("Map keys are not copied", func(t *testing.T) {
		keys := []stackitem.Item{
			stackitem.NewBool(true),
			stackitem.NewBigInteger(big.NewInt(1)),
			stackitem.NewByteArray([]byte{1, 2, 3}),
		}
		m := stackitem.NewMap()
		for _, k := range keys {
			m.Add(k, stackitem.Null{})
		}
		item, count := deepCopy(m)
		actual := item.(*stackitem.Map)
		require.Equal(t, 4, count)
		elems := actual.Value().([]stackitem.MapElement)
		require.Len(t, elems, len(keys))
		for _, key := range keys {
			idx := actual.Index(key)
			require.True(t, key == elems[idx].Key)
		}
	})

	t.Run("shared Buffer is copied once", func(t *testing.T) {
		buf := stackitem.NewBuffer([]byte{1, 2, 3})
		arr := stackitem.NewArray([]stackitem.Item{buf, buf, buf})
		actual, count := deepCopy(arr)
		require.Equal(t, 4, count)
		elems := actual.Value().([]stackitem.Item)
		require.Len(t, elems, 3)
		require.Equal(t, stackitem.NewByteArray([]byte{1, 2, 3}), elems[0])
		require.True(t, elems[0] == elems[1])
		require.True(t, elems[1] == elems[2])
	})
}

// Test compatibility with C# implementation.
// https://github.com/neo-project/neo-vm/blob/c635525b651efa863ae6718060e567c795ea53f0/tests/Neo.VM.Tests/UT_StackItem.cs#L264.
func TestDeepCopyCount_Compat(t *testing.T) {
	deepCopyCount := func(item stackitem.Item) int {
		_, n := deepCopy(item)
		return n
	}

	// Primitive and Null items are visited once.
	require.Equal(t, 1, deepCopyCount(stackitem.Make(1)))
	require.Equal(t, 1, deepCopyCount(stackitem.Null{}))
	require.Equal(t, 1, deepCopyCount(stackitem.NewBuffer([]byte{1})))

	// Repeated references are counted, but not traversed again.
	b := stackitem.NewArray([]stackitem.Item{stackitem.Make(2)})
	a := stackitem.NewArray([]stackitem.Item{stackitem.Make(1), b, b})
	require.Equal(t, 5, deepCopyCount(a))

	// Self-reference.
	cyclic := stackitem.NewArray(nil)
	cyclic.Append(cyclic)
	require.Equal(t, 2, deepCopyCount(cyclic))

	// Only map values are counted, keys are not.
	require.Equal(t, 3, deepCopyCount(stackitem.NewMapWithValue(
		[]stackitem.MapElement{
			{Key: stackitem.Make(1), Value: stackitem.Make(2)},
			{Key: stackitem.Make(3), Value: stackitem.Make(4)},
		},
	)))

	// Repeated Buffer is counted on every occurrence.
	buf := stackitem.NewBuffer([]byte{1})
	require.Equal(t, 3, deepCopyCount(stackitem.NewMapWithValue(
		[]stackitem.MapElement{
			{Key: stackitem.Make(1), Value: buf},
			{Key: stackitem.Make(2), Value: buf},
		},
	)))

	// Nested compound items: map(1) + array(1) + struct(1 + 1) + repeated struct(1).
	s := stackitem.NewStruct([]stackitem.Item{stackitem.Make(1)})
	require.Equal(t, 5, deepCopyCount(stackitem.NewMapWithValue(
		[]stackitem.MapElement{
			{Key: stackitem.Make(1), Value: stackitem.NewArray([]stackitem.Item{s, s})},
		},
	)))

	// Empty containers.
	require.Equal(t, 1, deepCopyCount(stackitem.NewArray(nil)))
	require.Equal(t, 1, deepCopyCount(stackitem.NewMap()))
}
