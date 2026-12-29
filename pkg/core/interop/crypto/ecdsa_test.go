package crypto

import (
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/nspcc-dev/neo-go/internal/fakechain"
	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/config/netmode"
	"github.com/nspcc-dev/neo-go/pkg/core/block"
	"github.com/nspcc-dev/neo-go/pkg/core/dao"
	"github.com/nspcc-dev/neo-go/pkg/core/fee"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/core/interop/interopnames"
	"github.com/nspcc-dev/neo-go/pkg/core/native"
	"github.com/nspcc-dev/neo-go/pkg/core/storage"
	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
	"github.com/nspcc-dev/neo-go/pkg/crypto/hash"
	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
	"github.com/nspcc-dev/neo-go/pkg/io"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/callflag"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/trigger"
	"github.com/nspcc-dev/neo-go/pkg/util"
	"github.com/nspcc-dev/neo-go/pkg/vm"
	"github.com/nspcc-dev/neo-go/pkg/vm/emit"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func initCHECKMULTISIG(msgHash util.Uint256, n int) ([]stackitem.Item, []stackitem.Item, map[string]*keys.PublicKey, error) {
	var err error

	keyMap := make(map[string]*keys.PublicKey)
	pkeys := make([]*keys.PrivateKey, n)
	pubs := make([]stackitem.Item, n)
	for i := range pubs {
		pkeys[i], err = keys.NewPrivateKey()
		if err != nil {
			return nil, nil, nil, err
		}

		pk := pkeys[i].PublicKey()
		data := pk.Bytes()
		pubs[i] = stackitem.NewByteArray(data)
		keyMap[string(data)] = pk
	}

	sigs := make([]stackitem.Item, n)
	for i := range sigs {
		sig := pkeys[i].SignHash(msgHash)
		sigs[i] = stackitem.NewByteArray(sig)
	}

	return pubs, sigs, keyMap, nil
}

func subSlice(arr []stackitem.Item, indices []int) []stackitem.Item {
	if indices == nil {
		return arr
	}

	result := make([]stackitem.Item, len(indices))
	for i, j := range indices {
		result[i] = arr[j]
	}

	return result
}

func initCheckMultisigVMNoArgs(container *transaction.Transaction, cfg func(*config.Blockchain)) *vm.VM {
	buf := make([]byte, 5)
	buf[0] = byte(opcode.SYSCALL)
	binary.LittleEndian.PutUint32(buf[1:], neoCryptoCheckMultisigID)

	ic := interop.NewContext(
		trigger.Verification,
		fakechain.NewFakeChainWithCustomCfg(cfg),
		dao.NewSimple(storage.NewMemoryStore(), false),
		interop.DefaultBaseExecFee*vm.ExecFeeFactorMultiplier, native.DefaultStoragePrice*vm.ExecFeeFactorMultiplier, nil, nil, nil, nil, nil, nil, nil,
		container,
		nil)
	ic.Container = container
	ic.Functions = Interops
	v := ic.SpawnVM()
	v.LoadScript(buf)
	return v
}

func initCHECKMULTISIGVM(t *testing.T, n int, ik, is []int, cfg func(*config.Blockchain)) *vm.VM {
	tx := transaction.New([]byte("NEO - An Open Network For Smart Economy"), 10)
	tx.Signers = []transaction.Signer{{Account: util.Uint160{1, 2, 3}}}
	tx.Scripts = []transaction.Witness{{}}

	v := initCheckMultisigVMNoArgs(tx, cfg)

	pubs, sigs, _, err := initCHECKMULTISIG(hash.NetSha256(uint32(netmode.UnitTestNet), tx), n)
	require.NoError(t, err)

	pubs = subSlice(pubs, ik)
	sigs = subSlice(sigs, is)

	v.Estack().PushVal(sigs)
	v.Estack().PushVal(pubs)

	return v
}

func iaraCfg(isIara bool) func(*config.Blockchain) {
	if !isIara {
		return nil
	}
	return func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{config.HFIara.String(): 0}
	}
}

func testCHECKMULTISIGGood(t *testing.T, n int, is []int, cfg func(*config.Blockchain)) {
	v := initCHECKMULTISIGVM(t, n, nil, is, cfg)

	require.NoError(t, v.Run())
	assert.Equal(t, 1, v.Estack().Len())
	assert.True(t, v.Estack().Pop().Bool())
}

func TestECDSASecp256r1CheckMultisigGood(t *testing.T) {
	t.Run("pre-Iara", func(t *testing.T) { testCurveCHECKMULTISIGGood(t, false) })
	t.Run("post-Iara", func(t *testing.T) { testCurveCHECKMULTISIGGood(t, true) })
}

func testCurveCHECKMULTISIGGood(t *testing.T, isIara bool) {
	cfg := iaraCfg(isIara)
	t.Run("3_1", func(t *testing.T) { testCHECKMULTISIGGood(t, 3, []int{1}, cfg) })
	t.Run("2_2", func(t *testing.T) { testCHECKMULTISIGGood(t, 2, []int{0, 1}, cfg) })
	t.Run("3_3", func(t *testing.T) { testCHECKMULTISIGGood(t, 3, []int{0, 1, 2}, cfg) })
	t.Run("3_2", func(t *testing.T) { testCHECKMULTISIGGood(t, 3, []int{0, 2}, cfg) })
	t.Run("4_2", func(t *testing.T) { testCHECKMULTISIGGood(t, 4, []int{0, 2}, cfg) })
	t.Run("10_7", func(t *testing.T) { testCHECKMULTISIGGood(t, 10, []int{2, 3, 4, 5, 6, 8, 9}, cfg) })
	t.Run("12_9", func(t *testing.T) { testCHECKMULTISIGGood(t, 12, []int{0, 1, 4, 5, 6, 7, 8, 9}, cfg) })
}

func testCHECKMULTISIGBad(t *testing.T, isErr bool, n int, ik, is []int, cfg func(*config.Blockchain)) {
	v := initCHECKMULTISIGVM(t, n, ik, is, cfg)

	if isErr {
		require.Error(t, v.Run())
		return
	}
	require.NoError(t, v.Run())
	assert.Equal(t, 1, v.Estack().Len())
	assert.False(t, v.Estack().Pop().Bool())
}

func TestECDSASecp256r1CheckMultisigBad(t *testing.T) {
	t.Run("pre-Iara", func(t *testing.T) { testCurveCHECKMULTISIGBad(t, false) })
	t.Run("post-Iara", func(t *testing.T) { testCurveCHECKMULTISIGBad(t, true) })
}

func testCurveCHECKMULTISIGBad(t *testing.T, isIara bool) {
	cfg := iaraCfg(isIara)
	t.Run("1_1 wrong signature", func(t *testing.T) { testCHECKMULTISIGBad(t, false, 2, []int{0}, []int{1}, cfg) })
	t.Run("3_2 wrong order", func(t *testing.T) { testCHECKMULTISIGBad(t, false, 3, []int{0, 2}, []int{2, 0}, cfg) })
	t.Run("3_2 duplicate sig", func(t *testing.T) { testCHECKMULTISIGBad(t, false, 3, nil, []int{0, 0}, cfg) })
	t.Run("1_2 too many signatures", func(t *testing.T) { testCHECKMULTISIGBad(t, true, 2, []int{0}, []int{0, 1}, cfg) })
	t.Run("too many signatures fee before Huyao", func(t *testing.T) {
		bw := io.NewBufBinWriter()
		emit.Bytes(bw.BinWriter, []byte{})
		emit.Bytes(bw.BinWriter, []byte{})
		emit.Int(bw.BinWriter, 2)
		emit.Bytes(bw.BinWriter, []byte{})
		emit.Int(bw.BinWriter, 1)
		syscallOffset := bw.Len()
		emit.Syscall(bw.BinWriter, interopnames.SystemCryptoCheckMultisig)
		require.NoError(t, bw.Err)
		script := bw.Bytes()

		v := initCheckMultisigVMNoArgs(transaction.New(script, 0), cfg)
		v.LoadWithFlags(script, callflag.NoneFlag)
		for v.Context().NextIP() < syscallOffset {
			require.NoError(t, v.Step())
		}
		gasBefore := v.GasConsumed()

		require.ErrorContains(t, v.Run(), "more signatures than there are keys")
		require.True(t, v.HasFailed())
		// Invalid signature counts are rejected before charging for verification.
		require.Zero(t, v.GasConsumed()-gasBefore)
	})
	t.Run("gas limit exceeded", func(t *testing.T) {
		v := initCHECKMULTISIGVM(t, 1, []int{0}, []int{0}, cfg)
		v.SetGasLimit(fee.ECDSAVerifyPreHuyao - 1)
		require.Error(t, v.Run())
	})

	tx := transaction.New([]byte("NEO - An Open Network For Smart Economy"), 10)
	tx.Signers = []transaction.Signer{{Account: util.Uint160{1, 2, 3}}}
	tx.Scripts = []transaction.Witness{{}}
	pubs, sigs, _, err := initCHECKMULTISIG(hash.NetSha256(uint32(netmode.UnitTestNet), tx), 2)
	require.NoError(t, err)
	arr := stackitem.NewArray([]stackitem.Item{stackitem.NewArray(nil)})

	t.Run("invalid public keys", func(t *testing.T) {
		v := initCheckMultisigVMNoArgs(tx, cfg)
		v.Estack().PushVal(sigs[:1])
		v.Estack().PushVal(arr)
		require.Error(t, v.Run())
	})
	t.Run("invalid signatures", func(t *testing.T) {
		v := initCheckMultisigVMNoArgs(tx, cfg)
		v.Estack().PushVal(arr)
		v.Estack().PushVal(pubs[:1])
		require.Error(t, v.Run())
	})

	pk1, pk2 := pubs[0], pubs[1]
	sig1, sig2 := sigs[0], sigs[1]
	zeroSig := stackitem.NewByteArray(make([]byte, keys.SignatureLen))
	invalidKey := stackitem.NewByteArray([]byte{0xff, 0x00, 0x11})
	offCurve := make([]byte, 65)
	offCurve[0] = 0x04
	offCurveKey := stackitem.NewByteArray(offCurve)
	infinityKey := stackitem.NewByteArray([]byte{0x00})

	run := func(t *testing.T, pkeys, signatures []stackitem.Item, gasLimit int64) (*vm.VM, error) {
		t.Helper()
		v := initCheckMultisigVMNoArgs(tx, cfg)
		v.SetGasLimit(gasLimit)
		v.Estack().PushVal(signatures)
		v.Estack().PushVal(pkeys)
		return v, v.Run()
	}

	checkInvalidKey := func(t *testing.T, pkeys, signatures []stackitem.Item, errSubstr string, faultPreIara bool) {
		t.Helper()
		v, err := run(t, pkeys, signatures, -1)
		if isIara {
			require.ErrorContains(t, err, errSubstr)
			return
		}
		if faultPreIara {
			require.Error(t, err)
			return
		}
		require.NoError(t, err)
		require.Equal(t, 1, v.Estack().Len())
		require.True(t, v.Estack().Pop().Bool())
	}

	t.Run("1-sig trailing invalid key", func(t *testing.T) {
		checkInvalidKey(t, []stackitem.Item{pk1, pk2, invalidKey}, []stackitem.Item{sig1}, "wrong public key #2", false)
	})
	t.Run("2-sig middle invalid key", func(t *testing.T) {
		checkInvalidKey(t, []stackitem.Item{pk1, invalidKey, pk2}, []stackitem.Item{sig1, sig2}, "wrong public key #1", false)
	})
	t.Run("2-sig trailing invalid key", func(t *testing.T) {
		checkInvalidKey(t, []stackitem.Item{pk1, pk2, invalidKey}, []stackitem.Item{sig1, sig2}, "wrong public key #2", true)
	})
	t.Run("2-sig zero sigs trailing invalid key", func(t *testing.T) {
		checkInvalidKey(t, []stackitem.Item{pk1, pk2, invalidKey}, []stackitem.Item{zeroSig, zeroSig}, "wrong public key #2", true)
	})
	t.Run("off-curve uncompressed key", func(t *testing.T) {
		checkInvalidKey(t, []stackitem.Item{pk1, offCurveKey, pk2}, []stackitem.Item{sig1, sig2}, "wrong public key #1", false)
	})
	t.Run("infinity key", func(t *testing.T) {
		checkInvalidKey(t, []stackitem.Item{pk1, infinityKey, pk2}, []stackitem.Item{sig1, sig2}, "wrong public key #1", false)
	})
	t.Run("insufficient gas before key decoding", func(t *testing.T) {
		_, err := run(t, []stackitem.Item{invalidKey}, []stackitem.Item{sig1}, fee.ECDSAVerifyPreHuyao-1)
		require.ErrorContains(t, err, vm.ErrGASLimitExceeded.Error())
	})
}

func TestCheckSig(t *testing.T) {
	priv, err := keys.NewPrivateKey()
	require.NoError(t, err)

	verifyFunc := ECDSASecp256r1CheckSig
	d := dao.NewSimple(storage.NewMemoryStore(), false)
	ic := &interop.Context{Network: uint32(netmode.UnitTestNet), DAO: d, Block: &block.Block{Header: block.Header{Index: 0}}}
	runCase := func(t *testing.T, isErr bool, result any, args ...any) {
		ic.SpawnVM()
		for i := range args {
			ic.VM.Estack().PushVal(args[i])
		}

		var err error
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("panic: %v", r)
				}
			}()
			err = verifyFunc(ic)
		}()

		if isErr {
			require.Error(t, err)
			return
		}
		require.NoError(t, err)
		require.Equal(t, 1, ic.VM.Estack().Len())
		require.Equal(t, result, ic.VM.Estack().Pop().Value().(bool))
	}

	tx := transaction.New([]byte{0, 1, 2}, 1)
	ic.Container = tx

	t.Run("success", func(t *testing.T) {
		sign := priv.SignHashable(uint32(netmode.UnitTestNet), tx)
		runCase(t, false, true, sign, priv.PublicKey().Bytes())
	})

	t.Run("missing argument", func(t *testing.T) {
		runCase(t, true, false)
		sign := priv.SignHashable(uint32(netmode.UnitTestNet), tx)
		runCase(t, true, false, sign)
	})

	t.Run("invalid signature", func(t *testing.T) {
		sign := priv.SignHashable(uint32(netmode.UnitTestNet), tx)
		sign[0] = ^sign[0]
		runCase(t, false, false, sign, priv.PublicKey().Bytes())
	})

	t.Run("invalid public key", func(t *testing.T) {
		sign := priv.SignHashable(uint32(netmode.UnitTestNet), tx)
		pub := priv.PublicKey().Bytes()
		pub[0] = 0xFF // invalid prefix
		runCase(t, true, false, sign, pub)
	})
}
