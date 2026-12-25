package vm

import (
	"crypto/elliptic"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"math/big"
	"os"
	"slices"
	"text/tabwriter"
	"unicode/utf8"

	"github.com/holiman/uint256"
	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core/interop/interopnames"
	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
	"github.com/nspcc-dev/neo-go/pkg/encoding/address"
	"github.com/nspcc-dev/neo-go/pkg/encoding/bigint"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/callflag"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/manifest"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/nef"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/scparser"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/trigger"
	"github.com/nspcc-dev/neo-go/pkg/util"
	"github.com/nspcc-dev/neo-go/pkg/vm/invocations"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/nspcc-dev/neo-go/pkg/vm/vmstate"
)

// ErrGASLimitExceeded is returned whenever there's not enough GAS to pay for
// the instruction execution.
var ErrGASLimitExceeded = errors.New("GAS limit exceeded")

type errorAtInstruct struct {
	ip  int
	op  opcode.Opcode
	err any
}

// Error implements the error interface.
func (e *errorAtInstruct) Error() string {
	return fmt.Sprintf("at instruction %d (%s): %s", e.ip, e.op, e.err)
}

// Unwrap returns an unwrapped VM FAULT exception error if it has the error type.
func (e *errorAtInstruct) Unwrap() error {
	switch v := e.err.(type) {
	case error:
		return v
	default:
		return nil
	}
}

func newError(ip int, op opcode.Opcode, err any) *errorAtInstruct {
	return &errorAtInstruct{ip: ip, op: op, err: err}
}

// StateMessage is a vm state message which could be used as an additional info, for example by cli.
type StateMessage string

const (
	// MaxInvocationStackSize is the maximum size of an invocation stack starting
	// from [config.HFIara] hardfork.
	MaxInvocationStackSize = 128

	// MaxInvocationStackSizeBeforeIara is the maximum size of an invocation stack
	// before [config.HFIara] hardfork.
	MaxInvocationStackSizeBeforeIara = 1024

	// MaxTryNestingDepth is the maximum level of TRY nesting allowed,
	// that is you can't have more exception handling contexts than this.
	MaxTryNestingDepth = 16

	// MaxStackSize is the maximum number of items allowed to be
	// on all stacks at once.
	MaxStackSize = 2 * 1024

	maxSHLArg = stackitem.MaxBigIntegerSizeBits

	// OpcodePriceMultiplier is a multiplier applied to opcode price weights starting
	// from [config.HFHuyao] hardfork to provide fractional opcode pricing
	// functionality.
	OpcodePriceMultiplier = 1000

	// FemtoGasPerDatoshi is the number of femtoGAS units in a single Datoshi.
	FemtoGasPerDatoshi = ExecFeeFactorMultiplier * OpcodePriceMultiplier

	// MaxGasLimit is the maximum gas limit in Datoshi units accepted by
	// [VM.SetGasLimit], it's limited by the femtoGAS int64 representation.
	MaxGasLimit = math.MaxInt64 / FemtoGasPerDatoshi
)

var uint256FemtoGasPerDatoshi = uint256.NewInt(FemtoGasPerDatoshi)

// SyscallHandler is a type for syscall handler.
type SyscallHandler = func(*VM, uint32) error

// OnExecHook is a type for a callback that is invoked
// before each instruction is executed.
type OnExecHook = func(scriptHash util.Uint160, offset int, opcode opcode.Opcode)

// A struct that contains all VM hooks.
type hooks struct {
	onExec OnExecHook
}

// OpcodePriceParams contains opcode-specific parameters used to calculate dynamic price.
type OpcodePriceParams struct {
	// Typ specifies type of [stackitem.Item] which in most of the cases serves
	// as an operand of the given opcode.
	Typ stackitem.Type
	// Length denotes one of the following:
	//  - the number of elements in the compound type (i.e. the length of Array or Struct, the number of key-value pairs in Map);
	//  - the length of Buffer or ByteArray;
	//  - the number of VM slot cells or stack elements involved into opcode handling.
	//  - the number of stack elements that opcode processes.
	Length int
	// RefsDelta is total change of refCounter value performed by opcode.
	RefsDelta int
	// NClonedItems is number of items cloned by opcode.
	NClonedItems int
}

// VM represents the virtual machine.
type VM struct {
	state vmstate.State

	// callback to get interop price in femtoGAS units.
	getPrice          func(opcode.Opcode, *OpcodePriceParams) int64
	isHardforkEnabled func(config.Hardfork) bool
	opcodeExecutor    func(*Context, opcode.Opcode, []byte) error

	istack []*Context // invocation stack.
	estack *Stack     // execution stack.

	maxInvocationStackSize int

	uncaughtException stackitem.Item // exception being handled
	retainedException stackitem.Item // pending exception retained across child RET

	refs refCounter

	// gasConsumed is the amount of gas consumed by the current execution in
	// femtoGAS units.
	gasConsumed *uint256.Int
	// gasLimit is the maximum amount of gas that can be consumed by the
	// execution in femtoGAS units.
	gasLimit int64

	// SyscallHandler handles SYSCALL opcode.
	SyscallHandler func(v *VM, id uint32) error

	// LoadToken handles CALLT opcode.
	LoadToken func(id int32) error

	trigger trigger.Type

	// invTree is a top-level invocation tree (if enabled).
	invTree *invocations.Tree

	// All registered hooks.
	hooks hooks
}

var (
	bigMinusOne = big.NewInt(-1)
	bigZero     = big.NewInt(0)
	bigOne      = big.NewInt(1)
	bigTwo      = big.NewInt(2)
)

// New returns a new VM object ready to load AVM bytecode scripts.
func New() *VM {
	return NewWithTrigger(trigger.Application)
}

// NewWithTrigger returns a new VM for executions triggered by t.
func NewWithTrigger(t trigger.Type) *VM {
	vm := &VM{
		gasConsumed:            uint256.NewInt(0),
		state:                  vmstate.None,
		trigger:                t,
		isHardforkEnabled:      func(config.Hardfork) bool { return true }, // use the latest behaviour by default.
		maxInvocationStackSize: MaxInvocationStackSize,                     // use the latest behaviour by default.
	}
	vm.opcodeExecutor = vm.OpcodeExecutorV1 // use the latest behaviour by default.

	vm.istack = make([]*Context, 0, 8) // Most of invocations use one-two contracts, but they're likely to have internal calls.
	vm.estack = newStack("evaluation", &vm.refs)
	return vm
}

// SetOnExecHook sets the value of OnExecHook which
// will be invoked for each executed instruction.
// This function panics if the VM has been started.
func (v *VM) SetOnExecHook(hook OnExecHook) {
	if v.state != vmstate.None {
		panic("Cannot set onExec hook of a started VM")
	}
	v.hooks.onExec = hook
}

// SetPriceGetter registers the given f as an opcode price getter in v.
// f accepts vm's current instruction and its dynamic pricing parameters and
// must return the price in femtoGAS units.
func (v *VM) SetPriceGetter(f func(opcode.Opcode, *OpcodePriceParams) int64) {
	v.getPrice = f
}

// SetIsHardforkEnabled registers the given f as a hardfork enabling identifier
// in v. f accepts the hardfork and is called in-place to configure VM limits.
func (v *VM) SetIsHardforkEnabled(f func(config.Hardfork) bool) {
	v.isHardforkEnabled = f
	if f(config.HFIara) {
		v.maxInvocationStackSize = MaxInvocationStackSize
	} else {
		v.maxInvocationStackSize = MaxInvocationStackSizeBeforeIara
	}
}

// SetOpcodeExecutor registers the given f as an opcode executor in v.
func (v *VM) SetOpcodeExecutor(f func(*Context, opcode.Opcode, []byte) error) {
	v.opcodeExecutor = f
}

// SetGasLimit sets the execution gas limit in Datoshi units.
// It panics if datoshi exceeds [MaxGasLimit].
func (v *VM) SetGasLimit(datoshi int64) {
	if datoshi > MaxGasLimit {
		panic(fmt.Sprintf("gas limit overflow (Datoshi): got %d, max %d", datoshi, MaxGasLimit))
	}
	v.gasLimit = datoshi
	if datoshi > 0 {
		v.gasLimit *= FemtoGasPerDatoshi
	}
}

// GasLimit returns the execution gas limit in Datoshi units.
func (v *VM) GasLimit() int64 {
	res := v.gasLimit
	if res > 0 {
		res /= FemtoGasPerDatoshi // gasLimit is divisible by ExecFeeFactorMultiplier*OpcodePriceMultiplier by definition.
	}
	return res
}

// Reset allows to reuse existing VM for subsequent executions making them somewhat
// more efficient. It reuses invocation and evaluation stacks as well as VM structure
// itself.
func (v *VM) Reset(t trigger.Type) {
	v.state = vmstate.None
	v.getPrice = nil
	v.istack = v.istack[:0]
	v.estack.elems = v.estack.elems[:0]
	v.uncaughtException = nil
	v.retainedException = nil
	v.refs = 0
	v.gasConsumed = uint256.NewInt(0)
	v.gasLimit = 0
	v.SyscallHandler = nil
	v.LoadToken = nil
	v.trigger = t
	v.invTree = nil
}

// ExecFeeFactorMultiplier is a multiplier applied to ExecFeeFactor starting
// from [config.HFFaun] hardfork to provide fractional ExecFeeFactor
// functionality.
const ExecFeeFactorMultiplier = 10000

var uint256ExecFeeFactorMultiplier = uint256.NewInt(ExecFeeFactorMultiplier)

// GasConsumed returns the amount of GAS consumed during execution in Datoshi
// units rounded from femtoGAS to the upper integer.
func (v *VM) GasConsumed() int64 {
	consumed := FemtoGasToDatoshi(v.gasConsumed)
	if consumed.IsUint64() {
		u64 := consumed.Uint64()
		if u64 <= math.MaxInt64 {
			return int64(u64)
		}
	}
	return v.gasLimit / FemtoGasPerDatoshi // known to be divisible without remnant.
}

// RefCount returns the current value of the VM's reference counter.
func (v *VM) RefCount() int {
	return int(v.refs)
}

// GasLeft returns the amount of GAS left in Datoshi units rounded from femtoGAS
// to the lower integer (if positive).
func (v *VM) GasLeft() *big.Int {
	if v.gasLimit == -1 {
		return big.NewInt(v.gasLimit)
	}
	if !v.gasConsumed.LtUint64(uint64(v.gasLimit)) {
		return big.NewInt(0)
	}
	// (gasLimit - gasConsumed) / FemtoGasPerDatoshi
	return new(uint256.Int).Div(new(uint256.Int).Sub(uint256.NewInt(uint64(v.gasLimit)), v.gasConsumed), uint256FemtoGasPerDatoshi).ToBig()
}

// PicoGasToDatoshi divides x by ExecFeeFactorMultiplier and rounds the result
// up to the upper integer in case of non-zero remnant.
func PicoGasToDatoshi(x *uint256.Int) *uint256.Int {
	// (x + ExecFeeFactorMultiplier - 1) / ExecFeeFactorMultiplier
	return new(uint256.Int).Div(new(uint256.Int).SubUint64(new(uint256.Int).AddUint64(x, ExecFeeFactorMultiplier), 1), uint256ExecFeeFactorMultiplier)
}

// PicoGasToDatoshiInt64 is an int64 version of PicoGasToDatoshi that accepts int64
// as an argument. Maximum allowed x is math.MaxInt64 - ExecFeeFactorMultiplier +1,
// violation of this constraint results in panic. Use it carefully.
func PicoGasToDatoshiInt64(x int64) int64 {
	if x > math.MaxInt64-ExecFeeFactorMultiplier+1 {
		panic(fmt.Sprintf("picoGas overflows conversion bounds: got %d, max %d", x, math.MaxInt64-ExecFeeFactorMultiplier+1))
	}
	return (x + ExecFeeFactorMultiplier - 1) / ExecFeeFactorMultiplier
}

// FemtoGasToDatoshi divides x by FemtoGasPerDatoshi and rounds the result
// up to the upper integer in case of non-zero remnant.
func FemtoGasToDatoshi(x *uint256.Int) *uint256.Int {
	// (x + FemtoGasPerDatoshi - 1) / FemtoGasPerDatoshi
	return new(uint256.Int).Div(new(uint256.Int).SubUint64(new(uint256.Int).AddUint64(x, FemtoGasPerDatoshi), 1), uint256FemtoGasPerDatoshi)
}

// FemtoGasToDatoshiInt64 is an int64 version of FemtoGasToDatoshi that accepts int64
// as an argument. Maximum allowed x is math.MaxInt64 - FemtoGasPerDatoshi +1,
// violation of this constraint results in panic. Use it carefully.
func FemtoGasToDatoshiInt64(x int64) int64 {
	if x > math.MaxInt64-FemtoGasPerDatoshi+1 {
		panic(fmt.Sprintf("femtoGas overflows conversion bounds: got %d, max %d", x, math.MaxInt64-FemtoGasPerDatoshi+1))
	}
	return (x + FemtoGasPerDatoshi - 1) / FemtoGasPerDatoshi
}

// AddPicoGas consumes the specified amount of gas in picoGAS units if the
// executing method is not whitelisted. If ignoreWhitelisted is specified, the
// GAS will be added irrespectively of context's whitelist marker. It returns
// [ErrGASLimitExceeded] if the gas limit was exceeded.
func (v *VM) AddPicoGas(gas int64, ignoreWhitelisted ...bool) error {
	femtoGas := new(uint256.Int).Mul(uint256.NewInt(uint64(gas)), uint256.NewInt(OpcodePriceMultiplier))
	whitelisted := v.isWhitelisted()
	if len(ignoreWhitelisted) > 0 && ignoreWhitelisted[0] {
		whitelisted = false
	}
	return v.addFemtoGasInternal(femtoGas, whitelisted)
}

// AddFemtoGas consumes the specified amount of gas in femtoGAS units if the
// executing method is not whitelisted. It returns [ErrGASLimitExceeded] if the
// gas limit was exceeded.
func (v *VM) AddFemtoGas(gas int64) error {
	return v.addFemtoGas(gas, v.isWhitelisted())
}

// addFemtoGas consumes the specified amount of gas in femtoGAS units unless
// whitelisted is set. It returns [ErrGASLimitExceeded] if the gas limit was
// exceeded.
func (v *VM) addFemtoGas(gas int64, whitelisted bool) error {
	return v.addFemtoGasInternal(uint256.NewInt(uint64(gas)), whitelisted)
}

// isWhitelisted returns whether the currently executing context is whitelisted.
func (v *VM) isWhitelisted() bool {
	ctx := v.Context()
	return ctx != nil && ctx.sc.whitelisted
}

// addFemtoGasInternal is an internal addFemtoGas representation accepting uint256.Int.
func (v *VM) addFemtoGasInternal(gas *uint256.Int, whitelisted bool) error {
	if !whitelisted {
		v.gasConsumed.Add(v.gasConsumed, gas)
	}
	if v.gasLimit < 0 || !v.gasConsumed.GtUint64(uint64(v.gasLimit)) {
		return nil
	}
	return ErrGASLimitExceeded
}

// AddDatoshi consumes the specified amount of gas in Datoshi units. It returns
// [ErrGASLimitExceeded] if the gas limit was exceeded.
func (v *VM) AddDatoshi(gas int64) error {
	femtoGas := new(uint256.Int).Mul(uint256.NewInt(uint64(gas)), uint256FemtoGasPerDatoshi)
	return v.addFemtoGasInternal(femtoGas, v.isWhitelisted())
}

// Estack returns the evaluation stack, so interop hooks can utilize this.
func (v *VM) Estack() *Stack {
	return v.estack
}

// Istack returns the invocation stack, so interop hooks can utilize this.
func (v *VM) Istack() []*Context {
	return v.istack
}

// PrintOps prints the opcodes of the current loaded program to stdout.
func (v *VM) PrintOps(out io.Writer) {
	if out == nil {
		out = os.Stdout
	}
	w := tabwriter.NewWriter(out, 0, 0, 4, ' ', 0)
	fmt.Fprintln(w, "INDEX\tOPCODE\tPARAMETER")
	realctx := v.Context()
	ctx := &Context{Context: *scparser.NewContext(realctx.sc.prog, 0), sc: realctx.sc}
	for {
		cursor := ""
		instr, parameter, err := ctx.Next()
		if ctx.IP() == realctx.IP() {
			cursor = "\t<<"
		}
		if err != nil {
			fmt.Fprintf(w, "%d\t%s\tERROR: %s%s\n", ctx.IP(), instr, err, cursor)
			break
		}
		var desc = ""
		if parameter != nil {
			switch instr {
			case opcode.JMP, opcode.JMPIF, opcode.JMPIFNOT, opcode.CALL,
				opcode.JMPEQ, opcode.JMPNE,
				opcode.JMPGT, opcode.JMPGE, opcode.JMPLE, opcode.JMPLT,
				opcode.JMPL, opcode.JMPIFL, opcode.JMPIFNOTL, opcode.CALLL,
				opcode.JMPEQL, opcode.JMPNEL,
				opcode.JMPGTL, opcode.JMPGEL, opcode.JMPLEL, opcode.JMPLTL,
				opcode.PUSHA, opcode.ENDTRY, opcode.ENDTRYL:
				desc = getOffsetDesc(ctx, parameter)
			case opcode.TRY, opcode.TRYL:
				catchP, finallyP := scparser.GetTryParams(instr, parameter)
				desc = fmt.Sprintf("catch %s, finally %s",
					getOffsetDesc(ctx, catchP), getOffsetDesc(ctx, finallyP))
			case opcode.INITSSLOT:
				desc = fmt.Sprint(parameter[0])
			case opcode.CONVERT, opcode.ISTYPE:
				typ := stackitem.Type(parameter[0])
				desc = fmt.Sprintf("%s (%x)", typ, parameter[0])
			case opcode.INITSLOT:
				desc = fmt.Sprintf("%d local, %d arg", parameter[0], parameter[1])
			case opcode.SYSCALL:
				name, err := interopnames.FromID(GetInteropID(parameter))
				if err != nil {
					name = "not found"
				}
				desc = fmt.Sprintf("%s (%x)", name, parameter)
			case opcode.PUSHINT8, opcode.PUSHINT16, opcode.PUSHINT32,
				opcode.PUSHINT64, opcode.PUSHINT128, opcode.PUSHINT256:
				val := bigint.FromBytes(parameter)
				desc = fmt.Sprintf("%d (%x)", val, parameter)
			case opcode.LDLOC, opcode.STLOC, opcode.LDARG, opcode.STARG, opcode.LDSFLD, opcode.STSFLD:
				desc = fmt.Sprintf("%d (%x)", parameter[0], parameter)
			default:
				if utf8.Valid(parameter) {
					desc = fmt.Sprintf("%x (%q)", parameter, parameter)
				} else {
					// Try converting the parameter to an address and swap the endianness
					// if the parameter is a 20-byte value.
					u, err := util.Uint160DecodeBytesBE(parameter)
					if err == nil {
						desc = fmt.Sprintf("%x (%q, %q)", parameter, address.Uint160ToString(u), "0x"+u.StringLE())
					} else {
						desc = fmt.Sprintf("%x", parameter)
					}
				}
			}
		}

		fmt.Fprintf(w, "%d\t%s\t%s%s\n", ctx.IP(), instr, desc, cursor)
		if ctx.NextIP() >= ctx.LenInstr() {
			break
		}
	}
	w.Flush()
}

func getOffsetDesc(ctx *Context, parameter []byte) string {
	offset, rOffset, err := ctx.CalcJumpOffset(parameter)
	if err != nil {
		return fmt.Sprintf("ERROR: %v", err)
	}
	return fmt.Sprintf("%d (%d/%x)", offset, rOffset, parameter)
}

// AddBreakPoint adds a breakpoint to the current context.
func (v *VM) AddBreakPoint(n int) {
	ctx := v.Context()
	ctx.sc.breakPoints = append(ctx.sc.breakPoints, n)
}

// RemoveBreakPoint removes the breakpoint in the current context.
func (v *VM) RemoveBreakPoint(n int) {
	ctx := v.Context()
	ctx.sc.breakPoints = slices.DeleteFunc(ctx.sc.breakPoints, func(i int) bool {
		return i == n
	})
}

// AddBreakPointRel adds a breakpoint relative to the current
// instruction pointer.
func (v *VM) AddBreakPointRel(n int) {
	ctx := v.Context()
	v.AddBreakPoint(ctx.NextIP() + n)
}

// LoadFileWithFlags loads a program in NEF format from the given path, ready to execute it.
func (v *VM) LoadFileWithFlags(path string, f callflag.CallFlag) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	nef, err := nef.FileFromBytes(b)
	if err != nil {
		return err
	}
	v.LoadWithFlags(nef.Script, f)
	return nil
}

// EnableInvocationTree enables collecting invocation tree data.
func (v *VM) EnableInvocationTree() {
	v.invTree = &invocations.Tree{}
}

// GetInvocationTree returns the current invocation tree structure.
func (v *VM) GetInvocationTree() *invocations.Tree {
	return v.invTree
}

// Load initializes the VM with the program given.
func (v *VM) Load(prog []byte) {
	v.LoadWithFlags(prog, callflag.NoneFlag)
}

// LoadWithFlags initializes the VM with the program and flags given.
func (v *VM) LoadWithFlags(prog []byte, f callflag.CallFlag) {
	// Clear all stacks and state, it could be a reload.
	v.istack = v.istack[:0]
	v.estack.Clear()
	v.state = vmstate.None
	v.gasConsumed = uint256.NewInt(0)
	v.invTree = nil
	v.LoadScriptWithFlags(prog, f)
}

// LoadScript loads a script from the internal script table. It
// will immediately push a new context created from this script to
// the invocation stack and starts executing it.
func (v *VM) LoadScript(b []byte) {
	v.LoadScriptWithFlags(b, callflag.NoneFlag)
}

// LoadScriptWithFlags loads script and sets call flag to f.
func (v *VM) LoadScriptWithFlags(b []byte, f callflag.CallFlag) {
	v.loadScriptWithCallingHash(b, nil, nil, v.GetCurrentScriptHash(), util.Uint160{}, f, -1, 0, nil, nil, false)
}

// LoadDynamicScript loads the given script with the given flags. This script is
// considered to be dynamic, it can either return no value at all or return
// exactly one value.
func (v *VM) LoadDynamicScript(b []byte, f callflag.CallFlag) {
	v.loadScriptWithCallingHash(b, nil, nil, v.GetCurrentScriptHash(), util.Uint160{}, f, -1, 0, DynamicOnUnload, nil, false)
}

// LoadScriptWithHash is similar to the LoadScriptWithFlags method, but it also loads
// the given script hash directly into the Context to avoid its recalculations and to make
// it possible to override it for deployed contracts with special hashes (the function
// assumes that it is used for deployed contracts setting context's parameters
// accordingly). It's up to the user of this function to make sure the script and hash match
// each other.
func (v *VM) LoadScriptWithHash(b []byte, hash util.Uint160, f callflag.CallFlag) {
	v.loadScriptWithCallingHash(b, nil, nil, v.GetCurrentScriptHash(), hash, f, 1, 0, nil, nil, false)
}

// LoadNEFMethod allows to create a context to execute a method from the NEF
// file with the specified caller and executing hash, call flags, return value,
// method and _initialize offsets.
func (v *VM) LoadNEFMethod(exe *nef.File, manifest *manifest.Manifest, caller util.Uint160, hash util.Uint160, f callflag.CallFlag,
	hasReturn bool, methodOff int, initOff int, onContextUnload ContextUnloadCallback, onContextUnloaded ContextUnloadedCallback, whitelisted bool) {
	var rvcount int
	if hasReturn {
		rvcount = 1
	}
	v.loadScriptWithCallingHash(exe.Script, exe, manifest, caller, hash, f, rvcount, methodOff, onContextUnload, onContextUnloaded, whitelisted)
	if initOff >= 0 {
		v.Call(initOff)
	}
}

// loadScriptWithCallingHash is similar to LoadScriptWithHash but sets calling hash explicitly.
// It should be used for calling from native contracts.
func (v *VM) loadScriptWithCallingHash(b []byte, exe *nef.File, manifest *manifest.Manifest, caller util.Uint160,
	hash util.Uint160, f callflag.CallFlag, rvcount int, offset int, onContextUnload ContextUnloadCallback, onContextUnloaded ContextUnloadedCallback, whitelisted bool) {
	v.checkInvocationStackSize()
	ctx := NewContextWithParams(b, rvcount, offset)
	parent := v.Context()
	if parent != nil {
		ctx.sc.callingContext = parent.sc
		parent.sc.estack = v.estack
	}
	if rvcount != -1 || v.estack.Len() != 0 {
		v.estack = subStack(v.estack)
	}
	ctx.sc.estack = v.estack
	initStack(&ctx.tryStack, "exception", nil)
	ctx.sc.callFlag = f
	ctx.sc.scriptHash = hash
	ctx.sc.callingScriptHash = caller
	ctx.sc.NEF = exe
	ctx.sc.Manifest = manifest
	ctx.sc.whitelisted = whitelisted
	if v.invTree != nil {
		curTree := v.invTree
		if parent != nil {
			curTree = parent.sc.invTree
		}
		newTree := &invocations.Tree{Current: ctx.ScriptHash()}
		curTree.Calls = append(curTree.Calls, newTree)
		ctx.sc.invTree = newTree
	}
	ctx.sc.onUnload = onContextUnload
	ctx.sc.onUnloaded = onContextUnloaded
	v.istack = append(v.istack, ctx)
}

// Context returns the current executed context. Nil if there is no context,
// which implies no program is loaded.
func (v *VM) Context() *Context {
	if len(v.istack) == 0 {
		return nil
	}
	return v.istack[len(v.istack)-1]
}

// PopResult is used to pop the first item of the evaluation stack. This allows
// us to test the compiler and the vm in a bi-directional way.
func (v *VM) PopResult() any {
	if v.estack.Len() == 0 {
		return nil
	}
	return v.estack.Pop().Value()
}

// DumpIStack returns json formatted representation of the invocation stack.
func (v *VM) DumpIStack() string {
	b, _ := json.MarshalIndent(v.istack, "", "    ")
	return string(b)
}

// DumpEStack returns json formatted representation of the execution stack.
func (v *VM) DumpEStack() string {
	return dumpStack(v.estack)
}

// dumpStack returns json formatted representation of the given stack.
func dumpStack(s *Stack) string {
	b, _ := json.MarshalIndent(s, "", "    ")
	return string(b)
}

// State returns the state for the VM.
func (v *VM) State() vmstate.State {
	return v.state
}

// Ready returns true if the VM is ready to execute the loaded program.
// It will return false if no program is loaded.
func (v *VM) Ready() bool {
	return len(v.istack) > 0
}

// Run starts execution of the loaded program.
func (v *VM) Run() error {
	var ctx *Context

	if !v.Ready() {
		v.state = vmstate.Fault
		return errors.New("no program loaded")
	}

	if v.state.HasFlag(vmstate.Fault) {
		// VM already ran something and failed, in general its state is
		// undefined in this case so we can't run anything.
		return errors.New("VM has failed")
	}
	// vmstate.Halt (the default) or vmstate.Break are safe to continue.
	v.state = vmstate.None
	ctx = v.Context()
	for {
		switch {
		case v.state.HasFlag(vmstate.Fault):
			// Should be caught and reported already by the v.Step(),
			// but we're checking here anyway just in case.
			return errors.New("VM has failed")
		case v.state.HasFlag(vmstate.Halt), v.state.HasFlag(vmstate.Break):
			// Normal exit from this loop.
			return nil
		case v.state == vmstate.None:
			if err := v.step(ctx); err != nil {
				return err
			}
		default:
			v.state = vmstate.Fault
			return errors.New("unknown state")
		}
		// check for breakpoint before executing the next instruction
		ctx = v.Context()
		if ctx != nil && ctx.atBreakPoint() {
			v.state = vmstate.Break
		}
	}
}

// Step 1 instruction in the program.
func (v *VM) Step() error {
	ctx := v.Context()
	return v.step(ctx)
}

// step executes one instruction in the given context.
func (v *VM) step(ctx *Context) error {
	ip := ctx.NextIP()
	op, param, err := ctx.Next()
	if v.hooks.onExec != nil {
		scriptHash := v.GetCurrentScriptHash()
		v.hooks.onExec(scriptHash, ip, op)
	}
	if err != nil {
		v.state = vmstate.Fault
		return newError(ctx.IP(), op, err)
	}
	return v.opcodeExecutor(ctx, op, param)
}

// StepInto behaves the same as “step over” in case the line does not contain a function. Otherwise,
// the debugger will enter the called function and continue line-by-line debugging there.
func (v *VM) StepInto() error {
	ctx := v.Context()

	if ctx == nil {
		v.state = vmstate.Halt
	}

	if v.HasStopped() {
		return nil
	}

	if ctx != nil && ctx.sc.prog != nil {
		op, param, err := ctx.Next()
		if err != nil {
			v.state = vmstate.Fault
			return newError(ctx.IP(), op, err)
		}
		vErr := v.opcodeExecutor(ctx, op, param)
		if vErr != nil {
			return vErr
		}
	}

	cctx := v.Context()
	if cctx != nil && cctx.atBreakPoint() {
		v.state = vmstate.Break
	}
	return nil
}

// StepOut takes the debugger to the line where the current function was called.
func (v *VM) StepOut() error {
	var err error
	if v.state == vmstate.Break {
		v.state = vmstate.None
	}

	expSize := len(v.istack)
	for v.state == vmstate.None && len(v.istack) >= expSize {
		err = v.StepInto()
	}
	if v.state == vmstate.None {
		v.state = vmstate.Break
	}
	return err
}

// StepOver takes the debugger to the line that will step over the given line.
// If the line contains a function, the function will be executed and the result is returned without debugging each line.
func (v *VM) StepOver() error {
	var err error
	if v.HasStopped() {
		return err
	}

	if v.state == vmstate.Break {
		v.state = vmstate.None
	}

	expSize := len(v.istack)
	for {
		err = v.StepInto()
		if v.state != vmstate.None || len(v.istack) <= expSize {
			break
		}
	}

	if v.state == vmstate.None {
		v.state = vmstate.Break
	}

	return err
}

// StepInstructions executes up to n instructions one by one, entering called
// functions, and stops earlier if a breakpoint is reached or the VM stops.
// The VM is left in the break state unless it has stopped.
func (v *VM) StepInstructions(n int) error {
	if v.HasStopped() {
		return nil
	}
	if v.state == vmstate.Break {
		v.state = vmstate.None
	}
	for range n {
		// Context.Next returns the implicit RET once the instruction pointer
		// reaches the end of the script, so stepping continues past the last
		// instruction until the VM halts and the context is unloaded.
		ctx := v.Context()
		if ctx == nil {
			break
		}
		if err := v.StepInto(); err != nil {
			return err
		}
		if v.state != vmstate.None {
			break
		}
	}
	if v.state == vmstate.None {
		v.state = vmstate.Break
	}
	return nil
}

// HasFailed returns whether the VM is in the failed state now. Usually, it's used to
// check status after Run.
func (v *VM) HasFailed() bool {
	return v.state.HasFlag(vmstate.Fault)
}

// HasStopped returns whether the VM is in the Halt or Failed state.
func (v *VM) HasStopped() bool {
	return v.state.HasFlag(vmstate.Halt) || v.state.HasFlag(vmstate.Fault)
}

// HasHalted returns whether the VM is in the Halt state.
func (v *VM) HasHalted() bool {
	return v.state.HasFlag(vmstate.Halt)
}

// AtBreakpoint returns whether the VM is at breakpoint.
func (v *VM) AtBreakpoint() bool {
	return v.state.HasFlag(vmstate.Break)
}

// GetInteropID converts instruction parameter to an interop ID.
func GetInteropID(parameter []byte) uint32 {
	return binary.LittleEndian.Uint32(parameter)
}

// OpcodeExecutorV0 executes op charging its static price upfront.
func (v *VM) OpcodeExecutorV0(ctx *Context, op opcode.Opcode, parameter []byte) (err error) {
	// Instead of polluting the whole VM logic with error handling, we will recover
	// each panic at a central point, putting the VM in a fault state and setting error.
	defer func() {
		if errRecover := recover(); errRecover != nil {
			v.state = vmstate.Fault
			err = newError(ctx.IP(), op, errRecover)
		} else if v.refs > MaxStackSize {
			v.state = vmstate.Fault
			err = newError(ctx.IP(), op, fmt.Sprintf("stack is too big: %d vs %d", int(v.refs), MaxStackSize))
		}
	}()

	if v.getPrice != nil && ctx.IP() < len(ctx.sc.prog) && !ctx.sc.whitelisted {
		p := v.getPrice(op, nil)
		if err := v.addFemtoGas(p, ctx.sc.whitelisted); err != nil {
			panic(err)
		}
	}
	_, err = v.execute(ctx, op, parameter)
	return
}

// OpcodeExecutorV1 executes op charging its dynamic price after execution, based on runtime parameters.
func (v *VM) OpcodeExecutorV1(ctx *Context, op opcode.Opcode, parameter []byte) (err error) {
	// Instead of polluting the whole VM logic with error handling, we will recover
	// each panic at a central point, putting the VM in a fault state and setting error.
	var priceParams *OpcodePriceParams
	defer func(inProgram, whitelisted bool) {
		errRecover := recover()
		if v.getPrice != nil && inProgram && !whitelisted {
			if priceParams == nil {
				priceParams = new(OpcodePriceParams)
			}
			p := v.getPrice(op, priceParams)
			if addErr := v.addFemtoGas(p, whitelisted); addErr != nil {
				v.state = vmstate.Fault
				var resErr = addErr
				if errRecover != nil {
					resErr = fmt.Errorf("%s; failed to charge execution fee: %w", errRecover, resErr)
				}
				err = newError(ctx.IP(), op, resErr)
				return
			}
		}
		if errRecover != nil {
			v.state = vmstate.Fault
			err = newError(ctx.IP(), op, errRecover)
		} else if v.refs > MaxStackSize {
			v.state = vmstate.Fault
			err = newError(ctx.IP(), op, fmt.Sprintf("stack is too big: %d vs %d", int(v.refs), MaxStackSize))
		}
	}(ctx.IP() < len(ctx.sc.prog), v.isWhitelisted())
	priceParams, err = v.execute(ctx, op, parameter)
	return
}

// execute performs an instruction cycle in the VM. Acting on the instruction (opcode).
func (v *VM) execute(ctx *Context, op opcode.Opcode, parameter []byte) (priceParams *OpcodePriceParams, err error) {
	if op <= opcode.PUSHINT256 {
		v.estack.PushItem(stackitem.NewBigInteger(bigint.FromBytes(parameter)))
		return
	}

	switch op {
	case opcode.PUSHM1, opcode.PUSH0, opcode.PUSH1, opcode.PUSH2, opcode.PUSH3,
		opcode.PUSH4, opcode.PUSH5, opcode.PUSH6, opcode.PUSH7,
		opcode.PUSH8, opcode.PUSH9, opcode.PUSH10, opcode.PUSH11,
		opcode.PUSH12, opcode.PUSH13, opcode.PUSH14, opcode.PUSH15,
		opcode.PUSH16:
		val := int(op) - int(opcode.PUSH0)
		v.estack.PushItem(stackitem.NewBigInteger(big.NewInt(int64(val))))

	case opcode.PUSHDATA1, opcode.PUSHDATA2, opcode.PUSHDATA4:
		v.estack.PushItem(stackitem.NewByteArray(parameter))

	case opcode.PUSHT, opcode.PUSHF:
		v.estack.PushItem(stackitem.NewBool(op == opcode.PUSHT))

	case opcode.PUSHA:
		n := getJumpOffset(ctx, parameter)
		ptr := stackitem.NewPointerWithHash(n, ctx.sc.prog, ctx.ScriptHash())
		v.estack.PushItem(ptr)

	case opcode.PUSHNULL:
		v.estack.PushItem(stackitem.Null{})

	case opcode.ISNULL:
		r := v.refs
		_, ok := v.estack.Pop().value.(stackitem.Null)
		v.estack.PushItem(stackitem.Bool(ok))
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.ISTYPE:
		r := v.refs
		res := v.estack.Pop().Item()
		typ := stackitem.Type(parameter[0])
		if typ == stackitem.AnyT || !typ.IsValid() {
			panic(fmt.Sprintf("invalid type: %d", parameter[0]))
		}
		v.estack.PushItem(stackitem.Bool(res.Type() == typ))
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.CONVERT:
		toType := stackitem.Type(parameter[0])
		r1 := v.refs
		item := v.estack.Pop().Item()
		result, err := item.Convert(toType)
		if err != nil {
			panic(err)
		}
		r2 := v.refs
		v.estack.PushItem(result)
		fromType := item.Type()
		var typ stackitem.Type
		var l int
		if fromType == stackitem.ArrayT && toType == stackitem.StructT || fromType == stackitem.StructT && toType == stackitem.ArrayT {
			typ = stackitem.ArrayT
			l = len(item.Value().([]stackitem.Item))
		} else if fromType == stackitem.ByteArrayT && toType == stackitem.BufferT || fromType == stackitem.BufferT && toType == stackitem.ByteArrayT {
			typ = stackitem.ByteArrayT
			l = len(item.Value().([]byte))
		}
		priceParams = &OpcodePriceParams{Typ: typ, RefsDelta: int(r1-r2) + int(v.refs-r2), Length: l}

	case opcode.INITSSLOT:
		if parameter[0] == 0 {
			panic("zero argument")
		}
		ctx.sc.static.init(int(parameter[0]), &v.refs)
		priceParams = &OpcodePriceParams{RefsDelta: int(parameter[0])}

	case opcode.INITSLOT:
		if ctx.local != nil || ctx.arguments != nil {
			panic("already initialized")
		}
		if parameter[0] == 0 && parameter[1] == 0 {
			panic("zero argument")
		}
		if parameter[0] > 0 {
			ctx.local.init(int(parameter[0]), &v.refs)
		}
		if parameter[1] > 0 {
			ctx.arguments.initFromStack(int(parameter[1]), v.estack)
		}
		priceParams = &OpcodePriceParams{RefsDelta: int(parameter[0]), Length: int(parameter[1])}

	case opcode.LDSFLD0, opcode.LDSFLD1, opcode.LDSFLD2, opcode.LDSFLD3, opcode.LDSFLD4, opcode.LDSFLD5, opcode.LDSFLD6:
		item := ctx.sc.static.Get(int(op - opcode.LDSFLD0))
		v.estack.PushItem(item)

	case opcode.LDSFLD:
		item := ctx.sc.static.Get(int(parameter[0]))
		v.estack.PushItem(item)

	case opcode.STSFLD0, opcode.STSFLD1, opcode.STSFLD2, opcode.STSFLD3, opcode.STSFLD4, opcode.STSFLD5, opcode.STSFLD6:
		r := v.refs
		ctx.sc.static.store(v.estack, int(op-opcode.STSFLD0), &v.refs)
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.STSFLD:
		r := v.refs
		ctx.sc.static.store(v.estack, int(parameter[0]), &v.refs)
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.LDLOC0, opcode.LDLOC1, opcode.LDLOC2, opcode.LDLOC3, opcode.LDLOC4, opcode.LDLOC5, opcode.LDLOC6:
		item := ctx.local.Get(int(op - opcode.LDLOC0))
		v.estack.PushItem(item)

	case opcode.LDLOC:
		item := ctx.local.Get(int(parameter[0]))
		v.estack.PushItem(item)

	case opcode.STLOC0, opcode.STLOC1, opcode.STLOC2, opcode.STLOC3, opcode.STLOC4, opcode.STLOC5, opcode.STLOC6:
		r := v.refs
		ctx.local.store(v.estack, int(op-opcode.STLOC0), &v.refs)
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.STLOC:
		r := v.refs
		ctx.local.store(v.estack, int(parameter[0]), &v.refs)
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.LDARG0, opcode.LDARG1, opcode.LDARG2, opcode.LDARG3, opcode.LDARG4, opcode.LDARG5, opcode.LDARG6:
		item := ctx.arguments.Get(int(op - opcode.LDARG0))
		v.estack.PushItem(item)

	case opcode.LDARG:
		item := ctx.arguments.Get(int(parameter[0]))
		v.estack.PushItem(item)

	case opcode.STARG0, opcode.STARG1, opcode.STARG2, opcode.STARG3, opcode.STARG4, opcode.STARG5, opcode.STARG6:
		r := v.refs
		ctx.arguments.store(v.estack, int(op-opcode.STARG0), &v.refs)
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.STARG:
		r := v.refs
		ctx.arguments.store(v.estack, int(parameter[0]), &v.refs)
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.NEWBUFFER:
		n := toInt(v.estack.Pop().BigInt())
		if n < 0 || n > stackitem.MaxSize {
			panic("invalid size")
		}
		v.estack.PushItem(stackitem.NewBuffer(make([]byte, n)))
		priceParams = &OpcodePriceParams{Length: n}

	case opcode.MEMCPY:
		n := toInt(v.estack.Pop().BigInt())
		if n < 0 {
			panic("invalid size")
		}
		si := toInt(v.estack.Pop().BigInt())
		if si < 0 {
			panic("invalid source index")
		}
		src := v.estack.Pop().Bytes()
		if sum := si + n; sum < 0 || sum > len(src) {
			panic("size is too big")
		}
		di := toInt(v.estack.Pop().BigInt())
		if di < 0 {
			panic("invalid destination index")
		}
		dst := v.estack.Pop().value.(*stackitem.Buffer).Value().([]byte)
		if sum := di + n; sum < 0 || sum > len(dst) {
			panic("size is too big")
		}
		copy(dst[di:], src[si:si+n])
		priceParams = &OpcodePriceParams{Length: n}

	case opcode.CAT:
		b := v.estack.Pop().Bytes()
		a := v.estack.Pop().Bytes()
		l := len(a) + len(b)
		if l > stackitem.MaxSize {
			panic(fmt.Sprintf("too big item: %d", l))
		}
		ab := make([]byte, l)
		copy(ab, a)
		copy(ab[len(a):], b)
		v.estack.PushItem(stackitem.NewBuffer(ab))
		priceParams = &OpcodePriceParams{Length: l}

	case opcode.SUBSTR:
		l := toInt(v.estack.Pop().BigInt())
		if l < 0 {
			panic("negative length")
		}
		o := toInt(v.estack.Pop().BigInt())
		if o < 0 {
			panic("negative index")
		}
		s := v.estack.Pop().Bytes()
		last := l + o
		if last > len(s) {
			panic("invalid offset")
		}
		res := make([]byte, l)
		copy(res, s[o:last])
		v.estack.PushItem(stackitem.NewBuffer(res))
		priceParams = &OpcodePriceParams{Length: l}

	case opcode.LEFT:
		l := toInt(v.estack.Pop().BigInt())
		if l < 0 {
			panic("negative length")
		}
		s := v.estack.Pop().Bytes()
		if t := len(s); l > t {
			panic("size is too big")
		}
		res := make([]byte, l)
		copy(res, s[:l])
		v.estack.PushItem(stackitem.NewBuffer(res))
		priceParams = &OpcodePriceParams{Length: l}

	case opcode.RIGHT:
		l := toInt(v.estack.Pop().BigInt())
		if l < 0 {
			panic("negative length")
		}
		s := v.estack.Pop().Bytes()
		res := make([]byte, l)
		copy(res, s[len(s)-l:])
		v.estack.PushItem(stackitem.NewBuffer(res))
		priceParams = &OpcodePriceParams{Length: l}

	case opcode.DEPTH:
		v.estack.PushItem(stackitem.NewBigInteger(big.NewInt(int64(v.estack.Len()))))

	case opcode.DROP:
		if v.estack.Len() < 1 {
			panic("stack is too small")
		}
		r := v.refs
		v.estack.Pop()
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.NIP:
		if v.estack.Len() < 2 {
			panic("no second element found")
		}
		r := v.refs
		_ = v.estack.RemoveAt(1)
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.XDROP:
		r := v.refs
		n := toInt(v.estack.Pop().BigInt())
		if n < 0 {
			panic("invalid length")
		}
		if v.estack.Len() < n+1 {
			panic("bad index")
		}
		_ = v.estack.RemoveAt(n)
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs), Length: n}

	case opcode.CLEAR:
		r := v.refs
		l := v.estack.Len()
		v.estack.Clear()
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs), Length: l}

	case opcode.DUP:
		v.estack.Push(v.estack.Peek(0))

	case opcode.OVER:
		if v.estack.Len() < 2 {
			panic("no second element found")
		}
		a := v.estack.Peek(1)
		v.estack.Push(a)

	case opcode.PICK:
		n := toInt(v.estack.Pop().BigInt())
		if n < 0 {
			panic("negative stack item returned")
		}
		if v.estack.Len() < n+1 {
			panic("no nth element found")
		}
		a := v.estack.Peek(n)
		v.estack.Push(a)

	case opcode.TUCK:
		if v.estack.Len() < 2 {
			panic("too short stack to TUCK")
		}
		a := v.estack.Peek(0)
		v.estack.InsertAt(a, 2)

	case opcode.SWAP:
		err := v.estack.Swap(1, 0)
		if err != nil {
			panic(err.Error())
		}

	case opcode.ROT:
		err := v.estack.Roll(2)
		if err != nil {
			panic(err.Error())
		}
		priceParams = &OpcodePriceParams{Length: 2}

	case opcode.ROLL:
		n := toInt(v.estack.Pop().BigInt())
		err := v.estack.Roll(n)
		if err != nil {
			panic(err.Error())
		}
		priceParams = &OpcodePriceParams{Length: n}

	case opcode.REVERSE3, opcode.REVERSE4, opcode.REVERSEN:
		n := 3
		switch op {
		case opcode.REVERSE4:
			n = 4
		case opcode.REVERSEN:
			n = toInt(v.estack.Pop().BigInt())
		default:
		}
		if err := v.estack.ReverseTop(n); err != nil {
			panic(err.Error())
		}
		priceParams = &OpcodePriceParams{Length: n}

	// Bit operations.
	case opcode.INVERT:
		i := v.estack.Pop().BigInt()
		v.estack.PushItem(stackitem.NewBigInteger(new(big.Int).Not(i)))

	case opcode.AND:
		b := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()
		v.estack.PushItem(stackitem.NewBigInteger(new(big.Int).And(b, a)))

	case opcode.OR:
		b := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()
		v.estack.PushItem(stackitem.NewBigInteger(new(big.Int).Or(b, a)))

	case opcode.XOR:
		b := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()
		v.estack.PushItem(stackitem.NewBigInteger(new(big.Int).Xor(b, a)))

	case opcode.EQUAL, opcode.NOTEQUAL:
		if v.estack.Len() < 2 {
			panic("need a pair of elements on the stack")
		}
		b := v.estack.Pop()
		a := v.estack.Pop()
		res := stackitem.Bool(a.value.Equals(b.value) == (op == opcode.EQUAL))
		v.estack.PushItem(res)

	// Numeric operations.
	case opcode.SIGN:
		x := v.estack.Pop().BigInt()
		v.estack.PushItem(stackitem.NewBigInteger(big.NewInt(int64(x.Sign()))))

	case opcode.ABS:
		x := v.estack.Pop().BigInt()
		v.estack.PushItem(stackitem.NewBigInteger(new(big.Int).Abs(x)))

	case opcode.NEGATE:
		x := v.estack.Pop().BigInt()
		v.estack.PushItem(stackitem.NewBigInteger(new(big.Int).Neg(x)))

	case opcode.INC:
		x := v.estack.Pop().BigInt()
		a := new(big.Int).Add(x, bigOne)
		v.estack.PushItem(stackitem.NewBigInteger(a))

	case opcode.DEC:
		x := v.estack.Pop().BigInt()
		a := new(big.Int).Sub(x, bigOne)
		v.estack.PushItem(stackitem.NewBigInteger(a))

	case opcode.ADD:
		a := v.estack.Pop().BigInt()
		b := v.estack.Pop().BigInt()

		c := new(big.Int).Add(a, b)
		v.estack.PushItem(stackitem.NewBigInteger(c))

	case opcode.SUB:
		b := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()

		c := new(big.Int).Sub(a, b)
		v.estack.PushItem(stackitem.NewBigInteger(c))

	case opcode.MUL:
		a := v.estack.Pop().BigInt()
		b := v.estack.Pop().BigInt()

		c := new(big.Int).Mul(a, b)
		v.estack.PushItem(stackitem.NewBigInteger(c))

	case opcode.DIV:
		b := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()

		v.estack.PushItem(stackitem.NewBigInteger(new(big.Int).Quo(a, b)))

	case opcode.MOD:
		b := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()

		v.estack.PushItem(stackitem.NewBigInteger(new(big.Int).Rem(a, b)))

	case opcode.POW:
		exp := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()
		if ei := exp.Uint64(); !exp.IsUint64() || ei > maxSHLArg {
			panic("invalid exponent")
		}
		v.estack.PushItem(stackitem.NewBigInteger(new(big.Int).Exp(a, exp, nil)))

	case opcode.SQRT:
		a := v.estack.Pop().BigInt()
		if a.Sign() == -1 {
			panic("negative value")
		}

		v.estack.PushItem(stackitem.NewBigInteger(new(big.Int).Sqrt(a)))

	case opcode.MODMUL:
		modulus := v.estack.Pop().BigInt()
		if modulus.Sign() == 0 {
			panic("zero modulus")
		}
		x2 := v.estack.Pop().BigInt()
		x1 := v.estack.Pop().BigInt()

		res := new(big.Int).Mul(x1, x2)
		v.estack.PushItem(stackitem.NewBigInteger(res.Rem(res, modulus)))

	case opcode.MODPOW:
		modulus := v.estack.Pop().BigInt()
		exponent := v.estack.Pop().BigInt()
		base := v.estack.Pop().BigInt()
		res := new(big.Int)
		switch exponent.Cmp(bigMinusOne) {
		case -1:
			panic("exponent should be >= -1")
		case 0:
			if base.Cmp(bigZero) <= 0 {
				panic("invalid base")
			}
			if modulus.Cmp(bigTwo) < 0 {
				panic("invalid modulus")
			}
			if res.ModInverse(base, modulus) == nil {
				panic("base and modulus are not relatively prime")
			}
		case 1:
			if modulus.Sign() == 0 {
				panic("zero modulus") // https://docs.microsoft.com/en-us/dotnet/api/system.numerics.biginteger.modpow?view=net-6.0#exceptions
			}
			res.Exp(base, exponent, modulus)

			// https://github.com/nspcc-dev/neo-go/issues/3612
			if base.Sign() < 0 && exponent.Bit(0) == 1 && res.Sign() != 0 {
				absModulus := new(big.Int).Abs(modulus)
				res.Sub(res, absModulus)
			}
		}

		v.estack.PushItem(stackitem.NewBigInteger(res))

	case opcode.SHL, opcode.SHR:
		b := toInt(v.estack.Pop().BigInt())
		if b < 0 || b > maxSHLArg {
			panic(fmt.Sprintf("operand must be between %d and %d", 0, maxSHLArg))
		}
		if !v.isHardforkEnabled(config.HFGorgon) && b == 0 {
			return
		}
		a := v.estack.Pop().BigInt()

		var item big.Int
		if op == opcode.SHL {
			item.Lsh(a, uint(b))
		} else {
			item.Rsh(a, uint(b))
		}

		v.estack.PushItem(stackitem.NewBigInteger(&item))

	case opcode.NOT:
		x := v.estack.Pop().Bool()
		v.estack.PushItem(stackitem.Bool(!x))

	case opcode.BOOLAND:
		b := v.estack.Pop().Bool()
		a := v.estack.Pop().Bool()
		v.estack.PushItem(stackitem.Bool(a && b))

	case opcode.BOOLOR:
		b := v.estack.Pop().Bool()
		a := v.estack.Pop().Bool()
		v.estack.PushItem(stackitem.Bool(a || b))

	case opcode.NZ:
		x := v.estack.Pop().BigInt()
		v.estack.PushItem(stackitem.Bool(x.Sign() != 0))

	case opcode.NUMEQUAL:
		b := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()
		v.estack.PushItem(stackitem.Bool(a.Cmp(b) == 0))

	case opcode.NUMNOTEQUAL:
		b := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()
		v.estack.PushItem(stackitem.Bool(a.Cmp(b) != 0))

	case opcode.LT, opcode.LE, opcode.GT, opcode.GE:
		eb := v.estack.Pop()
		ea := v.estack.Pop()
		_, aNil := ea.Item().(stackitem.Null)
		_, bNil := eb.Item().(stackitem.Null)

		res := !aNil && !bNil
		if res {
			cmp := ea.BigInt().Cmp(eb.BigInt())
			switch op {
			case opcode.LT:
				res = cmp == -1
			case opcode.LE:
				res = cmp <= 0
			case opcode.GT:
				res = cmp == 1
			case opcode.GE:
				res = cmp >= 0
			default:
			}
		}
		v.estack.PushItem(stackitem.Bool(res))

	case opcode.MIN:
		b := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()
		val := a
		if a.Cmp(b) == 1 {
			val = b
		}
		v.estack.PushItem(stackitem.NewBigInteger(val))

	case opcode.MAX:
		b := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()
		val := a
		if a.Cmp(b) == -1 {
			val = b
		}
		v.estack.PushItem(stackitem.NewBigInteger(val))

	case opcode.WITHIN:
		b := v.estack.Pop().BigInt()
		a := v.estack.Pop().BigInt()
		x := v.estack.Pop().BigInt()
		v.estack.PushItem(stackitem.Bool(a.Cmp(x) <= 0 && x.Cmp(b) == -1))

	// Object operations
	case opcode.NEWARRAY0:
		v.estack.PushItem(stackitem.NewArray([]stackitem.Item{}))

	case opcode.NEWARRAY, opcode.NEWARRAYT, opcode.NEWSTRUCT:
		n := toInt(v.estack.Pop().BigInt())
		if n < 0 || n > MaxStackSize {
			panic("wrong number of elements")
		}
		typ := stackitem.AnyT
		if op == opcode.NEWARRAYT {
			typ = stackitem.Type(parameter[0])
		}
		items := makeArrayOfType(int(n), typ)
		var res stackitem.Item
		if op == opcode.NEWSTRUCT {
			var st = stackitem.NewStruct(items)
			st.IncRC()
			res = st
		} else {
			var ar = stackitem.NewArray(items)
			ar.IncRC()
			res = ar
		}
		v.estack.pushItemCounted(res, n+1)
		priceParams = &OpcodePriceParams{Typ: typ, Length: n}

	case opcode.NEWSTRUCT0:
		v.estack.PushItem(stackitem.NewStruct([]stackitem.Item{}))

	case opcode.APPEND:
		r1 := v.refs
		itemElem := v.estack.Pop()
		arrElem := v.estack.Pop()

		val, nClonedItems := cloneIfStruct(itemElem.value)

		var isReferenced bool
		switch t := arrElem.value.(type) {
		case *stackitem.Array:
			isReferenced = t.IsReferenced()
			t.Append(val)
		case *stackitem.Struct:
			isReferenced = t.IsReferenced()
			t.Append(val)
		default:
			panic("APPEND: not of underlying type Array")
		}

		r2 := v.refs
		if isReferenced {
			v.refs.Add(val)
		}
		priceParams = &OpcodePriceParams{RefsDelta: int(v.refs-r2) + int(r1-r2), NClonedItems: nClonedItems}

	case opcode.PACKMAP:
		r := v.refs
		n := toInt(v.estack.Pop().BigInt())
		if n < 0 || n*2 > v.estack.Len() {
			panic("invalid length")
		}

		m := stackitem.NewMap()
		for range n {
			key := v.estack.popNoRef()
			val := v.estack.popNoRef().value
			if item := m.Add(key.value, val); item != nil {
				v.refs-- // Key is primitive type.
				v.refs.Remove(item)
			}
		}
		m.IncRC()
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs), Length: n}
		v.estack.pushItemCounted(m, 1)

	case opcode.PACKSTRUCT, opcode.PACK:
		n := toInt(v.estack.Pop().BigInt())
		if n < 0 || n > v.estack.Len() {
			panic("OPACK: invalid length")
		}

		items := make([]stackitem.Item, n)
		for i := range n {
			items[i] = v.estack.popNoRef().value
		}

		var res stackitem.Item
		if op == opcode.PACK {
			var ar = stackitem.NewArray(items)
			ar.IncRC()
			res = ar
		} else {
			var st = stackitem.NewStruct(items)
			st.IncRC()
			res = st
		}
		v.estack.pushItemCounted(res, 1)
		priceParams = &OpcodePriceParams{Length: n}

	case opcode.UNPACK:
		e := v.estack.popNoRef()
		v.refs--
		var arr []stackitem.Item
		var l int
		var isReferenced bool

		switch t := e.value.(type) {
		case *stackitem.Array:
			t.DecRC()
			isReferenced = t.IsReferenced()
			arr = t.Value().([]stackitem.Item)
		case *stackitem.Struct:
			t.DecRC()
			isReferenced = t.IsReferenced()
			arr = t.Value().([]stackitem.Item)
		case *stackitem.Map:
			t.DecRC()
			isReferenced = t.IsReferenced()
			m := t.Value().([]stackitem.MapElement)
			l = len(m)
			if isReferenced {
				for i := l - 1; i >= 0; i-- {
					v.estack.PushItem(m[i].Value)
					v.estack.pushItemCounted(m[i].Key, 1)
				}
			} else {
				for i := l - 1; i >= 0; i-- {
					v.estack.pushItemCounted(m[i].Value, 0)
					v.estack.pushItemCounted(m[i].Key, 0)
				}
			}
		default:
			panic("element is not an array/struct/map")
		}
		if arr != nil {
			l = len(arr)
			if isReferenced {
				for i := l - 1; i >= 0; i-- {
					v.estack.PushItem(arr[i])
				}
			} else {
				for i := l - 1; i >= 0; i-- {
					v.estack.pushItemCounted(arr[i], 0)
				}
			}
		}
		v.estack.PushItem(stackitem.NewBigInteger(big.NewInt(int64(l))))
		priceParams = &OpcodePriceParams{Length: l}

	case opcode.PICKITEM:
		r1 := v.refs
		key := v.estack.Pop()
		validateMapKey(key)

		obj := v.estack.Pop()
		var item stackitem.Item

		switch t := obj.value.(type) {
		// Struct and Array items have their underlying value as []Item.
		case *stackitem.Array, *stackitem.Struct:
			arr := t.Value().([]stackitem.Item)
			keyBig := key.BigInt()
			index, ok := toIndex(keyBig, len(arr))
			if !ok {
				msg := fmt.Sprintf("The value %s is out of range.", keyBig.String())
				r2 := v.refs
				refsDelta := v.throw(stackitem.NewByteArray([]byte(msg)))
				priceParams = &OpcodePriceParams{RefsDelta: int(r1-r2) + refsDelta}
				return
			}
			item = arr[index]
		case *stackitem.Map:
			i := t.Index(key.Item())
			if i < 0 {
				r2 := v.refs
				refsDelta := v.throw(stackitem.NewByteArray([]byte("Key not found in Map")))
				priceParams = &OpcodePriceParams{RefsDelta: int(r1-r2) + refsDelta}
				return
			}
			item = t.Value().([]stackitem.MapElement)[i].Value
		default:
			arr := obj.Bytes()
			keyBig := key.BigInt()
			index, ok := toIndex(keyBig, len(arr))
			if !ok {
				msg := fmt.Sprintf("The value %s is out of range.", keyBig.String())
				r2 := v.refs
				refsDelta := v.throw(stackitem.NewByteArray([]byte(msg)))
				priceParams = &OpcodePriceParams{RefsDelta: int(r1-r2) + refsDelta}
				return
			}
			item = stackitem.NewBigInteger(big.NewInt(int64(arr[index])))
		}
		r2 := v.refs
		v.estack.PushItem(item)
		priceParams = &OpcodePriceParams{RefsDelta: int(r1-r2) + int(v.refs-r2)}

	case opcode.SETITEM:
		item := v.estack.popNoRef().value
		cloned, nClonedItems := cloneIfStruct(item)
		r1, r2 := v.refs, v.refs
		if nClonedItems != 0 {
			v.refs.Remove(item)
			r2 = v.refs
			v.refs.Add(cloned)
		}
		r3 := v.refs
		key := v.estack.Pop()
		validateMapKey(key)

		obj := v.estack.Pop()

		switch t := obj.value.(type) {
		// Struct and Array items have their underlying value as []Item.
		case *stackitem.Array, *stackitem.Struct:
			arr := t.Value().([]stackitem.Item)
			keyBig := key.BigInt()
			index, ok := toIndex(keyBig, len(arr))
			if !ok {
				msg := fmt.Sprintf("The value %s is out of range.", keyBig.String())
				v.refs.Remove(cloned)
				r4 := v.refs
				refsDelta := v.throw(stackitem.NewByteArray([]byte(msg)))
				priceParams = &OpcodePriceParams{RefsDelta: int(r1-r2) + int(r3-r2) + int(r3-r4) + refsDelta, NClonedItems: nClonedItems}
				return
			}
			if t.(stackitem.Immutable).IsReadOnly() {
				panic(stackitem.ErrReadOnly)
			}
			if t.(interface{ IsReferenced() bool }).IsReferenced() {
				v.refs.Remove(arr[index])
			} else {
				v.refs.Remove(cloned)
			}
			arr[index] = cloned
		case *stackitem.Map:
			if t.IsReadOnly() {
				panic(stackitem.ErrReadOnly)
			}
			if t.IsReferenced() {
				if i := t.Index(key.value); i >= 0 {
					v.refs.Remove(t.Value().([]stackitem.MapElement)[i].Value)
				} else {
					v.refs.Add(key.value)
				}
			} else {
				v.refs.Remove(cloned)
			}

			t.Add(key.value, cloned)

		case *stackitem.Buffer:
			v.refs.Remove(cloned)
			keyBig := key.BigInt()
			index, ok := toIndex(keyBig, t.Len())
			if !ok {
				msg := fmt.Sprintf("The value %s is out of range.", keyBig.String())
				r4 := v.refs
				refsDelta := v.throw(stackitem.NewByteArray([]byte(msg)))
				priceParams = &OpcodePriceParams{RefsDelta: int(r1-r2) + int(r3-r2) + int(r3-r4) + refsDelta, NClonedItems: nClonedItems}
				return
			}
			bi, err := cloned.TryInteger()
			b := toInt(bi)
			if err != nil || b < math.MinInt8 || b > math.MaxUint8 {
				panic("invalid value")
			}
			t.Value().([]byte)[index] = byte(b)

		default:
			panic(fmt.Sprintf("SETITEM: invalid item type %s", t))
		}
		priceParams = &OpcodePriceParams{RefsDelta: int(r1-r2) + int(r3-r2) + int(r3-v.refs), NClonedItems: nClonedItems}

	case opcode.REVERSEITEMS:
		r := v.refs
		item := v.estack.Pop()
		var n int
		switch t := item.value.(type) {
		case *stackitem.Array, *stackitem.Struct:
			if t.(stackitem.Immutable).IsReadOnly() {
				panic(stackitem.ErrReadOnly)
			}
			arr := t.Value().([]stackitem.Item)
			n = len(arr)
			slices.Reverse(arr)
		case *stackitem.Buffer:
			b := t.Value().([]byte)
			n = len(b)
			slices.Reverse(b)
		default:
			panic(fmt.Sprintf("invalid item type %s", t))
		}
		priceParams = &OpcodePriceParams{Typ: item.value.Type(), RefsDelta: int(r - v.refs), Length: n}

	case opcode.REMOVE:
		r := v.refs
		key := v.estack.Pop()
		validateMapKey(key)

		elem := v.estack.Pop()
		var l int
		switch t := elem.value.(type) {
		case *stackitem.Array:
			a := t.Value().([]stackitem.Item)
			k := toInt(key.BigInt())
			if k < 0 || k >= len(a) {
				panic("REMOVE: invalid index")
			}
			if t.IsReferenced() {
				v.refs.Remove(a[k])
			}
			t.Remove(k)
			l = t.Len() - k
		case *stackitem.Struct:
			a := t.Value().([]stackitem.Item)
			k := toInt(key.BigInt())
			if k < 0 || k >= len(a) {
				panic("REMOVE: invalid index")
			}
			if t.IsReferenced() {
				v.refs.Remove(a[k])
			}
			t.Remove(k)
			l = t.Len() - k
		case *stackitem.Map:
			index := t.Index(key.Item())
			// No error on missing key.
			if index >= 0 {
				if t.IsReferenced() {
					elems := t.Value().([]stackitem.MapElement)
					v.refs.Remove(elems[index].Key)
					v.refs.Remove(elems[index].Value)
				}
				t.Drop(index)
				l = t.Len() - index
			}
		default:
			panic("REMOVE: invalid type")
		}
		priceParams = &OpcodePriceParams{Typ: elem.value.Type(), RefsDelta: int(r - v.refs), Length: l}

	case opcode.CLEARITEMS:
		r := v.refs
		elem := v.estack.Pop()
		switch t := elem.value.(type) {
		case *stackitem.Array:
			if t.IsReadOnly() {
				panic(stackitem.ErrReadOnly)
			}
			elems := t.Value().([]stackitem.Item)
			t.Clear()
			if t.IsReferenced() {
				for _, item := range elems {
					v.refs.Remove(item)
				}
			}
		case *stackitem.Struct:
			if t.IsReadOnly() {
				panic(stackitem.ErrReadOnly)
			}
			elems := t.Value().([]stackitem.Item)
			t.Clear()
			if t.IsReferenced() {
				for _, item := range elems {
					v.refs.Remove(item)
				}
			}
		case *stackitem.Map:
			if t.IsReadOnly() {
				panic(stackitem.ErrReadOnly)
			}
			elems := t.Value().([]stackitem.MapElement)
			t.Clear()
			if t.IsReferenced() {
				for i := range elems {
					v.refs.Remove(elems[i].Key)
					v.refs.Remove(elems[i].Value)
				}
			}
		default:
			panic("CLEARITEMS: invalid type")
		}
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.POPITEM:
		r1 := v.refs
		arr := v.estack.Pop().Item()
		elems := arr.Value().([]stackitem.Item)
		index := len(elems) - 1
		elem := elems[index]
		var isReferenced bool
		r2 := v.refs
		v.estack.PushItem(elem) // push item on stack firstly, to match the reference behaviour.
		switch item := arr.(type) {
		case *stackitem.Array:
			item.Remove(index)
			isReferenced = item.IsReferenced()
		case *stackitem.Struct:
			item.Remove(index)
			isReferenced = item.IsReferenced()
		}
		if isReferenced {
			v.refs.Remove(elem)
		}
		priceParams = &OpcodePriceParams{RefsDelta: int(r1-r2) + int(v.refs-r2)}

	case opcode.SIZE:
		r := v.refs
		elem := v.estack.Pop()
		var res int
		// Cause there is no native (byte) item type here, we need to check
		// the type of the item for array size operations.
		switch t := elem.Value().(type) {
		case []stackitem.Item:
			res = len(t)
		case []stackitem.MapElement:
			res = len(t)
		default:
			res = len(elem.Bytes())
		}
		v.estack.PushItem(stackitem.NewBigInteger(big.NewInt(int64(res))))
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.JMP, opcode.JMPL, opcode.JMPIF, opcode.JMPIFL, opcode.JMPIFNOT, opcode.JMPIFNOTL,
		opcode.JMPEQ, opcode.JMPEQL, opcode.JMPNE, opcode.JMPNEL,
		opcode.JMPGT, opcode.JMPGTL, opcode.JMPGE, opcode.JMPGEL,
		opcode.JMPLT, opcode.JMPLTL, opcode.JMPLE, opcode.JMPLEL:
		offset := getJumpOffset(ctx, parameter)
		cond := true
		switch op {
		case opcode.JMP, opcode.JMPL:
		case opcode.JMPIF, opcode.JMPIFL, opcode.JMPIFNOT, opcode.JMPIFNOTL:
			cond = v.estack.Pop().Bool() == (op == opcode.JMPIF || op == opcode.JMPIFL)
		default:
			b := v.estack.Pop().BigInt()
			a := v.estack.Pop().BigInt()
			cond = getJumpCondition(op, a, b)
		}

		if cond {
			ctx.Jump(offset)
		}

	case opcode.CALL, opcode.CALLL:
		// Note: jump offset must be calculated regarding the new context,
		// but it is cloned and thus has the same script and instruction pointer.
		v.call(ctx, getJumpOffset(ctx, parameter))

	case opcode.CALLA:
		ptr := v.estack.Pop().Item().(*stackitem.Pointer)
		if ptr.ScriptHash() != ctx.ScriptHash() {
			panic("invalid script in pointer")
		}

		v.call(ctx, ptr.Position())

	case opcode.CALLT:
		id := int32(binary.LittleEndian.Uint16(parameter))
		if err := v.LoadToken(id); err != nil {
			panic(err)
		}

	case opcode.SYSCALL:
		interopID := GetInteropID(parameter)
		if v.SyscallHandler == nil {
			panic("vm's SyscallHandler is not initialized")
		}
		err := v.SyscallHandler(v, interopID)
		if err != nil {
			iName, iErr := interopnames.FromID(interopID)
			if iErr == nil {
				panic(fmt.Sprintf("%s failed: %s", iName, err))
			}
			panic(fmt.Sprintf("%d failed: %s", interopID, err))
		}

	case opcode.RET:
		oldCtx := v.istack[len(v.istack)-1]
		v.istack = v.istack[:len(v.istack)-1]
		oldEstack := oldCtx.Estack()
		newEstack := v.estack
		if len(v.istack) != 0 {
			newEstack = v.Context().Estack()
		}

		if len(v.istack) != 0 && oldEstack != newEstack {
			if oldCtx.retCount >= 0 && oldEstack.Len() != oldCtx.retCount {
				panic(fmt.Errorf("invalid return values count: expected %d, got %d",
					oldCtx.retCount, oldEstack.Len()))
			}
			rvcount := oldEstack.Len()
			for i := rvcount; i > 0; i-- {
				// Do not modify the unloaded context's stack since v.unloadContext interacts with it (DynamicOnUnload tracks return values).
				// Ref. https://github.com/neo-project/neo-vm/blob/ed0eb66359fd1d76ddb5be91cc5a703ddc714a18/src/Neo.VM/JumpTable/JumpTable.Control.cs#L540.
				elem := oldEstack.Peek(i - 1)
				// However, these items are already added to VM's refs in the old context, so
				// there's no need to count them twice.
				newEstack.pushNoRef(elem)
			}
			v.estack = newEstack
		}
		if len(v.istack) == 0 {
			v.state = vmstate.Halt
		}
		v.unloadContext(oldCtx)

	case opcode.NEWMAP:
		v.estack.PushItem(stackitem.NewMap())

	case opcode.KEYS:
		if v.estack.Len() == 0 {
			panic("no argument")
		}
		r := v.refs
		item := v.estack.Pop()

		m, ok := item.value.(*stackitem.Map)
		if !ok {
			panic("not a Map")
		}

		arr := make([]stackitem.Item, 0, m.Len())
		for k := range m.Value().([]stackitem.MapElement) {
			arr = append(arr, m.Value().([]stackitem.MapElement)[k].Key)
		}
		var res = stackitem.NewArray(arr)
		res.IncRC()
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs), Length: m.Len()}
		v.estack.pushItemCounted(res, m.Len()+1)

	case opcode.VALUES:
		if v.estack.Len() == 0 {
			panic("no argument")
		}
		item := v.estack.popNoRef()

		var arr []stackitem.Item
		var nClonedItems, refsDelta int
		switch t := item.value.(type) {
		case *stackitem.Array:
			t.DecRC()
			arr, nClonedItems, refsDelta = v.cpValues(slices.Values(t.Value().([]stackitem.Item)), t.Len(), t.IsReferenced())
		case *stackitem.Struct:
			t.DecRC()
			arr, nClonedItems, refsDelta = v.cpValues(slices.Values(t.Value().([]stackitem.Item)), t.Len(), t.IsReferenced())
		case *stackitem.Map:
			t.DecRC()
			src := t.Value().([]stackitem.MapElement)
			isReferenced := t.IsReferenced()
			if !isReferenced {
				v.refs -= refCounter(t.Len())
			}
			arr, nClonedItems, refsDelta = v.cpValues(func(yield func(stackitem.Item) bool) {
				for i := range src {
					if !yield(src[i].Value) {
						return
					}
				}
			}, t.Len(), isReferenced)
		default:
			panic("not a Map, Array or Struct")
		}

		res := stackitem.NewArray(arr)
		res.IncRC()
		v.estack.pushItemCounted(res, 0)
		priceParams = &OpcodePriceParams{RefsDelta: refsDelta, Length: len(arr), NClonedItems: nClonedItems}

	case opcode.HASKEY:
		if v.estack.Len() < 2 {
			panic("not enough arguments")
		}
		r := v.refs
		key := v.estack.Pop()
		validateMapKey(key)

		c := v.estack.Pop()
		var res bool
		switch t := c.value.(type) {
		case *stackitem.Array, *stackitem.Struct:
			index := toInt(key.BigInt())
			if index < 0 || (v.isHardforkEnabled(config.HFGorgon) && index >= stackitem.MaxSize) {
				panic("negative or too large index")
			}
			res = index < len(c.Array())
		case *stackitem.Map:
			res = t.Has(key.Item())
		case *stackitem.Buffer, *stackitem.ByteArray:
			index := toInt(key.BigInt())
			if index < 0 || (v.isHardforkEnabled(config.HFGorgon) && index >= stackitem.MaxSize) {
				panic("negative or too large index")
			}
			res = index < len(t.Value().([]byte))
		default:
			panic("wrong collection type")
		}
		v.estack.PushItem(stackitem.Bool(res))
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.NOP:
		// unlucky ^^

	case opcode.THROW:
		item := v.estack.popNoRef().Item()
		refsDelta := v.throwCounted(item)
		priceParams = &OpcodePriceParams{RefsDelta: refsDelta}

	case opcode.ABORT:
		panic("ABORT")

	case opcode.ABORTMSG:
		msgItem := v.estack.Pop()
		var msg string
		if _, ok := msgItem.value.(stackitem.Null); !ok { // Null item overrides GetString(): https://github.com/neo-project/neo-vm/blob/ad70930210c534f65ffb3b7611d5addf36d313bb/src/Neo.VM/Types/Null.cs#L60
			msg = msgItem.String()
		}
		panic(fmt.Sprintf("%s is executed. Reason: %s", op, msg))

	case opcode.ASSERT:
		r := v.refs
		if !v.estack.Pop().Bool() {
			panic("ASSERT failed")
		}
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs)}

	case opcode.ASSERTMSG:
		r := v.refs
		msgItem := v.estack.Pop()
		var msg string
		if _, ok := msgItem.value.(stackitem.Null); !ok { // Null item overrides GetString(): https://github.com/neo-project/neo-vm/blob/ad70930210c534f65ffb3b7611d5addf36d313bb/src/Neo.VM/Types/Null.cs#L60
			msg = msgItem.String()
		}
		if !v.estack.Pop().Bool() {
			panic(fmt.Sprintf("%s is executed with false result. Reason: %s", op, msg))
		}
		priceParams = &OpcodePriceParams{RefsDelta: int(r - v.refs), Length: len(msg)}

	case opcode.TRY, opcode.TRYL:
		catchP, finallyP := scparser.GetTryParams(op, parameter)
		if ctx.tryStack.Len() >= MaxTryNestingDepth {
			panic("maximum TRY depth exceeded")
		}
		cOffset := getJumpOffset(ctx, catchP)
		fOffset := getJumpOffset(ctx, finallyP)
		if cOffset == ctx.IP() && fOffset == ctx.IP() {
			panic("invalid offset for TRY*")
		} else if cOffset == ctx.IP() {
			cOffset = -1
		} else if fOffset == ctx.IP() {
			fOffset = -1
		}
		eCtx := newExceptionHandlingContext(cOffset, fOffset)
		ctx.tryStack.PushItem(eCtx)

	case opcode.ENDTRY, opcode.ENDTRYL:
		eCtx := ctx.tryStack.Peek(0).Value().(*exceptionHandlingContext)
		if eCtx.State == eFinally {
			panic("invalid exception handling state during ENDTRY*")
		}
		eOffset := getJumpOffset(ctx, parameter)
		if eCtx.HasFinally() {
			eCtx.State = eFinally
			eCtx.EndOffset = eOffset
			eOffset = eCtx.FinallyOffset
		} else {
			ctx.tryStack.Pop()
		}
		ctx.Jump(eOffset)

	case opcode.ENDFINALLY:
		eCtx := ctx.tryStack.Pop().Value().(*exceptionHandlingContext)
		if eCtx.pendingException != nil {
			pending := eCtx.pendingException
			eCtx.pendingException = nil
			refsDelta := v.throwCounted(pending)
			priceParams = &OpcodePriceParams{RefsDelta: refsDelta}
			return
		}
		ctx.Jump(eCtx.EndOffset)

	default:
		panic(fmt.Sprintf("unknown opcode %s", op.String()))
	}
	return
}

func (v *VM) unloadContext(ctx *Context) {
	if ctx.local != nil {
		ctx.local.clearRefs(&v.refs)
	}
	if ctx.arguments != nil {
		ctx.arguments.clearRefs(&v.refs)
	}
	for ctx.tryStack.Len() > 0 {
		eCtx := ctx.tryStack.Pop().Value().(*exceptionHandlingContext)
		if eCtx.pendingException == nil {
			continue
		}
		if v.uncaughtException == nil {
			v.uncaughtException = eCtx.pendingException
		}
		if len(v.istack) > 0 && v.retainedException == nil {
			v.retainedException = eCtx.pendingException
		} else {
			v.refs.Remove(eCtx.pendingException)
		}
		eCtx.pendingException = nil
	}
	if len(v.istack) == 0 && v.retainedException != nil {
		v.refs.Remove(v.retainedException)
		v.retainedException = nil
	}
	currCtx := v.Context()
	if currCtx == nil || ctx.sc != currCtx.sc {
		if ctx.sc.static != nil {
			ctx.sc.static.clearRefs(&v.refs)
		}
		if ctx.sc.onUnload != nil {
			err := ctx.sc.onUnload(v, ctx, v.uncaughtException == nil)
			if err != nil {
				errMessage := fmt.Sprintf("context unload callback failed: %s", err)
				if v.uncaughtException != nil {
					errMessage = fmt.Sprintf("%s, uncaught exception: %s", errMessage, v.uncaughtException)
				}
				panic(errors.New(errMessage))
			}
		}
		if ctx.sc.onUnloaded != nil {
			if v.uncaughtException != nil {
				panic(v.uncaughtException)
			}
			ctx.sc.onUnloaded(v)
		}
	}
}

// getJumpCondition performs opcode specific comparison of a and b.
func getJumpCondition(op opcode.Opcode, a, b *big.Int) bool {
	cmp := a.Cmp(b)
	switch op {
	case opcode.JMPEQ, opcode.JMPEQL:
		return cmp == 0
	case opcode.JMPNE, opcode.JMPNEL:
		return cmp != 0
	case opcode.JMPGT, opcode.JMPGTL:
		return cmp > 0
	case opcode.JMPGE, opcode.JMPGEL:
		return cmp >= 0
	case opcode.JMPLT, opcode.JMPLTL:
		return cmp < 0
	case opcode.JMPLE, opcode.JMPLEL:
		return cmp <= 0
	default:
		panic(fmt.Sprintf("invalid JMP* opcode: %s", op))
	}
}

// throw throws a newly constructed primitive stackitem that is not yet counted
// in v.refs. It adds 1 to the returned refs delta, so it only accepts and counts
// primitive stackitems (not compound items like Array).
func (v *VM) throw(item stackitem.Item) int {
	v.refs.Add(item)
	return v.throwCounted(item) + 1
}

// throwCounted throws an exception item that already owns a counted reference in v.refs.
func (v *VM) throwCounted(item stackitem.Item) int {
	var refsDelta int
	if v.retainedException != nil {
		r := v.refs
		v.refs.Remove(v.retainedException)
		v.retainedException = nil
		refsDelta = int(r - v.refs)
	}
	v.uncaughtException = item
	return refsDelta + v.handleException()
}

// Call calls a method by offset using the new execution context.
func (v *VM) Call(offset int) {
	v.call(v.Context(), offset)
}

// call is an internal representation of Call, which does not
// affect the invocation counter and is only used by vm
// package.
func (v *VM) call(ctx *Context, offset int) {
	v.checkInvocationStackSize()
	newCtx := &Context{
		Context:  *scparser.NewContext(ctx.sc.prog, 0),
		sc:       ctx.sc,
		retCount: -1,
		tryStack: ctx.tryStack,
	}
	// New context -> new exception handlers.
	newCtx.tryStack.elems = ctx.tryStack.elems[len(ctx.tryStack.elems):]
	v.istack = append(v.istack, newCtx)
	newCtx.Jump(offset)
}

// getJumpOffset returns an instruction number in the current context
// to which JMP should be performed.
// parameter should have length either 1 or 4 and
// is interpreted as little-endian.
func getJumpOffset(ctx *Context, parameter []byte) int {
	offset, _, err := ctx.CalcJumpOffset(parameter)
	if err != nil {
		panic(err)
	}
	return offset
}

func (v *VM) handleException() int {
	r := v.refs
	for pop := 0; pop < len(v.istack); pop++ {
		ictx := v.istack[len(v.istack)-1-pop]
		for j := 0; j < ictx.tryStack.Len(); j++ {
			e := ictx.tryStack.Peek(j)
			ectx := e.Value().(*exceptionHandlingContext)
			if ectx.State == eFinally || (ectx.State == eCatch && !ectx.HasFinally()) {
				if ectx.pendingException != nil {
					v.refs.Remove(ectx.pendingException)
					ectx.pendingException = nil
				}
				ictx.tryStack.Pop()
				j = -1
				continue
			}
			for range pop {
				ctx := v.istack[len(v.istack)-1]
				v.istack = v.istack[:len(v.istack)-1]
				v.unloadContext(ctx)
			}
			refsDelta := r - v.refs
			v.estack = ictx.sc.estack
			if ectx.State == eTry && ectx.HasCatch() {
				ectx.State = eCatch
				v.estack.pushItemCounted(v.uncaughtException, 0)
				v.uncaughtException = nil
				ictx.Jump(ectx.CatchOffset)
			} else {
				ectx.State = eFinally
				ectx.pendingException = v.uncaughtException
				ictx.Jump(ectx.FinallyOffset)
			}
			return int(refsDelta)
		}
	}
	v.refs.Remove(v.uncaughtException)
	throwUnhandledException(v.uncaughtException)
	panic("bug: unreachable")
}

// throwUnhandledException gets an exception message from the provided stackitem and panics.
func throwUnhandledException(item stackitem.Item) {
	msg := "unhandled exception"
	switch item.Type() {
	case stackitem.ArrayT:
		if arr := item.Value().([]stackitem.Item); len(arr) > 0 {
			data, err := arr[0].TryBytes()
			if err == nil {
				msg = fmt.Sprintf("%s: %q", msg, string(data))
			}
		}
	default:
		data, err := item.TryBytes()
		if err == nil {
			msg = fmt.Sprintf("%s: %q", msg, string(data))
		}
	}
	panic(msg)
}

// ContractHasTryBlock checks if the currently executing contract has a TRY
// block in one of its contexts.
func (v *VM) ContractHasTryBlock() bool {
	var topctx *Context // Currently executing context.
	for i := range v.istack {
		ictx := v.istack[len(v.istack)-1-i] // It's a stack, going backwards like handleException().
		if topctx == nil {
			topctx = ictx
		}
		if ictx.sc != topctx.sc {
			return false // Different contract -> no one cares.
		}
		for j := range ictx.tryStack.Len() {
			eCtx := ictx.tryStack.Peek(j).Value().(*exceptionHandlingContext)
			if eCtx.State == eTry {
				return true
			}
		}
	}
	return false
}

// CheckMultisigPar checks if the sigs contains sufficient valid signatures.
func CheckMultisigPar(curve elliptic.Curve, h []byte, pkeys [][]byte, sigs [][]byte) bool {
	if len(sigs) == 1 {
		return slices.ContainsFunc(pkeys, func(keyb []byte) bool {
			pkey := bytesToPublicKey(keyb, curve)
			return pkey.Verify(sigs[0], h)
		})
	}

	k1, k2 := 0, len(pkeys)-1
	s1, s2 := 0, len(sigs)-1

	type task struct {
		pub    *keys.PublicKey
		signum int
	}

	type verify struct {
		ok     bool
		signum int
	}

	worker := func(ch <-chan task, result chan verify) {
		for {
			t, ok := <-ch
			if !ok {
				return
			}

			result <- verify{
				signum: t.signum,
				ok:     t.pub.Verify(sigs[t.signum], h),
			}
		}
	}

	const workerCount = 3
	tasks := make(chan task, 2)
	results := make(chan verify, len(sigs))
	for range workerCount {
		go worker(tasks, results)
	}

	tasks <- task{pub: bytesToPublicKey(pkeys[k1], curve), signum: s1}
	tasks <- task{pub: bytesToPublicKey(pkeys[k2], curve), signum: s2}

	sigok := true
	taskCount := 2

loop:
	for r := range results {
		goingForward := true

		taskCount--
		if r.signum == s2 {
			goingForward = false
		}
		if k1+1 == k2 {
			sigok = r.ok && s1+1 == s2
			if taskCount != 0 && sigok {
				continue
			}
			break loop
		} else if r.ok {
			if s1+1 == s2 {
				if taskCount != 0 && sigok {
					continue
				}
				break loop
			}
			if goingForward {
				s1++
			} else {
				s2--
			}
		}

		var nextSig, nextKey int
		if goingForward {
			k1++
			nextSig = s1
			nextKey = k1
		} else {
			k2--
			nextSig = s2
			nextKey = k2
		}
		taskCount++
		tasks <- task{pub: bytesToPublicKey(pkeys[nextKey], curve), signum: nextSig}
	}

	close(tasks)

	return sigok
}

func cloneIfStruct(item stackitem.Item) (stackitem.Item, int) {
	switch it := item.(type) {
	case *stackitem.Struct:
		ret, n, err := it.Clone()
		if err != nil {
			panic(err)
		}
		return ret, n
	default:
		return it, 0
	}
}

func makeArrayOfType(n int, typ stackitem.Type) []stackitem.Item {
	if !typ.IsValid() {
		panic(fmt.Sprintf("invalid stack item type: %d", typ))
	}
	items := make([]stackitem.Item, 0, n)
	var item stackitem.Item
	switch typ {
	case stackitem.BooleanT:
		item = stackitem.NewBool(false)
	case stackitem.IntegerT:
		item = stackitem.NewBigInteger(big.NewInt(0))
	case stackitem.ByteArrayT:
		item = stackitem.NewByteArray([]byte{})
	default:
		item = stackitem.Null{}
	}
	// Use one immutable item to initialize the entire array.
	for range n {
		items = append(items, item)
	}
	return items
}

func validateMapKey(key Element) {
	item := key.Item()
	if err := stackitem.IsValidMapKey(item); err != nil {
		panic(err)
	}
}

func (v *VM) checkInvocationStackSize() {
	if len(v.istack) >= v.maxInvocationStackSize {
		panic(fmt.Sprintf("invocation stack is too big: %d", len(v.istack)))
	}
}

// bytesToPublicKey is a helper deserializing keys using cache and panicking on
// error.
func bytesToPublicKey(b []byte, curve elliptic.Curve) *keys.PublicKey {
	pkey, err := keys.NewPublicKeyFromBytes(b, curve)
	if err != nil {
		panic(err.Error())
	}
	return pkey
}

// GetCallingScriptHash implements the ScriptHashGetter interface.
func (v *VM) GetCallingScriptHash() util.Uint160 {
	return v.Context().sc.callingScriptHash
}

// GetEntryScriptHash implements the ScriptHashGetter interface.
func (v *VM) GetEntryScriptHash() util.Uint160 {
	return v.getContextScriptHash(len(v.istack) - 1)
}

// GetCurrentScriptHash implements the ScriptHashGetter interface.
func (v *VM) GetCurrentScriptHash() util.Uint160 {
	return v.getContextScriptHash(0)
}

// cpValues copies items into a slice and returns this slice and number of cloned items.
func (v *VM) cpValues(src iter.Seq[stackitem.Item], n int, isReferenced bool) ([]stackitem.Item, int, int) {
	arr := make([]stackitem.Item, 0, n)
	nClonedItems := 0
	if isReferenced {
		r := v.refs
		for it := range src {
			cloned, n := cloneIfStruct(it)
			arr = append(arr, cloned)
			nClonedItems += n
			v.refs.Add(cloned)
		}
		return arr, nClonedItems, int(v.refs - r)
	}
	var refsDelta int
	for it := range src {
		cloned, n := cloneIfStruct(it)
		if n != 0 {
			r := v.refs
			v.refs.Remove(it)
			refsDelta += int(r - v.refs)
			v.refs.Add(cloned)
			nClonedItems += n
			refsDelta += n
		}
		arr = append(arr, cloned)
	}
	return arr, nClonedItems, refsDelta
}

// toInt converts an item to a 32-bit int.
func toInt(i *big.Int) int {
	if !i.IsInt64() {
		panic("not an int32")
	}
	n := i.Int64()
	if n < math.MinInt32 || n > math.MaxInt32 {
		panic("not an int32")
	}
	return int(n)
}

// toIndex converts key to an index into a collection of the given length and
// reports whether it is in range.
func toIndex(key *big.Int, length int) (int, bool) {
	if key.Sign() < 0 || key.Cmp(big.NewInt(int64(length))) >= 0 {
		return 0, false
	}
	return toInt(key), true
}
