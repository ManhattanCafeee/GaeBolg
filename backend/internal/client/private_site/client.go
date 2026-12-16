// Package private_site provides a standalone, configurable REST client for an enterprise
// private website's internal order and after-sale APIs.
// It intentionally avoids importing internal/db so unit tests run completely offline.
package private_site

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"resty.dev/v3"
)

const (
	DefaultAuthHeader = "Authorization"
	DefaultAuthScheme = "Bearer"
	DefaultOrdersPath = "/internal/v1/orders"
	DefaultRefundPath = "/internal/v1/refunds"
	DefaultQPSLimit   = 10
	DefaultTimeout    = 15 * time.Second
	DefaultMaxRetries = 3

	AmountUnitYuan = "yuan"
	AmountUnitCent = "cent"
)

// Config configures a private-site internal REST API client.
type Config struct {
	BaseURL          string
	AuthHeader       string
	AuthScheme       string
	APIToken         string
	SellerID         string
	OrdersPath       string
	OrderDetailPath  string
	RefundsPath      string
	RefundDetailPath string
	AmountUnit       string        // "yuan" (default) or "cent"
	QPSLimit         int           // <=0 disables QPS spacing when <0; 0 uses DefaultQPSLimit
	Timeout          time.Duration // <=0 uses DefaultTimeout
	MaxRetries       int           // <=0 uses DefaultMaxRetries
	RetryBaseDelay   time.Duration // overridable in tests
	HTTPClient       *http.Client  // optional custom transport for tests
}

// APIError represents an HTTP or application-level error returned by the private-site API.
type APIError struct {
	Endpoint   string
	HTTPStatus int
	Code       int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("private_site api error [%s] http=%d code=%d msg=%s", e.Endpoint, e.HTTPStatus, e.Code, e.Message)
}

// IsRetryable reports whether a failed call should be retried with backoff.
func (e *APIError) IsRetryable() bool {
	if e == nil {
		return false
	}
	return e.HTTPStatus >= 500 || e.HTTPStatus == http.StatusTooManyRequests
}

type qpsLimiter struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
}

func newQPSLimiter(qps int) *qpsLimiter {
	if qps <= 0 {
		return nil
	}
	return &qpsLimiter{interval: time.Second / time.Duration(qps)}
}

func (l *qpsLimiter) Wait(ctx context.Context) error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	now := time.Now()
	waitUntil := l.next
	if waitUntil.Before(now) {
		waitUntil = now
	}
	l.next = waitUntil.Add(l.interval)
	l.mu.Unlock()

	delay := time.Until(waitUntil)
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Client calls the enterprise private-site internal REST API with auth headers, QPS spacing, and retry.
type Client struct {
	cfg     Config
	http    *resty.Client
	limiter *qpsLimiter
}

// NewClient constructs a Client with safe defaults applied.
func NewClient(cfg Config) *Client {
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	authHeaderProvided := strings.TrimSpace(cfg.AuthHeader) != ""
	if !authHeaderProvided {
		cfg.AuthHeader = DefaultAuthHeader
		if strings.TrimSpace(cfg.AuthScheme) == "" {
			cfg.AuthScheme = DefaultAuthScheme
		}
	}
	cfg.AuthScheme = strings.TrimSpace(cfg.AuthScheme)
	cfg.APIToken = strings.TrimSpace(cfg.APIToken)
	if strings.TrimSpace(cfg.SellerID) == "" {
		cfg.SellerID = "default"
	}
	if strings.TrimSpace(cfg.OrdersPath) == "" {
		cfg.OrdersPath = DefaultOrdersPath
	}
	cfg.OrderDetailPath = strings.TrimSpace(cfg.OrderDetailPath)
	if strings.TrimSpace(cfg.RefundsPath) == "" {
		cfg.RefundsPath = DefaultRefundPath
	}
	cfg.RefundDetailPath = strings.TrimSpace(cfg.RefundDetailPath)
	if strings.ToLower(strings.TrimSpace(cfg.AmountUnit)) == AmountUnitCent {
		cfg.AmountUnit = AmountUnitCent
	} else {
		cfg.AmountUnit = AmountUnitYuan
	}
	if cfg.QPSLimit == 0 {
		cfg.QPSLimit = DefaultQPSLimit
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = DefaultMaxRetries
	}
	if cfg.RetryBaseDelay <= 0 {
		cfg.RetryBaseDelay = 200 * time.Millisecond
	}

	var rc *resty.Client
	if cfg.HTTPClient != nil {
		rc = resty.NewWithClient(cfg.HTTPClient)
	} else {
		rc = resty.New()
	}
	rc.SetTimeout(cfg.Timeout)

	var lim *qpsLimiter
	if cfg.QPSLimit > 0 {
		lim = newQPSLimiter(cfg.QPSLimit)
	}

	return &Client{
		cfg:     cfg,
		http:    rc,
		limiter: lim,
	}
}

// Config returns a copy of the resolved client config.
func (c *Client) Config() Config {
	return c.cfg
}

// HasOrderDetailEndpoint reports whether a separate order detail path is configured.
func (c *Client) HasOrderDetailEndpoint() bool {
	return c.cfg.OrderDetailPath != ""
}

// HasRefundDetailEndpoint reports whether a separate refund detail path is configured.
func (c *Client) HasRefundDetailEndpoint() bool {
	return c.cfg.RefundDetailPath != ""
}

func (c *Client) authHeaderValue() string {
	if c.cfg.APIToken == "" {
		return ""
	}
	if c.cfg.AuthScheme != "" {
		return c.cfg.AuthScheme + " " + c.cfg.APIToken
	}
	return c.cfg.APIToken
}

func (c *Client) buildURL(endpointPath string, query map[string]string) string {
	p := strings.TrimSpace(endpointPath)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	full := c.cfg.BaseURL + p
	if len(query) == 0 {
		return full
	}
	q := url.Values{}
	for k, v := range query {
		if v != "" {
			q.Set(k, v)
		}
	}
	if encoded := q.Encode(); encoded != "" {
		return full + "?" + encoded
	}
	return full
}

func formatDetailPath(template, id string) string {
	escaped := url.PathEscape(strings.TrimSpace(id))
	if strings.Contains(template, "{id}") {
		return strings.ReplaceAll(template, "{id}", escaped)
	}
	return strings.TrimRight(template, "/") + "/" + escaped
}

// GetJSON invokes a GET endpoint with auth, QPS spacing, and retry, unwrapping optional standard envelopes.
func (c *Client) GetJSON(ctx context.Context, endpointPath string, query map[string]string, out any) (json.RawMessage, error) {
	if c.cfg.BaseURL == "" {
		return nil, fmt.Errorf("private_site client missing base_url")
	}

	var lastErr error
	attempts := c.cfg.MaxRetries + 1
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			backoff := c.cfg.RetryBaseDelay * time.Duration(1<<uint(attempt-1))
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}

		if err := c.limiter.Wait(ctx); err != nil {
			return nil, err
		}

		raw, err := c.getOnce(ctx, endpointPath, query, out)
		if err == nil {
			return raw, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) && !apiErr.IsRetryable() {
			return nil, err
		}
	}
	return nil, lastErr
}

func (c *Client) getOnce(ctx context.Context, endpointPath string, query map[string]string, out any) (json.RawMessage, error) {
	req := c.http.R().
		SetContext(ctx).
		SetHeader("Accept", "application/json")
	if v := c.authHeaderValue(); v != "" {
		req.SetHeader(c.cfg.AuthHeader, v)
	}

	fullURL := c.buildURL(endpointPath, query)
	resp, err := req.Get(fullURL)
	if err != nil {
		return nil, fmt.Errorf("private_site http get [%s]: %w", endpointPath, err)
	}

	status := resp.StatusCode()
	body := bytes.TrimSpace(resp.Bytes())
	if status < 200 || status >= 300 {
		return nil, &APIError{
			Endpoint:   endpointPath,
			HTTPStatus: status,
			Message:    truncateString(string(body), 256),
		}
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("private_site empty response body [%s]", endpointPath)
	}

	payload, err := unwrapEnvelope(endpointPath, status, body)
	if err != nil {
		return nil, err
	}
	if out != nil && len(payload) > 0 && string(payload) != "null" {
		if err := json.Unmarshal(payload, out); err != nil {
			return nil, fmt.Errorf("private_site decode payload [%s]: %w", endpointPath, err)
		}
	}
	return payload, nil
}

// unwrapEnvelope transparently handles both standard wrapped responses
// ({"code":0,"success":true,"data":{...}}) and flat direct JSON payloads.
func unwrapEnvelope(endpoint string, httpStatus int, body []byte) (json.RawMessage, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, fmt.Errorf("private_site invalid json [%s]: %w", endpoint, err)
	}

	dataRaw, hasData := top["data"]
	_, hasCode := top["code"]
	_, hasSuccess := top["success"]
	if !hasData && !hasCode && !hasSuccess {
		return json.RawMessage(body), nil
	}

	var code int
	if hasCode {
		var codeVal FlexInt
		if err := json.Unmarshal(top["code"], &codeVal); err == nil {
			code = int(codeVal)
		}
	}
	success := true
	if hasSuccess {
		var s bool
		if err := json.Unmarshal(top["success"], &s); err == nil {
			success = s
		}
	}
	if !success || (hasCode && code != 0) {
		msg := extractStringField(top, "message", "msg", "error_msg", "error")
		return nil, &APIError{
			Endpoint:   endpoint,
			HTTPStatus: httpStatus,
			Code:       code,
			Message:    msg,
		}
	}
	if hasData {
		return dataRaw, nil
	}
	return json.RawMessage(body), nil
}

func extractStringField(m map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || len(raw) == 0 {
			continue
		}
		var s string
		if err := json.Unmarshal(raw, &s); err == nil && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func truncateString(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

// ListOrders fetches one page of private-site orders in [start, end] for timeType ("created" or "updated").
func (c *Client) ListOrders(ctx context.Context, req ListRequest) (*OrderListResp, error) {
	q := buildListQuery(req)
	var resp OrderListResp
	if _, err := c.GetJSON(ctx, c.cfg.OrdersPath, q, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetOrderDetail fetches a single order by ID when order_detail_path is configured.
func (c *Client) GetOrderDetail(ctx context.Context, orderID string) (*Order, json.RawMessage, error) {
	if !c.HasOrderDetailEndpoint() {
		return nil, nil, fmt.Errorf("private_site order_detail_path is not configured")
	}
	path := formatDetailPath(c.cfg.OrderDetailPath, orderID)
	var ord Order
	raw, err := c.GetJSON(ctx, path, nil, &ord)
	if err != nil {
		return nil, nil, err
	}
	ord.RawJSON = raw
	return &ord, raw, nil
}

// ListRefunds fetches one page of private-site refunds in [start, end] for timeType ("created" or "updated").
func (c *Client) ListRefunds(ctx context.Context, req ListRequest) (*RefundListResp, error) {
	q := buildListQuery(req)
	var resp RefundListResp
	if _, err := c.GetJSON(ctx, c.cfg.RefundsPath, q, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetRefundDetail fetches a single refund by ID when refund_detail_path is configured.
func (c *Client) GetRefundDetail(ctx context.Context, refundID string) (*Refund, json.RawMessage, error) {
	if !c.HasRefundDetailEndpoint() {
		return nil, nil, fmt.Errorf("private_site refund_detail_path is not configured")
	}
	path := formatDetailPath(c.cfg.RefundDetailPath, refundID)
	var rf Refund
	raw, err := c.GetJSON(ctx, path, nil, &rf)
	if err != nil {
		return nil, nil, err
	}
	rf.RawJSON = raw
	return &rf, raw, nil
}

func buildListQuery(req ListRequest) map[string]string {
	page := req.Page
	if page <= 0 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 100
	}
	timeType := strings.TrimSpace(req.TimeType)
	if timeType == "" {
		timeType = "updated"
	}
	q := map[string]string{
		"time_type":  timeType,
		"start_time": req.StartTime.Format(time.RFC3339),
		"end_time":   req.EndTime.Format(time.RFC3339),
		"page":       strconv.Itoa(page),
		"page_size":  strconv.Itoa(pageSize),
	}
	if strings.TrimSpace(req.SellerID) != "" {
		q["seller_id"] = strings.TrimSpace(req.SellerID)
	}
	return q
}
