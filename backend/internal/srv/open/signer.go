package open

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strings"
)

const (
	HeaderAppKey    = "X-App-Key"
	HeaderTimestamp = "X-Timestamp"
	HeaderNonce     = "X-Nonce"
	HeaderSignature = "X-Signature"
)

// CanonicalQuery parses a raw query string and returns a deterministic canonical representation:
// keys sorted lexicographically, preserving occurrence order for repeated keys (matching Fiber c.Query first-value semantics).
func CanonicalQuery(rawQuery string) string {
	rawQuery = strings.TrimPrefix(strings.TrimSpace(rawQuery), "?")
	if rawQuery == "" {
		return ""
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return rawQuery
	}
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	first := true
	for _, k := range keys {
		ek := url.QueryEscape(k)
		for _, v := range values[k] {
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

// BodySHA256Hex returns the lowercase hex-encoded SHA-256 digest of body.
func BodySHA256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// BuildSigningString constructs the canonical M2M signing payload:
//
//	{UPPER_METHOD}\n{PATH}\n{CANONICAL_QUERY}\n{TIMESTAMP}\n{NONCE}\n{BODY_SHA256}
func BuildSigningString(method, path, rawQuery, timestamp, nonce string, body []byte) string {
	return strings.ToUpper(strings.TrimSpace(method)) + "\n" +
		path + "\n" +
		CanonicalQuery(rawQuery) + "\n" +
		strings.TrimSpace(timestamp) + "\n" +
		strings.TrimSpace(nonce) + "\n" +
		BodySHA256Hex(body)
}

// SignRequest computes the lowercase hex-encoded HMAC-SHA256 signature for an Open API request.
func SignRequest(appSecret, method, path, rawQuery, timestamp, nonce string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write([]byte(BuildSigningString(method, path, rawQuery, timestamp, nonce, body)))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifySignature compares expectedHex and providedHex in constant time.
func VerifySignature(expectedHex, providedHex string) bool {
	provided := strings.ToLower(strings.TrimSpace(providedHex))
	if len(expectedHex) == 0 || len(provided) != len(expectedHex) {
		return false
	}
	return hmac.Equal([]byte(expectedHex), []byte(provided))
}
