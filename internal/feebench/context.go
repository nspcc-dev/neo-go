package feebench

import (
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
	"github.com/nspcc-dev/neo-go/pkg/neotest"
	"github.com/nspcc-dev/neo-go/pkg/neotest/chain"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/trigger"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// NewChain creates a test chain with the latest known hardfork enabled for the
// next block's execution. It registers chain cleanup with t.
func NewChain(t testing.TB) *core.Blockchain {
	bc, validator := chain.NewSingleWithOptions(t, &chain.Options{
		BlockchainConfigHook: func(c *config.Blockchain) {
			c.Hardforks = map[string]uint32{config.HFLastConfigManaged.String(): 0}
		},
		Logger: zap.NewNop(),
	})
	forks := make(map[config.Hardfork]uint32)
	for _, hf := range config.Hardforks {
		if hf > config.HFLastConfigManaged {
			forks[hf] = bc.BlockHeight() + 2
		}
	}
	if len(forks) != 0 {
		e := neotest.NewExecutor(t, bc, validator, validator)
		e.ScheduleHardforks(t, forks)
	}
	return bc
}

// NewContext creates an application test VM for the next block and registers its
// cleanup with t. The transaction may be nil.
func NewContext(t testing.TB, bc *core.Blockchain, tx *transaction.Transaction) *interop.Context {
	t.Helper()
	ic, err := bc.GetTestVM(trigger.Application, tx, nil)
	require.NoError(t, err)
	t.Cleanup(ic.Finalize)
	return ic
}
