package interop_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/compiler"
	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core/interop/interopnames"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativehashes"
	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
	"github.com/nspcc-dev/neo-go/pkg/crypto/hash"
	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
	"github.com/nspcc-dev/neo-go/pkg/io"
	"github.com/nspcc-dev/neo-go/pkg/neotest"
	"github.com/nspcc-dev/neo-go/pkg/neotest/chain"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/manifest"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/trigger"
	"github.com/nspcc-dev/neo-go/pkg/vm"
	"github.com/nspcc-dev/neo-go/pkg/vm/emit"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
)

func TestContext_LoadToken(t *testing.T) {
	bc, acc := chain.NewSingle(t)
	e := neotest.NewExecutor(t, bc, acc, acc)
	m := e.CommitteeInvoker(nativehashes.ContractManagement)

	check := func(t *testing.T, callStr string, errText string) {
		src := `package contract
		import (
			"github.com/nspcc-dev/neo-go/pkg/interop/contract"
			"github.com/nspcc-dev/neo-go/pkg/interop/neogointernal"
		)
		const hash = "%s" 

		func CallMyMethod() {
			` + callStr + `
		}`
		var hStr strings.Builder
		for _, b := range nativehashes.StdLib.BytesBE() {
			fmt.Fprintf(&hStr, "\\x%02x", b)
		}
		ctr := neotest.CompileSource(t, e.Validator.ScriptHash(), strings.NewReader(fmt.Sprintf(src, hStr.String())), &compiler.Options{
			Name: "CALLT contract",
			Permissions: []manifest.Permission{
				{
					Contract: manifest.PermissionDesc{
						Value: nativehashes.StdLib,
					},
				},
			},
		})
		m.DeployContract(t, ctr, nil)

		ctr1Invoker := e.NewInvoker(ctr.Hash, e.Committee)
		ctr1Invoker.InvokeFail(t, errText, "callMyMethod")
	}

	// CALLT contains some unknown method of another contract.
	t.Run("missing method", func(t *testing.T) {
		check(t, `neogointernal.CallWithTokenNoRet(hash, "myMethod", int(contract.All), "arg1", "arg2")`,
			"at instruction 13 (CALLT): token method not found: myMethod/2")
	})

	// CALLT return value doesn't match the actual method's return value
	t.Run("invalid return value", func(t *testing.T) {
		check(t, `neogointernal.CallWithTokenNoRet(hash, "hexDecode", int(contract.All), "0x01")`,
			"at instruction 6 (CALLT): token hexDecode/1 return value (false) doesn't match the actual method return value")
	})
}

func TestContext_IsHardforkActivation(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFAspidochelone.String():     0,
			config.HFBasilisk.String():          0,
			config.HFCockatrice.String():        1,
			config.HFDomovoi.String():           1,
			config.HFEchidna.String():           1,
			config.HFFaun.String():              1,
			config.HFGorgon.String():            1,
			config.HFLastConfigManaged.String(): 2,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)
	p := e.CommitteeInvoker(nativehashes.PolicyContract)

	// Ensure IsHardforkActivation properly handles both config-managed and Policy-managed hardforks at genesis...
	ic, err := bc.GetTestVM(trigger.Application, nil, e.TopBlock(t))
	require.NoError(t, err)
	require.True(t, ic.IsHardforkActivation(config.HFAspidochelone))
	require.True(t, ic.IsHardforkActivation(config.HFBasilisk))
	require.False(t, ic.IsHardforkActivation(config.HFCockatrice))
	require.False(t, ic.IsHardforkActivation(config.HFLastConfigManaged))
	require.False(t, ic.IsHardforkActivation(config.HFIara))

	// ...at some side block when HFLastConfigManaged is not active...
	e.AddNewBlock(t)
	ic, err = bc.GetTestVM(trigger.Application, nil, e.TopBlock(t))
	require.NoError(t, err)
	require.False(t, ic.IsHardforkActivation(config.HFAspidochelone))
	require.False(t, ic.IsHardforkActivation(config.HFBasilisk))
	require.True(t, ic.IsHardforkActivation(config.HFCockatrice))
	require.False(t, ic.IsHardforkActivation(config.HFLastConfigManaged))
	require.False(t, ic.IsHardforkActivation(config.HFIara))

	// ... and when HFLastConfigManaged is active.
	e.AddNewBlock(t)
	ic, err = bc.GetTestVM(trigger.Application, nil, e.TopBlock(t))
	require.NoError(t, err)
	require.False(t, ic.IsHardforkActivation(config.HFAspidochelone))
	require.False(t, ic.IsHardforkActivation(config.HFBasilisk))
	require.False(t, ic.IsHardforkActivation(config.HFCockatrice))
	require.True(t, ic.IsHardforkActivation(config.HFLastConfigManaged))
	require.False(t, ic.IsHardforkActivation(config.HFIara))

	// Schedule Policy-managed forks and check their activation as far.
	p.Invoke(t, stackitem.Null{}, "activateHardfork", config.HFIara.String(), 1)
	p.Invoke(t, stackitem.Null{}, "activateHardfork", config.HFJackalope.String(), 1)
	ic, err = bc.GetTestVM(trigger.Application, nil, e.TopBlock(t))
	require.NoError(t, err)
	require.False(t, ic.IsHardforkActivation(config.HFAspidochelone))
	require.False(t, ic.IsHardforkActivation(config.HFLastConfigManaged))
	require.True(t, ic.IsHardforkActivation(config.HFIara))
	require.False(t, ic.IsHardforkActivation(config.HFJackalope))
}

func TestContext_InvocationStackLimit(t *testing.T) {
	bc, acc := chain.NewSingle(t)
	e := neotest.NewExecutor(t, bc, acc, acc)
	p := e.CommitteeInvoker(nativehashes.PolicyContract)

	callNTimes := func(n uint16) []byte {
		return []byte{
			byte(opcode.PUSHINT16), byte(n), byte(n >> 8),
			byte(opcode.INITSSLOT), 1,
			byte(opcode.STSFLD0), byte(opcode.LDSFLD0),
			byte(opcode.JMPIF), 0x03, byte(opcode.RET),
			byte(opcode.LDSFLD0), byte(opcode.DEC),
			byte(opcode.CALL), 0xF9,
		}
	}

	require.False(t, bc.IsHardforkEnabled(new(config.HFIara), bc.BlockHeight()+1))
	e.InvokeScriptCheckHALT(t, callNTimes(vm.MaxInvocationStackSizeBeforeIara-1), []neotest.Signer{e.Validator})
	e.InvokeScriptCheckFAULT(t, callNTimes(vm.MaxInvocationStackSizeBeforeIara), []neotest.Signer{e.Validator},
		fmt.Sprintf("invocation stack is too big: %d", vm.MaxInvocationStackSizeBeforeIara))

	p.Invoke(t, stackitem.Null{}, "activateHardfork", config.HFIara.String(), 1)
	require.True(t, bc.IsHardforkEnabled(new(config.HFIara), bc.BlockHeight()+1))
	e.InvokeScriptCheckHALT(t, callNTimes(vm.MaxInvocationStackSize-1), []neotest.Signer{e.Validator})
	e.InvokeScriptCheckFAULT(t, callNTimes(vm.MaxInvocationStackSize), []neotest.Signer{e.Validator},
		fmt.Sprintf("invocation stack is too big: %d", vm.MaxInvocationStackSize))
}

func TestContext_CheckMultisig(t *testing.T) {
	bc, acc := chain.NewSingle(t)
	e := neotest.NewExecutor(t, bc, acc, acc)
	p := e.CommitteeInvoker(nativehashes.PolicyContract)

	priv, err := keys.NewPrivateKey()
	require.NoError(t, err)
	invalidKey := []byte{0xff, 0x00, 0x11}

	vw := io.NewBufBinWriter()
	emit.Int(vw.BinWriter, 1)
	emit.Bytes(vw.BinWriter, invalidKey)
	emit.Bytes(vw.BinWriter, priv.PublicKey().Bytes())
	emit.Int(vw.BinWriter, 2)
	emit.Syscall(vw.BinWriter, interopnames.SystemCryptoCheckMultisig)
	require.NoError(t, vw.Err)
	verifScript := vw.Bytes()
	scriptHash := hash.Hash160(verifScript)

	tx := transaction.New([]byte{byte(opcode.RET)}, 0)
	tx.Signers = []transaction.Signer{{Account: scriptHash}}
	iw := io.NewBufBinWriter()
	emit.Bytes(iw.BinWriter, priv.SignHashable(uint32(bc.GetConfig().Magic), tx))
	require.NoError(t, iw.Err)
	witness := &transaction.Witness{
		InvocationScript:   iw.Bytes(),
		VerificationScript: verifScript,
	}

	require.False(t, bc.IsHardforkEnabled(new(config.HFIara), bc.BlockHeight()+1))
	_, err = bc.VerifyWitness(scriptHash, tx, witness, 100_000_000)
	require.NoError(t, err)

	p.Invoke(t, stackitem.Null{}, "activateHardfork", config.HFIara.String(), 1)
	require.True(t, bc.IsHardforkEnabled(new(config.HFIara), bc.BlockHeight()+1))
	_, err = bc.VerifyWitness(scriptHash, tx, witness, 100_000_000)
	require.ErrorContains(t, err, "wrong public key #1")
}
