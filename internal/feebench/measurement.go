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
	Deps  []int
	Value float64
}

// MeasureNsPerOp returns the benchmark's execution time in nanoseconds per operation.
func MeasureNsPerOp(t testing.TB, f func(b *testing.B)) float64 {
	t.Helper()
	r := testing.Benchmark(f)
	if r.N == 0 {
		t.Fatal("benchmark failed")
	}
	return float64(r.NsPerOp())
}

// MeasureNOP returns the execution time of one NOP in nanoseconds using ic's VM.
func MeasureNOP(t testing.TB, ic *interop.Context) float64 {
	t.Helper()
	const nopCount = 10000
	return MeasureNsPerOp(t, func(b *testing.B) {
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

// SampleRange measures NSteps+1 values using an integer step towards maxValue.
func SampleRange(start, maxValue int, measure func(int) Sample) []Sample {
	step := (maxValue - start) / NSteps
	curr := start
	rows := make([]Sample, 0, NSteps+1)
	for range NSteps + 1 {
		rows = append(rows, measure(curr))
		curr += step
	}
	return rows
}
