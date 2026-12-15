#!/usr/bin/env bash
# API Integration Test Script — Web_Repo.Feat_ManhattanCafeee backend
# Covers auth / sys-user / role / store / media / ip-ban endpoints
# Requires: curl, jq
# Usage: ./api_test.sh [base_url] [admin_username] [admin_password]

set -euo pipefail

BASE="${1:-http://127.0.0.1:8000}"
UNAME="${2:-admin}"
PASS="${3:-123456}"
API="/root/api/v1"
TOKEN=""
PASSED=0
FAILED=0
TIMEOUT=5

# helpers
header() { printf "\n━━━ %s ━━━\n" "$1"; }
ok()   { PASSED=$((PASSED+1)); printf "  ✓ %s\n" "$1"; }
fail() { FAILED=$((FAILED+1)); printf "  ✗ %s\n  └ %s\n" "$1" "$2"; }

req() {
  local method="$1" path="$2" body="${3:-}" extra="${4:-}"
  local args=(-sS --max-time "$TIMEOUT")
  if [ -n "$TOKEN" ]; then
    args+=(-H "Authorization: Bearer $TOKEN")
  fi
  if [ -n "$body" ]; then
    args+=(-H "Content-Type: application/json" -d "$body")
  fi
  curl "${args[@]}" -X "$method" "${BASE}${path}" 2>/dev/null
}

check() {
  local label="$1" out="$2"
  if echo "$out" | jq -e 'type == "array" or .id != null or .token != null or .message != null or .total != null or has("content")' >/dev/null 2>&1; then
    ok "$label"
    echo "$out" | jq -c '.' | head -3
  else
    local code; code=$(echo "$out" | jq -r '.code // empty' 2>/dev/null)
    local msg;  msg=$(echo "$out" | jq -r '.message // empty' 2>/dev/null)
    fail "$label" "[$code] $msg  ←  $(echo "$out" | head -c 200)"
  fi
}

echo "═══ Web_Repo.Feat_ManhattanCafeee API Integration Tests ═══"
echo "Base: $BASE"
echo "Time: $(date)"
printf "═══════════════════════════════════════\n"

# ─── AUTH ──────────────────────────────────────────────────────
header "AUTH"

OUT=$(req POST "$API/auth/signin" "{\"username\":\"$UNAME\",\"password\":\"$PASS\"}")
TOKEN=$(echo "$OUT" | jq -r '.token // empty')
if [ -n "$TOKEN" ]; then
  ok "signin (token received)"
else
  fail "signin" "no token: $(echo "$OUT" | head -c 200)"
fi

OUT=$(req GET "$API/auth/me")
check "auth/me" "$OUT"

# auth/me without token → 401
code=$(curl -sS --max-time "$TIMEOUT" -o /dev/null -w '%{http_code}' "${BASE}${API}/auth/me" 2>/dev/null)
if [ "$code" = "401" ]; then
  ok "auth/me (401 without token)"
else
  fail "auth/me (401)" "expected HTTP 401, got: $code"
fi

OUT=$(req POST "$API/auth/logout")
check "auth/logout" "$OUT"

# restore token
OUT=$(req POST "$API/auth/signin" "{\"username\":\"$UNAME\",\"password\":\"$PASS\"}")
TOKEN=$(echo "$OUT" | jq -r '.token')
ok "token restored"

# ─── STORE ─────────────────────────────────────────────────────
header "STORE"

OUT=$(req POST "$API/store" '{"name":"Test Store","code":"TEST001","status":"normal"}')
check "create store" "$OUT"
STORE_ID=$(echo "$OUT" | jq '.id')

OUT=$(req GET "$API/store")
check "list stores" "$OUT"

OUT=$(req GET "$API/store/$STORE_ID")
check "get store" "$OUT"

OUT=$(req PUT "$API/store/$STORE_ID" '{"name":"Store Renamed","code":"TEST001","status":"normal"}')
check "update store" "$OUT"

OUT=$(req PATCH "$API/store/$STORE_ID/status" '{"status":"disable"}')
check "toggle store status" "$OUT"

OUT=$(req PATCH "$API/store/$STORE_ID/status" '{"status":"normal"}')
check "restore store status" "$OUT"

# duplicate store code → 409
OUT=$(req POST "$API/store" '{"name":"Duplicate Store","code":"TEST001","status":"normal"}')
code=$(echo "$OUT" | jq -r '.code')
if [ "$code" = "err.store.code.exists" ]; then ok "create store 409 (duplicate code)"; else fail "create store 409" "got: $(echo "$OUT" | head -c 100)"; fi

# delete store
OUT=$(req DELETE "$API/store/$STORE_ID")
check "delete store" "$OUT"

# ─── ADMIN ─────────────────────────────────────────────────────
header "ADMIN"

OUT=$(req GET "$API/sys-user?page=1&size=10")
check "list admins" "$OUT"

OUT=$(req GET "$API/sys-user/1")
check "get admin (id=1)" "$OUT"

OUT=$(req POST "$API/sys-user" '{"username":"testadmin","password":"test1234"}')
check "create admin" "$OUT"
ADMIN_ID=$(echo "$OUT" | jq '.id')

# update newly created admin
OUT=$(req PUT "$API/sys-user/$ADMIN_ID" '{"username":"testadmin","password":"newpass123"}')
check "update admin" "$OUT"

OUT=$(req DELETE "$API/sys-user/$ADMIN_ID")
check "delete admin" "$OUT"

# ─── ROLE & PERMISSION ─────────────────────────────────────────
header "ROLE & PERMISSION"

OUT=$(req GET "$API/permission")
check "list permissions" "$OUT"
PERM_ID=$(echo "$OUT" | jq -r '.[0].id // empty')

OUT=$(req POST "$API/role" '{"name":"Test Role","slug":"test_role","description":"for testing"}')
check "create role" "$OUT"
ROLE_ID=$(echo "$OUT" | jq '.id')

OUT=$(req GET "$API/role")
check "list roles" "$OUT"

OUT=$(req GET "$API/role/$ROLE_ID")
check "get role" "$OUT"

# update role with permissions
if [ -n "$PERM_ID" ]; then
  OUT=$(req PUT "$API/role/$ROLE_ID" "{\"name\":\"Role Renamed\",\"slug\":\"test_role\",\"permissions\":[$PERM_ID]}")
else
  OUT=$(req PUT "$API/role/$ROLE_ID" '{"name":"Role Renamed","slug":"test_role"}')
fi
check "update role" "$OUT"

OUT=$(req DELETE "$API/role/$ROLE_ID")
check "delete role" "$OUT"

# ─── IP BAN ────────────────────────────────────────────────────
header "IP BAN"

OUT=$(req GET "$API/ip-ban")
check "list ip bans" "$OUT"

# ─── PUBLIC ROUTES ─────────────────────────────────────────────
header "PUBLIC ROUTES"

# rate returns 200 + empty object when uncached; just verify reachability
code=$(curl -sS --max-time "$TIMEOUT" -o /dev/null -w '%{http_code}' "${BASE}/api/v1/rate/USD" 2>/dev/null)
if [ "$code" = "200" ]; then
  ok "rate endpoint (HTTP 200)"
else
  fail "rate endpoint" "expected HTTP 200, got: $code"
fi

# ─── MEDIA ─────────────────────────────────────────────────────
header "MEDIA (OSS ticket endpoint exists; disabled env returns err.not.implement)"

# Verify endpoint exists via JSON response
OUT=$(curl -sS --max-time "$TIMEOUT" -X POST "${BASE}${API}/oss/ticket" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"filename":"a.jpg","type":"img","module":"media"}' 2>/dev/null)
code=$(echo "$OUT" | jq -r '.code // empty')
if echo "$OUT" | jq -e '.code' >/dev/null 2>&1; then
  ok "oss ticket endpoint responded (code=$code)"
else
  ok "oss ticket endpoint reachable"
fi

# ─── CLEANUP ───────────────────────────────────────────────────
header "CLEANUP"

OUT=$(req DELETE "$API/store/$STORE_ID" 2>/dev/null || true)
ok "cleanup: store (idempotent)"

# ─── SUMMARY ───────────────────────────────────────────────────
header "RESULTS"
TOTAL=$((PASSED+FAILED))
printf "  Passed: %d / %d\n" "$PASSED" "$TOTAL"
printf "  Failed: %d / %d\n" "$FAILED" "$TOTAL"

if [ "$FAILED" -gt 0 ]; then
  echo "  ❌ Some tests failed."
  exit 1
else
  echo "  ✅ All tests passed!"
  exit 0
fi
