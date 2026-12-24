// Package xhs provides a standalone client for the Xiaohongshu Open Platform (v2.0 OAuth2 common_controller).
// It intentionally avoids importing internal/db so unit tests run completely offline.
package xhs

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"resty.dev/v3"
)

const (
	DefaultGateway    = "https://ark.xiaohongshu.com/ark/open_api/v3/common_controller"
	DefaultVersion    = "2.0"
	DefaultQPSLimit   = 5
	DefaultTimeout    = 15 * time.Second
	DefaultMaxRetries = 3

	TimeUnitMS = "ms"
	TimeUnitS  = "s"

	AmountUnitYuan = "yuan"
	AmountUnitCent = "cent"
)

// Config configures a Xiaohongshu Open Platform client instance.
type Config struct {
	Gateway              string
	AppID                string
	AppSecret            string
	RedirectURI          string
	Version              string
	QPSLimit             int
	Timeout              time.Duration
	MaxRetries           int
	RetryBaseDelay       time.Duration // overridable in tests
	AfterSaleTimeUnit    string        // "ms" (default) or "s"
	RefundAmountUnit     string        // "yuan" (default) or "cent"
	ProductListMethod    string        // optional method override (default product.getDetailItemList)
	SettlementBillMethod string        // optional method override (default finance.getMonthSettleBillUrl)
	CpsDetailMethod      string        // optional method override (default order.getCpsUserSettleDetail)
	AllowInsecureBillURL bool          // test-only override for httptest http:// download URLs
	HTTPClient           *http.Client  // optional custom transport for tests
	NowFunc              func() time.Time
}

// APIError represents an error returned by Xiaohongshu's common_controller gateway.
type APIError struct {
	Method     string
	HTTPStatus int
	Code       int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("xhs api error [%s] http=%d code=%d msg=%s", e.Method, e.HTTPStatus, e.Code, e.Message)
}

// IsTokenExpired reports whether the platform error indicates an expired or invalid accessToken.
func (e *APIError) IsTokenExpired() bool {
	if e == nil {
		return false
	}
	switch e.Code {
	case -100001, -100002, -100003, -100004, 100001, 100002, 100003, 100004, -2000401, 401:
		return true
	}
	lower := strings.ToLower(e.Message)
	return strings.Contains(lower, "token") && (strings.Contains(lower, "expire") || strings.Contains(lower, "invalid") || strings.Contains(lower, "过期") || strings.Contains(lower, "失效"))
}

// IsRateLimited reports whether the error indicates rate limiting / throttling.
func (e *APIError) IsRateLimited() bool {
	if e == nil {
		return false
	}
	if e.HTTPStatus == http.StatusTooManyRequests {
		return true
	}
	lower := strings.ToLower(e.Message)
	return strings.Contains(lower, "limit") || strings.Contains(lower, "限流") || strings.Contains(lower, "频率")
}

// IsRetryable reports whether a failed call should be retried with backoff.
func (e *APIError) IsRetryable() bool {
	if e == nil {
		return false
	}
	if e.HTTPStatus >= 500 || e.HTTPStatus == http.StatusTooManyRequests {
		return true
	}
	if e.IsRateLimited() {
		return true
	}
	// -2000500 is Xiaohongshu's documented transient system call error.
	return e.Code == -2000500 || e.Code == -1
}

// Envelope models the standard outer response wrapper from Xiaohongshu common_controller.
type Envelope struct {
	ErrorCode int             `json:"error_code"`
	ErrorMsg  string          `json:"error_msg"`
	Msg       string          `json:"msg"`
	Success   bool            `json:"success"`
	Data      json.RawMessage `json:"data"`
}

// qpsLimiter enforces a minimum spacing between requests without spawning background goroutines.
type qpsLimiter struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
}

func newQPSLimiter(qps int) *qpsLimiter {
	if qps <= 0 {
		return nil
	}
	return &qpsLimiter{
		interval: time.Second / time.Duration(qps),
	}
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

// Client calls Xiaohongshu Open Platform APIs with signing, rate limiting, and retry.
type Client struct {
	cfg     Config
	http    *resty.Client
	limiter *qpsLimiter
}

// NewClient constructs a Client with safe defaults applied.
func NewClient(cfg Config) *Client {
	if strings.TrimSpace(cfg.Gateway) == "" {
		cfg.Gateway = DefaultGateway
	}
	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = DefaultVersion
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
	if cfg.AfterSaleTimeUnit == "" {
		cfg.AfterSaleTimeUnit = TimeUnitMS
	}
	if cfg.RefundAmountUnit == "" {
		cfg.RefundAmountUnit = AmountUnitYuan
	}
	if cfg.NowFunc == nil {
		cfg.NowFunc = time.Now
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

// Sign computes the Xiaohongshu OAuth2 v2.0 MD5 signature:
//
//	raw  = "{method}?appId={appId}&timestamp={timestamp}&version={version}{appSecret}"
//	sign = lowercase hex(md5(raw))
//
// Note: accessToken is intentionally excluded from the signature per official docs.
func Sign(method, appID, timestamp, version, appSecret string) string {
	raw := method + "?appId=" + appID + "&timestamp=" + timestamp + "&version=" + version + appSecret
	sum := md5.Sum([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Call invokes a Xiaohongshu common_controller method, decoding response.data into out (if non-nil)
// and returning the raw response.data JSON for audit retention.
func (c *Client) Call(ctx context.Context, method, accessToken string, bizParams map[string]any, out any) (json.RawMessage, error) {
	if c.cfg.AppID == "" || c.cfg.AppSecret == "" {
		return nil, fmt.Errorf("xhs client missing appId or appSecret")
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

		rawData, err := c.callOnce(ctx, method, accessToken, bizParams, out)
		if err == nil {
			return rawData, nil
		}
		lastErr = err

		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			if !apiErr.IsRetryable() {
				return nil, err
			}
		}
	}
	return nil, lastErr
}

func (c *Client) callOnce(ctx context.Context, method, accessToken string, bizParams map[string]any, out any) (json.RawMessage, error) {
	ts := strconv.FormatInt(c.cfg.NowFunc().Unix(), 10)
	sig := Sign(method, c.cfg.AppID, ts, c.cfg.Version, c.cfg.AppSecret)

	payload := make(map[string]any, len(bizParams)+6)
	for k, v := range bizParams {
		payload[k] = v
	}
	payload["appId"] = c.cfg.AppID
	payload["timestamp"] = ts
	payload["version"] = c.cfg.Version
	payload["method"] = method
	payload["sign"] = sig
	if accessToken != "" {
		payload["accessToken"] = accessToken
	}

	resp, err := c.http.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json;charset=utf-8").
		SetBody(payload).
		Post(c.cfg.Gateway)
	if err != nil {
		return nil, fmt.Errorf("xhs http call [%s]: %w", method, err)
	}

	statusCode := resp.StatusCode()
	bodyBytes := resp.Bytes()
	if statusCode < 200 || statusCode >= 300 {
		return nil, &APIError{
			Method:     method,
			HTTPStatus: statusCode,
			Message:    strings.TrimSpace(string(bodyBytes)),
		}
	}

	var env Envelope
	if err := json.Unmarshal(bodyBytes, &env); err != nil {
		return nil, fmt.Errorf("xhs decode envelope [%s]: %w (body=%s)", method, err, truncateStr(string(bodyBytes), 256))
	}

	if !env.Success || env.ErrorCode != 0 {
		msg := env.ErrorMsg
		if msg == "" {
			msg = env.Msg
		}
		return nil, &APIError{
			Method:     method,
			HTTPStatus: statusCode,
			Code:       env.ErrorCode,
			Message:    msg,
		}
	}

	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return nil, fmt.Errorf("xhs decode data [%s]: %w", method, err)
		}
	}
	return env.Data, nil
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
