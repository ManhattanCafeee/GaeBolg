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
	"encoding/json"
	"fmt"
	"net/http"
	"os"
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
