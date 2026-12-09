package interop_test

import (
	"encoding/binary"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core/block"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/neotest/chain"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/trigger"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestSyscallPriceTableSelection(t *testing.T) {
	const (
		hfHeight  = 5
		oldPrice  = 10
		newPrice  = 20
		fnID      = 0xdeadbeef
		callCount = 3
	)
	bc, _ := chain.NewSingleWithOptions(t, &chain.Options{
		BlockchainConfigHook: func(c *config.Blockchain) {
			c.Hardforks = map[string]uint32{config.HFHuyao.String(): hfHeight}
		},
		Logger: zap.NewNop(),
	})
	script := make([]byte, 0, callCount*5+1)
	for range callCount {
		script = append(script, byte(opcode.SYSCALL))
		script = binary.LittleEndian.AppendUint32(script, fnID)
	}
	script = append(script, byte(opcode.RET))

	gasAt := func(t *testing.T, height uint32) int64 {
		var ic *interop.Context
		var err error
		if height == 0 {
			ic, err = bc.GetTestVM(trigger.Application, nil, nil)
		} else {
			b := &block.Block{Header: block.Header{Index: height}}
			ic, err = bc.GetTestVM(trigger.Application, nil, b)
		}
		require.NoError(t, err)
		t.Cleanup(ic.Finalize)
		ic.Functions = []interop.Function{{
			ID:   fnID,
			Func: func(*interop.Context) error { return nil },
			Prices: []interop.HFPrice{
				{Hardfork: config.HFHuyao, Price: newPrice},
				{Hardfork: config.HFDefault, Price: oldPrice},
			},
		}}
		ic.VM.SetGasLimit(-1)
		ic.VM.LoadScript(script)
		before := ic.VM.GasConsumed()
		require.NoError(t, ic.VM.Run())
		return ic.VM.GasConsumed() - before
	}
	oldGas := gasAt(t, hfHeight-1)
	newGas := gasAt(t, hfHeight)
	require.Greater(t, newGas, oldGas)
	require.Equal(t, oldGas, gasAt(t, 1))
}
