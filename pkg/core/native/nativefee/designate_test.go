package nativefee

import (
	"encoding/binary"
	"slices"
	"testing"

	"github.com/nspcc-dev/neo-go/internal/feebench"
	"github.com/nspcc-dev/neo-go/pkg/core/native"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	"github.com/nspcc-dev/neo-go/pkg/core/native/noderoles"
	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
)

func genDesignateGetDesignatedByRole(t *testing.T, nopNs float64) []feebench.Sample {
	samples := []feebench.Sample{measureGetDesignateByRoleSimple(t, nopNs)}
	samples = append(samples, feebench.Execute(1, 32, func(nodeCount int) feebench.Sample {
		return measureGetDesignateByRole(t, nopNs, nodeCount)
	})...)
	return append(samples, measureGetDesignateByRole(t, nopNs, 32)) // include 32 explicitly because Execute stops at 25
}

func measureGetDesignateByRole(t *testing.T, nopNs float64, nodeCount int) feebench.Sample {
	// Cycle through more keys than the 1024-entry public key cache can hold.
	caseCount := (1024+nodeCount-1)/nodeCount + 1
	cases := make([]native.NodeList, caseCount)
	for i := range cases {
		cases[i] = make(native.NodeList, nodeCount)
		for j := range cases[i] {
			key, err := keys.NewPrivateKey()
			require.NoError(t, err)
			cases[i][j] = key.PublicKey()
		}
		slices.SortFunc(cases[i], (*keys.PublicKey).Cmp)
	}

	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.Designation)
		ic.VM.LoadScript(nil)
		designate, ok := md.GetMethod("designateAsRole", 2)
		require.True(b, ok)
		getDesignate, ok := md.GetMethod("getDesignatedByRole", 2)
		require.True(b, ok)
		role := stackitem.Make(int(noderoles.Oracle))
		key, err := keys.NewPrivateKey()
		require.NoError(b, err)
		nodes, err := native.NodeList{key.PublicKey()}.ToStackItem()
		require.NoError(b, err)
		// Keep the cached assignment newer than the historical query.
		designate.Func(ic, []stackitem.Item{role, nodes})
		ic.Notifications = nil
		storageKey := make([]byte, 5)
		storageKey[0] = byte(noderoles.Oracle)
		binary.BigEndian.PutUint32(storageKey[1:], ic.Block.Index)
		args := []stackitem.Item{role, stackitem.Make(ic.Block.Index)}
		base := ic.DAO
		i := 0
		for b.Loop() {
			b.StopTimer()
			ic.DAO = base.GetPrivate()
			// Keep one historical record without warming the public key cache.
			require.NoError(b, ic.DAO.PutStorageConvertible(md.ID, storageKey, &cases[i]))
			b.StartTimer()

			getDesignate.Func(ic, args)
			i++
			i %= caseCount
		}
	})
	return feebench.Sample{Deps: []int{nodeCount}, Value: ns / nopNs}
}

func measureGetDesignateByRoleSimple(t *testing.T, nopNs float64) feebench.Sample {
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.Designation)
		ic.VM.LoadScript(nil)
		designate, ok := md.GetMethod("designateAsRole", 2)
		require.True(b, ok)
		getDesignate, ok := md.GetMethod("getDesignatedByRole", 2)
		require.True(b, ok)
		role := stackitem.Make(int(noderoles.Oracle))
		key, err := keys.NewPrivateKey()
		require.NoError(b, err)
		nodes, err := native.NodeList{key.PublicKey()}.ToStackItem()
		require.NoError(b, err)
		designate.Func(ic, []stackitem.Item{role, nodes})

		// Query before the first designation to force an empty historical lookup.
		args := []stackitem.Item{role, stackitem.Make(ic.Block.Index)}
		for b.Loop() {
			getDesignate.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{0}, Value: ns / nopNs}
}

func genDesignateAsRoleOldNodeCount(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(0, 32, func(nodeCount int) feebench.Sample {
		return measureDesignateAsRole(t, nopNs, nodeCount, 1)
	})
}

func genDesignateAsRoleNewNodeCount(t *testing.T, nopNs float64) []feebench.Sample {
	samples := feebench.Execute(1, 32, func(nodeCount int) feebench.Sample {
		return measureDesignateAsRole(t, nopNs, 1, nodeCount)
	})
	return append(samples, measureDesignateAsRole(t, nopNs, 1, 32)) // include 32 explicitly because Execute stops at 25
}

func measureDesignateAsRole(t *testing.T, nopNs float64, oldNodeCount int, newNodeCount int) feebench.Sample {
	keysPerCase := oldNodeCount + newNodeCount
	// Other cases must evict both lists from the 1024-entry public key cache.
	caseCount := (1024+keysPerCase-1)/keysPerCase + 1
	role := stackitem.Make(int(noderoles.Oracle))
	cases := make([]struct {
		old  native.NodeList
		args []stackitem.Item
	}, caseCount)
	for i := range cases {
		pubs := make(native.NodeList, keysPerCase)
		for j := range pubs {
			key, err := keys.NewPrivateKey()
			require.NoError(t, err)
			pubs[j] = key.PublicKey()
		}
		cases[i].old = pubs[:oldNodeCount]
		slices.SortFunc(cases[i].old, (*keys.PublicKey).Cmp)
		nodes, err := pubs[oldNodeCount:].ToStackItem()
		require.NoError(t, err)
		cases[i].args = []stackitem.Item{role, nodes}
	}

	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.Designation)
		ic.VM.LoadScript(nil)
		designate, ok := md.GetMethod("designateAsRole", 2)
		require.True(b, ok)
		key := make([]byte, 5)
		key[0] = byte(noderoles.Oracle)
		binary.BigEndian.PutUint32(key[1:], ic.Block.Index)
		base := ic.DAO
		i := 0
		for b.Loop() {
			b.StopTimer()
			ic.DAO = base.GetPrivate()
			ic.DAO.GetRWCache(md.ID)
			if oldNodeCount != 0 {
				require.NoError(b, ic.DAO.PutStorageConvertible(md.ID, key, &cases[i].old))
			}
			ic.Notifications = nil
			b.StartTimer()

			designate.Func(ic, cases[i].args)
			i++
			i %= caseCount
		}
	})
	return feebench.Sample{Deps: []int{oldNodeCount, newNodeCount}, Value: ns / nopNs}
}
