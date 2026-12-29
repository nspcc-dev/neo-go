package state

import (
	"fmt"
	"math/big"
	"math/rand/v2"
	"testing"

	"github.com/nspcc-dev/neo-go/internal/random"
	"github.com/nspcc-dev/neo-go/internal/testserdes"
	"github.com/nspcc-dev/neo-go/pkg/util"
	"github.com/stretchr/testify/require"
)

func TestTokenTransferLog_Append17(t *testing.T) {
	r := rand.New(rand.NewPCG(42, 100500))
	expected := []*NEP17Transfer{
		random17Transfer(r),
		random17Transfer(r),
		random17Transfer(r),
		random17Transfer(r),
	}

	lg := new(TokenTransferLog)
	for _, tr := range expected {
		require.NoError(t, lg.Append(tr))
	}

	require.Equal(t, len(expected), lg.Size())

	i := len(expected) - 1
	cont, err := lg.ForEachNEP17(func(tr *NEP17Transfer) (bool, error) {
		require.Equal(t, expected[i], tr)
		i--
		return true, nil
	})
	require.NoError(t, err)
	require.True(t, cont)
}

func TestTokenTransferLog_Append(t *testing.T) {
	r := rand.New(rand.NewPCG(42, 100500))
	expected := []*NEP11Transfer{
		random11Transfer(r),
		random11Transfer(r),
		random11Transfer(r),
		random11Transfer(r),
	}

	lg := new(TokenTransferLog)
	for _, tr := range expected {
		require.NoError(t, lg.Append(tr))
	}

	require.Equal(t, len(expected), lg.Size())

	i := len(expected) - 1
	cont, err := lg.ForEachNEP11(func(tr *NEP11Transfer) (bool, error) {
		require.Equal(t, expected[i], tr)
		i--
		return true, nil
	})
	require.NoError(t, err)
	require.True(t, cont)
}

func BenchmarkTokenTransferLog_Append(b *testing.B) {
	r := rand.New(rand.NewPCG(42, 100500))
	ts := make([]*NEP17Transfer, TokenTransferBatchSize)
	for i := range ts {
		ts[i] = random17Transfer(r)
	}

	lg := new(TokenTransferLog)
	b.ReportAllocs()
	for b.Loop() {
		for _, tr := range ts {
			err := lg.Append(tr)
			if err != nil {
				b.FailNow()
			}
		}
	}
}

func TestNEP17Transfer_DecodeBinary(t *testing.T) {
	expected := &NEP17Transfer{
		Asset:        123,
		Counterparty: util.Uint160{5, 6, 7},
		Amount:       big.NewInt(42),
		Block:        12345,
		Received:     true,
		Timestamp:    54321,
		Tx:           util.Uint256{8, 5, 3},
	}

	testserdes.EncodeDecodeBinary(t, expected, new(NEP17Transfer))
}

func TestNEP11Transfer_DecodeBinary(t *testing.T) {
	expected := &NEP11Transfer{
		NEP17Transfer: NEP17Transfer{
			Asset:        123,
			Counterparty: util.Uint160{5, 6, 7},
			Amount:       big.NewInt(42),
			Block:        12345,
			Received:     true,
			Timestamp:    54321,
			Tx:           util.Uint256{8, 5, 3},
		},
		ID: []byte{42, 42, 42},
	}

	testserdes.EncodeDecodeBinary(t, expected, new(NEP11Transfer))
}

func TestNEP17Transfer_Direction(t *testing.T) {
	for _, tc := range []struct {
		amount   int64
		received bool
		encoded  []byte // Amount with its length.
	}{
		{amount: 1, received: true, encoded: []byte{1, 1}},
		{amount: -1, received: false, encoded: []byte{1, 0xff}},
		{amount: 0, received: true, encoded: []byte{1, 0}},
		{amount: 0, received: false, encoded: []byte{0}},
	} {
		t.Run(fmt.Sprintf("%d, received=%t", tc.amount, tc.received), func(t *testing.T) {
			expected := &NEP17Transfer{Amount: big.NewInt(tc.amount), Received: tc.received}
			data, err := testserdes.EncodeBinary(expected)
			require.NoError(t, err)
			require.Equal(t, tc.encoded, data[len(data)-len(tc.encoded):])

			actual := new(NEP17Transfer)
			require.NoError(t, testserdes.DecodeBinary(data, actual))
			require.Equal(t, tc.received, actual.Received)
			require.Zero(t, expected.Amount.Cmp(actual.Amount))
		})
	}
}

func random17Transfer(r *rand.Rand) *NEP17Transfer {
	amount := big.NewInt(int64(r.Uint64()))
	return &NEP17Transfer{
		Amount:       amount,
		Block:        r.Uint32(),
		Received:     amount.Sign() > 0,
		Asset:        int32(random.Int(10, 10000000)),
		Counterparty: random.Uint160(),
		Tx:           random.Uint256(),
	}
}

func random11Transfer(r *rand.Rand) *NEP11Transfer {
	amount := big.NewInt(int64(r.Uint64()))
	return &NEP11Transfer{
		NEP17Transfer: NEP17Transfer{
			Amount:       amount,
			Block:        r.Uint32(),
			Received:     amount.Sign() > 0,
			Asset:        int32(random.Int(10, 10000000)),
			Counterparty: random.Uint160(),
			Tx:           random.Uint256(),
		},
		ID: random.Uint256().BytesBE(),
	}
}
