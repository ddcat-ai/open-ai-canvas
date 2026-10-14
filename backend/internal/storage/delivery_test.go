package storage

import (
	"testing"

	"yingce/backend/internal/outbound/outboundtest"
)

func TestPublicHTTPSStorageEndpointRecognizesTencentCOSWithoutServerDNS(t *testing.T) {
	// The production server resolved these public COS names to a link-local
	// address (169.254.0.47), which must not hide the provider-owned public
	// endpoint from browser delivery.
	outboundtest.DNS(t, [4]byte{169, 254, 0, 47},
		"cos.ap-guangzhou.myqcloud.com",
		"bucket-1250000000.cos.ap-guangzhou.myqcloud.com",
		"cos.ap-guangzhou.tencentcos.cn",
	)

	for _, endpoint := range []string{
		"https://cos.ap-guangzhou.myqcloud.com",
		"https://bucket-1250000000.cos.ap-guangzhou.myqcloud.com",
		"https://cos.ap-guangzhou.tencentcos.cn",
	} {
		if !PublicHTTPSStorageEndpoint(endpoint) {
			t.Fatalf("PublicHTTPSStorageEndpoint(%q) = false, want true", endpoint)
		}
	}
}

func TestPublicHTTPSStorageEndpointRejectsTencentCOSInternalEndpoint(t *testing.T) {
	for _, endpoint := range []string{
		"https://cos-internal.ap-guangzhou.myqcloud.com",
		"https://bucket-1250000000.cos-internal.ap-guangzhou.myqcloud.com",
		"https://cos-internal.ap-guangzhou.tencentcos.cn",
		"https://bucket.cos-website-internal.ap-guangzhou.myqcloud.com",
	} {
		if PublicHTTPSStorageEndpoint(endpoint) {
			t.Fatalf("PublicHTTPSStorageEndpoint(%q) = true, want false", endpoint)
		}
	}
}

func TestPublicHTTPSStorageEndpointKeepsGenericDNSValidation(t *testing.T) {
	outboundtest.PublicDNS(t, "media.example.com")
	if !PublicHTTPSStorageEndpoint("https://media.example.com") {
		t.Fatal("public generic HTTPS endpoint should pass DNS validation")
	}
	if PublicHTTPSStorageEndpoint("https://private.example.com") {
		t.Fatal("unresolvable generic HTTPS endpoint should fail closed")
	}
}
