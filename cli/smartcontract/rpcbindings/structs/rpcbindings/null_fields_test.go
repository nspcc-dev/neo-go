package structs

import (
	"math/big"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
	"github.com/stretchr/testify/require"
)

func TestStructsInternalNullFields(t *testing.T) {
	pk, err := keys.NewPrivateKey()
	require.NoError(t, err)

	in := &StructsInternal{
		Int:             big.NewInt(1),
		PK:              pk.PublicKey(),
		PubKey:          pk.PublicKey(),
		UnexportedField: big.NewInt(2),
	}
	// Nil slices and maps are converted to Null.
	item, err := in.ToStackItem()
	require.NoError(t, err)

	out := new(StructsInternal)
	require.NoError(t, out.FromStackItem(item))
	require.Nil(t, out.ArrOfBytes)
	require.Nil(t, out.ArrOfH160)
	require.Nil(t, out.Map)
	require.Nil(t, out.Struct)
}
