package nativefee

import (
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
	"github.com/nspcc-dev/neo-go/pkg/neotest/chain"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/trigger"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// countPoints is the number of intervals in a parameter sweep.
const countPoints = 8

// sample is a single measurement: dependency values
// and the resulting normalized time.
type sample struct {
	deps  []int
	value float64
}

func measureNsPerOp(t *testing.T, f func(b *testing.B)) float64 {
	r := testing.Benchmark(f)
	require.NotZero(t, r.N, "benchmark failed")
	return float64(r.NsPerOp())
}

func sampleRange(start, maxValue int, measure func(int) sample) []sample {
	step := (maxValue - start) / countPoints
	curr := start
	rows := make([]sample, 0, countPoints+1)
	for range countPoints + 1 {
		rows = append(rows, measure(curr))
		curr += step
	}
	return rows
}

// newChain enables Huyao for both the NOP baseline and native measurements.
func newChain(t testing.TB) *core.Blockchain {
	bc, _ := chain.NewSingleWithOptions(t, &chain.Options{
		BlockchainConfigHook: func(c *config.Blockchain) {
			c.Hardforks = map[string]uint32{config.HFHuyao.String(): 0}
		},
		Logger: zap.NewNop(),
	})
	return bc
}

func getTestVM(t testing.TB, bc *core.Blockchain, tx *transaction.Transaction) *interop.Context {
	ic, err := bc.GetTestVM(trigger.Application, tx, nil)
	require.NoError(t, err)
	t.Cleanup(ic.Finalize)
	return ic
}

func newNativeContext(t testing.TB, name string) (*core.Blockchain, *interop.Context, *interop.HFSpecificContractMD) {
	return newNativeContextForChain(t, newChain(t), name)
}

func newNativeContextForChain(t testing.TB, bc *core.Blockchain, name string) (*core.Blockchain, *interop.Context, *interop.HFSpecificContractMD) {
	ic := getTestVM(t, bc, nil)
	var md *interop.ContractMD
	for _, c := range ic.Natives {
		if c.Metadata().Name == name {
			md = c.Metadata()
			break
		}
	}
	require.NotNil(t, md, "native contract %s not found", name)
	ic.VM.SetGasLimit(-1)
	return bc, ic, md.HFSpecificContractMD(new(config.HFHuyao))
}
