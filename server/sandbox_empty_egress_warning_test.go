package server

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
)

// TestEmptyEgressScopeWarning covers the empty-allowlist warning of issue #830:
// a task can carry company scope rows yet still resolve to an empty sandbox
// egress allowlist (every connection denied, nothing in the UI saying why), and
// the engine must warn loudly when that happens. In the fork a chat-spawned
// task against a FULLY operator-approved company inherits egress, so the trap
// only remains for a company the operator has not fully approved - which is
// what Case 1 exercises.
func TestEmptyEgressScopeWarning(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("ARTEX_PG_DSN"))
	if dsn == "" {
		t.Skip("ARTEX_PG_DSN not set")
	}
	pg, err := db.Open(dsn)
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = pg.Close() })

	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	compID, _, _, _, _, err := pg.Companies().CreateCompanyWithScope(
		"EmptyEgressCo-"+suffix, "",
		[]db.ScopeInput{{Kind: "cidr", Value: "203.0.113.0/24"}},
		"test fixture",
		true,
	)
	if err != nil {
		t.Fatalf("CreateCompanyWithScope: %v", err)
	}

	warn := func(t *testing.T, taskID int64) string {
		t.Helper()
		info := taskSandboxRunInfo(pg, t.TempDir(), strconv.FormatInt(taskID, 10))
		return emptyEgressScopeWarning(pg, taskID, info)
	}

	// Case 1, the trap: a chat-spawned task against a company the operator has
	// NOT fully approved (one unapproved scope row). The fork does not inherit
	// it, the allowlist is empty, and the operator must hear about it.
	trapCompID, _, _, _, _, err := pg.Companies().CreateCompanyWithScope(
		"EmptyEgressTrapCo-"+suffix, "",
		[]db.ScopeInput{{Kind: "cidr", Value: "203.0.113.128/25"}},
		"test fixture",
		false,
	)
	if err != nil {
		t.Fatalf("CreateCompanyWithScope(trap): %v", err)
	}
	trap, err := pg.CreateTaskWithOptions("empty-egress-trap-"+suffix, "goal", db.TaskCreateOptions{
		CompanyIDs:          []int64{trapCompID},
		CompanyScopeByAgent: true,
	})
	if err != nil {
		t.Fatalf("CreateTaskWithOptions(trap): %v", err)
	}
	t.Cleanup(func() { _ = pg.DeleteTask(trap.ID) })
	trapInfo := taskSandboxRunInfo(pg, t.TempDir(), strconv.FormatInt(trap.ID, 10))
	if len(trapInfo.ScopeDomains)+len(trapInfo.ScopeCIDRs) != 0 {
		t.Fatalf("precondition: agent-stamped company must grant no egress, got domains=%v cidrs=%v",
			trapInfo.ScopeDomains, trapInfo.ScopeCIDRs)
	}
	if w := warn(t, trap.ID); w == "" {
		t.Fatal("task with scope rows and an empty allowlist must warn (issue #830): got no warning")
	} else if !strings.Contains(w, "approv") {
		t.Fatalf("warning must point the operator at approval, got %q", w)
	}

	// Case 2: the same company selected by the operator at creation. The
	// allowlist is non-empty, so there is nothing to warn about.
	okTask, err := pg.CreateTaskWithOptions("empty-egress-ok-"+suffix, "goal", db.TaskCreateOptions{
		CompanyIDs: []int64{compID},
	})
	if err != nil {
		t.Fatalf("CreateTaskWithOptions(ok): %v", err)
	}
	t.Cleanup(func() { _ = pg.DeleteTask(okTask.ID) })
	if w := warn(t, okTask.ID); w != "" {
		t.Fatalf("operator-approved scope must not warn, got %q", w)
	}

	// Case 3: a scopeless task. The allowlist is empty by design; no rows, no
	// warning.
	bare, err := pg.CreateTaskWithOptions("empty-egress-bare-"+suffix, "goal", db.TaskCreateOptions{})
	if err != nil {
		t.Fatalf("CreateTaskWithOptions(bare): %v", err)
	}
	t.Cleanup(func() { _ = pg.DeleteTask(bare.ID) })
	if w := warn(t, bare.ID); w != "" {
		t.Fatalf("scopeless task must not warn, got %q", w)
	}
}
