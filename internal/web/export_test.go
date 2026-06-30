package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"petition/internal/testhelper"
)

func TestCSVExport_requiresAuth(t *testing.T) {
	app := testhelper.NewApp(t)
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/signatures/export.csv", nil)
	app.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("GET /admin/signatures/export.csv: status = %d, want 303", rr.Code)
	}
}

func TestCSVExport_scopeAndAudit(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Alice: confirmed + email verification (in scope)
	signAndConfirm(t, app, "Alice Smith", "alice@example.com")
	// Bob: pending only (out of scope — not confirmed)
	signPending(t, app, "Bob Jones", "bob@example.com")

	rr := adminGetPage(t, app, "/admin/signatures/export.csv", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}

	ct := rr.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/csv") {
		t.Errorf("Content-Type = %q, want text/csv", ct)
	}
	if cd := rr.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Errorf("Content-Disposition = %q, want attachment", cd)
	}

	body := rr.Body.String()

	// Header row
	if !strings.Contains(body, "id,name,email") {
		t.Errorf("CSV missing header row\ngot: %s", body)
	}
	// Alice (confirmed, email) is present and her email is included
	if !strings.Contains(body, "alice@example.com") {
		t.Errorf("CSV should contain alice's email\ngot: %s", body)
	}
	// Bob (pending) is absent
	if strings.Contains(body, "bob@example.com") {
		t.Errorf("CSV should not contain bob's email (pending)\ngot: %s", body)
	}

	// Audit log entry with correct row count
	var detail string
	if err := app.DB.QueryRow(
		`SELECT detail FROM audit_log WHERE action = 'csv_export' ORDER BY id DESC LIMIT 1`,
	).Scan(&detail); err != nil {
		t.Fatalf("audit log csv_export entry not found: %v", err)
	}
	if !strings.Contains(detail, `"rows":1`) {
		t.Errorf("audit detail should contain rows:1, got: %s", detail)
	}
}

func TestCSVExport_csvEscaping(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Sign with a name containing a comma and quotes (CSV special chars)
	signAndConfirm(t, app, `Smith, "Alice"`, "alice@example.com")

	rr := adminGetPage(t, app, "/admin/signatures/export.csv", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", rr.Code, rr.Body.String())
	}

	body := rr.Body.String()
	// CSV encoding: comma+quote field should be quoted with internal quotes doubled
	if !strings.Contains(body, `"Smith, ""Alice"""`) {
		t.Errorf("CSV should properly escape name with comma and quotes\ngot: %s", body)
	}
}

func TestCSVExport_bypassedExcluded(t *testing.T) {
	app := testhelper.NewApp(t)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)
	cookies := adminLogin(t, app)

	// Enable bypass via HTTP, then sign Carol — creates a confirmed sig with verification_method='bypassed'
	enableBypass(t, app, cookies)
	signPending(t, app, "Carol", "carol@example.com")

	rr := adminGetPage(t, app, "/admin/signatures/export.csv", cookies)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "carol@example.com") {
		t.Errorf("CSV should not contain bypassed signature\ngot: %s", rr.Body.String())
	}
}
