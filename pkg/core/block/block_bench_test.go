package block

import (
	"strconv"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
)

func BenchmarkBlock_ComputeMerkleRoot(t *testing.B) {
	for _, n := range []int{1, 10, 100, 1000, 5000} {
		b := New(false)
		b.Transactions = make([]*transaction.Transaction, n)
		for i := range b.Transactions {
			b.Transactions[i] = transaction.New([]byte{byte(i), byte(i >> 8)}, 0)
			b.Transactions[i].Nonce = uint32(i)
			_ = b.Transactions[i].Hash()
		}
		t.Run(strconv.Itoa(n), func(t *testing.B) {
			t.ReportAllocs()
			for t.Loop() {
				_ = b.ComputeMerkleRoot()
			}
		})
	}
}
