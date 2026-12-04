package chain

import (
	"fmt"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/neotest"
	"github.com/stretchr/testify/require"
)

// TestNewMulti checks that the transaction and the block are signed correctly for multi-node setup.
func TestNewMulti(t *testing.T) {
	bc, vAcc, cAcc := NewMulti(t)
	e := neotest.NewExecutor(t, bc, vAcc, cAcc)

	require.NotEqual(t, vAcc.ScriptHash(), cAcc.ScriptHash())

	const amount = int64(10_0000_0000)

	c := e.CommitteeInvoker(bc.UtilityTokenHash()).WithSigners(vAcc)
	c.Invoke(t, true, "transfer", e.Validator.ScriptHash(), e.Committee.ScriptHash(), amount, nil)
}

// failTB records test failures instead of reporting them.
type failTB struct {
	testing.TB
	msg string
}

func (f *failTB) Errorf(format string, args ...any) { f.msg = fmt.Sprintf(format, args...) }
func (f *failTB) FailNow()                          { panic(f) }

func TestInvoke(t *testing.T) {
	t.Run("no signers", func(t *testing.T) {
		bc, acc := NewSingle(t)
		e := neotest.NewExecutor(t, bc, acc, acc)

		ft := &failTB{TB: t}
		require.PanicsWithValue(t, ft, func() {
			e.NewInvoker(bc.UtilityTokenHash()).Invoke(ft, 0, "totalSupply")
		})
		require.Contains(t, ft.msg, "transaction has no signers")
	})
}
