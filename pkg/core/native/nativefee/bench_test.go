package nativefee

import (
	"testing"

	"github.com/nspcc-dev/neo-go/internal/feebench"
	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/stretchr/testify/require"
)

func newNativeContext(t testing.TB, name string) (*core.Blockchain, *interop.Context, *interop.HFSpecificContractMD) {
	return newNativeContextForChain(t, feebench.NewChain(t), name)
}

func newNativeContextForChain(t testing.TB, bc *core.Blockchain, name string) (*core.Blockchain, *interop.Context, *interop.HFSpecificContractMD) {
	ic := feebench.NewContext(t, bc, nil)
	var md *interop.ContractMD
	for _, c := range ic.Natives {
		if c.Metadata().Name == name {
			md = c.Metadata()
			break
		}
	}
	require.NotNil(t, md, "native contract %s not found", name)
	ic.VM.SetGasLimit(-1)
	var current config.Hardfork
	for _, hf := range config.Hardforks {
		if !ic.IsHardforkEnabled(hf) {
			break
		}
		current = hf
	}
	return bc, ic, md.HFSpecificContractMD(&current)
}
