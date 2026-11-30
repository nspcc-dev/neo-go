package chain

import (
	"fmt"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/neotest"
	"github.com/nspcc-dev/neo-go/pkg/util"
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

func TestNewAccounts(t *testing.T) {
	bc, validator := NewSingle(t)
	e := neotest.NewExecutor(t, bc, validator, validator)
	height := bc.BlockHeight()
	require.Empty(t, e.NewAccounts(t, 0))
	require.Equal(t, height, bc.BlockHeight())

	account := e.NewAccounts(t, 1)[0]
	require.Equal(t, int64(100_0000_0000), bc.GetUtilityTokenBalance(account.ScriptHash(), util.Uint160{}).Int64())

	const amount = int64(123)
	accounts := e.NewAccounts(t, 65, amount)
	require.Len(t, accounts, 65)
	seen := make(map[util.Uint160]bool)
	for _, account := range accounts {
		hash := account.ScriptHash()
		require.False(t, seen[hash], "duplicate account")
		seen[hash] = true
		require.Equal(t, amount, bc.GetUtilityTokenBalance(hash, util.Uint160{}).Int64())
	}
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
