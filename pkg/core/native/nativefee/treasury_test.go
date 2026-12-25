package nativefee

import (
	"bytes"
	"testing"

	"github.com/nspcc-dev/neo-go/internal/feebench"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	"github.com/nspcc-dev/neo-go/pkg/util"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
)

func genTreasuryOnNEP11Payment(t *testing.T, nopNs float64) float64 {
	return measureTreasuryPayment(t, nopNs, "onNEP11Payment", true)
}

func genTreasuryOnNEP17Payment(t *testing.T, nopNs float64) float64 {
	return measureTreasuryPayment(t, nopNs, "onNEP17Payment", false)
}

func measureTreasuryPayment(t *testing.T, nopNs float64, name string, nep11 bool) float64 {
	amountBytes := bytes.Repeat([]byte{0xff}, stackitem.MaxBigIntegerSizeBits/8)
	amountBytes[len(amountBytes)-1] = 0x7f
	args := []stackitem.Item{
		stackitem.NewByteArray(make([]byte, util.Uint160Size)),
		stackitem.NewByteArray(amountBytes),
	}
	if nep11 {
		args = append(args, stackitem.NewByteArray([]byte("token")))
	}
	args = append(args, stackitem.Null{})
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.Treasury)
		ic.VM.LoadScript(nil)
		method, ok := md.GetMethod(name, len(args))
		require.True(b, ok)
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return ns / nopNs
}
