// Package dashboard serves the Go SSR revenue & after-sales analytics dashboard backed directly by revenue.Engine.
package dashboard

import (
	_ "embed"
	"html/template"
	"log"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/auth"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"
	revstore "github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue/store"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/task"

	"github.com/gofiber/fiber/v3"
)

//go:embed assets/dashboard.html
var dashboardHTMLTemplate string

var parsedDashboardTemplate = template.Must(template.New("dashboard").Parse(dashboardHTMLTemplate))

// Deps bundles injectable dependencies for the SSR dashboard router (used by Setup and offline unit tests).
type Deps struct {
	ConfigProvider RuntimeConfigProvider
	Engine         *revenue.Engine
	Cache          SnapshotCache
	JWTHandlers    []fiber.Handler
	NowFunc        func() time.Time
	DisableLogger  bool
}

// Setup mounts the Go SSR dashboard at conf.App.DashboardPathPrefix backed by global MySQL/Redis.
func Setup(app *fiber.App) {
	cfg, err := task.RevenueEngineConfig()
	if err != nil {
		log.Printf("[srv][dashboard] invalid revenue config (%v); falling back to defaults", err)
		cfg = revenue.DefaultEngineConfig()
	}
	engine := revenue.NewEngine(revstore.NewGormRepository(db.Tx), cfg)

	sjwt := auth.NewSecureJwtWithExpiry(
		conf.App.JwtRoot,
		time.Duration(conf.App.TokenAccessExpire)*time.Second,
	)
	prefix := conf.NormalizeDashboardPathPrefix(conf.App.DashboardPathPrefix)
	SetupWithDeps(app.Group(prefix), Deps{
		ConfigProvider: DefaultRuntimeConfigProvider,
		Engine:         engine,
		Cache:          NewRedisCache(db.Rx),
		JWTHandlers:    []fiber.Handler{sjwt.Middleware(), auth.RequirePermission("xhs.view")},
		NowFunc:        time.Now,
	})
}

// SetupWithDeps mounts all SSR dashboard routes using the supplied dependencies.
func SetupWithDeps(group fiber.Router, deps Deps) {
	if deps.ConfigProvider == nil {
		deps.ConfigProvider = DefaultRuntimeConfigProvider
	}
	if !deps.DisableLogger {
		group.Use(internal.FastLogger("DASHBOARD"))
	}
	group.Use(securityHeadersMiddleware(deps.ConfigProvider))

	// When startup auth_mode is "jwt", mount the full JWT+RBAC middleware stack natively on the Fiber group
	// so multi-handler c.Next() chains execute cleanly. Otherwise use the dynamic authMiddleware guard.
	initialCfg := deps.ConfigProvider()
	if strings.EqualFold(strings.TrimSpace(initialCfg.AuthMode), "jwt") && len(deps.JWTHandlers) > 0 {
		group.Use(func(c fiber.Ctx) error {
			if !deps.ConfigProvider().Enabled {
				return authMiddleware(deps.ConfigProvider, deps.JWTHandlers)(c)
			}
			return c.Next()
		})
		for _, h := range deps.JWTHandlers {
			group.Use(h)
		}
	} else {
		group.Use(authMiddleware(deps.ConfigProvider, deps.JWTHandlers))
	}

	h := newDashboardHandler(deps, parsedDashboardTemplate)

	group.Get("/", h.Page)

	api := group.Group("/api")
	api.Get("/snapshot", h.Snapshot)
	api.Get("/filters", h.Filters)
	api.Get("/summary", h.Summary)
	api.Get("/trend", h.Trend)
	api.Get("/breakdown", h.Breakdown)
	api.Get("/products", h.Products)
	api.Get("/refund-analysis", h.RefundAnalysis)
	api.Get("/target-gap", h.TargetGap)
	api.Get("/presale", h.Presale)
	api.Get("/draw", h.Draw)
}
