package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
)

const (
	StageBefore = "before"
	StageAfter  = "after"
)

// FactOrder stores normalized order header facts across channels, retaining raw upstream JSON.
type FactOrder struct {
	orms.Model[uint]
	Channel         string          `gorm:"column:channel;size:32;not null;uniqueIndex:uk_order;index:idx_pay_time;index:idx_order_time;index:idx_ext_updated;index:idx_buyer_draw,priority:1;comment:Channel identifier" json:"channel"`
	SellerID        string          `gorm:"column:seller_id;size:64;not null;index:idx_seller_id;comment:External merchant seller ID" json:"seller_id"`
	ExtOrderID      string          `gorm:"column:ext_order_id;size:64;not null;uniqueIndex:uk_order;comment:External order or package ID" json:"ext_order_id"`
	OriginalOrderID string          `gorm:"column:original_order_id;size:64;comment:Original order ID for exchange or reship orders" json:"original_order_id"`
	PackageType     int             `gorm:"column:package_type;not null;default:0;comment:Upstream order type code" json:"package_type"`
	Module          string          `gorm:"column:module;size:64;not null;default:'';comment:Business module dimension" json:"module"`
	OrderStatus     int             `gorm:"column:order_status;not null;default:0;comment:Upstream order status code" json:"order_status"`
	AfterSaleStatus int             `gorm:"column:after_sale_status;not null;default:0;comment:Upstream after-sale status code" json:"after_sale_status"`
	OrderTime       time.Time       `gorm:"column:order_time;type:datetime(3);not null;index:idx_order_time;comment:Order creation time" json:"order_time"`
	PayTime         *time.Time      `gorm:"column:pay_time;type:datetime(3);index:idx_pay_time;comment:Order payment time" json:"pay_time"`
	DeliveryTime    *time.Time      `gorm:"column:delivery_time;type:datetime(3);comment:Order shipment time" json:"delivery_time"`
	ConfirmTime     *time.Time      `gorm:"column:confirm_time;type:datetime(3);comment:Order receipt confirmation or finish time" json:"confirm_time"`
	CancelTime      *time.Time      `gorm:"column:cancel_time;type:datetime(3);comment:Order cancellation time" json:"cancel_time"`
	ExtUpdatedAt    time.Time       `gorm:"column:ext_updated_at;type:datetime(3);not null;index:idx_ext_updated;comment:Upstream last update time" json:"ext_updated_at"`
	GoodsAmount     decimal.Decimal `gorm:"column:goods_amount;type:decimal(14,2);not null;default:0;comment:Paid goods amount excluding shipping" json:"goods_amount" swaggertype:"string"`
	ShippingFee     decimal.Decimal `gorm:"column:shipping_fee;type:decimal(14,2);not null;default:0;comment:Shipping fee paid by buyer" json:"shipping_fee" swaggertype:"string"`
	TotalPayAmount  decimal.Decimal `gorm:"column:total_pay_amount;type:decimal(14,2);not null;default:0;comment:Total buyer payment including shipping" json:"total_pay_amount" swaggertype:"string"`
	IsPaid          bool            `gorm:"column:is_paid;not null;default:false;index:idx_buyer_draw,priority:3;comment:Whether the order has been paid" json:"is_paid"`
	IsConfirmed     bool            `gorm:"column:is_confirmed;not null;default:false;comment:Whether buyer confirmed receipt" json:"is_confirmed"`
	Stage           string          `gorm:"column:stage;size:16;not null;default:'before';index:idx_pay_time;index:idx_order_time;comment:Receipt confirmation stage (before or after)" json:"stage"`
	BuyerKey        string          `gorm:"column:buyer_key;size:64;index:idx_buyer_draw,priority:2;comment:Hashed or anonymized buyer identifier" json:"buyer_key"`
	IsRepurchase    bool            `gorm:"column:is_repurchase;not null;default:false;comment:Repurchase flag reserved for Phase 2 draw modules" json:"is_repurchase"`
	RawJSON         JSONRaw         `gorm:"column:raw_json;type:json;comment:Raw upstream order detail JSON" json:"-"`
}

func (FactOrder) TableName() string {
	return "fact_orders"
}

// FactOrderItem stores normalized SKU-level order lines linked to FactOrder.
type FactOrderItem struct {
	orms.Model[uint]
	OrderID          uint             `gorm:"column:order_id;not null;index:idx_order_id;comment:Foreign key to fact_orders.id" json:"order_id"`
	Channel          string           `gorm:"column:channel;size:32;not null;index:idx_dim;comment:Channel identifier" json:"channel"`
	ExtOrderID       string           `gorm:"column:ext_order_id;size:64;not null;index:idx_ext_order_id;comment:External order or package ID" json:"ext_order_id"`
	ExtItemID        string           `gorm:"column:ext_item_id;size:64;not null;index:idx_dim;comment:External item ID" json:"ext_item_id"`
	ExtSkuCode       string           `gorm:"column:ext_sku_code;size:64;not null;default:'';comment:External SKU code" json:"ext_sku_code"`
	ErpCode          string           `gorm:"column:erp_code;size:64;comment:Merchant ERP code" json:"erp_code"`
	ProductName      string           `gorm:"column:product_name;size:255;comment:Product display name" json:"product_name"`
	IP               string           `gorm:"column:ip;size:64;not null;default:'未分类';index:idx_dim;comment:Business IP dimension" json:"ip"`
	Category         string           `gorm:"column:category;size:64;not null;default:'未分类';index:idx_dim;comment:Business category dimension" json:"category"`
	Quantity         int              `gorm:"column:quantity;not null;default:0;comment:Purchased item quantity" json:"quantity"`
	UnitPrice        decimal.Decimal  `gorm:"column:unit_price;type:decimal(14,2);not null;default:0;comment:Unit price per SKU" json:"unit_price" swaggertype:"string"`
	PaidAmount       decimal.Decimal  `gorm:"column:paid_amount;type:decimal(14,2);not null;default:0;comment:Total paid goods amount for this line" json:"paid_amount" swaggertype:"string"`
	UnitCostSnapshot *decimal.Decimal `gorm:"column:unit_cost_snapshot;type:decimal(12,2);comment:Snapshot of unit cost at ingestion time" json:"unit_cost_snapshot" swaggertype:"string"`
}

func (FactOrderItem) TableName() string {
	return "fact_order_items"
}
