package service_test

import (
	"testing"

	"petition/internal/testhelper"
)

func TestPetitionService_GetPublicView_returnsSeedData(t *testing.T) {
	app := testhelper.NewApp(t)

	view, err := app.Service.GetPublicView()
	if err != nil {
		t.Fatalf("GetPublicView: %v", err)
	}

	if view.Body != testhelper.InitialPetitionBody {
		t.Errorf("Body = %q, want %q", view.Body, testhelper.InitialPetitionBody)
	}
	if view.ConfirmedCount != 0 {
		t.Errorf("ConfirmedCount = %d, want 0", view.ConfirmedCount)
	}
}
