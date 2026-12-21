package vm

import (
	"encoding/hex"
	"math/big"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/smartcontract/callflag"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/trigger"
	"github.com/nspcc-dev/neo-go/pkg/util"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/nspcc-dev/neo-go/pkg/vm/vmstate"
	"github.com/stretchr/testify/require"
)

func TestRefCounter_Add(t *testing.T) {
	r := newRefCounter()

	require.Equal(t, 0, int(*r))

	r.Add(stackitem.Null{})
	require.Equal(t, 1, int(*r))

	r.Add(stackitem.Null{})
	require.Equal(t, 2, int(*r)) // count scalar items twice

	arr := stackitem.NewArray([]stackitem.Item{stackitem.NewByteArray([]byte{1}), stackitem.NewBool(false)})
	r.Add(arr)
	require.Equal(t, 5, int(*r)) // array + 2 elements

	r.Add(arr)
	require.Equal(t, 6, int(*r)) // count only array

	r.Remove(arr)
	require.Equal(t, 5, int(*r))

	r.Remove(arr)
	require.Equal(t, 2, int(*r))

	m := stackitem.NewMap()
	m.Add(stackitem.NewByteArray([]byte("some")), stackitem.NewBool(false))
	r.Add(m)
	require.Equal(t, 5, int(*r)) // map + key + value

	r.Add(m)
	require.Equal(t, 6, int(*r)) // map only

	r.Remove(m)
	require.Equal(t, 5, int(*r))

	r.Remove(m)
	require.Equal(t, 2, int(*r))
}

func TestRefCounterDupPopItem(t *testing.T) {
	prog := makeProgram(opcode.DUP, opcode.POPITEM)
	v := load(prog)
	v.estack.PushVal(stackitem.NewArray([]stackitem.Item{stackitem.Make(42), stackitem.Make(42)}))
	require.Equal(t, 3, int(v.refs)) // One array reference, two elements inside.
	runVM(t, v)
	// After DUP: Two array references, two elements inside.
	// After POPITEM: One array reference, one element inside, one element outside (on the stack).
	require.Equal(t, 2, v.estack.Len())
	require.Equal(t, 3, int(v.refs))
	_ = v.estack.Pop()
	require.Equal(t, 1, v.estack.Len())
	require.Equal(t, 2, int(v.refs))
	_ = v.estack.Pop()
	require.Equal(t, 0, v.estack.Len())
	require.Equal(t, 0, int(v.refs))
}

func TestRefCounterPopItem(t *testing.T) {
	prog := makeProgram(opcode.POPITEM)
	v := load(prog)
	v.estack.PushVal(stackitem.NewArray([]stackitem.Item{stackitem.Make(42)}))
	require.Equal(t, 2, int(v.refs))
	runVM(t, v)
	require.Equal(t, 1, v.estack.Len())
	require.Equal(t, 1, int(v.refs))
	_ = v.estack.Pop()
	require.Equal(t, 0, v.estack.Len())
	require.Equal(t, 0, int(v.refs))
}

func TestRefCounterAppend(t *testing.T) {
	prog := makeProgram(opcode.APPEND)
	v := load(prog)
	v.estack.PushVal(stackitem.NewArray([]stackitem.Item{}))
	v.estack.PushVal(stackitem.Make(42))
	require.Equal(t, 2, int(v.refs))
	runVM(t, v)
	require.Equal(t, 0, v.estack.Len())
	require.Equal(t, 0, int(v.refs))
}

func TestRefCounterDupAppend(t *testing.T) {
	prog := makeProgram(opcode.DUP, opcode.PUSH0, opcode.APPEND)
	v := load(prog)
	v.estack.PushVal(stackitem.NewArray([]stackitem.Item{}))
	require.Equal(t, 1, int(v.refs))
	runVM(t, v)
	require.Equal(t, 1, v.estack.Len())
	require.Equal(t, 2, int(v.refs))
	_ = v.estack.Pop()
	require.Equal(t, 0, v.estack.Len())
	require.Equal(t, 0, int(v.refs))
}

func TestRefCounterSetItemMap(t *testing.T) {
	prog := makeProgram(opcode.SETITEM)
	v := load(prog)
	v.estack.PushVal(stackitem.NewMap())
	v.estack.PushVal(stackitem.Make(0))
	v.estack.PushVal(stackitem.Make(100500))
	require.Equal(t, 3, int(v.refs))
	runVM(t, v)
	require.Equal(t, 0, v.estack.Len())
	require.Equal(t, 0, int(v.refs))
}

func TestRefCounterDupSetItemMap(t *testing.T) {
	prog := makeProgram(opcode.DUP, opcode.PUSH0, opcode.PUSH1, opcode.SETITEM)
	v := load(prog)
	v.estack.PushVal(stackitem.NewMap())
	require.Equal(t, 1, int(v.refs))
	runVM(t, v)
	require.Equal(t, 1, v.estack.Len())
	require.Equal(t, 3, int(v.refs))
	_ = v.estack.Pop()
	require.Equal(t, 0, v.estack.Len())
	require.Equal(t, 0, int(v.refs))
}

func TestRefCounterSetItemArray(t *testing.T) {
	prog := makeProgram(opcode.SETITEM)
	v := load(prog)
	v.estack.PushVal(stackitem.NewArray([]stackitem.Item{stackitem.Make(42)}))
	v.estack.PushVal(stackitem.Make(0))
	v.estack.PushVal(stackitem.NewArray([]stackitem.Item{stackitem.Make(42)}))
	require.Equal(t, 5, int(v.refs))
	runVM(t, v)
	require.Equal(t, 0, v.estack.Len())
	require.Equal(t, 0, int(v.refs))
}

func TestRefCounterRemove(t *testing.T) {
	for typ, newTyp := range map[string]func() stackitem.Item{
		"array":  func() stackitem.Item { return stackitem.NewArray([]stackitem.Item{stackitem.Make(42)}) },
		"struct": func() stackitem.Item { return stackitem.NewStruct([]stackitem.Item{stackitem.Make(42)}) },
		"map": func() stackitem.Item {
			return stackitem.NewMapWithValue([]stackitem.MapElement{{Key: stackitem.Make(0), Value: stackitem.Make(42)}})
		},
	} {
		t.Run(typ, func(t *testing.T) {
			var keyCount int
			if typ == "map" {
				keyCount++
			}
			prog := makeProgram(opcode.REMOVE)
			v := load(prog)
			v.estack.PushVal(newTyp())
			v.estack.PushVal(stackitem.Make(0))
			require.Equal(t, 3+keyCount, int(v.refs))
			runVM(t, v)
			require.Equal(t, 0, v.estack.Len())
			require.Equal(t, 0, int(v.refs))
		})
	}
}

func TestRefCounterDupRemove(t *testing.T) {
	for typ, newTyp := range map[string]func() stackitem.Item{
		"array":  func() stackitem.Item { return stackitem.NewArray([]stackitem.Item{stackitem.Make(42)}) },
		"struct": func() stackitem.Item { return stackitem.NewStruct([]stackitem.Item{stackitem.Make(42)}) },
		"map": func() stackitem.Item {
			return stackitem.NewMapWithValue([]stackitem.MapElement{{Key: stackitem.Make(0), Value: stackitem.Make(42)}})
		},
	} {
		t.Run(typ, func(t *testing.T) {
			var keyCount int
			if typ == "map" {
				keyCount++
			}
			prog := makeProgram(opcode.DUP, opcode.PUSH0, opcode.REMOVE)
			v := load(prog)
			v.estack.PushVal(newTyp())
			require.Equal(t, 2+keyCount, int(v.refs))
			runVM(t, v)
			require.Equal(t, 1, v.estack.Len())
			require.Equal(t, 1, int(v.refs))
		})
	}
}

func TestRefCounterClearItems(t *testing.T) {
	for typ, newTyp := range map[string]func() stackitem.Item{
		"array":  func() stackitem.Item { return stackitem.NewArray([]stackitem.Item{stackitem.Make(42)}) },
		"struct": func() stackitem.Item { return stackitem.NewStruct([]stackitem.Item{stackitem.Make(42)}) },
		"map": func() stackitem.Item {
			return stackitem.NewMapWithValue([]stackitem.MapElement{{Key: stackitem.Make(0), Value: stackitem.Make(42)}})
		},
	} {
		t.Run(typ, func(t *testing.T) {
			var keyCount int
			if typ == "map" {
				keyCount++
			}
			prog := makeProgram(opcode.CLEARITEMS)
			v := load(prog)
			v.estack.PushVal(newTyp())
			require.Equal(t, 2+keyCount, int(v.refs))
			runVM(t, v)
			require.Equal(t, 0, v.estack.Len())
			require.Equal(t, 0, int(v.refs))
		})
	}
}

func TestRefCounterDupClearItems(t *testing.T) {
	for typ, newTyp := range map[string]func() stackitem.Item{
		"array":  func() stackitem.Item { return stackitem.NewArray([]stackitem.Item{stackitem.Make(42)}) },
		"struct": func() stackitem.Item { return stackitem.NewStruct([]stackitem.Item{stackitem.Make(42)}) },
		"map": func() stackitem.Item {
			return stackitem.NewMapWithValue([]stackitem.MapElement{{Key: stackitem.Make(0), Value: stackitem.Make(42)}})
		},
	} {
		t.Run(typ, func(t *testing.T) {
			var keyCount int
			if typ == "map" {
				keyCount++
			}
			prog := makeProgram(opcode.DUP, opcode.CLEARITEMS)
			v := load(prog)
			v.estack.PushVal(newTyp())
			require.Equal(t, 2+keyCount, int(v.refs))
			runVM(t, v)
			require.Equal(t, 1, v.estack.Len())
			require.Equal(t, 1, int(v.refs))
		})
	}
}

func TestRefCounterUnpack(t *testing.T) {
	for typ, newTyp := range map[string]func() stackitem.Item{
		"array": func() stackitem.Item {
			return stackitem.NewArray([]stackitem.Item{stackitem.Make([]stackitem.Item{stackitem.Make(42)})})
		},
		"struct": func() stackitem.Item {
			return stackitem.NewStruct([]stackitem.Item{stackitem.Make([]stackitem.Item{stackitem.Make(42)})})
		},
		"map": func() stackitem.Item {
			return stackitem.NewMapWithValue([]stackitem.MapElement{{Key: stackitem.Make(0), Value: stackitem.Make([]stackitem.Item{stackitem.Make(42)})}})
		},
	} {
		t.Run(typ, func(t *testing.T) {
			var keyCount int
			if typ == "map" {
				keyCount++
			}
			prog := makeProgram(opcode.UNPACK)
			v := load(prog)
			v.estack.PushVal(newTyp())
			require.Equal(t, 3+keyCount, int(v.refs))
			runVM(t, v)
			require.Equal(t, 2+keyCount, v.estack.Len())
			// Unpacked value on stack (2) + key on stack (keyCount) + array/struct/map length (1).
			require.Equal(t, (2+keyCount)+1, int(v.refs))
			// Pop array/struct/map length.
			v.estack.Pop()
			require.Equal(t, 2+keyCount, int(v.refs))
			// Pop array and key.
			v.estack.Pop()
			if typ == "map" {
				require.Equal(t, 2, int(v.refs))
				v.estack.Pop()
			}
			require.Equal(t, 0, v.estack.Len())
			require.Equal(t, 0, int(v.refs))
		})
	}
}

func TestRefCounterDupUnpack(t *testing.T) {
	for typ, newTyp := range map[string]func() stackitem.Item{
		"array": func() stackitem.Item {
			return stackitem.NewArray([]stackitem.Item{stackitem.Make([]stackitem.Item{stackitem.Make(42)})})
		},
		"struct": func() stackitem.Item {
			return stackitem.NewStruct([]stackitem.Item{stackitem.Make([]stackitem.Item{stackitem.Make(42)})})
		},
		"map": func() stackitem.Item {
			return stackitem.NewMapWithValue([]stackitem.MapElement{{Key: stackitem.Make(0), Value: stackitem.Make([]stackitem.Item{stackitem.Make(42)})}})
		},
	} {
		t.Run(typ, func(t *testing.T) {
			var keyCount int
			if typ == "map" {
				keyCount++
			}
			prog := makeProgram(opcode.DUP, opcode.UNPACK)
			v := load(prog)
			v.estack.PushVal(newTyp())
			require.Equal(t, (2+keyCount)+1, int(v.refs))
			runVM(t, v)
			require.Equal(t, (2+keyCount)+1, v.estack.Len())
			// Compound type (3) + ref on unpacked value on stack (1)
			// + keys in map and on stack (2*keyCount) + array/struct/map length (1).
			require.Equal(t, 3+1+2*keyCount+1, int(v.refs))
			// Pop array/struct/map length.
			v.estack.Pop()
			require.Equal(t, 3+1+2*keyCount, int(v.refs))
			// Pop array and key.
			v.estack.Pop()
			if typ == "map" {
				require.Equal(t, 3+1+keyCount, int(v.refs))
				v.estack.Pop()
			}
			require.Equal(t, 1, v.estack.Len())
			// After pop array we shouldn't remove all array's items.
			// Compound type (3) + key in map (keyCount).
			require.Equal(t, 3+keyCount, int(v.refs))
			// Pop compound type.
			v.estack.Pop()
			require.Equal(t, 0, v.estack.Len())
			require.Equal(t, 0, int(v.refs))
		})
	}
}

func TestRefCounterValues(t *testing.T) {
	for typ, newTyp := range map[string]func() stackitem.Item{
		"array": func() stackitem.Item {
			return stackitem.NewArray([]stackitem.Item{stackitem.NewStruct([]stackitem.Item{stackitem.Make(42)})})
		},
		"struct": func() stackitem.Item {
			return stackitem.NewStruct([]stackitem.Item{stackitem.NewStruct([]stackitem.Item{stackitem.Make(42)})})
		},
		"map": func() stackitem.Item {
			return stackitem.NewMapWithValue([]stackitem.MapElement{{Key: stackitem.Make(0), Value: stackitem.NewStruct([]stackitem.Item{stackitem.Make(42)})}})
		},
	} {
		t.Run(typ, func(t *testing.T) {
			var keyCount int
			if typ == "map" {
				keyCount++
			}
			prog := makeProgram(opcode.VALUES)
			v := load(prog)
			v.estack.PushVal(newTyp())
			require.Equal(t, 3+keyCount, int(v.refs))
			runVM(t, v)
			require.Equal(t, 1, v.estack.Len())
			// Array with struct from array/struct/map inside (3).
			require.Equal(t, 3, int(v.refs))
			v.estack.Pop()
			require.Equal(t, 0, v.estack.Len())
			require.Equal(t, 0, int(v.refs))
		})
	}
}

func TestRefCounterDupValues(t *testing.T) {
	for typ, newTyp := range map[string]func() stackitem.Item{
		"array": func() stackitem.Item {
			return stackitem.NewArray([]stackitem.Item{stackitem.NewStruct([]stackitem.Item{stackitem.Make(42)})})
		},
		"struct": func() stackitem.Item {
			return stackitem.NewStruct([]stackitem.Item{stackitem.NewStruct([]stackitem.Item{stackitem.Make(42)})})
		},
		"map": func() stackitem.Item {
			return stackitem.NewMapWithValue([]stackitem.MapElement{{Key: stackitem.Make(0), Value: stackitem.NewStruct([]stackitem.Item{stackitem.Make(42)})}})
		},
	} {
		t.Run(typ, func(t *testing.T) {
			var keyCount int
			if typ == "map" {
				keyCount++
			}
			prog := makeProgram(opcode.DUP, opcode.VALUES)
			v := load(prog)
			v.estack.PushVal(newTyp())
			require.Equal(t, 3+keyCount, int(v.refs))
			runVM(t, v)
			require.Equal(t, 2, v.estack.Len())
			// Compound type (3+keyCount) + array with cloned struct (3).
			require.Equal(t, (3+keyCount)+3, int(v.refs))
			// Pop array with cloned struct.
			v.estack.Pop()
			require.Equal(t, 3+keyCount, int(v.refs))
			// Pop compound type.
			v.estack.Pop()
			require.Equal(t, 0, v.estack.Len())
			require.Equal(t, 0, int(v.refs))
		})
	}
}

func TestRefCounterSetItemCloneStruct(t *testing.T) {
	for typ, newTyp := range map[string]func() stackitem.Item{
		"array": func() stackitem.Item {
			return stackitem.NewArray(make([]stackitem.Item, 1))
		},
		"struct": func() stackitem.Item {
			return stackitem.NewStruct(make([]stackitem.Item, 1))
		},
		"map": func() stackitem.Item {
			return stackitem.NewMapWithValue([]stackitem.MapElement{{Key: stackitem.Make(0), Value: stackitem.Null{}}})
		},
	} {
		t.Run(typ, func(t *testing.T) {
			var keyCount int
			if typ == "map" {
				keyCount++
			}
			prog := makeProgram(opcode.DUP, opcode.PUSH0, opcode.PUSH3, opcode.PICK, opcode.SETITEM)
			v := load(prog)
			v.estack.PushVal(stackitem.NewStruct([]stackitem.Item{stackitem.Make(42)}))
			require.Equal(t, 2, int(v.refs))
			v.estack.PushVal(newTyp())
			// Struct with number (2) + array/struct/map with null inside (2+keyCount).
			require.Equal(t, 2+(2+keyCount), int(v.refs))
			runVM(t, v)
			require.Equal(t, 2, v.estack.Len())
			// Struct with number (2) + array/struct/map with cloned struct (3+keyCount).
			require.Equal(t, 2+(3+keyCount), int(v.refs))
			// Pop compound type.
			v.estack.Pop()
			// Struct with number (2).
			require.Equal(t, 2, int(v.refs))
			// Pop struct.
			v.estack.Pop()
			require.Equal(t, 0, v.estack.Len())
			require.Equal(t, 0, int(v.refs))
		})
	}
}

func TestRefCounterPackMapSameKey(t *testing.T) {
	t.Run("different values", func(t *testing.T) {
		prog := makeProgram(opcode.PACKMAP)
		v := load(prog)
		// Push lightweight item and key.
		v.estack.PushVal(stackitem.Null{})
		v.estack.PushVal(stackitem.Make(0))
		// Push heavyweight item and same key.
		v.estack.PushVal(stackitem.NewArray([]stackitem.Item{stackitem.Make(42)}))
		v.estack.PushVal(stackitem.Make(0))
		// Push map length.
		v.estack.PushVal(stackitem.Make(2))
		require.Equal(t, 5, v.estack.Len())
		require.Equal(t, (1+1)+(2+1)+1, int(v.refs))
		runVM(t, v)
		// Map with key-value pair: {0: null}.
		require.Equal(t, 1, v.estack.Len())
		require.Equal(t, 1+(1+1), int(v.refs))
		_ = v.estack.Pop()
		require.Equal(t, 0, v.estack.Len())
		require.Equal(t, 0, int(v.refs))
	})
	t.Run("same values", func(t *testing.T) {
		prog := makeProgram(opcode.PACKMAP)
		v := load(prog)
		arr := stackitem.NewArray([]stackitem.Item{stackitem.Make(42)})
		// Push array and key.
		v.estack.PushVal(arr)
		v.estack.PushVal(stackitem.Make(0))
		// Push same key-value pair.
		v.estack.PushVal(arr)
		v.estack.PushVal(stackitem.Make(0))
		// Push map length.
		v.estack.PushVal(stackitem.Make(2))
		require.Equal(t, 5, v.estack.Len())
		require.Equal(t, (2+1)+(1+1)+1, int(v.refs))
		runVM(t, v)
		// Map with key-value pair: {0: [42]}.
		require.Equal(t, 1, v.estack.Len())
		require.Equal(t, 1+(1+2), int(v.refs))
		_ = v.estack.Pop()
		require.Equal(t, 0, v.estack.Len())
		require.Equal(t, 0, int(v.refs))
	})
}

func TestRefCounterSetItemException(t *testing.T) {
	prog := makeProgram(opcode.TRY, 4, 0, opcode.SETITEM)
	v := load(prog)
	// Push buffer and invalid key.
	v.estack.PushVal(stackitem.NewBuffer(nil))
	v.estack.PushVal(stackitem.Make(0))
	// Push heavy item.
	v.estack.PushVal(stackitem.NewArray([]stackitem.Item{stackitem.Make(42)}))
	require.Equal(t, 3, v.estack.Len())
	require.Equal(t, 1+1+2, int(v.refs))
	runVM(t, v)
	require.Equal(t, vmstate.Halt, v.state)
	require.Equal(t, 1, v.estack.Len())
	require.Equal(t, 1, int(v.refs))
}

// Ref. https://github.com/neo-project/neo-vm/pull/607.
func TestRefCounterPendingException_Compat(t *testing.T) {
	t.Run("FinallyRethrowTransfersCompoundWithoutRecountingChildren", func(t *testing.T) {
		prog := []byte{
			byte(opcode.TRY), 10, 0,
			byte(opcode.TRY), 0, 6,
			byte(opcode.PUSH1),
			byte(opcode.NEWARRAY),
			byte(opcode.THROW),
			byte(opcode.ENDFINALLY),
			byte(opcode.DROP),
			byte(opcode.ENDTRY), 2,
			byte(opcode.RET),
		}
		v := load(prog)
		var lastDelta int
		v.SetPriceGetter(func(_ opcode.Opcode, params *OpcodePriceParams) int64 {
			if params != nil {
				lastDelta = params.RefsDelta
			}
			return 0
		})

		for range 5 {
			require.NoError(t, v.StepInto())
		}
		require.Equal(t, 2, int(v.refs))
		require.Equal(t, 0, lastDelta)

		require.NoError(t, v.StepInto()) // ENDFINALLY
		require.Equal(t, 2, int(v.refs))
		require.Equal(t, 0, lastDelta)

		runVM(t, v)
		require.Equal(t, 0, int(v.refs))
	})

	t.Run("ThrowInsideFinallyReplacesPendingException", func(t *testing.T) {
		prog := []byte{
			byte(opcode.TRY), 11, 0,
			byte(opcode.TRY), 0, 5,
			byte(opcode.PUSH1),
			byte(opcode.THROW),
			byte(opcode.PUSH2),
			byte(opcode.THROW),
			byte(opcode.ENDFINALLY),
			byte(opcode.ENDTRY), 2,
			byte(opcode.RET),
		}
		v := load(prog)
		var lastDelta int
		v.SetPriceGetter(func(_ opcode.Opcode, params *OpcodePriceParams) int64 {
			if params != nil {
				lastDelta = params.RefsDelta
			}
			return 0
		})
		for range 4 {
			require.NoError(t, v.StepInto())
		}
		require.Equal(t, 1, int(v.refs))
		require.Equal(t, 0, lastDelta)

		require.NoError(t, v.StepInto()) // PUSH2
		require.NoError(t, v.StepInto()) // THROW replaces pending exception
		require.Equal(t, 1, int(v.refs))
		require.Equal(t, 1, lastDelta)

		runVM(t, v)
		require.Equal(t, big.NewInt(2), v.estack.Top().BigInt())
		require.Equal(t, 1, int(v.refs))
	})

	t.Run("SharedExceptionReferenceIsReleasedOnRethrow", func(t *testing.T) {
		prog := []byte{
			byte(opcode.INITSSLOT), 1,
			byte(opcode.PUSH1),
			byte(opcode.NEWARRAY),
			byte(opcode.STSFLD0),
			byte(opcode.TRY), 0, 5,
			byte(opcode.LDSFLD0),
			byte(opcode.THROW),
			byte(opcode.ENDFINALLY),
		}
		v := load(prog)
		for range 7 {
			require.NoError(t, v.StepInto())
		}
		require.Equal(t, 3, int(v.refs))

		require.Error(t, v.StepInto())
		require.Equal(t, vmstate.Fault, v.state)
		require.Equal(t, 2, int(v.refs))
	})

	t.Run("CatchInsideFinallyRetKeepsOriginalExceptionVisible", func(t *testing.T) {
		prog := []byte{
			byte(opcode.TRY), 0, 5,
			byte(opcode.PUSH1),
			byte(opcode.THROW),
			byte(opcode.TRY), 5, 0,
			byte(opcode.PUSH2),
			byte(opcode.THROW),
			byte(opcode.DROP),
			byte(opcode.ENDTRY), 2,
			byte(opcode.RET),
		}
		v := load(prog)
		var unloadCalled, unloadCommit bool
		v.Context().sc.onUnload = func(_ *VM, _ *Context, commit bool) error {
			unloadCalled = true
			unloadCommit = commit
			return nil
		}
		for range 3 {
			require.NoError(t, v.StepInto())
		}
		require.Equal(t, 5, v.Context().NextIP())
		require.Equal(t, stackitem.Make(1), v.uncaughtException)

		for range 3 {
			require.NoError(t, v.StepInto())
		}
		require.Equal(t, 10, v.Context().NextIP())
		require.Nil(t, v.uncaughtException)

		require.NoError(t, v.StepInto()) // DROP
		require.NoError(t, v.StepInto()) // ENDTRY
		require.NoError(t, v.StepInto()) // RET
		require.Equal(t, vmstate.Halt, v.state)
		require.Equal(t, 0, int(v.refs))
		require.Equal(t, stackitem.Make(1), v.uncaughtException)
		require.True(t, unloadCalled)
		require.False(t, unloadCommit)
	})

	t.Run("ChildRetFromPendingFinallyIsNotRethrownByParentFinally", func(t *testing.T) {
		prog := []byte{
			byte(opcode.TRY), 0, 8,
			byte(opcode.CALL), 8,
			byte(opcode.ENDTRY), 5,
			byte(opcode.NOP),
			byte(opcode.ENDFINALLY),
			byte(opcode.NOP),
			byte(opcode.RET),
			byte(opcode.TRY), 0, 5,
			byte(opcode.PUSH1),
			byte(opcode.THROW),
			byte(opcode.RET),
		}
		v := load(prog)
		runVM(t, v)
		require.Equal(t, 0, int(v.refs))
		require.Equal(t, stackitem.Make(1), v.uncaughtException)
	})

	t.Run("CallerThrowReleasesRetainedException", func(t *testing.T) {
		prog := []byte{
			byte(opcode.CALL), 11,
			byte(opcode.TRY), 5, 0,
			byte(opcode.PUSH3),
			byte(opcode.THROW),
			byte(opcode.DROP),
			byte(opcode.ENDTRY), 2,
			byte(opcode.RET),
			byte(opcode.TRY), 0, 14,
			byte(opcode.TRY), 0, 6,
			byte(opcode.PUSH1),
			byte(opcode.NEWARRAY),
			byte(opcode.THROW),
			byte(opcode.TRY), 0, 5,
			byte(opcode.PUSH2),
			byte(opcode.THROW),
			byte(opcode.RET),
		}
		stepToCaller := func(t *testing.T) *VM {
			v := load(prog)
			for v.Context().NextIP() != 2 {
				require.NoError(t, v.StepInto())
			}
			require.Equal(t, stackitem.Make(2), v.uncaughtException)
			require.Equal(t, stackitem.Make(2), v.retainedException)
			require.Equal(t, 1, int(v.refs))
			return v
		}

		v := stepToCaller(t)
		var throwDelta int
		v.SetPriceGetter(func(op opcode.Opcode, params *OpcodePriceParams) int64 {
			if op == opcode.THROW && params != nil {
				throwDelta = params.RefsDelta
			}
			return 0
		})
		runVM(t, v)
		require.Equal(t, 1, throwDelta)
		require.Nil(t, v.uncaughtException)
		require.Nil(t, v.retainedException)
		require.Equal(t, 0, int(v.refs))

		vReset := stepToCaller(t)
		vReset.Reset(trigger.Application)
		require.Nil(t, vReset.uncaughtException)
		require.Nil(t, vReset.retainedException)
		require.Equal(t, 0, int(vReset.refs))
	})

	t.Run("MaxStackSize", func(t *testing.T) {
		hexCases := []struct {
			name       string
			scriptHex  string
			checkUpper bool
		}{
			{
				// Pending finally appends 200,000 nested arrays to thrown array, then ENDFINALLY into outer catch.
				name:       "GrowingPendingExceptionGraphTripsMaxStackSize",
				scriptHex:  "5702003B29003C000000000F000000C24A7011C03A02400D03007168C24A70CF69260A699D7123F5FFFFFF3F4540",
				checkUpper: true,
			},
			{
				// Same growing pending finally graph, exiting directly via RET instead of ENDFINALLY.
				name:      "DirectRetFromFinallyWithGrowingPendingException",
				scriptHex: "5702003B29003C000000000F000000C24A7011C03A02400D03007168C24A70CF69260A699D7123F5FFFFFF404540",
			},
			{
				// Same-context CALL packs caller array into pending finally and returns via RET; caller grows it.
				name:      "ChildCallRetCountsUncaughtException",
				scriptHex: "570200C24A70341602400D03007168C24A70CF692607699D7122F5403B000611C03A40",
			},
			{
				// Same child CALL pattern with a nested catch clearing uncaughtException before RET.
				name:      "ChildNestedCatchRetCountsOuterException",
				scriptHex: "570200C24A70341602400D03007168C24A70CF692607699D7122F5403B000611C03A3B0500123A453D0240",
			},
		}
		for _, tc := range hexCases {
			t.Run(tc.name, func(t *testing.T) {
				script, err := hex.DecodeString(tc.scriptHex)
				require.NoError(t, err)
				v := load(script)
				checkVMFailedWithError(t, v, "stack is too big")
				require.NotNil(t, v.uncaughtException)
				require.Greater(t, int(v.refs), MaxStackSize)
				if tc.checkUpper {
					require.LessOrEqual(t, int(v.refs), MaxStackSize+1)
				}
			})
		}

		t.Run("CrossContextRetCountsUncaughtException", func(t *testing.T) {
			caller := []byte{
				byte(opcode.INITSLOT), 2, 0,
				byte(opcode.STLOC0),
				byte(opcode.PUSHINT32), 0x40, 0x0d, 0x03, 0x00,
				byte(opcode.STLOC1),
				byte(opcode.LDLOC0),
				byte(opcode.NEWARRAY0),
				byte(opcode.DUP),
				byte(opcode.STLOC0),
				byte(opcode.APPEND),
				byte(opcode.LDLOC1),
				byte(opcode.JMPIFNOT), 7,
				byte(opcode.LDLOC1),
				byte(opcode.DEC),
				byte(opcode.STLOC1),
				byte(opcode.JMP), 0xf5,
				byte(opcode.RET),
			}
			callee := []byte{
				byte(opcode.NEWARRAY0),
				byte(opcode.DUP),
				byte(opcode.PUSH1),
				byte(opcode.PACK),
				byte(opcode.TRY), 0, 4,
				byte(opcode.THROW),
				byte(opcode.RET),
			}
			v := newTestVM()
			v.LoadScript(caller)
			v.LoadScriptWithHash(callee, util.Uint160{}, callflag.NoneFlag)
			checkVMFailedWithError(t, v, "stack is too big")
			require.NotNil(t, v.uncaughtException)
			require.Greater(t, int(v.refs), MaxStackSize)
		})
	})
}

func BenchmarkRefCounter_Add(b *testing.B) {
	a := stackitem.NewArray(nil)
	rc := newRefCounter()

	for b.Loop() {
		rc.Add(a)
	}
}

func BenchmarkRefCounter_AddRemove(b *testing.B) {
	a := stackitem.NewArray([]stackitem.Item{})
	rc := newRefCounter()

	for b.Loop() {
		rc.Add(a)
		rc.Remove(a)
	}
}
