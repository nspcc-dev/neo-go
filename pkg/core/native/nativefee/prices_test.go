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
	nativenames.CryptoLib + ".Sha256": {
		{"datalen", genCryptoSHA256DataLen},
	},
	nativenames.CryptoLib + ".Ripemd160": {
		{"datalen", genCryptoRIPEMD160DataLen},
	},
	nativenames.CryptoLib + ".Murmur32": {
		{"datalen", genCryptoMurmur32DataLen},
	},
	nativenames.CryptoLib + ".Keccak256": {
		{"datalen", genCryptoKeccak256DataLen},
	},
	nativenames.CryptoLib + ".VerifyWithEd25519": {
		{"datalen", genCryptoVerifyWithEd25519DataLen},
	},
	nativenames.CryptoLib + ".VerifyWithECDsa": {
		{"curvehash,datalen", genCryptoVerifyWithECDsa},
	},
	nativenames.CryptoLib + ".RecoverSecp256K1": {
		{"iscompact", genCryptoRecoverSecp256K1IsCompact},
	},
	nativenames.CryptoLib + ".Bls12381Serialize": {
		{"pointtype", genCryptoBLS12381SerializePointType},
	},
	nativenames.CryptoLib + ".Bls12381Deserialize": {
		{"pointtype", genCryptoBLS12381DeserializePointType},
	},
	nativenames.CryptoLib + ".Bls12381Equal": {
		{"pointtype", genCryptoBLS12381EqualPointType},
	},
	nativenames.CryptoLib + ".Bls12381Add": {
		{"pointtypes", genCryptoBLS12381AddPointTypes},
	},
	nativenames.CryptoLib + ".Bls12381Mul": {
		{"pointtype", genCryptoBLS12381MulPointType},
	},
	nativenames.CryptoLib + ".Bls12381Pairing": {
		{"pointtypes", genCryptoBLS12381PairingPointTypes},
	},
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
}

type depGenerator struct {
	// name contains comma-separated CSV column names.
	name string
	run  func(t *testing.T, nopNs float64) []feebench.Sample
}

var staticGenerators = map[string]func(t *testing.T, nopNs float64) float64{
	nativenames.Management + ".IsContract": genManagementIsContract,
}

func combineRows(t *testing.T, deps []depGenerator, nopNs float64) (header []string, rows []feebench.Sample) {
	for _, dep := range deps {
		header = append(header, strings.Split(dep.name, ",")...)
	}
	header = append(header, "nops")

	for _, dep := range deps {
		rows = append(rows, dep.run(t, nopNs)...)
	}
	return header, rows
}
