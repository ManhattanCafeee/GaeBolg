package conf

import (
	"strings"
	"testing"
)

// placeholderConf builds a placeholder config matching conf.example.toml
func placeholderConf() *AppConf {
	return &AppConf{
		Debug:        false,
		JwtUser:      "0123456789abcdef0123456789abcdef",
		JwtRoot:      "0123456789abcdef0123456789abcdef",
		SMTPFrom:     "CHANGE_ME@example.com",
		SMTPPassword: "CHANGE_ME",
		DBPassword:   "changeme",
		WxAppID:      "wx0000000000000000",
		WxSecret:     "CHANGE_ME",
		WxWebhook:    "https://dev.example.com/webhook",
		WxMch:        "1900000000",
		WxCert:       "CHANGE_ME",
		WxV2Sercret:  "CHANGE_ME",
		WxV3Sercret:  "CHANGE_ME",
		WxPubKey:     "CHANGE_ME",
		RateSite:     "https://v6.exchangerate-api.com/v6/CHANGE_ME/latest",
	}
}

// realConf uses all-real values (only verifies the detection logic; not real secrets)
func realConf() *AppConf {
	return &AppConf{
		Debug:        false,
		JwtUser:      "a1b2c3d4e5f60718293a4b5c6d7e8f90",
		JwtRoot:      "f0e9d8c7b6a594837261504938271605",
		SMTPFrom:     "ops@example.org",
		SMTPPassword: "smtp-password",
		DBPassword:   "db-password",
		WxAppID:      "wx1234567890abcdef",
		WxSecret:     "wechat-secret",
		WxWebhook:    "https://api.example.org/webhook",
		WxMch:        "1234567890",
		WxCert:       "serial-no",
		WxV2Sercret:  "v2-secret",
		WxV3Sercret:  "v3-secret",
		WxPubKey:     "pub-key",
		RateSite:     "https://v6.exchangerate-api.com/v6/abc123def456/latest",
	}
}

func TestCheckPlaceholders(t *testing.T) {
	t.Run("production mode: all placeholders error and name the fields", func(t *testing.T) {
		err := placeholderConf().checkPlaceholders()
		if err == nil {
			t.Fatal("expected placeholder config to error, got nil")
		}
		if !strings.Contains(err.Error(), "jwt.user") || !strings.Contains(err.Error(), "wechat.secret") {
			t.Fatalf("error should name the placeholder fields, got: %v", err)
		}
	})
	t.Run("production mode: real values pass", func(t *testing.T) {
		if err := realConf().checkPlaceholders(); err != nil {
			t.Fatalf("expected to pass, got: %v", err)
		}
	})
	t.Run("dev mode skips detection", func(t *testing.T) {
		c := placeholderConf()
		c.Debug = true
		if err := c.checkPlaceholders(); err != nil {
			t.Fatalf("debug mode should skip placeholder detection, got: %v", err)
		}
	})
	t.Run("OSS enabled: placeholder bucket name errors", func(t *testing.T) {
		c := realConf()
		c.OSSEnabled = true
		c.OSSBucket = "CHANGE_ME"
		if err := c.checkPlaceholders(); err == nil {
			t.Fatal("expected OSS placeholder to error, got nil")
		}
	})
	t.Run("OSS disabled: placeholder bucket name passes", func(t *testing.T) {
		c := realConf()
		c.OSSEnabled = false
		c.OSSBucket = "CHANGE_ME"
		if err := c.checkPlaceholders(); err != nil {
			t.Fatalf("OSS disabled should skip detection, got: %v", err)
		}
	})
	t.Run("empty value treated as placeholder error", func(t *testing.T) {
		c := realConf()
		c.JwtRoot = ""
		if err := c.checkPlaceholders(); err == nil {
			t.Fatal("expected empty value to error, got nil")
		}
	})
}
