package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"testing"
)

func TestEcommerceTextDetectionOwnershipAndDecodeValidation(t *testing.T) {
	svc, _, _, _ := ecommerceCreationTestService(t)
	body := []byte("not a real image")
	resource, _, err := svc.storeResource("user", "image", "broken.png", "image/png", int64(len(body)), 900, 1200, 0, bytes.NewReader(body), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DetectEcommerceImageText(context.Background(), "other", resource.ID); err == nil {
		t.Fatal("foreign image accepted")
	}
	if _, err := svc.DetectEcommerceImageText(context.Background(), "user", resource.ID); err == nil {
		t.Fatal("undecodable image accepted")
	}
	if _, err := svc.DetectEcommerceImageText(context.Background(), "user", ""); err == nil {
		t.Fatal("empty resource accepted")
	}
	features := defaultFeatureAvailability()
	features.EcommerceEnabled = false
	saveAdmissionFeatures(t, svc, features)
	result, err := svc.DetectEcommerceImageText(context.Background(), "user", resource.ID)
	var denied *AppError
	if result != nil || !errors.As(err, &denied) || denied.Status != http.StatusForbidden {
		t.Fatalf("disabled commerce returned %+v %v", result, err)
	}
}
