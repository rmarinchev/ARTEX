package db

import "testing"

// TestCompanyEgressAllowFeedsTaskGrants checks the company egress-only allowlist:
// operator-entered hosts are normalized and deduped, are NOT company_scope
// (assets/targets), and DO appear in TaskEgressGrants for a task linked to the
// company - so the target gate treats them as already granted, while the empty
// task_scope_egress snapshot proves they are not frozen company assets.
func TestCompanyEgressAllowFeedsTaskGrants(t *testing.T) {
	dsn := scratchDSN(t, "company_egress_allow")
	d, err := Open(dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()

	var companyID int64
	if err := d.QueryRow(`INSERT INTO companies(name, nkey) VALUES ($1, lower($1)) RETURNING id`, "EgressAllow Co").Scan(&companyID); err != nil {
		t.Fatalf("insert company: %v", err)
	}

	// Mixed input: domain with wildcard + mixed case, a bare IP, a CIDR, a
	// duplicate (skipped), and two invalid entries (reported, not inserted).
	added, skipped, errs, err := d.AddCompanyEgressAllow(companyID, []CompanyEgressAllowInput{
		{Kind: "domain", Value: "*.URLScan.io"},
		{Kind: "domain", Value: "crt.sh"},
		{Kind: "cidr", Value: "185.31.122.211"},
		{Kind: "cidr", Value: "203.0.113.0/24"},
		{Kind: "domain", Value: "urlscan.io"}, // duplicate of the normalized first
		{Kind: "domain", Value: "no-dot"},      // invalid
		{Kind: "cidr", Value: "not-an-ip"},     // invalid
	}, "passive OSINT")
	if err != nil {
		t.Fatalf("AddCompanyEgressAllow: %v", err)
	}
	if added != 4 || skipped != 1 || len(errs) != 2 {
		t.Fatalf("add result added=%d skipped=%d errs=%v, want 4/1/2", added, skipped, errs)
	}

	rows, err := d.CompanyEgressAllowRows(companyID)
	if err != nil {
		t.Fatalf("CompanyEgressAllowRows: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("list has %d rows, want 4: %+v", len(rows), rows)
	}

	// Not company_scope: the allowlist must not create asset/target rows.
	var scopeCount int
	if err := d.QueryRow(`SELECT count(*) FROM company_scope WHERE company_id=$1`, companyID).Scan(&scopeCount); err != nil {
		t.Fatalf("count company_scope: %v", err)
	}
	if scopeCount != 0 {
		t.Fatalf("company_scope has %d rows, want 0 (egress allowlist must not be a target)", scopeCount)
	}

	task, err := d.CreateTaskWithOptions("egress_allow_task", "goal", TaskCreateOptions{CompanyIDs: []int64{companyID}})
	if err != nil {
		t.Fatalf("CreateTaskWithOptions: %v", err)
	}

	grants, err := d.TaskEgressGrants(task.ID)
	if err != nil {
		t.Fatalf("TaskEgressGrants: %v", err)
	}
	want := map[string]bool{
		"domain|urlscan.io":    false,
		"domain|crt.sh":        false,
		"cidr|185.31.122.211":  false,
		"cidr|203.0.113.0/24":  false,
	}
	for _, g := range grants {
		if _, ok := want[g.Kind+"|"+g.Value]; ok {
			want[g.Kind+"|"+g.Value] = true
		}
	}
	for k, seen := range want {
		if !seen {
			t.Errorf("TaskEgressGrants missing egress-allow entry %q; got %+v", k, grants)
		}
	}

	// The allowlist is live, not frozen: nothing is copied into task_scope_egress.
	var frozen int
	if err := d.QueryRow(`SELECT count(*) FROM task_scope_egress WHERE task_id=$1`, task.ID).Scan(&frozen); err != nil {
		t.Fatalf("count task_scope_egress: %v", err)
	}
	if frozen != 0 {
		t.Errorf("task_scope_egress has %d rows, want 0 (egress-allow is read live, never frozen)", frozen)
	}

	// Delete removes exactly one entry.
	ok, err := d.DeleteCompanyEgressAllow(companyID, rows[0].ID)
	if err != nil || !ok {
		t.Fatalf("DeleteCompanyEgressAllow ok=%v err=%v", ok, err)
	}
	after, err := d.CompanyEgressAllowRows(companyID)
	if err != nil || len(after) != 3 {
		t.Fatalf("after delete: %d rows (%v), want 3", len(after), err)
	}
}
