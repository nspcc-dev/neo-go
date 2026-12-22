package nativefee

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/nspcc-dev/neo-go/internal/feebench"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	"github.com/stretchr/testify/require"
)

const (
	// generatePrices enables price CSV generation. To regenerate files in
	// genOutDir, set it to true, run TestGenerateNativePriceCSV and
	// set it back to false.
	generatePrices = false
	// genOutDir is a directory price CSV files are written to.
	genOutDir = "benchmark_results"
)

func TestGenerateNativePriceCSV(t *testing.T) {
	if generatePrices {
		bc := feebench.NewChain(t)
		nopIC := feebench.NewContext(t, bc, nil)
		nopNs := feebench.NOP(t, nopIC)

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
				feebench.WriteCSV(t, dir, method, header, rows)
				continue
			}
			feebench.WriteCSV(t, dir, method, []string{"nops"}, []feebench.Sample{{Value: staticGenerators[name](t, nopNs)}})
		}
	}
	require.False(t, generatePrices)
}

var dynamicGenerators = map[string][]depGenerator{
	nativenames.Management + ".GetContract": {
		{"nefsize", genManagementGetContractNEFSize},
		{"refsdelta", func(t *testing.T, nopNs float64) []feebench.Sample {
			return append(genManagementGetContractRefsDelta(t, nopNs), genManagementGetContractWorst(t, nopNs))
		}},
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
	},
	nativenames.Designation + ".GetDesignatedByRole": {
		{"nodecount", genDesignateGetDesignatedByRole},
	},
	nativenames.Designation + ".DesignateAsRole": {
		{"oldnodecount", genDesignateAsRoleOldNodeCount},
		{"newnodecount", genDesignateAsRoleNewNodeCount},
	},
}

type depGenerator struct {
	name string
	run  func(t *testing.T, nopNs float64) []feebench.Sample
}

var staticGenerators = map[string]func(t *testing.T, nopNs float64) float64{
	nativenames.Management + ".IsContract": genManagementIsContract,
}

func combineRows(t *testing.T, deps []depGenerator, nopNs float64) (header []string, rows []feebench.Sample) {
	for _, dep := range deps {
		header = append(header, dep.name)
	}
	header = append(header, "nops")

	for _, dep := range deps {
		rows = append(rows, dep.run(t, nopNs)...)
	}
	return header, rows
}
