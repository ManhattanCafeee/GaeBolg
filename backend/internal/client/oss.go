// Package client
package client

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"
	"github.com/gofiber/fiber/v3/log"
	"github.com/natholdallas/natools4go/orms"
	"github.com/natholdallas/natools4go/rands"
)

// ErrOSSInit OSS initialization failed: config validation failed.
// A failed startup validation (srv.Setup) terminates the process; runtime failures are returned to the caller as business errors.
var ErrOSSInit = errors.New("oss init failed")

// ErrBadSuffix reports that the file suffix is not in the whitelist; the handler maps it to InvalidImgSuffixes/InvalidVidSuffixes.
var ErrBadSuffix = errors.New("bad file suffix")

// ErrBadModule reports that the module is not in the whitelist; the handler maps it to InvalidData.
var ErrBadModule = errors.New("bad module")

// ModuleWhitelist is the upload module whitelist (2nd segment of the key path; confirm validates the same origin).
var ModuleWhitelist = []string{"avatar", "media"}

const (
	imgSuffixes = ".jpg .jpeg .png .webp"
	vidSuffixes = ".mp4"
	ticketTTL   = 900 // presigned PUT URL validity in seconds
)

// ValidateOSSConfig runs startup validation (only when enabled=true); errors name the specific fields.
func ValidateOSSConfig() error {
	if !conf.App.OSSEnabled {
		return nil
	}
	var missing []string
	if conf.App.OSSEndpoint == "" {
		missing = append(missing, "oss.endpoint")
	}
	if conf.App.OSSBucket == "" {
		missing = append(missing, "oss.bucket")
	}
	if conf.App.OSSAKID == "" {
		missing = append(missing, "oss.access_key_id")
	}
	if conf.App.OSSAKSecret == "" {
		missing = append(missing, "oss.access_key_secret")
	}
	if conf.App.OSSPrefix == "" {
		missing = append(missing, "oss.prefix")
	}
	if len(missing) > 0 {
		return fmt.Errorf("Missing required config: %s", strings.Join(missing, ", "))
	}
	if strings.Contains(conf.App.OSSPrefix, "/") {
		// prefix is a single path segment root: an internal slash makes the ticket key (<prefix>/<yyyyMM>/<uid>/<file>) conflict with confirm's 4-segment validation
		return fmt.Errorf("oss.prefix must not contain '/', got %q", conf.App.OSSPrefix)
	}
	if strings.Contains(conf.App.OSSEndpoint, "://") {
		// the client builds https://<bucket>.<endpoint>, so endpoint must be a bare hostname
		return fmt.Errorf("oss.endpoint must not contain a protocol scheme, got %q", conf.App.OSSEndpoint)
	}
	if conf.App.OSSURLExpire <= 0 {
		return fmt.Errorf("oss.url_expire must be greater than 0, got %d", conf.App.OSSURLExpire)
	}
	if conf.App.OSSMaxSize <= 0 || conf.App.OSSMaxSize > 5*1024*1024*1024 {
		return fmt.Errorf("oss.max_size must be within (0, 5GB], got %d", conf.App.OSSMaxSize)
	}
	return nil
}

// InitOSS runs startup validation: returns nil when enabled=false; validates the config when enabled (local checks only, no network dependency).
// On failure it returns details wrapped in ErrOSSInit (srv.Setup terminates the process based on this).
func InitOSS() error {
	if !conf.App.OSSEnabled {
		return nil
	}
	if err := ValidateOSSConfig(); err != nil {
		return fmt.Errorf("%w: %v", ErrOSSInit, err)
	}
	return nil
}

// TicketOut is a presigned PUT credential (the client PUTs to Url, then calls Oss__confirm with Key to register after success)
type TicketOut struct {
	Url         string `json:"url"`
	Key         string `json:"key"`
	ContentType string `json:"content_type"`
	Expire      int    `json:"expire"`
}

// Ticket issues a presigned PUT credential. kind: "img"|"vid"; module is one of the directory whitelist;
// uid isolates the key directory. key layout: <prefix>/<module>/<yyyyMM>/<uid>/<file>.
// Content-Type is derived from the suffix and signed into the signature: OSS V1 signing requires the request header to match exactly,
// so the client must send ticket.content_type, otherwise SignatureDoesNotMatch.
func Ticket(uid uint, filename, kind, module string) (*TicketOut, error) {
	suffix := strings.ToLower(filepath.Ext(filename))
	allowed := strings.Fields(imgSuffixes)
	if kind == "vid" {
		allowed = strings.Fields(vidSuffixes)
	}
	if !slices.Contains(allowed, suffix) {
		return nil, ErrBadSuffix
	}
	if !slices.Contains(ModuleWhitelist, module) {
		return nil, ErrBadModule
	}
	ct := contentTypeForSuffix(suffix)

	bkt, cfg, err := ossReady()
	if err != nil {
		return nil, err
	}

	now := time.Now()
	dir := fmt.Sprintf("%s/%s/%s/%d/", cfg.prefix, module, now.Format("200601"), uid)
	key := dir + rands.Char(20) + suffix

	u, err := bkt.SignURL(key, oss.HTTPPut, ticketTTL, oss.ContentType(ct))
	if err != nil {
		return nil, err
	}
	return &TicketOut{Url: u, Key: key, ContentType: ct, Expire: ticketTTL}, nil
}

// SignURL is the unified read-side entry for image URLs: keys/this-bucket URLs are re-signed; /media/, external links and disabled return as-is.
func SignURL(value string) string {
	if value == "" || strings.HasPrefix(value, "/media/") {
		return value
	}
	bkt, cfg, err := ossReady()
	if err != nil {
		return value // disabled (main path) or config error: return as-is
	}
	if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		if key := keyFromURL(value, cfg.host); key != "" {
			return signURL(bkt, key, cfg.urlExpire, value)
		}
		return value // external link, not managed
	}
	return signURL(bkt, value, cfg.urlExpire, value) // bare key
}

// KeyFromURL extracts the object key from a this-bucket URL (signed or not); returns "" for other buckets.
func KeyFromURL(value string) string {
	if value == "" || strings.HasPrefix(value, "/media/") {
		return ""
	}
	return keyFromURL(value, bucketHost(conf.App.OSSBucket, conf.App.OSSEndpoint))
}

// OSSDelete deletes an object; a missing object is treated as success (OSS returns 204 for DELETE on non-existent objects).
func OSSDelete(key string) error {
	bkt, _, err := ossReady()
	if err != nil {
		return err
	}
	return bkt.DeleteObject(key)
}

// contentTypeForSuffix determines Content-Type from the file suffix (shared by presigned signing and MIME registration).
func contentTypeForSuffix(suffix string) string {
	switch suffix {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".mp4":
		return "video/mp4"
	}
	return ""
}

// OSSHead fetches object metadata (used by confirm to register Media; authoritative server-side data).
// The OSS HeadObject response does not include Content-Type (known behavior); contentType falls back to the key suffix.
func OSSHead(key string) (size int64, contentType string, err error) {
	bkt, _, err := ossReady()
	if err != nil {
		return 0, "", err
	}
	hdr, err := bkt.GetObjectMeta(key)
	if err != nil {
		return 0, "", err
	}
	size, _ = strconv.ParseInt(hdr.Get("Content-Length"), 10, 64)
	contentType = hdr.Get("Content-Type")
	if contentType == "" {
		contentType = contentTypeForSuffix(strings.ToLower(filepath.Ext(key)))
	}
	return size, contentType, nil
}

// ossCfg is a configuration view valid for a single call
type ossCfg struct {
	host      string
	bucket    string
	prefix    string
	urlExpire int
}

// ossReady returns a usable bucket client and configuration view; disabled returns an ErrOSSInit-wrapped error.
// oss.New/Bucket/SignURL are all local construction and signing (no network); rebuilt on each call to follow conf.App hot reloads.
func ossReady() (*oss.Bucket, ossCfg, error) {
	if !conf.App.OSSEnabled {
		return nil, ossCfg{}, ErrOSSInit
	}
	cli, err := oss.New("https://"+conf.App.OSSEndpoint, conf.App.OSSAKID, conf.App.OSSAKSecret)
	if err != nil {
		return nil, ossCfg{}, err
	}
	bkt, err := cli.Bucket(conf.App.OSSBucket)
	if err != nil {
		return nil, ossCfg{}, err
	}
	return bkt, ossCfg{
		host:      bucketHost(conf.App.OSSBucket, conf.App.OSSEndpoint),
		bucket:    conf.App.OSSBucket,
		prefix:    conf.App.OSSPrefix,
		urlExpire: conf.App.OSSURLExpire,
	}, nil
}

func signURL(bkt *oss.Bucket, key string, expire int, fallback string) string {
	u, err := bkt.SignURL(key, oss.HTTPGet, int64(expire))
	if err != nil {
		log.Errorf("[OSS] sign url failed: %v", err)
		return fallback
	}
	return u
}

func keyFromURL(value, host string) string {
	u, err := url.Parse(value)
	if err != nil || !strings.EqualFold(u.Host, host) {
		return ""
	}
	key := strings.TrimPrefix(u.Path, "/")
	if key == "" {
		return ""
	}
	if decoded, err := url.PathUnescape(key); err == nil {
		key = decoded
	}
	return key
}

func bucketHost(bucket, endpoint string) string {
	endpoint = strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
	return bucket + "." + endpoint
}

// ModuleFromKey extracts the module (2nd segment) from an object key; returns "" for non-full 5-segment structures (including legacy 4-segment keys) or non-whitelisted modules.
func ModuleFromKey(key string) string {
	if key == "" {
		return ""
	}
	parts := strings.Split(key, "/")
	if len(parts) < 5 || !slices.Contains(ModuleWhitelist, parts[1]) {
		return ""
	}
	return parts[1]
}

// NormalizeImageURL is the unified write-side entry: signed URL/bare URL → object key; /media/ and external links pass through; bare keys return themselves idempotently.
func NormalizeImageURL(v string) string {
	if v == "" || strings.HasPrefix(v, "/media/") {
		return v
	}
	if key := KeyFromURL(v); key != "" {
		return key
	}
	if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
		return v // bare key, idempotent
	}
	return v // external link, not managed
}

// NormalizeAttatchImages is the unified write-side entry: attatch.images[].url is normalized per item to an object key (idempotent).
func NormalizeAttatchImages(d orms.Dict[any]) orms.Dict[any] {
	return MapAttatchImages(d, NormalizeImageURL)
}

// SignAttatchImages is the unified read-side exit: attatch.images[].url is re-signed per item (self-heals expired URLs).
func SignAttatchImages(d orms.Dict[any]) orms.Dict[any] {
	return MapAttatchImages(d, SignURL)
}

// MapAttatchImages applies fn to each images[].url in the attatch JSON; returns a deep copy, never mutating the input.
// Shape: {"images":[{"url":"...","note":"..."}]} (uniapp allocation order images).
func MapAttatchImages(d orms.Dict[any], fn func(string) string) orms.Dict[any] {
	if d == nil {
		return nil
	}
	out := make(orms.Dict[any], len(d))
	for k, v := range d {
		out[k] = v
	}
	raw, ok := out["images"]
	if !ok {
		return out
	}
	items, ok := raw.([]any)
	if !ok {
		return out
	}
	// copy the slice (assigning items[i] would write back to the input when shared)
	newItems := make([]any, len(items))
	copy(newItems, items)
	for i, item := range newItems {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		u, ok := m["url"].(string)
		if !ok {
			continue
		}
		// deep-copy the item map to avoid mutating the input (maps are reference types; a shallow copy would share)
		cp := make(map[string]any, len(m))
		for k, v := range m {
			cp[k] = v
		}
		cp["url"] = fn(u)
		newItems[i] = cp
	}
	out["images"] = newItems
	return out
}

// ImageKeys collects the set of this-bucket object keys in attatch.images[].url (/media/ and external links excluded).
func ImageKeys(d orms.Dict[any]) map[string]struct{} {
	keys := map[string]struct{}{}
	if d == nil {
		return keys
	}
	raw, ok := d["images"]
	if !ok {
		return keys
	}
	items, ok := raw.([]any)
	if !ok {
		return keys
	}
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		u, ok := m["url"].(string)
		if !ok {
			continue
		}
		if k := NormalizeImageURL(u); k != "" && !strings.HasPrefix(k, "http") && !strings.HasPrefix(k, "/media/") {
			keys[k] = struct{}{}
		}
	}
	return keys
}
