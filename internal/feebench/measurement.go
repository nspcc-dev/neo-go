// Package feebench provides shared helpers for execution fee benchmarks.
package feebench

import (
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/stretchr/testify/require"
)

// NSteps is the number of intervals in a parameter sweep.
const NSteps = 8

// Sample contains parameter values and the measured execution time in NOPs.
type Sample struct {
	// Deps contains parameter values formatted by fmt.Sprint when written by [WriteCSV].
	Deps  []any
	Value float64
}

// NsPerOp returns the benchmark's execution time in nanoseconds per operation.
func NsPerOp(t testing.TB, f func(b *testing.B)) float64 {
	t.Helper()
	r := testing.Benchmark(f)
	if r.N == 0 {
		t.Fatal("benchmark failed")
	}
	return float64(r.NsPerOp())
}

// NOP returns the execution time of one NOP in nanoseconds using ic's VM.
func NOP(t testing.TB, ic *interop.Context) float64 {
	t.Helper()
	const nopCount = 10000
	return NsPerOp(t, func(b *testing.B) {
		script := make([]byte, nopCount+1)
		for i := range nopCount {
			script[i] = byte(opcode.NOP)
		}
		script[nopCount] = byte(opcode.RET)
		for b.Loop() {
			b.StopTimer()
			ic.VM.LoadScript(script)
			b.StartTimer()
			require.NoError(b, ic.VM.Run())
		}
	}) / nopCount
}

// Execute measures NSteps+1 values using an integer step towards maxValue.
func Execute(start, maxValue int, f func(int) Sample) []Sample {
	step := (maxValue - start) / NSteps
	curr := start
	rows := make([]Sample, 0, NSteps+1)
	for range NSteps + 1 {
		rows = append(rows, f(curr))
		curr += step
	}
	return rows
}
