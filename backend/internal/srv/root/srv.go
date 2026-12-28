package root

import (
	"log"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/auth"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
)

var sjwt = auth.NewSecureJwtWithExpiry(
	conf.App.JwtRoot,
	time.Duration(conf.App.TokenAccessExpire)*time.Second,
)

func Setup(api fiber.Router) {
	tokenCfg := internal.TokenConfig{
		AccessExpire:      conf.App.TokenAccessExpire,
		RefreshExpire:     conf.App.TokenRefreshExpire,
		RefreshBytes:      conf.App.TokenRefreshBytes,
		DeviceBind:        conf.App.TokenDeviceBind,
		MaxDevicesPerUser: conf.App.TokenMaxDevicesPerUser,
		RefreshLockTTL:    conf.App.TokenRefreshLockTTL,
	}
	tm := internal.NewTokenManager(db.Rx, tokenCfg)
	InitTokenManager(tm)

	pc, err := auth.NewPasswordCrypto(db.Rx, conf.App.CryptoPasswordRSAPrivateKey)
	if err != nil {
		log.Printf("[srv] failed to init password crypto: %v", err)
	} else {
		InitPasswordCrypto(pc)
	}

	rateLimitCfg := internal.LoginRateLimitConfig{
		Enabled:       conf.App.LoginRateLimitEnabled,
		MaxAttempts:   conf.App.LoginRateLimitMaxAttempts,
		WindowSeconds: conf.App.LoginRateLimitWindowSec,
		BlockSeconds:  conf.App.LoginRateLimitBlockSec,
	}
	ipBans := internal.NewIpBanService(db.Rx, db.Tx)
	InitIpBanService(ipBans)
	loginLimiter := internal.NewLoginRateLimiter(db.Rx, rateLimitCfg, ipBans)

	api.Use(internal.FastLogger("ROOT"))
	mw := sjwt.Middleware()
	asm := auth.ActiveStoreMiddleware

	rp := auth.RequirePermission

	authGroup := api.Group("/auth")
	authGroup.Post("/signin", loginLimiter.Middleware(), SignIn)
	authGroup.Post("/signin-wechat", loginLimiter.Middleware(), StaffWxSignIn)
	authGroup.Post("/signin-bind", loginLimiter.Middleware(), SignInBind)
	if conf.App.WxSandbox {
		authGroup.Post("/dev-signin", DevSignIn)
	}
	authGroup.Get("/me", mw, asm, Me)
	authGroup.Put("/profile", mw, asm, UpdateProfile)
	authGroup.Post("/refresh", RefreshToken)
	authGroup.Post("/logout", mw, asm, Logout)
	authGroup.Post("/logout-all", mw, asm, LogoutAll)
	authGroup.Get("/password-pubkey", PasswordPubKey)

	sysUser := api.Group("/sys-user", mw, asm)
	sysUser.Get("/", rp("admin.view"), ListAdmins)
	sysUser.Get("/:id", rp("admin.view"), GetAdmin)
	sysUser.Post("/", rp("admin.create"), CreateAdmin)
	sysUser.Put("/:id", rp("admin.update"), UpdateAdmin)
	sysUser.Delete("/:id", rp("admin.delete"), DeleteAdmin)

	store := api.Group("/store", mw, asm)
	store.Get("/", rp("store.view"), ListStores)
	store.Get("/:id", rp("store.view"), GetStore)
	store.Post("/", rp("store.create"), CreateStore)
	store.Put("/:id", rp("store.update"), UpdateStore)
	store.Delete("/:id", rp("store.delete"), DeleteStore)
	store.Patch("/:id/status", rp("store.status"), ToggleStoreStatus)

	media := api.Group("/media", mw, asm)
	media.Get("/", rp("media.manage"), ListMedia)
	media.Delete("/:id", rp("media.manage"), DeleteMedia)

	oss := api.Group("/oss", mw, asm)
	oss.Post("/ticket", rp("media.upload"), TicketOss)
	oss.Post("/confirm", rp("media.upload"), ConfirmMedia)

	role := api.Group("/role", mw, asm)
	role.Get("/", rp("role.view"), ListRoles)
	role.Get("/:id", rp("role.view"), GetRole)
	role.Post("/", rp("role.create"), CreateRole)
	role.Put("/:id", rp("role.update"), UpdateRole)
	role.Delete("/:id", rp("role.delete"), DeleteRole)

	api.Get("/permission", mw, asm, rp("role.view"), ListPermissions)

	cfg := api.Group("/system-config", mw, asm)
	cfg.Get("/", rp("admin.view"), ListSystemConfigs)
	cfg.Put("/", rp("admin.update"), SetSystemConfig)
	ipBan := api.Group("/ip-ban", mw, asm)
	ipBan.Get("/", rp("ipban.view"), ListIpBans)
	ipBan.Post("/", rp("ipban.manage"), BanIp)
	ipBan.Post("/unban", rp("ipban.manage"), UnbanIp)

	xhsGroup := api.Group("/xhs", mw, asm)
	xhsGroup.Get("/auth-url", rp("xhs.manage"), GetXHSAuthURL)
	xhsGroup.Post("/oauth/exchange", rp("xhs.manage"), ExchangeXHSOAuth)
	xhsGroup.Post("/oauth/refresh/:sellerId", rp("xhs.manage"), RefreshXHSOAuth)
	xhsGroup.Get("/shops", rp("xhs.view"), ListXHSShops)

	syncGroup := api.Group("/sync", mw, asm)
	syncGroup.Get("/checkpoints", rp("xhs.view"), ListSyncCheckpoints)
	syncGroup.Post("/trigger", rp("xhs.sync"), TriggerSync)
	syncGroup.Post("/rebuild-dws", rp("xhs.sync"), RebuildDWS)
	syncGroup.Post("/replay", rp("xhs.sync"), ReplayRawFacts)
	syncGroup.Post("/xhs-enrichment", rp("xhs.sync"), TriggerXHSEnrichment)

	revCfg := api.Group("/revenue-cfg", mw, asm)
	revCfg.Get("/sku-mappings", rp("revenue_cfg.view"), ListSkuMappings)
	revCfg.Get("/sku-mappings/unmapped", rp("revenue_cfg.view"), ListUnmappedSkus)
	revCfg.Get("/sku-mappings/export", rp("revenue_cfg.view"), ExportSkuMappingsCSV)
	revCfg.Post("/sku-mappings/import", rp("revenue_cfg.manage"), ImportSkuMappingsTable)
	revCfg.Post("/sku-mappings", rp("revenue_cfg.manage"), UpsertSkuMapping)
	revCfg.Put("/sku-mappings", rp("revenue_cfg.manage"), BatchUpsertSkuMappings)
	revCfg.Put("/sku-mappings/:id", rp("revenue_cfg.manage"), UpdateSkuMapping)
	revCfg.Delete("/sku-mappings/:id", rp("revenue_cfg.manage"), DeleteSkuMapping)

	revCfg.Get("/refund-reasons", rp("revenue_cfg.view"), ListRefundReasons)
	revCfg.Post("/refund-reasons", rp("revenue_cfg.manage"), UpsertRefundReason)
	revCfg.Put("/refund-reasons", rp("revenue_cfg.manage"), BatchUpsertRefundReasons)
	revCfg.Put("/refund-reasons/:id", rp("revenue_cfg.manage"), UpdateRefundReason)
	revCfg.Delete("/refund-reasons/:id", rp("revenue_cfg.manage"), DeleteRefundReason)

	revCfg.Get("/monthly-targets", rp("revenue_cfg.view"), ListMonthlyTargets)
	revCfg.Get("/monthly-targets/export", rp("revenue_cfg.view"), ExportMonthlyTargetsCSV)
	revCfg.Post("/monthly-targets/import", rp("revenue_cfg.manage"), ImportMonthlyTargetsTable)
	revCfg.Post("/monthly-targets", rp("revenue_cfg.manage"), UpsertMonthlyTarget)
	revCfg.Put("/monthly-targets", rp("revenue_cfg.manage"), BatchUpsertMonthlyTargets)
	revCfg.Put("/monthly-targets/:id", rp("revenue_cfg.manage"), UpdateMonthlyTarget)
	revCfg.Delete("/monthly-targets/:id", rp("revenue_cfg.manage"), DeleteMonthlyTarget)

	revCfg.Get("/settlements", rp("revenue_cfg.view"), ListMonthlySettlements)
	revCfg.Put("/settlements", rp("revenue_cfg.manage"), UpsertMonthlySettlement)
	revCfg.Get("/freight-rates", rp("revenue_cfg.view"), GetFreightRates)
	revCfg.Put("/freight-rates", rp("revenue_cfg.manage"), UpdateFreightRates)
	revCfg.Get("/inventory-snapshots", rp("revenue_cfg.view"), ListInventorySnapshots)
	revCfg.Get("/cps-details", rp("revenue_cfg.view"), ListOrderCpsDetails)

	openClients := api.Group("/open-clients", mw, asm)
	openClients.Get("/", rp("open_client.view"), ListOpenClients)
	openClients.Get("/:id", rp("open_client.view"), GetOpenClient)
	openClients.Post("/", rp("open_client.manage"), CreateOpenClient)
	openClients.Put("/:id", rp("open_client.manage"), UpdateOpenClient)
	openClients.Post("/:id/rotate-secret", rp("open_client.manage"), RotateOpenClientSecret)
	openClients.Delete("/:id", rp("open_client.manage"), DeleteOpenClient)
}
