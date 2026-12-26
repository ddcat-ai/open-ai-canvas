package protocol

import (
	"strings"
	"testing"
)

func validManifestForValidationTest() Manifest {
	return Manifest{
		APIVersion: "yingce.plugin/v2",
		Metadata: Metadata{
			ID:         "validation-provider",
			Version:    "1.0.0",
			Name:       "Validation Provider",
			Categories: []Capability{CapabilityVideo},
			Scopes:     []Surface{SurfaceCanvas},
		},
		Runtime: ManifestRuntime{Backend: "declarative"},
		Contributes: ManifestContributions{Providers: []ManifestProvider{{
			ID:           "validation-provider",
			Label:        "Validation Provider",
			Capabilities: []Capability{CapabilityVideo},
			Scopes:       []Surface{SurfaceCanvas},
			Create:       ManifestOperation{Method: "POST", Path: "/v1/tasks"},
		}}},
	}
}

func TestValidateManifestSectionErrors(t *testing.T) {
	interval := func(seconds int) *int { return &seconds }
	cases := []struct {
		name   string
		mutate func(*Manifest)
		want   string
	}{
		{name: "api version", mutate: func(m *Manifest) { m.APIVersion = "v1" }, want: "unsupported protocol manifest apiVersion"},
		{name: "metadata version", mutate: func(m *Manifest) { m.Metadata.Version = "" }, want: "requires id and version"},
		{name: "metadata name", mutate: func(m *Manifest) { m.Metadata.Name = " " }, want: "requires name"},
		{name: "metadata id", mutate: func(m *Manifest) { m.Metadata.ID = "Bad ID" }, want: "metadata id is invalid"},
		{name: "metadata long", mutate: func(m *Manifest) { m.Metadata.Name = strings.Repeat("a", 161) }, want: "name or vendor is too long"},
		{name: "no contribution", mutate: func(m *Manifest) { m.Contributes.Providers = nil }, want: "must declare at least one contribution"},
		{name: "backend", mutate: func(m *Manifest) { m.Runtime.Backend = "native" }, want: "unsupported plugin backend"},
		{name: "sms contribution", mutate: func(m *Manifest) {
			m.Contributes.SMSProviders = []ManifestSMSProvider{{ID: "Bad ID", Label: "SMS"}}
		}, want: "invalid or duplicate SMS provider contribution"},
		{name: "provider id", mutate: func(m *Manifest) { m.Contributes.Providers[0].ID = "Bad ID" }, want: "requires a valid id and label"},
		{name: "duplicate provider", mutate: func(m *Manifest) {
			m.Contributes.Providers = append(m.Contributes.Providers, m.Contributes.Providers[0])
		}, want: "duplicate provider contribution"},
		{name: "missing capabilities", mutate: func(m *Manifest) { m.Contributes.Providers[0].Capabilities = nil }, want: "requires capabilities and scopes"},
		{name: "unknown capability", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Capabilities = []Capability{CapabilityVideo, "bogus"}
		}, want: "unsupported protocol capability"},
		{name: "unknown scope", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Scopes = []Surface{"bogus"}
		}, want: "unsupported protocol scope"},
		{name: "provider kind", mutate: func(m *Manifest) { m.Contributes.Providers[0].Kind = "custom" }, want: "unsupported provider kind"},
		{name: "processing text", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Kind = ProviderKindProcessing
			m.Contributes.Providers[0].Capabilities = []Capability{CapabilityText}
		}, want: "processing provider"},
		{name: "create method", mutate: func(m *Manifest) { m.Contributes.Providers[0].Create.Method = "PATCH" }, want: "unsupported HTTP method"},
		{name: "create path", mutate: func(m *Manifest) { m.Contributes.Providers[0].Create.Path = "https://example.com/task" }, want: "path must be relative"},
		{name: "content type", mutate: func(m *Manifest) { m.Contributes.Providers[0].Create.ContentType = "text/plain" }, want: "unsupported content type"},
		{name: "files need multipart", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Create.Files = []ManifestFilePart{{Name: "file", Source: "x"}}
		}, want: "file parts require multipart/form-data"},
		{name: "file name", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Create.ContentType = "multipart/form-data"
			m.Contributes.Providers[0].Create.Files = []ManifestFilePart{{Source: "x"}}
		}, want: "multipart file part requires name and source"},
		{name: "poll interval low", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Poll = &ManifestOperation{Method: "GET", Path: "/v1/tasks/{{taskId}}", IntervalSeconds: interval(4)}
		}, want: "intervalSeconds must be between 5 and 300"},
		{name: "poll interval high", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Poll = &ManifestOperation{Method: "GET", Path: "/v1/tasks/{{taskId}}", IntervalSeconds: interval(301)}
		}, want: "intervalSeconds must be between 5 and 300"},
		{name: "poll interval disallowed", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Create.IntervalSeconds = interval(10)
		}, want: "intervalSeconds is only supported"},
		{name: "detached poll missing", mutate: func(m *Manifest) { m.Contributes.Providers[0].DetachedPolling = true }, want: "detachedPolling requires a poll operation"},
		{name: "upload kind", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Upload = &ManifestUpload{
				ManifestOperation: ManifestOperation{Method: "POST", Path: "/v1/files"},
				Kinds:             []string{"text"},
				ID:                "id",
			}
		}, want: "upload kind"},
		{name: "receipt contract", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Receipt = &ManifestReceipt{
				ManifestOperation: ManifestOperation{Method: "POST", Path: "/v1/receipts"},
				TaskID:            "task",
				State:             "state",
			}
		}, want: "receipt requires"},
		{name: "agent response", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Agent = &ManifestOperation{Method: "POST", Path: "/v1/agent"}
		}, want: "agent response mapping is required"},
		{name: "video output", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].VideoOutputs = map[string]VideoOutputLimit{"m": {}}
			m.Contributes.Providers[0].VideoModes = VideoModelModes{"m": {"op": {Ratios: []string{}}}}
		}, want: "invalid video output limits"},
		{name: "video mode", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].VideoModes = VideoModelModes{"m": {"op": {Ratios: nil}}}
		}, want: "invalid video mode"},
		{name: "request binding", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].RequestBindings = []ManifestBinding{{Name: "bad name", Value: "x"}}
		}, want: "invalid or duplicate request binding"},
		{name: "validation rule", mutate: func(m *Manifest) {
			m.Contributes.Providers[0].Validations = []ManifestValidation{{Message: "x"}}
		}, want: "requires assert and message"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manifest := validManifestForValidationTest()
			if err := ValidateManifest(manifest); err != nil {
				t.Fatalf("baseline manifest invalid: %v", err)
			}
			tc.mutate(&manifest)
			err := ValidateManifest(manifest)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestValidateManifestPaymentContributionErrors(t *testing.T) {
	manifest := Manifest{
		APIVersion: "yingce.plugin/v2",
		Metadata:   Metadata{ID: "payment-validation", Version: "1.0.0", Name: "Payment Validation"},
		Contributes: ManifestContributions{PaymentProviders: []ManifestPaymentProvider{{
			ID: "invalid id", Label: "Payment",
		}}},
	}
	err := ValidateManifest(manifest)
	if err == nil || !strings.Contains(err.Error(), "payment provider contribution") {
		t.Fatalf("error = %v", err)
	}
}
