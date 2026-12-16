package interop_test

import (
	"encoding/binary"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/core/interop/interopnames"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/stretchr/testify/require"
)

// BenchmarkSyscallDispatch measures the SYSCALL handling path (function lookup
// and price charging) with a cheap interop.
func BenchmarkSyscallDispatch(b *testing.B) {
	const calls = 1000
	bc := newPriceChain(b)
	ic := newPriceContext(b, bc, nil)

	script := make([]byte, 0, calls*6+1)
	id := make([]byte, 4)
	binary.LittleEndian.PutUint32(id, interopnames.ToID([]byte(interopnames.SystemRuntimeGetTrigger)))
	for range calls {
		script = append(script, byte(opcode.SYSCALL))
		script = append(script, id...)
		script = append(script, byte(opcode.DROP))
	}
	script = append(script, byte(opcode.RET))

	for b.Loop() {
		b.StopTimer()
		ic.SpawnVM()
		ic.VM.SetGasLimit(-1)
		ic.VM.LoadScript(script)
		b.StartTimer()
		require.NoError(b, ic.VM.Run())
	}
}
