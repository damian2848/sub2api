package provider

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestNewBinancePayValidation(t *testing.T) {
	prov, err := NewBinancePay("1", map[string]string{
		"apiKey":    "bn_api_key",
		"secretKey": "bn_secret_key",
	})
	require.NoError(t, err)
	require.Equal(t, payment.TypeBinancePay, prov.ProviderKey())
	require.Equal(t, []payment.PaymentType{payment.TypeBinancePay}, prov.SupportedTypes())
	require.Equal(t, binancePayProdAPIBase, prov.config["apiBase"])
	require.Equal(t, "USDT", prov.currency())

	// Sandbox URL allowed
	provSandbox, err := NewBinancePay("2", map[string]string{
		"apiKey":    "bn_api_key",
		"secretKey": "bn_secret_key",
		"apiBase":   binancePaySandboxAPIBase,
		"currency":  "USDC",
	})
	require.NoError(t, err)
	require.Equal(t, binancePaySandboxAPIBase, provSandbox.config["apiBase"])
	require.Equal(t, "USDC", provSandbox.currency())

	// Missing keys rejected
	_, err = NewBinancePay("bad", map[string]string{"apiKey": "only"})
	require.Error(t, err)

	// Untrusted apiBase host rejected
	_, err = NewBinancePay("bad", map[string]string{
		"apiKey":    "k",
		"secretKey": "s",
		"apiBase":   "https://evil.example.com",
	})
	require.Error(t, err)
}

func TestBinancePayCreateQueryCloseRefund(t *testing.T) {
	const apiKey = "merchant_api_key"
	const secretKey = "merchant_secret_key"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		ts := r.Header.Get("BinancePay-Timestamp")
		nonce := r.Header.Get("BinancePay-Nonce")
		sn := r.Header.Get("BinancePay-Certificate-SN")
		sig := r.Header.Get("BinancePay-Signature")
		require.Equal(t, apiKey, sn)
		require.Len(t, nonce, 32)
		require.Equal(t, binancePaySign(ts, nonce, string(bodyBytes), secretKey), sig)

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/binancepay/openapi/v3/order":
			var req map[string]any
			require.NoError(t, json.Unmarshal(bodyBytes, &req))
			require.Equal(t, "sub220261225abc12345", req["merchantTradeNo"])
			require.Equal(t, "sub2_20261225abc12345", req["passThroughInfo"])
			require.Equal(t, "USDT", req["currency"])
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "SUCCESS",
				"code":   "000000",
				"data": map[string]any{
					"prepayId":     "29383937493038367292",
					"terminalType": "WEB",
					"expireTime":   time.Now().Add(30 * time.Minute).UnixMilli(),
					"qrContent":    "https://app.binance.com/qr/dplk123456",
					"checkoutUrl":  "https://pay.binance.com/en/checkout/29383937493038367292",
				},
			})
		case "/binancepay/openapi/v2/order/query":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "SUCCESS",
				"code":   "000000",
				"data": map[string]any{
					"prepayId":        "29383937493038367292",
					"transactionId":   "M_P_123456789",
					"merchantTradeNo": "sub220261225abc12345",
					"status":          "PAID",
					"currency":        "USDT",
					"orderAmount":     "15.50",
					"transactTime":    time.Now().UnixMilli(),
				},
			})
		case "/binancepay/openapi/order/close":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "SUCCESS",
				"code":   "000000",
				"data":   true,
			})
		case "/binancepay/openapi/order/refund":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "SUCCESS",
				"code":   "000000",
				"data": map[string]any{
					"refundRequestId": "rf_test_1",
					"refundStatus":    "REFUND_SUCCESS",
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prov := &BinancePay{
		instanceID: "bn-1",
		config: map[string]string{
			"apiKey":    apiKey,
			"secretKey": secretKey,
			"apiBase":   srv.URL,
			"currency":  "USDT",
		},
		httpClient: srv.Client(),
		nowFunc:    time.Now,
	}

	createResp, err := prov.CreatePayment(context.Background(), payment.CreatePaymentRequest{
		OrderID:     "sub2_20261225abc12345",
		Amount:      "15.50",
		PaymentType: payment.TypeBinancePay,
		Subject:     "Sub2API Recharge",
		ReturnURL:   "https://shop.example.com/payment/result?order_id=1&out_trade_no=sub2_20261225abc12345&resume_token=tok123",
	})
	require.NoError(t, err)
	require.Equal(t, "29383937493038367292", createResp.TradeNo)
	require.Equal(t, "https://app.binance.com/qr/dplk123456", createResp.QRCode)
	require.Equal(t, "https://pay.binance.com/en/checkout/29383937493038367292", createResp.PayURL)
	require.Equal(t, "USDT", createResp.Currency)

	queryResp, err := prov.QueryOrder(context.Background(), "29383937493038367292")
	require.NoError(t, err)
	require.Equal(t, payment.ProviderStatusPaid, queryResp.Status)
	require.InDelta(t, 15.50, queryResp.Amount, 1e-6)
	require.Equal(t, "USDT", queryResp.Metadata["currency"])

	require.NoError(t, prov.CancelPayment(context.Background(), "29383937493038367292"))

	refundResp, err := prov.Refund(context.Background(), payment.RefundRequest{
		OrderID: "sub2_20261225abc12345",
		TradeNo: "29383937493038367292",
		Amount:  "15.50",
		Reason:  "user requested",
	})
	require.NoError(t, err)
	require.Equal(t, payment.ProviderStatusSuccess, refundResp.Status)
}

func TestBinancePayVerifyNotificationNewAndLegacyCert(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	pubDER, err := x509.MarshalPKIXPublicKey(&privKey.PublicKey)
	require.NoError(t, err)
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))

	const certSN = "cert-sn-2026"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.True(t, r.URL.Path == "/binancepay/openapi/certificates-new" || r.URL.Path == "/binancepay/openapi/certificates")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "SUCCESS",
			"code":   "000000",
			"data": []map[string]string{
				{
					"certSerial": certSN,
					"certPublic": pubPEM,
				},
			},
		})
	}))
	defer srv.Close()

	prov := &BinancePay{
		instanceID: "bn-webhook",
		config: map[string]string{
			"apiKey":    "webhook_api_key",
			"secretKey": "webhook_secret_key",
			"apiBase":   srv.URL,
			"currency":  "USDT",
		},
		httpClient: srv.Client(),
		nowFunc:    time.Now,
	}

	innerData, _ := json.Marshal(map[string]any{
		"merchantTradeNo": "sub220261225paid999",
		"passThroughInfo": "sub2_20261225paid999",
		"orderAmount":     25.0,
		"currency":        "USDT",
		"transactionId":   "M_R_888999",
	})
	rawBodyBytes, _ := json.Marshal(map[string]any{
		"bizType":   "PAY",
		"bizIdStr":  "29383937493038367292",
		"bizStatus": "PAY_SUCCESS",
		"data":      string(innerData),
	})
	rawBody := string(rawBodyBytes)

	ts := "1735084800000"
	nonce := "abcdef1234567890abcdef1234567890"
	signPayload := ts + "\n" + nonce + "\n" + rawBody + "\n"
	digest := sha256.Sum256([]byte(signPayload))
	sigBytes, err := rsa.SignPKCS1v15(rand.Reader, privKey, crypto.SHA256, digest[:])
	require.NoError(t, err)
	sigB64 := base64.StdEncoding.EncodeToString(sigBytes)

	// New certificate headers
	n, err := prov.VerifyNotification(context.Background(), rawBody, map[string]string{
		"binancepay-timestamp":          ts,
		"binancepay-nonce":              nonce,
		"binancepay-certificate-sn-new": certSN,
		"binancepay-signature-new":      sigB64,
	})
	require.NoError(t, err)
	require.NotNil(t, n)
	require.Equal(t, "29383937493038367292", n.TradeNo)
	require.Equal(t, "sub2_20261225paid999", n.OrderID)
	require.InDelta(t, 25.0, n.Amount, 1e-6)
	require.Equal(t, "USDT", n.Metadata["currency"])

	// Legacy certificate headers
	nLegacy, err := prov.VerifyNotification(context.Background(), rawBody, map[string]string{
		"binancepay-timestamp":      ts,
		"binancepay-nonce":          nonce,
		"binancepay-certificate-sn": certSN,
		"binancepay-signature":      sigB64,
	})
	require.NoError(t, err)
	require.NotNil(t, nLegacy)
	require.Equal(t, "sub2_20261225paid999", nLegacy.OrderID)

	// Invalid signature rejected
	_, err = prov.VerifyNotification(context.Background(), rawBody, map[string]string{
		"binancepay-timestamp":          ts,
		"binancepay-nonce":              nonce,
		"binancepay-certificate-sn-new": certSN,
		"binancepay-signature-new":      base64.StdEncoding.EncodeToString([]byte("bad-sig")),
	})
	require.Error(t, err)
}
