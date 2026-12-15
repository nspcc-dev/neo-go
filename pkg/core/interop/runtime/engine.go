package runtime

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"

	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/core/transaction"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/callflag"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/scparser"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"go.uber.org/zap"
)

type itemable interface {
	ToStackItem() stackitem.Item
}

const (
	// MaxEventNameLen is the maximum length of a name for event.
	MaxEventNameLen = 32
	// MaxNotificationSize is the maximum length of a runtime log message.
	MaxNotificationSize = 1024
	// SystemRuntimeLogMessage represents log entry message used for output
	// of the System.Runtime.Log syscall.
	SystemRuntimeLogMessage = "runtime log"
)

// GetExecutingScriptHash returns executing script hash.
func GetExecutingScriptHash(ic *interop.Context) error {
	return ic.VM.PushContextScriptHash(0)
}

// GetCallingScriptHash returns calling script hash.
// While Executing and Entry script hashes are always valid for non-native contracts,
// Calling hash is set explicitly when native contracts are used, because when switching from
// one native to another, no operations are performed on invocation stack.
// Null is pushed when invoked from the entry context.
func GetCallingScriptHash(ic *interop.Context) error {
	if ic.VM.Context().IsEntry() {
		ic.VM.Estack().PushItem(stackitem.Null{})
		return nil
	}
	h := ic.VM.GetCallingScriptHash()
	ic.VM.Estack().PushItem(stackitem.NewByteArray(h.BytesBE()))
	return nil
}

// GetEntryScriptHash returns entry script hash.
func GetEntryScriptHash(ic *interop.Context) error {
	return ic.VM.PushContextScriptHash(len(ic.VM.Istack()) - 1)
}

// GetScriptContainer returns transaction or block that contains the script
// being run.
func GetScriptContainer(ic *interop.Context) error {
	c, ok := ic.Container.(itemable)
	if !ok {
		return errors.New("unknown script container")
	}
	ic.VM.Estack().PushItem(c.ToStackItem())
	return nil
}

// Platform returns the name of the platform.
func Platform(ic *interop.Context) error {
	ic.VM.Estack().PushItem(stackitem.NewByteArray([]byte("NEO")))
	return nil
}

// GetTrigger returns the script trigger.
func GetTrigger(ic *interop.Context) error {
	ic.VM.Estack().PushItem(stackitem.NewBigInteger(big.NewInt(int64(ic.Trigger))))
	return nil
}

// Prices since [config.HFHuyao] in 10^-11 GAS units.
const (
	NotifyPricePerItem = 30024
	NotifyBasePrice    = 2245000
)

// Notify should pass stack item to the notify plugin to handle it, but
// in neo-go the only meaningful thing to do here is to log.
func Notify(ic *interop.Context) error {
	name := ic.VM.Estack().Pop().String()
	elem := ic.VM.Estack().Pop()
	args := elem.Array()
	if len(name) > MaxEventNameLen {
		return fmt.Errorf("event name must be less than %d", MaxEventNameLen)
	}
	curr := ic.VM.Context().GetManifest()
	if curr == nil {
		return errors.New("notifications are not allowed in dynamic scripts")
	}
	var (
		ev       = curr.ABI.GetEvent(name)
		checkErr error
		curHash  = ic.VM.GetCurrentScriptHash()
	)
	if ev == nil {
		checkErr = fmt.Errorf("notification %s does not exist", name)
	} else {
		err := ev.CheckCompliance(args)
		if err != nil {
			checkErr = fmt.Errorf("notification %s is invalid: %w", name, err)
		}
	}
	if checkErr != nil {
		if ic.IsHardforkEnabled(config.HFBasilisk) {
			return checkErr
		}
		ic.Log.Info("bad notification", zap.String("contract", curHash.StringLE()), zap.String("event", name), zap.Error(checkErr))
	}

	// But it has to be serializable, otherwise we either have some broken
	// (recursive) structure inside or an interop item that can't be used
	// outside of the interop subsystem anyway.
	bytes, err := ic.DAO.GetItemCtx().Serialize(elem.Item(), false)
	if err != nil {
		return fmt.Errorf("bad notification: %w", err)
	}
	if len(bytes) > MaxNotificationSize {
		return fmt.Errorf("notification size shouldn't exceed %d", MaxNotificationSize)
	}
	cpItem, count := deepCopy(stackitem.NewArray(args))
	if err := ic.AddNotification(curHash, name, cpItem.(*stackitem.Array)); err != nil {
		return err
	}
	if ic.IsHardforkEnabled(config.HFHuyao) {
		if err := ic.VM.AddFemtoGas(ic.BaseExecFee() * NotifyPricePerItem * int64(count)); err != nil {
			return err
		}
	}
	return nil
}

// Prices since [config.HFHuyao] in 10^-11 GAS units.
const (
	LoadScriptPricePerByte = 187
	LoadScriptBasePrice    = 700000
)

// LoadScript takes a script and arguments from the stack and loads it into the VM.
func LoadScript(ic *interop.Context) error {
	script := ic.VM.Estack().Pop().Bytes()
	fs := callflag.CallFlag(int32(ic.VM.Estack().Pop().BigInt().Int64()))
	if fs&^callflag.All != 0 {
		return errors.New("call flags out of range")
	}
	args := ic.VM.Estack().Pop().Array()
	if ic.IsHardforkEnabled(config.HFHuyao) {
		if err := ic.VM.AddFemtoGas(ic.BaseExecFee() * LoadScriptPricePerByte * int64(len(script))); err != nil {
			return err
		}
	}
	err := scparser.IsScriptCorrect(script, nil)
	if err != nil {
		return fmt.Errorf("invalid script: %w", err)
	}
	fs = ic.VM.Context().GetCallFlags() & callflag.ReadOnly & fs
	ic.VM.LoadDynamicScript(script, fs)

	for e, i := ic.VM.Estack(), len(args)-1; i >= 0; i-- {
		e.PushItem(args[i])
	}
	return nil
}

// Log logs the message passed.
func Log(ic *interop.Context) error {
	state := ic.VM.Estack().Pop().String()
	if len(state) > MaxNotificationSize {
		return fmt.Errorf("message length shouldn't exceed %v", MaxNotificationSize)
	}
	var txHash string
	if ic.Tx != nil {
		txHash = ic.Tx.Hash().StringLE()
	}
	ic.Log.Info(SystemRuntimeLogMessage,
		zap.String("tx", txHash),
		zap.String("script", ic.VM.GetCurrentScriptHash().StringLE()),
		zap.String("msg", state))
	return nil
}

// GetTime returns timestamp of the block being verified, or the latest
// one in the blockchain if no block is given to Context.
func GetTime(ic *interop.Context) error {
	ic.VM.Estack().PushItem(stackitem.NewBigInteger(new(big.Int).SetUint64(ic.GetTime())))
	return nil
}

// BurnGas burns GAS to benefit Neo ecosystem.
func BurnGas(ic *interop.Context) error {
	gas := ic.VM.Estack().Pop().BigInt()
	if !gas.IsInt64() {
		return errors.New("invalid GAS value")
	}

	g := gas.Int64()
	if g <= 0 {
		return errors.New("GAS must be positive")
	}

	if err := ic.VM.AddDatoshi(g); err != nil {
		return err
	}
	return nil
}

// Prices since [config.HFHuyao] in 10^-11 GAS units.
const (
	CurrentSignersPricePerRef = 2892
	CurrentSignersBasePrice   = 18429
)

// CurrentSigners returns signers of the currently loaded transaction or stackitem.Null
// if script container is not a transaction.
func CurrentSigners(ic *interop.Context) error {
	tx, ok := ic.Container.(*transaction.Transaction)
	r := ic.VM.RefCount()
	if ok {
		ic.VM.Estack().PushItem(transaction.SignersToStackItem(tx.Signers))
	} else {
		ic.VM.Estack().PushItem(stackitem.Null{})
	}

	if ic.IsHardforkEnabled(config.HFHuyao) {
		if err := ic.VM.AddFemtoGas(ic.BaseExecFee() * CurrentSignersPricePerRef * int64(ic.VM.RefCount()-r)); err != nil {
			return err
		}
	}
	return nil
}

// deepCopy returns a new deep copy of the provided item. Array, Struct and
// Map are copied recursively along with their elements and marked as read-only.
// Bool, ByteArray, BigInteger, Pointer and Interop are returned as is since
// they're immutable. Buffer is copied into a new immutable ByteArray, and Null
// is returned as a new instance. Unsupported item types result in a nil return.
// It also returns the number of visited items including repeated references.
func deepCopy(item stackitem.Item) (stackitem.Item, int) {
	seen := make(map[stackitem.Item]stackitem.Item, 4)
	return deepCopyAux(item, seen)
}

func deepCopyAux(item stackitem.Item, seen map[stackitem.Item]stackitem.Item) (stackitem.Item, int) {
	count := 1
	if it := seen[item]; it != nil {
		return it, count
	}
	switch it := item.(type) {
	case stackitem.Null:
		return stackitem.Null{}, count
	case *stackitem.Array:
		src := it.Value().([]stackitem.Item)
		arr := stackitem.NewArray(make([]stackitem.Item, len(src)))
		seen[item] = arr
		dst := arr.Value().([]stackitem.Item)
		for i := range src {
			cpItem, n := deepCopyAux(src[i], seen)
			count += n
			dst[i] = cpItem
		}
		arr.MarkAsReadOnly()
		return arr, count
	case *stackitem.Struct:
		src := it.Value().([]stackitem.Item)
		st := stackitem.NewStruct(make([]stackitem.Item, len(src)))
		seen[item] = st
		dst := st.Value().([]stackitem.Item)
		for i := range src {
			cpItem, n := deepCopyAux(src[i], seen)
			count += n
			dst[i] = cpItem
		}
		st.MarkAsReadOnly()
		return st, count
	case *stackitem.Map:
		m := stackitem.NewMap()
		seen[item] = m
		for _, e := range it.Value().([]stackitem.MapElement) {
			value, nValue := deepCopyAux(e.Value, seen)
			count += nValue
			m.Add(e.Key, value)
		}
		m.MarkAsReadOnly()
		return m, count
	case *stackitem.Buffer:
		b := stackitem.NewByteArray(bytes.Clone(it.Value().([]byte)))
		seen[item] = b
		return b, count
	case *stackitem.Pointer, *stackitem.Interop, stackitem.Bool,
		*stackitem.ByteArray, *stackitem.BigInteger:
		return item, count
	default:
		return nil, count
	}
}
