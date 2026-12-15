package native

import (
	"encoding/base64"
	"encoding/hex"
	"math"
	"math/big"
	"strings"
	"testing"

	"github.com/mr-tron/base58"
	"github.com/nspcc-dev/neo-go/pkg/core/block"
	"github.com/nspcc-dev/neo-go/pkg/core/dao"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	base58neogo "github.com/nspcc-dev/neo-go/pkg/encoding/base58"
	"github.com/nspcc-dev/neo-go/pkg/vm"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStdLibItoaAtoi(t *testing.T) {
	s := newStd()
	ic := &interop.Context{VM: vm.New(), DAO: &dao.Simple{}}
	var actual stackitem.Item

	t.Run("itoa-atoi", func(t *testing.T) {
		var testCases = []struct {
			num    *big.Int
			base   *big.Int
			result string
		}{
			{big.NewInt(0), big.NewInt(10), "0"},
			{big.NewInt(0), big.NewInt(16), "0"},
			{big.NewInt(1), big.NewInt(10), "1"},
			{big.NewInt(-1), big.NewInt(10), "-1"},
			{big.NewInt(1), big.NewInt(16), "1"},
			{big.NewInt(7), big.NewInt(16), "7"},
			{big.NewInt(8), big.NewInt(16), "08"},
			{big.NewInt(65535), big.NewInt(16), "0ffff"},
			{big.NewInt(15), big.NewInt(16), "0f"},
			{big.NewInt(-1), big.NewInt(16), "f"},
		}

		for _, tc := range testCases {
			require.NotPanics(t, func() {
				actual = s.itoa(ic, []stackitem.Item{stackitem.Make(tc.num), stackitem.Make(tc.base)})
			})
			require.Equal(t, stackitem.Make(tc.result), actual)

			require.NotPanics(t, func() {
				actual = s.atoi(ic, []stackitem.Item{stackitem.Make(tc.result), stackitem.Make(tc.base)})
			})
			require.Equal(t, stackitem.Make(tc.num), actual)

			if tc.base.Int64() == 10 {
				require.NotPanics(t, func() {
					actual = s.itoa10(ic, []stackitem.Item{stackitem.Make(tc.num)})
				})
				require.Equal(t, stackitem.Make(tc.result), actual)

				require.NotPanics(t, func() {
					actual = s.atoi10(ic, []stackitem.Item{stackitem.Make(tc.result)})
				})
				require.Equal(t, stackitem.Make(tc.num), actual)
				if tc.result[0] != '-' {
					require.NotPanics(t, func() {
						actual = s.atoi10(ic, []stackitem.Item{stackitem.Make("+" + tc.result)})
					})
					require.Equal(t, stackitem.Make(tc.num), actual)
				}
			}
		}

		t.Run("-1", func(t *testing.T) {
			for _, str := range []string{"FF", "FFF", "FFFF"} {
				require.NotPanics(t, func() {
					actual = s.atoi(ic, []stackitem.Item{stackitem.Make(str), stackitem.Make(16)})
				})

				require.Equal(t, stackitem.Make(-1), actual)
			}
		})
	})

	t.Run("itoa error", func(t *testing.T) {
		var testCases = []struct {
			num  *big.Int
			base *big.Int
			err  error
		}{
			{big.NewInt(1), big.NewInt(13), ErrInvalidBase},
			{big.NewInt(-1), new(big.Int).Add(big.NewInt(math.MaxInt64), big.NewInt(10)), ErrInvalidBase},
		}

		for _, tc := range testCases {
			require.PanicsWithError(t, tc.err.Error(), func() {
				_ = s.itoa(ic, []stackitem.Item{stackitem.Make(tc.num), stackitem.Make(tc.base)})
			})
		}
	})

	t.Run("atoi error", func(t *testing.T) {
		var testCases = []struct {
			num  string
			base *big.Int
			err  error
		}{
			{"", big.NewInt(10), ErrInvalidFormat},
			{"", big.NewInt(16), ErrInvalidFormat},
			{"1", big.NewInt(13), ErrInvalidBase},
			{"1", new(big.Int).Add(big.NewInt(math.MaxInt64), big.NewInt(16)), ErrInvalidBase},
			{"1_000", big.NewInt(10), ErrInvalidFormat},
			{" 1", big.NewInt(10), ErrInvalidFormat},
			{"1 ", big.NewInt(10), ErrInvalidFormat},
			{"FE", big.NewInt(10), ErrInvalidFormat},
			{"XD", big.NewInt(16), ErrInvalidFormat},
		}

		for _, tc := range testCases {
			require.PanicsWithError(t, tc.err.Error(), func() {
				_ = s.atoi(ic, []stackitem.Item{stackitem.Make(tc.num), stackitem.Make(tc.base)})
			})
		}
		require.PanicsWithError(t, "input is too big: 1025 vs 1024", func() {
			_ = s.atoi(ic, []stackitem.Item{stackitem.Make(strings.Repeat("0", stdMaxInputLength+1)), stackitem.Make(big.NewInt(10))})
		})
	})
}

func TestStdLibJSON(t *testing.T) {
	s := newStd()
	ic := &interop.Context{VM: vm.New(), Block: &block.Block{Header: block.Header{Index: 0}}}
	var actual stackitem.Item

	t.Run("JSONSerialize", func(t *testing.T) {
		t.Run("Good", func(t *testing.T) {
			require.NotPanics(t, func() {
				actual = s.jsonSerialize(ic, []stackitem.Item{stackitem.Make(42)})
			})

			require.Equal(t, stackitem.Make([]byte("42")), actual)
		})

		t.Run("Bad", func(t *testing.T) {
			arr := stackitem.NewArray([]stackitem.Item{
				stackitem.NewByteArray(make([]byte, stackitem.MaxSize/2)),
				stackitem.NewByteArray(make([]byte, stackitem.MaxSize/2)),
			})
			require.Panics(t, func() {
				_ = s.jsonSerialize(ic, []stackitem.Item{arr})
			})
		})
	})

	t.Run("JSONDeserialize", func(t *testing.T) {
		t.Run("Good", func(t *testing.T) {
			actual = s.jsonDeserialize(ic, []stackitem.Item{stackitem.Make("42")})
			require.Equal(t, stackitem.Make(42), actual)

			actual = s.jsonDeserialize(ic, []stackitem.Item{stackitem.Make("1e3")})
			require.Equal(t, stackitem.Make(1000), actual)

			actual = s.jsonDeserialize(ic, []stackitem.Item{stackitem.Make("1e+3")})
			require.Equal(t, stackitem.Make(1000), actual)

			actual = s.jsonDeserialize(ic, []stackitem.Item{stackitem.Make("9007199254740993")})
			require.Equal(t, stackitem.Make(9007199254740992), actual)

			actual = s.jsonDeserialize(ic, []stackitem.Item{stackitem.Make(append(append([]byte("\""), []byte("\xed\xa0\x80")...), []byte("\"")...))}) // \ud800 -- high surrogate.
			require.Equal(t, []byte{0xef, 0xbf, 0xbd, 0xef, 0xbf, 0xbd, 0xef, 0xbf, 0xbd}, actual.Value().([]byte))                                    // high surrogate parts are replaced by 0xEF 0xBF 0xBD sequence by the JSON library.

			actual = s.jsonDeserialize(ic, []stackitem.Item{stackitem.Make(append(append([]byte("\""), []byte("\xed\xb0\x80")...), []byte("\"")...))}) // \udc00 -- low surrogate.
			require.Equal(t, []byte{0xef, 0xbf, 0xbd, 0xef, 0xbf, 0xbd, 0xef, 0xbf, 0xbd}, actual.Value().([]byte))

			actual = s.jsonDeserialize(ic, []stackitem.Item{stackitem.Make(append(append([]byte("\""), []byte("\xed\xa0\xbd\xed\xb8\x80")...), []byte("\"")...))}) // \ud83d\ude00 -- a complete UTF-16 surrogate pair.
			require.Equal(t, []byte{0xef, 0xbf, 0xbd, 0xef, 0xbf, 0xbd, 0xef, 0xbf, 0xbd, 0xef, 0xbf, 0xbd, 0xef, 0xbf, 0xbd, 0xef, 0xbf, 0xbd}, actual.Value().([]byte))
		})
		t.Run("Bad", func(t *testing.T) {
			require.Panics(t, func() {
				_ = s.jsonDeserialize(ic, []stackitem.Item{stackitem.Make("{]")})
			})
			require.Panics(t, func() {
				_ = s.jsonDeserialize(ic, []stackitem.Item{stackitem.NewInterop(nil)})
			})
			require.Panics(t, func() {
				_ = s.jsonDeserialize(ic, []stackitem.Item{stackitem.Make("{\"z\":100500,\"z\":42}")})
			})
		})
	})
}

func TestStdLibEncodeDecode(t *testing.T) {
	s := newStd()
	original := []byte("my pretty string")
	// Source C# implementation: https://github.com/neo-project/neo/blob/216c39eddd03de2cb1f6f8aa5b3c19be60606f27/tests/Neo.UnitTests/SmartContract/Native/UT_StdLib.cs#s#L417-L418
	originalUrl := []byte("Subject=test@example.com&Issuer=https://example.com")
	encoded64 := base64.StdEncoding.EncodeToString(original)
	encoded64Url := "U3ViamVjdD10ZXN0QGV4YW1wbGUuY29tJklzc3Vlcj1odHRwczovL2V4YW1wbGUuY29t"
	encoded58 := base58.Encode(original)
	encoded58Check := base58neogo.CheckEncode(original)
	ic := &interop.Context{VM: vm.New()}
	var actual stackitem.Item

	bigInputArgs := []stackitem.Item{stackitem.Make(strings.Repeat("6", stdMaxInputLength+1))}

	t.Run("Encode64", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base64Encode(ic, []stackitem.Item{stackitem.Make(original)})
		})
		require.Equal(t, stackitem.Make(encoded64), actual)
	})
	t.Run("Encode64/empty", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base64Encode(ic, []stackitem.Item{stackitem.Make([]byte{})})
		})
		require.Equal(t, stackitem.Make(""), actual)
	})
	t.Run("Encode64/error", func(t *testing.T) {
		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.base64Encode(ic, bigInputArgs) })
	})
	t.Run("Encode64Url", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base64UrlEncode(ic, []stackitem.Item{stackitem.Make(originalUrl)})
		})
		require.Equal(t, stackitem.Make(encoded64Url), actual)
	})
	t.Run("Encode64Url/empty", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base64UrlEncode(ic, []stackitem.Item{stackitem.Make("")})
		})
		require.Equal(t, stackitem.Make(""), actual)
	})
	t.Run("Encode64Url/error", func(t *testing.T) {
		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.base64UrlEncode(ic, bigInputArgs) })
	})
	t.Run("Encode58", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base58Encode(ic, []stackitem.Item{stackitem.Make(original)})
		})
		require.Equal(t, stackitem.Make(encoded58), actual)
	})
	t.Run("Encode58/empty", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base58Encode(ic, []stackitem.Item{stackitem.Make([]byte{})})
		})
		require.Equal(t, stackitem.Make(""), actual)
	})
	t.Run("Encode58/error", func(t *testing.T) {
		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.base58Encode(ic, bigInputArgs) })
	})
	t.Run("CheckEncode58", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base58CheckEncode(ic, []stackitem.Item{stackitem.Make(original)})
		})
		require.Equal(t, stackitem.Make(encoded58Check), actual)
	})
	t.Run("CheckEncode58/empty", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base58CheckEncode(ic, []stackitem.Item{stackitem.Make([]byte{})})
		})
		require.Equal(t, stackitem.Make("3QJmnh"), actual)
	})
	t.Run("CheckEncode58/error", func(t *testing.T) {
		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.base58CheckEncode(ic, bigInputArgs) })
	})
	t.Run("Decode64/positive", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base64Decode(ic, []stackitem.Item{stackitem.Make(encoded64)})
		})
		require.Equal(t, stackitem.Make(original), actual)
	})
	t.Run("Decode64/empty", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base64Decode(ic, []stackitem.Item{stackitem.Make("")})
		})
		require.Equal(t, stackitem.Make([]byte{}), actual)
	})
	t.Run("Decode64/compat", func(t *testing.T) {
		t.Run("tx 9891b55c43a6e5054c59d9966a48b55084a9d8839b5bac2aeb6fd11df2910aa4", func(t *testing.T) {
			// Ref. #3926, input with space:
			in := " enIC6PJKUGGHR56RZ4PXXJizdmIHXDWlU75cQkOMK0pdQenvQphcuL/u0Borm4hecvZX3lNRxqxcnAjfU7HhVQ=="
			expected, err := base64.StdEncoding.DecodeString(in[1:])
			require.NoError(t, err)
			require.NotPanics(t, func() {
				actual = s.base64Decode(ic, []stackitem.Item{stackitem.Make(in)})
			})
			require.Equal(t, stackitem.Make(expected), actual)
		})
		t.Run("custom example", func(t *testing.T) {
			in := "A \r Q \t I \n D"
			expected, err := base64.StdEncoding.DecodeString("AQID")
			require.NoError(t, err)
			require.NotPanics(t, func() {
				actual = s.base64Decode(ic, []stackitem.Item{stackitem.Make(in)})
			})
			require.Equal(t, stackitem.Make(expected), actual)
		})
	})
	t.Run("Decode64/error", func(t *testing.T) {
		require.Panics(t, func() {
			_ = s.base64Decode(ic, []stackitem.Item{stackitem.Make(encoded64 + "%")})
		})
		require.Panics(t, func() {
			_ = s.base64Decode(ic, []stackitem.Item{stackitem.NewInterop(nil)})
		})
		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.base64Decode(ic, bigInputArgs) })
	})
	t.Run("Decode64Url/positive", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(encoded64Url)})
		})
		require.Equal(t, stackitem.Make(originalUrl), actual)
	})
	t.Run("Decode64Url/empty", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make("")})
		})
		require.Equal(t, stackitem.Make([]byte{}), actual)
	})
	t.Run("Decode64Url/compat", func(t *testing.T) {
		in := "U 3 \t V \n \riamVjdD10ZXN0QGV4YW1wbGUuY29tJklzc3Vlcj1odHRwczovL2V4YW1wbGUuY29t"
		expected, err := base64.URLEncoding.DecodeString("U3ViamVjdD10ZXN0QGV4YW1wbGUuY29tJklzc3Vlcj1odHRwczovL2V4YW1wbGUuY29t")
		require.NoError(t, err)
		require.NotPanics(t, func() {
			actual = s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
		})
		require.Equal(t, stackitem.Make(expected), actual)
	})
	t.Run("Decode64Url/error", func(t *testing.T) {
		require.Panics(t, func() {
			_ = s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(encoded64Url + "%")})
		})
		require.Panics(t, func() {
			_ = s.base64UrlDecode(ic, []stackitem.Item{stackitem.NewInterop(nil)})
		})
		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.base64UrlDecode(ic, bigInputArgs) })
	})
	t.Run("Decode58/positive", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base58Decode(ic, []stackitem.Item{stackitem.Make(encoded58)})
		})
		require.Equal(t, stackitem.Make(original), actual)
	})
	t.Run("Decode58/empty", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base58Decode(ic, []stackitem.Item{stackitem.Make("")})
		})
		require.Equal(t, stackitem.Make([]byte{}), actual)
	})
	t.Run("Decode58/error", func(t *testing.T) {
		require.Panics(t, func() {
			_ = s.base58Decode(ic, []stackitem.Item{stackitem.Make(encoded58 + "%")})
		})
		require.Panics(t, func() {
			_ = s.base58Decode(ic, []stackitem.Item{stackitem.NewInterop(nil)})
		})
		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.base58Decode(ic, bigInputArgs) })
	})
	t.Run("CheckDecode58/positive", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base58CheckDecode(ic, []stackitem.Item{stackitem.Make(encoded58Check)})
		})
		require.Equal(t, stackitem.Make(original), actual)
	})
	t.Run("CheckDecode58/empty", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.base58CheckDecode(ic, []stackitem.Item{stackitem.Make("3QJmnh")})
		})
		require.Equal(t, stackitem.Make([]byte{}), actual)
	})
	t.Run("CheckDecode58/error", func(t *testing.T) {
		require.Panics(t, func() {
			_ = s.base58CheckDecode(ic, []stackitem.Item{stackitem.Make("")})
		})
		require.Panics(t, func() {
			_ = s.base58CheckDecode(ic, []stackitem.Item{stackitem.Make("3QJmn1")})
		})
		require.Panics(t, func() {
			_ = s.base58CheckDecode(ic, []stackitem.Item{stackitem.Make(encoded58 + "%")})
		})
		require.Panics(t, func() {
			_ = s.base58CheckDecode(ic, []stackitem.Item{stackitem.NewInterop(nil)})
		})
		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.base58CheckDecode(ic, bigInputArgs) })
	})
}

// TestStdLibBase64UrlCSharpCompat checks base64UrlEncode/base64UrlDecode against
// the C# reference (Microsoft.IdentityModel.Tokens.Base64UrlEncoder): unpadded
// URL-safe output, UTF-8 validated input, strict trailing-bit validation on
// decode, the standard base64 fallback and U+FFFD replacement for invalid UTF-8
// results.
func TestStdLibBase64UrlCSharpCompat(t *testing.T) {
	s := newStd()
	ic := &interop.Context{VM: vm.New()}

	t.Run("Encode/unpadded", func(t *testing.T) {
		for _, tc := range []struct{ in, out string }{
			{"a", "YQ"},
			{"ab", "YWI"},
			{"abc", "YWJj"},
		} {
			actual := s.base64UrlEncode(ic, []stackitem.Item{stackitem.Make(tc.in)})
			require.Equal(t, stackitem.Make(tc.out), actual)
		}
	})
	t.Run("Encode/url-alphabet", func(t *testing.T) {
		// ">>>" and ">>?" produce the 62nd/63rd base64 digits, which are
		// '+'/'/' in standard base64 but '-'/'_' in base64url.
		for _, tc := range []struct{ in, out string }{
			{">>>", "Pj4-"},
			{">>?", "Pj4_"},
		} {
			actual := s.base64UrlEncode(ic, []stackitem.Item{stackitem.Make(tc.in)})
			require.Equal(t, stackitem.Make(tc.out), actual)
		}
	})
	t.Run("Encode/non-UTF8 faults", func(t *testing.T) {
		require.Panics(t, func() {
			_ = s.base64UrlEncode(ic, []stackitem.Item{stackitem.NewByteArray([]byte{0x00, 0xff, 0x80, 0x01})})
		})
	})
	t.Run("Decode/accepts unpadded", func(t *testing.T) {
		for _, in := range []string{"YQ", "YQ=", "YQ=="} {
			actual := s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
			require.Equal(t, stackitem.Make("a"), actual)
		}
	})
	t.Run("Decode/trailing bits fault", func(t *testing.T) {
		for _, in := range []string{"AR==", "YWJj-_=="} {
			require.Panics(t, func() {
				_ = s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
			})
		}
	})
	t.Run("Decode/over-padded faults", func(t *testing.T) {
		for _, in := range []string{"YQ====", "YWI=="} {
			require.Panics(t, func() {
				_ = s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
			}, in)
		}
	})
	t.Run("Decode/length 1 mod 4 faults", func(t *testing.T) {
		require.Panics(t, func() {
			_ = s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make("Y")})
		})
	})
	t.Run("Decode/standard alphabet", func(t *testing.T) {
		// A valid standard base64 string (with complete padding) is accepted too.
		for in, out := range map[string]string{
			"Pj4+":         ">>>",
			"Pj4+YQ==":     ">>>a",
			"Pj4+    YQ==": ">>>a",
		} {
			actual := s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
			require.Equal(t, stackitem.Make(out), actual, in)
		}
	})
	t.Run("Decode/mixed or unpadded standard alphabet faults", func(t *testing.T) {
		// Only the URL-safe alphabet may be unpadded or mixed with the
		// standard one.
		for _, in := range []string{"Pj4-Pj4+", "Pj4+YQ", "Pj4+YQ=", "+w"} {
			require.Panics(t, func() {
				_ = s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
			}, in)
		}
	})
	t.Run("Decode/percent padding", func(t *testing.T) {
		// .NET treats '%' like '=' padding.
		for in, out := range map[string]string{
			"YQ%":  "a",
			"YQ%%": "a",
			"YQ=%": "a",
			"YQ%=": "a",
			"YWI%": "ab",
		} {
			actual := s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
			require.Equal(t, stackitem.Make(out), actual, in)
		}
	})
	t.Run("Decode/whitespace", func(t *testing.T) {
		for _, in := range []string{"Y Q=", "\tYQ", "YQ ==", "YQ= =", "YQ\r\n"} {
			actual := s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
			require.Equal(t, stackitem.Make("a"), actual, in)
		}
		for _, in := range []string{"\vYQ", "Pj4+ YQ==", "Pj4+  YQ==", "Pj4+YQ\t==", " Pj4+"} {
			require.Panics(t, func() {
				_ = s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
			}, in)
		}
	})
	t.Run("Decode/empty and padding-only", func(t *testing.T) {
		for _, in := range []string{"", "  "} {
			actual := s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
			require.Equal(t, stackitem.Make(""), actual, in)
		}
		for _, in := range []string{"=", "==", "%"} {
			require.Panics(t, func() {
				_ = s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
			}, in)
		}
	})
	t.Run("Decode/invalid UTF8 replaced", func(t *testing.T) {
		// Every maximal ill-formed subsequence is replaced by a single
		// U+FFFD, like Encoding.UTF8.GetString does.
		for in, out := range map[string]string{
			"_w":   "\uFFFD",             // ff
			"____": "\uFFFD\uFFFD\uFFFD", // ff ff ff
			"4oI":  "\uFFFD",             // e2 82 (truncated sequence)
			"4oJh": "\uFFFDa",            // e2 82 61
			"8JCA": "\uFFFD",             // f0 90 80 (truncated sequence)
			"wyg":  "\uFFFD(",            // c3 28
			"-_-_": "\uFFFD\uFFFD\uFFFD", // ff ef fe
			"7aCA": "\uFFFD\uFFFD\uFFFD", // ed a0 80 (surrogate)
			"gIA":  "\uFFFD\uFFFD",       // 80 80
		} {
			actual := s.base64UrlDecode(ic, []stackitem.Item{stackitem.Make(in)})
			require.Equal(t, stackitem.Make(out), actual, in)
		}
	})
	t.Run("roundtrip", func(t *testing.T) {
		const in = "Subject=test@example.com&Issuer=https://example.com"
		encoded := s.base64UrlEncode(ic, []stackitem.Item{stackitem.Make(in)})
		actual := s.base64UrlDecode(ic, []stackitem.Item{encoded})
		require.Equal(t, stackitem.Make(in), actual)
	})
}

func TestStdLibSerialize(t *testing.T) {
	s := newStd()
	ic := &interop.Context{VM: vm.New(), DAO: &dao.Simple{}}

	t.Run("recursive", func(t *testing.T) {
		arr := stackitem.NewArray(nil)
		arr.Append(arr)
		require.Panics(t, func() {
			_ = s.serialize(ic, []stackitem.Item{arr})
		})
	})
	t.Run("big item", func(t *testing.T) {
		require.Panics(t, func() {
			_ = s.serialize(ic, []stackitem.Item{stackitem.NewByteArray(make([]byte, stackitem.MaxSize))})
		})
	})
	t.Run("good", func(t *testing.T) {
		var (
			actualSerialized   stackitem.Item
			actualDeserialized stackitem.Item
		)
		require.NotPanics(t, func() {
			actualSerialized = s.serialize(ic, []stackitem.Item{stackitem.Make(42)})
		})

		encoded, err := stackitem.Serialize(stackitem.Make(42))
		require.NoError(t, err)
		require.Equal(t, stackitem.Make(encoded), actualSerialized)

		require.NotPanics(t, func() {
			actualDeserialized = s.deserialize(ic, []stackitem.Item{actualSerialized})
		})
		require.Equal(t, stackitem.Make(42), actualDeserialized)

		t.Run("bad", func(t *testing.T) {
			encoded[0] ^= 0xFF
			require.Panics(t, func() {
				_ = s.deserialize(ic, []stackitem.Item{stackitem.Make(encoded)})
			})
		})
	})
}

func TestStdLibSerializeDeserialize(t *testing.T) {
	s := newStd()
	ic := &interop.Context{VM: vm.New(), DAO: &dao.Simple{}}
	var actual stackitem.Item

	checkSerializeDeserialize := func(t *testing.T, value any, expected stackitem.Item) {
		require.NotPanics(t, func() {
			actual = s.serialize(ic, []stackitem.Item{stackitem.Make(value)})
		})
		require.NotPanics(t, func() {
			actual = s.deserialize(ic, []stackitem.Item{actual})
		})
		require.Equal(t, expected, actual)
	}

	t.Run("Bool", func(t *testing.T) {
		checkSerializeDeserialize(t, true, stackitem.NewBool(true))
	})
	t.Run("ByteArray", func(t *testing.T) {
		checkSerializeDeserialize(t, []byte{1, 2, 3}, stackitem.NewByteArray([]byte{1, 2, 3}))
	})
	t.Run("Integer", func(t *testing.T) {
		checkSerializeDeserialize(t, 48, stackitem.NewBigInteger(big.NewInt(48)))
	})
	t.Run("Array", func(t *testing.T) {
		arr := stackitem.NewArray([]stackitem.Item{
			stackitem.Make(true),
			stackitem.Make(123),
			stackitem.NewMap()})
		checkSerializeDeserialize(t, arr, arr)
	})
	t.Run("Struct", func(t *testing.T) {
		st := stackitem.NewStruct([]stackitem.Item{
			stackitem.Make(true),
			stackitem.Make(123),
			stackitem.NewMap(),
		})
		checkSerializeDeserialize(t, st, st)
	})
	t.Run("Map", func(t *testing.T) {
		item := stackitem.NewMap()
		item.Add(stackitem.Make(true), stackitem.Make([]byte{1, 2, 3}))
		item.Add(stackitem.Make([]byte{0}), stackitem.Make(false))
		checkSerializeDeserialize(t, item, item)
	})
	t.Run("Serialize MapCompat", func(t *testing.T) {
		resHex := "480128036b6579280576616c7565"
		res, err := hex.DecodeString(resHex)
		require.NoError(t, err)

		item := stackitem.NewMap()
		item.Add(stackitem.Make([]byte("key")), stackitem.Make([]byte("value")))
		require.NotPanics(t, func() {
			actual = s.serialize(ic, []stackitem.Item{stackitem.Make(item)})
		})
		bytes, err := actual.TryBytes()
		require.NoError(t, err)
		assert.Equal(t, res, bytes)
	})
	t.Run("Serialize Interop", func(t *testing.T) {
		require.Panics(t, func() {
			actual = s.serialize(ic, []stackitem.Item{stackitem.NewInterop("kek")})
		})
	})
	t.Run("Serialize Array bad", func(t *testing.T) {
		item := stackitem.NewArray([]stackitem.Item{stackitem.NewBool(true), stackitem.NewBool(true)})
		item.Value().([]stackitem.Item)[1] = item
		require.Panics(t, func() {
			actual = s.serialize(ic, []stackitem.Item{item})
		})
	})
	t.Run("Deserialize unknown", func(t *testing.T) {
		data, err := stackitem.Serialize(stackitem.NewBigInteger(big.NewInt(123)))
		require.NoError(t, err)

		data[0] = 0xFF
		require.Panics(t, func() {
			actual = s.deserialize(ic, []stackitem.Item{stackitem.Make(data)})
		})
	})
	t.Run("Deserialize not a byte array", func(t *testing.T) {
		require.Panics(t, func() {
			actual = s.deserialize(ic, []stackitem.Item{stackitem.NewInterop(nil)})
		})
	})
}

func TestMemoryCompare(t *testing.T) {
	s := newStd()
	ic := &interop.Context{VM: vm.New(), DAO: &dao.Simple{}}

	check := func(t *testing.T, result int64, s1, s2 string) {
		actual := s.memoryCompare(ic, []stackitem.Item{stackitem.Make(s1), stackitem.Make(s2)})
		require.Equal(t, big.NewInt(result), actual.Value())
	}

	check(t, -1, "a", "ab")
	check(t, 1, "ab", "a")
	check(t, 0, "ab", "ab")
	check(t, -1, "", "a")
	check(t, 0, "", "")

	t.Run("C# compatibility", func(t *testing.T) {
		// These tests are taken from C# node.
		check(t, -1, "abc", "c")
		check(t, -1, "abc", "d")
		check(t, 0, "abc", "abc")
		check(t, -1, "abc", "abcd")
	})

	t.Run("big arguments", func(t *testing.T) {
		s1 := stackitem.Make(strings.Repeat("x", stdMaxInputLength+1))
		s2 := stackitem.Make("xxx")

		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.memoryCompare(ic, []stackitem.Item{s1, s2}) })

		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.memoryCompare(ic, []stackitem.Item{s2, s1}) })
	})
}

func TestMemorySearch(t *testing.T) {
	s := newStd()
	ic := &interop.Context{VM: vm.New()}

	check := func(t *testing.T, result int64, args ...any) {
		items := make([]stackitem.Item, len(args))
		for i := range args {
			items[i] = stackitem.Make(args[i])
		}

		var actual stackitem.Item
		switch len(items) {
		case 2:
			actual = s.memorySearch2(ic, items)
		case 3:
			actual = s.memorySearch3(ic, items)
		case 4:
			actual = s.memorySearch4(ic, items)
		default:
			panic("invalid args length")
		}
		require.Equal(t, big.NewInt(result), actual.Value())
	}

	t.Run("C# compatibility", func(t *testing.T) {
		// These tests are taken from C# node.
		check(t, 2, "abc", "c", 0)
		check(t, 2, "abc", "c", 1)
		check(t, 2, "abc", "c", 2)
		check(t, -1, "abc", "c", 3)
		check(t, -1, "abc", "d", 0)

		check(t, 2, "abc", "c", 0, false)
		check(t, 2, "abc", "c", 1, false)
		check(t, 2, "abc", "c", 2, false)
		check(t, -1, "abc", "c", 3, false)
		check(t, -1, "abc", "d", 0, false)

		check(t, -1, "abc", "c", 0, true)
		check(t, -1, "abc", "c", 1, true)
		check(t, -1, "abc", "c", 2, true)
		check(t, 2, "abc", "c", 3, true)
		check(t, -1, "abc", "d", 0, true)
	})

	t.Run("boundary indices", func(t *testing.T) {
		arg := stackitem.Make("aaa")
		require.Panics(t, func() {
			s.memorySearch3(ic, []stackitem.Item{arg, arg, stackitem.Make(-1)})
		})
		require.Panics(t, func() {
			s.memorySearch3(ic, []stackitem.Item{arg, arg, stackitem.Make(4)})
		})
		t.Run("still in capacity", func(t *testing.T) {
			require.Panics(t, func() {
				arr := stackitem.NewByteArray(make([]byte, 5, 10))
				s.memorySearch3(ic, []stackitem.Item{arr, arg, stackitem.Make(7)})
			})
			require.Panics(t, func() {
				arr := stackitem.NewByteArray(make([]byte, 5, 10))
				s.memorySearch4(ic, []stackitem.Item{arr, arg,
					stackitem.Make(7), stackitem.Make(true)})
			})
		})
	})

	t.Run("big arguments", func(t *testing.T) {
		s1 := stackitem.Make(strings.Repeat("x", stdMaxInputLength+1))
		s2 := stackitem.Make("xxx")
		start := stackitem.Make(1)
		b := stackitem.Make(true)

		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.memorySearch2(ic, []stackitem.Item{s1, s2}) })

		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.memorySearch2(ic, []stackitem.Item{s2, s1}) })

		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.memorySearch3(ic, []stackitem.Item{s1, s2, start}) })

		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.memorySearch3(ic, []stackitem.Item{s2, s1, start}) })

		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.memorySearch4(ic, []stackitem.Item{s1, s2, start, b}) })

		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.memorySearch4(ic, []stackitem.Item{s2, s1, start, b}) })
	})
}

func TestStringSplit(t *testing.T) {
	s := newStd()
	ic := &interop.Context{VM: vm.New()}

	check := func(t *testing.T, result []string, str, sep string, remove any) {
		args := []stackitem.Item{stackitem.Make(str), stackitem.Make(sep)}
		var actual stackitem.Item
		if remove == nil {
			actual = s.stringSplit2(ic, args)
		} else {
			args = append(args, stackitem.NewBool(remove.(bool)))
			actual = s.stringSplit3(ic, args)
		}

		arr, ok := actual.Value().([]stackitem.Item)
		require.True(t, ok)
		require.Equal(t, len(result), len(arr))
		for i := range result {
			require.Equal(t, stackitem.Make(result[i]), arr[i])
		}
	}

	check(t, []string{"abc"}, "abc", "", nil)
	check(t, []string{"abc"}, "abc", "", true)
	check(t, []string{""}, "", "", nil)
	check(t, []string{""}, "", "", false)
	check(t, []string{}, "", "", true)
	check(t, []string{"a", "c", "", "", "d"}, "abcbbbd", "b", nil)
	check(t, []string{"a", "c", "", "", "d"}, "abcbbbd", "b", false)
	check(t, []string{"a", "c", "d"}, "abcbbbd", "b", true)
	check(t, []string{""}, "", "abc", nil)
	check(t, []string{}, "", "abc", true)

	t.Run("C# compatibility", func(t *testing.T) {
		// These tests are taken from C# node.
		check(t, []string{"a", "b"}, "a,b", ",", nil)
	})

	t.Run("big arguments", func(t *testing.T) {
		s1 := stackitem.Make(strings.Repeat("x", stdMaxInputLength+1))
		s2 := stackitem.Make("xxx")

		require.PanicsWithError(t, "input is too big: 1025 vs 1024",
			func() { s.stringSplit2(ic, []stackitem.Item{s1, s2}) })
	})
}

func TestStd_StrLen(t *testing.T) {
	s := newStd()
	ic := &interop.Context{VM: vm.New()}

	check := func(t *testing.T, expected int64, str string) {
		args := []stackitem.Item{stackitem.Make(str)}
		actual := s.strLen(ic, args)
		l, ok := actual.Value().(*big.Int)
		require.True(t, ok)
		require.Equal(t, expected, l.Int64())
	}

	// These tests are taken from https://github.com/neo-project/neo/pull/2854/files.
	check(t, 1, "🦆")
	check(t, 1, "ã")
	check(t, 1, "a")

	// Count Unicode codepoints instead of grapheme clusters, compat with https://github.com/neo-project/neo/pull/4772.
	check(t, 2, string([]byte{0x61, 0xCC, 0x83}))                                                                                                                                     // a + combining tilde.
	check(t, 2, string([]byte{0xF0, 0x9F, 0x91, 0x8D, 0xF0, 0x9F, 0x8F, 0xBD}))                                                                                                       // thumbsup + skin tone.
	check(t, 7, string([]byte{0xF0, 0x9F, 0x91, 0xA8, 0xE2, 0x80, 0x8D, 0xF0, 0x9F, 0x91, 0xA9, 0xE2, 0x80, 0x8D, 0xF0, 0x9F, 0x91, 0xA7, 0xE2, 0x80, 0x8D, 0xF0, 0x9F, 0x91, 0xA6})) // family ZWJ.
	check(t, 2, string([]byte{0xF0, 0x9F, 0x87, 0xBA, 0xF0, 0x9F, 0x87, 0xB8}))                                                                                                       // flag US.
	check(t, 3, string([]byte{0x65, 0xCC, 0x81, 0xCC, 0x82}))                                                                                                                         // e + two combining marks.

	checkPanics := func(t *testing.T, str string) {
		args := []stackitem.Item{stackitem.Make(str)}
		require.Panics(t, func() { _ = s.strLen(ic, args) })
	}
	checkPanics(t, "\xff")
	checkPanics(t, "\xff ab")
	checkPanics(t, "ab \xff")
	checkPanics(t, "\xe2\x82")
	checkPanics(t, "\xf0\x28\x8c\xbc")
	checkPanics(t, "\x61\xff\x62")
}

func TestStd_HexEncodeDecode(t *testing.T) {
	s := newStd()
	var actual stackitem.Item

	original := []byte("abc")
	hexStr := hex.EncodeToString(original)

	t.Run("hexEncode positive", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.hexEncode(nil, []stackitem.Item{stackitem.Make(original)})
		})
		require.Equal(t, stackitem.Make(hexStr), actual)
	})

	t.Run("hexEncode empty", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.hexEncode(nil, []stackitem.Item{stackitem.Make([]byte{})})
		})
		require.Equal(t, stackitem.Make(""), actual)
	})

	t.Run("hexEncode error big input", func(t *testing.T) {
		bigBytes := make([]byte, stdMaxInputLength+1)
		require.PanicsWithError(t, "input is too big: 1025 vs 1024", func() {
			_ = s.hexEncode(nil, []stackitem.Item{stackitem.Make(bigBytes)})
		})
	})

	t.Run("hexDecode positive", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.hexDecode(nil, []stackitem.Item{stackitem.Make(hexStr)})
		})
		require.Equal(t, stackitem.Make(original), actual)
	})

	t.Run("hexDecode empty", func(t *testing.T) {
		require.NotPanics(t, func() {
			actual = s.hexDecode(nil, []stackitem.Item{stackitem.Make("")})
		})
		require.Equal(t, stackitem.Make([]byte{}), actual)
	})

	t.Run("hexDecode error invalid chars", func(t *testing.T) {
		require.Panics(t, func() {
			_ = s.hexDecode(nil, []stackitem.Item{stackitem.Make("zz")})
		})
	})

	t.Run("hexDecode error invalid conversion", func(t *testing.T) {
		require.Panics(t, func() {
			_ = s.hexDecode(nil, []stackitem.Item{stackitem.NewMap()})
		})
	})

	t.Run("hexDecode error big input", func(t *testing.T) {
		bigBytes := []stackitem.Item{stackitem.NewByteArray(make([]byte, stdMaxInputLength+1))}
		require.PanicsWithError(t, "input is too big: 1025 vs 1024", func() {
			_ = s.hexDecode(nil, bigBytes)
		})
	})
}
