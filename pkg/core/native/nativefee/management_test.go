package nativefee

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/nspcc-dev/neo-go/internal/feebench"
	"github.com/nspcc-dev/neo-go/pkg/core/native"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	"github.com/nspcc-dev/neo-go/pkg/core/state"
	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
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

type nefParams struct {
	tokencount int
	scriptlen  int
}

type manifestParams struct {
	namelen         int
	methodnamelen   int
	groupcount      int
	permissioncount int
	standardcount   int
	trustcount      int
	methodcount     int
	eventcount      int
	paramcount      int
}

type contractParams struct {
	nefParams
	manifestParams
}

// --- ContractManagement.GetContract ---

func genManagementGetContractNEFSize(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(1, getMaxScriptLength(t, contractParams{}), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			nefParams: nefParams{scriptlen: curr},
		})
		return measureGetContract(t, nopNs, cs)
	})
}

func genManagementGetContractRefsDelta(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(1, getMaxPermissionCount(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{permissioncount: curr},
		})
		return measureGetContract(t, nopNs, cs)
	})
}

func genManagementGetContractWorst(t *testing.T, nopNs float64) feebench.Sample {
	p := contractParams{
		manifestParams: manifestParams{permissioncount: getMaxPermissionCount(t)},
	}
	p.scriptlen = getMaxScriptLength(t, p)
	return measureGetContract(t, nopNs, newContract(t, p))
}

func genManagementGetContractMethodNameLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(1, getMaxMethodNameLen(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{permissioncount: 1, methodnamelen: curr},
		})
		return measureGetContract(t, nopNs, cs)
	})
}

func measureGetContract(t *testing.T, nopNs float64, cs *state.Contract) feebench.Sample {
	const refsPerPermission = 3
	require.NoError(t, validateContract(cs))
	nefBytes, err := cs.NEF.Bytes()
	require.NoError(t, err)
	refsDelta := refsPerPermission * len(cs.Manifest.Permissions)
	methodNameLen := 0
	for _, p := range cs.Manifest.Permissions {
		refsDelta += len(p.Methods.Value)
		for _, name := range p.Methods.Value {
			methodNameLen += len(name)
		}
	}
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.Management)
		ic.VM.LoadScript(nil)
		require.NoError(b, native.PutContractState(ic.DAO, md.ID, cs))

		method, ok := md.GetMethod("getContract", 1)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.NewByteArray(cs.Hash.BytesBE())}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{len(nefBytes), refsDelta, methodNameLen}, Value: ns / nopNs}
}

// --- ContractManagement.Update ---

func genManagementTokensCount(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(0, getMaxTokenCount(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			nefParams: nefParams{tokencount: curr},
		})
		return measureUpdate(t, nopNs, cs)
	})
}

func genManagementScriptLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(1, getMaxScriptLength(t, contractParams{}), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			nefParams: nefParams{scriptlen: curr},
		})
		return measureUpdate(t, nopNs, cs)
	})
}

func genManagementManifestSize(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(1, getMaxNameLen(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{namelen: curr},
		})
		return measureUpdate(t, nopNs, cs)
	})
}

func genManagementGroupCount(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(0, getMaxGroupCount(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{groupcount: curr},
		})
		return measureUpdate(t, nopNs, cs)
	})
}

func genManagementPermissionCount(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(0, getMaxPermissionCount(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{permissioncount: curr},
		})
		return measureUpdate(t, nopNs, cs)
	})
}

func genManagementStandardCount(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(0, getMaxStandardCount(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{standardcount: curr},
		})
		return measureUpdate(t, nopNs, cs)
	})
}

func genManagementTrustCount(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(0, getMaxTrustCount(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{trustcount: curr},
		})
		return measureUpdate(t, nopNs, cs)
	})
}

func genManagementMethodCount(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(1, getMaxMethodCount(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{methodcount: curr},
		})
		return measureUpdate(t, nopNs, cs)
	})
}

func genManagementEventCount(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(0, getMaxEventCount(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{eventcount: curr},
		})
		return measureUpdate(t, nopNs, cs)
	})
}

func genManagementParamCount(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(0, getMaxParamCount(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{paramcount: curr},
		})
		return measureUpdate(t, nopNs, cs)
	})
}

func measureUpdate(t *testing.T, nopNs float64, cs *state.Contract) feebench.Sample {
	require.NoError(t, validateContract(cs))
	nefBytes, err := cs.NEF.Bytes()
	require.NoError(t, err)
	manifestBytes, err := json.Marshal(&cs.Manifest)
	require.NoError(t, err)
	paramCount := 0
	for _, m := range cs.Manifest.ABI.Methods {
		paramCount += len(m.Parameters)
	}
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		bc, ic, md := newNativeContext(b, nativenames.Management)
		method, ok := md.GetMethod("update", 2)
		require.True(b, ok)
		ic.VM.LoadNEFMethod(&md.NEF, &md.Manifest, cs.Hash, md.Hash, callflag.All,
			false, method.MD.Offset, -1, nil, nil, false)
		old := newContract(b, contractParams{})
		old.UpdateCounter = 0
		old.Hash = cs.Hash
		old.Manifest.Name = cs.Manifest.Name
		require.NoError(b, native.PutContractState(ic.DAO, md.ID, old))
		args := []stackitem.Item{
			stackitem.NewByteArray(nefBytes),
			stackitem.NewByteArray(manifestBytes),
		}
		popArgsPushRes := func(stackitem.Item) {}
		base := ic.DAO
		for b.Loop() {
			b.StopTimer()
			ic.DAO = base.GetPrivate()
			ic.DAO.GetRWCache(md.ID)
			ic.DAO.GetRWCache(bc.NativePolicyID())
			ic.Notifications = nil
			b.StartTimer()

			method.DeferrableFunc(ic, args, popArgsPushRes)
		}
	})
	return feebench.Sample{Deps: []int{
		len(cs.NEF.Tokens), len(cs.NEF.Script), len(manifestBytes),
		len(cs.Manifest.Groups), len(cs.Manifest.Permissions), len(cs.Manifest.SupportedStandards),
		len(cs.Manifest.Trusts.Value), len(cs.Manifest.ABI.Methods), len(cs.Manifest.ABI.Events), paramCount,
	}, Value: ns / nopNs}
}

// --- ContractManagement.HasMethod ---

func genManagementHasMethodCount(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.SampleRange(1, getMaxMethodCount(t), func(curr int) feebench.Sample {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{methodcount: curr},
		})
		name := cs.Manifest.ABI.Methods[len(cs.Manifest.ABI.Methods)-1].Name
		return measureHasMethod(t, nopNs, cs, name)
	})
}

func genManagementHasMethodNameLen(t *testing.T, nopNs float64) []feebench.Sample {
	cs := newContract(t, contractParams{})
	return feebench.SampleRange(1, stackitem.MaxSize, func(curr int) feebench.Sample {
		return measureHasMethod(t, nopNs, cs, strings.Repeat("m", curr))
	})
}

func measureHasMethod(t *testing.T, nopNs float64, cs *state.Contract, name string) feebench.Sample {
	require.NoError(t, validateContract(cs))
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.Management)
		ic.VM.LoadScript(nil)
		require.NoError(b, native.PutContractState(ic.DAO, md.ID, cs))
		method, ok := md.GetMethod("hasMethod", 3)
		require.True(b, ok)
		args := []stackitem.Item{
			stackitem.NewByteArray(cs.Hash.BytesBE()),
			stackitem.Make(name),
			stackitem.Make(0),
		}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{len(cs.Manifest.ABI.Methods), len(name)}, Value: ns / nopNs}
}

// --- ContractManagement.IsContract ---

func genManagementIsContract(t *testing.T, nopNs float64) float64 {
	ns := feebench.MeasureNsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.Management)
		ic.VM.LoadScript(nil)
		cs := newContract(b, contractParams{})
		require.NoError(b, validateContract(cs))
		require.NoError(b, native.PutContractState(ic.DAO, md.ID, cs))
		method, ok := md.GetMethod("isContract", 1)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.NewByteArray(cs.Hash.BytesBE())}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return ns / nopNs
}

// --- Benchmark contract setup ---

func newManifest(t testing.TB, p manifestParams, hash util.Uint160) *manifest.Manifest {
	m := manifest.NewManifest(strings.Repeat("m", max(p.namelen, 1)))
	m.ABI.Methods = make([]manifest.Method, max(p.methodcount, 1))
	for i := range m.ABI.Methods {
		m.ABI.Methods[i] = manifest.Method{
			Name:       fmt.Sprintf("m%04d", i),
			Parameters: []manifest.Parameter{},
			ReturnType: smartcontract.VoidType,
		}
	}
	m.ABI.Methods[0].Parameters = make([]manifest.Parameter, p.paramcount)
	for i := range m.ABI.Methods[0].Parameters {
		m.ABI.Methods[0].Parameters[i] = manifest.NewParameter(fmt.Sprintf("p%04d", i), smartcontract.AnyType)
	}
	m.ABI.Events = make([]manifest.Event, p.eventcount)
	for i := range m.ABI.Events {
		m.ABI.Events[i] = manifest.Event{Name: fmt.Sprintf("e%04d", i), Parameters: []manifest.Parameter{}}
	}
	m.Groups = make([]manifest.Group, p.groupcount)
	for i := range m.Groups {
		var privateKey [32]byte
		binary.BigEndian.PutUint32(privateKey[28:], uint32(i+1))
		key, err := keys.NewPrivateKeyFromBytes(privateKey[:])
		require.NoError(t, err)
		m.Groups[i] = manifest.Group{PublicKey: key.PublicKey(), Signature: key.Sign(hash.BytesBE())}
	}
	m.Permissions = make([]manifest.Permission, p.permissioncount)
	for i := range m.Permissions {
		var hash util.Uint160
		binary.LittleEndian.PutUint32(hash[:], uint32(i+1))
		permission := manifest.NewPermission(manifest.PermissionHash, hash)
		permission.Methods.Restrict()
		if p.methodnamelen > 0 {
			permission.Methods.Add(strings.Repeat("m", p.methodnamelen))
		}
		m.Permissions[i] = *permission
	}
	m.SupportedStandards = make([]string, p.standardcount)
	for i := range m.SupportedStandards {
		m.SupportedStandards[i] = fmt.Sprintf("s%04d", i)
	}
	m.Trusts.Value = make([]manifest.PermissionDesc, p.trustcount)
	for i := range m.Trusts.Value {
		var hash util.Uint160
		binary.LittleEndian.PutUint32(hash[:], uint32(i+1))
		m.Trusts.Value[i] = manifest.PermissionDesc{Type: manifest.PermissionHash, Value: hash}
	}
	return m
}

func newContract(t testing.TB, p contractParams) *state.Contract {
	nf, err := nef.NewFile([]byte{byte(opcode.RET)})
	require.NoError(t, err)
	deploymentChecksum := nf.Checksum
	nf.Script = bytes.Repeat([]byte{byte(opcode.RET)}, max(p.scriptlen, 1))
	nf.Tokens = make([]nef.MethodToken, p.tokencount)
	for i := range nf.Tokens {
		var hash util.Uint160
		binary.LittleEndian.PutUint32(hash[:], uint32(i+1))
		nf.Tokens[i] = nef.MethodToken{Hash: hash, Method: strings.Repeat("m", 32), CallFlag: callflag.All}
	}
	nf.Checksum = nf.CalculateChecksum()
	name := strings.Repeat("m", max(p.namelen, 1))
	hash := state.CreateContractHash(util.Uint160{1}, deploymentChecksum, name)
	return &state.Contract{
		ContractBase: state.ContractBase{
			ID:       1,
			Hash:     hash,
			NEF:      *nf,
			Manifest: *newManifest(t, p.manifestParams, hash),
		},
		UpdateCounter: 1,
	}
}

func validateContract(cs *state.Contract) error {
	rawManifest, err := json.Marshal(&cs.Manifest)
	if err != nil {
		return err
	}
	if len(rawManifest) > manifest.MaxManifestSize {
		return fmt.Errorf("manifest size %d exceeds %d", len(rawManifest), manifest.MaxManifestSize)
	}
	result, err := cs.ToStackItem()
	if err != nil {
		return err
	}
	if _, err = stackitem.SerializeLimited(result, vm.MaxStackSize); err != nil {
		return err
	}
	if err = cs.Manifest.IsValid(cs.Hash, true); err != nil {
		return err
	}
	nefBytes, err := cs.NEF.Bytes()
	if err != nil {
		return err
	}
	_, err = nef.FileFromBytes(nefBytes)
	return err
}

func getMaxMethodNameLen(t testing.TB) int {
	return sort.Search(manifest.MaxManifestSize, func(n int) bool {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{permissioncount: 1, methodnamelen: n + 1},
		})
		return validateContract(cs) != nil
	})
}

func getMaxTokenCount(t testing.TB) int {
	return sort.Search(stackitem.MaxSize, func(n int) bool {
		cs := newContract(t, contractParams{
			nefParams: nefParams{tokencount: n + 1},
		})
		return validateContract(cs) != nil
	})
}

func getMaxScriptLength(t testing.TB, p contractParams) int {
	return sort.Search(stackitem.MaxSize, func(n int) bool {
		p.scriptlen = n + 1
		cs := newContract(t, p)
		return validateContract(cs) != nil
	})
}

func getMaxNameLen(t testing.TB) int {
	return sort.Search(manifest.MaxManifestSize, func(n int) bool {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{namelen: n + 1},
		})
		return validateContract(cs) != nil
	})
}

func getMaxGroupCount(t testing.TB) int {
	return sort.Search(vm.MaxStackSize, func(n int) bool {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{groupcount: n + 1},
		})
		return validateContract(cs) != nil
	})
}

func getMaxPermissionCount(t testing.TB) int {
	return sort.Search(vm.MaxStackSize, func(n int) bool {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{permissioncount: n + 1},
		})
		return validateContract(cs) != nil
	})
}

func getMaxStandardCount(t testing.TB) int {
	return sort.Search(vm.MaxStackSize, func(n int) bool {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{standardcount: n + 1},
		})
		return validateContract(cs) != nil
	})
}

func getMaxTrustCount(t testing.TB) int {
	return sort.Search(vm.MaxStackSize, func(n int) bool {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{trustcount: n + 1},
		})
		return validateContract(cs) != nil
	})
}

func getMaxMethodCount(t testing.TB) int {
	return sort.Search(vm.MaxStackSize, func(n int) bool {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{methodcount: n + 1},
		})
		return validateContract(cs) != nil
	})
}

func getMaxEventCount(t testing.TB) int {
	return sort.Search(vm.MaxStackSize, func(n int) bool {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{eventcount: n + 1},
		})
		return validateContract(cs) != nil
	})
}

func getMaxParamCount(t testing.TB) int {
	return sort.Search(vm.MaxStackSize, func(n int) bool {
		cs := newContract(t, contractParams{
			manifestParams: manifestParams{paramcount: n + 1},
		})
		return validateContract(cs) != nil
	})
}
