// Package srv to setup fiber app's router
package srv

import (
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/docs"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/base"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/dashboard"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/open"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/root"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/log"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/gofiber/fiber/v3/middleware/static"
	"github.com/natholdallas/natools4go/fext"
	"github.com/yokeTH/gofiber-scalar/scalar/v3"
)

func Setup() {

	if err := client.InitWechat(); err != nil {
		log.Errorf("wechat pay init failed: %v", err)
	}

	if err := client.InitOSS(); err != nil {
		// startup validation: oss.enabled=true with unusable config/STS → terminate the process (deliberately different from InitWechat's Errorf semantics)
		log.Fatalf("oss init failed: %v", err)
	}

	app := fiber.New(fiber.Config{
		AppName:            conf.App.Name,
		ErrorHandler:       fext.ErrorHandler,
		ProxyHeader:        conf.App.ProxyHeader,
		EnableIPValidation: true,
		TrustProxy:         conf.App.ProxyTrust,
		TrustProxyConfig:   fiber.TrustProxyConfig{Proxies: conf.App.ProxyProxies},
	})
	app.Use(cors.New(cors.Config{
		AllowOriginsFunc: conf.App.AllowOriginsFunc,
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"},
		AllowHeaders: []string{
			"Content-Type", "Authorization", "X-User-ID", "X-Active-Store-ID",
			"X-App-Key", "X-Timestamp", "X-Nonce", "X-Signature",
		},
		ExposeHeaders: []string{"Content-Length"},
	}))
	if conf.App.DashboardEnabled {
		dashboard.Setup(app)
	}
	app.Use("/", static.New(conf.App.RWeb, static.Config{
		Next: conf.App.NginxMiddleware,
	}))
	app.Use("/media", static.New(conf.App.RMedia, static.Config{
		Next: conf.App.NginxMiddleware,
	}))
	app.Get("/docs/*", scalar.New(scalar.Config{
		Theme:             scalar.ThemeSaturn,
		FileContentString: docs.SwaggerInfo.ReadDoc(),
		Title:             "API Documentation",
	}))
	base.Setup(app.Group("/api/v1"))
	open.Setup(app.Group("/open/api/v1"))
	root.Setup(app.Group("/root/api/v1"))

	if err := app.Listen(":"+conf.App.Port, fiber.ListenConfig{
		ListenerNetwork: conf.App.EffectiveListenNetwork(),
	}); err != nil {
		log.Error(err)
	}
}
