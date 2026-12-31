package app

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

func TestValidateTaskCapabilityPropagatesRepositoryError(t *testing.T) {
	svc, db, channel, channelModel := textVisionFixtureWithDB(t, 2)
	input := textTaskWithImage(channel.ID, channelModel.ModelKey)
	if err := svc.ValidateTaskCapability(input); err != nil {
		t.Fatalf("baseline ValidateTaskCapability() error = %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	err = svc.ValidateTaskCapability(input)
	if err == nil {
		t.Fatal("database failure must not pass validation")
	}
	if isAppErrorStatus(err, 400) {
		t.Fatalf("database failure was reported as 400 BadAuthRequest: %v", err)
	}
}

func TestValidateTaskCapabilityStillReportsMissingChannelAsBadRequest(t *testing.T) {
	svc, _, _, _ := textVisionFixtureWithDB(t, 2)
	err := svc.ValidateTaskCapability(textTaskWithImage("missing-channel", "missing-model"))
	if err == nil || !isAppErrorStatus(err, 400) {
		t.Fatalf("missing channel error = %v, want 400 BadAuthRequest", err)
	}
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("missing channel error = %#v", err)
	}
}

func TestValidateTaskCapabilityVideoRepositoryErrorIsNotBadRequest(t *testing.T) {
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceVolcengineArkVideo), "doubao-seedance-1-5-pro-251215")
	profile.Video.Duration.Default = 5
	svc, db, channel, channelModel := createSystemChannelSelectionFixture(t, "video", model.ChannelInterfaceVolcengineArkVideo, profile, []model.ChannelModelPriceTier{
		{ID: "video-tier", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 10, PriceConfigured: true, Enabled: true},
	})
	input := map[string]any{"mode": "video", "prompt": "test", "config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey}}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	if err := svc.ValidateTaskCapability(input); err == nil || isAppErrorStatus(err, 400) {
		t.Fatalf("video repository error = %v, want non-400 error", err)
	}
}
