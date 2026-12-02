package service_test

import (
	"errors"
	"strings"
	"testing"

	"petition/internal/blocks"
	"petition/internal/service"
	"petition/internal/testhelper"
)

func TestPetitionService_GetPublicView_returnsSeedData(t *testing.T) {
	app := testhelper.NewApp(t)

	view, err := app.Service.GetPublicView()
	if err != nil {
		t.Fatalf("GetPublicView: %v", err)
	}

	// The body is now rendered HTML from the block document
	if !strings.Contains(view.Body, "We the undersigned call upon our leaders to act.") {
		t.Errorf("Body should contain the petition text, got = %q", view.Body)
	}
	if view.ConfirmedCount != 0 {
		t.Errorf("ConfirmedCount = %d, want 0", view.ConfirmedCount)
	}
}

// petitionWorkingCopyRev reads the Petition's current Working Copy rev.
func petitionWorkingCopyRev(t *testing.T, app *testhelper.App) int {
	t.Helper()
	info, err := app.Service.GetContentDocumentRev()
	if err != nil {
		t.Fatalf("GetContentDocumentRev: %v", err)
	}
	if info == nil {
		t.Fatal("no working copy")
	}
	return info.Rev
}

// TestPetitionService_PublishPetition_conflictAtRead verifies that a rev
// the service's own read finds stale (another save landed since) is a
// conflict.
func TestPetitionService_PublishPetition_conflictAtRead(t *testing.T) {
	app := testhelper.NewApp(t)

	rev := petitionWorkingCopyRev(t, app)
	doc := blocks.PetitionBodyToDocument("Changed body")
	if _, _, err := app.Service.AutosaveEdit(doc, rev, "h", "editor@example.com"); err != nil {
		t.Fatalf("AutosaveEdit: %v", err)
	}

	// rev is now stale: the Working Copy moved past it.
	err := app.Service.PublishPetition(rev, "admin@example.com")
	if !errors.Is(err, service.ErrPublishConflict) {
		t.Fatalf("PublishPetition with a stale rev: err = %v, want ErrPublishConflict", err)
	}
}

// TestPetitionService_PublishPetition_refusalNoVisibleText verifies that a
// document with no Visible Text is refused.
func TestPetitionService_PublishPetition_refusalNoVisibleText(t *testing.T) {
	app := testhelper.NewApp(t)

	rev := petitionWorkingCopyRev(t, app)
	doc := blocks.PetitionBodyToDocument("")
	newRev, _, err := app.Service.AutosaveEdit(doc, rev, "h", "editor@example.com")
	if err != nil {
		t.Fatalf("AutosaveEdit: %v", err)
	}

	err = app.Service.PublishPetition(newRev, "admin@example.com")
	var refusal service.PublishRefusalError
	if !errors.As(err, &refusal) || refusal.Reason != blocks.PublishRefusalNoVisibleText {
		t.Fatalf("PublishPetition with no Visible Text: err = %v, want PublishRefusalError{no_visible_text}", err)
	}
}

// TestPetitionService_PublishPetition_refusalImageAlt verifies that an
// Image Block with no alt text and not marked decorative is refused.
func TestPetitionService_PublishPetition_refusalImageAlt(t *testing.T) {
	app := testhelper.NewApp(t)

	rev := petitionWorkingCopyRev(t, app)
	doc := &blocks.Document{
		Schema: blocks.CurrentSchema,
		Blocks: []blocks.Block{
			{ID: "a", Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: "<p>Visible text.</p>"}},
			{ID: "b", Type: blocks.BlockTypeImage, Image: &blocks.ImageFields{Src: "/x.png", Alt: ""}},
		},
	}
	newRev, _, err := app.Service.AutosaveEdit(doc, rev, "h", "editor@example.com")
	if err != nil {
		t.Fatalf("AutosaveEdit: %v", err)
	}

	err = app.Service.PublishPetition(newRev, "admin@example.com")
	var refusal service.PublishRefusalError
	if !errors.As(err, &refusal) || refusal.Reason != blocks.PublishRefusalImageAlt {
		t.Fatalf("PublishPetition with a bad Image alt: err = %v, want PublishRefusalError{image_alt}", err)
	}
}

// TestPetitionService_PublishPetition_refusalSchema verifies that a
// document written by a newer editor version is refused, ahead of every
// other rule.
func TestPetitionService_PublishPetition_refusalSchema(t *testing.T) {
	app := testhelper.NewApp(t)

	rev := petitionWorkingCopyRev(t, app)
	doc := &blocks.Document{
		Schema: blocks.CurrentSchema + 1,
		Blocks: []blocks.Block{
			{ID: "a", Type: blocks.BlockTypeImage, Image: &blocks.ImageFields{Src: "/x.png"}},
		},
	}
	newRev, _, err := app.Service.AutosaveEdit(doc, rev, "h", "editor@example.com")
	if err != nil {
		t.Fatalf("AutosaveEdit: %v", err)
	}

	err = app.Service.PublishPetition(newRev, "admin@example.com")
	var refusal service.PublishRefusalError
	if !errors.As(err, &refusal) || refusal.Reason != blocks.PublishRefusalSchema {
		t.Fatalf("PublishPetition with an unsupported schema: err = %v, want PublishRefusalError{schema}", err)
	}
}

// TestPetitionService_PublishPetition_untitledNotRefused verifies that the
// Petition's rules run without the title rule: an untitled document with
// Visible Text is not refused.
func TestPetitionService_PublishPetition_untitledNotRefused(t *testing.T) {
	app := testhelper.NewApp(t)

	rev := petitionWorkingCopyRev(t, app)
	doc := &blocks.Document{
		Schema: blocks.CurrentSchema,
		Blocks: []blocks.Block{
			{ID: "a", Type: blocks.BlockTypeRichText, RichText: &blocks.RichTextFields{HTML: "<p>No title here.</p>"}},
		},
	}
	newRev, _, err := app.Service.AutosaveEdit(doc, rev, "h", "editor@example.com")
	if err != nil {
		t.Fatalf("AutosaveEdit: %v", err)
	}

	if err := app.Service.PublishPetition(newRev, "admin@example.com"); err != nil {
		t.Fatalf("PublishPetition with no title: err = %v, want nil", err)
	}
}

// TestPetitionService_PublishPetition_nothingToPublishWritesNoAudit
// verifies that publishing an up-to-date Petition mints no Version and
// writes no audit entry.
func TestPetitionService_PublishPetition_nothingToPublishWritesNoAudit(t *testing.T) {
	app := testhelper.NewApp(t)

	rev := petitionWorkingCopyRev(t, app)
	var versionsBefore int
	if err := app.DB.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsBefore); err != nil {
		t.Fatal(err)
	}

	if err := app.Service.PublishPetition(rev, "admin@example.com"); err != nil {
		t.Fatalf("PublishPetition with nothing changed: err = %v, want nil", err)
	}

	var versionsAfter int
	if err := app.DB.QueryRow(`SELECT COUNT(*) FROM petition_versions`).Scan(&versionsAfter); err != nil {
		t.Fatal(err)
	}
	if versionsAfter != versionsBefore {
		t.Errorf("petition_versions count changed: before=%d after=%d, want no change", versionsBefore, versionsAfter)
	}

	var auditCount int
	if err := app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_published'`).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Errorf("petition_published audit entries = %d, want 0", auditCount)
	}
}

// TestPetitionService_PublishPetition_writesExactlyOneAuditEntry verifies
// that a successful publish writes exactly one petition_published entry.
func TestPetitionService_PublishPetition_writesExactlyOneAuditEntry(t *testing.T) {
	app := testhelper.NewApp(t)

	rev := petitionWorkingCopyRev(t, app)
	doc := blocks.PetitionBodyToDocument("A real change")
	newRev, _, err := app.Service.AutosaveEdit(doc, rev, "h", "editor@example.com")
	if err != nil {
		t.Fatalf("AutosaveEdit: %v", err)
	}

	if err := app.Service.PublishPetition(newRev, "admin@example.com"); err != nil {
		t.Fatalf("PublishPetition: %v", err)
	}

	var auditCount int
	if err := app.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'petition_published'`).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Errorf("petition_published audit entries = %d, want 1", auditCount)
	}
}
