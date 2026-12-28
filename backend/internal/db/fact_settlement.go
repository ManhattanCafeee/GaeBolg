package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SettlementBillStatus string

const (
	SettlementStatusPending    SettlementBillStatus = "pending"
	SettlementStatusDownloaded SettlementBillStatus = "downloaded"
	SettlementStatusParsed     SettlementBillStatus = "parsed"
	SettlementStatusEmpty      SettlementBillStatus = "empty"
	SettlementStatusFailed     SettlementBillStatus = "failed"
)

// FactSettlementMonthly stores monthly platform settlement bills (replacing the 6% estimated service fee when parsed).
type FactSettlementMonthly struct {
	orms.Model[uint]
	Channel              string               `gorm:"column:channel;size:32;not null;uniqueIndex:uk_settlement_month;comment:Channel identifier" json:"channel"`
	SellerID             string               `gorm:"column:seller_id;size:64;not null;uniqueIndex:uk_settlement_month;comment:External merchant seller ID" json:"seller_id"`
	Month                string               `gorm:"column:month;size:7;not null;uniqueIndex:uk_settlement_month;index:idx_month;comment:Settlement month (YYYY-MM)" json:"month"`
	BillStatus           SettlementBillStatus `gorm:"column:bill_status;size:20;not null;default:'pending';comment:Bill sync and parse status" json:"bill_status"`
	Source               string               `gorm:"column:source;size:32;not null;default:'xhs_api';comment:Source (xhs_api or manual)" json:"source"`
	DownloadURL          string               `gorm:"column:download_url;type:text;comment:Temporary settlement bill download URL" json:"-"`
	DownloadURLExpiresAt *time.Time           `gorm:"column:download_url_expires_at;type:datetime(3);comment:Download URL expiry time" json:"download_url_expires_at,omitempty"`
	ServiceFeeActual     *decimal.Decimal     `gorm:"column:service_fee_actual;type:decimal(14,2);comment:Settled platform service fee amount" json:"service_fee_actual,omitempty" swaggertype:"string"`
	CommissionActual     *decimal.Decimal     `gorm:"column:commission_actual;type:decimal(14,2);comment:Settled KOL or affiliate commission amount" json:"commission_actual,omitempty" swaggertype:"string"`
	GoodsAmountActual    *decimal.Decimal     `gorm:"column:goods_amount_actual;type:decimal(14,2);comment:Settled goods amount from monthly bill" json:"goods_amount_actual,omitempty" swaggertype:"string"`
	RefundAmountActual   *decimal.Decimal     `gorm:"column:refund_amount_actual;type:decimal(14,2);comment:Settled refund amount from monthly bill" json:"refund_amount_actual,omitempty" swaggertype:"string"`
	FreightCostActual    *decimal.Decimal     `gorm:"column:freight_cost_actual;type:decimal(14,2);comment:Actual monthly logistics freight cost from bill or manual override" json:"freight_cost_actual,omitempty" swaggertype:"string"`
	RowCount             int                  `gorm:"column:row_count;not null;default:0;comment:Number of rows parsed from bill file" json:"row_count"`
	SyncedAt             *time.Time           `gorm:"column:synced_at;type:datetime(3);comment:Last successful bill sync time" json:"synced_at,omitempty"`
	LastError            string               `gorm:"column:last_error;type:text;comment:Last error message if sync/parse failed" json:"last_error,omitempty"`
	RawMetaJSON          JSONRaw              `gorm:"column:raw_meta_json;type:json;comment:Raw upstream response and parsed bill header metadata" json:"-"`
}

func (FactSettlementMonthly) TableName() string {
	return "fact_settlement_monthly"
}

func UpsertFactSettlementMonthly(tx *gorm.DB, rec *FactSettlementMonthly) error {
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "channel"}, {Name: "seller_id"}, {Name: "month"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"bill_status",
			"source",
			"download_url",
			"download_url_expires_at",
			"service_fee_actual",
			"commission_actual",
			"goods_amount_actual",
			"refund_amount_actual",
			"freight_cost_actual",
			"row_count",
			"synced_at",
			"last_error",
			"raw_meta_json",
			"updated_at",
		}),
	}).Create(rec).Error
}
