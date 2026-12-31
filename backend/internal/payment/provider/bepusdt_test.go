package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestNewBEpusdtValidation(t *testing.T) {
	baseCfg := map[string]string{
		"apiBase":   "https://pay.example.com",
		"apiToken":  "test_token_123",
		"notifyUrl": "https://shop.example.com/api/v1/payment/webhook/bepusdt",
		"returnUrl": "https://shop.example.com/payment/result",
	}

	prov, err := NewBEpusdt("1", baseCfg)
	require.NoError(t, err)
	require.Equal(t, payment.TypeBEpusdt, prov.ProviderKey())
	require.Equal(t, []payment.PaymentType{
		payment.TypeUSDTTRC20,
		payment.TypeUSDTBEP20,
		payment.TypeUSDTPolygon,
	}, prov.SupportedTypes())
	require.Equal(t, "CNY", prov.currency())

	// Normalizes trailing API path
	cfgWithPath := cloneStringMap(baseCfg)
	cfgWithPath["apiBase"] = "https://pay.example.com/api/v1/order/create-transaction/"
	prov2, err := NewBEpusdt("2", cfgWithPath)
	require.NoError(t, err)
	require.Equal(t, "https://pay.example.com", prov2.config["apiBase"])

	// Missing required key
	for _, key := range []string{"apiBase", "apiToken", "notifyUrl", "returnUrl"} {
		bad := cloneStringMap(baseCfg)
		delete(bad, key)
		_, err := NewBEpusdt("bad", bad)
		require.Error(t, err)
	}

	// Unsupported fiat currency
	badFiat := cloneStringMap(baseCfg)
	badFiat["currency"] = "AUD"
	_, err = NewBEpusdt("bad", badFiat)
	require.Error(t, err)

	// Invalid timeout (< 120s)
	badTimeout := cloneStringMap(baseCfg)
	badTimeout["timeout"] = "60"
	_, err = NewBEpusdt("bad", badTimeout)
	require.Error(t, err)
}

func TestBEpusdtSignVector(t *testing.T) {
	// Official BEpusdt documentation example:
	// order_id=20220201030210321, amount=42, notify_url=http://example.com/notify, redirect_url=http://example.com/redirect
	// token=epusdt_password_xasddawqe -> 1cd4b52df5587cfb1968b0c0c6e156cd
	params := map[string]any{
		"order_id":     "20220201030210321",
		"amount":       42,
		"notify_url":   "http://example.com/notify",
		"redirect_url": "http://example.com/redirect",
		"empty_field":  "",
		"signature":    "ignored",
	}
	sig := bepusdtSign(params, "epusdt_password_xasddawqe")
	require.Equal(t, "1cd4b52df5587cfb1968b0c0c6e156cd", sig)
}

func TestBEpusdtCreatePaymentAllNetworks(t *testing.T) {
	tests := []struct {
		paymentType   string
		wantTradeType string
	}{
		{payment.TypeUSDTBEP20, "usdt.bep20"},
		{payment.TypeUSDTPolygon, "usdt.polygon"},
		{payment.TypeUSDTTRC20, "usdt.trc20"},
	}

	for _, tc := range tests {
		t.Run(tc.paymentType, func(t *testing.T) {
			var received map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, "/api/v1/order/create-transaction", r.URL.Path)
				dec := json.NewDecoder(r.Body)
				dec.UseNumber()
				require.NoError(t, dec.Decode(&received))

				gotSig, _ := received["signature"].(string)
				require.Equal(t, bepusdtSignWithMode(received, "secret-token", false), gotSig)
				require.Equal(t, tc.wantTradeType, received["trade_type"])
				require.Equal(t, "USD", received["fiat"])

				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status_code": 200,
					"message":     "success",
					"data": map[string]any{
						"fiat":            "USD",
						"trade_id":        "bep-trade-1001",
						"order_id":        received["order_id"],
						"amount":          "10.5",
						"actual_amount":   "10.50",
						"token":           "0x1234",
						"expiration_time": 1200,
						"status":          1,
						"payment_url":     "https://pay.example.com/pay/checkout-counter/bep-trade-1001",
					},
				})
			}))
			defer srv.Close()

			prov, err := NewBEpusdt("inst-1", map[string]string{
				"apiBase":   srv.URL,
				"apiToken":  "secret-token",
				"currency":  "USD",
				"notifyUrl": "https://shop.example.com/api/v1/payment/webhook/bepusdt",
				"returnUrl": "https://shop.example.com/payment/result",
			})
			require.NoError(t, err)

			resp, err := prov.CreatePayment(context.Background(), payment.CreatePaymentRequest{
				OrderID:     "sub2_20261225abc12345",
				Amount:      "10.50",
				PaymentType: tc.paymentType,
				Subject:     "Sub2API Recharge",
			})
			require.NoError(t, err)
			require.Equal(t, "bep-trade-1001", resp.TradeNo)
			require.Equal(t, "https://pay.example.com/pay/checkout-counter/bep-trade-1001", resp.PayURL)
			require.Equal(t, "0x1234", resp.QRCode)
			require.Equal(t, "0x1234", resp.PayAddress)
			require.Equal(t, "10.50", resp.CryptoAmount)
			require.Equal(t, "USD", resp.Currency)
		})
	}
}

func TestBEpusdtVerifyNotification(t *testing.T) {
	prov, err := NewBEpusdt("inst-1", map[string]string{
		"apiBase":   "https://pay.example.com",
		"apiToken":  "my_bep_token",
		"currency":  "CNY",
		"notifyUrl": "https://shop.example.com/api/v1/payment/webhook/bepusdt",
		"returnUrl": "https://shop.example.com/payment/result",
	})
	require.NoError(t, err)

	// Paid callback (status=2)
	payload := map[string]any{
		"trade_id":             "bep-tx-99",
		"order_id":             "sub2_20261225paid001",
		"amount":               28.88,
		"actual_amount":        4.25,
		"token":                "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t",
		"block_transaction_id": "0xabcdef123456",
		"status":               2,
	}
	payload["signature"] = bepusdtSign(payload, "my_bep_token")
	raw, err := json.Marshal(payload)
	require.NoError(t, err)

	n, err := prov.VerifyNotification(context.Background(), string(raw), nil)
	require.NoError(t, err)
	require.NotNil(t, n)
	require.Equal(t, "bep-tx-99", n.TradeNo)
	require.Equal(t, "sub2_20261225paid001", n.OrderID)
	require.InDelta(t, 28.88, n.Amount, 1e-6)
	require.Equal(t, payment.NotificationStatusSuccess, n.Status)
	require.Equal(t, "0xabcdef123456", n.Metadata["block_transaction_id"])

	// Waiting callback (status=1) -> ignored (nil, nil)
	waiting := map[string]any{
		"trade_id": "bep-tx-99",
		"order_id": "sub2_20261225paid001",
		"amount":   28.88,
		"status":   1,
	}
	waiting["signature"] = bepusdtSign(waiting, "my_bep_token")
	rawWaiting, _ := json.Marshal(waiting)
	n, err = prov.VerifyNotification(context.Background(), string(rawWaiting), nil)
	require.NoError(t, err)
	require.Nil(t, n)

	// Tampered signature -> error
	payload["signature"] = strings.Repeat("a", 32)
	rawBad, _ := json.Marshal(payload)
	_, err = prov.VerifyNotification(context.Background(), string(rawBad), nil)
	require.Error(t, err)
}

func TestBEpusdtQueryAndCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/pay/info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status_code": 200,
				"message":     "success",
				"data": map[string]any{
					"trade_id":   "bep-tx-1",
					"status":     2,
					"amount":     "100.00",
					"trade_hash": "0xhash",
					"fiat":       "CNY",
				},
			})
		case "/api/v1/order/cancel-transaction":
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.Equal(t, bepusdtSign(body, "tok"), body["signature"])
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status_code": 200,
				"message":     "success",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prov, err := NewBEpusdt("inst-1", map[string]string{
		"apiBase":   srv.URL,
		"apiToken":  "tok",
		"notifyUrl": "https://shop.example.com/api/v1/payment/webhook/bepusdt",
		"returnUrl": "https://shop.example.com/payment/result",
	})
	require.NoError(t, err)

	qResp, err := prov.QueryOrder(context.Background(), "bep-tx-1")
	require.NoError(t, err)
	require.Equal(t, payment.ProviderStatusPaid, qResp.Status)
	require.InDelta(t, 100.0, qResp.Amount, 1e-6)
	require.Equal(t, "0xhash", qResp.Metadata["block_transaction_id"])

	require.NoError(t, prov.CancelPayment(context.Background(), "bep-tx-1"))
}
