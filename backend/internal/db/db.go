// Package db
package db

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"

	"github.com/fsnotify/fsnotify"
	"github.com/natholdallas/natools4go/orms"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	Tx *gorm.DB
	Tc context.Context = context.TODO()

	Rx *redis.Client
	Rc context.Context = context.TODO()

	Dsn string
)

// buildMySQLDSN builds the MySQL DSN.
func buildMySQLDSN() string {
	// If host starts with '/', use a Unix socket; otherwise use a TCP connection.
	if len(conf.App.DBHost) > 0 && conf.App.DBHost[0] == '/' {
		// Unix socket connection
		dsn := fmt.Sprintf("%s:%s@unix(%s)/%s",
			conf.App.DBUsername,
			conf.App.DBPassword,
			conf.App.DBHost,
			conf.App.DBName)
		if conf.App.DBQuery != "" {
			dsn += "?" + conf.App.DBQuery
		}
		return dsn
	}
	// TCP connection
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s",
		conf.App.DBUsername,
		conf.App.DBPassword,
		conf.App.DBHost,
		conf.App.DBPort,
		conf.App.DBName)
	if conf.App.DBQuery != "" {
		dsn += "?" + conf.App.DBQuery
	}
	return dsn
}

// init initializes the database context.
func init() {
	if conf.IsTestBinary() {
		// Test binaries skip conf.LoadApp(), so DB/Redis configs are unset; skip eager init.
		return
	}
	Dsn = buildMySQLDSN()

	logconf := logger.Config{
		SlowThreshold:             200 * time.Millisecond,
		LogLevel:                  conf.App.LogLevelGorm,
		IgnoreRecordNotFoundError: true,
		Colorful:                  false,
	}
	Tx = orms.New(mysql.Open(Dsn), &gorm.Config{
		Logger: logger.New(log.New(conf.App.LogWriter(), "[DB] ", log.LstdFlags), logconf),
	})

	initRedis()

	Migration()
}

func initRedis() {
	Rx = redis.NewClient(&redis.Options{
		Addr:     conf.App.RedisHost + ":" + conf.App.RedisPort,
		Password: conf.App.RedisPassword,
		DB:       conf.App.RedisIndex,
	})

	// Test connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := Rx.Ping(ctx).Err(); err != nil {
		log.Fatalf("failed to connect to redis: %v", err)
	}
}

func Migration() {

	Tx.
		AutoMigrate(
			// Core system users
			&SysUser{},

			&Media{},

			// Exchange rate cache
			&Rate{},

			// Stores
			&Store{},

			// RBAC
			&Permission{}, &Role{}, &ModelHasRoles{},

			// System configs
			&SystemConfig{},

			// Refresh Token records table
			&RefreshTokenRecord{},

			// IP ban records
			&IpBan{},
			// User-store many-to-many
			&UserStore{},

			// Channel ingestion & revenue warehouse (M1)
			&ChannelApp{},
			&SyncCheckpoint{},
			&OpenAPIClient{},
			&SkuDimMapping{},
			&RefundReasonMapping{},
			&MonthlyTarget{},
			&FactOrder{},
			&FactOrderItem{},
			&FactRefund{},
			&FactRefundItem{},
			&FactSettlementMonthly{},
			&FactOrderCps{},
			&FactInventoryDaily{},
			&DwsRevenueDaily{},
		)
	SeedRBAC()
	SeedSystemConfigs()
	ensureDefaultAdmin()

	var count int64
	Tx.Model(&UserStore{}).Count(&count)
	if count == 0 {
		Tx.Exec(`INSERT INTO user_stores (user_id, store_id)
			SELECT id, store_id FROM sys_users WHERE store_id > 0`)
	}
}

func Reload(fsnotify.Event) {
	Tx.Logger.LogMode(conf.App.LogLevelGorm)
}
