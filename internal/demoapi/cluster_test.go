package demoapi

import (
	"os"
	"testing"
)

// The failure-demo buttons send real signals. They must only ever reach a
// process that is actually bin/dispatch — never this test, never init.
func TestOnlyDispatchProcessesCanBeSignalled(t *testing.T) {
	for _, pid := range []int{0, 1, os.Getpid(), os.Getppid()} {
		if isDispatchProcess(pid) {
			t.Errorf("pid %d treated as a dispatch instance", pid)
		}
		if got := processStatus(pid); got != "down" {
			t.Errorf("processStatus(%d) = %q, want down (not a dispatch process)", pid, got)
		}
	}
}
