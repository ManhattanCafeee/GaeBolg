package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FactInventoryDaily stores daily point-in-time SKU inventory snapshots across channels.
// Composite unique index column lengths total 10+32+64+64+64 = 234 chars (~936 bytes in utf8mb4).
type FactInventoryDaily struct {
	orms.Model[uint]
	SnapshotDate     string           `gorm:"column:snapshot_date;size:10;not null;uniqueIndex:uk_inv_daily;index:idx_inv_date_ch,priority:2;index:idx_inv_dim,priority:1;comment:Snapshot calendar date (YYYY-MM-DD)" json:"snapshot_date"`
	Channel          string           `gorm:"column:channel;size:32;not null;uniqueIndex:uk_inv_daily;index:idx_inv_date_ch,priority:1;index:idx_inv_dim,priority:2;comment:Channel identifier" json:"channel"`
	SellerID         string           `gorm:"column:seller_id;size:64;not null;uniqueIndex:uk_inv_daily;comment:External merchant seller ID" json:"seller_id"`
	ExtItemID        string           `gorm:"column:ext_item_id;size:64;not null;uniqueIndex:uk_inv_daily;comment:External item ID" json:"ext_item_id"`
	ExtSkuCode       string           `gorm:"column:ext_sku_code;size:64;not null;default:'';uniqueIndex:uk_inv_daily;comment:External SKU code" json:"ext_sku_code"`
	ProductName      string           `gorm:"column:product_name;size:255;comment:Product or SKU display name" json:"product_name"`
	IP               string           `gorm:"column:ip;size:64;not null;default:'未分类';index:idx_inv_dim,priority:3;comment:Business IP dimension" json:"ip"`
	Category         string           `gorm:"column:category;size:64;not null;default:'未分类';index:idx_inv_dim,priority:4;comment:Business category dimension" json:"category"`
	StockQty         int              `gorm:"column:stock_qty;not null;default:0;comment:On-hand stock quantity at snapshot time" json:"stock_qty"`
	Buyable          bool             `gorm:"column:buyable;not null;default:true;comment:Whether SKU is on-shelf/buyable" json:"buyable"`
	UnitCostSnapshot *decimal.Decimal `gorm:"column:unit_cost_snapshot;type:decimal(12,2);comment:Unit cost snapshot at sync time" json:"unit_cost_snapshot,omitempty" swaggertype:"string"`
	Source           string           `gorm:"column:source;size:32;not null;default:'xhs_product_30';comment:Snapshot source (xhs_product_30, xhs_inventory_api, private_site, manual)" json:"source"`
	SyncedAt         time.Time        `gorm:"column:synced_at;type:datetime(3);not null;comment:Timestamp when snapshot row was captured" json:"synced_at"`
}

func (FactInventoryDaily) TableName() string {
	return "fact_inventory_daily"
}

func UpsertFactInventoryDaily(tx *gorm.DB, rec *FactInventoryDaily) error {
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "snapshot_date"},
			{Name: "channel"},
			{Name: "seller_id"},
			{Name: "ext_item_id"},
			{Name: "ext_sku_code"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"product_name",
			"ip",
			"category",
			"stock_qty",
			"buyable",
			"unit_cost_snapshot",
			"source",
			"synced_at",
			"updated_at",
		}),
	}).Create(rec).Error
}
