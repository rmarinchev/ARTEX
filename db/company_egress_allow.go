package db

import (
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// CompanyEgressAllowRow is one operator-entered egress-only allowlist entry.
type CompanyEgressAllowRow struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"` // domain|cidr
	Value     string    `json:"value"`
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// CompanyEgressAllowInput is one entry submitted by the operator API.
type CompanyEgressAllowInput struct {
	Kind  string `json:"kind"` // domain|cidr
	Value string `json:"value"`
}

const maxEgressAllowValueLen = 253 // RFC 1035 max domain length; CIDRs are shorter

// normalizeEgressAllow validates and canonicalizes one entry. It returns the
// normalized (kind, value) or an error describing why the entry is rejected.
// Domains are lowercased with a leading wildcard/dot stripped; cidr accepts a
// bare IP (stored as the host, which the egress policy reads as a /32 or /128)
// or a CIDR.
func normalizeEgressAllow(kind, value string) (string, string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	value = strings.TrimSpace(value)
	if value == "" {
		return "", "", fmt.Errorf("empty value")
	}
	if len(value) > maxEgressAllowValueLen {
		return "", "", fmt.Errorf("value too long")
	}
	switch kind {
	case "domain":
		v := strings.ToLower(value)
		v = strings.TrimPrefix(v, "*.")
		v = strings.TrimPrefix(v, ".")
		if v == "" || strings.ContainsAny(v, " /\\:") || !strings.Contains(v, ".") {
			return "", "", fmt.Errorf("invalid domain %q", value)
		}
		return "domain", v, nil
	case "cidr", "ip":
		if addr, err := netip.ParseAddr(value); err == nil {
			return "cidr", addr.String(), nil
		}
		if pfx, err := netip.ParsePrefix(value); err == nil {
			return "cidr", pfx.String(), nil
		}
		return "", "", fmt.Errorf("invalid ip/cidr %q", value)
	default:
		return "", "", fmt.Errorf("invalid kind %q (want domain or cidr)", kind)
	}
}

// CompanyEgressAllowRows lists one company's egress-only allowlist for the
// operator UI (includes the row id so a single entry can be deleted).
func (d *DB) CompanyEgressAllowRows(companyID int64) ([]CompanyEgressAllowRow, error) {
	rows, err := d.Query(`
SELECT id, kind, value, COALESCE(reason,''), created_at
FROM company_egress_allow WHERE company_id=$1
ORDER BY kind, value`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CompanyEgressAllowRow{}
	for rows.Next() {
		var r CompanyEgressAllowRow
		if err := rows.Scan(&r.ID, &r.Kind, &r.Value, &r.Reason, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CompanyEgressAllow returns one company's egress-only allowlist as normalized
// egress entries, for the sandbox allowlist and the target-gate grant set. A
// company with no entries grants nothing.
func (d *DB) CompanyEgressAllow(companyID int64) ([]ScopeEgress, error) {
	if companyID <= 0 {
		return nil, nil
	}
	rows, err := d.Query(`SELECT kind, value FROM company_egress_allow WHERE company_id=$1`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScopeEgress
	for rows.Next() {
		var e ScopeEgress
		if err := rows.Scan(&e.Kind, &e.Value); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddCompanyEgressAllow inserts entries (skipping duplicates). It returns the
// number added and skipped, per-entry validation errors, and a fatal error.
func (d *DB) AddCompanyEgressAllow(companyID int64, entries []CompanyEgressAllowInput, reason string) (added, skipped int, errs []string, err error) {
	if companyID <= 0 {
		return 0, 0, nil, fmt.Errorf("invalid company id")
	}
	reason = strings.TrimSpace(reason)
	var rp any
	if reason != "" {
		rp = reason
	}
	for _, e := range entries {
		kind, value, verr := normalizeEgressAllow(e.Kind, e.Value)
		if verr != nil {
			errs = append(errs, verr.Error())
			continue
		}
		res, ierr := d.Exec(`
INSERT INTO company_egress_allow(company_id, kind, value, reason) VALUES ($1,$2,$3,$4)
ON CONFLICT (company_id, kind, value) DO NOTHING`, companyID, kind, value, rp)
		if ierr != nil {
			return added, skipped, errs, ierr
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		} else {
			skipped++
		}
	}
	return added, skipped, errs, nil
}

// DeleteCompanyEgressAllow removes one entry. It reports whether a row matched.
func (d *DB) DeleteCompanyEgressAllow(companyID, id int64) (bool, error) {
	res, err := d.Exec(`DELETE FROM company_egress_allow WHERE id=$1 AND company_id=$2`, id, companyID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
