package xhs

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"
)

const (
	MethodGetAccessToken = "oauth.getAccessToken"
	MethodRefreshToken   = "oauth.refreshToken"

	DefaultAuthBaseURL = "https://ark.xiaohongshu.com/ark/authorization"
	SandboxAuthBaseURL = "https://ark.sit.xiaohongshu.com/ark/authorization"

	// Official Xiaohongshu OAuth2 refresh rule:
	// Refreshing when remaining accessToken lifetime > 30 minutes returns unchanged tokens.
	// Only refresh when remaining lifetime <= 30 minutes or already expired.
	TokenRefreshWindow    = 30 * time.Minute
	RefreshTokenWarnAhead = 48 * time.Hour
	TokenLockTTL          = 30 * time.Second
	TokenLockKeyPrefix    = "xhs:token:lock:"
)

var (
	ErrTokenNotFound       = errors.New("xhs token record not found")
	ErrRefreshTokenExpired = errors.New("xhs refresh token expired; manual re-authorization required")
	ErrTokenRefreshContend = errors.New("xhs token refresh locked by another worker")
	ErrTokenRecordInactive = errors.New("xhs token record is not active")
)

// TokenRecord represents decrypted OAuth2 credentials for one Xiaohongshu merchant shop.
type TokenRecord struct {
	SellerID              string
	SellerName            string
	AppID                 string
	AccessToken           string
	AccessTokenExpiresAt  time.Time
	RefreshToken          string
	RefreshTokenExpiresAt time.Time
	Status                string
	LastRefreshAt         *time.Time
}

// TokenStore abstracts persistence of Xiaohongshu shop OAuth credentials.
type TokenStore interface {
	GetToken(ctx context.Context, sellerID string) (*TokenRecord, error)
	SaveToken(ctx context.Context, rec *TokenRecord) error
	MarkStatus(ctx context.Context, sellerID, status, errMsg string) error
	ListActiveTokens(ctx context.Context) ([]TokenRecord, error)
}

// DistLocker abstracts a distributed mutex (e.g. Redis SETNX + Lua release).
type DistLocker interface {
	TryLock(ctx context.Context, key string, ttl time.Duration) (unlock func(context.Context) error, acquired bool, err error)
}

// OAuthTokenResp maps the response payload of oauth.getAccessToken and oauth.refreshToken.
type OAuthTokenResp struct {
	AccessToken           string `json:"accessToken"`
	AccessTokenExpiresAt  int64  `json:"accessTokenExpiresAt"` // milliseconds
	RefreshToken          string `json:"refreshToken"`
	RefreshTokenExpiresAt int64  `json:"refreshTokenExpiresAt"` // milliseconds
	SellerID              string `json:"sellerId"`
	SellerName            string `json:"sellerName"`
}

// BuildAuthURL constructs the Xiaohongshu self-developed app merchant OAuth2 authorization URL.
// It automatically selects the sandbox authorization host when gateway points to ark.sit.xiaohongshu.com.
func BuildAuthURL(gateway, appID, redirectURI, state string) (string, error) {
	appID = strings.TrimSpace(appID)
	redirectURI = strings.TrimSpace(redirectURI)
	if appID == "" {
		return "", fmt.Errorf("xhs appId is required")
	}
	if redirectURI == "" {
		return "", fmt.Errorf("xhs redirectUri is required")
	}
	baseURL := DefaultAuthBaseURL
	if strings.Contains(strings.ToLower(strings.TrimSpace(gateway)), "ark.sit.xiaohongshu.com") {
		baseURL = SandboxAuthBaseURL
	}
	q := url.Values{}
	q.Set("appId", appID)
	q.Set("redirectUri", redirectURI)
	if st := strings.TrimSpace(state); st != "" {
		q.Set("state", st)
	}
	return baseURL + "?" + q.Encode(), nil
}

// ExchangeCode exchanges a merchant OAuth2 callback code (TTL 10 min) for access & refresh tokens.
func (c *Client) ExchangeCode(ctx context.Context, code string) (*OAuthTokenResp, error) {
	if code == "" {
		return nil, fmt.Errorf("xhs oauth code is required")
	}
	var resp OAuthTokenResp
	if _, err := c.Call(ctx, MethodGetAccessToken, "", map[string]any{"code": code}, &resp); err != nil {
		return nil, err
	}
	if resp.AccessToken == "" || resp.SellerID == "" {
		return nil, fmt.Errorf("xhs oauth.getAccessToken returned incomplete payload (sellerId=%q)", resp.SellerID)
	}
	return &resp, nil
}

// RefreshToken calls oauth.refreshToken to rotate tokens when accessToken has <= 30 min remaining or is expired.
func (c *Client) RefreshToken(ctx context.Context, refreshToken string) (*OAuthTokenResp, error) {
	if refreshToken == "" {
		return nil, fmt.Errorf("xhs refresh token is required")
	}
	var resp OAuthTokenResp
	if _, err := c.Call(ctx, MethodRefreshToken, "", map[string]any{"refreshToken": refreshToken}, &resp); err != nil {
		return nil, err
	}
	if resp.AccessToken == "" {
		return nil, fmt.Errorf("xhs oauth.refreshToken returned empty accessToken")
	}
	return &resp, nil
}

// TokenManager coordinates token retrieval, 30-minute refresh gating, and distributed lock double-checking.
type TokenManager struct {
	client *Client
	store  TokenStore
	locker DistLocker
	now    func() time.Time
}

// NewTokenManager creates a TokenManager. locker may be nil in single-process tests (no distributed locking).
func NewTokenManager(client *Client, store TokenStore, locker DistLocker) *TokenManager {
	nowFn := time.Now
	if client != nil && client.cfg.NowFunc != nil {
		nowFn = client.cfg.NowFunc
	}
	return &TokenManager{
		client: client,
		store:  store,
		locker: locker,
		now:    nowFn,
	}
}

// ExchangeAndSave exchanges a callback code and persists the resulting token record.
func (tm *TokenManager) ExchangeAndSave(ctx context.Context, code string) (*TokenRecord, error) {
	resp, err := tm.client.ExchangeCode(ctx, code)
	if err != nil {
		return nil, err
	}
	now := tm.now()
	rec := &TokenRecord{
		SellerID:              resp.SellerID,
		SellerName:            resp.SellerName,
		AppID:                 tm.client.cfg.AppID,
		AccessToken:           resp.AccessToken,
		AccessTokenExpiresAt:  unixMsToTime(resp.AccessTokenExpiresAt),
		RefreshToken:          resp.RefreshToken,
		RefreshTokenExpiresAt: unixMsToTime(resp.RefreshTokenExpiresAt),
		Status:                "active",
		LastRefreshAt:         &now,
	}
	if err := tm.store.SaveToken(ctx, rec); err != nil {
		return nil, fmt.Errorf("save exchanged xhs token: %w", err)
	}
	return rec, nil
}

// GetValidAccessToken returns a usable accessToken for sellerID, refreshing automatically when <= 30 min remain.
func (tm *TokenManager) GetValidAccessToken(ctx context.Context, sellerID string) (string, error) {
	rec, err := tm.store.GetToken(ctx, sellerID)
	if err != nil {
		return "", err
	}
	if rec == nil {
		return "", ErrTokenNotFound
	}
	if rec.Status != "" && rec.Status != "active" {
		return "", fmt.Errorf("%w: seller=%s status=%s", ErrTokenRecordInactive, sellerID, rec.Status)
	}

	now := tm.now()
	if rec.AccessToken != "" && rec.AccessTokenExpiresAt.Sub(now) > TokenRefreshWindow {
		tm.warnIfRefreshExpiring(rec, now)
		return rec.AccessToken, nil
	}

	refreshed, err := tm.refreshLocked(ctx, sellerID, false)
	if err != nil {
		return "", err
	}
	return refreshed.AccessToken, nil
}

// ForceRefresh refreshes the shop token regardless of local expiry timestamp (used after an upstream token-expired error).
func (tm *TokenManager) ForceRefresh(ctx context.Context, sellerID string) (*TokenRecord, error) {
	return tm.refreshLocked(ctx, sellerID, true)
}

// EnsureFreshAll checks all active shops and proactively refreshes any token within the 30-minute window.
func (tm *TokenManager) EnsureFreshAll(ctx context.Context) error {
	tokens, err := tm.store.ListActiveTokens(ctx)
	if err != nil {
		return fmt.Errorf("list active xhs tokens: %w", err)
	}
	var firstErr error
	now := tm.now()
	for _, rec := range tokens {
		tm.warnIfRefreshExpiring(&rec, now)
		if rec.AccessTokenExpiresAt.Sub(now) <= TokenRefreshWindow {
			if _, err := tm.refreshLocked(ctx, rec.SellerID, false); err != nil {
				log.Printf("[xhs][token] refresh failed for seller=%s: %v", rec.SellerID, err)
				if firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	return firstErr
}

func (tm *TokenManager) refreshLocked(ctx context.Context, sellerID string, force bool) (*TokenRecord, error) {
	lockKey := TokenLockKeyPrefix + sellerID
	var unlock func(context.Context) error

	if tm.locker != nil {
		var acquired bool
		var err error
		for attempt := 0; attempt < 5; attempt++ {
			unlock, acquired, err = tm.locker.TryLock(ctx, lockKey, TokenLockTTL)
			if err != nil {
				return nil, fmt.Errorf("acquire token lock %s: %w", lockKey, err)
			}
			if acquired {
				break
			}
			timer := time.NewTimer(200 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
			if !force {
				latest, gerr := tm.store.GetToken(ctx, sellerID)
				if gerr == nil && latest != nil && latest.AccessToken != "" && latest.AccessTokenExpiresAt.Sub(tm.now()) > TokenRefreshWindow {
					return latest, nil
				}
			}
		}
		if !acquired {
			return nil, fmt.Errorf("%w: seller=%s", ErrTokenRefreshContend, sellerID)
		}
		defer func() {
			_ = unlock(context.Background())
		}()
	}

	// Double-check after acquiring lock so concurrent callers do not refresh twice.
	rec, err := tm.store.GetToken(ctx, sellerID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrTokenNotFound
	}
	now := tm.now()
	if !force && rec.AccessToken != "" && rec.AccessTokenExpiresAt.Sub(now) > TokenRefreshWindow {
		return rec, nil
	}

	if !rec.RefreshTokenExpiresAt.IsZero() && !rec.RefreshTokenExpiresAt.After(now) {
		_ = tm.store.MarkStatus(ctx, sellerID, "expired", ErrRefreshTokenExpired.Error())
		return nil, fmt.Errorf("%w: seller=%s expired_at=%s", ErrRefreshTokenExpired, sellerID, rec.RefreshTokenExpiresAt.Format(time.RFC3339))
	}
	tm.warnIfRefreshExpiring(rec, now)

	resp, err := tm.client.RefreshToken(ctx, rec.RefreshToken)
	if err != nil {
		_ = tm.store.MarkStatus(ctx, sellerID, "active", err.Error())
		return nil, fmt.Errorf("xhs refresh token seller=%s: %w", sellerID, err)
	}

	refreshedAt := tm.now()
	updated := &TokenRecord{
		SellerID:              firstNonEmpty(resp.SellerID, rec.SellerID),
		SellerName:            firstNonEmpty(resp.SellerName, rec.SellerName),
		AppID:                 firstNonEmpty(tm.client.cfg.AppID, rec.AppID),
		AccessToken:           resp.AccessToken,
		AccessTokenExpiresAt:  unixMsToTime(resp.AccessTokenExpiresAt),
		RefreshToken:          firstNonEmpty(resp.RefreshToken, rec.RefreshToken),
		RefreshTokenExpiresAt: unixMsToTime(resp.RefreshTokenExpiresAt),
		Status:                "active",
		LastRefreshAt:         &refreshedAt,
	}
	if updated.RefreshTokenExpiresAt.IsZero() {
		updated.RefreshTokenExpiresAt = rec.RefreshTokenExpiresAt
	}
	if err := tm.store.SaveToken(ctx, updated); err != nil {
		return nil, fmt.Errorf("persist refreshed xhs token seller=%s: %w", sellerID, err)
	}
	return updated, nil
}

func (tm *TokenManager) warnIfRefreshExpiring(rec *TokenRecord, now time.Time) {
	if rec == nil || rec.RefreshTokenExpiresAt.IsZero() {
		return
	}
	rem := rec.RefreshTokenExpiresAt.Sub(now)
	if rem > 0 && rem <= RefreshTokenWarnAhead {
		log.Printf("[xhs][token][WARN] refreshToken for seller=%s (%s) expires in %s; prepare manual re-authorization",
			rec.SellerID, rec.SellerName, rem.Round(time.Minute))
	}
}

func unixMsToTime(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	if ms < 1e12 {
		return time.Unix(ms, 0)
	}
	return time.UnixMilli(ms)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
