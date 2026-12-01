package benchmarks

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/config"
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

// --- NeoToken.Transfer ---

// dataPagesOffset leaves the first four BoltDB pages warm.
var dataPagesOffset = int64(4 * os.Getpagesize())

func genNEOTransferFromDisk(t *testing.T, nopNs float64) float64 {
	const amount = 1
	ns := measureNsPerOp(t, func(b *testing.B) {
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
		ic.Tx.Signers = []transaction.Signer{{Account: from, Scopes: transaction.Global}}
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
