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
	bc := feebench.NewChain(t)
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
	return bc, ic, md.HFSpecificContractMD(new(config.HFLatestKnown))
}
