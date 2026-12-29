package nativefee

import (
	"testing"

	"github.com/nspcc-dev/neo-go/internal/feebench"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
	"github.com/stretchr/testify/require"
)

func genOracleVerify(t *testing.T, nopNs float64) float64 {
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.Oracle)
		ic.VM.LoadScript(nil)
		// Zero-valued types force a full scan.
		ic.Tx = &transaction.Transaction{
			Attributes: make([]transaction.Attribute, transaction.MaxAttributes),
		}
		method, ok := md.GetMethod("verify", 0)
		require.True(b, ok)
		for b.Loop() {
			method.Func(ic, nil)
		}
	})
	return ns / nopNs
}
