package paymentplugins

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type wp03RoundTripperFunc func(*http.Request) (*http.Response, error)

func (fn wp03RoundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return fn(r)
}

func wp03JSONResponse(status int, body string) (*http.Response, error) {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func TestZhiFuFMRejectsActualAmountNotCoveredBySign(t *testing.T) {
	config := Config{
		"merchantNum": "m-100",
		"secretKey":   "secret-abc",
		"gateway":     "https://gateway.zhifu.example/api",
	}
	signForm := func(amount, actual string) []byte {
		form := url.Values{}
		form.Set("state", "1")
		form.Set("merchantNum", config["merchantNum"])
		form.Set("orderNo", "ORDER-1")
		form.Set("amount", amount)
		if actual != "" {
			form.Set("actualPayAmount", actual)
		}
		form.Set("platformOrderNo", "PAY-1")
		form.Set("sign", md5Hex("1"+config["merchantNum"]+"ORDER-1"+amount+config["secretKey"]))
		return []byte(form.Encode())
	}

	provider := NewZhiFuFMProvider(nil)
	if _, err := provider.VerifyNotification(context.Background(), config, nil, signForm("1.00", "99.00")); err == nil {
		t.Fatal("expected error when unsigned actualPayAmount differs from signed amount")
	}
	notification, err := provider.VerifyNotification(context.Background(), config, nil, signForm("10.00", "10.00"))
	if err != nil || !notification.Paid || notification.AmountFen != 1000 {
		t.Fatalf("matching actualPayAmount must succeed: %+v, %v", notification, err)
	}
	notification, err = provider.VerifyNotification(context.Background(), config, nil, signForm("10.00", ""))
	if err != nil || notification.AmountFen != 1000 {
		t.Fatalf("signed amount must be used when actualPayAmount absent: %+v, %v", notification, err)
	}
}

func TestZhiFuFMNotificationRejectsNonSuccessAndMissingTradeNo(t *testing.T) {
	config := Config{
		"merchantNum": "m-100",
		"secretKey":   "secret-abc",
		"gateway":     "https://gateway.zhifu.example/api",
	}
	provider := NewZhiFuFMProvider(nil)
	form := func(state, platformOrderNo string) []byte {
		values := url.Values{}
		values.Set("state", state)
		values.Set("merchantNum", config["merchantNum"])
		values.Set("orderNo", "ORDER-9")
		values.Set("amount", "5.00")
		values.Set("platformOrderNo", platformOrderNo)
		values.Set("sign", md5Hex(state+config["merchantNum"]+"ORDER-9"+"5.00"+config["secretKey"]))
		return []byte(values.Encode())
	}
	if _, err := provider.VerifyNotification(context.Background(), config, nil, form("0", "PAY-9")); err == nil {
		t.Fatal("non-success zhifufm notification must return error instead of occupying idempotency key")
	}
	if _, err := provider.VerifyNotification(context.Background(), config, nil, form("1", "")); err == nil {
		t.Fatal("paid zhifufm notification without platformOrderNo must return error")
	}
}

func TestZhiFuFMVerifyNotificationHidesExpectedSign(t *testing.T) {
	config := Config{
		"merchantNum": "m-100",
		"secretKey":   "super-secret-key",
		"gateway":     "https://gateway.zhifu.example/api",
	}
	expected := md5Hex("1" + "m-100" + "ORDER-7" + "12.00" + config["secretKey"])
	body := "state=1&merchantNum=m-100&orderNo=ORDER-7&amount=12.00&platformOrderNo=P-7&sign=bad-sign"
	_, err := NewZhiFuFMProvider(nil).VerifyNotification(context.Background(), config, nil, []byte(body))
	if err == nil {
		t.Fatal("expected signature error")
	}
	if strings.Contains(err.Error(), expected) || strings.Contains(err.Error(), "want") {
		t.Fatalf("signature error must not expose expected signature: %v", err)
	}
}

func TestZhiFuFMQueryAndCloseDoNotReportSuccess(t *testing.T) {
	config := Config{
		"merchantNum": "m-100",
		"secretKey":   "secret-abc",
		"gateway":     "https://gateway.zhifu.example/api",
	}
	provider := NewZhiFuFMProvider(nil)
	queried, err := provider.QueryOrder(context.Background(), config, QueryRequest{MerchantOrderNo: "O-1"})
	if err == nil || queried.Paid || queried.Closed {
		t.Fatalf("QueryOrder stub must return unsupported error, got %+v, %v", queried, err)
	}
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.Code != "zhifufm_query_unsupported" {
		t.Fatalf("expected zhifufm_query_unsupported ProviderError, got %v", err)
	}
	closed, err := provider.CloseOrder(context.Background(), config, CloseRequest{MerchantOrderNo: "O-1"})
	if err == nil || closed.Closed {
		t.Fatalf("CloseOrder stub must not report Closed=true, got %+v, %v", closed, err)
	}
	if !errors.As(err, &providerErr) || providerErr.Code != "zhifufm_close_unsupported" {
		t.Fatalf("expected zhifufm_close_unsupported ProviderError, got %v", err)
	}
}

func TestXunHuPayQueryRejectsUnsignedOrTamperedData(t *testing.T) {
	config := testXunHuPayConfig()
	// Top-level-only hash is what the old code accepted while leaving data unsigned.
	topOnly := map[string]string{"errcode": "0", "errmsg": "success!"}
	topHash := xunhupayHash(topOnly, config["appSecret"])

	unsignedServer := newXunHuPayMockServer(t, map[string]any{
		"errcode": 0, "errmsg": "success!",
		"data": map[string]any{"status": "WP", "out_trade_order": "order-3", "total_fee": "1.50"},
	}, "", nil)
	defer unsignedServer.Close()
	provider := NewXunHuPayProvider(unsignedServer.Client())
	provider.baseURL = unsignedServer.URL
	provider.nonce = func() string { return "n1" }
	if result, err := provider.QueryOrder(context.Background(), config, QueryRequest{MerchantOrderNo: "order-3"}); err == nil {
		t.Fatalf("unsigned query response must be rejected, got %+v", result)
	}

	// Valid hash computed over top-level scalars + data scalars (flattened candidate).
	flatPayload := map[string]string{
		"errcode": "0", "errmsg": "success!", "status": "WP", "out_trade_order": "order-3",
		"open_order_id": "open-3", "total_fee": "1.50",
	}
	signedHash := xunhupayHash(flatPayload, config["appSecret"])
	tamperedPayload := map[string]any{
		"errcode": 0, "errmsg": "success!",
		"data": map[string]any{"status": "OD", "out_trade_order": "order-3", "open_order_id": "open-3", "total_fee": "999.00"},
	}
	tamperedServer := newXunHuPayMockServer(t, tamperedPayload, signedHash, nil)
	defer tamperedServer.Close()
	tamperedProvider := NewXunHuPayProvider(tamperedServer.Client())
	tamperedProvider.baseURL = tamperedServer.URL
	if result, err := tamperedProvider.QueryOrder(context.Background(), config, QueryRequest{MerchantOrderNo: "order-3"}); err == nil {
		t.Fatalf("tampered data.status/total_fee must be rejected, got %+v", result)
	}

	// Old style hash (only top-level scalars) must not allow data tampering either.
	topHashServer := newXunHuPayMockServer(t, map[string]any{
		"errcode": 0, "errmsg": "success!",
		"data": map[string]any{"status": "OD", "out_trade_order": "order-3", "total_fee": "9.00"},
	}, topHash, nil)
	defer topHashServer.Close()
	topProvider := NewXunHuPayProvider(topHashServer.Client())
	topProvider.baseURL = topHashServer.URL
	if result, err := topProvider.QueryOrder(context.Background(), config, QueryRequest{MerchantOrderNo: "order-3"}); err == nil {
		t.Fatalf("top-level-only hash must not authorize data fields, got %+v", result)
	}

	// Properly signed response succeeds.
	validServer := newXunHuPayMockServer(t, map[string]any{
		"errcode": 0, "errmsg": "success!",
		"data": map[string]any{"status": "WP", "out_trade_order": "order-3", "open_order_id": "open-3", "total_fee": "1.50"},
	}, signedHash, nil)
	defer validServer.Close()
	validProvider := NewXunHuPayProvider(validServer.Client())
	validProvider.baseURL = validServer.URL
	result, err := validProvider.QueryOrder(context.Background(), config, QueryRequest{MerchantOrderNo: "order-3"})
	if err != nil || result.Paid || result.AmountFen != 150 {
		t.Fatalf("valid signed query must succeed: %+v, %v", result, err)
	}
}

func newXunHuPayMockServer(t *testing.T, body map[string]any, hash string, onErr func()) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if onErr != nil {
			onErr()
		}
		payload := map[string]any{}
		for k, v := range body {
			payload[k] = v
		}
		if hash != "" {
			payload["hash"] = hash
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
}

func TestAlipayBillRejectsPlainHTTPDownload(t *testing.T) {
	privateKey, publicKey := testRSAKeyPair(t)
	billFetched := false
	transport := wp03RoundTripperFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "openapi.alipay.com":
			inner := `{"code":"10000","msg":"Success","bill_download_url":"http://dwbillcenter.alipay.com/bill.zip"}`
			sig, err := rsaSHA256Sign(privateKey, []byte(inner))
			if err != nil {
				return nil, err
			}
			envelope, _ := json.Marshal(map[string]any{
				"alipay_data_dataservice_bill_downloadurl_query_response": json.RawMessage(inner),
				"sign": sig,
			})
			return wp03JSONResponse(200, string(envelope))
		case "dwbillcenter.alipay.com":
			billFetched = true
			return &http.Response{
				StatusCode: 200,
				Header:     http.Header{"Content-Type": []string{"text/csv"}},
				Body:       io.NopCloser(strings.NewReader("支付宝交易号,商户订单号,业务类型,完成时间,订单金额（元）\n")),
			}, nil
		default:
			return nil, fmt.Errorf("unexpected outbound host in test: %s", r.URL.Host)
		}
	})
	provider := NewAlipayProvider(&http.Client{Transport: transport})
	config := Config{
		"appId": "app-1", "sellerId": "seller-1",
		"merchantPrivateKey": testPrivatePEM(privateKey), "alipayPublicKey": testPublicPEM(publicKey),
		"gateway": defaultAlipayGateway,
	}
	_, err := provider.DownloadTradeBill(context.Background(), config, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err == nil || billFetched {
		t.Fatalf("plain http alipay bill URL must be rejected before download: err=%v fetched=%v", err, billFetched)
	}
}

func TestWeChatDecryptRejectsBadNonceLength(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("decryptWeChatResource panicked on invalid nonce length: %v", r)
		}
	}()
	ciphertext := base64.StdEncoding.EncodeToString([]byte("dummy-ciphertext"))
	_, err := decryptWeChatResource("01234567890123456789012345678901", "12345678901", "", ciphertext)
	if err == nil {
		t.Fatal("expected nonce length validation error")
	}
	if !strings.Contains(err.Error(), "nonce") {
		t.Fatalf("expected nonce-specific error, got %v", err)
	}
}

func TestNewProvidersNilClientHasTimeout(t *testing.T) {
	clients := map[string]*http.Client{
		"epay":     NewEpayProvider(nil).client,
		"alipay":   NewAlipayProvider(nil).client,
		"wechat":   NewWeChatProvider(nil, "").client,
		"xunhupay": NewXunHuPayProvider(nil).client,
		"zhifufm":  NewZhiFuFMProvider(nil).client,
	}
	for name, client := range clients {
		if client == nil || client.Timeout <= 0 {
			t.Fatalf("%s nil client fallback must have a finite timeout", name)
		}
	}
}

func TestAlipayQueryRejectsUnparseableAmountWhenPaid(t *testing.T) {
	privateKey, publicKey := testRSAKeyPair(t)
	inner := `{"code":"10000","msg":"Success","out_trade_no":"O-1","trade_no":"T-1","trade_status":"TRADE_SUCCESS","total_amount":"abc"}`
	transport := wp03RoundTripperFunc(func(r *http.Request) (*http.Response, error) {
		sig, err := rsaSHA256Sign(privateKey, []byte(inner))
		if err != nil {
			return nil, err
		}
		envelope, _ := json.Marshal(map[string]any{
			"alipay_trade_query_response": json.RawMessage(inner),
			"sign":                        sig,
		})
		return wp03JSONResponse(200, string(envelope))
	})
	provider := NewAlipayProvider(&http.Client{Transport: transport})
	config := Config{
		"appId": "app-1", "sellerId": "seller-1",
		"merchantPrivateKey": testPrivatePEM(privateKey), "alipayPublicKey": testPublicPEM(publicKey),
		"gateway": defaultAlipayGateway,
	}
	result, err := provider.QueryOrder(context.Background(), config, QueryRequest{MerchantOrderNo: "O-1"})
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.Code != "alipay_amount_invalid" {
		t.Fatalf("expected alipay_amount_invalid ProviderError, got %+v, %v", result, err)
	}
}

func TestXunHuPayQueryRejectsUnparseableAmountWhenPaid(t *testing.T) {
	config := testXunHuPayConfig()
	payload := map[string]string{
		"errcode": "0", "errmsg": "success!", "status": "OD",
		"out_trade_order": "order-bad", "open_order_id": "open-bad", "total_fee": "abc",
	}
	server := newXunHuPayMockServer(t, map[string]any{
		"errcode": 0, "errmsg": "success!",
		"data": map[string]any{"status": "OD", "out_trade_order": "order-bad", "open_order_id": "open-bad", "total_fee": "abc"},
	}, xunhupayHash(payload, config["appSecret"]), nil)
	defer server.Close()
	provider := NewXunHuPayProvider(server.Client())
	provider.baseURL = server.URL
	_, err := provider.QueryOrder(context.Background(), config, QueryRequest{MerchantOrderNo: "order-bad"})
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.Code != "xunhupay_amount_invalid" {
		t.Fatalf("expected xunhupay_amount_invalid ProviderError, got %v", err)
	}
}
