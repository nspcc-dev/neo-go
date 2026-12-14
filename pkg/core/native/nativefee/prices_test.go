package nativefee

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/stretchr/testify/require"
)

const (
	// generatePrices enables price CSV generation. To regenerate files in
	// genOutDir, set it to true, run TestGenerateNativePriceCSV and
	// set it back to false.
	generatePrices = true
	// genOutDir is a directory price CSV files are written to.
	genOutDir = "benchmark_results"
	// nopCount is the number of NOPs in the script NOP time is measured with.
	nopCount = 10000
)

func TestGenerateNativePriceCSV(t *testing.T) {
	if generatePrices {
		bc := newChain(t)
		nopIC := getTestVM(t, bc, nil)
		nopNs := measureNsPerOp(t, func(b *testing.B) { benchmarkNOP(b, nopIC) }) / nopCount

		names := make([]string, 0, len(dynamicGenerators)+len(staticGenerators))
		for name := range dynamicGenerators {
			names = append(names, name)
		}
		for name := range staticGenerators {
			names = append(names, name)
		}
		sort.Strings(names)

		for _, name := range names {
			contract, method, _ := strings.Cut(name, ".")
			dir := filepath.Join(genOutDir, contract)
			if deps, ok := dynamicGenerators[name]; ok {
				header, rows := combineRows(t, deps, nopNs)
				require.NoError(t, writeCSV(dir, method, header, rows))
				continue
			}
			require.NoError(t, writeCSV(dir, method, []string{"nops"}, []sample{{value: staticGenerators[name](t, nopNs)}}))
		}
	}
	require.False(t, generatePrices)
}

func benchmarkNOP(b *testing.B, ic *interop.Context) {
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
}

var dynamicGenerators = map[string][]depGenerator{
	/* nativenames.Management + ".GetContract": {
		{"nefsize", genManagementGetContractNEFSize},
		{"refsdelta", genManagementGetContractRefsDelta},
		{"methodnamelen", genManagementGetContractMethodNameLen},
	},
	nativenames.Management + ".HasMethod": {
		{"methodcount", genManagementHasMethodCount},
		{"methodnamelen", genManagementHasMethodNameLen},
	},
	nativenames.Management + ".Update": {
		{"tokenscount", genManagementTokensCount},
		{"scriptlen", genManagementScriptLen},
		{"manifestsize", genManagementManifestSize},
		{"groupcount", genManagementGroupCount},
		{"permissioncount", genManagementPermissionCount},
		{"standardcount", genManagementStandardCount},
		{"trustcount", genManagementTrustCount},
		{"methodcount", genManagementMethodCount},
		{"eventcount", genManagementEventCount},
		{"paramcount", genManagementParamCount},
	}, */
}

type depGenerator struct {
	name string
	run  func(t *testing.T, nopNs float64) []sample
}

var staticGenerators = map[string]func(t *testing.T, nopNs float64) float64{
	/* "NEP17.Symbol":                         genNEP17Symbol,
	"NEP17.Decimals":                       genNEP17Decimals, */
	nativenames.Gas + ".Transfer": genGASTransferFromDisk,
	/* nativenames.Neo + ".Transfer":          genNEOTransferFromDisk,
	nativenames.Management + ".IsContract": genManagementIsContract, */
}

func combineRows(t *testing.T, deps []depGenerator, nopNs float64) (header []string, rows []sample) {
	for _, dep := range deps {
		header = append(header, dep.name)
	}
	header = append(header, "nops")

	for _, dep := range deps {
		rows = append(rows, dep.run(t, nopNs)...)
	}
	return header, rows
}

func writeCSV(dir, name string, header []string, rows []sample) error {
	if err := os.MkdirAll(dir, os.ModePerm); err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(dir, name+".csv"))
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	if err := w.Write(header); err != nil {
		return err
	}
	for _, r := range rows {
		record := make([]string, 0, len(r.deps)+1)
		for _, d := range r.deps {
			record = append(record, strconv.Itoa(d))
		}
		record = append(record, strconv.FormatFloat(r.value, 'f', 6, 64))
		if err := w.Write(record); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}
