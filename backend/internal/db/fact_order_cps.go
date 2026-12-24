package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FactOrderCps stores KOL/affiliate CPS settlement details per order (e.g. XHS cpsUserSettleDetails).
type FactOrderCps struct {
	orms.Model[uint]
	Channel             string          `gorm:"column:channel;size:32;not null;uniqueIndex:uk_order_cps;index:idx_cps_order;comment:Channel identifier" json:"channel"`
	SellerID            string          `gorm:"column:seller_id;size:64;not null;index:idx_cps_seller;comment:External merchant seller ID" json:"seller_id"`
	ExtOrderID          string          `gorm:"column:ext_order_id;size:64;not null;uniqueIndex:uk_order_cps;index:idx_cps_order;comment:Associated external order ID" json:"ext_order_id"`
	KolUserID           string          `gorm:"column:kol_user_id;size:64;not null;default:'';uniqueIndex:uk_order_cps;index:idx_cps_kol;comment:Creator or KOL user ID" json:"kol_user_id"`
	DetailKey           string          `gorm:"column:detail_key;size:64;not null;default:'';uniqueIndex:uk_order_cps;comment:Optional item/SKU disambiguator key" json:"detail_key"`
	KolUserName         string          `gorm:"column:kol_user_name;size:128;comment:Creator or KOL display name" json:"kol_user_name"`
	DealTotalAmount     decimal.Decimal `gorm:"column:deal_total_amount;type:decimal(14,2);not null;default:0;comment:Total deal amount" json:"deal_total_amount" swaggertype:"string"`
	ReturnTotalAmount   decimal.Decimal `gorm:"column:return_total_amount;type:decimal(14,2);not null;default:0;comment:Total returned/refunded amount" json:"return_total_amount" swaggertype:"string"`
	TaxTotalAmount      decimal.Decimal `gorm:"column:tax_total_amount;type:decimal(14,2);not null;default:0;comment:Total tax amount" json:"tax_total_amount" swaggertype:"string"`
	CarryingTotalAmount decimal.Decimal `gorm:"column:carrying_total_amount;type:decimal(14,2);not null;default:0;comment:Commissionable carrying amount" json:"carrying_total_amount" swaggertype:"string"`
	SellerRate          decimal.Decimal `gorm:"column:seller_rate;type:decimal(8,4);not null;default:0;comment:Seller commission rate" json:"seller_rate" swaggertype:"string"`
	KolUserRate         decimal.Decimal `gorm:"column:kol_user_rate;type:decimal(8,4);not null;default:0;comment:KOL commission rate" json:"kol_user_rate" swaggertype:"string"`
	KolCommissionAmount decimal.Decimal `gorm:"column:kol_commission_amount;type:decimal(14,2);not null;default:0;comment:KOL commission amount" json:"kol_commission_amount" swaggertype:"string"`
	SettleStatus        int             `gorm:"column:settle_status;not null;default:0;index:idx_cps_status;comment:Upstream CPS settlement status code" json:"settle_status"`
	OrderTime           *time.Time      `gorm:"column:order_time;type:datetime(3);comment:Order creation time from CPS detail" json:"order_time,omitempty"`
	FinishTime          *time.Time      `gorm:"column:finish_time;type:datetime(3);comment:Order finish time from CPS detail" json:"finish_time,omitempty"`
	CanSettleTime       *time.Time      `gorm:"column:can_settle_time;type:datetime(3);comment:Earliest eligible settlement time" json:"can_settle_time,omitempty"`
	SettleTime          *time.Time      `gorm:"column:settle_time;type:datetime(3);index:idx_cps_settle_time;comment:Actual CPS settlement time" json:"settle_time,omitempty"`
	ReturnIDs           JSONRaw         `gorm:"column:return_ids;type:json;comment:JSON array of associated after-sale return IDs" json:"return_ids,omitempty"`
	RawJSON             JSONRaw         `gorm:"column:raw_json;type:json;comment:Raw upstream CPS detail JSON" json:"-"`
}

func (FactOrderCps) TableName() string {
	return "fact_order_cps"
}

func UpsertFactOrderCps(tx *gorm.DB, rec *FactOrderCps) error {
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "channel"}, {Name: "ext_order_id"}, {Name: "kol_user_id"}, {Name: "detail_key"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"seller_id",
			"kol_user_name",
			"deal_total_amount",
			"return_total_amount",
			"tax_total_amount",
			"carrying_total_amount",
			"seller_rate",
			"kol_user_rate",
			"kol_commission_amount",
			"settle_status",
			"order_time",
			"finish_time",
			"can_settle_time",
			"settle_time",
			"return_ids",
			"raw_json",
			"updated_at",
		}),
	}).Create(rec).Error
}
