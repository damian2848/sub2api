package provider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
)

const (
	bepusdtHTTPTimeout      = 15 * time.Second
	bepusdtMaxResponseSize  = 1 << 20 // 1MB
	bepusdtMaxErrorSummary  = 512
	bepusdtDefaultTimeout   = 1200 // seconds
	bepusdtMinTimeout       = 120  // seconds
	bepusdtStatusWaiting    = 1
	bepusdtStatusPaid       = 2
	bepusdtStatusExpired    = 3
	bepusdtStatusUnselected = 4
)

// bepusdtTradeTypeMap maps Sub2API payment types to BEpusdt trade_type values.
var bepusdtTradeTypeMap = map[payment.PaymentType]string{
	payment.TypeUSDTBEP20:   "usdt.bep20",
	payment.TypeUSDTPolygon: "usdt.polygon",
	payment.TypeUSDTTRC20:   "usdt.trc20",
}

// bepusdtSupportedFiats lists fiat currencies supported by BEpusdt.
var bepusdtSupportedFiats = map[string]struct{}{
	"CNY": {},
	"USD": {},
	"EUR": {},
	"GBP": {},
	"JPY": {},
}

// BEpusdt implements payment.Provider and payment.CancelableProvider for the
// BEpusdt cryptocurrency payment gateway (BSC / Polygon / TRON USDT).
type BEpusdt struct {
	instanceID string
	config     map[string]string
	httpClient *http.Client
}

// NewBEpusdt creates a new BEpusdt provider instance.
// Required config keys: apiBase, apiToken, notifyUrl, returnUrl.
// Optional config keys: currency (default CNY), timeout (default 1200), rate, address.
func NewBEpusdt(instanceID string, config map[string]string) (*BEpusdt, error) {
	for _, k := range []string{"apiBase", "apiToken", "notifyUrl", "returnUrl"} {
		if strings.TrimSpace(config[k]) == "" {
			return nil, fmt.Errorf("bepusdt config missing required key: %s", k)
		}
	}
	cfg := make(map[string]string, len(config))
	for k, v := range config {
		cfg[k] = v
	}

	apiBase, err := normalizeBEpusdtAPIBase(cfg["apiBase"])
	if err != nil {
		return nil, err
	}
	cfg["apiBase"] = apiBase

	rawCurrency := strings.TrimSpace(cfg["currency"])
	if rawCurrency == "" {
		rawCurrency = strings.TrimSpace(cfg["fiat"])
	}
	currency, err := normalizeBEpusdtFiat(rawCurrency)
	if err != nil {
		return nil, err
	}
	cfg["currency"] = currency

	if rawTimeout := strings.TrimSpace(cfg["timeout"]); rawTimeout != "" {
		timeoutSec, err := strconv.Atoi(rawTimeout)
		if err != nil || timeoutSec < bepusdtMinTimeout {
			return nil, fmt.Errorf("bepusdt config timeout must be an integer >= %d", bepusdtMinTimeout)
		}
	}

	return &BEpusdt{
		instanceID: instanceID,
		config:     cfg,
		httpClient: &http.Client{Timeout: bepusdtHTTPTimeout},
	}, nil
}

func normalizeBEpusdtAPIBase(raw string) (string, error) {
	base := strings.TrimSpace(raw)
	if base == "" {
		return "", fmt.Errorf("bepusdt apiBase is required")
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("bepusdt apiBase must be a valid HTTP or HTTPS URL")
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.RawPath = ""
	path := strings.TrimRight(parsed.Path, "/")
	for _, suffix := range []string{
		"/api/v1/order/create-transaction",
		"/api/v1/order/cancel-transaction",
		"/api/v1/order/create-order",
		"/api/v1/pay/info",
	} {
		if strings.HasSuffix(strings.ToLower(path), suffix) {
			path = strings.TrimRight(path[:len(path)-len(suffix)], "/")
			break
		}
	}
	parsed.Path = path
	return strings.TrimRight(parsed.String(), "/"), nil
}

func normalizeBEpusdtFiat(raw string) (string, error) {
	fiat := strings.ToUpper(strings.TrimSpace(raw))
	if fiat == "" {
		return payment.DefaultPaymentCurrency, nil
	}
	if _, ok := bepusdtSupportedFiats[fiat]; !ok {
		return "", fmt.Errorf("bepusdt config currency must be one of CNY, USD, EUR, GBP, JPY")
	}
	return fiat, nil
}

func (b *BEpusdt) Name() string        { return "BEpusdt" }
func (b *BEpusdt) ProviderKey() string { return payment.TypeBEpusdt }

func (b *BEpusdt) SupportedTypes() []payment.PaymentType {
	return []payment.PaymentType{
		payment.TypeUSDTTRC20,
		payment.TypeUSDTBEP20,
		payment.TypeUSDTPolygon,
	}
}

func (b *BEpusdt) MerchantIdentityMetadata() map[string]string {
	if b == nil {
		return nil
	}
	return map[string]string{
		"currency": b.currency(),
		"api_base": b.config["apiBase"],
	}
}

func (b *BEpusdt) currency() string {
	if b == nil {
		return payment.DefaultPaymentCurrency
	}
	fiat, err := normalizeBEpusdtFiat(b.config["currency"])
	if err != nil {
		return payment.DefaultPaymentCurrency
	}
	return fiat
}

func (b *BEpusdt) timeoutSeconds() int {
	if b == nil {
		return bepusdtDefaultTimeout
	}
	if v, err := strconv.Atoi(strings.TrimSpace(b.config["timeout"])); err == nil && v >= bepusdtMinTimeout {
		return v
	}
	return bepusdtDefaultTimeout
}

func (b *BEpusdt) resolveURLs(req payment.CreatePaymentRequest) (notifyURL, returnURL string) {
	notifyURL = strings.TrimSpace(req.NotifyURL)
	if notifyURL == "" {
		notifyURL = strings.TrimSpace(b.config["notifyUrl"])
	}
	returnURL = strings.TrimSpace(req.ReturnURL)
	if returnURL == "" {
		returnURL = strings.TrimSpace(b.config["returnUrl"])
	}
	return notifyURL, returnURL
}

func resolveBEpusdtTradeType(paymentType string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(paymentType))
	if tradeType, ok := bepusdtTradeTypeMap[normalized]; ok {
		return tradeType, nil
	}
	switch normalized {
	case "usdt.bep20", "usdt.polygon", "usdt.trc20":
		return normalized, nil
	}
	return "", fmt.Errorf("unsupported bepusdt payment type: %s", paymentType)
}

func (b *BEpusdt) CreatePayment(ctx context.Context, req payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	amountDec, err := decimal.NewFromString(strings.TrimSpace(req.Amount))
	if err != nil || amountDec.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("bepusdt create payment: invalid amount %s", req.Amount)
	}
	tradeType, err := resolveBEpusdtTradeType(req.PaymentType)
	if err != nil {
		return nil, fmt.Errorf("bepusdt create payment: %w", err)
	}

	notifyURL, returnURL := b.resolveURLs(req)
	fiat := b.currency()
	timeout := b.timeoutSeconds()
	amountFloat, _ := amountDec.Float64()

	payload := map[string]any{
		"order_id":     req.OrderID,
		"amount":       amountFloat,
		"trade_type":   tradeType,
		"fiat":         fiat,
		"notify_url":   notifyURL,
		"redirect_url": returnURL,
		"timeout":      timeout,
	}
	if subject := strings.TrimSpace(req.Subject); subject != "" {
		payload["name"] = subject
	}
	if rate := strings.TrimSpace(b.config["rate"]); rate != "" {
		payload["rate"] = rate
	}
	if address := strings.TrimSpace(b.config["address"]); address != "" {
		payload["address"] = address
	}
	payload["signature"] = bepusdtSign(payload, b.config["apiToken"])

	body, err := b.postJSON(ctx, b.config["apiBase"]+"/api/v1/order/create-transaction", payload)
	if err != nil {
		return nil, fmt.Errorf("bepusdt create payment: %w", err)
	}

	var resp struct {
		StatusCode int    `json:"status_code"`
		Message    string `json:"message"`
		Data       struct {
			TradeID      string `json:"trade_id"`
			OrderID      string `json:"order_id"`
			Amount       any    `json:"amount"`
			ActualAmount any    `json:"actual_amount"`
			Token        string `json:"token"`
			PaymentURL   string `json:"payment_url"`
			Fiat         string `json:"fiat"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("bepusdt create payment: decode response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bepusdt create payment: upstream error (code=%d): %s", resp.StatusCode, resp.Message)
	}
	if strings.TrimSpace(resp.Data.PaymentURL) == "" {
		return nil, fmt.Errorf("bepusdt create payment: empty payment_url in response")
	}

	token := strings.TrimSpace(resp.Data.Token)
	actualAmount := strings.TrimSpace(bepusdtStringValue(resp.Data.ActualAmount))
	return &payment.CreatePaymentResponse{
		TradeNo:      strings.TrimSpace(resp.Data.TradeID),
		PayURL:       strings.TrimSpace(resp.Data.PaymentURL),
		QRCode:       token,
		PayAddress:   token,
		CryptoAmount: actualAmount,
		Currency:     fiat,
	}, nil
}

// CancelPayment cancels a pending BEpusdt transaction and releases its locked amount.
func (b *BEpusdt) CancelPayment(ctx context.Context, tradeNo string) error {
	tradeNo = strings.TrimSpace(tradeNo)
	if tradeNo == "" {
		return nil
	}
	payload := map[string]any{
		"trade_id": tradeNo,
	}
	payload["signature"] = bepusdtSign(payload, b.config["apiToken"])
	body, err := b.postJSON(ctx, b.config["apiBase"]+"/api/v1/order/cancel-transaction", payload)
	if err != nil {
		return fmt.Errorf("bepusdt cancel payment: %w", err)
	}
	var resp struct {
		StatusCode int    `json:"status_code"`
		Message    string `json:"message"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return fmt.Errorf("bepusdt cancel payment: decode response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bepusdt cancel payment: upstream error (code=%d): %s", resp.StatusCode, resp.Message)
	}
	return nil
}

// QueryOrder queries the order status from BEpusdt.
// It tries the current POST /api/v1/pay/info endpoint first, and falls back to
// legacy GET /pay/check-status/{trade_id} on 404/405 for pre-v1.24 gateways.
func (b *BEpusdt) QueryOrder(ctx context.Context, tradeNo string) (*payment.QueryOrderResponse, error) {
	tradeNo = strings.TrimSpace(tradeNo)
	if tradeNo == "" {
		return nil, fmt.Errorf("bepusdt query order: trade_id is required")
	}

	resp, statusCode, err := b.queryOrderCurrent(ctx, tradeNo)
	if err == nil {
		return resp, nil
	}
	if statusCode == http.StatusNotFound || statusCode == http.StatusMethodNotAllowed {
		return b.queryOrderLegacy(ctx, tradeNo)
	}
	return nil, err
}

func (b *BEpusdt) queryOrderCurrent(ctx context.Context, tradeNo string) (*payment.QueryOrderResponse, int, error) {
	rawReq, err := json.Marshal(map[string]string{"trade_id": tradeNo})
	if err != nil {
		return nil, 0, fmt.Errorf("bepusdt query order: marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.config["apiBase"]+"/api/v1/pay/info", bytes.NewReader(rawReq))
	if err != nil {
		return nil, 0, fmt.Errorf("bepusdt query order: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	httpResp, err := b.httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("bepusdt query order: %w", err)
	}
	defer func() { _ = httpResp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(httpResp.Body, bepusdtMaxResponseSize))
	if err != nil {
		return nil, httpResp.StatusCode, fmt.Errorf("bepusdt query order: read response: %w", err)
	}
	if httpResp.StatusCode != http.StatusOK {
		return nil, httpResp.StatusCode, fmt.Errorf("bepusdt query order: HTTP %d: %s", httpResp.StatusCode, truncateString(string(body), bepusdtMaxErrorSummary))
	}

	var parsed struct {
		StatusCode int    `json:"status_code"`
		Message    string `json:"message"`
		Data       struct {
			TradeID      string `json:"trade_id"`
			Status       any    `json:"status"`
			Amount       any    `json:"amount"`
			ActualAmount any    `json:"actual_amount"`
			TradeHash    string `json:"trade_hash"`
			BlockTxID    string `json:"block_transaction_id"`
			Fiat         string `json:"fiat"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, httpResp.StatusCode, fmt.Errorf("bepusdt query order: decode response: %w", err)
	}
	if parsed.StatusCode != 0 && parsed.StatusCode != http.StatusOK {
		return nil, httpResp.StatusCode, fmt.Errorf("bepusdt query order: upstream error (code=%d): %s", parsed.StatusCode, parsed.Message)
	}

	statusInt, _ := parseFlexibleInt(parsed.Data.Status)
	amount, _ := parseFlexibleFloat(parsed.Data.Amount)
	resolvedTradeNo := strings.TrimSpace(parsed.Data.TradeID)
	if resolvedTradeNo == "" {
		resolvedTradeNo = tradeNo
	}
	meta := map[string]string{}
	if txHash := strings.TrimSpace(parsed.Data.BlockTxID); txHash != "" {
		meta["block_transaction_id"] = txHash
	} else if txHash := strings.TrimSpace(parsed.Data.TradeHash); txHash != "" {
		meta["block_transaction_id"] = txHash
	}
	if fiat := strings.TrimSpace(parsed.Data.Fiat); fiat != "" {
		meta["currency"] = strings.ToUpper(fiat)
	}
	return &payment.QueryOrderResponse{
		TradeNo:  resolvedTradeNo,
		Status:   mapBEpusdtStatus(statusInt),
		Amount:   amount,
		Metadata: meta,
	}, httpResp.StatusCode, nil
}

func (b *BEpusdt) queryOrderLegacy(ctx context.Context, tradeNo string) (*payment.QueryOrderResponse, error) {
	endpoint := b.config["apiBase"] + "/pay/check-status/" + url.PathEscape(tradeNo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("bepusdt query order (legacy): build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	httpResp, err := b.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("bepusdt query order (legacy): %w", err)
	}
	defer func() { _ = httpResp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(httpResp.Body, bepusdtMaxResponseSize))
	if err != nil {
		return nil, fmt.Errorf("bepusdt query order (legacy): read response: %w", err)
	}
	if httpResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bepusdt query order (legacy): HTTP %d: %s", httpResp.StatusCode, truncateString(string(body), bepusdtMaxErrorSummary))
	}

	var parsed struct {
		StatusCode int    `json:"status_code"`
		Message    string `json:"message"`
		TradeID    string `json:"trade_id"`
		Status     any    `json:"status"`
		Amount     any    `json:"amount"`
		TradeHash  string `json:"trade_hash"`
		BlockTxID  string `json:"block_transaction_id"`
		Data       *struct {
			TradeID   string `json:"trade_id"`
			Status    any    `json:"status"`
			Amount    any    `json:"amount"`
			TradeHash string `json:"trade_hash"`
			BlockTxID string `json:"block_transaction_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("bepusdt query order (legacy): decode response: %w", err)
	}
	if parsed.StatusCode != 0 && parsed.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bepusdt query order (legacy): upstream error (code=%d): %s", parsed.StatusCode, parsed.Message)
	}

	rawStatus := parsed.Status
	rawAmount := parsed.Amount
	resolvedTradeNo := strings.TrimSpace(parsed.TradeID)
	txHash := strings.TrimSpace(parsed.BlockTxID)
	if txHash == "" {
		txHash = strings.TrimSpace(parsed.TradeHash)
	}
	if parsed.Data != nil {
		if parsed.Data.Status != nil {
			rawStatus = parsed.Data.Status
		}
		if parsed.Data.Amount != nil {
			rawAmount = parsed.Data.Amount
		}
		if strings.TrimSpace(parsed.Data.TradeID) != "" {
			resolvedTradeNo = strings.TrimSpace(parsed.Data.TradeID)
		}
		if strings.TrimSpace(parsed.Data.BlockTxID) != "" {
			txHash = strings.TrimSpace(parsed.Data.BlockTxID)
		} else if strings.TrimSpace(parsed.Data.TradeHash) != "" {
			txHash = strings.TrimSpace(parsed.Data.TradeHash)
		}
	}
	if resolvedTradeNo == "" {
		resolvedTradeNo = tradeNo
	}
	statusInt, _ := parseFlexibleInt(rawStatus)
	amount, _ := parseFlexibleFloat(rawAmount)
	meta := map[string]string{}
	if txHash != "" {
		meta["block_transaction_id"] = txHash
	}
	return &payment.QueryOrderResponse{
		TradeNo:  resolvedTradeNo,
		Status:   mapBEpusdtStatus(statusInt),
		Amount:   amount,
		Metadata: meta,
	}, nil
}

func mapBEpusdtStatus(status int) string {
	switch status {
	case bepusdtStatusPaid:
		return payment.ProviderStatusPaid
	case bepusdtStatusExpired:
		return payment.ProviderStatusFailed
	case bepusdtStatusWaiting, bepusdtStatusUnselected:
		return payment.ProviderStatusPending
	default:
		return payment.ProviderStatusPending
	}
}

// VerifyNotification verifies the BEpusdt JSON webhook signature and parses
// payment completion events.
// Waiting (status=1) and expired (status=3) notifications return (nil, nil)
// so the webhook handler acknowledges them with 200 "ok".
func (b *BEpusdt) VerifyNotification(_ context.Context, rawBody string, _ map[string]string) (*payment.PaymentNotification, error) {
	dec := json.NewDecoder(strings.NewReader(rawBody))
	dec.UseNumber()
	var payload map[string]any
	if err := dec.Decode(&payload); err != nil {
		return nil, fmt.Errorf("bepusdt verify: decode json: %w", err)
	}
	if len(payload) == 0 {
		return nil, fmt.Errorf("bepusdt verify: empty payload")
	}

	gotSig := strings.ToLower(strings.TrimSpace(bepusdtStringValue(payload["signature"])))
	if gotSig == "" {
		return nil, fmt.Errorf("bepusdt verify: missing signature")
	}

	expectedRaw := bepusdtSignWithMode(payload, b.config["apiToken"], false)
	expectedNormalized := bepusdtSignWithMode(payload, b.config["apiToken"], true)
	if !hmac.Equal([]byte(gotSig), []byte(expectedRaw)) && !hmac.Equal([]byte(gotSig), []byte(expectedNormalized)) {
		return nil, fmt.Errorf("bepusdt verify: invalid signature")
	}

	statusInt, ok := parseFlexibleInt(payload["status"])
	if !ok {
		return nil, fmt.Errorf("bepusdt verify: missing or invalid status")
	}
	if statusInt != bepusdtStatusPaid {
		return nil, nil
	}

	orderID := strings.TrimSpace(bepusdtStringValue(payload["order_id"]))
	if orderID == "" {
		return nil, fmt.Errorf("bepusdt verify: missing order_id")
	}
	tradeID := strings.TrimSpace(bepusdtStringValue(payload["trade_id"]))
	amount, ok := parseFlexibleFloat(payload["amount"])
	if !ok || amount <= 0 {
		return nil, fmt.Errorf("bepusdt verify: invalid amount")
	}

	meta := map[string]string{
		"currency": b.currency(),
	}
	if actualAmount := strings.TrimSpace(bepusdtStringValue(payload["actual_amount"])); actualAmount != "" {
		meta["actual_amount"] = actualAmount
	}
	if token := strings.TrimSpace(bepusdtStringValue(payload["token"])); token != "" {
		meta["token"] = token
	}
	if blockTxID := strings.TrimSpace(bepusdtStringValue(payload["block_transaction_id"])); blockTxID != "" {
		meta["block_transaction_id"] = blockTxID
	}

	return &payment.PaymentNotification{
		TradeNo:  tradeID,
		OrderID:  orderID,
		Amount:   amount,
		Status:   payment.NotificationStatusSuccess,
		RawData:  rawBody,
		Metadata: meta,
	}, nil
}

// Refund is not supported programmatically by BEpusdt (on-chain transfers are irreversible).
func (b *BEpusdt) Refund(_ context.Context, _ payment.RefundRequest) (*payment.RefundResponse, error) {
	return nil, fmt.Errorf("bepusdt does not support automatic refunds; please process crypto refunds manually")
}

func (b *BEpusdt) postJSON(ctx context.Context, endpoint string, payload any) ([]byte, error) {
	rawReq, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := b.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, bepusdtMaxResponseSize))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncateString(string(body), bepusdtMaxErrorSummary))
	}
	return body, nil
}

// bepusdtSign computes the BEpusdt MD5 signature:
// 1. Exclude empty values and "signature"
// 2. Sort parameter names by ASCII order
// 3. Join as key=value&..., append apiToken directly (no '&')
// 4. Lowercase hex MD5
func bepusdtSign(params map[string]any, token string) string {
	return bepusdtSignWithMode(params, token, true)
}

func bepusdtSignWithMode(params map[string]any, token string, normalizeNumbers bool) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k == "signature" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var sb strings.Builder
	for _, k := range keys {
		val := bepusdtSignStringValue(params[k], normalizeNumbers)
		if val == "" {
			continue
		}
		if sb.Len() > 0 {
			_ = sb.WriteByte('&')
		}
		_, _ = sb.WriteString(k)
		_ = sb.WriteByte('=')
		_, _ = sb.WriteString(val)
	}
	_, _ = sb.WriteString(token)
	sum := md5.Sum([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}

func bepusdtSignStringValue(v any, normalizeNumbers bool) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case bool:
		return strconv.FormatBool(val)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case json.Number:
		if !normalizeNumbers {
			return val.String()
		}
		if f, err := val.Float64(); err == nil {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
		return val.String()
	default:
		return fmt.Sprintf("%v", val)
	}
}

func bepusdtStringValue(v any) string {
	return bepusdtSignStringValue(v, false)
}

func parseFlexibleInt(v any) (int, bool) {
	switch val := v.(type) {
	case int:
		return val, true
	case int64:
		return int(val), true
	case float64:
		return int(val), true
	case json.Number:
		if i, err := val.Int64(); err == nil {
			return int(i), true
		}
		if f, err := val.Float64(); err == nil {
			return int(f), true
		}
	case string:
		s := strings.TrimSpace(val)
		if s == "" {
			return 0, false
		}
		if i, err := strconv.Atoi(s); err == nil {
			return i, true
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return int(f), true
		}
	}
	return 0, false
}

func parseFlexibleFloat(v any) (float64, bool) {
	switch val := v.(type) {
	case float64:
		return val, true
	case int:
		return float64(val), true
	case int64:
		return float64(val), true
	case json.Number:
		if f, err := val.Float64(); err == nil {
			return f, true
		}
	case string:
		s := strings.TrimSpace(val)
		if s == "" {
			return 0, false
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

func truncateString(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if maxLen <= 0 || len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "...(truncated)"
}
