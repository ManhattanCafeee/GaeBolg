package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type MonthlyTargetSource string

const (
	MonthlyTargetSourceManual  MonthlyTargetSource = "manual"
	MonthlyTargetSourcePlanAPI MonthlyTargetSource = "plan_api"
)

// MonthlyTarget stores monthly channel net revenue targets for target attainment and gap attribution.
type MonthlyTarget struct {
	orms.Model[uint]
	Month        string              `gorm:"column:month;size:7;not null;uniqueIndex:uk_month_channel;comment:Target month in YYYY-MM format" json:"month"`
	Channel      string              `gorm:"column:channel;size:32;not null;uniqueIndex:uk_month_channel;comment:Channel identifier" json:"channel"`
	TargetAmount decimal.Decimal     `gorm:"column:target_amount;type:decimal(14,2);not null;default:0;comment:Monthly net revenue target amount" json:"target_amount" swaggertype:"string"`
	PlanName     string              `gorm:"column:plan_name;size:128;comment:Business plan label" json:"plan_name"`
	Source       MonthlyTargetSource `gorm:"column:source;size:20;not null;default:manual;comment:Target data source" json:"source"`
	SyncedAt     *time.Time          `gorm:"column:synced_at;type:datetime(3);comment:Last sync timestamp when imported from plan API" json:"synced_at"`
}

func (MonthlyTarget) TableName() string {
	return "monthly_targets"
}

func UpsertMonthlyTarget(tx *gorm.DB, rec *MonthlyTarget) error {
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "month"}, {Name: "channel"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"target_amount",
			"plan_name",
			"source",
			"synced_at",
			"updated_at",
		}),
	}).Create(rec).Error
}
