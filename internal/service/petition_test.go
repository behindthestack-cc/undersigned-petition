package service_test

import (
	"strings"
	"testing"

	"petition/internal/testhelper"
)

func TestPetitionService_GetPublicView_returnsSeedData(t *testing.T) {
	app := testhelper.NewApp(t)

	view, err := app.Service.GetPublicView("en")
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
