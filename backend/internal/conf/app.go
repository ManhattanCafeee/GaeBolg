package conf

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/log"
	"github.com/natefinch/lumberjack"
	"github.com/natholdallas/natools4go/fext"
	"github.com/natholdallas/natools4go/spew"
	"github.com/natholdallas/natools4go/strs"
	"github.com/natholdallas/natools4go/vipers"
	"github.com/shopspring/decimal"
	"gorm.io/gorm/logger"
)

type AppConf struct {
	Name          string
	Port          string
	ListenNetwork string
	Debug         bool
	Nginx         bool

	// jwt
	JwtUser string `validate:"required"`
	//JwtTechnician string `validate:"required"`
	JwtRoot string `validate:"required"`

	// cors
	CorsDev []string
	CorsPrd []string

	// proxy (obtain the real client IP behind a reverse proxy)
	ProxyHeader  string
	ProxyTrust   bool
	ProxyProxies []string

	// log
	LogLevelFiber log.Level
	LogLevelGorm  logger.LogLevel

	// smtp
	SMTPHost     string `validate:"required"`
	SMTPPort     int    `validate:"required"`
	SMTPFrom     string `validate:"required"`
	SMTPPassword string `validate:"required"`
	SMTPAddr     string

	// database
	DBName     string `validate:"required"`
	DBQuery    string `validate:"required"`
	DBPort     string `validate:"required"`
	DBHost     string `validate:"required"`
	DBUsername string `validate:"required"`
	DBPassword string

	// redis
	RedisHost     string
	RedisPort     string
	RedisIndex    int
	RedisPassword string

	// resources
	RWeb string `validate:"required"`
	RLog string `validate:"required"`
	//RCache string `validate:"required"`
	RMedia string `validate:"required"`

	// wechat
	WxSite            string `validate:"required"`
	WxSandbox         bool   // sandbox mode (only for payment API, true=sandbox, false=production)
	WxWebhook         string `validate:"required"`
	WxAppID           string `validate:"required"`
	WxSecret          string `validate:"required"`
	WxMch             string `validate:"required"`
	WxCert            string `validate:"required"`
	WxV3Sercret       string `validate:"required"`
	WxV2Sercret       string `validate:"required"`
	WxPubKey          string `validate:"required"`
	WxPayAPIURL       string // WeChat Pay API base URL (payment only; sandbox path added automatically)
	WxAPIClientKeyPem string `validate:"required"`
	WxPubKeyPem       string `validate:"required"`

	// rate
	RateSite       string `validate:"required"`
	RateCurrencies []string

	// oss (Aliyun OSS presigned direct upload, server-side signing with sub-user AK; when enabled=false upload endpoints return err.not.implement)
	OSSEnabled   bool
	OSSEndpoint  string
	OSSBucket    string
	OSSAKID      string
	OSSAKSecret  string
	OSSURLExpire int
	OSSPrefix    string
	OSSMaxSize   int

	// token (Refresh Token config)
	TokenAccessExpire      int `validate:"required"`
	TokenRefreshExpire     int `validate:"required"`
	TokenRefreshBytes      int `validate:"required"`
	TokenDeviceBind        bool
	TokenMaxDevicesPerUser int
	TokenRefreshLockTTL    int

	// crypto (password encryption)
	CryptoPasswordRSAPrivateKey string

	// login rate limit
	LoginRateLimitEnabled     bool
	LoginRateLimitMaxAttempts int
	LoginRateLimitWindowSec   int
	LoginRateLimitBlockSec    int

	// payment
	PaymentRetryMaxConcurrency           int
	PaymentBackgroundQueryMaxConcurrency int

	// xhs (Xiaohongshu Open Platform self-developed merchant app)
	XHSEnabled               bool
	XHSGateway               string
	XHSAppID                 string
	XHSAppSecret             string
	XHSRedirectURI           string
	XHSTokenEncSecret        string
	XHSQPSLimit              int
	XHSAfterSaleTimeUnit     string
	XHSRefundAmountUnit      string
	XHSRevenueTimeBasis      string
	XHSServiceFeeRate        string
	XHSProductSyncEnabled    bool
	XHSSettlementSyncEnabled bool
	XHSCpsSyncEnabled        bool
	XHSProductListMethod     string
	XHSSettlementBillMethod  string
	XHSCpsDetailMethod       string

	// open_api (external M2M API gateway)
	OpenAPIEnabled              bool
	OpenAPISecretEncKey         string
	OpenAPITimestampSkewSeconds int
	OpenAPIDefaultRateLimitRPM  int

	// private_site (enterprise private website internal REST API)
	PrivateSiteEnabled          bool
	PrivateSiteBaseURL          string
	PrivateSiteAuthHeader       string
	PrivateSiteAuthScheme       string
	PrivateSiteAPIToken         string
	PrivateSiteSellerID         string
	PrivateSiteOrdersPath       string
	PrivateSiteOrderDetailPath  string
	PrivateSiteRefundsPath      string
	PrivateSiteRefundDetailPath string
	PrivateSiteAmountUnit       string
	PrivateSiteQPSLimit         int
	PrivateSiteTimeoutSeconds   int

	// dashboard (Go SSR analytics dashboard)
	DashboardEnabled         bool
	DashboardPathPrefix      string
	DashboardAuthMode        string // none | token | jwt
	DashboardPreviewToken    string
	DashboardCacheTTLSeconds int
	DashboardFrameAncestors  string
}

func (a *AppConf) DebugMiddleware(c fiber.Ctx) error {
	if a.Debug {
		return c.Next()
	}
	return &fext.Fail{Status: fiber.StatusForbidden}
}

func (a *AppConf) NginxMiddleware(c fiber.Ctx) bool {
	return a.Nginx
}

func (a *AppConf) AllowOriginsFunc(origin string) bool {
	if a.Debug {
		return strs.AnyPrefix(origin, a.CorsDev...)
	} else {
		return strs.AnyPrefix(origin, a.CorsPrd...)
	}
}

func (a *AppConf) MkdirAll() {
	os.MkdirAll(a.RMedia, 0o777)
	os.MkdirAll(a.RLog, 0o777)
}

// GetWxPayAPIURL returns the WeChat Pay API base URL, automatically handling the sandbox path; for payment-related API calls only
func (a *AppConf) GetWxPayAPIURL() string {
	if a.WxSandbox {
		return a.WxSite + "/xdc/apiv2sandbox"
	}
	return a.WxSite
}

func (a *AppConf) LogWriter() io.Writer {
	return io.MultiWriter(os.Stdout, &lumberjack.Logger{
		Filename:   a.RLog + "/app.log",
		MaxSize:    10,
		MaxBackups: 7,
		MaxAge:     28,
		Compress:   true,
	})
}

func LoadApp() {
	vipers.Config(Flag.ConfName, Flag.ConfPath)
	App.Name = vipers.Get("app.name", "app")
	App.Port = vipers.Get("app.port", "8080")
	App.ListenNetwork = strings.ToLower(strings.TrimSpace(vipers.Get("app.listen_network", "tcp4")))
	if App.ListenNetwork == "" {
		App.ListenNetwork = "tcp4"
	}
	App.Debug = vipers.Get("app.debug", false)
	App.Nginx = vipers.Get("app.nginx", false)
	App.JwtUser = vipers.String("jwt.user")
	//App.JwtTechnician = vipers.String("jwt.technician")
	App.JwtRoot = vipers.String("jwt.root")
	App.CorsDev = vipers.StringSlice("cors.dev")
	App.CorsPrd = vipers.StringSlice("cors.prd")
	// real client IP from the reverse proxy (nginx etc.); only trust the header when the direct peer is in proxies
	App.ProxyHeader = vipers.Get("proxy.header", "X-Real-IP")
	App.ProxyTrust = vipers.Get("proxy.trust", true)
	App.ProxyProxies = vipers.StringSlice("proxy.proxies")
	if len(App.ProxyProxies) == 0 {
		App.ProxyProxies = []string{"127.0.0.1", "::1"}
	}
	App.LogLevelGorm = logger.LogLevel(vipers.Get("log.gorm", int(logger.Info)))
	App.LogLevelFiber = log.Level(vipers.Get("log.fiber", int(log.LevelDebug)))
	App.SMTPHost = vipers.String("smtp.host")
	App.SMTPPort = vipers.Int("smtp.port")
	App.SMTPFrom = vipers.String("smtp.from")
	App.SMTPPassword = vipers.String("smtp.password")
	App.SMTPAddr = fmt.Sprintf("%s:%d", App.SMTPHost, App.SMTPPort)
	App.DBName = vipers.String("db.name")
	App.DBPort = vipers.String("db.port")
	App.DBQuery = vipers.String("db.query")
	App.DBHost = vipers.String("db.host")
	App.DBUsername = vipers.String("db.username")
	App.DBPassword = vipers.String("db.password")
	App.RedisHost = vipers.Get("redis.host", "localhost")
	App.RedisPort = vipers.Get("redis.port", "6379")
	App.RedisIndex = vipers.Get("redis.index", 0)
	App.RedisPassword = vipers.Get("redis.password", "")
	App.RWeb = strs.TrimEnd(vipers.Get("resources.web", "web"), strs.Slash)
	App.RLog = strs.TrimEnd(vipers.Get("resources.log", "log"), strs.Slash)
	//App.RCache = strs.TrimEnd(vipers.String("resources.cache"), strs.Slash)
	App.RMedia = strs.TrimEnd(vipers.Get("resources.media", "media"), strs.Slash)
	App.WxSite = strs.TrimStart(vipers.String("wechat.site"), strs.Slash)
	App.WxSandbox = vipers.Get("wechat.sandbox", false)
	App.WxAppID = vipers.String("wechat.appid")
	App.WxSecret = vipers.String("wechat.secret")
	App.WxWebhook = vipers.String("wechat.pay.webhook")
	App.WxMch = vipers.String("wechat.pay.mch")
	App.WxCert = vipers.String("wechat.pay.cert")
	App.WxV2Sercret = vipers.String("wechat.pay.apiv2secret")
	App.WxV3Sercret = vipers.String("wechat.pay.apiv3secret")
	App.WxPubKey = vipers.String("wechat.pay.public-key")
	App.WxPayAPIURL = App.GetWxPayAPIURL()
	App.WxAPIClientKeyPem = vipers.String("wechat.pem.apiclient")
	App.WxPubKeyPem = vipers.String("wechat.pem.pub")
	App.RateSite = strs.TrimEnd(vipers.String("exchangerate.site"), strs.Slash)
	App.RateCurrencies = vipers.StringSlice("exchangerate.currencies")
	App.OSSEnabled = vipers.Get("oss.enabled", false)
	App.OSSEndpoint = vipers.Get("oss.endpoint", "oss-cn-hangzhou.aliyuncs.com")
	App.OSSBucket = vipers.Get("oss.bucket", "")
	App.OSSAKID = vipers.Get("oss.access_key_id", "")
	App.OSSAKSecret = vipers.Get("oss.access_key_secret", "")
	App.OSSURLExpire = vipers.Get("oss.url_expire", 7200)
	App.OSSPrefix = strings.Trim(vipers.Get("oss.prefix", "uploads"), "/")
	App.OSSMaxSize = vipers.Get("oss.max_size", 52428800)
	App.TokenAccessExpire = vipers.Get("token.access_expire", 3600)          // default 1 hour
	App.TokenRefreshExpire = vipers.Get("token.refresh_expire", 604800)      // default 7 days
	App.TokenRefreshBytes = vipers.Get("token.refresh_bytes", 32)            // default 32 bytes
	App.TokenDeviceBind = vipers.Get("token.device_bind", true)              // enabled by default
	App.TokenMaxDevicesPerUser = vipers.Get("token.max_devices_per_user", 5) // default 5
	App.TokenRefreshLockTTL = vipers.Get("token.refresh_lock_ttl", 5)        // default 5 seconds

	// RSA key for password encryption (optional; auto-generated at startup when unset)
	App.CryptoPasswordRSAPrivateKey = vipers.Get("crypto.password_rsa_private_key", "")

	// login rate limit config
	App.LoginRateLimitEnabled = vipers.Get("login_rate_limit.enabled", true)
	App.LoginRateLimitMaxAttempts = vipers.Get("login_rate_limit.max_attempts", 5)
	App.LoginRateLimitWindowSec = vipers.Get("login_rate_limit.window_seconds", 900)
	App.LoginRateLimitBlockSec = vipers.Get("login_rate_limit.block_seconds", 1800)

	// ✅ Load payment config
	App.PaymentRetryMaxConcurrency = vipers.Get("payment.retry_max_concurrency", 10)
	App.PaymentBackgroundQueryMaxConcurrency = vipers.Get("payment.background_query_max_concurrency", 10)

	// Xiaohongshu Open Platform config
	App.XHSEnabled = vipers.Get("xhs.enabled", false)
	App.XHSGateway = strings.TrimRight(vipers.Get("xhs.gateway", "https://ark.xiaohongshu.com/ark/open_api/v3/common_controller"), "/")
	App.XHSAppID = vipers.Get("xhs.app_id", "")
	App.XHSAppSecret = vipers.Get("xhs.app_secret", "")
	App.XHSRedirectURI = vipers.Get("xhs.redirect_uri", "")
	App.XHSTokenEncSecret = vipers.Get("xhs.token_enc_secret", "")
	App.XHSQPSLimit = vipers.Get("xhs.qps_limit", 5)
	if App.XHSQPSLimit <= 0 {
		App.XHSQPSLimit = 5
	}
	App.XHSAfterSaleTimeUnit = strings.ToLower(vipers.Get("xhs.after_sale_time_unit", "ms"))
	App.XHSRefundAmountUnit = strings.ToLower(vipers.Get("xhs.refund_amount_unit", "yuan"))
	App.XHSRevenueTimeBasis = strings.ToLower(vipers.Get("xhs.revenue_time_basis", "paid_time"))
	App.XHSServiceFeeRate = vipers.Get("xhs.service_fee_rate", "0.06")
	App.XHSProductSyncEnabled = vipers.Get("xhs.product_sync_enabled", true)
	App.XHSSettlementSyncEnabled = vipers.Get("xhs.settlement_sync_enabled", true)
	App.XHSCpsSyncEnabled = vipers.Get("xhs.cps_sync_enabled", false)
	App.XHSProductListMethod = strings.TrimSpace(vipers.Get("xhs.product_list_method", "product.getDetailItemList"))
	App.XHSSettlementBillMethod = strings.TrimSpace(vipers.Get("xhs.settlement_bill_method", "finance.getMonthSettleBillUrl"))
	App.XHSCpsDetailMethod = strings.TrimSpace(vipers.Get("xhs.cps_detail_method", "order.getCpsUserSettleDetail"))

	// Open API gateway config
	App.OpenAPIEnabled = vipers.Get("open_api.enabled", false)
	App.OpenAPISecretEncKey = vipers.Get("open_api.secret_enc_key", "")
	App.OpenAPITimestampSkewSeconds = vipers.Get("open_api.timestamp_skew_seconds", 300)
	App.OpenAPIDefaultRateLimitRPM = vipers.Get("open_api.default_rate_limit_rpm", 120)

	// Enterprise private site internal API config
	App.PrivateSiteEnabled = vipers.Get("private_site.enabled", false)
	App.PrivateSiteBaseURL = strings.TrimRight(strings.TrimSpace(vipers.Get("private_site.base_url", "")), "/")
	App.PrivateSiteAuthHeader = strings.TrimSpace(vipers.Get("private_site.auth_header", "Authorization"))
	App.PrivateSiteAuthScheme = strings.TrimSpace(vipers.Get("private_site.auth_scheme", "Bearer"))
	App.PrivateSiteAPIToken = strings.TrimSpace(vipers.Get("private_site.api_token", ""))
	App.PrivateSiteSellerID = strings.TrimSpace(vipers.Get("private_site.seller_id", "default"))
	if App.PrivateSiteSellerID == "" {
		App.PrivateSiteSellerID = "default"
	}
	App.PrivateSiteOrdersPath = strings.TrimSpace(vipers.Get("private_site.orders_path", "/internal/v1/orders"))
	App.PrivateSiteOrderDetailPath = strings.TrimSpace(vipers.Get("private_site.order_detail_path", ""))
	App.PrivateSiteRefundsPath = strings.TrimSpace(vipers.Get("private_site.refunds_path", "/internal/v1/refunds"))
	App.PrivateSiteRefundDetailPath = strings.TrimSpace(vipers.Get("private_site.refund_detail_path", ""))
	App.PrivateSiteAmountUnit = strings.ToLower(strings.TrimSpace(vipers.Get("private_site.amount_unit", "yuan")))
	App.PrivateSiteQPSLimit = vipers.Get("private_site.qps_limit", 10)
	if App.PrivateSiteQPSLimit <= 0 {
		App.PrivateSiteQPSLimit = 10
	}
	App.PrivateSiteTimeoutSeconds = vipers.Get("private_site.timeout_seconds", 15)
	if App.PrivateSiteTimeoutSeconds <= 0 {
		App.PrivateSiteTimeoutSeconds = 15
	}

	// Go SSR analytics dashboard config
	App.DashboardEnabled = vipers.Get("dashboard.enabled", false)
	App.DashboardPathPrefix = NormalizeDashboardPathPrefix(vipers.Get("dashboard.path_prefix", "/dashboard"))
	App.DashboardAuthMode = strings.ToLower(strings.TrimSpace(vipers.Get("dashboard.auth_mode", "none")))
	if App.DashboardAuthMode == "" {
		App.DashboardAuthMode = "none"
	}
	App.DashboardPreviewToken = strings.TrimSpace(vipers.Get("dashboard.preview_token", ""))
	App.DashboardCacheTTLSeconds = vipers.Get("dashboard.cache_ttl_seconds", 60)
	App.DashboardFrameAncestors = strings.TrimSpace(vipers.Get("dashboard.frame_ancestors", ""))

	App.MkdirAll()
	vipers.Validate(App)
	if err := App.checkPlaceholders(); err != nil {
		log.Fatalf("Config validation failed: %v", err)
	}
	if err := App.ValidateListenConfig(); err != nil {
		log.Fatalf("Listen config validation failed: %v", err)
	}
	if err := App.ValidateXHSConfig(); err != nil {
		log.Fatalf("XHS config validation failed: %v", err)
	}
	if err := App.ValidatePrivateSiteConfig(); err != nil {
		log.Fatalf("PrivateSite config validation failed: %v", err)
	}
	if err := App.ValidateRevenueConfig(); err != nil {
		log.Fatalf("Revenue config validation failed: %v", err)
	}
	if err := App.ValidateOpenAPIConfig(); err != nil {
		log.Fatalf("OpenAPI config validation failed: %v", err)
	}
	if err := App.ValidateDashboardConfig(); err != nil {
		log.Fatalf("Dashboard config validation failed: %v", err)
	}

	// init
	spew.SetPrinter(log.Debugf)
	log.SetLevel(App.LogLevelFiber)
	log.SetOutput(App.LogWriter())
	fext.SetDebugMode(App.Debug)
	fext.SetErrorFunc(func(err error) { log.Error(err) })

	// xdg support
	//if dir, err := os.UserCacheDir(); err == nil {
	//	App.RCache = dir + strs.ToStart(App.RCache, strs.Slash)
	//}
}

// checkPlaceholders detects required secret fields that are still conf.example.toml placeholders in production mode (debug=false).
// Skipped in development mode: after cloning, cp conf.example.toml conf.toml is enough to start locally (with docker-compose).
func (a *AppConf) checkPlaceholders() error {
	if a.Debug {
		return nil
	}
	secrets := []struct {
		field string
		got   string
	}{
		{"jwt.user", a.JwtUser},
		{"jwt.root", a.JwtRoot},
		{"smtp.from", a.SMTPFrom},
		{"smtp.password", a.SMTPPassword},
		{"db.password", a.DBPassword},
		{"wechat.appid", a.WxAppID},
		{"wechat.secret", a.WxSecret},
		{"wechat.pay.webhook", a.WxWebhook},
		{"wechat.pay.mch", a.WxMch},
		{"wechat.pay.cert", a.WxCert},
		{"wechat.pay.apiv2secret", a.WxV2Sercret},
		{"wechat.pay.apiv3secret", a.WxV3Sercret},
		{"wechat.pay.public-key", a.WxPubKey},
		{"exchangerate.site", a.RateSite},
	}
	if a.OSSEnabled {
		secrets = append(secrets,
			[]struct {
				field string
				got   string
			}{
				{"oss.bucket", a.OSSBucket},
				{"oss.access_key_id", a.OSSAKID},
				{"oss.access_key_secret", a.OSSAKSecret},
			}...,
		)
	}
	if a.XHSEnabled {
		secrets = append(secrets,
			[]struct {
				field string
				got   string
			}{
				{"xhs.app_id", a.XHSAppID},
				{"xhs.app_secret", a.XHSAppSecret},
				{"xhs.redirect_uri", a.XHSRedirectURI},
				{"xhs.token_enc_secret", a.XHSTokenEncSecret},
			}...,
		)
	}
	if a.OpenAPIEnabled {
		secrets = append(secrets, struct {
			field string
			got   string
		}{"open_api.secret_enc_key", a.OpenAPISecretEncKey})
	}
	if a.PrivateSiteEnabled {
		secrets = append(secrets,
			[]struct {
				field string
				got   string
			}{
				{"private_site.base_url", a.PrivateSiteBaseURL},
				{"private_site.api_token", a.PrivateSiteAPIToken},
			}...,
		)
	}
	if a.DashboardEnabled && strings.EqualFold(strings.TrimSpace(a.DashboardAuthMode), "token") {
		secrets = append(secrets, struct {
			field string
			got   string
		}{"dashboard.preview_token", a.DashboardPreviewToken})
	}
	var bad []string
	for _, s := range secrets {
		val := strings.TrimSpace(s.got)
		if isPlaceholderValue(val) {
			bad = append(bad, s.field)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("The following fields in conf.toml are still example placeholders: %s. Fill in real values (see conf.example.toml)", strings.Join(bad, ", "))
	}
	return nil
}

func isPlaceholderValue(val string) bool {
	return val == "" || strings.Contains(val, "CHANGE_ME") || strings.Contains(val, "example.com") ||
		val == "changeme" || val == "1900000000" || strings.HasPrefix(val, "0123456789abcdef") ||
		strings.HasPrefix(val, "wx0000000000000000")
}

// EffectiveXHSTokenEncSecret returns the AES key seed for encrypting XHS OAuth tokens at rest.
// Only falls back to JwtRoot in development mode (debug=true) when token_enc_secret is empty or a placeholder.
// In production mode (debug=false), a dedicated non-placeholder xhs.token_enc_secret is strictly required.
func (a *AppConf) EffectiveXHSTokenEncSecret() (string, error) {
	s := strings.TrimSpace(a.XHSTokenEncSecret)
	if !isPlaceholderValue(s) {
		return s, nil
	}
	if a.Debug {
		fallback := strings.TrimSpace(a.JwtRoot)
		if fallback != "" {
			return fallback, nil
		}
		return "", fmt.Errorf("xhs.token_enc_secret is unset and jwt.root fallback is empty")
	}
	return "", fmt.Errorf("xhs.token_enc_secret must be set to a non-placeholder value when debug=false")
}

// ValidateXHSConfig validates Xiaohongshu Open Platform configuration when enabled.
func (a *AppConf) ValidateXHSConfig() error {
	if !a.XHSEnabled {
		return nil
	}
	if strings.TrimSpace(a.XHSGateway) == "" {
		return fmt.Errorf("xhs.gateway is required when xhs.enabled=true")
	}
	if strings.TrimSpace(a.XHSAppID) == "" {
		return fmt.Errorf("xhs.app_id is required when xhs.enabled=true")
	}
	if strings.TrimSpace(a.XHSAppSecret) == "" {
		return fmt.Errorf("xhs.app_secret is required when xhs.enabled=true")
	}
	if strings.TrimSpace(a.XHSRedirectURI) == "" {
		return fmt.Errorf("xhs.redirect_uri is required when xhs.enabled=true")
	}
	if _, err := a.EffectiveXHSTokenEncSecret(); err != nil {
		return err
	}
	if a.XHSAfterSaleTimeUnit != "ms" && a.XHSAfterSaleTimeUnit != "s" {
		return fmt.Errorf("xhs.after_sale_time_unit must be 'ms' or 's', got %q", a.XHSAfterSaleTimeUnit)
	}
	if a.XHSRefundAmountUnit != "yuan" && a.XHSRefundAmountUnit != "cent" {
		return fmt.Errorf("xhs.refund_amount_unit must be 'yuan' or 'cent', got %q", a.XHSRefundAmountUnit)
	}
	return a.ValidateRevenueConfig()
}

// ValidateRevenueConfig validates revenue aggregation settings (revenue_time_basis and service_fee_rate)
// independently of xhs.enabled so offline DWS rebuilds and revenue queries cannot silently consume invalid values.
func (a *AppConf) ValidateRevenueConfig() error {
	basis := strings.ToLower(strings.TrimSpace(a.XHSRevenueTimeBasis))
	if basis != "paid_time" && basis != "order_time" {
		return fmt.Errorf("xhs.revenue_time_basis must be 'paid_time' or 'order_time', got %q", a.XHSRevenueTimeBasis)
	}
	feeRate, err := decimal.NewFromString(strings.TrimSpace(a.XHSServiceFeeRate))
	if err != nil || feeRate.IsNegative() || feeRate.GreaterThan(decimal.NewFromInt(1)) {
		return fmt.Errorf("xhs.service_fee_rate must be a decimal between 0 and 1, got %q", a.XHSServiceFeeRate)
	}
	return nil
}

// EffectiveOpenAPISecretEncKey returns the AES key seed for encrypting OpenAPI client HMAC secrets at rest.
// Only falls back to JwtRoot in development mode (debug=true) when secret_enc_key is empty or a placeholder.
// In production mode (debug=false), a dedicated non-placeholder open_api.secret_enc_key is strictly required.
func (a *AppConf) EffectiveOpenAPISecretEncKey() (string, error) {
	s := strings.TrimSpace(a.OpenAPISecretEncKey)
	if !isPlaceholderValue(s) {
		return s, nil
	}
	if a.Debug {
		fallback := strings.TrimSpace(a.JwtRoot)
		if fallback != "" {
			return fallback, nil
		}
		return "", fmt.Errorf("open_api.secret_enc_key is unset and jwt.root fallback is empty")
	}
	return "", fmt.Errorf("open_api.secret_enc_key must be set to a non-placeholder value when debug=false")
}

// ValidateOpenAPIConfig validates external M2M Open API gateway settings when enabled.
func (a *AppConf) ValidateOpenAPIConfig() error {
	if !a.OpenAPIEnabled {
		return nil
	}
	if _, err := a.EffectiveOpenAPISecretEncKey(); err != nil {
		return err
	}
	if a.OpenAPITimestampSkewSeconds <= 0 {
		return fmt.Errorf("open_api.timestamp_skew_seconds must be > 0, got %d", a.OpenAPITimestampSkewSeconds)
	}
	if a.OpenAPIDefaultRateLimitRPM <= 0 {
		return fmt.Errorf("open_api.default_rate_limit_rpm must be > 0, got %d", a.OpenAPIDefaultRateLimitRPM)
	}
	return nil
}

// ValidatePrivateSiteConfig validates enterprise private-site internal API settings when enabled.
func (a *AppConf) ValidatePrivateSiteConfig() error {
	if !a.PrivateSiteEnabled {
		return nil
	}
	baseURL := strings.TrimSpace(a.PrivateSiteBaseURL)
	if baseURL == "" {
		return fmt.Errorf("private_site.base_url is required when private_site.enabled=true")
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("private_site.base_url must be a valid http(s) URL, got %q", a.PrivateSiteBaseURL)
	}
	if strings.TrimSpace(a.PrivateSiteAuthHeader) == "" {
		return fmt.Errorf("private_site.auth_header is required when private_site.enabled=true")
	}
	if strings.TrimSpace(a.PrivateSiteAPIToken) == "" {
		return fmt.Errorf("private_site.api_token is required when private_site.enabled=true")
	}
	if strings.TrimSpace(a.PrivateSiteOrdersPath) == "" {
		return fmt.Errorf("private_site.orders_path is required when private_site.enabled=true")
	}
	if strings.TrimSpace(a.PrivateSiteRefundsPath) == "" {
		return fmt.Errorf("private_site.refunds_path is required when private_site.enabled=true")
	}
	unit := strings.ToLower(strings.TrimSpace(a.PrivateSiteAmountUnit))
	if unit != "yuan" && unit != "cent" {
		return fmt.Errorf("private_site.amount_unit must be 'yuan' or 'cent', got %q", a.PrivateSiteAmountUnit)
	}
	if a.PrivateSiteQPSLimit <= 0 {
		return fmt.Errorf("private_site.qps_limit must be > 0, got %d", a.PrivateSiteQPSLimit)
	}
	if a.PrivateSiteTimeoutSeconds <= 0 {
		return fmt.Errorf("private_site.timeout_seconds must be > 0, got %d", a.PrivateSiteTimeoutSeconds)
	}
	return a.ValidateRevenueConfig()
}

// NormalizeDashboardPathPrefix normalizes a dashboard mount prefix to "/segment" form without trailing slash.
func NormalizeDashboardPathPrefix(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "/dashboard"
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	if len(s) > 1 {
		s = strings.TrimRight(s, "/")
		if s == "" {
			return "/"
		}
	}
	return s
}

// EffectiveListenNetwork returns a valid Fiber listener network (defaulting to "tcp4").
func (a *AppConf) EffectiveListenNetwork() string {
	net := strings.ToLower(strings.TrimSpace(a.ListenNetwork))
	if net == "" {
		return "tcp4"
	}
	return net
}

// ValidateListenConfig validates app.listen_network.
func (a *AppConf) ValidateListenConfig() error {
	net := a.EffectiveListenNetwork()
	if net != "tcp" && net != "tcp4" && net != "tcp6" {
		return fmt.Errorf("app.listen_network must be 'tcp', 'tcp4', or 'tcp6', got %q", a.ListenNetwork)
	}
	return nil
}

// ValidateDashboardConfig validates Go SSR dashboard settings when enabled.
func (a *AppConf) ValidateDashboardConfig() error {
	if !a.DashboardEnabled {
		return nil
	}
	prefix := NormalizeDashboardPathPrefix(a.DashboardPathPrefix)
	if !isSafeLiteralPathPrefix(prefix) {
		return fmt.Errorf("dashboard.path_prefix must be a non-root literal URL path using only [A-Za-z0-9._-/] segments, got %q", a.DashboardPathPrefix)
	}
	lowerPrefix := strings.ToLower(prefix)
	reserved := []string{"/api", "/open", "/root", "/docs", "/media"}
	for _, r := range reserved {
		if lowerPrefix == r || strings.HasPrefix(lowerPrefix, r+"/") {
			return fmt.Errorf("dashboard.path_prefix %q conflicts with reserved route prefix %q", prefix, r)
		}
	}
	mode := strings.ToLower(strings.TrimSpace(a.DashboardAuthMode))
	if mode == "" {
		mode = "none"
	}
	if mode != "none" && mode != "token" && mode != "jwt" {
		return fmt.Errorf("dashboard.auth_mode must be 'none', 'token', or 'jwt', got %q", a.DashboardAuthMode)
	}
	if mode == "none" && !a.Debug {
		return fmt.Errorf("dashboard.auth_mode='none' is not allowed when debug=false; set auth_mode='token' or 'jwt'")
	}
	if mode == "token" {
		tok := strings.TrimSpace(a.DashboardPreviewToken)
		if tok == "" {
			return fmt.Errorf("dashboard.preview_token is required when dashboard.auth_mode='token'")
		}
		if !a.Debug && isPlaceholderValue(tok) {
			return fmt.Errorf("dashboard.preview_token must not be a placeholder when debug=false")
		}
	}
	if a.DashboardCacheTTLSeconds < 0 {
		return fmt.Errorf("dashboard.cache_ttl_seconds must be >= 0, got %d", a.DashboardCacheTTLSeconds)
	}
	if strings.ContainsAny(a.DashboardFrameAncestors, "\r\n;") {
		return fmt.Errorf("dashboard.frame_ancestors contains invalid header characters")
	}
	return nil
}

// isSafeLiteralPathPrefix validates that prefix is a non-root URL path whose slash-separated segments
// contain only safe literal characters ([A-Za-z0-9._-]) and no Fiber route metacharacters (*, +, :, ?, etc.).
func isSafeLiteralPathPrefix(prefix string) bool {
	if len(prefix) <= 1 || !strings.HasPrefix(prefix, "/") {
		return false
	}
	segments := strings.Split(prefix[1:], "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
		for i := 0; i < len(seg); i++ {
			ch := seg[i]
			ok := (ch >= 'a' && ch <= 'z') ||
				(ch >= 'A' && ch <= 'Z') ||
				(ch >= '0' && ch <= '9') ||
				ch == '-' || ch == '_' || ch == '.'
			if !ok {
				return false
			}
		}
	}
	return true
}
