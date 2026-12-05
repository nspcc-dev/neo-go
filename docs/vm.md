# NEO-GO-VM

A cross platform virtual machine implementation for `NEF` compatible programs. 

# Installation

VM is provided as a part of neo-go binary, so usual neo-go build instructions
are applicable.

# Running the VM

Start the virtual machine:

```
$ ./bin/neo-go vm

    _   ____________        __________      _    ____  ___
   / | / / ____/ __ \      / ____/ __ \    | |  / /  |/  /
  /  |/ / __/ / / / /_____/ / __/ / / /____| | / / /|_/ /
 / /|  / /___/ /_/ /_____/ /_/ / /_/ /_____/ |/ / /  / /
/_/ |_/_____/\____/      \____/\____/      |___/_/  /_/


NEO-GO-VM >
```

## Chain state backend

VM CLI always executes scripts on top of a blockchain state, so contracts can
use storage, call other contracts, emit events and so on. The state source is
chosen by `neo-go vm` options:

```
$ ./bin/neo-go vm --help
NAME:
   neo-go vm - Start the virtual machine

USAGE:
   neo-go vm [command options]

OPTIONS:
   --config-path value    Path to directory with per-network configuration files (may be overridden by --config-file option for the configuration file)
   --config-file value    Path to the node configuration file (overrides --config-path option)
   --relative-path value  Prefix to all relative paths in the node configuration file
   --privnet, -p          Use private network configuration (if --config-file option is not specified) (default: false)
   --mainnet, -m          Use mainnet network configuration (if --config-file option is not specified) (default: false)
   --testnet, -t          Use testnet network configuration (if --config-file option is not specified) (default: false)
   --help, -h             show help
```

 * Without any options VM CLI uses a fresh in-memory chain created from the
   privnet configuration. It contains only the genesis block, so native
   contracts are deployed there, but nothing else is.
 * With any of the options above VM CLI reads the node configuration for the
   selected network (or the given configuration file) and opens the database
   specified in its `ApplicationConfiguration.DBConfiguration` section in
   read-only mode. This way you can run scripts against the real state of the
   chain synchronized by your node, e.g. `./bin/neo-go vm -m` uses the mainnet
   database at the path from `config/protocol.mainnet.yml`. If the database
   can't be opened, an error is printed and a clean in-memory storage is used
   instead.

Nothing is ever persisted by VM CLI: all storage changes made by the executed
scripts are discarded on `reset`, on the next script load and on exit.

Use `env` command to check which chain VM CLI works with:

```
NEO-GO-VM > env
Chain height: 0
VM height (may differ from chain height in case of historic call): 0
Network magic: 56753
DB type: inmemory
```

`env -v` additionally prints the whole node configuration.

All `load*` commands and `reset` command accept `--historic <height>` flag.
It makes the script run on top of the storage state of block `<height>` (for
MPT-enabled databases with `KeepOnlyLatestState` setting disabled, see
[node configuration](node-configuration.md)), as if it was executed in the
block `<height>+1`. `--gas` flag sets GAS limit for the execution.

# Usage

```
NEO-GO-VM > help
NAME:
   VM CLI - Official VM CLI for NeoGo

USAGE:
   VM CLI [global options] command [command options]

COMMANDS:
   exit          Exit the VM prompt
   ip            Show current instruction
   break         Place a breakpoint
   delete        Remove a breakpoint
   ib            List breakpoints
   jump          Jump to the specified instruction (absolute IP value)
   estack        Show evaluation stack contents
   istack        Show invocation stack contents
   sslot         Show static slot contents
   lslot         Show local slot contents
   aslot         Show arguments slot contents
   loadnef       Load a NEF (possibly with a contract hash) into the VM optionally using provided scoped signers in the context
   loadbase64    Load a base64-encoded script string into the VM optionally attaching to it provided signers with scopes
   loadhex       Load a hex-encoded script string into the VM optionally attaching to it provided signers with scopes
   loadgo        Compile and load a Go file with the manifest into the VM optionally attaching to it provided signers with scopes and setting provided hash
   loadtx        Load transaction into the VM from chain or from parameter context file
   loaddeployed  Load deployed contract into the VM from chain optionally attaching to it provided signers with scopes
   reset         Unload compiled script from the VM and reset context to proper (possibly, historic) state
   parse         Parse provided argument and convert it into other possible formats
   run           Execute the current loaded script
   cont          Continue execution of the current loaded script
   step          Step (n) instruction in the program
   stepinto      Stepinto instruction to take in the debugger
   stepout       Stepout instruction to take in the debugger
   stepover      Stepover instruction to take in the debugger
   ops           Dump opcodes of the current loaded program
   events        Dump events emitted by the current loaded program
   env           Dump state of the chain that is used for VM CLI invocations (use -v for verbose node configuration)
   storage       Dump storage of the contract with the specified hash, address or ID as is at the current stage of script invocation
   changes       Dump storage changes as is at the current stage of loaded script invocation
   help, h       Shows a list of commands or help for one command

GLOBAL OPTIONS:
   --help, -h  show help
```

You can get help for each command and its parameters adding `help` as a
parameter to the command:

```
NEO-GO-VM > step help
NAME:
   VM CLI step - Step (n) instruction in the program

USAGE:
   step [<n>]

DESCRIPTION:
   <n> is optional parameter to specify number of instructions to run.

   Example:
   > step 10

OPTIONS:
   --help, -h  show help
```

## Loading in your script

To load a script in NEF format into the VM (the manifest is taken from the
`contract.manifest.json` file next to it unless specified explicitly as the
second argument):

```
NEO-GO-VM > loadnef ../contract.nef
READY: loaded 36 instructions
```

Run the script:

```
NEO-GO-VM 0 > run
[
    {
        "type": "Integer",
        "value": "1"
    }
]
```

You can also directly compile and load `.go` files:

```
NEO-GO-VM > loadgo ../contract.go
READY: loaded 36 instructions
```

Scripts loaded with `loadnef` and `loadgo` are not deployed to the chain, so
they can't use their own storage. Deploy the contract and use `loaddeployed`
for that (see [Working with deployed contracts](#working-with-deployed-contracts)).

To make it even more complete, you can directly load hex or base64 strings into the VM:

```
NEO-GO-VM > loadhex 0c0c48656c6c6f20776f726c6421
READY: loaded 14 instructions
NEO-GO-VM 0 > run
[
    {
        "type": "ByteString",
        "value": "SGVsbG8gd29ybGQh"
    }
]

```

`loadtx` loads a transaction script either from the chain (by the transaction
hash) or from a parameter context file. The transaction is then used as the
script container, its signers are used for witness checks and its system fee
is used as GAS limit unless `--gas` is given.

## Running programs with arguments
You can invoke smart contracts with arguments. Take the following ***roll the dice*** smart contract as an example. 

```
package rollthedice

import "github.com/nspcc-dev/neo-go/pkg/interop/runtime"

func RollDice(number int) {
    if number == 0 {
        runtime.Log("you rolled 0, better luck next time!")
    }
    if number == 1 {
        runtime.Log("you rolled 1, still better then 0!")
    }
    if number == 2 {
        runtime.Log("you rolled 2, coming closer..") 
    }
    if number == 3 {
        runtime.Log("Sweet you rolled 3. This dice has only 3 sides o_O")
    }
}
```

To invoke this contract we need to specify both the method and the arguments.

The first parameter (called method or operation) is always of type
string. Notice that arguments can have different types. They can be inferred
automatically (please refer to the `run` command help), but if you need to
pass a parameter of a specific type you can specify it in `run`'s arguments:

```
NEO-GO-VM > loadgo rollthedice.go
READY: loaded 197 instructions
NEO-GO-VM 0 > run rollDice int:1
INFO	runtime log	{"tx": "bc0f1495294ed93f12e916b3f542a43e84fa2b23de83092440668e32c3b849d1", "script": "bb519dd623cb06d2fb722cbfc7b3d73e0187d935", "msg": "you rolled 1, still better then 0!"}
[]
```

> The method is always of type string, hence we don't need to specify the type.

To add more than 1 argument:

```
NEO-GO-VM > run someMethod int:1 int:2 string:foo string:bar
```

Supported types are the same as for `contract testinvokefunction` command:
`signature`, `bool`, `int`, `hash160`, `hash256`, `bytes`, `filebytes`,
`key`, `string`, arrays (`[ ... ]`) and `nil`. Check `run help` for the full
description.

## Working with deployed contracts

`loaddeployed` loads a contract deployed on the chain by its hash, address or
ID. Signers for `System.Runtime.CheckWitness` can be specified after `--`. For
example, native NEO is available even in the in-memory chain and its tokens
belong to the privnet committee there, so we can transfer some of them:

```
NEO-GO-VM > loaddeployed 0xef4073a0f2b305a38ec4050e4d3d28bc40ea63f5 -- NVTiAjNgagDkTr5HTzDmQP9kPwPHN5BgVq
READY: loaded 147 instructions
NEO-GO-VM 0 > run transfer NVTiAjNgagDkTr5HTzDmQP9kPwPHN5BgVq NNQk4QXsxvsrr3GSozoWBUxEmfag7B6hz5 10 nil
[
    {
        "type": "Boolean",
        "value": true
    }
]
Events:
[
	{
		"contract": "0xef4073a0f2b305a38ec4050e4d3d28bc40ea63f5",
		"eventname": "Transfer",
		"state": {
			"type": "Array",
			"value": [
				{
					"type": "ByteString",
					"value": "aLnoHowObJB5tLnRBeh4p20/Ij8="
				},
				{
					"type": "ByteString",
					"value": "G2FbWT9BZVK7wJ9JAC8fRyLd3Iw="
				},
				{
					"type": "Integer",
					"value": "10"
				}
			]
		}
	},
	...
]
```

Events are printed after the execution ends, `events` command shows them at any
moment. Storage changes made by the script can be inspected with `changes`:

```
NEO-GO-VM > changes 0xef4073a0f2b305a38ec4050e4d3d28bc40ea63f5
Contract ID: -5
State: Changed
Key: 1468b9e81e8c0e6c9079b4b9d105e878a76d3f223f
Value: 41042104f6e0f505210101002100

Contract ID: -5
State: Added
Key: 141b615b593f416552bbc09f49002f1f4722dddc8c
Value: 410421010a210101002100
```

`storage` dumps contract storage (optionally filtered by a hex-encoded key
prefix) as is at the current stage of the invocation, it also works when no
script is loaded:

```
NEO-GO-VM > storage 0xef4073a0f2b305a38ec4050e4d3d28bc40ea63f5 14
68b9e81e8c0e6c9079b4b9d105e878a76d3f223f: 4104210400e1f5052100002100
```

Use `reset` to unload the script and discard all changes made by it.

## Debugging
The `neo-go-vm` provides a debugger to inspect your program in-depth.

### Breakpoints

`ops` shows the program with instruction offsets, these offsets are used for
breakpoints. To place a breakpoint and list breakpoints:

```
NEO-GO-VM > loadgo rollthedice.go
READY: loaded 197 instructions
NEO-GO-VM 0 > break 95
breakpoint added at instruction 95
NEO-GO-VM 0 > ib
95
```

The execution stops at the breakpoint, `cont` continues it:

```
NEO-GO-VM 0 > run rollDice int:2
at breakpoint 95 (LDARG0)
NEO-GO-VM 95 >
```

`delete <ip>` removes a breakpoint and `jump <ip>` moves the instruction
pointer to the given offset.

### Stepping through the program

```
NEO-GO-VM 95 > step 2
at breakpoint 97 (JMPNE)
NEO-GO-VM 97 > ip
instruction pointer at 97 (JMPNE)
```

`stepinto`, `stepover` and `stepout` commands step into, over and out of
function calls.

## Inspecting stack

Inspecting the evaluation stack:

```
NEO-GO-VM 97 > estack
[
    {
        "type": "Integer",
        "value": "2"
    },
    {
        "type": "Integer",
        "value": "2"
    }
]
NEO-GO-VM 97 > cont
INFO	runtime log	{"tx": "bc0f1495294ed93f12e916b3f542a43e84fa2b23de83092440668e32c3b849d1", "script": "bb519dd623cb06d2fb722cbfc7b3d73e0187d935", "msg": "you rolled 2, coming closer.."}
[]
```

There is one more stack that you can inspect.
- `istack` invocation stack

There are slots that you can inspect.
- `aslot` dumps arguments slot contents.
- `lslot` dumps local slot contents.
- `sslot` dumps static slot contents.

