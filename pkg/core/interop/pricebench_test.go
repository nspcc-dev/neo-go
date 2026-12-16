package interop_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/nspcc-dev/neo-go/internal/feebench"
	"github.com/nspcc-dev/neo-go/internal/random"
	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core"
	"github.com/nspcc-dev/neo-go/pkg/core/dao"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/core/interop/contract"
	"github.com/nspcc-dev/neo-go/pkg/core/interop/crypto"
	"github.com/nspcc-dev/neo-go/pkg/core/interop/iterator"
	"github.com/nspcc-dev/neo-go/pkg/core/interop/runtime"
	istorage "github.com/nspcc-dev/neo-go/pkg/core/interop/storage"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativehashes"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	"github.com/nspcc-dev/neo-go/pkg/core/state"
	"github.com/nspcc-dev/neo-go/pkg/core/storage"
	"github.com/nspcc-dev/neo-go/pkg/core/storage/dbconfig"
	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
	"github.com/nspcc-dev/neo-go/pkg/crypto/hash"
	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
	"github.com/nspcc-dev/neo-go/pkg/neotest"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/callflag"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/manifest"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/nef"
	"github.com/nspcc-dev/neo-go/pkg/util"
	"github.com/nspcc-dev/neo-go/pkg/vm"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
)

// --- System.Contract.* ---

func genContractCallNameLen(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(nameLen int) feebench.Sample {
		cs := newContractWithMethodNameLen(nameLen)
		name := []byte(cs.Manifest.ABI.Methods[0].Name)
		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			benchInterop(b, chain, nil, benchCase{
				f:           contract.Call,
				itemsToPush: []any{[]any{}, int32(0), name, cs.Hash},
				// Call pushes a new context onto Istack.
				// One Step executes single RET and unloads it.
				isStepNeeded: true,
			}, cs)
		})
		return feebench.Sample{Deps: []int{nameLen, 0, 0, 1, 0}, Value: ns / nopNs}
	}

	maxNameLen := getMaxMethodNameLen()
	return feebench.SampleRange(1, maxNameLen, measure)
}

func getMaxMethodNameLen() int {
	i := sort.Search(manifest.MaxManifestSize+1, func(nameLen int) bool {
		cs := newContractWithMethodNameLen(nameLen)
		data, err := json.Marshal(cs.Manifest)
		if err != nil || len(data) > manifest.MaxManifestSize {
			return true
		}
		d := dao.NewSimple(storage.NewMemoryStore(), false)
		return d.PutStorageConvertible(1, []byte{1}, cs) != nil
	})
	return i - 1
}

func newContractWithMethodNameLen(nameLen int) *state.Contract {
	cs := newContractWithMethodCount(1)
	cs.Manifest.ABI.Methods[0].Name = strings.Repeat("a", nameLen)
	return cs
}

func genContractCallArgsCount(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(argsCount int) feebench.Sample {
		args := make([]any, argsCount)
		cs := newContractWithParamCount(argsCount)
		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			benchInterop(b, chain, nil, benchCase{
				f:           contract.Call,
				itemsToPush: []any{args, int32(0), "", cs.Hash},
				numToPop:    argsCount,
				// Call pushes a new context onto Istack.
				// One Step executes single RET and unloads it.
				isStepNeeded: true,
			}, cs)
		})
		return feebench.Sample{Deps: []int{0, argsCount, 0, 1, 0}, Value: ns / nopNs}
	}

	maxArgsCount := getMaxContractParamCount()
	return feebench.SampleRange(0, maxArgsCount, measure)
}

func getMaxContractParamCount() int {
	i := sort.Search(vm.MaxStackSize, func(paramCount int) bool {
		cs := newContractWithParamCount(paramCount)
		d := dao.NewSimple(storage.NewMemoryStore(), false)
		return d.PutStorageConvertible(1, []byte{1}, cs) != nil
	})
	return i - 1
}

func genContractCallPermissionsCount(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(permissionsCount int) feebench.Sample {
		cs := newContractWithParamCount(0)

		callerManifest := manifest.NewManifest("caller")
		callerManifest.Permissions = make([]manifest.Permission, permissionsCount)
		for j := range permissionsCount - 1 {
			callerManifest.Permissions[j] = *manifest.NewPermission(manifest.PermissionHash, random.Uint160())
		}
		callerManifest.Permissions[permissionsCount-1] = *manifest.NewPermission(manifest.PermissionHash, cs.Hash)

		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			ic := feebench.NewContext(b, chain, nil)
			callerScript := []byte{byte(opcode.RET)}
			callerNEF, err := nef.NewFile(callerScript)
			require.NoError(b, err)
			ic.VM.LoadNEFMethod(callerNEF, callerManifest, util.Uint160{}, hash.Hash160(callerScript),
				callflag.All, false, 0, -1, nil, nil, false)

			benchInterop(b, chain, ic, benchCase{
				f:           contract.Call,
				itemsToPush: []any{[]any{}, int32(0), "", cs.Hash},
				// Call pushes a new context onto Istack.
				// One Step executes single RET and unloads it.
				isStepNeeded: true,
			}, cs)
		})
		return feebench.Sample{Deps: []int{0, 0, permissionsCount, 1, 0}, Value: ns / nopNs}
	}

	maxPermissionsCount := getMaxManifestPermissionsCount()
	return feebench.SampleRange(1, maxPermissionsCount, measure)
}

func genContractCallMethodsCount(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(methodsCount int) feebench.Sample {
		cs := newContractWithMethodCount(methodsCount)
		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			benchInterop(b, chain, nil, benchCase{
				f:           contract.Call,
				itemsToPush: []any{[]any{}, int32(0), "", cs.Hash},
				// Call pushes a new context onto Istack.
				// One Step executes single RET and unloads it.
				isStepNeeded: true,
			}, cs)
		})
		return feebench.Sample{Deps: []int{0, 0, 0, methodsCount, 0}, Value: ns / nopNs}
	}

	maxMethodsCount := getMaxMethodsCount()
	return feebench.SampleRange(1, maxMethodsCount, measure)
}

func getMaxMethodsCount() int {
	i := sort.Search(vm.MaxStackSize, func(methodCount int) bool {
		cs := newContractWithMethodCount(methodCount)
		d := dao.NewSimple(storage.NewMemoryStore(), false)
		return d.PutStorageConvertible(1, []byte{1}, cs) != nil
	})
	return i - 1
}

func newContractWithMethodCount(methodCount int) *state.Contract {
	methods := make([]manifest.Method, methodCount)
	for i := range methods {
		methods[i] = manifest.Method{Name: strconv.Itoa(i), ReturnType: smartcontract.VoidType}
	}
	if methodCount > 0 {
		methods[methodCount-1] = manifest.Method{Name: "", ReturnType: smartcontract.VoidType}
	}
	return &state.Contract{
		ContractBase: state.ContractBase{
			Hash: random.Uint160(),
			Manifest: manifest.Manifest{
				ABI: manifest.ABI{
					Methods: methods,
				},
			},
		},
	}
}

func genContractCallRefsDelta(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(arraySize int) feebench.Sample {
		cs := newContractWithParamCount(1)
		inner := make([]any, arraySize)
		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			benchInterop(b, chain, nil, benchCase{
				f:           contract.Call,
				itemsToPush: []any{[]any{inner}, int32(0), "", cs.Hash},
				numToPop:    1,
				// Call pushes a new context onto Istack.
				// One Step executes single RET and unloads it.
				isStepNeeded: true,
			}, cs)
		})
		return feebench.Sample{Deps: []int{0, 1, 0, 1, arraySize}, Value: ns / nopNs}
	}

	return feebench.SampleRange(0, vm.MaxStackSize, measure)
}

func newContractWithParamCount(paramCount int) *state.Contract {
	return &state.Contract{
		ContractBase: state.ContractBase{
			Hash: random.Uint160(),
			Manifest: manifest.Manifest{
				ABI: manifest.ABI{
					Methods: []manifest.Method{
						{
							Parameters: make([]manifest.Parameter, paramCount),
							ReturnType: smartcontract.VoidType,
						},
					},
				},
			},
		},
	}
}

func genContractCallNativeRefsDelta(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(arraySize int) feebench.Sample {
		items := make([]stackitem.Item, 0, arraySize)
		for range arraySize {
			items = append(items, stackitem.Null{})
		}
		arr := stackitem.NewArray(items)
		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			ic := feebench.NewContext(b, chain, nil)
			var stdlib interop.Contract
			for _, n := range ic.Natives {
				if n.Metadata().Name == nativenames.StdLib {
					stdlib = n
					break
				}
			}
			var current config.Hardfork
			for _, hf := range config.Hardforks {
				if !ic.IsHardforkEnabled(hf) {
					break
				}
				current = hf
			}
			hfMD := stdlib.Metadata().HFSpecificContractMD(&current)
			method, _ := hfMD.GetMethod("serialize", 1)

			for b.Loop() {
				b.StopTimer()
				ic.SpawnVM()
				ic.VM.SetGasLimit(-1)
				ic.VM.LoadNEFMethod(&hfMD.NEF, &hfMD.Manifest, util.Uint160{}, hfMD.Hash,
					callflag.All, false, method.SyscallOffset, -1, nil, nil, false)
				ic.VM.Estack().PushItem(arr)
				ic.VM.Estack().PushVal(0)

				b.StartTimer()
				err := ic.VM.Step()
				b.StopTimer()
				require.NoError(b, err)

				ic.VM.Estack().Pop()
				b.StartTimer()
			}
		})
		return feebench.Sample{Deps: []int{arraySize + 1}, Value: ns / nopNs}
	}

	return feebench.SampleRange(0, vm.MaxStackSize-2, measure)
}

func genCreateMultisigAccount(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	priv, err := keys.NewPrivateKey()
	require.NoError(t, err)
	pubBytes := priv.PublicKey().Bytes()

	measure := func(n int) feebench.Sample {
		pubs := make([]any, n)
		for j := range pubs {
			pubs[j] = pubBytes
		}
		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			benchInterop(b, chain, nil, benchCase{
				f:           contract.CreateMultisigAccount,
				itemsToPush: []any{pubs, 1},
				numToPop:    1,
			}, nil)
		})
		return feebench.Sample{Deps: []int{n}, Value: ns / nopNs}
	}

	return feebench.SampleRange(1, vm.MaxStackSize, measure)
}

func genCreateStandardAccount(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	priv, err := keys.NewPrivateKey()
	require.NoError(t, err)
	pubBytes := priv.PublicKey().Bytes()

	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:           contract.CreateStandardAccount,
			itemsToPush: []any{pubBytes},
			numToPop:    1,
		}, nil)
	})
	return ns / nopNs
}

func genGetCallFlags(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:        contract.GetCallFlags,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

// --- System.Crypto.* ---

func genCheckMultisig(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	priv, err := keys.NewPrivateKey()
	require.NoError(t, err)

	tx := transaction.New([]byte{0, 1, 2}, 1)
	ic := feebench.NewContext(t, chain, tx)
	sign := priv.SignHashable(ic.Network, tx)
	pub := priv.PublicKey().Bytes()

	measure := func(keysCount int) feebench.Sample {
		pubs := make([]any, keysCount)
		sigs := make([]any, keysCount)
		for j := range pubs {
			pubs[j] = pub
			sigs[j] = sign
		}

		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			benchInterop(b, chain, ic, benchCase{
				f:           crypto.ECDSASecp256r1CheckMultisig,
				itemsToPush: []any{sigs, pubs},
				numToPop:    1,
			}, nil)
		})
		return feebench.Sample{Deps: []int{keysCount}, Value: ns / nopNs}
	}

	return feebench.SampleRange(1, vm.MaxStackSize/2, measure)
}

func genCheckSig(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	priv, err := keys.NewPrivateKey()
	require.NoError(t, err)

	tx := transaction.New([]byte{0, 1, 2}, 1)
	ic := feebench.NewContext(t, chain, tx)
	sign := priv.SignHashable(ic.Network, tx)
	pub := priv.PublicKey().Bytes()

	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, ic, benchCase{
			f:           crypto.ECDSASecp256r1CheckSig,
			itemsToPush: []any{sign, pub},
			numToPop:    1,
		}, nil)
	})
	return ns / nopNs
}

// --- System.Iterator.* ---

func genIteratorNext(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ch := make(chan storage.KeyValue)
	close(ch)
	it := stackitem.NewInterop(istorage.NewIterator(ch, nil, 0))
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:           iterator.Next,
			itemsToPush: []any{it},
			numToPop:    1,
		}, nil)
	})
	return ns / nopNs
}

func genIteratorValueRefsDelta(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(arraySize int) feebench.Sample {
		ns := iteratorValueNsPerOp(t, chain, stackitem.Make(make([]any, arraySize)))
		return feebench.Sample{Deps: []int{arraySize + 1, 0}, Value: ns / nopNs}
	}

	return feebench.SampleRange(0, vm.MaxStackSize-1, measure)
}

func genIteratorValueNumBytes(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(numBytes int) feebench.Sample {
		ns := iteratorValueNsPerOp(t, chain, stackitem.Make(make([]byte, numBytes)))
		return feebench.Sample{Deps: []int{1, numBytes}, Value: ns / nopNs}
	}

	return feebench.SampleRange(0, stackitem.MaxSize, measure)
}

func iteratorValueNsPerOp(t *testing.T, chain *core.Blockchain, item stackitem.Item) float64 {
	itemBytes, err := stackitem.Serialize(item)
	require.NoError(t, err)
	ch := make(chan storage.KeyValue, 1)
	it := istorage.NewIterator(ch, nil, istorage.FindDeserialize|istorage.FindValuesOnly)

	ch <- storage.KeyValue{
		Key:   []byte{42},
		Value: itemBytes,
	}
	it.Next()

	return feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:           iterator.Value,
			itemsToPush: []any{stackitem.NewInterop(it)},
			numToPop:    1,
		}, nil)
	})
}

// --- System.Runtime.* ---

func genBurnGas(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:           runtime.BurnGas,
			itemsToPush: []any{int64(1)},
			numToPop:    0,
		}, nil)
	})
	return ns / nopNs
}

func genCheckWitnessRulesCount(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(rulesCount int) feebench.Sample {
		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			checkWitnessBenchCase(b, chain, 0, rulesCount, nil)
		})
		return feebench.Sample{Deps: []int{rulesCount, 0}, Value: ns / nopNs}
	}

	// One point less to cover the whole range: 1, 3, ..., 15.
	step := (maxSubitems - 1) / (feebench.NSteps - 1)
	curr := 1
	rows := make([]feebench.Sample, 0, feebench.NSteps+1)
	rows = append(rows, feebench.Sample{Deps: []int{0, 0}, Value: genCheckWitnessCalledByEntry(t, chain, nopNs)})
	for range feebench.NSteps {
		rows = append(rows, measure(curr))
		curr += step
	}
	return rows
}

func genCheckWitnessGroupsCount(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	groupKey, err := keys.NewPrivateKey()
	require.NoError(t, err)
	groupPub := groupKey.PublicKey()
	nefFile, err := nef.NewFile([]byte{byte(opcode.RET)})
	require.NoError(t, err)
	m := manifest.NewManifest("target")
	m.ABI.Methods = []manifest.Method{{Name: "main", ReturnType: smartcontract.VoidType}}
	maxGroupsCount := getMaxManifestGroupsCount(t, &neotest.Contract{NEF: nefFile, Manifest: m})

	measure := func(groupsCount int) feebench.Sample {
		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			checkWitnessBenchCase(b, chain, groupsCount, maxSubitems, groupPub)
		})
		return feebench.Sample{Deps: []int{maxSubitems, groupsCount}, Value: ns / nopNs}
	}

	return feebench.SampleRange(0, maxGroupsCount, measure)
}

func checkWitnessBenchCase(b *testing.B, chain *core.Blockchain, groupsCount, rulesCount int, groupPub *keys.PublicKey) {
	targetHash := random.Uint160()
	checkedHash := random.Uint160()

	groups := make([]manifest.Group, groupsCount)
	for i := range groups {
		groups[i] = manifest.Group{PublicKey: groupPub}
	}
	cs := &state.Contract{
		ContractBase: state.ContractBase{
			Hash:     targetHash,
			Manifest: manifest.Manifest{Groups: groups},
		},
	}

	allowedGroupKey, err := keys.NewPrivateKey()
	require.NoError(b, err)
	allowedGroups := make([]*keys.PublicKey, maxSubitems)
	for i := range allowedGroups {
		allowedGroups[i] = allowedGroupKey.PublicKey()
	}
	allowedContracts := make([]util.Uint160, maxSubitems)
	for i := range allowedContracts {
		allowedContracts[i] = random.Uint160()
	}
	rules := make([]transaction.WitnessRule, rulesCount)
	for i := range rules {
		top := make(transaction.ConditionOr, maxSubitems)
		for j := range top {
			mid := make(transaction.ConditionOr, maxSubitems)
			for k := range mid {
				h := random.Uint160()
				csh := transaction.ConditionScriptHash(h)
				mid[k] = &csh
			}
			top[j] = &mid
		}
		rules[i] = transaction.WitnessRule{Action: transaction.WitnessDeny, Condition: &top}
	}
	signers := make([]transaction.Signer, transaction.MaxAttributes)
	for i := range transaction.MaxAttributes - 1 {
		signers[i] = transaction.Signer{Account: random.Uint160()}
	}
	signers[transaction.MaxAttributes-1] = transaction.Signer{
		Account: checkedHash,
		Scopes: transaction.CalledByEntry | transaction.CustomContracts |
			transaction.CustomGroups | transaction.Rules,
		AllowedContracts: allowedContracts,
		AllowedGroups:    allowedGroups,
		Rules:            rules,
	}
	ic := feebench.NewContext(b, chain, &transaction.Transaction{Signers: signers})

	ic.VM.LoadScriptWithHash([]byte{byte(opcode.RET)}, random.Uint160(), callflag.All)
	ic.VM.LoadScriptWithHash([]byte{byte(opcode.RET)}, random.Uint160(), callflag.All)
	ic.VM.LoadScriptWithHash([]byte{byte(opcode.RET)}, targetHash, callflag.All)

	benchInterop(b, chain, ic, benchCase{
		f:           runtime.CheckWitness,
		itemsToPush: []any{checkedHash.BytesBE()},
		numToPop:    1,
	}, cs)
}

func genCheckWitnessCalledByEntry(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		checkedHash := random.Uint160()
		signers := make([]transaction.Signer, transaction.MaxAttributes)
		for i := range transaction.MaxAttributes - 1 {
			signers[i] = transaction.Signer{Account: random.Uint160()}
		}
		signers[transaction.MaxAttributes-1] = transaction.Signer{
			Account: checkedHash,
			Scopes:  transaction.CalledByEntry,
		}
		ic := feebench.NewContext(b, chain, &transaction.Transaction{Signers: signers})

		ic.VM.LoadScriptWithHash([]byte{byte(opcode.RET)}, random.Uint160(), callflag.All)

		benchInterop(b, chain, ic, benchCase{
			f:           runtime.CheckWitness,
			itemsToPush: []any{checkedHash.BytesBE()},
			numToPop:    1,
		}, nil)
	})
	return ns / nopNs
}

func genCurrentSignersManySigners(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	groupKey, err := keys.NewPrivateKey()
	require.NoError(t, err)
	groupPub := groupKey.PublicKey()

	allowedGroups := make([]*keys.PublicKey, maxSubitems)
	for i := range allowedGroups {
		allowedGroups[i] = groupPub
	}
	allowedContracts := make([]util.Uint160, maxSubitems)
	for i := range allowedContracts {
		allowedContracts[i] = random.Uint160()
	}
	rules := make([]transaction.WitnessRule, maxSubitems)
	for i := range rules {
		csh := transaction.ConditionScriptHash(random.Uint160())
		rules[i] = transaction.WitnessRule{Action: transaction.WitnessDeny, Condition: &csh}
	}
	// Signer (6), contracts and groups (1 each), rules (array, action, ScriptHash (array, type, hash)).
	signerRefs := 6 + 2*maxSubitems + 5*maxSubitems

	measure := func(signersCount int) feebench.Sample {
		signers := make([]transaction.Signer, signersCount)
		for i := range signers {
			signers[i] = transaction.Signer{
				Account:          random.Uint160(),
				Scopes:           transaction.CustomContracts | transaction.CustomGroups | transaction.Rules,
				AllowedContracts: allowedContracts,
				AllowedGroups:    allowedGroups,
				Rules:            rules,
			}
		}
		return feebench.Sample{Deps: []int{1 + signersCount*signerRefs}, Value: measureCurrentSigners(t, chain, signers, nopNs)}
	}

	// One point less to cover the whole range: 1, 3, ..., 15.
	step := (transaction.MaxAttributes - 1) / (feebench.NSteps - 1)
	curr := 1
	rows := make([]feebench.Sample, 0, feebench.NSteps)
	for range feebench.NSteps {
		rows = append(rows, measure(curr))
		curr += step
	}
	return rows
}

func genCurrentSignersOneSigner(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	newSignerWithRefs := func(refsDelta int) (transaction.Signer, int) {
		leftRefs := refsDelta - 6 // one signer has 6 references by default
		rules := make([]transaction.WitnessRule, 0, maxSubitems)
		for leftRefs > 0 && len(rules) < maxSubitems {
			leftRefs -= 2 + 3 // rule (array, action) and top Or (array, type, operands array)
			top := make(transaction.ConditionOr, 0, maxSubitems)
			for len(top) == 0 || leftRefs > 0 && len(top) < maxSubitems {
				leftRefs -= 3 // mid Or (array, type, operands array)
				mid := make(transaction.ConditionOr, 0, maxSubitems)
				for len(mid) == 0 || leftRefs > 0 && len(mid) < maxSubitems {
					leftRefs -= 3 // ScriptHash (array, type, hash)
					csh := transaction.ConditionScriptHash(random.Uint160())
					mid = append(mid, &csh)
				}
				top = append(top, &mid)
			}
			rules = append(rules, transaction.WitnessRule{Action: transaction.WitnessDeny, Condition: &top})
		}
		signer := transaction.Signer{
			Account: random.Uint160(),
			Scopes:  transaction.Rules,
			Rules:   rules,
		}
		return signer, refsDelta - leftRefs
	}

	measure := func(refsDelta int) feebench.Sample {
		signer, actualRefsDelta := newSignerWithRefs(refsDelta)
		signers := []transaction.Signer{signer}
		return feebench.Sample{Deps: []int{1 + actualRefsDelta}, Value: measureCurrentSigners(t, chain, signers, nopNs)}
	}

	step := vm.MaxStackSize / feebench.NSteps
	rows := make([]feebench.Sample, 0, feebench.NSteps+1)
	for refsDelta := 0; refsDelta <= vm.MaxStackSize; refsDelta += step {
		rows = append(rows, measure(refsDelta))
	}
	return rows
}

func measureCurrentSigners(t *testing.T, chain *core.Blockchain, signers []transaction.Signer, nopNs float64) float64 {
	tx := transaction.New(nil, 0)
	tx.Signers = signers
	ic := feebench.NewContext(t, chain, tx)

	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, ic, benchCase{
			f:        runtime.CurrentSigners,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genGasLeft(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:        runtime.GasLeft,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genGetAddressVersion(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:        runtime.GetAddressVersion,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genGetCallingScriptHash(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		ic := feebench.NewContext(b, chain, nil)
		// Load a caller and callee so GetCallingScriptHash runs in a non-entry
		// context and measures the ByteArray path instead of the Null fast path.
		ic.VM.LoadScript(nil)
		ic.VM.LoadScript(nil)
		benchInterop(b, chain, ic, benchCase{
			f:        runtime.GetCallingScriptHash,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genGetEntryScriptHash(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:        runtime.GetEntryScriptHash,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genGetExecutingScriptHash(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:        runtime.GetExecutingScriptHash,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genGetInvocationCounter(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:        runtime.GetInvocationCounter,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genGetNetwork(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:        runtime.GetNetwork,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genGetNotificationsCount(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(notificationsCount int) feebench.Sample {
		ic := feebench.NewContext(t, chain, nil)
		notifications := make([]state.NotificationEvent, notificationsCount)
		for j := range notifications {
			notifications[j] = state.NotificationEvent{Item: stackitem.NewArray(nil)}
		}
		ic.Notifications = notifications

		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			benchInterop(b, chain, ic, benchCase{
				f:           runtime.GetNotifications,
				itemsToPush: []any{stackitem.Null{}},
				numToPop:    1,
			}, nil)
		})
		refsDelta := 1 + 4*notificationsCount // result array + array, hash, name and empty Item array per notification
		return feebench.Sample{Deps: []int{notificationsCount, refsDelta}, Value: ns / nopNs}
	}

	// 0 notifications is a valid minimal value.
	return feebench.SampleRange(0, interop.MaxNotificationCount, measure)
}

func genGetNotificationsRefsDelta(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	ic := feebench.NewContext(t, chain, nil)

	measure := func(arraySize int) feebench.Sample {
		items := make([]stackitem.Item, arraySize)
		for j := range items {
			items[j] = stackitem.Null{}
		}
		ic.Notifications = []state.NotificationEvent{
			{Item: stackitem.NewArray(items)},
		}

		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			benchInterop(b, chain, ic, benchCase{
				f:           runtime.GetNotifications,
				itemsToPush: []any{stackitem.Null{}},
				numToPop:    1,
			}, nil)
		})
		refsDelta := 1 + 1 + 3 + arraySize // result array, notification array, hash, name, Item array and its elements.
		return feebench.Sample{Deps: []int{1, refsDelta}, Value: ns / nopNs}
	}

	// An empty notification Item array is a valid minimal value.
	return feebench.SampleRange(0, vm.MaxStackSize-1, measure)
}

func genGetRandom(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:        runtime.GetRandom,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genGetScriptContainer(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ic := feebench.NewContext(t, chain, &transaction.Transaction{
		Signers: []transaction.Signer{{}},
	})

	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, ic, benchCase{
			f:        runtime.GetScriptContainer,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genGetTime(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ic := feebench.NewContext(t, chain, nil)
	ic.Block.Timestamp = 1

	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, ic, benchCase{
			f:        runtime.GetTime,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genGetTrigger(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:        runtime.GetTrigger,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genLoadScriptScriptLen(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(scriptLen int) feebench.Sample {
		script := make([]byte, scriptLen)
		for j := range script {
			script[j] = byte(opcode.RET)
		}
		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			benchInterop(b, chain, nil, benchCase{
				f:           runtime.LoadScript,
				itemsToPush: []any{[]any{}, int(callflag.All), script},
				// LoadScript loads a dynamic context onto Istack.
				// One Step executes its first RET and unloads it.
				isStepNeeded: true,
			}, nil)
		})
		// argscount=0, refsdelta=0.
		return feebench.Sample{Deps: []int{scriptLen, 0, 0}, Value: ns / nopNs}
	}

	// isStepNeeded relies on running the loaded script's RET, so the
	// script needs at least 1 byte (an empty script has no RET to run).
	return feebench.SampleRange(1, stackitem.MaxSize, measure)
}

func genLoadScriptArgsCount(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	script := []byte{byte(opcode.RET)}

	measure := func(argsCount int) feebench.Sample {
		args := make([]any, argsCount)
		for j := range args {
			args[j] = j
		}
		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			benchInterop(b, chain, nil, benchCase{
				f:           runtime.LoadScript,
				itemsToPush: []any{args, int(callflag.All), script},
				numToPop:    argsCount,
				// LoadScript loads a dynamic context onto Istack.
				// One Step executes the RET and unloads it.
				isStepNeeded: true,
			}, nil)
		})
		return feebench.Sample{Deps: []int{1, argsCount, argsCount}, Value: ns / nopNs}
	}

	// 0 args is a valid minimal value.
	return feebench.SampleRange(0, vm.MaxStackSize-1, measure)
}

func genLoadScriptRefsDelta(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	script := []byte{byte(opcode.RET)}

	measure := func(arraySize int) feebench.Sample {
		arg := stackitem.Make(make([]any, arraySize))
		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			benchInterop(b, chain, nil, benchCase{
				f:           runtime.LoadScript,
				itemsToPush: []any{[]any{arg}, int(callflag.All), script},
				numToPop:    1,
				// LoadScript loads a dynamic context onto Istack.
				// One Step executes the RET and unloads it.
				isStepNeeded: true,
			}, nil)
		})
		// scriptlen=1 (script is a single RET), argscount=1.
		return feebench.Sample{Deps: []int{1, 1, arraySize}, Value: ns / nopNs}
	}

	// An empty array argument is a valid minimal value.
	return feebench.SampleRange(0, vm.MaxStackSize-1, measure)
}

func genLog(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ic := feebench.NewContext(t, chain, nil)
	msg := string(make([]byte, runtime.MaxNotificationSize))

	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, ic, benchCase{
			f:           runtime.Log,
			itemsToPush: []any{msg},
		}, nil)
	})
	return ns / nopNs
}

func resetNotifications(ic *interop.Context) {
	ic.Notifications = ic.Notifications[:0]
}

func genNotifyEventsCount(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	setEvents := func(m *manifest.Manifest, eventsCount int) {
		events := make([]manifest.Event, eventsCount)
		for j := range events {
			events[j] = manifest.Event{Name: fmt.Sprintf("e%d", j)}
		}
		events[eventsCount-1] = manifest.Event{Name: "target"}
		m.ABI.Events = events
	}
	measure := func(eventsCount int) feebench.Sample {
		m := manifest.NewManifest("caller")
		setEvents(m, eventsCount)

		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			script := []byte{byte(opcode.RET)}
			nefFile, err := nef.NewFile(script)
			require.NoError(b, err)
			ic := feebench.NewContext(b, chain, nil)
			ic.VM.LoadNEFMethod(nefFile, m, util.Uint160{}, hash.Hash160(script), callflag.All, false, 0, -1, nil, nil, false)

			benchInterop(b, chain, ic, benchCase{
				f:           runtime.Notify,
				preFunc:     resetNotifications,
				itemsToPush: []any{[]any{}, "target"},
			}, nil)
		})
		return feebench.Sample{Deps: []int{eventsCount, 0, 0}, Value: ns / nopNs}
	}

	nefFile, err := nef.NewFile([]byte{byte(opcode.RET)})
	require.NoError(t, err)
	c := &neotest.Contract{NEF: nefFile, Manifest: manifest.NewManifest("caller")}
	maxEventsCount := getMaxManifestEventsCount(t, c, setEvents)
	return feebench.SampleRange(1, maxEventsCount, measure)
}

func genNotifyParamsCount(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	measure := func(paramsCount int) feebench.Sample {
		params := make([]manifest.Parameter, paramsCount)
		args := make([]any, paramsCount)
		for j := range params {
			params[j] = manifest.NewParameter(fmt.Sprintf("p%d", j), smartcontract.AnyType)
			args[j] = stackitem.Null{}
		}
		m := manifest.NewManifest("caller")
		m.ABI.Events = []manifest.Event{{Name: "target", Parameters: params}}

		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			script := []byte{byte(opcode.RET)}
			nefFile, err := nef.NewFile(script)
			require.NoError(b, err)
			ic := feebench.NewContext(b, chain, nil)
			ic.VM.LoadNEFMethod(nefFile, m, util.Uint160{}, hash.Hash160(script), callflag.All, false, 0, -1, nil, nil, false)

			benchInterop(b, chain, ic, benchCase{
				f:           runtime.Notify,
				preFunc:     resetNotifications,
				itemsToPush: []any{args, "target"},
			}, nil)
		})
		return feebench.Sample{Deps: []int{1, paramsCount, 0}, Value: ns / nopNs}
	}

	maxParamsCount := getMaxNotifyArgsCount()
	return feebench.SampleRange(0, maxParamsCount, measure)
}

func getMaxNotifyArgsCount() int {
	d := dao.NewSimple(storage.NewMemoryStore(), false)
	i := sort.Search(vm.MaxStackSize, func(n int) bool {
		items := make([]stackitem.Item, n)
		for j := range items {
			items[j] = stackitem.Null{}
		}
		bytes, err := d.GetItemCtx().Serialize(stackitem.NewArray(items), false)
		if err != nil {
			return true
		}
		return len(bytes) > runtime.MaxNotificationSize
	})
	return i - 1
}

func genNotifyItemsCount(t *testing.T, chain *core.Blockchain, nopNs float64) []feebench.Sample {
	params := []manifest.Parameter{manifest.NewParameter("p0", smartcontract.AnyType)}
	m := manifest.NewManifest("caller")
	m.ABI.Events = []manifest.Event{{Name: "target", Parameters: params}}

	measure := func(depth int) feebench.Sample {
		item := nestedArrayItem(depth)

		ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
			script := []byte{byte(opcode.RET)}
			nefFile, err := nef.NewFile(script)
			require.NoError(b, err)
			ic := feebench.NewContext(b, chain, nil)
			ic.VM.LoadNEFMethod(nefFile, m, util.Uint160{}, hash.Hash160(script), callflag.All, false, 0, -1, nil, nil, false)

			benchInterop(b, chain, ic, benchCase{
				f:           runtime.Notify,
				preFunc:     resetNotifications,
				itemsToPush: []any{item, "target"},
			}, nil)
		})
		return feebench.Sample{Deps: []int{1, 1, depth}, Value: ns / nopNs}
	}

	maxDepth := getMaxNotifyNestingDepth()
	return feebench.SampleRange(2, maxDepth, measure)
}

func getMaxNotifyNestingDepth() int {
	d := dao.NewSimple(storage.NewMemoryStore(), false)
	i := sort.Search(vm.MaxStackSize, func(n int) bool {
		bytes, err := d.GetItemCtx().Serialize(nestedArrayItem(n), false)
		if err != nil {
			return true
		}
		return len(bytes) > runtime.MaxNotificationSize
	})
	return i - 1
}

func nestedArrayItem(depth int) stackitem.Item {
	var item stackitem.Item = stackitem.Null{}
	for range depth - 1 {
		item = stackitem.NewArray([]stackitem.Item{item})
	}
	return item
}

func genPlatform(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:        runtime.Platform,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

// --- System.Storage.* ---

// dataPagesOffset is the offset of BoltDB data pages in the benchmark DBs. The
// first four pages, including meta and root pages, are kept hot.
var dataPagesOffset = int64(4 * os.Getpagesize())

func prepareStorage(t *testing.T, id int32, key []byte) (*storage.BoltDBStore, string) {
	dbPath := filepath.Join(t.TempDir(), "chain.bolt")
	st, err := storage.NewBoltDBStore(dbconfig.BoltDBOptions{FilePath: dbPath})
	require.NoError(t, err)
	d := dao.NewSimple(st, false)
	d.PutStorageItem(id, []byte{0x02}, make([]byte, 16*1024))
	d.PutStorageItem(id, key, []byte{0x02})
	_, err = d.Persist()
	require.NoError(t, err)
	return st, dbPath
}

func genStorageGetFromDisk(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	const id = 1
	key := []byte{0x01}

	st, dbPath := prepareStorage(t, id, key)
	defer func() { require.NoError(t, st.Close()) }()

	ic := feebench.NewContext(t, chain, nil)
	stc := stackitem.NewInterop(&istorage.Context{ID: id})
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		for b.Loop() {
			b.StopTimer()
			if err := dropPageCache(dbPath, dataPagesOffset); err != nil {
				t.Errorf("failed to drop page cache: %v", err)
				b.FailNow()
			}
			ic.DAO = dao.NewSimple(st, false).GetPrivate()
			ic.VM.Estack().PushVal(key)
			ic.VM.Estack().PushItem(stc)
			b.StartTimer()

			err := istorage.Get(ic)

			b.StopTimer()
			require.NoError(b, err)
			require.NotEqual(b, stackitem.Null{}, ic.VM.Estack().Pop().Item(), "stored record is not found")
			b.StartTimer()
		}
	})
	return ns / nopNs
}

func genStorageFindFromDisk(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	const id = 1
	prefix := []byte{0x01}

	st, dbPath := prepareStorage(t, id, prefix)
	defer func() { require.NoError(t, st.Close()) }()

	ic := feebench.NewContext(t, chain, nil)
	stc := stackitem.NewInterop(&istorage.Context{ID: id})
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		for b.Loop() {
			b.StopTimer()
			if err := dropPageCache(dbPath, dataPagesOffset); err != nil {
				t.Errorf("failed to drop page cache: %v", err)
				b.FailNow()
			}
			ic.DAO = dao.NewSimple(st, false).GetPrivate()
			ic.VM.Estack().PushVal(istorage.FindDefault)
			ic.VM.Estack().PushVal(prefix)
			ic.VM.Estack().PushItem(stc)
			b.StartTimer()

			err := istorage.Find(ic)
			if err == nil {
				err = iterator.Next(ic)
			}

			b.StopTimer()
			require.NoError(b, err)
			require.True(b, ic.VM.Estack().Pop().Bool(), "stored record is not found")
			ic.Finalize()
			b.StartTimer()
		}
	})
	return ns / nopNs
}

func genStorageGetContext(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		ic := feebench.NewContext(b, chain, nil)
		ic.VM.LoadScriptWithHash([]byte{byte(opcode.RET)}, nativehashes.ContractManagement, callflag.All)

		benchInterop(b, chain, ic, benchCase{
			f:        istorage.GetContext,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genStorageGetReadOnlyContext(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		ic := feebench.NewContext(b, chain, nil)
		ic.VM.LoadScriptWithHash([]byte{byte(opcode.RET)}, nativehashes.ContractManagement, callflag.All)

		benchInterop(b, chain, ic, benchCase{
			f:        istorage.GetReadOnlyContext,
			numToPop: 1,
		}, nil)
	})
	return ns / nopNs
}

func genStorageAsReadOnly(t *testing.T, chain *core.Blockchain, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		benchInterop(b, chain, nil, benchCase{
			f:           istorage.ContextAsReadOnly,
			itemsToPush: []any{stackitem.NewInterop(&istorage.Context{ID: 1})},
			numToPop:    1,
		}, nil)
	})
	return ns / nopNs
}
