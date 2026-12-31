package provider

import (
	"bytes"
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
)

const (
	binancePayProdAPIBase     = "https://bpay.binanceapi.com"
	binancePaySandboxAPIBase  = "https://bpay-pre.binanceapi.com"
	binancePayDefaultCurrency = "USDT"
	binancePayHTTPTimeout     = 15 * time.Second
	binancePayMaxResponseSize = 1 << 20 // 1MB
	binancePayMaxErrorSummary = 512
	binancePayCertCacheTTL    = 6 * time.Hour
	binancePayNonceLength     = 32

	binancePayStatusSuccess  = "SUCCESS"
	binancePayBizTypePay     = "PAY"
	binancePayBizStatusPaid  = "PAY_SUCCESS"
	binancePayOrderPaid      = "PAID"
	binancePayOrderInitial   = "INITIAL"
	binancePayOrderPending   = "PENDING"
	binancePayOrderCanceled  = "CANCELED"
	binancePayOrderError     = "ERROR"
	binancePayOrderExpired   = "EXPIRED"
	binancePayOrderRefunding = "REFUNDING"
	binancePayOrderRefunded  = "REFUNDED"
)

type binancePayCertCacheEntry struct {
	mu        sync.Mutex
	certs     map[string]*rsa.PublicKey
	fetchedAt time.Time
}

var binancePayCertCaches sync.Map

// BinancePay implements payment.Provider, payment.CancelableProvider, and
// payment.RefundQueryProvider for Binance Pay Merchant API v3 (QR code & checkout).
type BinancePay struct {
	instanceID string
	config     map[string]string
	httpClient *http.Client
	nowFunc    func() time.Time
}

// NewBinancePay creates a new BinancePay provider instance.
// Required config keys: apiKey, secretKey.
// Optional config keys: apiBase (default https://bpay.binanceapi.com), currency (default USDT),
// notifyUrl, returnUrl.
func NewBinancePay(instanceID string, config map[string]string) (*BinancePay, error) {
	for _, k := range []string{"apiKey", "secretKey"} {
		if strings.TrimSpace(config[k]) == "" {
			return nil, fmt.Errorf("binancepay config missing required key: %s", k)
		}
	}
	cfg := make(map[string]string, len(config))
	for k, v := range config {
		cfg[k] = v
	}

	apiBase, err := normalizeBinancePayAPIBase(cfg["apiBase"])
	if err != nil {
		return nil, err
	}
	cfg["apiBase"] = apiBase

	rawCurrency := strings.TrimSpace(cfg["currency"])
	if rawCurrency == "" {
		rawCurrency = binancePayDefaultCurrency
	}
	currency, err := payment.NormalizePaymentCurrency(rawCurrency)
	if err != nil {
		return nil, fmt.Errorf("binancepay config currency: %w", err)
	}
	cfg["currency"] = currency

	return &BinancePay{
		instanceID: instanceID,
		config:     cfg,
		httpClient: &http.Client{Timeout: binancePayHTTPTimeout},
		nowFunc:    time.Now,
	}, nil
}

func normalizeBinancePayAPIBase(raw string) (string, error) {
	base := strings.TrimSpace(raw)
	if base == "" {
		return binancePayProdAPIBase, nil
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", fmt.Errorf("binancepay apiBase must be an HTTPS URL")
	}
	host := strings.ToLower(parsed.Host)
	if host != "bpay.binanceapi.com" && host != "bpay-pre.binanceapi.com" {
		return "", fmt.Errorf("binancepay apiBase host must be bpay.binanceapi.com or bpay-pre.binanceapi.com")
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.RawPath = ""
	parsed.Path = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

func (b *BinancePay) Name() string        { return "Binance Pay" }
func (b *BinancePay) ProviderKey() string { return payment.TypeBinancePay }

func (b *BinancePay) SupportedTypes() []payment.PaymentType {
	return []payment.PaymentType{payment.TypeBinancePay}
}

func (b *BinancePay) MerchantIdentityMetadata() map[string]string {
	if b == nil {
		return nil
	}
	return map[string]string{
		"currency": b.currency(),
		"api_base": b.config["apiBase"],
	}
}

func (b *BinancePay) currency() string {
	if b == nil {
		return binancePayDefaultCurrency
	}
	raw := strings.TrimSpace(b.config["currency"])
	if raw == "" {
		return binancePayDefaultCurrency
	}
	currency, err := payment.NormalizePaymentCurrency(raw)
	if err != nil {
		return binancePayDefaultCurrency
	}
	return currency
}

func (b *BinancePay) now() time.Time {
	if b != nil && b.nowFunc != nil {
		return b.nowFunc()
	}
	return time.Now()
}

// sanitizeBinanceMerchantTradeNo converts an internal order ID (e.g. sub2_20250409aB3kX9mQ)
// into a Binance Pay compliant merchantTradeNo (alphanumeric only, max 32 chars).
func sanitizeBinanceMerchantTradeNo(orderID string) string {
	var sb strings.Builder
	sb.Grow(len(orderID))
	for _, ch := range orderID {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			_, _ = sb.WriteRune(ch)
			if sb.Len() == 32 {
				break
			}
		}
	}
	return sb.String()
}

// sanitizeBinanceReturnURL ensures the returnUrl satisfies Binance Pay's rule:
// must start with http/https and have at most one query parameter.
func sanitizeBinanceReturnURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return ""
	}
	q := parsed.Query()
	if len(q) > 1 {
		kept := url.Values{}
		for _, k := range []string{"resume_token", "out_trade_no", "order_id"} {
			if v := q.Get(k); v != "" {
				kept.Set(k, v)
				break
			}
		}
		parsed.RawQuery = kept.Encode()
	}
	res := parsed.String()
	if len(res) > 256 {
		parsed.RawQuery = ""
		res = parsed.String()
	}
	if len(res) > 256 {
		return ""
	}
	return res
}

type binancePayEnvelope struct {
	Status       string          `json:"status"`
	Code         string          `json:"code"`
	Data         json.RawMessage `json:"data"`
	ErrorMessage string          `json:"errorMessage"`
}

func (b *BinancePay) CreatePayment(ctx context.Context, req payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	amountDec, err := decimal.NewFromString(strings.TrimSpace(req.Amount))
	if err != nil || amountDec.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("binancepay create payment: invalid amount %s", req.Amount)
	}
	merchantTradeNo := sanitizeBinanceMerchantTradeNo(req.OrderID)
	if merchantTradeNo == "" {
		return nil, fmt.Errorf("binancepay create payment: invalid order id %s", req.OrderID)
	}

	terminalType := "WEB"
	if req.IsMobile {
		terminalType = "WAP"
	}
	description := strings.TrimSpace(req.Subject)
	if description == "" {
		description = "Sub2API Order " + req.OrderID
	}
	if len(description) > 256 {
		description = description[:256]
	}

	currency := b.currency()
	amountFloat, _ := amountDec.Float64()

	payload := map[string]any{
		"env": map[string]string{
			"terminalType": terminalType,
		},
		"merchantTradeNo": merchantTradeNo,
		"orderAmount":     amountFloat,
		"currency":        currency,
		"description":     description,
		"goodsDetails": []map[string]string{
			{
				"goodsType":        "02",
				"goodsCategory":    "Z000",
				"referenceGoodsId": merchantTradeNo,
				"goodsName":        description,
			},
		},
		"passThroughInfo": req.OrderID,
	}

	if returnURL := sanitizeBinanceReturnURL(req.ReturnURL); returnURL != "" {
		payload["returnUrl"] = returnURL
	} else if cfgReturnURL := sanitizeBinanceReturnURL(b.config["returnUrl"]); cfgReturnURL != "" {
		payload["returnUrl"] = cfgReturnURL
	}

	notifyURL := strings.TrimSpace(req.NotifyURL)
	if notifyURL == "" {
		notifyURL = strings.TrimSpace(b.config["notifyUrl"])
	}
	if notifyURL != "" && (strings.HasPrefix(notifyURL, "http://") || strings.HasPrefix(notifyURL, "https://")) && len(notifyURL) <= 256 {
		payload["webhookUrl"] = notifyURL
	}

	var data struct {
		PrepayID     string `json:"prepayId"`
		TerminalType string `json:"terminalType"`
		ExpireTime   int64  `json:"expireTime"`
		QRCodeLink   string `json:"qrcodeLink"`
		QRContent    string `json:"qrContent"`
		CheckoutURL  string `json:"checkoutUrl"`
		Deeplink     string `json:"deeplink"`
		UniversalURL string `json:"universalUrl"`
	}
	if err := b.doSignedPOST(ctx, "/binancepay/openapi/v3/order", payload, &data); err != nil {
		return nil, fmt.Errorf("binancepay create payment: %w", err)
	}
	if strings.TrimSpace(data.PrepayID) == "" {
		return nil, fmt.Errorf("binancepay create payment: missing prepayId in response")
	}

	qrContent := strings.TrimSpace(data.QRContent)
	payURL := strings.TrimSpace(data.CheckoutURL)
	if payURL == "" {
		payURL = strings.TrimSpace(data.UniversalURL)
	}
	if qrContent == "" {
		qrContent = payURL
	}

	return &payment.CreatePaymentResponse{
		TradeNo:  strings.TrimSpace(data.PrepayID),
		QRCode:   qrContent,
		PayURL:   payURL,
		Currency: currency,
	}, nil
}

func (b *BinancePay) QueryOrder(ctx context.Context, tradeNo string) (*payment.QueryOrderResponse, error) {
	tradeNo = strings.TrimSpace(tradeNo)
	if tradeNo == "" {
		return nil, fmt.Errorf("binancepay query order: tradeNo is required")
	}

	payload := map[string]string{}
	if isAllDigits(tradeNo) {
		payload["prepayId"] = tradeNo
	} else {
		payload["merchantTradeNo"] = sanitizeBinanceMerchantTradeNo(tradeNo)
	}

	var data struct {
		PrepayID        string `json:"prepayId"`
		TransactionID   string `json:"transactionId"`
		MerchantTradeNo string `json:"merchantTradeNo"`
		Status          string `json:"status"`
		Currency        string `json:"currency"`
		OrderAmount     any    `json:"orderAmount"`
		TransactTime    int64  `json:"transactTime"`
	}
	if err := b.doSignedPOST(ctx, "/binancepay/openapi/v2/order/query", payload, &data); err != nil {
		return nil, fmt.Errorf("binancepay query order: %w", err)
	}

	amount, _ := parseFlexibleFloat(data.OrderAmount)
	paidAt := ""
	if data.TransactTime > 0 {
		paidAt = time.UnixMilli(data.TransactTime).UTC().Format(time.RFC3339)
	}
	resolvedTradeNo := strings.TrimSpace(data.PrepayID)
	if resolvedTradeNo == "" {
		resolvedTradeNo = tradeNo
	}
	meta := map[string]string{}
	if c := strings.ToUpper(strings.TrimSpace(data.Currency)); c != "" {
		meta["currency"] = c
	}
	if txID := strings.TrimSpace(data.TransactionID); txID != "" {
		meta["transaction_id"] = txID
	}
	if st := strings.ToUpper(strings.TrimSpace(data.Status)); st != "" {
		meta["status"] = st
	}

	return &payment.QueryOrderResponse{
		TradeNo:  resolvedTradeNo,
		Status:   mapBinancePayOrderStatus(data.Status),
		Amount:   amount,
		PaidAt:   paidAt,
		Metadata: meta,
	}, nil
}

func mapBinancePayOrderStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case binancePayOrderPaid:
		return payment.ProviderStatusPaid
	case binancePayOrderInitial, binancePayOrderPending:
		return payment.ProviderStatusPending
	case binancePayOrderCanceled, binancePayOrderError, binancePayOrderExpired:
		return payment.ProviderStatusFailed
	case binancePayOrderRefunding, binancePayOrderRefunded:
		return payment.ProviderStatusRefunded
	default:
		return payment.ProviderStatusPending
	}
}

// CancelPayment closes an unpaid Binance Pay order.
func (b *BinancePay) CancelPayment(ctx context.Context, tradeNo string) error {
	tradeNo = strings.TrimSpace(tradeNo)
	if tradeNo == "" {
		return nil
	}
	payload := map[string]string{}
	if isAllDigits(tradeNo) {
		payload["prepayId"] = tradeNo
	} else {
		payload["merchantTradeNo"] = sanitizeBinanceMerchantTradeNo(tradeNo)
	}
	if err := b.doSignedPOST(ctx, "/binancepay/openapi/order/close", payload, nil); err != nil {
		return fmt.Errorf("binancepay close order: %w", err)
	}
	return nil
}

// Refund initiates a full or partial refund for a paid Binance Pay order.
func (b *BinancePay) Refund(ctx context.Context, req payment.RefundRequest) (*payment.RefundResponse, error) {
	prepayID := strings.TrimSpace(req.TradeNo)
	if prepayID == "" {
		return nil, fmt.Errorf("binancepay refund: prepayId (tradeNo) is required")
	}
	amountDec, err := decimal.NewFromString(strings.TrimSpace(req.Amount))
	if err != nil || amountDec.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("binancepay refund: invalid amount %s", req.Amount)
	}
	amountFloat, _ := amountDec.Float64()
	refundReqID := binancePayRefundRequestID(req.OrderID, prepayID, req.Amount)

	payload := map[string]any{
		"refundRequestId": refundReqID,
		"prepayId":        prepayID,
		"refundAmount":    amountFloat,
	}
	if reason := strings.TrimSpace(req.Reason); reason != "" {
		if len(reason) > 256 {
			reason = reason[:256]
		}
		payload["refundReason"] = reason
	}

	var data struct {
		RefundRequestID string `json:"refundRequestId"`
		RefundStatus    string `json:"refundStatus"`
	}
	if err := b.doSignedPOST(ctx, "/binancepay/openapi/order/refund", payload, &data); err != nil {
		return nil, fmt.Errorf("binancepay refund: %w", err)
	}
	id := strings.TrimSpace(data.RefundRequestID)
	if id == "" {
		id = refundReqID
	}
	return &payment.RefundResponse{
		RefundID: id,
		Status:   mapBinancePayRefundStatus(data.RefundStatus),
	}, nil
}

// QueryRefund queries the status of a previously initiated Binance Pay refund.
func (b *BinancePay) QueryRefund(ctx context.Context, req payment.RefundQueryRequest) (*payment.RefundResponse, error) {
	refundReqID := strings.TrimSpace(req.RefundID)
	if refundReqID == "" {
		refundReqID = binancePayRefundRequestID(req.OrderID, req.TradeNo, req.Amount)
	}
	var data struct {
		RefundRequestID string `json:"refundRequestId"`
		RefundStatus    string `json:"refundStatus"`
	}
	if err := b.doSignedPOST(ctx, "/binancepay/openapi/order/refund/query", map[string]string{
		"refundRequestId": refundReqID,
	}, &data); err != nil {
		return nil, fmt.Errorf("binancepay query refund: %w", err)
	}
	return &payment.RefundResponse{
		RefundID: refundReqID,
		Status:   mapBinancePayRefundStatus(data.RefundStatus),
	}, nil
}

func mapBinancePayRefundStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "REFUND_SUCCESS", "SUCCESS":
		return payment.ProviderStatusSuccess
	case "REFUND_FAIL", "REFUND_REJECTED", "FAILED":
		return payment.ProviderStatusFailed
	default:
		return payment.ProviderStatusPending
	}
}

func binancePayRefundRequestID(orderID, tradeNo, amount string) string {
	sum := sha256.Sum256([]byte("binancepay-refund|" + strings.TrimSpace(orderID) + "|" + strings.TrimSpace(tradeNo) + "|" + strings.TrimSpace(amount)))
	return "rf" + hex.EncodeToString(sum[:16])
}

// VerifyNotification verifies Binance Pay RSA-SHA256 webhook signatures using
// Binance Pay's platform certificates (supporting both new and legacy headers)
// and parses PAY_SUCCESS notifications.
func (b *BinancePay) VerifyNotification(ctx context.Context, rawBody string, headers map[string]string) (*payment.PaymentNotification, error) {
	timestamp := strings.TrimSpace(headerLookup(headers, "binancepay-timestamp"))
	nonce := strings.TrimSpace(headerLookup(headers, "binancepay-nonce"))
	if timestamp == "" || nonce == "" {
		return nil, fmt.Errorf("binancepay verify: missing timestamp or nonce header")
	}

	// Prefer the new certificate headers; fall back to legacy headers if absent.
	certSN := strings.TrimSpace(headerLookup(headers, "binancepay-certificate-sn-new"))
	sigB64 := strings.TrimSpace(headerLookup(headers, "binancepay-signature-new"))
	useNewCert := certSN != "" && sigB64 != ""
	if !useNewCert {
		certSN = strings.TrimSpace(headerLookup(headers, "binancepay-certificate-sn"))
		sigB64 = strings.TrimSpace(headerLookup(headers, "binancepay-signature"))
	}
	if certSN == "" || sigB64 == "" {
		return nil, fmt.Errorf("binancepay verify: missing certificate SN or signature header")
	}

	pubKey, err := b.getWebhookPublicKey(ctx, certSN, useNewCert)
	if err != nil {
		return nil, fmt.Errorf("binancepay verify: resolve certificate %s: %w", certSN, err)
	}

	sigBytes, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return nil, fmt.Errorf("binancepay verify: decode signature: %w", err)
	}
	payload := timestamp + "\n" + nonce + "\n" + rawBody + "\n"
	digest := sha256.Sum256([]byte(payload))
	if err := rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, digest[:], sigBytes); err != nil {
		return nil, fmt.Errorf("binancepay verify: invalid rsa signature: %w", err)
	}

	var envelope struct {
		BizType   string `json:"bizType"`
		BizID     any    `json:"bizId"`
		BizIDStr  string `json:"bizIdStr"`
		BizStatus string `json:"bizStatus"`
		Data      string `json:"data"`
	}
	if err := json.Unmarshal([]byte(rawBody), &envelope); err != nil {
		return nil, fmt.Errorf("binancepay verify: decode webhook envelope: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(envelope.BizType), binancePayBizTypePay) ||
		!strings.EqualFold(strings.TrimSpace(envelope.BizStatus), binancePayBizStatusPaid) {
		return nil, nil
	}

	var data struct {
		MerchantTradeNo string `json:"merchantTradeNo"`
		PassThroughInfo string `json:"passThroughInfo"`
		OrderAmount     any    `json:"orderAmount"`
		TotalFee        any    `json:"totalFee"`
		Currency        string `json:"currency"`
		TransactionID   string `json:"transactionId"`
	}
	if err := json.Unmarshal([]byte(envelope.Data), &data); err != nil {
		return nil, fmt.Errorf("binancepay verify: decode webhook data: %w", err)
	}

	orderID := strings.TrimSpace(data.PassThroughInfo)
	if orderID == "" {
		orderID = strings.TrimSpace(data.MerchantTradeNo)
	}
	if orderID == "" {
		return nil, fmt.Errorf("binancepay verify: missing order id")
	}

	amount, ok := parseFlexibleFloat(data.OrderAmount)
	if !ok || amount <= 0 {
		amount, ok = parseFlexibleFloat(data.TotalFee)
	}
	if !ok || amount <= 0 {
		return nil, fmt.Errorf("binancepay verify: invalid order amount")
	}

	tradeNo := strings.TrimSpace(envelope.BizIDStr)
	if tradeNo == "" {
		tradeNo = strings.TrimSpace(data.TransactionID)
	}
	if tradeNo == "" && envelope.BizID != nil {
		tradeNo = strings.TrimSpace(bepusdtStringValue(envelope.BizID))
	}

	meta := map[string]string{
		"currency": strings.ToUpper(strings.TrimSpace(data.Currency)),
	}
	if meta["currency"] == "" {
		meta["currency"] = b.currency()
	}
	if txID := strings.TrimSpace(data.TransactionID); txID != "" {
		meta["transaction_id"] = txID
	}

	return &payment.PaymentNotification{
		TradeNo:  tradeNo,
		OrderID:  orderID,
		Amount:   amount,
		Status:   payment.NotificationStatusSuccess,
		RawData:  rawBody,
		Metadata: meta,
	}, nil
}

func (b *BinancePay) getWebhookPublicKey(ctx context.Context, certSN string, useNewCert bool) (*rsa.PublicKey, error) {
	cacheKey := b.config["apiBase"] + "|" + b.config["apiKey"] + "|" + strconv.FormatBool(useNewCert)
	entryAny, _ := binancePayCertCaches.LoadOrStore(cacheKey, &binancePayCertCacheEntry{})
	entry, ok := entryAny.(*binancePayCertCacheEntry)
	if !ok {
		return nil, fmt.Errorf("unexpected binancepay cert cache entry type")
	}

	entry.mu.Lock()
	defer entry.mu.Unlock()

	if entry.certs != nil && time.Since(entry.fetchedAt) < binancePayCertCacheTTL {
		if pub, ok := entry.certs[certSN]; ok {
			return pub, nil
		}
	}

	endpoint := "/binancepay/openapi/certificates"
	if useNewCert {
		endpoint = "/binancepay/openapi/certificates-new"
	}

	var certs []struct {
		CertSerial string `json:"certSerial"`
		CertPublic string `json:"certPublic"`
	}
	if err := b.doSignedPOST(ctx, endpoint, map[string]any{}, &certs); err != nil {
		return nil, err
	}

	parsed := make(map[string]*rsa.PublicKey, len(certs))
	for _, c := range certs {
		sn := strings.TrimSpace(c.CertSerial)
		if sn == "" || strings.TrimSpace(c.CertPublic) == "" {
			continue
		}
		pub, err := parseRSAPublicKeyPEM(c.CertPublic)
		if err != nil {
			continue
		}
		parsed[sn] = pub
	}
	entry.certs = parsed
	entry.fetchedAt = time.Now()

	pub, ok := parsed[certSN]
	if !ok {
		return nil, fmt.Errorf("certificate serial %s not found", certSN)
	}
	return pub, nil
}

func parseRSAPublicKeyPEM(raw string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(raw)))
	if block == nil {
		return nil, fmt.Errorf("invalid PEM public key")
	}
	if pub, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		if rsaPub, ok := pub.(*rsa.PublicKey); ok {
			return rsaPub, nil
		}
		return nil, fmt.Errorf("public key is not RSA")
	}
	if cert, err := x509.ParseCertificate(block.Bytes); err == nil {
		if rsaPub, ok := cert.PublicKey.(*rsa.PublicKey); ok {
			return rsaPub, nil
		}
		return nil, fmt.Errorf("certificate public key is not RSA")
	}
	if rsaPub, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return rsaPub, nil
	}
	return nil, fmt.Errorf("unsupported RSA public key format")
}

func (b *BinancePay) doSignedPOST(ctx context.Context, path string, payload any, out any) error {
	var bodyBytes []byte
	var err error
	if payload == nil {
		bodyBytes = []byte("{}")
	} else {
		bodyBytes, err = json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
	}

	timestamp := strconv.FormatInt(b.now().UnixMilli(), 10)
	nonce, err := generateBinancePayNonce(binancePayNonceLength)
	if err != nil {
		return fmt.Errorf("generate nonce: %w", err)
	}
	sig := binancePaySign(timestamp, nonce, string(bodyBytes), b.config["secretKey"])

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.config["apiBase"]+path, bytes.NewReader(bodyBytes))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("BinancePay-Timestamp", timestamp)
	req.Header.Set("BinancePay-Nonce", nonce)
	req.Header.Set("BinancePay-Certificate-SN", strings.TrimSpace(b.config["apiKey"]))
	req.Header.Set("BinancePay-Signature", sig)

	resp, err := b.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, binancePayMaxResponseSize))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncateString(string(respBody), binancePayMaxErrorSummary))
	}

	var env binancePayEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return fmt.Errorf("decode envelope: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(env.Status), binancePayStatusSuccess) {
		return fmt.Errorf("upstream error (code=%s): %s", env.Code, env.ErrorMessage)
	}
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("decode data: %w", err)
		}
	}
	return nil
}

// binancePaySign computes uppercase hex HMAC-SHA512(secretKey, timestamp+"\n"+nonce+"\n"+body+"\n").
func binancePaySign(timestamp, nonce, body, secretKey string) string {
	mac := hmac.New(sha512.New, []byte(secretKey))
	_, _ = mac.Write([]byte(timestamp + "\n" + nonce + "\n" + body + "\n"))
	return strings.ToUpper(hex.EncodeToString(mac.Sum(nil)))
}

func generateBinancePayNonce(n int) (string, error) {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	max := big.NewInt(int64(len(letters)))
	out := make([]byte, n)
	for i := range out {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = letters[v.Int64()]
	}
	return string(out), nil
}

func headerLookup(headers map[string]string, lowerKey string) string {
	if v, ok := headers[lowerKey]; ok {
		return v
	}
	for k, v := range headers {
		if strings.EqualFold(k, lowerKey) {
			return v
		}
	}
	return ""
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}
