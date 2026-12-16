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
	t.Run("XHS enabled: placeholder secret errors", func(t *testing.T) {
		c := realConf()
		c.XHSEnabled = true
		c.XHSAppID = "xhs-app-123"
		c.XHSAppSecret = "CHANGE_ME"
		c.XHSRedirectURI = "https://real.example.org/callback"
		c.XHSTokenEncSecret = "real-enc-secret-value"
		err := c.checkPlaceholders()
		if err == nil || !strings.Contains(err.Error(), "xhs.app_secret") {
			t.Fatalf("expected xhs.app_secret placeholder error, got: %v", err)
		}
	})
	t.Run("XHS enabled: example.com redirect_uri errors", func(t *testing.T) {
		c := realConf()
		c.XHSEnabled = true
		c.XHSAppID = "xhs-app-123"
		c.XHSAppSecret = "real-secret"
		c.XHSRedirectURI = "https://dev.example.com/xhs/callback"
		c.XHSTokenEncSecret = "real-enc-secret-value"
		err := c.checkPlaceholders()
		if err == nil || !strings.Contains(err.Error(), "xhs.redirect_uri") {
			t.Fatalf("expected xhs.redirect_uri placeholder error, got: %v", err)
		}
	})
	t.Run("XHS enabled: whitespace-only token_enc_secret errors", func(t *testing.T) {
		c := realConf()
		c.XHSEnabled = true
		c.XHSAppID = "xhs-app-123"
		c.XHSAppSecret = "real-secret"
		c.XHSRedirectURI = "https://real.example.org/callback"
		c.XHSTokenEncSecret = "   \t  "
		err := c.checkPlaceholders()
		if err == nil || !strings.Contains(err.Error(), "xhs.token_enc_secret") {
			t.Fatalf("expected xhs.token_enc_secret whitespace error, got: %v", err)
		}
	})
	t.Run("XHS disabled: placeholder secret passes", func(t *testing.T) {
		c := realConf()
		c.XHSEnabled = false
		c.XHSAppID = "CHANGE_ME"
		c.XHSAppSecret = "CHANGE_ME"
		c.XHSRedirectURI = "https://dev.example.com/xhs/callback"
		c.XHSTokenEncSecret = "CHANGE_ME"
		if err := c.checkPlaceholders(); err != nil {
			t.Fatalf("XHS disabled should skip detection, got: %v", err)
		}
	})
	t.Run("OpenAPI enabled: placeholder secret_enc_key errors", func(t *testing.T) {
		c := realConf()
		c.OpenAPIEnabled = true
		c.OpenAPISecretEncKey = "CHANGE_ME"
		err := c.checkPlaceholders()
		if err == nil || !strings.Contains(err.Error(), "open_api.secret_enc_key") {
			t.Fatalf("expected open_api.secret_enc_key placeholder error, got: %v", err)
		}
	})
	t.Run("OpenAPI disabled: placeholder secret_enc_key passes", func(t *testing.T) {
		c := realConf()
		c.OpenAPIEnabled = false
		c.OpenAPISecretEncKey = "CHANGE_ME"
		if err := c.checkPlaceholders(); err != nil {
			t.Fatalf("OpenAPI disabled should skip detection, got: %v", err)
		}
	})
	t.Run("PrivateSite enabled: placeholder base_url and api_token error", func(t *testing.T) {
		c := realConf()
		c.PrivateSiteEnabled = true
		c.PrivateSiteBaseURL = "https://private-api.example.com"
		c.PrivateSiteAPIToken = "CHANGE_ME"
		err := c.checkPlaceholders()
		if err == nil || !strings.Contains(err.Error(), "private_site.base_url") || !strings.Contains(err.Error(), "private_site.api_token") {
			t.Fatalf("expected private_site placeholder error, got: %v", err)
		}
	})
	t.Run("PrivateSite disabled: placeholder passes", func(t *testing.T) {
		c := realConf()
		c.PrivateSiteEnabled = false
		c.PrivateSiteBaseURL = "https://private-api.example.com"
		c.PrivateSiteAPIToken = "CHANGE_ME"
		if err := c.checkPlaceholders(); err != nil {
			t.Fatalf("PrivateSite disabled should skip detection, got: %v", err)
		}
	})
}

func TestEffectiveXHSTokenEncSecret(t *testing.T) {
	t.Run("real secret returned in both debug and prod", func(t *testing.T) {
		for _, dbg := range []bool{true, false} {
			c := &AppConf{Debug: dbg, JwtRoot: "jwt-root-key", XHSTokenEncSecret: "  my-enc-key  "}
			got, err := c.EffectiveXHSTokenEncSecret()
			if err != nil || got != "my-enc-key" {
				t.Fatalf("debug=%v: got (%q, %v), want (my-enc-key, nil)", dbg, got, err)
			}
		}
	})
	t.Run("dev mode falls back to JwtRoot when empty or placeholder", func(t *testing.T) {
		for _, raw := range []string{"", "   ", "CHANGE_ME", "changeme"} {
			c := &AppConf{Debug: true, JwtRoot: "dev-jwt-root", XHSTokenEncSecret: raw}
			got, err := c.EffectiveXHSTokenEncSecret()
			if err != nil || got != "dev-jwt-root" {
				t.Fatalf("raw=%q: got (%q, %v), want (dev-jwt-root, nil)", raw, got, err)
			}
		}
	})
	t.Run("prod mode rejects empty, whitespace, or placeholder without falling back", func(t *testing.T) {
		for _, raw := range []string{"", "   ", "CHANGE_ME", "changeme"} {
			c := &AppConf{Debug: false, JwtRoot: "prod-jwt-root", XHSTokenEncSecret: raw}
			if got, err := c.EffectiveXHSTokenEncSecret(); err == nil {
				t.Fatalf("raw=%q: expected error in prod mode, got %q", raw, got)
			}
		}
	})
}

func TestValidateXHSConfig(t *testing.T) {
	c := &AppConf{XHSEnabled: false}
	if err := c.ValidateXHSConfig(); err != nil {
		t.Fatalf("disabled XHS config should pass, got: %v", err)
	}

	valid := func() *AppConf {
		return &AppConf{
			Debug:                false,
			XHSEnabled:           true,
			XHSGateway:           "https://ark.xiaohongshu.com/ark/open_api/v3/common_controller",
			XHSAppID:             "app1",
			XHSAppSecret:         "sec1",
			XHSRedirectURI:       "https://app.example.org/xhs/callback",
			XHSTokenEncSecret:    "real-enc-secret",
			XHSAfterSaleTimeUnit: "ms",
			XHSRefundAmountUnit:  "yuan",
			XHSRevenueTimeBasis:  "paid_time",
			XHSServiceFeeRate:    "0.06",
		}
	}
	if err := valid().ValidateXHSConfig(); err != nil {
		t.Fatalf("valid XHS config should pass, got: %v", err)
	}

	cases := []struct {
		name string
		mut  func(*AppConf)
	}{
		{"missing gateway", func(a *AppConf) { a.XHSGateway = "  " }},
		{"missing app_id", func(a *AppConf) { a.XHSAppID = "" }},
		{"missing app_secret", func(a *AppConf) { a.XHSAppSecret = "" }},
		{"missing redirect_uri", func(a *AppConf) { a.XHSRedirectURI = "" }},
		{"placeholder token_enc_secret in prod", func(a *AppConf) { a.XHSTokenEncSecret = "CHANGE_ME" }},
		{"invalid after_sale_time_unit", func(a *AppConf) { a.XHSAfterSaleTimeUnit = "m" }},
		{"invalid refund_amount_unit", func(a *AppConf) { a.XHSRefundAmountUnit = "invalid" }},
		{"invalid revenue_time_basis", func(a *AppConf) { a.XHSRevenueTimeBasis = "created_at" }},
		{"non-numeric service_fee_rate", func(a *AppConf) { a.XHSServiceFeeRate = "abc" }},
		{"negative service_fee_rate", func(a *AppConf) { a.XHSServiceFeeRate = "-0.01" }},
		{"service_fee_rate > 1", func(a *AppConf) { a.XHSServiceFeeRate = "1.5" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := valid()
			tc.mut(cfg)
			if err := cfg.ValidateXHSConfig(); err == nil {
				t.Fatalf("%s: expected error, got nil", tc.name)
			}
		})
	}
}

func TestEffectiveOpenAPISecretEncKey(t *testing.T) {
	t.Run("real secret returned in both debug and prod", func(t *testing.T) {
		for _, dbg := range []bool{true, false} {
			c := &AppConf{Debug: dbg, JwtRoot: "jwt-root-key", OpenAPISecretEncKey: "  my-openapi-enc-key  "}
			got, err := c.EffectiveOpenAPISecretEncKey()
			if err != nil || got != "my-openapi-enc-key" {
				t.Fatalf("debug=%v: got (%q, %v), want (my-openapi-enc-key, nil)", dbg, got, err)
			}
		}
	})
	t.Run("dev mode falls back to JwtRoot when empty or placeholder", func(t *testing.T) {
		for _, raw := range []string{"", "   ", "CHANGE_ME", "changeme"} {
			c := &AppConf{Debug: true, JwtRoot: "dev-jwt-root", OpenAPISecretEncKey: raw}
			got, err := c.EffectiveOpenAPISecretEncKey()
			if err != nil || got != "dev-jwt-root" {
				t.Fatalf("raw=%q: got (%q, %v), want (dev-jwt-root, nil)", raw, got, err)
			}
		}
	})
	t.Run("prod mode rejects empty, whitespace, or placeholder without falling back", func(t *testing.T) {
		for _, raw := range []string{"", "   ", "CHANGE_ME", "changeme"} {
			c := &AppConf{Debug: false, JwtRoot: "prod-jwt-root", OpenAPISecretEncKey: raw}
			if got, err := c.EffectiveOpenAPISecretEncKey(); err == nil {
				t.Fatalf("raw=%q: expected error in prod mode, got %q", raw, got)
			}
		}
	})
}

func TestValidateOpenAPIConfig(t *testing.T) {
	c := &AppConf{OpenAPIEnabled: false}
	if err := c.ValidateOpenAPIConfig(); err != nil {
		t.Fatalf("disabled OpenAPI config should pass, got: %v", err)
	}
	c = &AppConf{
		Debug:                       false,
		OpenAPIEnabled:              true,
		OpenAPISecretEncKey:         "real-openapi-enc-key",
		OpenAPITimestampSkewSeconds: 300,
		OpenAPIDefaultRateLimitRPM:  120,
	}
	if err := c.ValidateOpenAPIConfig(); err != nil {
		t.Fatalf("valid OpenAPI config should pass, got: %v", err)
	}
	c.OpenAPISecretEncKey = "CHANGE_ME"
	if err := c.ValidateOpenAPIConfig(); err == nil {
		t.Fatal("expected error for placeholder secret_enc_key in prod")
	}
	c.OpenAPISecretEncKey = "real-openapi-enc-key"
	c.OpenAPITimestampSkewSeconds = 0
	if err := c.ValidateOpenAPIConfig(); err == nil {
		t.Fatal("expected error for timestamp_skew_seconds <= 0")
	}
	c.OpenAPITimestampSkewSeconds = 300
	c.OpenAPIDefaultRateLimitRPM = -1
	if err := c.ValidateOpenAPIConfig(); err == nil {
		t.Fatal("expected error for default_rate_limit_rpm <= 0")
	}
}

func TestValidateRevenueConfig(t *testing.T) {
	// Validates revenue settings even when XHSEnabled == false
	ok := &AppConf{XHSEnabled: false, XHSRevenueTimeBasis: "paid_time", XHSServiceFeeRate: "0.06"}
	if err := ok.ValidateRevenueConfig(); err != nil {
		t.Fatalf("expected valid revenue config to pass, got: %v", err)
	}
	for _, bad := range []*AppConf{
		{XHSEnabled: false, XHSRevenueTimeBasis: "bogus", XHSServiceFeeRate: "0.06"},
		{XHSEnabled: false, XHSRevenueTimeBasis: "paid_time", XHSServiceFeeRate: "1.5"},
		{XHSEnabled: false, XHSRevenueTimeBasis: "paid_time", XHSServiceFeeRate: "-0.01"},
		{XHSEnabled: false, XHSRevenueTimeBasis: "paid_time", XHSServiceFeeRate: "not-a-number"},
	} {
		if err := bad.ValidateRevenueConfig(); err == nil {
			t.Fatalf("expected error for invalid revenue config %+v", bad)
		}
	}
}

func TestValidatePrivateSiteConfig(t *testing.T) {
	if err := (&AppConf{PrivateSiteEnabled: false}).ValidatePrivateSiteConfig(); err != nil {
		t.Fatalf("disabled private_site config should pass, got: %v", err)
	}
	valid := func() *AppConf {
		return &AppConf{
			PrivateSiteEnabled:        true,
			PrivateSiteBaseURL:        "https://internal.corp.local",
			PrivateSiteAuthHeader:     "Authorization",
			PrivateSiteAuthScheme:     "Bearer",
			PrivateSiteAPIToken:       "real-token-123",
			PrivateSiteOrdersPath:     "/internal/v1/orders",
			PrivateSiteRefundsPath:    "/internal/v1/refunds",
			PrivateSiteAmountUnit:     "yuan",
			PrivateSiteQPSLimit:       10,
			PrivateSiteTimeoutSeconds: 15,
			XHSRevenueTimeBasis:       "paid_time",
			XHSServiceFeeRate:         "0.06",
		}
	}
	if err := valid().ValidatePrivateSiteConfig(); err != nil {
		t.Fatalf("valid private_site config should pass, got: %v", err)
	}
	cases := []struct {
		name string
		mut  func(*AppConf)
	}{
		{"empty base_url", func(a *AppConf) { a.PrivateSiteBaseURL = "" }},
		{"non-http base_url", func(a *AppConf) { a.PrivateSiteBaseURL = "ftp://internal.corp.local" }},
		{"empty auth_header", func(a *AppConf) { a.PrivateSiteAuthHeader = "" }},
		{"empty api_token", func(a *AppConf) { a.PrivateSiteAPIToken = "   " }},
		{"empty orders_path", func(a *AppConf) { a.PrivateSiteOrdersPath = "" }},
		{"empty refunds_path", func(a *AppConf) { a.PrivateSiteRefundsPath = "" }},
		{"invalid amount_unit", func(a *AppConf) { a.PrivateSiteAmountUnit = "fen" }},
		{"invalid qps", func(a *AppConf) { a.PrivateSiteQPSLimit = 0 }},
		{"invalid timeout", func(a *AppConf) { a.PrivateSiteTimeoutSeconds = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := valid()
			tc.mut(cfg)
			if err := cfg.ValidatePrivateSiteConfig(); err == nil {
				t.Fatalf("%s: expected error, got nil", tc.name)
			}
		})
	}
}
