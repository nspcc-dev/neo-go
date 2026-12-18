package interop_test

import (
	"sort"
	"testing"

	"github.com/nspcc-dev/neo-go/internal/feebench"
	"github.com/nspcc-dev/neo-go/pkg/core"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/core/interop/interopnames"
	"github.com/nspcc-dev/neo-go/pkg/core/native"
	"github.com/nspcc-dev/neo-go/pkg/core/state"
	"github.com/stretchr/testify/require"
)

const (
	// generatePrices enables price CSV generation. To regenerate files in
	// genOutDir, set it to true, run TestGenerateInteropPriceCSV and
	// set it back to false.
	generatePrices = false
	// genOutDir is a directory price CSV files are written to.
	genOutDir = "functionfee/benchmark_results"
)

func TestGenerateInteropPriceCSV(t *testing.T) {
	if generatePrices {
		bc := feebench.NewChain(t)
		nopIC := feebench.NewContext(t, bc, nil)
		nopNs := feebench.MeasureNOP(t, nopIC)

		names := make([]string, 0, len(interopGenerators)+len(staticGenerators))
		for name := range interopGenerators {
			names = append(names, name)
		}
		for name := range staticGenerators {
			names = append(names, name)
		}
		sort.Strings(names)

		for _, name := range names {
			if deps, ok := interopGenerators[name]; ok {
				header, rows := combineRows(t, bc, deps, nopNs)
				require.NoError(t, feebench.WriteCSV(genOutDir, name, header, rows))
				continue
			}
			require.NoError(t, feebench.WriteCSV(genOutDir, name, []string{"nops"}, []feebench.Sample{{Value: staticGenerators[name](t, bc, nopNs)}}))
		}
	}
	require.False(t, generatePrices)
}

var interopGenerators = map[string][]depGenerator{
	interopnames.SystemContractCreateMultisigAccount: {
		{"pubkeyscount", genCreateMultisigAccount},
	},
	interopnames.SystemRuntimeCheckWitness: {
		{"rulescount", genCheckWitnessRulesCount},
		{"groupscount", genCheckWitnessGroupsCount},
	},
	interopnames.SystemContractCall: {
		{"namelen", genContractCallNameLen},
		{"argscount", genContractCallArgsCount},
		{"permissionscount", genContractCallPermissionsCount},
		{"methodscount", genContractCallMethodsCount},
		{"refsdelta", genContractCallRefsDelta},
	},
	interopnames.SystemContractCallNative: {
		{"refsdelta", genContractCallNativeRefsDelta},
	},
	interopnames.SystemCryptoCheckMultisig: {
		{"keyscount", genCheckMultisig},
	},
	interopnames.SystemRuntimeCurrentSigners: {
		{"refsdelta", func(t *testing.T, bc *core.Blockchain, nopNs float64) []feebench.Sample {
			return append(genCurrentSignersManySigners(t, bc, nopNs), genCurrentSignersOneSigner(t, bc, nopNs)...)
		}},
	},
	interopnames.SystemIteratorValue: {
		{"refsdelta", genIteratorValueRefsDelta},
		{"numbytes", genIteratorValueNumBytes},
	},
	interopnames.SystemRuntimeGetNotifications: {
		{"notificationscount", genGetNotificationsCount},
		{"refsdelta", genGetNotificationsRefsDelta},
	},
	interopnames.SystemRuntimeLoadScript: {
		{"scriptlen", genLoadScriptScriptLen},
		{"argscount", genLoadScriptArgsCount},
		{"refsdelta", genLoadScriptRefsDelta},
	},
	interopnames.SystemRuntimeNotify: {
		{"eventscount", genNotifyEventsCount},
		{"paramscount", genNotifyParamsCount},
		{"itemscount", genNotifyItemsCount},
	},
}

type depGenerator struct {
	name string
	run  func(t *testing.T, bc *core.Blockchain, nopNs float64) []feebench.Sample
}

var staticGenerators = map[string]func(t *testing.T, bc *core.Blockchain, nopNs float64) float64{
	interopnames.SystemContractCreateStandardAccount: genCreateStandardAccount,
	interopnames.SystemContractGetCallFlags:          genGetCallFlags,
	interopnames.SystemCryptoCheckSig:                genCheckSig,
	interopnames.SystemIteratorNext:                  genIteratorNext,
	interopnames.SystemStorageFind:                   genStorageFindFromDisk,
	interopnames.SystemStorageGet:                    genStorageGetFromDisk,
	interopnames.SystemStorageGetContext:             genStorageGetContext,
	interopnames.SystemStorageGetReadOnlyContext:     genStorageGetReadOnlyContext,
	interopnames.SystemStorageAsReadOnly:             genStorageAsReadOnly,
	interopnames.SystemRuntimeBurnGas:                genBurnGas,
	interopnames.SystemRuntimeGasLeft:                genGasLeft,
	interopnames.SystemRuntimeGetAddressVersion:      genGetAddressVersion,
	interopnames.SystemRuntimeGetCallingScriptHash:   genGetCallingScriptHash,
	interopnames.SystemRuntimeGetEntryScriptHash:     genGetEntryScriptHash,
	interopnames.SystemRuntimeGetExecutingScriptHash: genGetExecutingScriptHash,
	interopnames.SystemRuntimeGetInvocationCounter:   genGetInvocationCounter,
	interopnames.SystemRuntimeGetNetwork:             genGetNetwork,
	interopnames.SystemRuntimeGetRandom:              genGetRandom,
	interopnames.SystemRuntimeGetScriptContainer:     genGetScriptContainer,
	interopnames.SystemRuntimeLog:                    genLog,
	interopnames.SystemRuntimeGetTime:                genGetTime,
	interopnames.SystemRuntimeGetTrigger:             genGetTrigger,
	interopnames.SystemRuntimePlatform:               genPlatform,
}

func combineRows(t *testing.T, bc *core.Blockchain, deps []depGenerator, nopNs float64) (header []string, rows []feebench.Sample) {
	for _, dep := range deps {
		header = append(header, dep.name)
	}
	header = append(header, "nops")

	for _, dep := range deps {
		rows = append(rows, dep.run(t, bc, nopNs)...)
	}
	return header, rows
}

type benchCase struct {
	f            func(*interop.Context) error
	preFunc      func(*interop.Context)
	itemsToPush  []any
	numToPop     int
	isStepNeeded bool
}

func benchInterop(b *testing.B, chain *core.Blockchain, ic *interop.Context, bc benchCase, cs *state.Contract) {
	if ic == nil {
		ic = feebench.NewContext(b, chain, nil)
		ic.VM.LoadScript(nil)
	}
	if cs != nil {
		err := native.PutContractState(ic.DAO, ic.Chain.NativeManagementID(), cs)
		require.NoError(b, err)
	}
	ic.VM.SetGasLimit(-1)

	for b.Loop() {
		b.StopTimer()
		if bc.preFunc != nil {
			bc.preFunc(ic)
		}
		for _, item := range bc.itemsToPush {
			ic.VM.Estack().PushVal(item)
		}
		b.StartTimer()

		err := bc.f(ic)
		b.StopTimer()
		require.NoError(b, err)
		for range bc.numToPop {
			ic.VM.Estack().Pop()
		}
		if bc.isStepNeeded {
			require.NoError(b, ic.VM.Step())
			ic.VM.Estack().Clear()
		}
		b.StartTimer()
	}
}
