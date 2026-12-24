// Package open exposes the external M2M Open API gateway (/open/api/v1) for revenue analytics and incremental sync.
package open

import (
	"log"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"
	revstore "github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue/store"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/task"

	"github.com/gofiber/fiber/v3"
)

// Deps bundles injectable dependencies for the Open API router (used by Setup and offline unit tests).
type Deps struct {
	ConfigProvider RuntimeConfigProvider
	Clients        ClientStore
	Nonces         NonceStore
	Limiter        RateLimiter
	Engine         *revenue.Engine
	Sync           SyncReader
	NowFunc        func() time.Time
	DisableLogger  bool
}

// Setup mounts /open/api/v1 backed by the initialized global database, Redis, and revenue engine.
func Setup(api fiber.Router) {
	cfg, err := task.RevenueEngineConfig()
	if err != nil {
		log.Printf("[srv][open] invalid revenue config (%v); falling back to defaults", err)
		cfg = revenue.DefaultEngineConfig()
	}
	engine := revenue.NewEngine(revstore.NewGormRepository(db.Tx), cfg)
	SetupWithDeps(api, Deps{
		ConfigProvider: DefaultRuntimeConfigProvider,
		Clients:        NewGormClientStore(db.Tx),
		Nonces:         NewRedisNonceStore(db.Rx),
		Limiter:        NewRedisRateLimiter(db.Rx),
		Engine:         engine,
		Sync:           NewGormSyncReader(db.Tx),
		NowFunc:        time.Now,
	})
}

// SetupWithDeps mounts all /open/api/v1 routes using the supplied dependencies.
func SetupWithDeps(api fiber.Router, deps Deps) {
	if !deps.DisableLogger {
		api.Use(internal.FastLogger("OPEN"))
	}
	api.Use(AuthMiddleware(deps.ConfigProvider, deps.Clients, deps.Nonces, deps.Limiter, deps.NowFunc))

	rev := &revenueHandler{engine: deps.Engine}
	revGroup := api.Group("/revenue", RequireScope(db.OpenScopeRevenueRead))
	revGroup.Get("/summary", rev.Summary)
	revGroup.Get("/trend", rev.Trend)
	revGroup.Get("/breakdown", rev.Breakdown)
	revGroup.Get("/products", rev.Products)
	revGroup.Get("/refund-analysis", rev.RefundAnalysis)
	revGroup.Get("/target-gap", rev.TargetGap)
	revGroup.Get("/presale", rev.Presale)
	revGroup.Get("/draw", rev.Draw)
	revGroup.Get("/filters", rev.Filters)

	syn := &syncHandler{reader: deps.Sync}
	syncGroup := api.Group("/sync")
	syncGroup.Get("/orders", RequireScope(db.OpenScopeSyncOrders), syn.Orders)
	syncGroup.Get("/refunds", RequireScope(db.OpenScopeSyncRefunds), syn.Refunds)
}
