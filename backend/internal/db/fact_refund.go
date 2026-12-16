package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
)

// FactRefund stores normalized after-sale refund facts across channels, retaining raw upstream JSON.
type FactRefund struct {
	orms.Model[uint]
	Channel             string          `gorm:"column:channel;size:32;not null;uniqueIndex:uk_refund;index:idx_refund_time;index:idx_ext_order;index:idx_ext_updated;comment:Channel identifier" json:"channel"`
	SellerID            string          `gorm:"column:seller_id;size:64;not null;index:idx_seller_id;comment:External merchant seller ID" json:"seller_id"`
	ExtRefundID         string          `gorm:"column:ext_refund_id;size:64;not null;uniqueIndex:uk_refund;comment:External after-sale or returns ID" json:"ext_refund_id"`
	ExtOrderID          string          `gorm:"column:ext_order_id;size:64;not null;index:idx_ext_order;comment:Associated external order ID" json:"ext_order_id"`
	ReturnType          int             `gorm:"column:return_type;not null;default:0;comment:Upstream after-sale type code" json:"return_type"`
	AfterSaleStatus     int             `gorm:"column:after_sale_status;not null;default:0;comment:Upstream after-sale status code" json:"after_sale_status"`
	RefundStatus        int             `gorm:"column:refund_status;not null;default:0;comment:Upstream refund status code" json:"refund_status"`
	IsRefunded          bool            `gorm:"column:is_refunded;not null;default:false;index:idx_refund_time;comment:Whether refund completed successfully" json:"is_refunded"`
	ApplyTime           *time.Time      `gorm:"column:apply_time;type:datetime(3);comment:After-sale application creation time" json:"apply_time"`
	RefundFinishTime    *time.Time      `gorm:"column:refund_finish_time;type:datetime(3);index:idx_refund_time;comment:Refund completion time" json:"refund_finish_time"`
	ExtUpdatedAt        time.Time       `gorm:"column:ext_updated_at;type:datetime(3);not null;index:idx_ext_updated;comment:Upstream last update time" json:"ext_updated_at"`
	RefundGoodsAmount   decimal.Decimal `gorm:"column:refund_goods_amount;type:decimal(14,2);not null;default:0;comment:Refunded goods amount excluding freight" json:"refund_goods_amount" swaggertype:"string"`
	RefundFreightAmount decimal.Decimal `gorm:"column:refund_freight_amount;type:decimal(14,2);not null;default:0;comment:Refunded freight amount" json:"refund_freight_amount" swaggertype:"string"`
	Stage               string          `gorm:"column:stage;size:16;not null;default:'before';index:idx_refund_time;comment:Receipt confirmation stage at refund time (before or after)" json:"stage"`
	DelayBand           int8            `gorm:"column:delay_band;not null;default:-1;comment:Refund delay band (-1 unknown, 0 <=30m, 1 30m-1h, 2 1-24h, 3 >24h)" json:"delay_band"`
	ExtReasonID         string          `gorm:"column:ext_reason_id;size:64;comment:Upstream after-sale reason ID" json:"ext_reason_id"`
	ExtReasonText       string          `gorm:"column:ext_reason_text;size:255;comment:Upstream after-sale reason text" json:"ext_reason_text"`
	StdReason           string          `gorm:"column:std_reason;size:64;not null;default:'其他';comment:Standardized 7-category refund reason" json:"std_reason"`
	RawJSON             JSONRaw         `gorm:"column:raw_json;type:json;comment:Raw upstream after-sale detail JSON" json:"-"`
}

func (FactRefund) TableName() string {
	return "fact_refunds"
}

// FactRefundItem stores normalized SKU-level refund lines linked to FactRefund.
type FactRefundItem struct {
	orms.Model[uint]
	RefundID     uint            `gorm:"column:refund_id;not null;index:idx_refund_id;comment:Foreign key to fact_refunds.id" json:"refund_id"`
	Channel      string          `gorm:"column:channel;size:32;not null;index:idx_dim;comment:Channel identifier" json:"channel"`
	ExtRefundID  string          `gorm:"column:ext_refund_id;size:64;not null;index:idx_ext_refund_id;comment:External after-sale ID" json:"ext_refund_id"`
	ExtOrderID   string          `gorm:"column:ext_order_id;size:64;not null;comment:Associated external order ID" json:"ext_order_id"`
	ExtItemID    string          `gorm:"column:ext_item_id;size:64;not null;index:idx_dim;comment:External item ID" json:"ext_item_id"`
	ExtSkuCode   string          `gorm:"column:ext_sku_code;size:64;not null;default:'';comment:External SKU code" json:"ext_sku_code"`
	ProductName  string          `gorm:"column:product_name;size:255;comment:Product display name" json:"product_name"`
	IP           string          `gorm:"column:ip;size:64;not null;default:'未分类';index:idx_dim;comment:Business IP dimension" json:"ip"`
	Category     string          `gorm:"column:category;size:64;not null;default:'未分类';index:idx_dim;comment:Business category dimension" json:"category"`
	AppliedQty   int             `gorm:"column:applied_qty;not null;default:0;comment:Requested refund quantity" json:"applied_qty"`
	RefundedQty  int             `gorm:"column:refunded_qty;not null;default:0;comment:Actual refunded quantity" json:"refunded_qty"`
	RefundAmount decimal.Decimal `gorm:"column:refund_amount;type:decimal(14,2);not null;default:0;comment:Actual refunded amount for this SKU" json:"refund_amount" swaggertype:"string"`
}

func (FactRefundItem) TableName() string {
	return "fact_refund_items"
}
