package native

import (
	"errors"
	"fmt"

	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core/interop"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/callflag"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/trigger"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
)

// Call calls the specified native contract method.
func Call(ic *interop.Context) error {
	version := ic.VM.Estack().Pop().BigInt().Int64()
	if version != 0 {
		return fmt.Errorf("native contract of version %d is not active", version)
	}
	var (
		c    interop.Contract
		curr = ic.VM.GetCurrentScriptHash()
	)
	for _, ctr := range ic.Natives {
		if ctr.Metadata().Hash == curr {
			c = ctr
			break
		}
	}
	if c == nil {
		return fmt.Errorf("native contract %s (version %d) not found", curr.StringLE(), version)
	}
	var (
		genericMeta = c.Metadata()
		activeIn    = c.ActiveIn()
	)
	if activeIn != nil {
		if !ic.IsHardforkEnabled(*activeIn) {
			return fmt.Errorf("native contract %s is active since hardfork %s", genericMeta.Name, activeIn.String())
		}
	}
	var current config.Hardfork
	for _, hf := range config.Hardforks {
		if !ic.IsHardforkEnabled(hf) {
			break
		}
		current = hf
	}
	meta := genericMeta.HFSpecificContractMD(&current)
	m, ok := meta.GetMethodByOffset(ic.VM.Context().IP())
	if !ok {
		return fmt.Errorf("method not found")
	}
	reqFlags := m.RequiredFlags
	if !ic.IsHardforkEnabled(config.HFAspidochelone) && meta.ID == ic.Chain.NativeManagementID() &&
		(m.MD.Name == "deploy" || m.MD.Name == "update") {
		reqFlags &= callflag.States | callflag.AllowNotify
	}
	if !ic.VM.Context().GetCallFlags().Has(reqFlags) {
		return fmt.Errorf("missing call flags for native %d `%s` operation call: %05b vs %05b",
			version, m.MD.Name, ic.VM.Context().GetCallFlags(), reqFlags)
	}
	// Filter out whitelisted contracts since the fee was already charged by the System.Contract.Call handler.
	if !ic.IsHardforkEnabled(config.HFFaun) ||
		ic.PolicyChecker == nil || ic.PolicyChecker.WhitelistedFee(ic.DAO, curr, m.MD.Offset) == -1 {
		invokeFee := m.CPUFee*ic.BaseExecFee() + m.StorageFee*ic.BaseStorageFee()
		if err := ic.VM.AddFemtoGas(invokeFee); err != nil {
			return fmt.Errorf("%w executing %s/%s/%d", err, curr.StringLE(), m.MD.Name, len(m.MD.Parameters))
		}
	}
	if m.CommitteeOnly {
		var neo INEO
		for _, ctr := range ic.Natives {
			if n, ok := ctr.(INEO); ok {
				neo = n
				break
			}
		}
		if neo == nil {
			panic("program bug: interop context misses native NeoToken contract")
		}
		if !neo.CheckCommittee(ic) {
			return errors.New("invalid committee signature")
		}
	}
	ctx := ic.VM.Context()
	args := make([]stackitem.Item, len(m.MD.Parameters))
	for i := range args {
		args[i] = ic.VM.Estack().Peek(i).Item()
	}
	popArgsPushRes := func(result stackitem.Item) {
		for range m.MD.Parameters {
			ctx.Estack().Pop()
		}
		if m.MD.ReturnType != smartcontract.VoidType {
			ctx.Estack().PushItem(result)
		}
	}
	if m.DeferrableFunc != nil {
		m.DeferrableFunc(ic, args, popArgsPushRes)
	} else {
		result := m.Func(ic, args)
		popArgsPushRes(result)
	}
	return nil
}

// OnPersist calls OnPersist methods for all native contracts.
func OnPersist(ic *interop.Context) error {
	if ic.Trigger != trigger.OnPersist {
		return errors.New("onPersist must be triggered by system")
	}
	for _, c := range ic.Natives {
		activeIn := c.ActiveIn()
		if activeIn != nil && !ic.IsHardforkEnabled(*activeIn) {
			continue
		}
		err := c.OnPersist(ic)
		if err != nil {
			return err
		}
	}
	return nil
}

// PostPersist calls PostPersist methods for all native contracts.
func PostPersist(ic *interop.Context) error {
	if ic.Trigger != trigger.PostPersist {
		return errors.New("postPersist must be triggered by system")
	}
	for _, c := range ic.Natives {
		activeIn := c.ActiveIn()
		if activeIn != nil && !ic.IsHardforkEnabled(*activeIn) {
			continue
		}
		err := c.PostPersist(ic)
		if err != nil {
			return err
		}
	}
	return nil
}
