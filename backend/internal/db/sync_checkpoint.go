package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SyncBizType string

const (
	SyncBizOrderInc          SyncBizType = "order_inc"
	SyncBizOrderBackfill     SyncBizType = "order_backfill"
	SyncBizAfterSaleInc      SyncBizType = "after_sale_inc"
	SyncBizAfterSaleBackfill SyncBizType = "after_sale_backfill"
	SyncBizProduct           SyncBizType = "product"
	SyncBizProductCatalog    SyncBizType = "product_catalog"
	SyncBizSettlementMonthly SyncBizType = "settlement_monthly"
	SyncBizOrderCPS          SyncBizType = "order_cps"
)

type SyncStatus string

const (
	SyncStatusOK      SyncStatus = "ok"
	SyncStatusRunning SyncStatus = "running"
	SyncStatusFailed  SyncStatus = "failed"
)

// SyncCheckpoint records the watermark and status for each channel/seller/biz_type sync task.
type SyncCheckpoint struct {
	orms.Model[uint]
	Channel    string      `gorm:"column:channel;size:32;not null;uniqueIndex:uk_checkpoint;comment:Channel identifier" json:"channel"`
	SellerID   string      `gorm:"column:seller_id;size:64;not null;uniqueIndex:uk_checkpoint;comment:External merchant seller ID" json:"seller_id"`
	BizType    SyncBizType `gorm:"column:biz_type;size:32;not null;uniqueIndex:uk_checkpoint;comment:Sync job business type" json:"biz_type"`
	CursorTime *time.Time  `gorm:"column:cursor_time;type:datetime(3);comment:Last successfully synced business end timestamp" json:"cursor_time"`
	LastRunAt  *time.Time  `gorm:"column:last_run_at;type:datetime(3);comment:Last execution timestamp" json:"last_run_at"`
	LastStatus SyncStatus  `gorm:"column:last_status;size:20;not null;default:ok;comment:Last run status" json:"last_status"`
	LastCount  int         `gorm:"column:last_count;not null;default:0;comment:Records synced in last run" json:"last_count"`
	LastError  string      `gorm:"column:last_error;type:text;comment:Last error message if failed" json:"last_error"`
}

func (SyncCheckpoint) TableName() string {
	return "sync_checkpoints"
}

func GetSyncCheckpoint(tx *gorm.DB, channel, sellerID string, bizType SyncBizType) (SyncCheckpoint, error) {
	var cp SyncCheckpoint
	err := tx.Where("channel = ? AND seller_id = ? AND biz_type = ?", channel, sellerID, bizType).First(&cp).Error
	return cp, err
}

func ListSyncCheckpoints(tx *gorm.DB, channel, sellerID string) ([]SyncCheckpoint, error) {
	var list []SyncCheckpoint
	q := tx.Model(&SyncCheckpoint{})
	if channel != "" {
		q = q.Where("channel = ?", channel)
	}
	if sellerID != "" {
		q = q.Where("seller_id = ?", sellerID)
	}
	err := q.Order("channel asc, seller_id asc, biz_type asc").Find(&list).Error
	return list, err
}

func UpsertSyncCheckpoint(tx *gorm.DB, cp *SyncCheckpoint) error {
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "channel"}, {Name: "seller_id"}, {Name: "biz_type"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"cursor_time",
			"last_run_at",
			"last_status",
			"last_count",
			"last_error",
			"updated_at",
		}),
	}).Create(cp).Error
}
