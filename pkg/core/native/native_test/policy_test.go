package native_test

import (
	"bytes"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nspcc-dev/neo-go/pkg/compiler"
	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/core/interop/interopnames"
	"github.com/nspcc-dev/neo-go/pkg/core/native"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativehashes"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	"github.com/nspcc-dev/neo-go/pkg/core/state"
	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
	"github.com/nspcc-dev/neo-go/pkg/io"
	"github.com/nspcc-dev/neo-go/pkg/neotest"
	"github.com/nspcc-dev/neo-go/pkg/neotest/chain"
	"github.com/nspcc-dev/neo-go/pkg/neotest/store"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/callflag"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/manifest"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/trigger"
	"github.com/nspcc-dev/neo-go/pkg/util"
	"github.com/nspcc-dev/neo-go/pkg/vm"
	"github.com/nspcc-dev/neo-go/pkg/vm/emit"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
)

func newPolicyClient(t *testing.T) *neotest.ContractInvoker {
	return newNativeClient(t, nativenames.Policy)
}

func TestPolicy_FeePerByte(t *testing.T) {
	testGetSet(t, newPolicyClient(t), "FeePerByte", 1000, 0, 100_000_000)
}

func TestPolicy_FeePerByteCache(t *testing.T) {
	testGetSetCache(t, newPolicyClient(t), "FeePerByte", 1000)
}

func TestPolicy_ExecFeeFactor(t *testing.T) {
	testGetSet(t, newPolicyClient(t), "ExecFeeFactor", interop.DefaultBaseExecFee, 1, 1000*vm.ExecFeeFactorMultiplier)
}

func TestPolicy_ExecFeeFactorCache(t *testing.T) {
	testGetSetCache(t, newPolicyClient(t), "ExecFeeFactor", interop.DefaultBaseExecFee)
}

func TestPolicy_StoragePrice(t *testing.T) {
	testGetSet(t, newPolicyClient(t), "StoragePrice", native.DefaultStoragePrice, 1, 10000000)
}

func TestPolicy_StoragePriceCache(t *testing.T) {
	testGetSetCache(t, newPolicyClient(t), "StoragePrice", native.DefaultStoragePrice)
}

func TestPolicy_TemporaryStorageMaxTTL(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFHuyao.String(): 0,
		}
	})
	testGetSetCache(t, c, "TemporaryStorageMaxTTL", int64(365*24*time.Hour/time.Millisecond))
}

func TestPolicy_MaxVUBIncrement(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFEchidna.String(): 3,
		}
	})
	committeeInvoker := c.WithSigners(c.Committee)
	name := "MaxValidUntilBlockIncrement"

	t.Run("set, before Echidna", func(t *testing.T) {
		committeeInvoker.InvokeFail(t, "method not found: setMaxValidUntilBlockIncrement/1", "set"+name, 123)
	})
	t.Run("get, before Echidna", func(t *testing.T) {
		committeeInvoker.InvokeFail(t, "method not found: getMaxValidUntilBlockIncrement/0", "get"+name)
	})

	c.AddNewBlock(t) // enable Echidna.
	testGetSet(t, c, name, int64(c.Chain.GetConfig().Genesis.MaxValidUntilBlockIncrement), 1, 86400)

	t.Run("set, higher than MaxTraceableBlocks", func(t *testing.T) {
		mtb := committeeInvoker.Chain.GetMaxTraceableBlocks()
		committeeInvoker.InvokeFail(t, fmt.Sprintf("MaxValidUntilBlockIncrement should be less than MaxTraceableBlocks %d", mtb), "set"+name, mtb+1)
	})
}

func TestPolicy_MaxVUBIncrementCache(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFEchidna.String(): 1,
		}
	})
	c.AddNewBlock(t) // enable Echidna.
	testGetSetCache(t, c, "MaxValidUntilBlockIncrement", int64(c.Chain.GetConfig().Genesis.MaxValidUntilBlockIncrement))
}

func TestPolicy_MillisecondsPerBlock(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFEchidna.String(): 3,
		}
	})
	committeeInvoker := c.WithSigners(c.Committee)
	name := "MillisecondsPerBlock"

	t.Run("set, before Echidna", func(t *testing.T) {
		committeeInvoker.InvokeFail(t, "method not found: setMillisecondsPerBlock/1", "set"+name, 123)
	})
	t.Run("get, before Echidna", func(t *testing.T) {
		committeeInvoker.InvokeFail(t, "method not found: getMillisecondsPerBlock/0", "get"+name)
	})

	c.AddNewBlock(t) // enable Echidna.
	testGetSet(t, c, name, c.Chain.GetConfig().Genesis.TimePerBlock.Milliseconds(), 1, 30_000)
}

// TestPolicy_InitializeAtEchidna ensures that native Policy storage/cache initialization is
// performed properly at Echidna fork.
func TestPolicy_InitializeAtEchidna(t *testing.T) {
	check := func(t *testing.T, f func(cfg *config.Blockchain)) {
		c := newCustomNativeClient(t, nativenames.Policy, f)
		committeeInvoker := c.WithSigners(c.Committee)
		defaultTimePerBlock := uint32(c.Chain.GetConfig().TimePerBlock.Milliseconds())
		genesisTimePerBlock := uint32(c.Chain.GetConfig().Genesis.TimePerBlock.Milliseconds())

		echidnaH := int(c.Chain.GetConfig().Hardforks[config.HFEchidna.String()])
		// Pre-Echidna blocks.
		for range int(echidnaH) - 1 {
			require.Equal(t, defaultTimePerBlock, c.Chain.GetMillisecondsPerBlock())
			committeeInvoker.InvokeFail(t, "method not found: getMillisecondsPerBlock/0", "getMillisecondsPerBlock")
			require.Equal(t, defaultTimePerBlock, c.Chain.GetMillisecondsPerBlock())
		}

		// Echidna block.
		if echidnaH > 0 {
			require.Equal(t, defaultTimePerBlock, c.Chain.GetMillisecondsPerBlock())
			committeeInvoker.InvokeWithFee(t, genesisTimePerBlock, 1_0000_0000, "getMillisecondsPerBlock") // use custom fee because test invocation will fail since Echidna is not yet enabled.
			require.Equal(t, genesisTimePerBlock, c.Chain.GetMillisecondsPerBlock())
		}

		// A couple of Post-Echidna blocks.
		for range 2 {
			// Negative echidnaH corresponds to disabled Echidna.
			expected := defaultTimePerBlock
			if echidnaH >= 0 {
				expected = genesisTimePerBlock
			}
			require.Equal(t, expected, c.Chain.GetMillisecondsPerBlock())
			if echidnaH >= 0 {
				committeeInvoker.Invoke(t, expected, "getMillisecondsPerBlock")
			} else {
				committeeInvoker.InvokeFail(t, "method not found: getMillisecondsPerBlock/0", "getMillisecondsPerBlock")
			}
			require.Equal(t, expected, c.Chain.GetMillisecondsPerBlock())
		}
	}
	t.Run("empty hardforks section", func(t *testing.T) {
		check(t, func(cfg *config.Blockchain) {
			cfg.Hardforks = nil
			cfg.Genesis.TimePerBlock = 123 * time.Millisecond
		})
	})
	t.Run("all hardforks explicitly enabled from genesis", func(t *testing.T) {
		check(t, func(cfg *config.Blockchain) {
			cfg.Hardforks = map[string]uint32{
				config.HFAspidochelone.String(): 0,
				config.HFBasilisk.String():      0,
				config.HFCockatrice.String():    0,
				config.HFDomovoi.String():       0,
				config.HFEchidna.String():       0,
			}
			cfg.Genesis.TimePerBlock = 123 * time.Millisecond
		})
	})
	t.Run("Echidna enabled from 2", func(t *testing.T) {
		check(t, func(cfg *config.Blockchain) {
			cfg.Hardforks = map[string]uint32{
				config.HFAspidochelone.String(): 0,
				config.HFBasilisk.String():      0,
				config.HFCockatrice.String():    0,
				config.HFDomovoi.String():       0,
				config.HFEchidna.String():       2,
			}
			cfg.Genesis.TimePerBlock = 123 * time.Millisecond
		})
	})
	t.Run("Domovoi and Echidna enabled from 2", func(t *testing.T) {
		check(t, func(cfg *config.Blockchain) {
			cfg.Hardforks = map[string]uint32{
				config.HFAspidochelone.String(): 0,
				config.HFBasilisk.String():      0,
				config.HFCockatrice.String():    0,
				config.HFDomovoi.String():       2,
				config.HFEchidna.String():       2,
			}
			cfg.Genesis.TimePerBlock = 123 * time.Millisecond
		})
	})
	t.Run("Echidna enabled from 4", func(t *testing.T) {
		check(t, func(cfg *config.Blockchain) {
			cfg.Hardforks = map[string]uint32{
				config.HFAspidochelone.String(): 0,
				config.HFBasilisk.String():      0,
				config.HFCockatrice.String():    0,
				config.HFDomovoi.String():       2,
				config.HFEchidna.String():       4,
			}
			cfg.Genesis.TimePerBlock = 123 * time.Millisecond
		})
	})
}

func TestPolicy_MillisecondsPerBlockCache(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFEchidna.String(): 1,
		}
	})
	c.AddNewBlock(t) // enable Echidna.
	testGetSetCache(t, c, "MillisecondsPerBlock", c.Chain.GetConfig().Genesis.TimePerBlock.Milliseconds())
}

func TestPolicy_MaxTraceableBlocks(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFEchidna.String(): 3,
		}
	})
	committeeInvoker := c.WithSigners(c.Committee)
	name := "MaxTraceableBlocks"

	t.Run("set, before Echidna", func(t *testing.T) {
		committeeInvoker.InvokeFail(t, "method not found: setMaxTraceableBlocks/1", "set"+name, 123)
	})
	t.Run("get, before Echidna", func(t *testing.T) {
		committeeInvoker.InvokeFail(t, "method not found: getMaxTraceableBlocks/0", "get"+name)
	})

	c.AddNewBlock(t) // enable Echidna.
	testGetSet(t, c, name, int64(c.Chain.GetConfig().Genesis.MaxTraceableBlocks), int64(c.Chain.GetConfig().MaxValidUntilBlockIncrement)+1, 2102400)

	t.Run("set, increase", func(t *testing.T) {
		mtb := committeeInvoker.Chain.GetMaxTraceableBlocks()
		committeeInvoker.InvokeFail(t, fmt.Sprintf("MaxTraceableBlocks should not be greater than previous value %d", mtb), "set"+name, mtb+1)
	})

	t.Run("set, lower than MaxValidUntilBlockIncrement", func(t *testing.T) {
		mtb := committeeInvoker.Chain.GetMaxTraceableBlocks()
		committeeInvoker.Invoke(t, stackitem.Null{}, "setMaxValidUntilBlockIncrement", mtb-1)
		committeeInvoker.InvokeFail(t, fmt.Sprintf("MaxTraceableBlocks should be larger than MaxValidUntilBlockIncrement %d", mtb-1), "set"+name, mtb-1)
	})
}

func TestPolicy_MaxTraceableBlocksCache(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFEchidna.String(): 1,
		}
	})
	c.AddNewBlock(t) // enable Echidna.
	testGetSetCache(t, c, "MaxTraceableBlocks", int64(c.Chain.GetConfig().Genesis.MaxTraceableBlocks))
}

func TestPolicy_AttributeFee(t *testing.T) {
	c := newPolicyClient(t)
	getName := "getAttributeFee"
	setName := "setAttributeFee"

	randomInvoker := c.WithSigners(c.NewAccount(t))
	committeeInvoker := c.WithSigners(c.Committee)

	t.Run("set, not signed by committee", func(t *testing.T) {
		randomInvoker.InvokeFail(t, "invalid committee signature", setName, byte(transaction.ConflictsT), 123)
		randomInvoker.InvokeFail(t, "invalid committee signature", setName, byte(0x54), 10_0000_0001)
	})
	t.Run("get, unknown attribute", func(t *testing.T) {
		randomInvoker.InvokeFail(t, "invalid attribute type: 84", getName, byte(0x54))
	})
	t.Run("get, default value", func(t *testing.T) {
		randomInvoker.Invoke(t, 0, getName, byte(transaction.ConflictsT))
	})
	t.Run("set, too large value", func(t *testing.T) {
		committeeInvoker.InvokeFail(t, "out of range", setName, byte(transaction.ConflictsT), 10_0000_0001)
	})
	t.Run("set, unknown attribute", func(t *testing.T) {
		committeeInvoker.InvokeFail(t, "invalid attribute type: 84", setName, 0x54, 5)
	})
	t.Run("set, success", func(t *testing.T) {
		// Set and get in the same block.
		txSet := committeeInvoker.PrepareInvoke(t, setName, byte(transaction.ConflictsT), 1)
		txGet := randomInvoker.PrepareInvoke(t, getName, byte(transaction.ConflictsT))
		c.AddNewBlock(t, txSet, txGet)
		c.CheckHalt(t, txSet.Hash(), stackitem.Null{})
		c.CheckHalt(t, txGet.Hash(), stackitem.Make(1))
		// Get in the next block.
		randomInvoker.Invoke(t, 1, getName, byte(transaction.ConflictsT))
	})
}

func TestPolicy_AttributeFeeCache(t *testing.T) {
	c := newPolicyClient(t)
	getName := "getAttributeFee"
	setName := "setAttributeFee"

	committeeInvoker := c.WithSigners(c.Committee)

	// Change fee, abort the transaction and check that contract cache wasn't persisted
	// for FAULTed tx at the same block.
	w := io.NewBufBinWriter()
	emit.AppCall(w.BinWriter, committeeInvoker.Hash, setName, callflag.All, byte(transaction.ConflictsT), 5)
	emit.Opcodes(w.BinWriter, opcode.ABORT)
	tx1 := committeeInvoker.PrepareInvocation(t, w.Bytes(), committeeInvoker.Signers)
	tx2 := committeeInvoker.PrepareInvoke(t, getName, byte(transaction.ConflictsT))
	committeeInvoker.AddNewBlock(t, tx1, tx2)
	committeeInvoker.CheckFault(t, tx1.Hash(), "ABORT")
	committeeInvoker.CheckHalt(t, tx2.Hash(), stackitem.Make(0))

	// Change fee and check that change is available for the next tx.
	tx1 = committeeInvoker.PrepareInvoke(t, setName, byte(transaction.ConflictsT), 5)
	tx2 = committeeInvoker.PrepareInvoke(t, getName, byte(transaction.ConflictsT))
	committeeInvoker.AddNewBlock(t, tx1, tx2)
	committeeInvoker.CheckHalt(t, tx1.Hash())
	committeeInvoker.CheckHalt(t, tx2.Hash(), stackitem.Make(5))
}

func TestPolicy_BlockedAccounts(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFFaun.String(): 0,
		}
	})
	e := c.Executor
	randomInvoker := c.WithSigners(c.NewAccount(t))
	committeeInvoker := c.WithSigners(c.Committee)
	unlucky := util.Uint160{1, 2, 3}

	t.Run("isBlocked", func(t *testing.T) {
		randomInvoker.Invoke(t, false, "isBlocked", unlucky)
	})

	t.Run("block-unblock account", func(t *testing.T) {
		committeeInvoker.Invoke(t, true, "blockAccount", unlucky)
		randomInvoker.Invoke(t, true, "isBlocked", unlucky)
		committeeInvoker.Invoke(t, true, "unblockAccount", unlucky)
		randomInvoker.Invoke(t, false, "isBlocked", unlucky)
	})

	t.Run("double-block", func(t *testing.T) {
		// block
		committeeInvoker.Invoke(t, true, "blockAccount", unlucky)

		// double-block should fail
		committeeInvoker.Invoke(t, false, "blockAccount", unlucky)

		// unblock
		committeeInvoker.Invoke(t, true, "unblockAccount", unlucky)

		// unblock the same account should fail as we don't have it blocked
		committeeInvoker.Invoke(t, false, "unblockAccount", unlucky)
	})

	t.Run("not signed by committee", func(t *testing.T) {
		randomInvoker.InvokeFail(t, "invalid committee signature", "blockAccount", unlucky)
		randomInvoker.InvokeFail(t, "invalid committee signature", "unblockAccount", unlucky)
	})

	t.Run("block-unblock contract", func(t *testing.T) {
		committeeInvoker.InvokeFail(t, "cannot block native contract", "blockAccount", c.NativeHash(t, nativenames.Neo))

		helper := neotest.CompileFile(t, c.CommitteeHash, "./helpers/policyhelper", "./helpers/policyhelper/policyhelper.yml")
		e.DeployContract(t, helper, nil)
		helperInvoker := e.CommitteeInvoker(helper.Hash)

		helperInvoker.Invoke(t, true, "do")
		committeeInvoker.Invoke(t, true, "blockAccount", helper.Hash)
		helperInvoker.InvokeFail(t, fmt.Sprintf("contract %s is blocked", helper.Hash.StringLE()), "do")

		committeeInvoker.Invoke(t, true, "unblockAccount", helper.Hash)
		helperInvoker.Invoke(t, true, "do")
	})

	t.Run("block voter", func(t *testing.T) {
		acc := c.NewAccount(t, 1001_0000_0000)
		candidate := c.NewAccount(t, 1)
		pub := candidate.(neotest.SingleSigner).Account().PublicKey()

		// Transfer some NEO to the account.
		tx := e.NewTx(t, []neotest.Signer{e.Validator}, e.NativeHash(t, nativenames.Neo), "transfer", e.Validator.ScriptHash(), acc.ScriptHash(), 1_000, nil)
		e.AddNewBlock(t, tx)
		e.CheckHalt(t, tx.Hash())

		// Register a candidate and vote.
		g := c.NewInvoker(nativehashes.GasToken, acc, candidate)
		n := c.NewInvoker(nativehashes.NeoToken, acc)
		nCommittee := c.NewInvoker(nativehashes.NeoToken, e.Committee)
		g.Invoke(t, true, "transfer", acc.ScriptHash(), nativehashes.NeoToken, 1000*native.GASFactor, pub.Bytes())
		n.Invoke(t, true, "vote", acc.ScriptHash(), pub.Bytes())
		n.Invoke(t, 1_000, "getCandidateVote", pub.Bytes())

		// Block the account and check notification and revoked votes.
		h := committeeInvoker.Invoke(t, true, "blockAccount", acc.ScriptHash())
		e.CheckTxNotificationEvent(t, h, 0, state.NotificationEvent{
			ScriptHash: nativehashes.NeoToken,
			Name:       "Vote",
			Item: stackitem.NewArray([]stackitem.Item{
				stackitem.Make(acc.ScriptHash()),
				stackitem.Make(pub.Bytes()),
				stackitem.Null{},
				stackitem.Make(1_000),
			}),
		})
		nCommittee.Invoke(t, 0, "getCandidateVote", pub.Bytes())
	})
}

func TestPolicy_BlockedAccountGASRecipient(t *testing.T) {
	const src = `package receiver
	import (
		"github.com/nspcc-dev/neo-go/pkg/interop"
		"github.com/nspcc-dev/neo-go/pkg/interop/native/management"
		"github.com/nspcc-dev/neo-go/pkg/interop/native/neo"
		"github.com/nspcc-dev/neo-go/pkg/interop/native/policy"
		"github.com/nspcc-dev/neo-go/pkg/interop/runtime"
		"github.com/nspcc-dev/neo-go/pkg/interop/storage"
	)
	func Send(to interop.Hash160) {
		storage.Put(storage.GetContext(), "blockOnMint", to)
		neo.Transfer(runtime.GetExecutingScriptHash(), to, 1, nil)
	}
	func OnNEP17Payment(from interop.Hash160, amount int, data any) {
		victim := storage.Get(storage.GetReadOnlyContext(), "blockOnMint")
		if from == nil && victim != nil {
			policy.BlockAccount(victim.(interop.Hash160))
		} else if data == "blockSelf" {
			policy.BlockAccount(runtime.GetExecutingScriptHash())
		} else if data == "blockSender" {
			policy.BlockAccount(from)
		} else if data == "destroy" {
			management.Destroy()
		}
	}`

	// mintedTo returns recipients of GAS minted by the transaction.
	mintedTo := func(t *testing.T, e *neotest.Executor, h util.Uint256) []util.Uint160 {
		var res []util.Uint160
		for _, ev := range e.GetTxExecResult(t, h).Events {
			if ev.ScriptHash != nativehashes.GasToken || ev.Name != "Transfer" {
				continue
			}
			arr := ev.Item.Value().([]stackitem.Item)
			if !arr[0].Equals(stackitem.Null{}) {
				continue
			}
			to, err := util.Uint160DecodeBytesBE(arr[1].Value().([]byte))
			require.NoError(t, err)
			res = append(res, to)
		}
		return res
	}

	for _, huyao := range []bool{false, true} {
		t.Run(fmt.Sprintf("huyao=%t", huyao), func(t *testing.T) {
			// setup deploys the receiver contract, gives it and a new sender
			// account some NEO and lets them accumulate GAS rewards.
			setup := func(t *testing.T) (*neotest.Executor, *neotest.ContractInvoker, util.Uint160, neotest.Signer) {
				c := newCustomNativeClient(t, nativenames.Neo, func(cfg *config.Blockchain) {
					clear(cfg.Hardforks)
					cfg.Hardforks = map[string]uint32{
						config.HFGorgon.String(): 0,
					}
					if huyao {
						cfg.Hardforks[config.HFHuyao.String()] = 0
					}
				})
				e := c.Executor
				ctr := neotest.CompileSource(t, e.CommitteeHash, strings.NewReader(src), &compiler.Options{
					Name:        "receiver",
					Permissions: []manifest.Permission{*manifest.NewPermission(manifest.PermissionWildcard)},
				})
				e.DeployContract(t, ctr, nil)
				sender := e.NewAccount(t)
				validatorNeo := e.ValidatorInvoker(nativehashes.NeoToken)
				validatorNeo.Invoke(t, true, "transfer", e.Validator.ScriptHash(), ctr.Hash, 1000, nil)
				validatorNeo.Invoke(t, true, "transfer", e.Validator.ScriptHash(), sender.ScriptHash(), 1000, nil)
				e.GenerateNewBlocks(t, 5)
				return e, e.NewInvoker(nativehashes.NeoToken, sender, e.Committee), ctr.Hash, sender
			}

			t.Run("callback blocks receiver", func(t *testing.T) {
				e, neoInv, ctr, sender := setup(t)
				if !huyao {
					neoInv.InvokeFail(t, fmt.Sprintf("contract %s is blocked", ctr.StringLE()), "transfer", sender.ScriptHash(), ctr, 1, "blockSelf")
					return
				}
				h := neoInv.Invoke(t, true, "transfer", sender.ScriptHash(), ctr, 1, "blockSelf")
				require.Equal(t, []util.Uint160{sender.ScriptHash(), nativehashes.Treasury}, mintedTo(t, e, h))
			})

			t.Run("callback blocks sender", func(t *testing.T) {
				e, neoInv, ctr, sender := setup(t)
				h := neoInv.Invoke(t, true, "transfer", sender.ScriptHash(), ctr, 1, "blockSender")
				expected := []util.Uint160{sender.ScriptHash(), ctr}
				if huyao {
					expected[0] = nativehashes.Treasury
				}
				require.Equal(t, expected, mintedTo(t, e, h))
			})

			t.Run("callback destroys receiver", func(t *testing.T) {
				e, neoInv, ctr, sender := setup(t)
				h := neoInv.Invoke(t, true, "transfer", sender.ScriptHash(), ctr, 1, "destroy")
				expected := []util.Uint160{sender.ScriptHash(), ctr}
				if huyao {
					expected[1] = nativehashes.Treasury
				}
				require.Equal(t, expected, mintedTo(t, e, h))
			})

			t.Run("sender's reward callback blocks receiver", func(t *testing.T) {
				e, _, ctr, receiver := setup(t)
				h := e.NewInvoker(ctr, receiver, e.Committee).Invoke(t, stackitem.Null{}, "send", receiver.ScriptHash())
				expected := []util.Uint160{ctr, receiver.ScriptHash()}
				if huyao {
					expected[1] = nativehashes.Treasury
				}
				require.Equal(t, expected, mintedTo(t, e, h))
			})

			t.Run("recover NEO from blocked contract", func(t *testing.T) {
				e, _, ctr, _ := setup(t)
				policyInv := e.CommitteeInvoker(nativehashes.PolicyContract)
				h := policyInv.Invoke(t, true, "blockAccount", ctr)
				expected := ctr
				if huyao {
					expected = nativehashes.Treasury
				}
				require.Equal(t, []util.Uint160{expected}, mintedTo(t, e, h))
				e.GenerateNewBlocks(t, 5)

				// Fee can't be estimated before the lock period ends.
				tx := e.SignTx(t, e.NewUnsignedTx(t, nativehashes.PolicyContract, "recoverFund", ctr, nativehashes.NeoToken), 1_0000_0000, e.Committee)
				b := e.NewUnsignedBlock(t, tx)
				b.Timestamp = e.TopBlock(t).Timestamp + lockPeriod
				e.SignBlock(b)
				require.NoError(t, e.Chain.AddBlock(b))
				if !huyao {
					e.CheckFault(t, tx.Hash(), fmt.Sprintf("contract %s is blocked", ctr.StringLE()))
					return
				}
				e.CheckHalt(t, tx.Hash(), stackitem.Make(true))
				require.Equal(t, []util.Uint160{nativehashes.Treasury}, mintedTo(t, e, tx.Hash()))
			})
		})
	}
}

func TestPolicy_GetBlockedAccounts(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFFaun.String(): 2,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)
	p := e.CommitteeInvoker(nativehashes.PolicyContract)

	p.InvokeFail(t, "method not found: getBlockedAccounts/0", "getBlockedAccounts")

	blockedCount := 3
	blocked := make([]util.Uint160, 0, blockedCount)
	expected := make([]stackitem.Item, 0, blockedCount)
	for i := range blockedCount {
		blocked = append(blocked, e.NewAccount(t, 0).ScriptHash())
		p.Invoke(t, true, "blockAccount", blocked[i])
		expected = append(expected, stackitem.Make(blocked[i]))
	}
	slices.SortFunc(expected, func(a, b stackitem.Item) int {
		return bytes.Compare(a.Value().([]byte), b.Value().([]byte))
	})

	checkGetBlockedAccounts := func(t *testing.T, expected []stackitem.Item) {
		for i := range expected {
			w := io.NewBufBinWriter()
			emit.AppCall(w.BinWriter, p.Hash, "getBlockedAccounts", callflag.All)

			for range i + 1 {
				emit.Opcodes(w.BinWriter, opcode.DUP)
				emit.Syscall(w.BinWriter, interopnames.SystemIteratorNext)
				emit.Opcodes(w.BinWriter, opcode.DROP)
			}

			emit.Syscall(w.BinWriter, interopnames.SystemIteratorValue)
			require.NoError(t, w.Err)
			h := p.InvokeScript(t, w.Bytes(), p.Signers)

			if i < len(expected) {
				e.CheckHalt(t, h, expected[i])
			} else {
				e.CheckFault(t, h, "iterator index out of range")
			}
			w.Reset()
		}
	}

	checkGetBlockedAccounts(t, expected)
	p.Invoke(t, true, "unblockAccount", expected[0])
	checkGetBlockedAccounts(t, expected[1:])
}

func TestPolicy_IteratorValue_GasConsumed(t *testing.T) {
	check := func(t *testing.T, hf config.Hardfork, method string, expected int64) {
		t.Run(method, func(t *testing.T) {
			bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
				c.Hardforks = map[string]uint32{hf.String(): 0}
			})
			e := neotest.NewExecutor(t, bc, acc, acc)
			p := e.CommitteeInvoker(nativehashes.PolicyContract)
			p.Invoke(t, true, "blockAccount", util.Uint160{1})
			contract := neotest.CompileSource(t, e.Validator.ScriptHash(), strings.NewReader("package test\nfunc X() int { return 1 }"), &compiler.Options{Name: "test"})
			e.DeployContract(t, contract, nil)
			p.Invoke(t, stackitem.Null{}, "setWhitelistFeeContract", contract.Hash, "x", 0, 0)

			ic, err := bc.GetTestVM(trigger.Application, nil, nil)
			require.NoError(t, err)
			w := io.NewBufBinWriter()
			emit.AppCall(w.BinWriter, p.Hash, method, callflag.All)
			emit.Opcodes(w.BinWriter, opcode.DUP)
			emit.Syscall(w.BinWriter, interopnames.SystemIteratorNext)
			emit.Opcodes(w.BinWriter, opcode.ASSERT)
			require.NoError(t, w.Err)
			ic.VM.LoadScriptWithFlags(w.Bytes(), callflag.All)
			require.NoError(t, ic.VM.Run())
			iterator := ic.VM.Estack().Pop().Item()

			w.Reset()
			emit.Syscall(w.BinWriter, interopnames.SystemIteratorValue)
			require.NoError(t, w.Err)
			v := ic.SpawnVM()
			v.Load(w.Bytes())
			v.Estack().PushItem(iterator)
			require.NoError(t, v.Run())
			require.True(t, v.HasHalted())
			require.Equal(t, expected, v.GasConsumed())
		})
	}
	t.Run("Gorgon", func(t *testing.T) {
		check(t, config.HFGorgon, "getBlockedAccounts", 480)
		check(t, config.HFGorgon, "getWhitelistFeeContracts", 480)
	})
	t.Run("Huyao", func(t *testing.T) {
		check(t, config.HFHuyao, "getBlockedAccounts", 597)
		check(t, config.HFHuyao, "getWhitelistFeeContracts", 690)
	})
}

func TestPolicy_GetWhitelistFeeContracts_GasConsumed(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFHuyao.String(): 0,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)
	p := e.CommitteeInvoker(nativehashes.PolicyContract)
	p.Invoke(t, stackitem.Null{}, "setWhitelistFeeContract", nativehashes.StdLib, "hexEncode", 1, 123)

	w := io.NewBufBinWriter()
	emit.AppCall(w.BinWriter, p.Hash, "getWhitelistFeeContracts", callflag.All)
	emit.Opcodes(w.BinWriter, opcode.DUP)
	emit.Syscall(w.BinWriter, interopnames.SystemIteratorNext)
	emit.Opcodes(w.BinWriter, opcode.ASSERT, opcode.DUP)
	emit.Syscall(w.BinWriter, interopnames.SystemIteratorValue)
	emit.Opcodes(w.BinWriter, opcode.SWAP)
	emit.Syscall(w.BinWriter, interopnames.SystemIteratorNext)
	emit.Opcodes(w.BinWriter, opcode.NOT, opcode.ASSERT, opcode.RET)
	require.NoError(t, w.Err)

	h := p.InvokeScriptCheckHALT(t, w.Bytes(), p.Signers, stackitem.NewStruct([]stackitem.Item{
		stackitem.Make(nativehashes.StdLib),
		stackitem.Make("hexEncode"),
		stackitem.Make(1),
		stackitem.Make(123),
	}))
	require.Equal(t, int64(1_084_590), e.GetTxExecResult(t, h).GasConsumed)
}

func TestPolicy_GetBlockedAccountsInteropAPI(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFFaun.String(): 0,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)
	p := e.CommitteeInvoker(nativehashes.PolicyContract)

	unlucky := e.NewAccount(t, 0)
	p.Invoke(t, true, "blockAccount", unlucky.ScriptHash())

	src := `package testpolicy
		import (
			"github.com/nspcc-dev/neo-go/pkg/interop"
			"github.com/nspcc-dev/neo-go/pkg/interop/native/policy"
			"github.com/nspcc-dev/neo-go/pkg/interop/iterator"
		)
		func GetBlockedAccounts() []interop.Hash160 {
			i := policy.GetBlockedAccounts()
			var res []interop.Hash160
			for iterator.Next(i) {
				res = append(res, iterator.Value(i).(interop.Hash160))
			}
			return res
		}`

	ctr := neotest.CompileSource(t, e.Validator.ScriptHash(), strings.NewReader(src), &compiler.Options{
		Name: "testpolicy_contract",
	})
	e.DeployContract(t, ctr, nil)

	ctrInvoker := e.NewInvoker(ctr.Hash, e.Committee)
	ctrInvoker.Invoke(t, []stackitem.Item{stackitem.NewBuffer(unlucky.ScriptHash().BytesBE())}, "getBlockedAccounts")
}

func TestPolicy_ExecPicoFeeFactor(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFFaun.String(): 4,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)

	c := e.CommitteeInvoker(e.NativeHash(t, nativenames.Policy))

	committeeInvoker := c.WithSigners(c.Committee)

	// Get, before Faun.
	const val = 1
	committeeInvoker.Invoke(t, stackitem.Null{}, "setExecFeeFactor", val)
	committeeInvoker.Invoke(t, val, "getExecFeeFactor")
	committeeInvoker.InvokeFail(t, "method not found: getExecPicoFeeFactor/0", "getExecPicoFeeFactor")

	// Get at Faun. Only getExecFeeFactor invocation since getExecPicoFeeFactor is not available yet.
	committeeInvoker.Invoke(t, val, "getExecFeeFactor")

	// Get after Faun.
	tx1 := committeeInvoker.PrepareInvoke(t, "getExecFeeFactor")
	tx2 := committeeInvoker.PrepareInvoke(t, "getExecPicoFeeFactor")
	committeeInvoker.AddNewBlock(t, tx1, tx2)
	committeeInvoker.CheckHalt(t, tx1.Hash(), stackitem.Make(val))
	committeeInvoker.CheckHalt(t, tx2.Hash(), stackitem.Make(val*vm.ExecFeeFactorMultiplier))

	// Set, less than 1*ExecFeeFactorMultiplier.
	committeeInvoker.Invoke(t, stackitem.Null{}, "setExecFeeFactor", val) // 1 picoGas since Faun is passed.
	tx3 := committeeInvoker.PrepareInvoke(t, "getExecFeeFactor")
	tx4 := committeeInvoker.PrepareInvoke(t, "getExecPicoFeeFactor")
	committeeInvoker.AddNewBlock(t, tx3, tx4)
	committeeInvoker.CheckHalt(t, tx3.Hash(), stackitem.Make(0)) // 0 Datoshi since Faun is passed: 1 / 10000 = 0.
	committeeInvoker.CheckHalt(t, tx4.Hash(), stackitem.Make(val))
}

func TestPolicy_ExecPicoFeeFactor_InteropAPI(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFFaun.String(): 0,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)
	p := e.CommitteeInvoker(nativehashes.PolicyContract)

	p.Invoke(t, stackitem.Null{}, "setExecFeeFactor", 5)
	src := `package execfeefactor
		import "github.com/nspcc-dev/neo-go/pkg/interop/native/policy"
		func GetFactor() int {
			return policy.GetExecFeeFactor()
		}
		func GetPicoFactor() int {
			return policy.GetExecPicoFeeFactor()
		}`

	ctr := neotest.CompileSource(t, e.Validator.ScriptHash(), strings.NewReader(src), &compiler.Options{
		Name: "execfeefactor",
	})
	e.DeployContract(t, ctr, nil)

	ctrInvoker := e.NewInvoker(ctr.Hash, e.Committee)
	ctrInvoker.Invoke(t, stackitem.Make(0), "getFactor")
	ctrInvoker.Invoke(t, stackitem.Make(5), "getPicoFactor")
}

func TestPolicy_WhitelistContracts(t *testing.T) {
	const faunHeight = 4
	bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFFaun.String(): faunHeight,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)
	p := e.CommitteeInvoker(nativehashes.PolicyContract)

	// Invoke before Faun should fail.
	p.InvokeFail(t, "System.Contract.Call failed: method not found: getWhitelistFeeContracts/1", "getWhitelistFeeContracts", nativehashes.StdLib)
	p.InvokeFail(t, "System.Contract.Call failed: method not found: setWhitelistFeeContract/4", "setWhitelistFeeContract", nativehashes.StdLib, "hexEncode", 1, 0)
	p.InvokeFail(t, "System.Contract.Call failed: method not found: removeWhitelistFeeContract/1", "removeWhitelistFeeContract", nativehashes.StdLib)

	for e.Chain.BlockHeight() < faunHeight {
		e.AddNewBlock(t)
	}

	// Invoke at/after Faun should succeed.
	h := p.Invoke(t, stackitem.Null{}, "setWhitelistFeeContract", nativehashes.StdLib, "hexEncode", 1, 1)
	e.CheckTxNotificationEvent(t, h, 0, state.NotificationEvent{
		ScriptHash: nativehashes.PolicyContract,
		Name:       "WhitelistFeeChanged",
		Item: stackitem.NewArray([]stackitem.Item{
			stackitem.Make(nativehashes.StdLib),
			stackitem.Make("hexEncode"),
			stackitem.Make(1),
			stackitem.Make(1),
		}),
	})
	p.Invoke(t, stackitem.Null{}, "setWhitelistFeeContract", nativehashes.StdLib, "hexDecode", 1, 1)

	checkGetWhitelisted := func(t *testing.T, expected []stackitem.Item) {
		for i := range len(expected) + 1 {
			w := io.NewBufBinWriter()
			emit.AppCall(w.BinWriter, p.Hash, "getWhitelistFeeContracts", callflag.All)
			for range i + 1 {
				emit.Opcodes(w.BinWriter, opcode.DUP)
				emit.Syscall(w.BinWriter, interopnames.SystemIteratorNext)
				emit.Opcodes(w.BinWriter, opcode.DROP) // drop the value returned from Next.
			}
			emit.Syscall(w.BinWriter, interopnames.SystemIteratorValue)
			require.NoError(t, w.Err)
			h := p.InvokeScript(t, w.Bytes(), p.Signers)
			if i < len(expected) {
				e.CheckHalt(t, h, expected[i])
			} else {
				e.CheckFault(t, h, "iterator index out of range") // ensure there are no extra elements.
			}
			w.Reset()
		}
	}
	checkGetWhitelisted(t, []stackitem.Item{
		stackitem.NewStruct([]stackitem.Item{
			stackitem.Make(nativehashes.StdLib),
			stackitem.Make("hexDecode"),
			stackitem.Make(1),
			stackitem.Make(1),
		}),
		stackitem.NewStruct([]stackitem.Item{
			stackitem.Make(nativehashes.StdLib),
			stackitem.Make("hexEncode"),
			stackitem.Make(1),
			stackitem.Make(1),
		}),
	})

	// Set: update fee of an existing entry.
	p.Invoke(t, stackitem.Null{}, "setWhitelistFeeContract", nativehashes.StdLib, "hexEncode", 1, 0)
	checkGetWhitelisted(t, []stackitem.Item{
		stackitem.NewStruct([]stackitem.Item{
			stackitem.Make(nativehashes.StdLib),
			stackitem.Make("hexDecode"),
			stackitem.Make(1),
			stackitem.Make(1),
		}),
		stackitem.NewStruct([]stackitem.Item{
			stackitem.Make(nativehashes.StdLib),
			stackitem.Make("hexEncode"),
			stackitem.Make(1),
			stackitem.Make(0),
		}),
	})

	// Set: negative fee.
	p.InvokeFail(t, "fee should be positive", "setWhitelistFeeContract", nativehashes.StdLib, "base64Encode", 1, -1)

	// Set: not signed by committee.
	p1 := e.NewInvoker(nativehashes.PolicyContract, e.NewAccount(t))
	p1.InvokeFail(t, "invalid committee signature", "setWhitelistFeeContract", nativehashes.StdLib, "base64Encode", 1, 0)
	p1.InvokeFail(t, "invalid committee signature", "setWhitelistFeeContract", []byte{1}, "base64Encode", 1, 0)
	p1.InvokeFail(t, "invalid committee signature", "setWhitelistFeeContract", nativehashes.StdLib, "base64Encode", 1, -1)

	// Set: unknown contract.
	p.InvokeFail(t, "not found: key not found", "setWhitelistFeeContract", util.Uint160{1, 2, 3}, "base64Encode", 1, 0)

	// Set: unknown method.
	p.InvokeFail(t, "method not found: base64Encode/8", "setWhitelistFeeContract", nativehashes.StdLib, "base64Encode", 8, 0)

	// Remove: not signed by committee.
	p1.InvokeFail(t, "invalid committee signature", "removeWhitelistFeeContract", nativehashes.StdLib, "hexEncode", 1)

	// Remove: non-whitelisted.
	p.InvokeFail(t, fmt.Sprintf("whitelist for %s/49 not found", nativehashes.StdLib.StringLE()), "removeWhitelistFeeContract", nativehashes.StdLib, "base64Encode", 1)

	// Remove: good.
	h = p.Invoke(t, stackitem.Null{}, "removeWhitelistFeeContract", nativehashes.StdLib, "hexDecode", 1)
	checkGetWhitelisted(t, []stackitem.Item{
		stackitem.NewStruct([]stackitem.Item{
			stackitem.Make(nativehashes.StdLib),
			stackitem.Make("hexEncode"),
			stackitem.Make(1),
			stackitem.Make(0),
		}),
	})
	e.CheckTxNotificationEvent(t, h, 0, state.NotificationEvent{
		ScriptHash: nativehashes.PolicyContract,
		Name:       "WhitelistFeeChanged",
		Item: stackitem.NewArray([]stackitem.Item{
			stackitem.Make(nativehashes.StdLib),
			stackitem.Make("hexDecode"),
			stackitem.Make(1),
			stackitem.Null{},
		}),
	})
}

func TestPolicy_WhitelistContractsInteropAPI(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFFaun.String(): 0,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)

	src := `package policywrapper
		import (
			"github.com/nspcc-dev/neo-go/pkg/interop"
			"github.com/nspcc-dev/neo-go/pkg/interop/native/policy"
			"github.com/nspcc-dev/neo-go/pkg/interop/iterator"
		)
		func SetWhitelistFeeContract(contract interop.Hash160, method string, argCnt int, fee int) {
			policy.SetWhitelistFeeContract(contract, method, argCnt, fee)
		}
		func RemoveWhitelistFeeContract(contract interop.Hash160, method string, argCnt int) {
			policy.RemoveWhitelistFeeContract(contract, method, argCnt)
		}
		func GetWhitelistedContracts() []policy.WhitelistFeeContract {
			i := policy.GetWhitelistFeeContracts()
			var res []policy.WhitelistFeeContract
			for iterator.Next(i) {
				res = append(res, iterator.Value(i).(policy.WhitelistFeeContract))
			}
			return res
		}`

	ctr := neotest.CompileSource(t, e.Validator.ScriptHash(), strings.NewReader(src), &compiler.Options{
		Name: "whitelisted wrapper",
		Permissions: []manifest.Permission{
			{
				Methods: manifest.WildStrings{
					Value: []string{"setWhitelistFeeContract", "removeWhitelistFeeContract", "getWhitelistedContracts"},
				},
			},
		},
	})
	e.DeployContract(t, ctr, nil)

	var stdM *manifest.Manifest
	for _, cs := range e.Chain.GetNatives() {
		if cs.Manifest.Name == nativenames.StdLib {
			stdM = &cs.Manifest
			break
		}
	}
	m1 := stdM.ABI.GetMethod("hexDecode", 1)
	m2 := stdM.ABI.GetMethod("hexEncode", 1)
	require.NotNil(t, m1)
	require.NotNil(t, m2)

	ctrInvoker := e.NewInvoker(ctr.Hash, e.Committee)
	ctrInvoker.Invoke(t, stackitem.Null{}, "setWhitelistFeeContract", nativehashes.StdLib, "hexEncode", 1, 0)
	ctrInvoker.Invoke(t, stackitem.Null{}, "setWhitelistFeeContract", nativehashes.StdLib, "hexDecode", 1, 0)
	ctrInvoker.Invoke(t, stackitem.Make([]stackitem.Item{
		stackitem.NewStruct([]stackitem.Item{
			stackitem.NewBuffer(nativehashes.StdLib.BytesBE()),
			stackitem.Make("hexDecode"),
			stackitem.Make(1),
			stackitem.Make(0),
		}),
		stackitem.NewStruct([]stackitem.Item{
			stackitem.NewBuffer(nativehashes.StdLib.BytesBE()),
			stackitem.Make("hexEncode"),
			stackitem.Make(1),
			stackitem.Make(0),
		}),
	}), "getWhitelistedContracts")
	ctrInvoker.Invoke(t, stackitem.Null{}, "removeWhitelistFeeContract", nativehashes.StdLib, "hexEncode", 1)
	ctrInvoker.Invoke(t, stackitem.Make([]stackitem.Item{
		stackitem.NewStruct([]stackitem.Item{
			stackitem.NewBuffer(nativehashes.StdLib.BytesBE()),
			stackitem.Make("hexDecode"),
			stackitem.Make(1),
			stackitem.Make(0),
		}),
	}), "getWhitelistedContracts")
}

const lockPeriod = 365 * 24 * 60 * 60 * 1000

func TestPolicy_RecoverFunds(t *testing.T) {
	const (
		faunHeight = 6
		balance    = 1_0000_0000
	)
	c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFFaun.String(): faunHeight,
		}
	})
	e := c.Executor
	randomInvoker := c.WithSigners(c.NewAccount(t))
	committeeInvoker := c.WithSigners(c.Committee) // use single-node committee for simplicity.
	unlucky := c.NewAccount(t, balance)

	// Block account before Faun.
	committeeInvoker.Invoke(t, true, "blockAccount", unlucky.ScriptHash())
	e.CheckGASBalance(t, unlucky.ScriptHash(), big.NewInt(balance))
	committeeInvoker.InvokeFail(t, "method not found: recoverFund/2", "recoverFund", unlucky.ScriptHash(), nativehashes.GasToken)

	// Reach Faun.
	for c.Chain.BlockHeight() < faunHeight {
		c.AddNewBlock(t)
	}
	faunTimestamp := c.TopBlock(t).Timestamp

	// Invalid signer
	randomInvoker.InvokeFail(t, "invalid committee signature", "recoverFund", unlucky.ScriptHash(), nativehashes.GasToken)

	// Non-blocked account
	committeeInvoker.InvokeFail(t, "account is not blocked", "recoverFund", util.Uint160{1, 2, 3}, nativehashes.GasToken)

	// Locked recovery.
	committeeInvoker.InvokeFail(t, "funds recovery request must be signed at least 1 year ago; remaining time is", "recoverFund", unlucky.ScriptHash(), nativehashes.GasToken)

	addBlockWithimestamp := func(t *testing.T, ts uint64, txs ...*transaction.Transaction) {
		b := e.NewUnsignedBlock(t, txs...)
		b.Timestamp = ts
		e.SignBlock(b)
		require.NoError(t, e.Chain.AddBlock(b))
	}

	// Locked recovery, 1ms lock period left.
	tx := c.PrepareInvoke(t, "recoverFund", unlucky.ScriptHash(), nativehashes.GasToken)
	addBlockWithimestamp(t, faunTimestamp+lockPeriod-1, tx)
	c.CheckFault(t, tx.Hash(), "funds recovery request must be signed at least 1 year ago; remaining time is 1ms")
	e.CheckGASBalance(t, unlucky.ScriptHash(), big.NewInt(balance))

	// Good.
	tx = c.PrepareInvoke(t, "recoverFund", unlucky.ScriptHash(), nativehashes.GasToken)
	addBlockWithimestamp(t, faunTimestamp+lockPeriod, tx)
	c.CheckHalt(t, tx.Hash(), stackitem.Make(true))
	c.CheckTxNotificationEvent(t, tx.Hash(), 0, state.NotificationEvent{
		ScriptHash: nativehashes.GasToken,
		Name:       "Transfer",
		Item: stackitem.NewArray([]stackitem.Item{
			stackitem.Make(unlucky.ScriptHash()),
			stackitem.Make(nativehashes.Treasury),
			stackitem.Make(balance),
		}),
	})
	c.CheckTxNotificationEvent(t, tx.Hash(), 1, state.NotificationEvent{
		ScriptHash: nativehashes.PolicyContract,
		Name:       "RecoveredFund",
		Item: stackitem.NewArray([]stackitem.Item{
			stackitem.Make(unlucky.ScriptHash()),
		}),
	})
	e.CheckGASBalance(t, unlucky.ScriptHash(), big.NewInt(0))
	e.CheckGASBalance(t, nativehashes.Treasury, big.NewInt(balance))

	// Double-recovery.
	c.Invoke(t, stackitem.Make(false), "recoverFund", unlucky.ScriptHash(), nativehashes.GasToken)

	// Unknown token.
	committeeInvoker.InvokeFail(t, "failed to get contract", "recoverFund", unlucky.ScriptHash(), util.Uint160{1, 2, 3})
}

func TestPolicy_RecoverFundsInteropAPI(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFFaun.String(): 0,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)

	src := `package policywrapper
		import (
			"github.com/nspcc-dev/neo-go/pkg/interop"
			"github.com/nspcc-dev/neo-go/pkg/interop/native/policy"
		)
		func RecoverFunds(account interop.Hash160, contract interop.Hash160) bool {
			return policy.RecoverFund(account, contract)
		}`

	ctr := neotest.CompileSource(t, e.Validator.ScriptHash(), strings.NewReader(src), &compiler.Options{
		Name: "funds recovery wrapper",
		Permissions: []manifest.Permission{
			{
				Methods: manifest.WildStrings{
					Value: []string{"recoverFund"},
				},
			},
		},
	})
	e.DeployContract(t, ctr, nil)

	ctrInvoker := e.NewInvoker(ctr.Hash, e.Committee)
	unlucky := e.NewAccount(t, 1)

	// Block account before Faun.
	e.CommitteeInvoker(nativehashes.PolicyContract).Invoke(t, true, "blockAccount", unlucky.ScriptHash())
	e.CheckGASBalance(t, unlucky.ScriptHash(), big.NewInt(1))

	b := e.NewUnsignedBlock(t)
	b.Timestamp = e.TopBlock(t).Timestamp + lockPeriod
	e.SignBlock(b)
	require.NoError(t, e.Chain.AddBlock(b))

	ctrInvoker.Invoke(t, stackitem.NewBool(true), "recoverFunds", unlucky.ScriptHash(), nativehashes.GasToken)
}

func TestPolicy_ActivateHardfork(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFHuyao.String(): 3,
		}
	})
	committeeInvoker := c.WithSigners(c.Committee)

	t.Run("activateHardfork, before Huyao", func(t *testing.T) {
		committeeInvoker.InvokeFail(t, "method not found: activateHardfork/2", "activateHardfork", "I", 1)
	})
	t.Run("getHardforkActivationHeight, before Huyao", func(t *testing.T) {
		committeeInvoker.InvokeFail(t, "method not found: getHardforkActivationHeight/1", "getHardforkActivationHeight", "I")
	})

	c.AddNewBlock(t) // enable Huyao.

	// Not signed by committee.
	nonCommittee := c.NewInvoker(nativehashes.PolicyContract, c.NewAccount(t))
	tx1 := nonCommittee.PrepareInvoke(t, "activateHardfork", "I", 1)
	tx2 := nonCommittee.PrepareInvoke(t, "activateHardfork", "I", 0)
	c.AddNewBlock(t, tx1, tx2)
	c.CheckFault(t, tx1.Hash(), "invalid committee signature")
	c.CheckFault(t, tx2.Hash(), "invalid committee signature")

	// Non-active.
	committeeInvoker.Invoke(t, stackitem.Null{}, "getHardforkActivationHeight", "Iara")

	// Ancestor is not scheduled.
	committeeInvoker.InvokeFail(t, "hardfork-ancestor is not scheduled yet", "activateHardfork", "Jackalope", 1)

	// Good: Iara.
	h := c.TopBlock(t).Index + 11
	tx := committeeInvoker.Invoke(t, stackitem.Null{}, "activateHardfork", "Iara", 10)
	committeeInvoker.CheckTxNotificationEvent(t, tx, 0, state.NotificationEvent{
		ScriptHash: nativehashes.PolicyContract,
		Name:       "HardforkActivationScheduled",
		Item: stackitem.NewArray([]stackitem.Item{
			stackitem.Make("Iara"),
			stackitem.Make(h),
		}),
	})
	committeeInvoker.Invoke(t, stackitem.Make(h), "getHardforkActivationHeight", "Iara")

	// Good: Jackalope.
	h = c.TopBlock(t).Index + 21
	tx = committeeInvoker.Invoke(t, stackitem.Null{}, "activateHardfork", "Jackalope", 20)
	committeeInvoker.CheckTxNotificationEvent(t, tx, 0, state.NotificationEvent{
		ScriptHash: nativehashes.PolicyContract,
		Name:       "HardforkActivationScheduled",
		Item: stackitem.NewArray([]stackitem.Item{
			stackitem.Make("Jackalope"),
			stackitem.Make(h),
		}),
	})
	committeeInvoker.Invoke(t, stackitem.Make(h), "getHardforkActivationHeight", "Jackalope")

	// Reschedule: lower than the ancestor.
	committeeInvoker.InvokeFail(t, "hardfork Iara scheduled at 18 conflicts with hardfork Jackalope scheduled at 13", "activateHardfork", "Jackalope", 1)

	// Reschedule: higher than the child.
	committeeInvoker.InvokeFail(t, "hardfork Jackalope scheduled at 30 conflicts with hardfork Iara scheduled at 43", "activateHardfork", "Iara", 30)

	// Reschedule: Iara, good.
	h = c.TopBlock(t).Index + 2
	tx = committeeInvoker.Invoke(t, stackitem.Null{}, "activateHardfork", "Iara", 1)
	committeeInvoker.CheckTxNotificationEvent(t, tx, 0, state.NotificationEvent{
		ScriptHash: nativehashes.PolicyContract,
		Name:       "HardforkActivationScheduled",
		Item: stackitem.NewArray([]stackitem.Item{
			stackitem.Make("Iara"),
			stackitem.Make(h),
		}),
	})
	committeeInvoker.Invoke(t, stackitem.Make(h), "getHardforkActivationHeight", "Iara")

	// Overflow.
	committeeInvoker.InvokeFail(t, "hardfork activation height overflow", "activateHardfork", "Jackalope", math.MaxUint32)
}

func TestPolicy_ActivateHardforkInteropAPI(t *testing.T) {
	bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFHuyao.String(): 0,
		}
	})
	e := neotest.NewExecutor(t, bc, acc, acc)

	src := `package policywrapper
		import (
			"github.com/nspcc-dev/neo-go/pkg/interop/native/policy"
		)
		func ActivateHF(hf policy.Hardfork, h int) {
			policy.ActivateHardfork(hf, h)
		}
		func GetHFActivationHeight(hf policy.Hardfork) *int {
			return policy.GetHardforkActivationHeight(hf)
		}`

	ctr := neotest.CompileSource(t, e.Validator.ScriptHash(), strings.NewReader(src), &compiler.Options{
		Name: "hf wrapper",
		Permissions: []manifest.Permission{
			{
				Methods: manifest.WildStrings{
					Value: []string{"activateHardfork", "getHardforkActivationHeight"},
				},
			},
		},
	})
	e.DeployContract(t, ctr, nil)
	ctrInvoker := e.NewInvoker(ctr.Hash, e.Committee)

	// Non-active.
	ctrInvoker.Invoke(t, stackitem.Null{}, "getHFActivationHeight", config.HFIara.String())

	// Active.
	expected := ctrInvoker.Chain.BlockHeight() + 1 + 10
	ctrInvoker.Invoke(t, stackitem.Null{}, "activateHF", config.HFIara.String(), 10)
	ctrInvoker.Invoke(t, stackitem.Make(expected), "getHFActivationHeight", config.HFIara.String())
}

func TestPolicy_ActivateHardfork_ChainRestart(t *testing.T) {
	s, path := store.NewLevelDBForTestingWithPath(t, "")
	cfg := func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFAspidochelone.String(): 1,
			config.HFBasilisk.String():      2,
			config.HFCockatrice.String():    3,
			config.HFDomovoi.String():       4,
			config.HFEchidna.String():       5,
			config.HFFaun.String():          6,
			config.HFGorgon.String():        7,
			config.HFHuyao.String():         8,
		}
	}
	bc, acc := chain.NewSingleWithCustomConfigAndStore(t, cfg, s, false)
	go bc.Run()
	e := neotest.NewExecutor(t, bc, acc, acc)
	c := e.CommitteeInvoker(nativehashes.PolicyContract)

	// Activate all hardforks up to Huyao.
	for e.Chain.BlockHeight() < 8 {
		e.AddNewBlock(t)
	}
	h := bc.BlockHeight()
	require.False(t, bc.IsHardforkEnabled(new(config.HFJackalope), h))

	// Activate Iara and Jackalope.
	c.Invoke(t, stackitem.Null{}, "activateHardfork", config.HFIara.String(), 1)
	c.Invoke(t, stackitem.Null{}, "activateHardfork", config.HFJackalope.String(), 1)
	e.AddNewBlock(t)
	h = bc.BlockHeight()

	// Restart blockchain with the same DB, check hardforks were properly initialized.
	bc.Close()
	s, _ = store.NewLevelDBForTestingWithPath(t, path)
	bc, _ = chain.NewSingleWithCustomConfigAndStore(t, cfg, s, true)
	require.Equal(t, h, bc.BlockHeight())
	require.False(t, bc.IsHardforkEnabled(new(config.HFJackalope), h-1))
	require.True(t, bc.IsHardforkEnabled(new(config.HFJackalope), h))
	require.True(t, bc.IsHardforkEnabled(new(config.HFJackalope), h+1))
}

func TestPolicy_ActivateHardfork_ShutdownOnUnknownHardfork(t *testing.T) {
	cfg := func(c *config.Blockchain) {
		c.Hardforks = map[string]uint32{
			config.HFHuyao.String(): 0,
		}
	}
	bc, acc := chain.NewSingleWithCustomConfig(t, cfg)
	e := neotest.NewExecutor(t, bc, acc, acc)
	c := e.CommitteeInvoker(nativehashes.PolicyContract)

	// Activate some unknown hardfork and ensure block addition fails.
	tx := c.PrepareInvoke(t, "activateHardfork", "HFUnknown", 1)
	b := e.NewUnsignedBlock(t, tx)
	e.SignBlock(b)
	require.ErrorIs(t, e.Chain.AddBlock(b), native.ErrUnknownHardfork)
}

func TestPolicy_WhitelistFeeNestedCalls(t *testing.T) {
	const (
		callerFee = 1_0000_0000
		calleeFee = 2_0000_0000
	)
	check := func(t *testing.T, callT bool, calls int) {
		bc, acc := chain.NewSingleWithCustomConfig(t, func(c *config.Blockchain) {
			c.Hardforks = map[string]uint32{
				config.HFFaun.String(): 0,
			}
		})
		e := neotest.NewExecutor(t, bc, acc, acc)
		p := e.CommitteeInvoker(nativehashes.PolicyContract)

		callee := neotest.CompileSource(t, e.Validator.ScriptHash(), strings.NewReader(`package callee
					func Foo() {
						_ = 1
					}`), &compiler.Options{Name: "callee"})
		e.DeployContract(t, callee, nil)

		var hStr strings.Builder
		for _, b := range callee.Hash.BytesBE() {
			fmt.Fprintf(&hStr, "\\x%02x", b)
		}
		imp, call := "github.com/nspcc-dev/neo-go/pkg/interop", `contract.Call(interop.Hash160(hash), "foo", contract.All)`
		if callT {
			imp, call = "github.com/nspcc-dev/neo-go/pkg/interop/neogointernal", `neogointernal.CallWithTokenNoRet(hash, "foo", int(contract.All))`
		}
		src := fmt.Sprintf(`package caller
					import (
						%q
						"github.com/nspcc-dev/neo-go/pkg/interop/contract"
					)
					const hash = "%s"
					func Main() {
						%s
					}`, imp, hStr.String(), strings.Repeat(call+"\n", calls))
		caller := neotest.CompileSource(t, e.Validator.ScriptHash(), strings.NewReader(src), &compiler.Options{
			Name:        "caller",
			Permissions: []manifest.Permission{*manifest.NewPermission(manifest.PermissionWildcard)},
		})
		e.DeployContract(t, caller, nil)
		callerInvoker := e.NewInvoker(caller.Hash, e.Committee)

		p.Invoke(t, stackitem.Null{}, "setWhitelistFeeContract", caller.Hash, "main", 0, callerFee)
		p.Invoke(t, stackitem.Null{}, "setWhitelistFeeContract", callee.Hash, "foo", 0, 0)

		free := e.GetTxExecResult(t, callerInvoker.Invoke(t, stackitem.Null{}, "main")).GasConsumed

		p.Invoke(t, stackitem.Null{}, "setWhitelistFeeContract", callee.Hash, "foo", 0, calleeFee)
		paid := e.GetTxExecResult(t, callerInvoker.Invoke(t, stackitem.Null{}, "main")).GasConsumed
		require.Equal(t, int64(calls*calleeFee), paid-free)

		callerInvoker.InvokeWithFeeFail(t, "GAS limit exceeded executing whitelisted contract", callerFee+calleeFee/2, "main")
	}
	for _, callT := range []bool{false, true} {
		for _, calls := range []int{1, 2} {
			t.Run(fmt.Sprintf("CALLT=%t, calls=%d", callT, calls), func(t *testing.T) {
				check(t, callT, calls)
			})
		}
	}
}

func TestPolicy_BlockUnblockEvents(t *testing.T) {
	check := func(t *testing.T, enableIara bool) {
		c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
			cfg.Hardforks = map[string]uint32{
				config.HFHuyao.String(): 0,
			}
		})
		if enableIara {
			c.ScheduleHardforks(t, map[config.Hardfork]uint32{
				config.HFIara: c.Chain.BlockHeight() + 2,
			})
			c.AddNewBlock(t)
		}
		require.Equal(t, enableIara, c.Chain.IsHardforkEnabled(new(config.HFIara), c.Chain.BlockHeight()))

		e := c.Executor
		committeeInvoker := c.WithSigners(c.Committee)
		unlucky := util.Uint160{1, 2, 3}

		checkEvent := func(t *testing.T, h util.Uint256, name string, acc util.Uint160) {
			var expected []state.NotificationEvent
			if enableIara {
				expected = []state.NotificationEvent{{
					ScriptHash: nativehashes.PolicyContract,
					Name:       name,
					Item:       stackitem.NewArray([]stackitem.Item{stackitem.NewByteArray(acc.BytesBE())}),
				}}
			}
			e.CheckTxNotificationEvents(t, h, expected)
		}

		// Block new account.
		h := committeeInvoker.Invoke(t, true, "blockAccount", unlucky)
		checkEvent(t, h, "AccountBlocked", unlucky)

		// Block already blocked account: no event.
		h = committeeInvoker.Invoke(t, false, "blockAccount", unlucky)
		e.CheckTxNotificationEvents(t, h, nil)

		// Unblock blocked account.
		h = committeeInvoker.Invoke(t, true, "unblockAccount", unlucky)
		checkEvent(t, h, "AccountUnblocked", unlucky)

		// Unblock not-blocked account: no event.
		h = committeeInvoker.Invoke(t, false, "unblockAccount", unlucky)
		e.CheckTxNotificationEvents(t, h, nil)

		// Deferred vote-revocation path (voter with NEO + unclaimed GAS).
		voter := c.NewAccount(t, 1001_0000_0000)
		candidate := c.NewAccount(t, 1)
		pub := candidate.(neotest.SingleSigner).Account().PublicKey()

		e.ValidatorInvoker(nativehashes.NeoToken).Invoke(t, true, "transfer", e.Validator.ScriptHash(), voter.ScriptHash(), 1_000, nil)
		c.NewInvoker(nativehashes.GasToken, voter, candidate).Invoke(t, true, "transfer", voter.ScriptHash(), nativehashes.NeoToken, 1000*native.GASFactor, pub.Bytes())
		c.NewInvoker(nativehashes.NeoToken, voter).Invoke(t, true, "vote", voter.ScriptHash(), pub.Bytes())
		e.GenerateNewBlocks(t, 5)

		unclaimed, err := e.Chain.CalculateClaimable(voter.ScriptHash(), e.Chain.BlockHeight()+1)
		require.NoError(t, err)
		h = committeeInvoker.Invoke(t, true, "blockAccount", voter.ScriptHash())
		expected := []state.NotificationEvent{
			{
				ScriptHash: nativehashes.NeoToken,
				Name:       "Vote",
				Item: stackitem.NewArray([]stackitem.Item{
					stackitem.Make(voter.ScriptHash()),
					stackitem.Make(pub.Bytes()),
					stackitem.Null{},
					stackitem.Make(1_000),
				}),
			},
			{
				ScriptHash: nativehashes.GasToken,
				Name:       "Transfer",
				Item: stackitem.NewArray([]stackitem.Item{
					stackitem.Null{},
					stackitem.Make(nativehashes.Treasury),
					stackitem.Make(unclaimed),
				}),
			},
		}
		if enableIara {
			expected = append(expected, state.NotificationEvent{
				ScriptHash: nativehashes.PolicyContract,
				Name:       "AccountBlocked",
				Item:       stackitem.NewArray([]stackitem.Item{stackitem.NewByteArray(voter.ScriptHash().BytesBE())}),
			})
		}
		e.CheckTxNotificationEvents(t, h, expected)

		h = committeeInvoker.Invoke(t, true, "unblockAccount", voter.ScriptHash())
		checkEvent(t, h, "AccountUnblocked", voter.ScriptHash())
	}

	t.Run("pre-Iara", func(t *testing.T) {
		check(t, false)
	})
	t.Run("post-Iara", func(t *testing.T) {
		check(t, true)
	})
}

func TestPolicy_UnblockAccountCallFlags(t *testing.T) {
	check := func(t *testing.T, enableIara bool) {
		c := newCustomNativeClient(t, nativenames.Policy, func(cfg *config.Blockchain) {
			cfg.Hardforks = map[string]uint32{
				config.HFHuyao.String(): 0,
			}
		})
		if enableIara {
			c.ScheduleHardforks(t, map[config.Hardfork]uint32{
				config.HFIara: c.Chain.BlockHeight() + 2,
			})
			c.AddNewBlock(t)
		}
		require.Equal(t, enableIara, c.Chain.IsHardforkEnabled(new(config.HFIara), c.Chain.BlockHeight()))

		committeeInvoker := c.WithSigners(c.Committee)
		unlucky := util.Uint160{1, 2, 3}
		committeeInvoker.Invoke(t, true, "blockAccount", unlucky)

		unblockScript := func(flags callflag.CallFlag) []byte {
			w := io.NewBufBinWriter()
			emit.AppCall(w.BinWriter, nativehashes.PolicyContract, "unblockAccount", flags, unlucky)
			require.NoError(t, w.Err)
			return w.Bytes()
		}

		if !enableIara {
			committeeInvoker.InvokeScriptCheckHALT(t, unblockScript(callflag.States), committeeInvoker.Signers, stackitem.NewBool(true))
			committeeInvoker.Invoke(t, false, "isBlocked", unlucky)
			return
		}

		committeeInvoker.InvokeScriptCheckFAULT(t, unblockScript(callflag.States), committeeInvoker.Signers, "missing call flags for native")
		committeeInvoker.Invoke(t, true, "isBlocked", unlucky)

		h := committeeInvoker.InvokeScriptCheckHALT(t, unblockScript(callflag.States|callflag.AllowNotify), committeeInvoker.Signers, stackitem.NewBool(true))
		c.CheckTxNotificationEvents(t, h, []state.NotificationEvent{{
			ScriptHash: nativehashes.PolicyContract,
			Name:       "AccountUnblocked",
			Item:       stackitem.NewArray([]stackitem.Item{stackitem.NewByteArray(unlucky.BytesBE())}),
		}})
		committeeInvoker.Invoke(t, false, "isBlocked", unlucky)
	}

	t.Run("pre-Iara", func(t *testing.T) {
		check(t, false)
	})
	t.Run("post-Iara", func(t *testing.T) {
		check(t, true)
	})
}
