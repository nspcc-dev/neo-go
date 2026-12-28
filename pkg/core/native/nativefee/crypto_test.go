package nativefee

import (
	"crypto/ed25519"
	"maps"
	"math/big"
	"slices"
	"testing"

	bls12381 "github.com/consensys/gnark-crypto/ecc/bls12-381"
	"github.com/consensys/gnark-crypto/ecc/bls12-381/fr"
	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/nspcc-dev/neo-go/internal/feebench"
	"github.com/nspcc-dev/neo-go/pkg/core/native"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	"github.com/nspcc-dev/neo-go/pkg/crypto/hash"
	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
)

func genCryptoSHA256DataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(0, stackitem.MaxSize, func(curr int) feebench.Sample {
		return measureCryptoSHA256(t, nopNs, curr)
	})
}

func measureCryptoSHA256(t *testing.T, nopNs float64, dataLen int) feebench.Sample {
	data := make([]byte, dataLen)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.CryptoLib)
		method, ok := md.GetMethod("sha256", 1)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.NewByteArray(data)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []any{dataLen}, Value: ns / nopNs}
}

func genCryptoRIPEMD160DataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(0, stackitem.MaxSize, func(curr int) feebench.Sample {
		return measureCryptoRIPEMD160(t, nopNs, curr)
	})
}

func measureCryptoRIPEMD160(t *testing.T, nopNs float64, dataLen int) feebench.Sample {
	data := make([]byte, dataLen)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.CryptoLib)
		method, ok := md.GetMethod("ripemd160", 1)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.NewByteArray(data)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []any{dataLen}, Value: ns / nopNs}
}

func genCryptoMurmur32DataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(0, stackitem.MaxSize, func(curr int) feebench.Sample {
		return measureCryptoMurmur32(t, nopNs, curr)
	})
}

func measureCryptoMurmur32(t *testing.T, nopNs float64, dataLen int) feebench.Sample {
	data := make([]byte, dataLen)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.CryptoLib)
		method, ok := md.GetMethod("murmur32", 2)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.NewByteArray(data), stackitem.Make(0)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []any{dataLen}, Value: ns / nopNs}
}

func genCryptoKeccak256DataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(0, stackitem.MaxSize, func(curr int) feebench.Sample {
		return measureCryptoKeccak256(t, nopNs, curr)
	})
}

func measureCryptoKeccak256(t *testing.T, nopNs float64, dataLen int) feebench.Sample {
	data := make([]byte, dataLen)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.CryptoLib)
		method, ok := md.GetMethod("keccak256", 1)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.NewByteArray(data)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []any{dataLen}, Value: ns / nopNs}
}

func genCryptoVerifyWithECDsa(t *testing.T, nopNs float64) []feebench.Sample {
	var rows []feebench.Sample
	for _, tc := range []struct {
		name      string
		curveHash native.NamedCurveHash
		newKey    func() (*keys.PrivateKey, error)
		hasher    native.HashFunc
	}{
		{"Secp256r1Sha256", native.Secp256r1Sha256, keys.NewPrivateKey, hash.Sha256},
		{"Secp256k1Sha256", native.Secp256k1Sha256, keys.NewSecp256k1PrivateKey, hash.Sha256},
		{"Secp256r1Keccak256", native.Secp256r1Keccak256, keys.NewPrivateKey, native.Keccak256},
		{"Secp256k1Keccak256", native.Secp256k1Keccak256, keys.NewSecp256k1PrivateKey, native.Keccak256},
	} {
		priv, err := tc.newKey()
		require.NoError(t, err)
		rows = append(rows, feebench.Execute(0, stackitem.MaxSize, func(curr int) feebench.Sample {
			row := measureCryptoVerifyWithECDsa(t, nopNs, curr, tc.curveHash, priv, tc.hasher)
			row.Deps = []any{tc.name, curr}
			return row
		})...)
	}
	return rows
}

func measureCryptoVerifyWithECDsa(t *testing.T, nopNs float64, dataLen int, curveHash native.NamedCurveHash, priv *keys.PrivateKey, hasher native.HashFunc) feebench.Sample {
	data := make([]byte, dataLen)
	pub := priv.PublicKey().Bytes()
	signature := priv.SignHash(hasher(data))
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.CryptoLib)
		method, ok := md.GetMethod("verifyWithECDsa", 4)
		require.True(b, ok)
		args := []stackitem.Item{
			stackitem.NewByteArray(data),
			stackitem.NewByteArray(pub),
			stackitem.NewByteArray(signature),
			stackitem.Make(int64(curveHash)),
		}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []any{dataLen}, Value: ns / nopNs}
}

func genCryptoVerifyWithEd25519DataLen(t *testing.T, nopNs float64) []feebench.Sample {
	pub, priv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	return feebench.Execute(0, stackitem.MaxSize, func(curr int) feebench.Sample {
		return measureCryptoVerifyWithEd25519(t, nopNs, curr, pub, priv)
	})
}

func measureCryptoVerifyWithEd25519(t *testing.T, nopNs float64, dataLen int, pub ed25519.PublicKey, priv ed25519.PrivateKey) feebench.Sample {
	data := make([]byte, dataLen)
	signature := ed25519.Sign(priv, data)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.CryptoLib)
		method, ok := md.GetMethod("verifyWithEd25519", 3)
		require.True(b, ok)
		args := []stackitem.Item{
			stackitem.NewByteArray(data),
			stackitem.NewByteArray(pub),
			stackitem.NewByteArray(signature),
		}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []any{dataLen}, Value: ns / nopNs}
}

func genCryptoRecoverSecp256K1IsCompact(t *testing.T, nopNs float64) []feebench.Sample {
	priv, err := secp256k1.GeneratePrivateKey()
	require.NoError(t, err)
	msgH := hash.Sha256([]byte("recoverSecp256K1")).BytesBE()
	canonical := ecdsa.SignCompact(priv, msgH, false)
	expanded := append(slices.Clone(canonical[1:]), canonical[0])
	compact := slices.Clone(canonical[1:])
	compact[32] |= (canonical[0] - 27) << 7

	rows := make([]feebench.Sample, 0, 2)
	for _, signature := range [][]byte{compact, expanded} {
		rows = append(rows, measureCryptoRecoverSecp256K1(t, nopNs, msgH, signature))
	}
	return rows
}

func measureCryptoRecoverSecp256K1(t *testing.T, nopNs float64, msgH, signature []byte) feebench.Sample {
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.CryptoLib)
		method, ok := md.GetMethod("recoverSecp256K1", 2)
		require.True(b, ok)
		args := []stackitem.Item{
			stackitem.NewByteArray(msgH),
			stackitem.NewByteArray(signature),
		}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []any{len(signature) == 64}, Value: ns / nopNs}
}

func genCryptoBLS12381SerializePointType(t *testing.T, nopNs float64) []feebench.Sample {
	points := newCryptoBLS12381Points(t, 1)
	rows := make([]feebench.Sample, 0, len(points))
	for _, name := range slices.Sorted(maps.Keys(points)) {
		rows = append(rows, feebench.Sample{
			Deps:  []any{name},
			Value: measureCryptoBLS12381(t, nopNs, "bls12381Serialize", points[name]),
		})
	}
	return rows
}

func genCryptoBLS12381DeserializePointType(t *testing.T, nopNs float64) []feebench.Sample {
	points := newCryptoBLS12381Points(t, 1)
	_, ic, md := newNativeContext(t, nativenames.CryptoLib)
	serialize, ok := md.GetMethod("bls12381Serialize", 1)
	require.True(t, ok)
	rows := make([]feebench.Sample, 0, 3)
	for _, name := range []string{"G1Affine", "G2Affine", "GT"} {
		arg := serialize.Func(ic, []stackitem.Item{points[name]})
		rows = append(rows, feebench.Sample{
			Deps:  []any{name},
			Value: measureCryptoBLS12381(t, nopNs, "bls12381Deserialize", arg),
		})
	}
	return rows
}

func genCryptoBLS12381EqualPointType(t *testing.T, nopNs float64) []feebench.Sample {
	points := newCryptoBLS12381Points(t, 1)
	rows := make([]feebench.Sample, 0, len(points))
	for _, name := range slices.Sorted(maps.Keys(points)) {
		// Equal inputs exercise the full comparison instead of an early exit.
		point := points[name]
		rows = append(rows, feebench.Sample{
			Deps:  []any{name},
			Value: measureCryptoBLS12381(t, nopNs, "bls12381Equal", point, point),
		})
	}
	return rows
}

func genCryptoBLS12381AddPointTypes(t *testing.T, nopNs float64) []feebench.Sample {
	x := newCryptoBLS12381Points(t, 1)
	y := newCryptoBLS12381Points(t, 3)
	pairs := [][2]string{
		{"G1Affine", "G1Affine"},
		{"G1Affine", "G1Jac"},
		{"G1Jac", "G1Jac"},
		{"G2Affine", "G2Affine"},
		{"G2Affine", "G2Jac"},
		{"G2Jac", "G2Jac"},
		{"GT", "GT"},
	}
	rows := make([]feebench.Sample, 0, len(pairs))
	for _, pair := range pairs {
		rows = append(rows, feebench.Sample{
			Deps:  []any{pair[0] + "/" + pair[1]},
			Value: measureCryptoBLS12381(t, nopNs, "bls12381Add", x[pair[0]], y[pair[1]]),
		})
	}
	return rows
}

func genCryptoBLS12381MulPointType(t *testing.T, nopNs float64) []feebench.Sample {
	points := newCryptoBLS12381Points(t, 1)
	// The maximum valid scalar, r-1, encoded in little endian.
	scalar := new(fr.Element).SetBigInt(new(big.Int).Sub(fr.Modulus(), big.NewInt(1)))
	var data [fr.Bytes]byte
	fr.LittleEndian.PutElement(&data, *scalar)
	mul := stackitem.NewByteArray(data[:])
	rows := make([]feebench.Sample, 0, len(points))
	for _, name := range slices.Sorted(maps.Keys(points)) {
		rows = append(rows, feebench.Sample{
			Deps:  []any{name},
			Value: measureCryptoBLS12381(t, nopNs, "bls12381Mul", points[name], mul, stackitem.NewBool(false)),
		})
	}
	return rows
}

func genCryptoBLS12381PairingPointTypes(t *testing.T, nopNs float64) []feebench.Sample {
	points := newCryptoBLS12381Points(t, 1)
	rows := make([]feebench.Sample, 0, 4)
	for _, g1 := range []string{"G1Affine", "G1Jac"} {
		for _, g2 := range []string{"G2Affine", "G2Jac"} {
			rows = append(rows, feebench.Sample{
				Deps:  []any{g1 + "/" + g2},
				Value: measureCryptoBLS12381(t, nopNs, "bls12381Pairing", points[g1], points[g2]),
			})
		}
	}
	return rows
}

func measureCryptoBLS12381(t *testing.T, nopNs float64, name string, args ...stackitem.Item) float64 {
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.CryptoLib)
		method, ok := md.GetMethod(name, len(args))
		require.True(b, ok)
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return ns / nopNs
}

func newCryptoBLS12381Points(t testing.TB, factor int64) map[string]stackitem.Item {
	t.Helper()
	_, _, g1Affine, g2Affine := bls12381.Generators()
	g1Affine.ScalarMultiplication(&g1Affine, big.NewInt(factor))
	g2Affine.ScalarMultiplication(&g2Affine, big.NewInt(factor))
	gtValue, err := bls12381.Pair([]bls12381.G1Affine{g1Affine}, []bls12381.G2Affine{g2Affine})
	require.NoError(t, err)
	g1Bytes := g1Affine.Bytes()
	g2Bytes := g2Affine.Bytes()
	gtBytes := gtValue.Bytes()

	_, ic, md := newNativeContext(t, nativenames.CryptoLib)
	deserialize, ok := md.GetMethod("bls12381Deserialize", 1)
	require.True(t, ok)
	add, ok := md.GetMethod("bls12381Add", 2)
	require.True(t, ok)

	g1 := deserialize.Func(ic, []stackitem.Item{stackitem.NewByteArray(g1Bytes[:])})
	g2 := deserialize.Func(ic, []stackitem.Item{stackitem.NewByteArray(g2Bytes[:])})
	gt := deserialize.Func(ic, []stackitem.Item{stackitem.NewByteArray(gtBytes[:])})
	return map[string]stackitem.Item{
		"G1Affine": g1,
		"G1Jac":    add.Func(ic, []stackitem.Item{g1, g1}),
		"G2Affine": g2,
		"G2Jac":    add.Func(ic, []stackitem.Item{g2, g2}),
		"GT":       gt,
	}
}
