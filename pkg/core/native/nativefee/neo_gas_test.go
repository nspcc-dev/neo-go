package nativefee

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/nspcc-dev/neo-go/internal/feebench"
	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	"github.com/nspcc-dev/neo-go/pkg/core/storage"
	"github.com/nspcc-dev/neo-go/pkg/core/storage/dbconfig"
	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
	"github.com/nspcc-dev/neo-go/pkg/neotest"
	"github.com/nspcc-dev/neo-go/pkg/neotest/chain"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/callflag"
	"github.com/nspcc-dev/neo-go/pkg/util"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// dataPagesOffset is the offset from which BoltDB pages are evicted in the
// benchmark DB. The first four pages, including meta and neighboring pages, stay hot.
var dataPagesOffset = int64(4 * os.Getpagesize())

// --- NEP17.Symbol ---

func genNEP17Symbol(t *testing.T, nopNs float64) float64 {
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.Gas)
		ic.VM.LoadScript(nil)
		method, ok := md.GetMethod("symbol", 0)
		require.True(b, ok)
		for b.Loop() {
			method.Func(ic, nil)
		}
	})
	return ns / nopNs
}

// --- NEP17.Decimals ---

func genNEP17Decimals(t *testing.T, nopNs float64) float64 {
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.Gas)
		ic.VM.LoadScript(nil)
		method, ok := md.GetMethod("decimals", 0)
		require.True(b, ok)
		for b.Loop() {
			method.Func(ic, nil)
		}
	})
	return ns / nopNs
}

// --- GasToken.Transfer ---

func genGASTransferFromDisk(t *testing.T, nopNs float64) float64 {
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		dbPath, ic, method, args := prepareGASTransfer(b, nil)
		estack := ic.VM.Estack()
		base := ic.DAO
		for b.Loop() {
			b.StopTimer()
			// Discard the previous transfer's writes to reuse the original balances.
			ic.DAO = base.GetPrivate()
			ic.Notifications = nil
			if err := dropPageCache(dbPath, dataPagesOffset); err != nil {
				t.Errorf("dropPageCache: %v", err)
				b.FailNow()
			}
			b.StartTimer()

			method.DeferrableFunc(ic, args, estack.PushItem)

			b.StopTimer()
			require.Equal(b, 1, estack.Len())
			require.True(b, estack.Pop().Bool())
			b.StartTimer()
		}
	})
	return ns / nopNs
}

// prepareGASTransfer shares the on-disk fixture with the cache diagnostic.
// wrapStore, if provided, wraps the reopened store before creating the chain.
func prepareGASTransfer(t testing.TB, wrapStore func(storage.Store) storage.Store) (string, *interop.Context, interop.HFSpecificMethodAndPrice, []stackitem.Item) {
	const (
		amount       = 1_00000000
		accountCount = 1 << 18
	)
	dbPath := filepath.Join(t.TempDir(), "chain.bolt")
	st, err := storage.NewBoltDBStore(dbconfig.BoltDBOptions{FilePath: dbPath})
	require.NoError(t, err)
	options := &chain.Options{
		Store:   st,
		SkipRun: true,
		BlockchainConfigHook: func(c *config.Blockchain) {
			c.Hardforks = map[string]uint32{config.HFHuyao.String(): 0}
		},
		Logger: zap.NewNop(),
	}
	bc, validator := chain.NewSingleWithOptions(t, options)
	go bc.Run()
	closeChain := sync.OnceFunc(bc.Close)
	t.Cleanup(closeChain)
	e := neotest.NewExecutor(t, bc, validator, validator)
	accounts := e.NewAccounts(t, accountCount, 2*amount)
	// Use the smallest and largest account keys for the transfer.
	from, to := accounts[0].ScriptHash(), accounts[0].ScriptHash()
	for _, account := range accounts[1:] {
		hash := account.ScriptHash()
		if hash.Compare(from) < 0 {
			from = hash
		}
		if hash.Compare(to) > 0 {
			to = hash
		}
	}
	// Persist the funded accounts and reopen with a fresh storage cache.
	closeChain()
	st, err = storage.NewBoltDBStore(dbconfig.BoltDBOptions{FilePath: dbPath})
	require.NoError(t, err)
	options.Store = st
	if wrapStore != nil {
		options.Store = wrapStore(st)
	}
	options.SkipRun = false
	bc, _ = chain.NewSingleWithOptions(t, options)
	_, ic, md := newNativeContextForChain(t, bc, nativenames.Gas)
	ic.Tx = &transaction.Transaction{
		Signers: []transaction.Signer{{Account: from, Scopes: transaction.Global}},
	}
	method, ok := md.GetMethod("transfer", 4)
	require.True(t, ok)
	ic.VM.LoadNEFMethod(&md.NEF, &md.Manifest, util.Uint160{}, md.Hash, callflag.All,
		true, method.MD.Offset, -1, nil, nil, false)
	args := []stackitem.Item{
		stackitem.NewByteArray(from.BytesBE()),
		stackitem.NewByteArray(to.BytesBE()),
		stackitem.Make(amount),
		stackitem.Null{},
	}
	return dbPath, ic, method, args
}

// --- NeoToken.Transfer ---

func genNEOTransferFromDisk(t *testing.T, nopNs float64) float64 {
	const amount = 1
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		dbPath := filepath.Join(b.TempDir(), "chain.bolt")
		st, err := storage.NewBoltDBStore(dbconfig.BoltDBOptions{FilePath: dbPath})
		require.NoError(b, err)
		options := &chain.Options{
			Store:   st,
			SkipRun: true,
			BlockchainConfigHook: func(c *config.Blockchain) {
				c.Hardforks = map[string]uint32{config.HFHuyao.String(): 0}
			},
			Logger: zap.NewNop(),
		}
		bc, validator := chain.NewSingleWithOptions(b, options)
		go bc.Run()
		closeChain := sync.OnceFunc(bc.Close)
		b.Cleanup(closeChain)
		e := neotest.NewExecutor(b, bc, validator, validator)
		neo := e.ValidatorInvoker(e.NativeHash(b, nativenames.Neo))
		voters := []neotest.Signer{e.NewAccount(b), e.NewAccount(b)}
		for _, voter := range voters {
			candidate := e.NewAccount(b, 2000_0000_0000)
			pub := candidate.(neotest.SingleSigner).Account().PublicKey().Bytes()
			neo.Invoke(b, true, "transfer", validator.ScriptHash(), voter.ScriptHash(), 1_000_000, nil)
			neo.WithSigners(candidate).Invoke(b, true, "registerCandidate", pub)
			neo.WithSigners(voter).Invoke(b, true, "vote", voter.ScriptHash(), pub)
		}
		e.AddNewBlock(b)
		from, to := voters[0].ScriptHash(), voters[1].ScriptHash()

		// Persist the account and voting states, then discard the in-memory cache.
		closeChain()
		st, err = storage.NewBoltDBStore(dbconfig.BoltDBOptions{FilePath: dbPath})
		require.NoError(b, err)
		options.Store = st
		options.SkipRun = false
		bc, _ = chain.NewSingleWithOptions(b, options)
		_, ic, md := newNativeContextForChain(b, bc, nativenames.Neo)
		ic.Tx = &transaction.Transaction{
			Signers: []transaction.Signer{{Account: from, Scopes: transaction.Global}},
		}
		method, ok := md.GetMethod("transfer", 4)
		require.True(b, ok)
		ic.VM.LoadNEFMethod(&md.NEF, &md.Manifest, util.Uint160{}, md.Hash, callflag.All,
			true, method.MD.Offset, -1, nil, nil, false)

		args := []stackitem.Item{
			stackitem.NewByteArray(from.BytesBE()),
			stackitem.NewByteArray(to.BytesBE()),
			stackitem.Make(amount),
			stackitem.Null{},
		}
		estack := ic.VM.Estack()
		base := ic.DAO
		for b.Loop() {
			b.StopTimer()
			ic.DAO = base.GetPrivate()
			ic.Notifications = nil
			if err := dropPageCache(dbPath, dataPagesOffset); err != nil {
				t.Errorf("dropPageCache: %v", err)
				b.FailNow()
			}
			b.StartTimer()

			method.DeferrableFunc(ic, args, estack.PushItem)

			b.StopTimer()
			require.Equal(b, 1, estack.Len())
			require.True(b, estack.Pop().Bool())
			b.StartTimer()
		}
	})
	return ns / nopNs
}
