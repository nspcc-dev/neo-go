package rolemgmt

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/core/native/noderoles"
	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
	"github.com/nspcc-dev/neo-go/pkg/neorpc/result"
	"github.com/nspcc-dev/neo-go/pkg/util"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
)

type testAct struct {
	err error
	res *result.Invoke
	tx  *transaction.Transaction
	txh util.Uint256
	vub uint32
}

func (t *testAct) Call(contract util.Uint160, operation string, params ...any) (*result.Invoke, error) {
	return t.res, t.err
}
func (t *testAct) MakeCall(contract util.Uint160, method string, params ...any) (*transaction.Transaction, error) {
	return t.tx, t.err
}
func (t *testAct) MakeUnsignedCall(contract util.Uint160, method string, attrs []transaction.Attribute, params ...any) (*transaction.Transaction, error) {
	return t.tx, t.err
}
func (t *testAct) SendCall(contract util.Uint160, method string, params ...any) (util.Uint256, uint32, error) {
	return t.txh, t.vub, t.err
}

func TestReaderGetDesignatedByRole(t *testing.T) {
	ta := new(testAct)
	rc := NewReader(ta)

	ta.err = errors.New("")
	_, err := rc.GetDesignatedByRole(noderoles.Oracle, 0)
	require.Error(t, err)

	ta.err = nil
	ta.res = &result.Invoke{
		State: "HALT",
		Stack: []stackitem.Item{
			stackitem.Make(100500),
		},
	}
	_, err = rc.GetDesignatedByRole(noderoles.Oracle, 0)
	require.Error(t, err)

	ta.res = &result.Invoke{
		State: "HALT",
		Stack: []stackitem.Item{
			stackitem.Null{},
		},
	}
	_, err = rc.GetDesignatedByRole(noderoles.Oracle, 0)
	require.Error(t, err)

	ta.res = &result.Invoke{
		State: "HALT",
		Stack: []stackitem.Item{
			stackitem.Make([]stackitem.Item{}),
		},
	}
	nodes, err := rc.GetDesignatedByRole(noderoles.Oracle, 0)
	require.NoError(t, err)
	require.NotNil(t, nodes)
	require.Equal(t, 0, len(nodes))

	ta.res = &result.Invoke{
		State: "HALT",
		Stack: []stackitem.Item{
			stackitem.Make([]stackitem.Item{stackitem.Null{}}),
		},
	}
	_, err = rc.GetDesignatedByRole(noderoles.Oracle, 0)
	require.Error(t, err)

	ta.res = &result.Invoke{
		State: "HALT",
		Stack: []stackitem.Item{
			stackitem.Make([]stackitem.Item{stackitem.Make(42)}),
		},
	}
	_, err = rc.GetDesignatedByRole(noderoles.Oracle, 0)
	require.Error(t, err)

	k, err := keys.NewPrivateKey()
	require.NoError(t, err)
	ta.res = &result.Invoke{
		State: "HALT",
		Stack: []stackitem.Item{
			stackitem.Make([]stackitem.Item{stackitem.Make(k.PublicKey().Bytes())}),
		},
	}
	nodes, err = rc.GetDesignatedByRole(noderoles.Oracle, 0)
	require.NoError(t, err)
	require.NotNil(t, nodes)
	require.Equal(t, 1, len(nodes))
	require.Equal(t, k.PublicKey(), nodes[0])
}

func TestDesignateAsRole(t *testing.T) {
	ta := new(testAct)
	rc := New(ta)

	k, err := keys.NewPrivateKey()
	require.NoError(t, err)
	ks := keys.PublicKeys{k.PublicKey()}

	ta.err = errors.New("")
	_, _, err = rc.DesignateAsRole(noderoles.Oracle, ks)
	require.Error(t, err)

	ta.err = nil
	ta.txh = util.Uint256{1, 2, 3}
	ta.vub = 42
	h, vub, err := rc.DesignateAsRole(noderoles.Oracle, ks)
	require.NoError(t, err)
	require.Equal(t, ta.txh, h)
	require.Equal(t, ta.vub, vub)
}

func TestDesignateAsRoleTransaction(t *testing.T) {
	ta := new(testAct)
	rc := New(ta)

	k, err := keys.NewPrivateKey()
	require.NoError(t, err)
	ks := keys.PublicKeys{k.PublicKey()}

	for _, fun := range []func(r noderoles.Role, pubs keys.PublicKeys) (*transaction.Transaction, error){
		rc.DesignateAsRoleTransaction,
		rc.DesignateAsRoleUnsigned,
	} {
		ta.err = errors.New("")
		_, err := fun(noderoles.P2PNotary, ks)
		require.Error(t, err)

		ta.err = nil
		ta.tx = &transaction.Transaction{Nonce: 100500, ValidUntilBlock: 42}
		tx, err := fun(noderoles.P2PNotary, ks)
		require.NoError(t, err)
		require.Equal(t, ta.tx, tx)
	}
}

func TestDesignationEvent_FromStackItem(t *testing.T) {
	k1, err := keys.NewPrivateKey()
	require.NoError(t, err)
	k2, err := keys.NewPrivateKey()
	require.NoError(t, err)
	k3, err := keys.NewPrivateKey()
	require.NoError(t, err)

	tests := []struct {
		name        string
		items       []stackitem.Item
		expectedErr error
		expected    DesignationEvent
	}{
		{
			name:        "wrong number of parameters: 1",
			items:       []stackitem.Item{stackitem.Make(4)},
			expectedErr: errors.New("wrong number of event parameters: 1"),
		},
		{
			name:        "wrong number of parameters: 3",
			items:       []stackitem.Item{stackitem.Make(4), stackitem.Make(123), stackitem.NewArray(nil)},
			expectedErr: errors.New("wrong number of event parameters: 3"),
		},
		{
			name: "wrong number of parameters: 5",
			items: []stackitem.Item{
				stackitem.Make(4),
				stackitem.Make(123),
				stackitem.NewArray(nil),
				stackitem.NewArray(nil),
				stackitem.Make(0),
			},
			expectedErr: errors.New("wrong number of event parameters: 5"),
		},
		{
			name:        "role overflow",
			items:       []stackitem.Item{stackitem.Make(256), stackitem.Make(1)},
			expectedErr: fmt.Errorf("role overflow: %d > %d", 256, math.MaxUint8),
		},
		{
			name:        "blockIndex overflow",
			items:       []stackitem.Item{stackitem.Make(4), stackitem.Make(math.MaxUint32 + 1)},
			expectedErr: fmt.Errorf("blockIndex overflow: %d > %d", int64(math.MaxUint32)+1, math.MaxUint32),
		},
		{
			name: "nil old keys",
			items: []stackitem.Item{
				stackitem.Make(4),
				stackitem.Make(123),
				nil,
				stackitem.NewArray(nil),
			},
			expectedErr: errors.New("invalid old keys: nil item"),
		},
		{
			name: "non-array old keys",
			items: []stackitem.Item{
				stackitem.Make(4),
				stackitem.Make(123),
				stackitem.Make(42),
				stackitem.NewArray(nil),
			},
			expectedErr: errors.New("invalid old keys: not an array"),
		},
		{
			name: "null old keys",
			items: []stackitem.Item{
				stackitem.Make(4),
				stackitem.Make(123),
				stackitem.Null{},
				stackitem.NewArray(nil),
			},
			expectedErr: errors.New("invalid old keys: not an array"),
		},
		{
			name: "non-array new keys",
			items: []stackitem.Item{
				stackitem.Make(4),
				stackitem.Make(123),
				stackitem.NewArray(nil),
				stackitem.Make(42),
			},
			expectedErr: errors.New("invalid new keys: not an array"),
		},
		{
			name: "nil key element",
			items: []stackitem.Item{
				stackitem.Make(4),
				stackitem.Make(123),
				stackitem.NewArray([]stackitem.Item{nil}),
				stackitem.NewArray(nil),
			},
			expectedErr: errors.New("invalid old keys: nil element #0"),
		},
		{
			name: "non-byte-string key element",
			items: []stackitem.Item{
				stackitem.Make(4),
				stackitem.Make(123),
				stackitem.NewArray([]stackitem.Item{stackitem.NewArray(nil)}),
				stackitem.NewArray(nil),
			},
			expectedErr: errors.New("invalid old keys: invalid element #0"),
		},
		{
			name: "invalid public key bytes",
			items: []stackitem.Item{
				stackitem.Make(4),
				stackitem.Make(123),
				stackitem.NewArray(nil),
				stackitem.NewArray([]stackitem.Item{stackitem.Make([]byte{1, 2, 3})}),
			},
			expectedErr: errors.New("invalid new keys: element #0 is not a key"),
		},
		{
			name:  "success",
			items: []stackitem.Item{stackitem.Make(4), stackitem.Make(123)},
			expected: DesignationEvent{
				Role:       4,
				BlockIndex: 123,
			},
		},
		{
			name: "post-Echidna success",
			items: []stackitem.Item{
				stackitem.Make(4),
				stackitem.Make(123),
				stackitem.NewArray([]stackitem.Item{stackitem.Make(k1.PublicKey().Bytes())}),
				stackitem.NewArray([]stackitem.Item{stackitem.Make(k2.PublicKey().Bytes()), stackitem.Make(k3.PublicKey().Bytes())}),
			},
			expected: DesignationEvent{
				Role:       4,
				BlockIndex: 123,
				Old:        keys.PublicKeys{k1.PublicKey()},
				New:        keys.PublicKeys{k2.PublicKey(), k3.PublicKey()},
			},
		},
		{
			name: "post-Echidna empty old keys",
			items: []stackitem.Item{
				stackitem.Make(4),
				stackitem.Make(123),
				stackitem.NewArray([]stackitem.Item{}),
				stackitem.NewArray([]stackitem.Item{stackitem.Make(k1.PublicKey().Bytes())}),
			},
			expected: DesignationEvent{
				Role:       4,
				BlockIndex: 123,
				Old:        keys.PublicKeys{},
				New:        keys.PublicKeys{k1.PublicKey()},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var event DesignationEvent
			err := event.FromStackItem(stackitem.NewArray(tc.items))
			if tc.expectedErr != nil {
				require.ErrorContains(t, err, tc.expectedErr.Error())
				require.Zero(t, event)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.expected, event)
			}
		})
	}

	t.Run("reuse clears old and new keys on pre-Echidna event", func(t *testing.T) {
		var event DesignationEvent
		err := event.FromStackItem(stackitem.NewArray([]stackitem.Item{
			stackitem.Make(4),
			stackitem.Make(123),
			stackitem.NewArray([]stackitem.Item{stackitem.Make(k1.PublicKey().Bytes())}),
			stackitem.NewArray([]stackitem.Item{stackitem.Make(k2.PublicKey().Bytes())}),
		}))
		require.NoError(t, err)
		require.Equal(t, keys.PublicKeys{k1.PublicKey()}, event.Old)
		require.Equal(t, keys.PublicKeys{k2.PublicKey()}, event.New)

		err = event.FromStackItem(stackitem.NewArray([]stackitem.Item{
			stackitem.Make(8),
			stackitem.Make(456),
		}))
		require.NoError(t, err)
		require.Equal(t, DesignationEvent{
			Role:       8,
			BlockIndex: 456,
		}, event)
		require.Nil(t, event.Old)
		require.Nil(t, event.New)
	})
}
