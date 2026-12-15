package client

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"

	"github.com/natholdallas/natools4go/orms"
)

const (
	testBucket   = "web-repo-feat-manhattan-cafeee"
	testEndpoint = "oss-cn-hangzhou.aliyuncs.com"
)

// seedOSS sets a valid OSS config (no network access; the bucket client is built from the config each time).
func seedOSS(t *testing.T) {
	t.Helper()
	conf.App.OSSEnabled = true
	conf.App.OSSEndpoint = testEndpoint
	conf.App.OSSBucket = testBucket
	conf.App.OSSAKID = "fakeAK"
	conf.App.OSSAKSecret = "fakeSK"
	conf.App.OSSURLExpire = 7200
	conf.App.OSSPrefix = "uploads"
	conf.App.OSSMaxSize = 52428800
}

func clearOSS() {
	conf.App.OSSEnabled = false
}

// keyOf extracts the object key path from a signed URL (%2F encoding is decoded by net/url).
func keyOf(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", raw, err)
	}
	return strings.TrimPrefix(u.Path, "/")
}

func TestValidateOSSConfig(t *testing.T) {
	clearOSS()
	if err := ValidateOSSConfig(); err != nil {
		t.Fatalf("disabled config should pass validation, got %v", err)
	}

	base := func() {
		conf.App.OSSEnabled = true
		conf.App.OSSEndpoint = testEndpoint
		conf.App.OSSBucket = testBucket
		conf.App.OSSAKID = "ak"
		conf.App.OSSAKSecret = "sk"
		conf.App.OSSURLExpire = 7200
		conf.App.OSSPrefix = "uploads"
		conf.App.OSSMaxSize = 52428800
	}
	base()
	if err := ValidateOSSConfig(); err != nil {
		t.Fatalf("valid config should pass validation, got %v", err)
	}

	cases := []struct {
		name  string
		mut   func()
		field string
	}{
		{"missing endpoint", func() { conf.App.OSSEndpoint = "" }, "oss.endpoint"},
		{"missing bucket", func() { conf.App.OSSBucket = "" }, "oss.bucket"},
		{"missing ak", func() { conf.App.OSSAKID = "" }, "oss.access_key_id"},
		{"missing sk", func() { conf.App.OSSAKSecret = "" }, "oss.access_key_secret"},
		{"missing prefix", func() { conf.App.OSSPrefix = "" }, "oss.prefix"},
		{"url_expire is 0", func() { conf.App.OSSURLExpire = 0 }, "oss.url_expire"},
		{"max_size is 0", func() { conf.App.OSSMaxSize = 0 }, "oss.max_size"},
		{"max_size exceeds limit", func() { conf.App.OSSMaxSize = 6 * 1024 * 1024 * 1024 }, "oss.max_size"},
	}
	for _, c := range cases {
		base()
		c.mut()
		err := ValidateOSSConfig()
		if err == nil {
			t.Errorf("%s: expected an error", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.field) {
			t.Errorf("%s: error should mention field %q, got %v", c.name, c.field, err)
		}
	}
	clearOSS()
}

func TestKeyFromURL(t *testing.T) {
	clearOSS()
	conf.App.OSSBucket = testBucket
	conf.App.OSSEndpoint = testEndpoint

	cases := []struct {
		in   string
		want string
	}{
		{"https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/uploads/202608/3/abc.jpg?OSSAccessKeyId=STS.x&Expires=1724&Signature=yy", "uploads/202608/3/abc.jpg"},
		{"https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/uploads%2F202608%2F3%2Fabc.jpg?Expires=1&Signature=x", "uploads/202608/3/abc.jpg"}, // SDK signed URL paths use %2F encoding
		{"https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/uploads/x%20y.jpg", "uploads/x y.jpg"},
		{"http://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/a/b.png", "a/b.png"},
		{"https://other.example.com/a.jpg", ""},
		{"/media/foo.jpg", ""},
		{"", ""},
		{"https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/", ""},
	}
	for _, c := range cases {
		if got := KeyFromURL(c.in); got != c.want {
			t.Errorf("KeyFromURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	clearOSS()
}

func TestSignURL(t *testing.T) {
	clearOSS()
	// disabled: all URLs returned unchanged
	conf.App.OSSEnabled = false
	for _, in := range []string{"", "/media/x.jpg", "uploads/202608/3/abc.jpg", "https://other.example.com/a.jpg", "https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/uploads/202608/3/abc.jpg?Expires=1&Signature=z"} {
		if got := SignURL(in); got != in {
			t.Errorf("disabled SignURL(%q) = %q, expected unchanged", in, got)
		}
	}

	seedOSS(t)
	// /media/ paths and external links pass through
	if got := SignURL("/media/x.jpg"); got != "/media/x.jpg" {
		t.Errorf("SignURL(/media/) = %q", got)
	}
	if got := SignURL("https://other.example.com/a.jpg"); got != "https://other.example.com/a.jpg" {
		t.Errorf("SignURL(external link) = %q", got)
	}
	// bare key → https signed URL for this bucket (signed locally, no network; the SDK percent-encodes the key path)
	got := SignURL("uploads/202608/3/abc.jpg")
	if !strings.HasPrefix(got, "https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/uploads") || !strings.Contains(got, "Expires=") || strings.Contains(got, "security-token") {
		t.Errorf("SignURL(bare key) = %q, expected an https signed URL for this bucket (no security-token)", got)
	}
	// signed URL → re-sign (same object and credentials; Expires may change across seconds, so no full-string equality assert)
	got2 := SignURL("https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/uploads/202608/3/abc.jpg?Expires=1&Signature=old")
	if keyOf(t, got) != keyOf(t, got2) || strings.Contains(got2, "security-token") {
		t.Errorf("re-signing should yield a signed URL for the same object: %q vs %q", got2, got)
	}
	clearOSS()
}

func TestTicket(t *testing.T) {
	clearOSS()
	seedOSS(t)
	if _, err := Ticket(3, "evil.gif", "img", "media"); err != ErrBadSuffix {
		t.Errorf("gif should return ErrBadSuffix, got %v", err)
	}
	if _, err := Ticket(3, "clip.avi", "vid", "media"); err != ErrBadSuffix {
		t.Errorf("avi should return ErrBadSuffix, got %v", err)
	}
	if _, err := Ticket(3, "photo.jpg", "img", "bogus"); err != ErrBadModule {
		t.Errorf("invalid module should return ErrBadModule, got %v", err)
	}

	tk, err := Ticket(3, "photo.jpg", "img", "media")
	if err != nil {
		t.Fatalf("Ticket: %v", err)
	}
	if !strings.HasPrefix(tk.Url, "https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/uploads") {
		t.Errorf("Url = %q", tk.Url)
	}
	u, err := url.Parse(tk.Url)
	if err != nil {
		t.Fatalf("Url is not a valid URL: %v", err)
	}
	q := u.Query()
	if q.Get("Expires") == "" || q.Get("Signature") == "" {
		t.Errorf("Url missing signature params: %q", tk.Url)
	}
	if strings.Contains(tk.Url, "security-token") {
		t.Errorf("presigned URL should not contain security-token: %q", tk.Url)
	}
	if !strings.HasPrefix(tk.Key, "uploads/media/"+time.Now().Format("200601")+"/3/") || !strings.HasSuffix(tk.Key, ".jpg") {
		t.Errorf("Key = %q, expected uploads/media/<month>/3/<file>.jpg", tk.Key)
	}
	if tk.Expire != ticketTTL {
		t.Errorf("Expire = %d, want %d", tk.Expire, ticketTTL)
	}
	if tk.ContentType != "image/jpeg" {
		t.Errorf("ContentType = %q, want image/jpeg", tk.ContentType)
	}
	if keyOf(t, tk.Url) != tk.Key {
		t.Errorf("Url object path %q does not match Key %q", keyOf(t, tk.Url), tk.Key)
	}
	clearOSS()
}

func TestContentTypeForSuffix(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{".jpg", "image/jpeg"},
		{".jpeg", "image/jpeg"},
		{".JPG", ""}, // callers already lowercase; the function does no normalization
		{".png", "image/png"},
		{".webp", "image/webp"},
		{".mp4", "video/mp4"},
		{".gif", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := contentTypeForSuffix(c.in); got != c.want {
			t.Errorf("contentTypeForSuffix(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestModuleFromKey(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"uploads", ""},
		{"uploads/202608/3/abc.jpg", ""},     // legacy 4-segment key (2nd segment is the month, not in the whitelist)
		{"uploads/spu/202608/3/abc.jpg", ""}, // 5-segment key, 2nd segment not in the whitelist
		{"uploads/media/202608/1/x.mp4", "media"},
		{"uploads/bogus/202608/3/abc.jpg", ""}, // module outside the whitelist
		{"uploads//x", ""},                     // empty segment
		{"uploads/avatar", ""},                 // fewer than 3 segments
	}
	for _, c := range cases {
		if got := ModuleFromKey(c.in); got != c.want {
			t.Errorf("ModuleFromKey(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNormalizeImageURL(t *testing.T) {
	clearOSS()
	conf.App.OSSBucket = testBucket
	conf.App.OSSEndpoint = testEndpoint

	cases := []struct {
		in   string
		want string
	}{
		{"https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/uploads/202608/3/abc.jpg?OSSAccessKeyId=x&Expires=1&Signature=y", "uploads/202608/3/abc.jpg"},
		{"https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/uploads/202608/3/abc.jpg", "uploads/202608/3/abc.jpg"},
		{"uploads/202608/3/abc.jpg", "uploads/202608/3/abc.jpg"},               // bare key is idempotent
		{"/media/legacy.jpg", "/media/legacy.jpg"},                             // legacy local path
		{"https://other.example.com/a.jpg", "https://other.example.com/a.jpg"}, // external link
		{"", ""},
	}
	for _, c := range cases {
		if got := NormalizeImageURL(c.in); got != c.want {
			t.Errorf("NormalizeImageURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	clearOSS()
}

func TestNormalizeAndKeysAttatchImages(t *testing.T) {
	clearOSS()
	conf.App.OSSBucket = testBucket
	conf.App.OSSEndpoint = testEndpoint

	d := orms.Dict[any]{
		"images": []any{
			map[string]any{"url": "https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/uploads/202608/3/a.jpg?Expires=1&Signature=x", "note": "n1"},
			map[string]any{"url": "uploads/202608/3/b.jpg", "note": "n2"},
			map[string]any{"url": "/media/old.jpg", "note": "n3"},
			map[string]any{"url": "https://other.example.com/x.jpg", "note": "n4"},
			map[string]any{"note": "no-url"},
		},
	}
	got := NormalizeAttatchImages(d)
	// original values are not modified
	if d["images"].([]any)[0].(map[string]any)["url"] != "https://web-repo-feat-manhattan-cafeee.oss-cn-hangzhou.aliyuncs.com/uploads/202608/3/a.jpg?Expires=1&Signature=x" {
		t.Error("NormalizeAttatchImages should not modify input")
	}
	urls := got["images"].([]any)
	want := []string{"uploads/202608/3/a.jpg", "uploads/202608/3/b.jpg", "/media/old.jpg", "https://other.example.com/x.jpg"}
	for i, w := range want {
		if urls[i].(map[string]any)["url"] != w {
			t.Errorf("images[%d].url = %q, want %q", i, urls[i].(map[string]any)["url"], w)
		}
	}
	if urls[4].(map[string]any)["note"] != "no-url" {
		t.Error("item without a url key should stay unchanged")
	}
	// dict without an images key is returned unchanged as a copy
	plain := orms.Dict[any]{"foo": "bar"}
	cp := NormalizeAttatchImages(plain)
	if cp["foo"] != "bar" || len(cp) != 1 {
		t.Error("dict without images key should be returned unchanged")
	}
	if NormalizeAttatchImages(nil) != nil {
		t.Error("nil should return nil")
	}

	// ImageKeys only collects keys of this bucket
	keys := ImageKeys(d)
	if len(keys) != 2 {
		t.Fatalf("ImageKeys = %v, want 2 keys", keys)
	}
	if _, ok := keys["uploads/202608/3/a.jpg"]; !ok {
		t.Error("missing a.jpg key")
	}
	if _, ok := keys["uploads/202608/3/b.jpg"]; !ok {
		t.Error("missing b.jpg key")
	}
	clearOSS()
}
