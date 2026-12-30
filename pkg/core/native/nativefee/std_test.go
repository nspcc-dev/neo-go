package nativefee

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"math/big"
	"sort"
	"strings"
	"testing"

	"github.com/mr-tron/base58"
	"github.com/nspcc-dev/neo-go/internal/feebench"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	base58check "github.com/nspcc-dev/neo-go/pkg/encoding/base58"
	"github.com/nspcc-dev/neo-go/pkg/vm"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
)

func genStdSerializeSize(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(1, getMaxStdItemsCount(), func(curr int) feebench.Sample {
		return measureStdSerialize(t, nopNs, curr)
	})
}

func measureStdSerialize(t *testing.T, nopNs float64, itemsCount int) feebench.Sample {
	item := nestedArrayItem(itemsCount)
	data, err := stackitem.Serialize(item)
	require.NoError(t, err)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.StdLib)
		method, ok := md.GetMethod("serialize", 1)
		require.True(b, ok)
		args := []stackitem.Item{item}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{len(data)}, Value: ns / nopNs}
}

func genStdDeserializeSize(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(1, getMaxStdItemsCount(), func(curr int) feebench.Sample {
		return measureStdDeserialize(t, nopNs, curr)
	})
}

func measureStdDeserialize(t *testing.T, nopNs float64, itemsCount int) feebench.Sample {
	data, err := stackitem.Serialize(nestedArrayItem(itemsCount))
	require.NoError(t, err)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.StdLib)
		method, ok := md.GetMethod("deserialize", 1)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.NewByteArray(data)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{len(data)}, Value: ns / nopNs}
}

func genStdJSONSerializeSize(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(1, getMaxStdJSONSerializeItemsCount(), func(curr int) feebench.Sample {
		return measureStdJSONSerialize(t, nopNs, curr)
	})
}

func measureStdJSONSerialize(t *testing.T, nopNs float64, itemsCount int) feebench.Sample {
	item := nestedArrayItem(itemsCount)
	data, err := stackitem.ToJSON(item)
	require.NoError(t, err)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.StdLib)
		method, ok := md.GetMethod("jsonSerialize", 1)
		require.True(b, ok)
		args := []stackitem.Item{item}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{len(data)}, Value: ns / nopNs}
}

func genStdJSONDeserializeSize(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(1, getMaxStdJSONDeserializeItemsCount(), func(curr int) feebench.Sample {
		return measureStdJSONDeserialize(t, nopNs, curr)
	})
}

func measureStdJSONDeserialize(t *testing.T, nopNs float64, itemsCount int) feebench.Sample {
	data, err := stackitem.ToJSON(nestedArrayItemWithDepth(itemsCount, stackitem.MaxJSONDepth))
	require.NoError(t, err)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.StdLib)
		method, ok := md.GetMethod("jsonDeserialize", 1)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.NewByteArray(data)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{len(data)}, Value: ns / nopNs}
}

func genStdItoaBase(t *testing.T, nopNs float64) []feebench.Sample {
	rows := make([]feebench.Sample, 0, 2)
	for _, base := range []int{10, 16} {
		rows = append(rows, measureStdItoa(t, nopNs, base))
	}
	return rows
}

func measureStdItoa(t *testing.T, nopNs float64, base int) feebench.Sample {
	num := new(big.Int).Lsh(big.NewInt(-1), stackitem.MaxBigIntegerSizeBits-1)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.StdLib)
		method, ok := md.GetMethod("itoa", 2)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.NewBigInteger(num), stackitem.Make(base)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{base}, Value: ns / nopNs}
}

func genStdAtoiBase(t *testing.T, nopNs float64) []feebench.Sample {
	rows := make([]feebench.Sample, 0, 2)
	for _, base := range []int{10, 16} {
		rows = append(rows, measureStdAtoi(t, nopNs, base))
	}
	return rows
}

func measureStdAtoi(t *testing.T, nopNs float64, base int) feebench.Sample {
	digits := new(big.Int).Lsh(big.NewInt(1), stackitem.MaxBigIntegerSizeBits-1).Text(base)
	var input string
	// Pad to the maximum input length while preserving -2^255.
	switch base {
	case 10:
		input = "-" + strings.Repeat("0", 1024-len(digits)-1) + digits
	case 16:
		input = strings.Repeat("f", 1024-len(digits)) + digits
	}
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.StdLib)
		method, ok := md.GetMethod("atoi", 2)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.Make(input), stackitem.Make(base)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{base}, Value: ns / nopNs}
}

func genStdBase64EncodeDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return genStdEncodeDataLen(t, nopNs, "base64Encode")
}

func genStdBase64DecodeDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return genStdDecodeDataLen(t, nopNs, "base64Decode", base64.StdEncoding.EncodeToString)
}

func genStdBase64URLEncodeDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return genStdEncodeDataLen(t, nopNs, "base64UrlEncode")
}

func genStdBase64URLDecodeDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return genStdDecodeDataLen(t, nopNs, "base64UrlDecode", base64.URLEncoding.EncodeToString)
}

func genStdBase58EncodeDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return genStdEncodeDataLen(t, nopNs, "base58Encode")
}

func genStdBase58DecodeDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return genStdDecodeDataLen(t, nopNs, "base58Decode", base58.Encode)
}

func genStdBase58CheckEncodeDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return genStdEncodeDataLen(t, nopNs, "base58CheckEncode")
}

func genStdBase58CheckDecodeDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return genStdDecodeDataLen(t, nopNs, "base58CheckDecode", base58check.CheckEncode)
}

func genStdHexEncodeDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return genStdEncodeDataLen(t, nopNs, "hexEncode")
}

func genStdHexDecodeDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return genStdDecodeDataLen(t, nopNs, "hexDecode", hex.EncodeToString)
}

func genStdEncodeDataLen(t *testing.T, nopNs float64, method string) []feebench.Sample {
	return feebench.Execute(0, 1024, func(curr int) feebench.Sample {
		return measureStdEncoding(t, nopNs, method, bytes.Repeat([]byte{0xff}, curr))
	})
}

func genStdDecodeDataLen(t *testing.T, nopNs float64, method string, encode func([]byte) string) []feebench.Sample {
	maxLen := sort.Search(1024, func(n int) bool {
		return len(encode(bytes.Repeat([]byte{0xff}, n+1))) > 1024
	})
	return feebench.Execute(0, maxLen, func(curr int) feebench.Sample {
		data := encode(bytes.Repeat([]byte{0xff}, curr))
		return measureStdEncoding(t, nopNs, method, []byte(data))
	})
}

func measureStdEncoding(t *testing.T, nopNs float64, methodName string, data []byte) feebench.Sample {
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.StdLib)
		method, ok := md.GetMethod(methodName, 1)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.NewByteArray(data)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{len(data)}, Value: ns / nopNs}
}

func genStdMemoryCompareDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(0, 1024, func(curr int) feebench.Sample {
		return measureStdMemoryCompare(t, nopNs, curr)
	})
}

func measureStdMemoryCompare(t *testing.T, nopNs float64, dataLen int) feebench.Sample {
	// Use separate equal arrays to compare their full contents.
	s1 := bytes.Repeat([]byte{'a'}, dataLen)
	s2 := bytes.Repeat([]byte{'a'}, dataLen)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.StdLib)
		method, ok := md.GetMethod("memoryCompare", 2)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.NewByteArray(s1), stackitem.NewByteArray(s2)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{dataLen}, Value: ns / nopNs}
}

func genStdMemorySearchDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(0, 1024, func(curr int) feebench.Sample {
		return measureStdMemorySearch(t, nopNs, curr)
	})
}

func measureStdMemorySearch(t *testing.T, nopNs float64, dataLen int) feebench.Sample {
	mem := bytes.Repeat([]byte{'a'}, dataLen)
	// Half-length near matches maximize comparisons for a naive search.
	value := bytes.Repeat([]byte{'a'}, (dataLen+1)/2)
	if len(value) > 0 {
		value[len(value)-1] = 'b'
	}
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.StdLib)
		method, ok := md.GetMethod("memorySearch", 4)
		require.True(b, ok)
		args := []stackitem.Item{
			stackitem.NewByteArray(mem), stackitem.NewByteArray(value),
			stackitem.Make(0), stackitem.Make(false),
		}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{dataLen}, Value: ns / nopNs}
}

func genStdStringSplitEmptyEntriesDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(0, 1024, func(curr int) feebench.Sample {
		return measureStdStringSplit(t, nopNs, strings.Repeat(",", curr), ",")
	})
}

func genStdStringSplitNonEmptyEntriesDataLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(0, 1024, func(curr int) feebench.Sample {
		str := strings.Repeat("a,", (curr+1)/2)[:curr]
		return measureStdStringSplit(t, nopNs, str, ",")
	})
}

func genStdStringSplitSeparatorLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(0, stackitem.MaxSize, func(curr int) feebench.Sample {
		sep := strings.Repeat(",", curr)
		return measureStdStringSplit(t, nopNs, "a", sep)
	})
}

func measureStdStringSplit(t *testing.T, nopNs float64, str, sep string) feebench.Sample {
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.StdLib)
		method, ok := md.GetMethod("stringSplit", 3)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.Make(str), stackitem.Make(sep), stackitem.Make(false)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{len(str), len(sep)}, Value: ns / nopNs}
}

func genStdStrLen(t *testing.T, nopNs float64) []feebench.Sample {
	return feebench.Execute(0, 1024, func(curr int) feebench.Sample {
		return measureStdStrLen(t, nopNs, curr)
	})
}

func measureStdStrLen(t *testing.T, nopNs float64, dataLen int) feebench.Sample {
	str := strings.Repeat("a", dataLen)
	ns := feebench.NsPerOp(t, func(b *testing.B) {
		_, ic, md := newNativeContext(b, nativenames.StdLib)
		method, ok := md.GetMethod("strLen", 1)
		require.True(b, ok)
		args := []stackitem.Item{stackitem.Make(str)}
		for b.Loop() {
			method.Func(ic, args)
		}
	})
	return feebench.Sample{Deps: []int{len(str)}, Value: ns / nopNs}
}

func getMaxStdItemsCount() int {
	ctx := stackitem.NewSerializationContext()
	return sort.Search(stackitem.MaxSerialized+1, func(n int) bool {
		data, err := ctx.Serialize(nestedArrayItem(n+1), false)
		if err != nil {
			return true
		}
		_, err = stackitem.Deserialize(data)
		return err != nil
	})
}

func getMaxStdJSONSerializeItemsCount() int {
	return sort.Search(vm.MaxStackSize, func(n int) bool {
		_, err := stackitem.ToJSON(nestedArrayItem(n + 1))
		return err != nil
	})
}

func getMaxStdJSONDeserializeItemsCount() int {
	return sort.Search(stackitem.MaxDeserialized+1, func(n int) bool {
		data, err := stackitem.ToJSON(nestedArrayItemWithDepth(n+1, stackitem.MaxJSONDepth))
		if err != nil {
			return true
		}
		_, err = stackitem.FromJSON(data, stackitem.MaxDeserialized, true)
		return err != nil
	})
}

func nestedArrayItem(itemsCount int) stackitem.Item {
	var item stackitem.Item = stackitem.Null{}
	for range itemsCount - 1 {
		item = stackitem.NewArray([]stackitem.Item{item})
	}
	return item
}

func nestedArrayItemWithDepth(itemsCount, maxDepth int) stackitem.Item {
	var items []stackitem.Item
	for remaining := itemsCount - 1; remaining > 0; {
		count := min(remaining, maxDepth)
		items = append(items, nestedArrayItem(count))
		remaining -= count
	}
	return stackitem.NewArray(items)
}
