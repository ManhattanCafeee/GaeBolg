// Package tests — integration tests for Web_Repo.Feat_ManhattanCafeee API.
//
// These tests require a running server. Configure via env vars:
//
//	BASE_URL   — default http://127.0.0.1:8000
//	ADMIN_USER — default admin
//	ADMIN_PASS — default 123456
//
// Run: go test -v ./tests/ -timeout 120s
package tests

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	baseURL   = env("BASE_URL", "http://127.0.0.1:8000")
	adminUser = env("ADMIN_USER", "admin")
	adminPass = env("ADMIN_PASS", "123456")
	api       = "/root/api/v1"
	hc        = &http.Client{Timeout: 10 * time.Second}
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// ─── helpers ──────────────────────────────────────────────────

type response struct {
	status int
	body   []byte
}

func (r response) json() map[string]any {
	var m map[string]any
	json.Unmarshal(r.body, &m)
	return m
}

func (r response) arr() []any {
	var a []any
	json.Unmarshal(r.body, &a)
	return a
}

func (r response) str(key string) string {
	m := r.json()
	v, _ := m[key].(string)
	return v
}

func (r response) flt(key string) float64 {
	m := r.json()
	v, _ := m[key].(float64)
	return v
}

func req(method, path string, body any, token string) response {
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, baseURL+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return response{status: 0, body: []byte(fmt.Sprintf(`{"error":%q}`, err.Error()))}
	}
	defer resp.Body.Close()
	var rbuf bytes.Buffer
	rbuf.ReadFrom(resp.Body)
	return response{status: resp.StatusCode, body: rbuf.Bytes()}
}

func signin(t *testing.T) string {
	t.Helper()
	r := req("POST", api+"/auth/signin", map[string]string{
		"username": adminUser,
		"password": adminPass,
	}, "")
	if r.status != 200 {
		t.Fatalf("signin failed: %d %s", r.status, r.body)
	}
	tok := r.str("token")
	if tok == "" {
		t.Fatal("signin returned no token")
	}
	return tok
}

func mustOK(t *testing.T, label string, r response) {
	t.Helper()
	if r.status < 200 || r.status >= 300 {
		t.Errorf("[%s] HTTP %d: %s", label, r.status, r.body)
		return
	}
	// Check it looks like valid data
	m := r.json()
	if c, has := m["code"]; has {
		if s, ok := c.(string); ok && len(s) > 0 && s[0] == 'e' {
			t.Errorf("[%s] got error code: %v", label, c)
		}
	}
}

func must404(t *testing.T, label string, r response) {
	t.Helper()
	if r.status != 404 {
		t.Errorf("[%s] expected 404, got %d: %s", label, r.status, r.body)
	}
}

func must400(t *testing.T, label string, r response) {
	t.Helper()
	if r.status != 400 {
		t.Errorf("[%s] expected 400, got %d: %s", label, r.status, r.body)
	}
}

func must401(t *testing.T, label string, r response) {
	t.Helper()
	if r.status != 401 {
		t.Errorf("[%s] expected 401, got %d: %s", label, r.status, r.body)
	}
}

// ─── tests ────────────────────────────────────────────────────

func TestAuth(t *testing.T) {
	t.Run("signin ok", func(t *testing.T) {
		r := req("POST", api+"/auth/signin", map[string]string{
			"username": adminUser,
			"password": adminPass,
		}, "")
		if r.status != 200 {
			t.Fatalf("expected 200, got %d: %s", r.status, r.body)
		}
		if r.str("token") == "" {
			t.Fatal("token is empty")
		}
	})

	t.Run("signin bad credentials", func(t *testing.T) {
		r := req("POST", api+"/auth/signin", map[string]string{
			"username": "bad",
			"password": "bad",
		}, "")
		if r.status != 401 && r.status != 400 {
			t.Errorf("expected 4xx, got %d: %s", r.status, r.body)
		}
	})

	t.Run("me with token", func(t *testing.T) {
		tok := signin(t)
		r := req("GET", api+"/auth/me", nil, tok)
		mustOK(t, "me", r)
	})

	t.Run("me without token returns 401", func(t *testing.T) {
		r := req("GET", api+"/auth/me", nil, "")
		must401(t, "me no token", r)
	})

	t.Run("logout", func(t *testing.T) {
		tok := signin(t)
		r := req("POST", api+"/auth/logout", nil, tok)
		mustOK(t, "logout", r)
	})
}

func TestStoreCRUD(t *testing.T) {
	tok := signin(t)

	var id float64

	t.Run("create", func(t *testing.T) {
		r := req("POST", api+"/store", map[string]string{
			"name":   fmt.Sprintf("Test Store_%d", time.Now().UnixMilli()),
			"code":   "TSTORE01",
			"status": "normal",
		}, tok)
		mustOK(t, "create store", r)
		id = r.flt("id")
		if id == 0 {
			t.Fatal("expected non-zero id")
		}
	})

	t.Run("duplicate code returns 409", func(t *testing.T) {
		r := req("POST", api+"/store", map[string]string{
			"name":   fmt.Sprintf("Duplicate Store_%d", time.Now().UnixMilli()),
			"code":   "TSTORE01",
			"status": "normal",
		}, tok)
		if r.status != 409 {
			t.Errorf("expected 409, got %d: %s", r.status, r.body)
		}
	})

	t.Run("list", func(t *testing.T) {
		r := req("GET", api+"/store", nil, tok)
		mustOK(t, "list stores", r)
	})

	t.Run("get", func(t *testing.T) {
		r := req("GET", api+fmt.Sprintf("/store/%.0f", id), nil, tok)
		mustOK(t, "get store", r)
	})

	t.Run("update", func(t *testing.T) {
		r := req("PUT", api+fmt.Sprintf("/store/%.0f", id), map[string]any{
			"name":   fmt.Sprintf("Store Renamed_%d", time.Now().UnixMilli()),
			"code":   "TSTORE01",
			"status": "normal",
		}, tok)
		mustOK(t, "update store", r)
	})

	t.Run("toggle status", func(t *testing.T) {
		r := req("PATCH", api+fmt.Sprintf("/store/%.0f/status", id), map[string]string{
			"status": "disable",
		}, tok)
		mustOK(t, "toggle store status", r)
		r = req("PATCH", api+fmt.Sprintf("/store/%.0f/status", id), map[string]string{
			"status": "normal",
		}, tok)
		mustOK(t, "restore store status", r)
	})

	t.Run("delete", func(t *testing.T) {
		r := req("DELETE", api+fmt.Sprintf("/store/%.0f", id), nil, tok)
		mustOK(t, "delete store", r)
	})
}

func TestAdminCRUD(t *testing.T) {
	tok := signin(t)

	t.Run("list", func(t *testing.T) {
		r := req("GET", api+"/sys-user?page=1&size=10", nil, tok)
		mustOK(t, "list admins", r)
	})

	t.Run("get", func(t *testing.T) {
		r := req("GET", api+"/sys-user/1", nil, tok)
		mustOK(t, "get admin", r)
	})

	var id float64

	t.Run("create", func(t *testing.T) {
		r := req("POST", api+"/sys-user", map[string]any{
			"username": fmt.Sprintf("t%07d", time.Now().Unix()%10000000),
			"password": "test1234",
		}, tok)
		mustOK(t, "create admin", r)
		id = r.flt("id")
		if id == 0 {
			t.Fatal("expected non-zero id")
		}
	})

	t.Run("update", func(t *testing.T) {
		if id == 0 {
			t.Skip("no admin created")
		}
		r := req("PUT", api+fmt.Sprintf("/sys-user/%.0f", id), map[string]any{
			"username": "updatedadmin",
			"password": "newpass123",
		}, tok)
		mustOK(t, "update admin", r)
	})

	t.Run("update without password", func(t *testing.T) {
		if id == 0 {
			t.Skip("no admin created")
		}
		r := req("PUT", api+fmt.Sprintf("/sys-user/%.0f", id), map[string]any{
			"username": "nopassupdate",
		}, tok)
		mustOK(t, "update admin without password", r)
		// password was not reset: the original password still works
		s := req("POST", api+"/auth/signin", map[string]string{
			"username": "nopassupdate",
			"password": "newpass123",
		}, "")
		mustOK(t, "signin with unchanged password", s)
	})

	t.Run("delete", func(t *testing.T) {
		if id == 0 {
			t.Skip("no admin created")
		}
		r := req("DELETE", api+fmt.Sprintf("/sys-user/%.0f", id), nil, tok)
		mustOK(t, "delete admin", r)
	})
}

func TestRolePermission(t *testing.T) {
	tok := signin(t)

	t.Run("list permissions", func(t *testing.T) {
		r := req("GET", api+"/permission", nil, tok)
		mustOK(t, "list permissions", r)
	})

	var roleID float64

	t.Run("create role", func(t *testing.T) {
		r := req("POST", api+"/role", map[string]string{
			"name": "Test Role",
			"slug": fmt.Sprintf("test_role_%d", time.Now().UnixMilli()),
		}, tok)
		mustOK(t, "create role", r)
		roleID = r.flt("id")
		if roleID == 0 {
			t.Fatal("expected non-zero id")
		}
	})

	t.Run("list roles", func(t *testing.T) {
		r := req("GET", api+"/role", nil, tok)
		mustOK(t, "list roles", r)
	})

	t.Run("get role", func(t *testing.T) {
		if roleID == 0 {
			t.Skip("no role created")
		}
		r := req("GET", api+fmt.Sprintf("/role/%.0f", roleID), nil, tok)
		mustOK(t, "get role", r)
	})

	t.Run("update role", func(t *testing.T) {
		if roleID == 0 {
			t.Skip("no role created")
		}
		r := req("PUT", api+fmt.Sprintf("/role/%.0f", roleID), map[string]string{
			"name": "Role Renamed",
			"slug": "renamed_role",
		}, tok)
		mustOK(t, "update role", r)
	})

	t.Run("delete role", func(t *testing.T) {
		if roleID == 0 {
			t.Skip("no role created")
		}
		r := req("DELETE", api+fmt.Sprintf("/role/%.0f", roleID), nil, tok)
		mustOK(t, "delete role", r)
	})
}

func TestPublicRate(t *testing.T) {
	r := req("GET", "/api/v1/rate/USD", nil, "")
	if r.status != 200 {
		t.Errorf("expected 200, got %d: %s", r.status, r.body)
	}
}

func TestUnauthorizedAccess(t *testing.T) {
	endpoints := []string{
		"/sys-user",
		"/store",
		"/media",
		"/permission",
		"/role",
		"/system-config",
		"/ip-ban",
		"/oss/ticket",
		"/xhs/shops",
		"/xhs/auth-url",
		"/sync/checkpoints",
		"/revenue-cfg/sku-mappings",
		"/revenue-cfg/refund-reasons",
		"/revenue-cfg/monthly-targets",
		"/open-clients",
	}
	for _, ep := range endpoints {
		t.Run(ep, func(t *testing.T) {
			r := req("GET", api+ep, nil, "")
			if r.status != 401 {
				t.Errorf("[%s] expected 401, got %d", ep, r.status)
			}
		})
	}
}

func TestNotFoundEndpoints(t *testing.T) {
	tok := signin(t)
	t.Run("nonexistent route", func(t *testing.T) {
		r := req("GET", api+"/nonexistent", nil, tok)
		if r.status < 400 {
			t.Errorf("expected 4xx for nonexistent route, got %d", r.status)
		}
	})
}

// ─── M4 integration tests: Revenue Config, XHS/Sync Admin, Open API M2M ───

func canonicalOpenQuery(rawQuery string) string {
	rawQuery = strings.TrimPrefix(strings.TrimSpace(rawQuery), "?")
	if rawQuery == "" {
		return ""
	}
	vals, err := url.ParseQuery(rawQuery)
	if err != nil || len(vals) == 0 {
		return ""
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	first := true
	for _, k := range keys {
		ek := url.QueryEscape(k)
		for _, v := range vals[k] {
			if !first {
				b.WriteByte('&')
			}
			first = false
			b.WriteString(ek)
			b.WriteByte('=')
			b.WriteString(url.QueryEscape(v))
		}
	}
	return b.String()
}

func openReq(method, pathWithQuery, appKey, appSecret, nonce string, ts int64) response {
	u, _ := url.Parse(baseURL + pathWithQuery)
	bodySum := sha256.Sum256(nil)
	tsStr := strconv.FormatInt(ts, 10)
	signing := strings.ToUpper(method) + "\n" + u.Path + "\n" + canonicalOpenQuery(u.RawQuery) + "\n" + tsStr + "\n" + nonce + "\n" + hex.EncodeToString(bodySum[:])
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write([]byte(signing))
	sig := hex.EncodeToString(mac.Sum(nil))

	httpReq, _ := http.NewRequest(method, baseURL+pathWithQuery, nil)
	httpReq.Header.Set("X-App-Key", appKey)
	httpReq.Header.Set("X-Timestamp", tsStr)
	httpReq.Header.Set("X-Nonce", nonce)
	httpReq.Header.Set("X-Signature", sig)

	resp, err := hc.Do(httpReq)
	if err != nil {
		return response{status: 0, body: []byte(fmt.Sprintf(`{"error":%q}`, err.Error()))}
	}
	defer resp.Body.Close()
	var rbuf bytes.Buffer
	rbuf.ReadFrom(resp.Body)
	return response{status: resp.StatusCode, body: rbuf.Bytes()}
}

func TestM4RevenueConfigCRUD(t *testing.T) {
	tok := signin(t)
	suffix := time.Now().UnixMilli()
	testCh := fmt.Sprintf("test_ch_%d", suffix)

	// SKU dimension mappings
	var skuID float64
	t.Run("upsert sku mapping", func(t *testing.T) {
		r := req("POST", api+"/revenue-cfg/sku-mappings", map[string]any{
			"channel":      testCh,
			"ext_item_id":  fmt.Sprintf("item_%d", suffix),
			"ext_sku_code": "sku_01",
			"product_name": "Test Blindbox",
			"ip":           "TestIP",
			"category":     "盲盒",
			"unit_cost":    "19.50",
		}, tok)
		mustOK(t, "upsert sku mapping", r)
		skuID = r.flt("id")
		if skuID == 0 {
			t.Fatalf("expected non-zero sku mapping id: %s", r.body)
		}
	})
	t.Run("reject malformed id on sku mapping", func(t *testing.T) {
		r := req("DELETE", api+"/revenue-cfg/sku-mappings/1=1", nil, tok)
		if r.status != 400 {
			t.Errorf("expected 400 for malformed id, got %d: %s", r.status, r.body)
		}
	})
	t.Run("list sku mappings and unmapped", func(t *testing.T) {
		mustOK(t, "list sku mappings", req("GET", api+"/revenue-cfg/sku-mappings?page=1&size=10", nil, tok))
		mustOK(t, "list unmapped skus", req("GET", api+"/revenue-cfg/sku-mappings/unmapped?page=1&size=10", nil, tok))
	})
	t.Run("delete sku mapping", func(t *testing.T) {
		if skuID == 0 {
			t.Skip("no sku mapping created")
		}
		mustOK(t, "delete sku mapping", req("DELETE", api+fmt.Sprintf("/revenue-cfg/sku-mappings/%.0f", skuID), nil, tok))
	})

	// Refund reason mappings
	var reasonID float64
	t.Run("upsert refund reason", func(t *testing.T) {
		r := req("POST", api+"/revenue-cfg/refund-reasons", map[string]any{
			"channel":         testCh,
			"ext_reason_id":   fmt.Sprintf("r_%d", suffix),
			"ext_reason_text": "外盒破损",
			"std_reason":      "物流破损",
		}, tok)
		mustOK(t, "upsert refund reason", r)
		reasonID = r.flt("id")
	})
	t.Run("reject invalid std_reason", func(t *testing.T) {
		r := req("POST", api+"/revenue-cfg/refund-reasons", map[string]any{
			"channel":       testCh,
			"ext_reason_id": fmt.Sprintf("r_bad_%d", suffix),
			"std_reason":    "不存在的原因",
		}, tok)
		if r.status != 400 {
			t.Errorf("expected 400 for invalid std_reason, got %d: %s", r.status, r.body)
		}
	})
	t.Run("list and delete refund reason", func(t *testing.T) {
		mustOK(t, "list refund reasons", req("GET", api+"/revenue-cfg/refund-reasons?channel="+testCh, nil, tok))
		if reasonID > 0 {
			mustOK(t, "delete refund reason", req("DELETE", api+fmt.Sprintf("/revenue-cfg/refund-reasons/%.0f", reasonID), nil, tok))
		}
	})

	// Monthly targets (using synthetic channel so shared DB xhs rows are never touched)
	var targetID float64
	t.Run("upsert monthly target", func(t *testing.T) {
		r := req("POST", api+"/revenue-cfg/monthly-targets", map[string]any{
			"month":         "2026-12",
			"channel":       testCh,
			"target_amount": "100000.00",
			"plan_name":     "CI Synthetic Plan",
		}, tok)
		mustOK(t, "upsert monthly target", r)
		targetID = r.flt("id")
	})
	t.Run("reject invalid month", func(t *testing.T) {
		r := req("POST", api+"/revenue-cfg/monthly-targets", map[string]any{
			"month":         "2026-13",
			"channel":       testCh,
			"target_amount": "100",
		}, tok)
		if r.status != 400 {
			t.Errorf("expected 400 for invalid month, got %d: %s", r.status, r.body)
		}
	})
	t.Run("list and delete monthly target", func(t *testing.T) {
		mustOK(t, "list monthly targets", req("GET", api+"/revenue-cfg/monthly-targets?channel="+testCh+"&from_month=2026-01&to_month=2026-12", nil, tok))
		if targetID > 0 {
			mustOK(t, "delete monthly target", req("DELETE", api+fmt.Sprintf("/revenue-cfg/monthly-targets/%.0f", targetID), nil, tok))
		}
	})
}

func TestM4XHSAndSyncAdmin(t *testing.T) {
	tok := signin(t)

	t.Run("list xhs shops and sync checkpoints", func(t *testing.T) {
		mustOK(t, "list xhs shops", req("GET", api+"/xhs/shops", nil, tok))
		mustOK(t, "list checkpoints", req("GET", api+"/sync/checkpoints", nil, tok))
	})

	t.Run("rebuild dws valid (xhs, private_site, all) and invalid range", func(t *testing.T) {
		for _, ch := range []string{"xhs", "private_site", "all"} {
			r := req("POST", api+"/sync/rebuild-dws", map[string]string{
				"channel":    ch,
				"start_date": "2026-12-01",
				"end_date":   "2026-12-03",
			}, tok)
			mustOK(t, "rebuild dws "+ch, r)
		}

		bad := req("POST", api+"/sync/rebuild-dws", map[string]string{
			"start_date": "2026-12-10",
			"end_date":   "2026-12-01",
		}, tok)
		if bad.status != 400 {
			t.Errorf("expected 400 for reversed range, got %d: %s", bad.status, bad.body)
		}
	})

	t.Run("trigger private_site sync safely rejects when disabled or with invalid backfill window", func(t *testing.T) {
		r := req("POST", api+"/sync/trigger", map[string]string{
			"channel": "private_site",
			"mode":    "backfill",
			"from":    "2026-12-10",
			"to":      "2026-12-01",
		}, tok)
		if !(r.status == 503 && r.str("code") == "err.private_site.disabled") && r.status != 400 {
			t.Errorf("expected 503/err.private_site.disabled (disabled) or 400 (enabled invalid window), got %d: %s", r.status, r.body)
		}
	})
}

func TestM4OpenAPIClientsAndM2M(t *testing.T) {
	tok := signin(t)
	suffix := time.Now().UnixMilli()

	var clientID float64
	var appKey, appSecret string

	t.Run("create open api client", func(t *testing.T) {
		r := req("POST", api+"/open-clients", map[string]any{
			"name":             fmt.Sprintf("CI Consumer %d", suffix),
			"allowed_channels": []string{"xhs"},
			"allowed_scopes":   []string{"revenue.read", "sync.orders", "sync.refunds"},
			"rate_limit_rpm":   60,
			"status":           "active",
		}, tok)
		mustOK(t, "create open client", r)
		clientID = r.flt("id")
		appKey = r.str("app_key")
		appSecret = r.str("app_secret")
		if clientID == 0 || appKey == "" || appSecret == "" {
			t.Fatalf("expected id, app_key, and one-time app_secret: %s", r.body)
		}
	})
	if clientID == 0 {
		t.Fatal("cannot continue without created open client")
	}
	defer func() {
		r := req("DELETE", api+fmt.Sprintf("/open-clients/%.0f", clientID), nil, tok)
		if r.status < 200 || r.status >= 300 {
			t.Errorf("cleanup delete open client %.0f failed: HTTP %d %s", clientID, r.status, r.body)
		}
	}()

	t.Run("reject malformed open client id", func(t *testing.T) {
		r := req("DELETE", api+"/open-clients/5.0", nil, tok)
		if r.status != 400 {
			t.Errorf("expected 400 for malformed id 5.0, got %d: %s", r.status, r.body)
		}
	})

	t.Run("get client never exposes app_secret", func(t *testing.T) {
		r := req("GET", api+fmt.Sprintf("/open-clients/%.0f", clientID), nil, tok)
		mustOK(t, "get open client", r)
		if r.str("app_secret") != "" {
			t.Fatal("app_secret must never be returned by GET")
		}
	})

	t.Run("rotate client secret", func(t *testing.T) {
		r := req("POST", api+fmt.Sprintf("/open-clients/%.0f/rotate-secret", clientID), nil, tok)
		mustOK(t, "rotate secret", r)
		newSec := r.str("app_secret")
		if newSec == "" || newSec == appSecret {
			t.Fatalf("expected rotated secret distinct from original: %s", r.body)
		}
		appSecret = newSec
	})

	// Probe whether /open/api/v1 is intentionally disabled (only skip on err.open.disabled, never on auth/Redis failures)
	probe := openReq("GET", "/open/api/v1/revenue/filters", appKey, appSecret, fmt.Sprintf("probe_%d", suffix), time.Now().Unix())
	if probe.status == 503 && probe.str("code") == "err.open.disabled" {
		t.Log("Open API gateway is disabled in server conf.toml (err.open.disabled); skipping M2M endpoint assertions")
		return
	}
	mustOK(t, "open revenue filters", probe)

	t.Run("call all 9 open api endpoints with HMAC signature", func(t *testing.T) {
		now := time.Now().Unix()
		paths := []string{
			"/open/api/v1/revenue/summary?start_date=2026-12-01&end_date=2026-12-07",
			"/open/api/v1/revenue/trend?metric=netRevenue&start_date=2026-12-01&end_date=2026-12-07",
			"/open/api/v1/revenue/breakdown?metric=netRevenue&dim=ip&view=summary&start_date=2026-12-01&end_date=2026-12-07",
			"/open/api/v1/revenue/products?metric=netRefundRate&start_date=2026-12-01&end_date=2026-12-07",
			"/open/api/v1/revenue/refund-analysis?metric=netRefundRate&start_date=2026-12-01&end_date=2026-12-07",
			"/open/api/v1/revenue/target-gap?start_date=2026-12-01&end_date=2026-12-07",
			"/open/api/v1/sync/orders?limit=10",
			"/open/api/v1/sync/refunds?limit=10",
		}
		for i, p := range paths {
			r := openReq("GET", p, appKey, appSecret, fmt.Sprintf("m2m_%d_%d", suffix, i), now)
			mustOK(t, p, r)
		}
	})

	t.Run("reject invalid signature, nonce replay, and unauthorized channel", func(t *testing.T) {
		now := time.Now().Unix()

		badSig := openReq("GET", "/open/api/v1/revenue/filters", appKey, "sk_wrong_secret", fmt.Sprintf("badsig_%d", suffix), now)
		if badSig.status != 401 {
			t.Errorf("expected 401 for bad signature, got %d: %s", badSig.status, badSig.body)
		}

		replayNonce := fmt.Sprintf("replay_%d", suffix)
		first := openReq("GET", "/open/api/v1/revenue/filters", appKey, appSecret, replayNonce, now)
		mustOK(t, "first nonce use", first)
		second := openReq("GET", "/open/api/v1/revenue/filters", appKey, appSecret, replayNonce, now)
		if second.status != 401 {
			t.Errorf("expected 401 for replayed nonce, got %d: %s", second.status, second.body)
		}

		badCh := openReq("GET", "/open/api/v1/revenue/summary?start_date=2026-12-01&end_date=2026-12-07&channels=private_site", appKey, appSecret, fmt.Sprintf("badch_%d", suffix), now)
		if badCh.status != 403 {
			t.Errorf("expected 403 for unauthorized channel, got %d: %s", badCh.status, badCh.body)
		}
	})

	t.Run("enforce per-client RPM rate limit", func(t *testing.T) {
		rlClient := req("POST", api+"/open-clients", map[string]any{
			"name":             fmt.Sprintf("Low RPM %d", suffix),
			"allowed_channels": []string{"xhs"},
			"allowed_scopes":   []string{"revenue.read"},
			"rate_limit_rpm":   2,
			"status":           "active",
		}, tok)
		mustOK(t, "create low-rpm client", rlClient)
		rlID := rlClient.flt("id")
		rlKey := rlClient.str("app_key")
		rlSec := rlClient.str("app_secret")
		if rlID > 0 {
			defer func() {
				r := req("DELETE", api+fmt.Sprintf("/open-clients/%.0f", rlID), nil, tok)
				if r.status < 200 || r.status >= 300 {
					t.Errorf("cleanup delete low-rpm client %.0f failed: HTTP %d %s", rlID, r.status, r.body)
				}
			}()
		}

		// Avoid crossing a fixed-minute bucket boundary mid-burst.
		if rem := 60 - time.Now().Second(); rem <= 5 {
			time.Sleep(time.Duration(rem+1) * time.Second)
		}

		now := time.Now().Unix()
		for i := 1; i <= 2; i++ {
			r := openReq("GET", "/open/api/v1/revenue/filters", rlKey, rlSec, fmt.Sprintf("rl_%d_%d", suffix, i), now)
			mustOK(t, fmt.Sprintf("rpm call %d", i), r)
		}
		third := openReq("GET", "/open/api/v1/revenue/filters", rlKey, rlSec, fmt.Sprintf("rl_%d_3", suffix), now)
		if third.status != 429 {
			t.Errorf("expected 429 on 3rd request (limit=2), got %d: %s", third.status, third.body)
		}
	})
}
