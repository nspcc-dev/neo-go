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
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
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
	t.Run("converts mutable nested struct fields", func(t *testing.T) {
		const src = `package foo
			type value struct { v nestedValue }
			type nestedValue struct { data []byte }
			func Main(data []byte) []byte {
				var item any = value{v: nestedValue{data: data}}
				return item.(value).v.data
			}`

		v := vmAndCompile(t, src)
		v.Estack().PushItem(stackitem.NewByteArray([]byte{42}))

		require.NoError(t, v.Run())
		require.Equal(t, 1, v.Estack().Len())
		require.Equal(t, stackitem.BufferT, v.Estack().Peek(0).Item().Type())
		assertResult(t, v, []byte{42})
	})

	t.Run("converts mutable array elements", func(t *testing.T) {
		const src = `package foo
			func Main(data []byte) []byte {
				var item any = [][]byte{data}
				return item.([][]byte)[0]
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

func TestTypeAssertionMutableContainers(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
		typ   string
		field string
	}{
		{"slice", "[][]byte{data, data}", "[][]byte", "v[1]"},
		{"array", "[2][]byte{data, data}", "[2][]byte", "v[1]"},
		{"slice of structs", "[]nestedValue{{data: data}, {data: data}}", "[]nestedValue", "v[1].data"},
		{"array of structs", "[2]nestedValue{{data: data}, {data: data}}", "[2]nestedValue", "v[1].data"},
		{"struct slice struct", "value{items: []nestedValue{{data: data}, {data: data}}}", "value", "v.items[1].data"},
		{"nested slices", "[][][]byte{{data}, {data, data}}", "[][][]byte", "v[1][1]"},
		{"named slice", "values{{data: data}, {data: data}}", "values", "v[1].data"},
		{"nested pointer", "value{ptr: &nestedValue{data: data}}", "value", "v.ptr.data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf(`package foo
				type bytes []byte
				type nestedValue struct { n int; data bytes; s string }
				type values []nestedValue
				type value struct { items []nestedValue; ptr *nestedValue }
				func Main(data []byte) []byte {
					var item any = %s
					v := item.(%s)
					%s[0]++
					return %s
				}`, tc.value, tc.typ, tc.field, tc.field)
			v := vmAndCompile(t, src)
			v.Estack().PushItem(stackitem.NewByteArray([]byte{42}))
			require.NoError(t, v.Run())
			require.Equal(t, 1, v.Estack().Len())
			require.Equal(t, stackitem.BufferT, v.Estack().Peek(0).Item().Type())
			assertResult(t, v, []byte{43})
		})
	}
}

func TestTypeAssertionRecursiveFields(t *testing.T) {
	const src = `package foo
		type value struct { data []byte; next *value; children []value }
		func Main(data []byte) int {
			var item any = value{
				data: data,
				next: &value{data: data, next: &value{data: data}},
				children: []value{{data: data}, {data: data}},
			}
			v := item.(value)
			v.data[0]++
			v.next.data[0]++
			v.next.next.data[0]++
			v.children[0].data[0]++
			v.children[1].data[0]++
			return int(v.data[0]) + int(v.next.data[0]) + int(v.next.next.data[0]) +
				int(v.children[0].data[0]) + int(v.children[1].data[0])
		}`
	v := vmAndCompile(t, src)
	v.Estack().PushItem(stackitem.NewByteArray([]byte{42}))
	runAndCheck(t, v, big.NewInt(215))
}

func TestTypeAssertionNilStruct(t *testing.T) {
	const src = `package foo
		type inner struct { data []byte }
		type outer struct { v inner }
		func Main(item any) *outer { return item.(*outer) }`
	v := vmAndCompile(t, src)
	v.Estack().PushItem(stackitem.Null{})
	runAndCheck(t, v, nil)
}

func TestTypeAssertionByteArrayValueSemantics(t *testing.T) {
	bs := func() stackitem.Item { return stackitem.NewByteArray([]byte{1, 2, 3, 4}) }
	st := func(items ...stackitem.Item) stackitem.Item { return stackitem.NewStruct(items) }
	for _, tc := range []struct {
		name string
		src  string
		item func() stackitem.Item
	}{
		{"struct equality", `type T struct { d [4]byte }
			func Main(a, b any) bool { return a.(T) == b.(T) }`,
			func() stackitem.Item { return st(bs()) }},
		{"field equality", `type T struct { d [4]byte }
			func Main(a, b any) bool { return a.(T).d == b.(T).d }`,
			func() stackitem.Item { return st(bs()) }},
		{"nested array equality", `func Main(a, b any) bool { return a.([2][4]byte) == b.([2][4]byte) }`,
			func() stackitem.Item { return st(bs(), bs()) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := vmAndCompile(t, "package foo\n"+tc.src)
			v.Estack().PushItem(tc.item())
			v.Estack().PushItem(tc.item())
			runAndCheck(t, v, true)
		})
	}
	t.Run("map key", func(t *testing.T) {
		const src = `package foo
			type T struct { d [4]byte }
			func Main(a any) int {
				m := map[[4]byte]int{}
				m[a.(T).d] = 7
				return m[a.(T).d]
			}`
		v := vmAndCompile(t, src)
		v.Estack().PushItem(st(bs()))
		runAndCheck(t, v, big.NewInt(7))
	})
}

func TestTypeAssertionRecursiveScriptSize(t *testing.T) {
	for _, typ := range []string{"node", "*node", "alias"} {
		for fields := 2; fields <= 5; fields++ {
			t.Run(fmt.Sprintf("%s/%d", typ, fields), func(t *testing.T) {
				var decl strings.Builder
				for i := range fields {
					fmt.Fprintf(&decl, "n%d *node;", i)
				}
				src := fmt.Sprintf(`package foo
					type node struct { data []byte; %s }
					type alias = node
					func Main(item any) any { return item.(%s) }`, decl.String(), typ)
				v, _, script := vmAndCompileInterop(t, src)
				t.Logf("script size: %d bytes", len(script))
				require.LessOrEqual(t, len(script), 160)
				items := []stackitem.Item{stackitem.NewByteArray([]byte{42})}
				for range fields {
					leaf := []stackitem.Item{stackitem.NewByteArray([]byte{42})}
					for range fields {
						leaf = append(leaf, stackitem.Null{})
					}
					items = append(items, stackitem.NewStruct(leaf))
				}
				v.Estack().PushItem(stackitem.NewStruct(items))
				require.NoError(t, v.Run())
				require.Equal(t, 1, v.Estack().Len())
				result := v.Estack().Pop().Item().Value().([]stackitem.Item)
				require.Equal(t, stackitem.NewBuffer([]byte{42}), result[0])
				for _, child := range result[1:] {
					require.Equal(t, stackitem.NewBuffer([]byte{42}), child.Value().([]stackitem.Item)[0])
				}
			})
		}
	}
}

func TestTypeAssertionMutuallyRecursiveFields(t *testing.T) {
	const src = `package foo
		type node struct { a *link; b *link; data []byte }
		type link struct { next *node }
		func Main(item any) int {
			v := item.(node)
			v.data[0]++
			v.a.next.data[0]++
			v.b.next.data[0]++
			return int(v.data[0]) + int(v.a.next.data[0]) + int(v.b.next.data[0])
		}`
	v, _, script := vmAndCompileInterop(t, src)
	t.Logf("script size: %d bytes", len(script))
	require.LessOrEqual(t, len(script), 200)
	child := func() stackitem.Item {
		return stackitem.NewStruct([]stackitem.Item{stackitem.NewStruct([]stackitem.Item{
			stackitem.Null{}, stackitem.Null{}, stackitem.NewByteArray([]byte{42}),
		})})
	}
	v.Estack().PushItem(stackitem.NewStruct([]stackitem.Item{
		child(), child(), stackitem.NewByteArray([]byte{42}),
	}))
	runAndCheck(t, v, big.NewInt(129))
}

func TestTypeAssertionConversionCalls(t *testing.T) {
	for _, tc := range []struct {
		name  string
		types string
		calls int
	}{
		{"dead cycle", "type dead struct { next *dead }; type live struct { data []byte; d *dead }", 0},
		{"nested cycle", "type node struct { data []byte; next *node }; type live struct { n node }", 2},
		{"shared nested cycle", "type node struct { data []byte; next *node }; type live struct { a node; b node }", 3},
		{"aliased nested cycle", "type node struct { data []byte; next *alias }; type alias = node; type live struct { a node; b alias }", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf(`package foo
				%s
				func Main(item any) any { return item.(live) }`, tc.types)
			checkCallCount(t, src, tc.calls, 1, 0)
		})
	}
}

func TestTypeAssertionPreservesStructReferences(t *testing.T) {
	const src = `package foo
		type value struct { data []byte; n int }
		func Main(data []byte) int {
			p := &value{data: data}
			var item any = []*value{p, p}
			v := item.([]*value)
			v[0].data[0]++
			v[1].n = 7
			return int(p.data[0]) + p.n
		}`
	v := vmAndCompile(t, src)
	v.Estack().PushItem(stackitem.NewByteArray([]byte{42}))
	runAndCheck(t, v, big.NewInt(50))
}

func TestTypeAssertionSliceElements(t *testing.T) {
	const src = `package foo
		func Main(item any) [][]byte { return item.([][]byte) }`
	for _, size := range []int{0, 1, 2, 1024} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			items := make([]stackitem.Item, size)
			for i := range items {
				items[i] = stackitem.NewByteArray([]byte{byte(i)})
			}
			v := vmAndCompile(t, src)
			v.Estack().PushItem(stackitem.NewArray(items))
			require.NoError(t, v.Run())
			require.Equal(t, 1, v.Estack().Len())
			result := v.Estack().Pop().Item().Value().([]stackitem.Item)
			require.Len(t, result, size)
			for i := range result {
				require.Equal(t, stackitem.NewBuffer([]byte{byte(i)}), result[i])
			}
		})
	}
	t.Run("nil and buffer elements", func(t *testing.T) {
		buffer := stackitem.NewBuffer([]byte{42})
		v := vmAndCompile(t, src)
		v.Estack().PushItem(stackitem.NewArray([]stackitem.Item{stackitem.Null{}, buffer}))
		require.NoError(t, v.Run())
		require.Equal(t, 1, v.Estack().Len())
		result := v.Estack().Pop().Item().Value().([]stackitem.Item)
		require.Equal(t, stackitem.Null{}, result[0])
		require.Same(t, buffer, result[1])
	})
	t.Run("nil slice", func(t *testing.T) {
		v := vmAndCompile(t, src)
		v.Estack().PushItem(stackitem.Null{})
		runAndCheck(t, v, nil)
	})
}

func TestTypeAssertionUnchangedScript(t *testing.T) {
	for _, tc := range []struct {
		typ     string
		neoType stackitem.Type
	}{
		{"struct { n int; s string }", stackitem.StructT},
		{"struct { v struct { data []int }; items [][]string }", stackitem.StructT},
		{"[]int", stackitem.ArrayT},
		{"[][]string", stackitem.ArrayT},
		{"[]struct { n int; s string }", stackitem.ArrayT},
		{"[2][]int", stackitem.StructT},
		{"struct { next *value; children []value; n int }", stackitem.StructT},
		{"[]byte", stackitem.BufferT},
	} {
		t.Run(tc.typ, func(t *testing.T) {
			src := fmt.Sprintf(`package foo
				type value %s
				func Main(item any) any { return item.(value) }`, tc.typ)
			script, err := compiler.Compile("foo.go", strings.NewReader(src))
			require.NoError(t, err)
			expected := []byte{
				byte(opcode.INITSLOT), 0, 1,
				byte(opcode.LDARG0), byte(opcode.DUP),
				byte(opcode.ISTYPE), byte(tc.neoType),
				byte(opcode.JMPIF), 4,
				byte(opcode.CONVERT), byte(tc.neoType),
			}
			if tc.typ == "[2][]int" {
				expected = append(expected, byte(opcode.NEWARRAY0), byte(opcode.DUP),
					byte(opcode.ROT), byte(opcode.APPEND), byte(opcode.POPITEM))
			}
			require.Equal(t, append(expected, byte(opcode.RET)), script)
		})
	}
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

func TestParenthesizedTypeConversionNotSupported(t *testing.T) {
	src := `package foo
	func Main() int {
		m := map[string]int{}
		key := (string)([]byte{42})
		return m[key]
	}`
	_, _, err := compiler.CompileWithOptions("foo.go", strings.NewReader(src), nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "not supported")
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
