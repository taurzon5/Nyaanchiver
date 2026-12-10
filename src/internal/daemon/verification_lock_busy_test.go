package daemon

import "testing"

// Auto-update waits while anything holds the check lock, not only a check (decisions/282), and the
// probe itself takes nothing away: the lock is free again after it.
func TestCheckLockBusy_SeesEveryHolderAndLeavesTheLockFree(t *testing.T) {
	if CheckLockBusy() {
		t.Fatal("a free lock read as busy")
	}
	if !verificationMu.TryLock() {
		t.Fatal("the probe kept the lock")
	}
	if !CheckLockBusy() {
		t.Error("a held lock (a queued search, a download action) read as free")
	}
	verificationMu.Unlock()
	if CheckLockBusy() {
		t.Error("the lock read as busy once let go")
	}
}
