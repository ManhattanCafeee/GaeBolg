package db

import (
	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
)

// DwsRevenueDaily stores daily pre-aggregated revenue and after-sales metrics by business dimensions.
// Composite unique index column lengths total 362 chars + 2 booleans (~1450 bytes in utf8mb4), safely under MySQL's 3072-byte limit.
type DwsRevenueDaily struct {
	orms.Model[uint]
	BizDate            string           `gorm:"column:biz_date;size:10;not null;uniqueIndex:uk_dws_daily;index:idx_biz_date;comment:Revenue/refund calendar date (YYYY-MM-DD)" json:"biz_date"`
	Channel            string           `gorm:"column:channel;size:20;not null;uniqueIndex:uk_dws_daily;index:idx_profit_date,priority:1;comment:Channel identifier" json:"channel"`
	Stage              string           `gorm:"column:stage;size:10;not null;uniqueIndex:uk_dws_daily;index:idx_profit_date,priority:3;comment:Receipt stage (before or after)" json:"stage"`
	Module             string           `gorm:"column:module;size:40;not null;uniqueIndex:uk_dws_daily;comment:Business module dimension" json:"module"`
	IP                 string           `gorm:"column:ip;size:64;not null;uniqueIndex:uk_dws_daily;comment:Business IP dimension" json:"ip"`
	Category           string           `gorm:"column:category;size:64;not null;uniqueIndex:uk_dws_daily;comment:Business category dimension" json:"category"`
	ProductKey         string           `gorm:"column:product_key;size:128;not null;uniqueIndex:uk_dws_daily;comment:Product unique key (ext_item_id or SKU)" json:"product_key"`
	IsPresale          bool             `gorm:"column:is_presale;not null;default:false;uniqueIndex:uk_dws_daily;comment:Whether bucket represents presale lines excluded from gross profit" json:"is_presale"`
	IsMixed            bool             `gorm:"column:is_mixed;not null;default:false;uniqueIndex:uk_dws_daily;comment:Whether originating order is a mixed spot+presale order" json:"is_mixed"`
	DrawKind           string           `gorm:"column:draw_kind;size:16;not null;default:'';uniqueIndex:uk_dws_daily;comment:Draw settlement kind (official, self_made, or empty)" json:"draw_kind"`
	ProfitDate         string           `gorm:"column:profit_date;size:10;not null;default:'';uniqueIndex:uk_dws_daily;index:idx_profit_date,priority:2;comment:Gross profit recognition date (YYYY-MM-DD, 9999-12-31 for open official draw, empty for presale)" json:"profit_date"`
	ProductName        string           `gorm:"column:product_name;size:255;comment:Product display name" json:"product_name"`
	PaidOrders         int              `gorm:"column:paid_orders;not null;default:0;comment:Count of paid orders attributed to biz_date (mixed orders counted on spot bucket only)" json:"paid_orders"`
	ConfirmedOrders    int              `gorm:"column:confirmed_orders;not null;default:0;comment:Count of confirmed paid orders attributed to biz_date (mixed orders counted on spot bucket only)" json:"confirmed_orders"`
	PrePaidOrders      int              `gorm:"column:pre_paid_orders;not null;default:0;comment:Count of paid orders containing presale items (presale buckets only)" json:"pre_paid_orders"`
	PreConfirmedOrders int              `gorm:"column:pre_confirmed_orders;not null;default:0;comment:Count of confirmed paid orders containing presale items (presale buckets only)" json:"pre_confirmed_orders"`
	RepurchaseOrders   int              `gorm:"column:repurchase_orders;not null;default:0;comment:Count of draw-module repurchase paid orders attributed to biz_date" json:"repurchase_orders"`
	UnitsSold          int              `gorm:"column:units_sold;not null;default:0;comment:Total units sold attributed to biz_date" json:"units_sold"`
	Revenue            decimal.Decimal  `gorm:"column:revenue;type:decimal(14,2);not null;default:0;comment:Gross goods revenue attributed to biz_date" json:"revenue" swaggertype:"string"`
	FreightIncome      decimal.Decimal  `gorm:"column:freight_income;type:decimal(14,2);not null;default:0;comment:Shipping fee revenue attributed to biz_date" json:"freight_income" swaggertype:"string"`
	RefundOrders       int              `gorm:"column:refund_orders;not null;default:0;comment:Count of refunded orders attributed to biz_date" json:"refund_orders"`
	RefundUnits        int              `gorm:"column:refund_units;not null;default:0;comment:Total refunded units attributed to biz_date" json:"refund_units"`
	RefundAmount       decimal.Decimal  `gorm:"column:refund_amount;type:decimal(14,2);not null;default:0;comment:Refund goods amount attributed to biz_date" json:"refund_amount" swaggertype:"string"`
	FreightRefund      decimal.Decimal  `gorm:"column:freight_refund;type:decimal(14,2);not null;default:0;comment:Refund shipping fee amount attributed to biz_date" json:"freight_refund" swaggertype:"string"`
	GrossProfit        *decimal.Decimal `gorm:"column:gross_profit;type:decimal(14,2);comment:Nullable gross profit when SKU unit cost is configured (nil for presale)" json:"gross_profit" swaggertype:"string"`
	ServiceFeeEst      decimal.Decimal  `gorm:"column:service_fee_est;type:decimal(14,2);not null;default:0;comment:Estimated platform service fee" json:"service_fee_est" swaggertype:"string"`
}

func (DwsRevenueDaily) TableName() string {
	return "dws_revenue_daily"
}
