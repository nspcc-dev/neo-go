package compiler_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/compiler"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/trigger"
	"github.com/nspcc-dev/neo-go/pkg/vm"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
)

type convertTestCase struct {
	returnType string
	argValue   string
	result     any
}

func getFunctionName(typ string) string {
	switch typ {
	case "bool":
		return "Bool"
	case "[]byte":
		return "Bytes"
	case "int":
		return "Integer"
	}
	panic("invalid type")
}

func TestConvert(t *testing.T) {
	srcTmpl := `func F%d() %s {
		arg := %s
		return convert.To%s(arg)
	}
	`

	convertTestCases := []convertTestCase{
		{"bool", "true", true},
		{"bool", "false", false},
		{"bool", "12", true},
		{"bool", "0", false},
		{"bool", "[]byte{0, 1, 0}", true},
		{"bool", "[]byte{0}", true},
		{"bool", `""`, false},
		{"int", "true", big.NewInt(1)},
		{"int", "false", big.NewInt(0)},
		{"int", "12", big.NewInt(12)},
		{"int", "0", big.NewInt(0)},
		{"int", "[]byte{0, 1, 0}", big.NewInt(256)},
		{"int", "[]byte{0}", big.NewInt(0)},
		{"[]byte", "true", []byte{1}},
		{"[]byte", "false", []byte{0}},
		{"[]byte", "12", []byte{0x0C}},
		{"[]byte", "0", []byte{}},
		{"[]byte", "[]byte{0, 1, 0}", []byte{0, 1, 0}},
	}

	srcBuilder := bytes.NewBuffer([]byte(`package testcase
		import "github.com/nspcc-dev/neo-go/pkg/interop/convert"
	`))
	for i, tc := range convertTestCases {
		name := getFunctionName(tc.returnType)
		_, err := fmt.Fprintf(srcBuilder, srcTmpl, i, tc.returnType, tc.argValue, name)
		require.NoError(t, err)
	}

	ne, di, err := compiler.CompileWithOptions("file.go", strings.NewReader(srcBuilder.String()), nil)
	require.NoError(t, err)

	for i, tc := range convertTestCases {
		v := vm.New()
		t.Run(tc.argValue+getFunctionName(tc.returnType), func(t *testing.T) {
			v.Reset(trigger.Application)
			invokeMethod(t, fmt.Sprintf("F%d", i), ne.Script, v, di)
			runAndCheck(t, v, tc.result)
		})
	}
}

func TestTypeAssertion(t *testing.T) {
	t.Run("inside return statement", func(t *testing.T) {
		src := `package foo
				func Main() int {
					a := []byte{1}
					var u any
					u = a
					return u.(int)
				}`
		eval(t, src, big.NewInt(1))
	})
	t.Run("inside general declaration", func(t *testing.T) {
		src := `package foo
				func Main() int {
					a := []byte{1}
					var u any
					u = a
					var ret = u.(int)
					return ret
				}`
		eval(t, src, big.NewInt(1))
	})
	t.Run("inside assignment statement", func(t *testing.T) {
		src := `package foo
				func Main() int {
					a := []byte{1}
					var u any
					u = a
					var ret int
					ret = u.(int)
					return ret
				}`
		eval(t, src, big.NewInt(1))
	})
	t.Run("inside definition statement", func(t *testing.T) {
		src := `package foo
				func Main() int {
					a := []byte{1}
					var u any
					u = a
					ret := u.(int)
					return ret
				}`
		eval(t, src, big.NewInt(1))
	})
	t.Run("pointer to structure", func(t *testing.T) {
		src := `package main
		type A struct {
			a int
			b bool
		}
		func getA() any {
			return &A{a: 42, b: true}
		}
		func Main() int {
			myA := getA().(*A)
			if !myA.b {
				return -1
			}
			return myA.a
		}`
		eval(t, src, big.NewInt(42))
	})
	t.Run("pointer to named type to structure", func(t *testing.T) {
		src := `package main
		type A struct {
			a int
			b bool
		}
		type B A
		func getB() any {
			return &B{a: 42, b: true}
		}
		func Main() int {
			myB := getB().(*B)
			if !myB.b {
				return -1
			}
			return myB.a
		}`
		eval(t, src, big.NewInt(42))
	})
	t.Run("pointer to named type to structure", func(t *testing.T) {
		src := `package main
		type A struct {
			a int
			b bool
		}
		type B *A
		func getB() any {
			return B(&A{a: 42, b: true})
		}
		func Main() int {
			myB := getB().(B)
			if !myB.b {
				return -1
			}
			return myB.a
		}`
		eval(t, src, big.NewInt(42))
	})
	t.Run("pointer not to structure", func(t *testing.T) {
		src := `package main
		func noIntPtr() any {
			return 0
		}
		func Main() int {
			_ = noIntPtr().(*int)
			return 0
		}`
		_, _, err := compiler.CompileWithOptions("foo.go", strings.NewReader(src), nil)
		require.Error(t, err)
	})
	t.Run("converts mutable struct fields", func(t *testing.T) {
		src := `package foo
			type value struct {
				data []byte
			}
			func Main(data []byte) []byte {
				var item any = value{data: data}
				return item.(value).data
			}`

		v := vmAndCompile(t, src)
		v.Estack().PushItem(stackitem.NewByteArray([]byte{42}))

		require.NoError(t, v.Run())
		require.Equal(t, 1, v.Estack().Len())
		require.Equal(t, stackitem.BufferT, v.Estack().Peek(0).Item().Type())
		assertResult(t, v, []byte{42})
	})
	t.Run("allows mutable struct field assignment", func(t *testing.T) {
		src := `package foo
			type value struct {
				data []byte
			}
			func Main() int {
				var item any = value{data: []byte{42}}
				v := item.(value)
				v.data[0]++
				return int(v.data[0])
			}`

		eval(t, src, big.NewInt(43))
	})
}

func TestTypeAssertionWithOK(t *testing.T) {
	t.Run("inside general declaration", func(t *testing.T) {
		src := `package foo
				func Main() bool {
					a := 1
					var u any
					u = a
					var _, ok = u.(int)	// *ast.GenDecl
					return ok
				}`
		_, _, err := compiler.CompileWithOptions("foo.go", strings.NewReader(src), nil)
		require.Error(t, err)
		require.ErrorIs(t, err, compiler.ErrUnsupportedTypeAssertion)
	})
	t.Run("inside assignment statement", func(t *testing.T) {
		src := `package foo
				func Main() bool {
					a := 1
					var u any
					u = a
					var ok bool
					_, ok = u.(int)	// *ast.AssignStmt
					return ok
				}`
		_, _, err := compiler.CompileWithOptions("foo.go", strings.NewReader(src), nil)
		require.Error(t, err)
		require.ErrorIs(t, err, compiler.ErrUnsupportedTypeAssertion)
	})
	t.Run("inside definition statement", func(t *testing.T) {
		src := `package foo
				func Main() bool {
					a := 1
					var u any
					u = a
					_, ok := u.(int)	// *ast.AssignStmt
					return ok
				}`
		_, _, err := compiler.CompileWithOptions("foo.go", strings.NewReader(src), nil)
		require.Error(t, err)
		require.ErrorIs(t, err, compiler.ErrUnsupportedTypeAssertion)
	})
}

func TestTypeConversion(t *testing.T) {
	src := `package foo
	type myInt int
	func Main() int32 {
		var a int32 = 41
		b := myInt(a)
		incMy := func(x myInt) myInt { return x + 1 }
		c := incMy(b)
		return int32(c)
	}`

	eval(t, src, big.NewInt(42))
}

func TestSelectorTypeConversion(t *testing.T) {
	src := `package foo
	import "github.com/nspcc-dev/neo-go/pkg/compiler/testdata/types"
	import "github.com/nspcc-dev/neo-go/pkg/interop/util"
	import "github.com/nspcc-dev/neo-go/pkg/interop"
	func Main() int {
		var a int
		if util.Equals(types.Buffer(nil), nil) {
			a += 1
		}

	    // Buffer != ByteArray
		if util.Equals(types.Buffer("\x12"), "\x12") {
			a += 10
		}

		tmp := []byte{0x23}
		if util.Equals(types.ByteString(tmp), "\x23") {
			a += 100
		}

		addr := "aaaaaaaaaaaaaaaaaaaa"
		buf := []byte(addr)
		if util.Equals(interop.Hash160(addr), interop.Hash160(buf)) {
			a += 1000
		}
		return a
	}`
	eval(t, src, big.NewInt(1101))
}

func TestTypeConversionString(t *testing.T) {
	src := `package foo
	type mystr string
	func Main() mystr {
		b := []byte{'l', 'a', 'm', 'a', 'o'}
		s := mystr(b)
		b[0] = 'u'
		return s
	}`
	eval(t, src, []byte("lamao"))
}

func TestParenthesizedTypeConversion(t *testing.T) {
	runTestCases(t, []testCase{
		{
			"bytes to string",
			`package foo
			func Main() int {
				m := map[string]int{"*": 42}
				key := (string)([]byte{42})
				return m[key]
			}`,
			big.NewInt(42),
		},
		{
			"bytes to named string",
			`package foo
			type mystr string
			func Main() mystr {
				b := []byte{'l', 'o'}
				s := (mystr)(b)
				b[0] = 'u'
				return s
			}`,
			[]byte("lo"),
		},
		{
			"string to bytes",
			`package foo
			func Main() []byte {
				b := ([]byte)("ab")
				b[0] = 'x'
				return b
			}`,
			[]byte("xb"),
		},
		{
			"slice to array",
			`package foo
			func Main() int {
				s := []int{1, 2, 3}
				a := ([2]int)(s)
				return a[1]
			}`,
			big.NewInt(2),
		},
		{
			"bytes to interop type",
			`package foo
			import "github.com/nspcc-dev/neo-go/pkg/interop"
			func Main() bool {
				buf := []byte("aaaaaaaaaaaaaaaaaaaa")
				return (interop.Hash160)(buf).Equals(interop.Hash160("aaaaaaaaaaaaaaaaaaaa"))
			}`,
			true,
		},
		{
			"nested parentheses",
			`package foo
			func Main() int {
				m := map[string]int{"*": 42}
				return m[((string))([]byte{42})]
			}`,
			big.NewInt(42),
		},
		{
			"integer",
			`package foo
			func Main() int {
				var a int32 = 41
				return (int)(a) + 1
			}`,
			big.NewInt(42),
		},
		{
			"interface",
			`package foo
			func Main() int {
				return (any)(42).(int)
			}`,
			big.NewInt(42),
		},
		{
			"pointer",
			`package foo
			type S struct{ A int }
			func Main() int {
				p := &S{A: 42}
				return (*S)(p).A
			}`,
			big.NewInt(42),
		},
		{
			"map",
			`package foo
			type M map[string]int
			func Main() int {
				m := M{"a": 42}
				return (map[string]int)(m)["a"]
			}`,
			big.NewInt(42),
		},
		{
			"func, invoked in place",
			`package foo
			func Main() int {
				x := func() int { return 42 }
				return (func() int)(x)()
			}`,
			big.NewInt(42),
		},
		{
			"named func, invoked in place",
			`package foo
			type F func(int) int
			func Main() int {
				x := func(a int) int { return a + 1 }
				return (F)(x)(41)
			}`,
			big.NewInt(42),
		},
		{
			"func without result, invoked in place",
			`package foo
			var a int
			func Main() int {
				x := func() { a = 42 }
				(func())(x)()
				return a
			}`,
			big.NewInt(42),
		},
		{
			"map without parentheses",
			`package foo
			type M map[string]int
			func Main() int {
				m := M{"a": 42}
				return map[string]int(m)["a"]
			}`,
			big.NewInt(42),
		},
		{
			"struct",
			`package foo
			type S struct{ A int }
			func Main() int {
				s := S{A: 41}
				c := (struct{ A int })(s)
				c.A++
				return s.A*100 + c.A
			}`,
			big.NewInt(4142),
		},
		{
			"struct without parentheses",
			`package foo
			type S struct{ A int }
			func Main() int {
				s := S{A: 41}
				c := struct{ A int }(s)
				c.A++
				return s.A*100 + c.A
			}`,
			big.NewInt(4142),
		},
	})
	t.Run("zero-argument call of func variable from another file", func(t *testing.T) {
		src := `package foo
			import "github.com/nspcc-dev/neo-go/pkg/compiler/testdata/convert"
			func Main() int {
				return convert.Call()
			}`
		_, _, err := compiler.CompileWithOptions("foo.go", strings.NewReader(src), nil)
		require.NoError(t, err)
	})
	t.Run("unsupported", func(t *testing.T) {
		for name, src := range map[string]string{
			"slice to array pointer": `package foo
				func Main() int {
					s := []int{1, 2, 3}
					return len((*[2]int)(s))
				}`,
			"bytes to named array pointer": `package foo
				type A [2]byte
				func Main() int {
					s := []byte{1, 2, 3}
					return len((*A)(s))
				}`,
			"slice to named array pointer type": `package foo
				type P *[2]int
				func Main() int {
					s := []int{1, 2, 3}
					return len(P(s))
				}`,
			"slice to imported array pointer type": `package foo
				import "github.com/nspcc-dev/neo-go/pkg/compiler/testdata/convert"
				func Main() int {
					s := []int{1, 2, 3}
					return len((convert.P)(s))
				}`,
			"named chan": `package foo
				type C chan int
				func Main() int {
					var c C
					_ = (C)(c)
					return 0
				}`,
			"chan": `package foo
				type C chan int
				func Main() int {
					var c C
					_ = (chan int)(c)
					return 0
				}`,
		} {
			t.Run(name, func(t *testing.T) {
				_, _, err := compiler.CompileWithOptions("foo.go", strings.NewReader(src), nil)
				require.ErrorContains(t, err, "not supported")
			})
		}
	})
}

func TestInterfaceTypeConversion(t *testing.T) {
	src := `package foo
	func Main() int {
		a := 1
		b := any(a).(int)
		return b
	}`
	eval(t, src, big.NewInt(1))
}

func TestConvert_Uint(t *testing.T) {
	nums := []uint64{
		0,
		1,
		127,
		128,
		255,
		256,
		1024,
		1<<16 - 1,
		1 << 16,
		1<<32 - 1,
		1 << 32,
		1<<64 - 1,
	}

	var (
		countUint64 = len(nums)
		countUint32 = len(nums) - 2
		countUint16 = len(nums) - 4
		countUint8  = 5
	)

	testCases := []struct {
		nums       []uint64
		offset     int
		typ        string
		helperType string
		endians    map[string]func([]byte, uint64)
	}{
		{
			nums:       nums[:countUint64],
			typ:        "uint64",
			helperType: "Uint64",
			endians: map[string]func([]byte, uint64){
				"LE": binary.LittleEndian.PutUint64,
				"BE": binary.BigEndian.PutUint64,
			},
		},
		{
			nums:       nums[:countUint32],
			offset:     4,
			typ:        "uint32",
			helperType: "Uint32",
			endians: map[string]func([]byte, uint64){
				"LE": binary.LittleEndian.PutUint64,
				"BE": binary.BigEndian.PutUint64,
			},
		},
		{
			nums:       nums[:countUint16],
			offset:     6,
			typ:        "uint16",
			helperType: "Uint16",
			endians: map[string]func([]byte, uint64){
				"LE": binary.LittleEndian.PutUint64,
				"BE": binary.BigEndian.PutUint64,
			},
		},
		{
			nums:       nums[:countUint8],
			offset:     7,
			typ:        "uint8",
			helperType: "Uint8",
			endians: map[string]func([]byte, uint64){
				"": binary.LittleEndian.PutUint64,
			},
		},
	}

	srcToBytesTmpl := `package foo
		import "github.com/nspcc-dev/neo-go/pkg/interop/convert"
	
		func Main(args []any) []byte {
			return convert.%sToBytes%s(args[0].(%s))
		}
	`

	srcFromBytesTmpl := `package foo
		import "github.com/nspcc-dev/neo-go/pkg/interop/convert"
	
		func Main(args []any) %s {
			return convert.Bytes%sTo%s(args[0].([]byte))
		}
	`

	srcCompatibilityCheckTmpl := `package foo
		import "github.com/nspcc-dev/neo-go/pkg/interop/convert"
		func Main(args []any) %s {
			data := convert.%sToBytes%s(args[0].(%s))
			return convert.Bytes%sTo%s(data)
		}
	`

	for _, tc := range testCases {
		for endian, convertFunc := range tc.endians {
			srcToBytes := fmt.Sprintf(srcToBytesTmpl, tc.helperType, endian, tc.typ)
			srcFromBytes := fmt.Sprintf(srcFromBytesTmpl, tc.typ, endian, tc.helperType)
			srcCompatibilityCheck := fmt.Sprintf(srcCompatibilityCheckTmpl,
				tc.typ, tc.helperType, endian, tc.typ, endian, tc.helperType,
			)

			buf := make([]byte, 8)
			data := buf[:8-tc.offset]
			if endian == "BE" {
				data = buf[tc.offset:]
			}

			for _, num := range tc.nums {
				convertFunc(buf, num)
				evalWithArgs(t, srcToBytes, nil, []stackitem.Item{stackitem.Make(num)}, data)
				evalWithArgs(t, srcFromBytes, nil, []stackitem.Item{stackitem.Make(data)},
					new(big.Int).SetUint64(num),
				)
				evalWithArgs(t, srcCompatibilityCheck, nil, []stackitem.Item{stackitem.Make(num)},
					new(big.Int).SetUint64(num),
				)
			}
		}
	}
}
