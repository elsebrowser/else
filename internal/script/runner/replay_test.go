package runner

import (
	"testing"
	"time"
)

func TestReplayTime(t *testing.T) {
	ctx := t.Context()
	extended := WithReplayExtraTime(ctx, 10*time.Second)
	base, modules := workerAllowances(ctx)
	longer, extraModules := workerAllowances(extended)
	if base != StartupAllowance || base+modules != 30*time.Second || longer != base+10*time.Second || extraModules != modules {
		t.Fatalf("unexpected allowances %v %v %v %v", base, modules, longer, extraModules)
	}
}
