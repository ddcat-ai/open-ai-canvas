package paymentplugins

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func init() {
	// Package tests use local httptest servers over plain HTTP; production keeps these false.
	epayAllowHTTPGatewayForTest = true
	zhifuFMAllowPrivateGatewayForTest = true
}

func TestEpayRejectsHTTPGatewayForQueryCredentials(t *testing.T) {
	previous := epayAllowHTTPGatewayForTest
	epayAllowHTTPGatewayForTest = false
	t.Cleanup(func() { epayAllowHTTPGatewayForTest = previous })

	provider := NewEpayProvider(nil)
	queriedHit := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queriedHit = true
	}))
	defer server.Close()

	for _, gateway := range []string{"http://pay.example", server.URL} {
		if err := provider.ValidateConfig(Config{"pid": "1001", "key": "k", "gateway": gateway}); err == nil {
			t.Fatalf("ValidateConfig must reject http gateway %s", gateway)
		}
		if _, err := provider.QueryOrder(context.Background(), Config{"pid": "1001", "key": "secret-key", "gateway": gateway}, QueryRequest{MerchantOrderNo: "O-1"}); err == nil {
			t.Fatalf("QueryOrder must reject http gateway %s", gateway)
		}
		if _, err := provider.CreateOrder(context.Background(), Config{"pid": "1001", "key": "secret-key", "gateway": gateway}, CreateRequest{MerchantOrderNo: "O-2", AmountFen: 100, Currency: "CNY", NotifyURL: "https://merchant.example/notify"}); err == nil {
			t.Fatalf("CreateOrder must reject http gateway %s", gateway)
		}
	}
	if queriedHit {
		t.Fatal("http gateway must not be contacted")
	}
	// HTTPS config validation still succeeds without contacting the host.
	if err := provider.ValidateConfig(Config{"pid": "1001", "key": "k", "gateway": "https://pay.example"}); err != nil {
		t.Fatalf("https gateway must be accepted: %v", err)
	}
}

func TestPaymentPluginGatewaysRejectPrivateAndLoopback(t *testing.T) {
	previousEpay := epayAllowHTTPGatewayForTest
	previousZFM := zhifuFMAllowPrivateGatewayForTest
	epayAllowHTTPGatewayForTest = false
	zhifuFMAllowPrivateGatewayForTest = false
	t.Cleanup(func() {
		epayAllowHTTPGatewayForTest = previousEpay
		zhifuFMAllowPrivateGatewayForTest = previousZFM
	})

	for _, gateway := range []string{"https://127.0.0.1:8443", "https://localhost", "https://169.254.169.254", "http://127.0.0.1:8080"} {
		if err := NewEpayProvider(nil).ValidateConfig(Config{"pid": "1001", "key": "k", "gateway": gateway}); err == nil {
			t.Fatalf("epay must reject private/loopback gateway %s", gateway)
		}
	}
	for _, gateway := range []string{"http://127.0.0.1:8080", "https://169.254.169.254", "https://localhost"} {
		if err := NewZhiFuFMProvider(nil).ValidateConfig(Config{"merchantNum": "m", "secretKey": "s", "gateway": gateway}); err == nil {
			t.Fatalf("zhifufm must reject private/loopback gateway %s", gateway)
		}
	}
}
