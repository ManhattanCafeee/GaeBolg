package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
)

const (
	StageBefore = "before"
	StageAfter  = "after"

	DrawKindOfficial = "official"
	DrawKindSelfMade = "self_made"
)

// FactOrder stores normalized order header facts across channels, retaining raw upstream JSON.
type FactOrder struct {
	orms.Model[uint]
	Channel                  string          `gorm:"column:channel;size:32;not null;uniqueIndex:uk_order;index:idx_pay_time;index:idx_order_time;index:idx_delivery_time;index:idx_confirm_time;index:idx_ext_updated;index:idx_buyer_draw,priority:1;comment:Channel identifier" json:"channel"`
	SellerID                 string          `gorm:"column:seller_id;size:64;not null;index:idx_seller_id;comment:External merchant seller ID" json:"seller_id"`
	ExtOrderID               string          `gorm:"column:ext_order_id;size:64;not null;uniqueIndex:uk_order;comment:External order or package ID" json:"ext_order_id"`
	OriginalOrderID          string          `gorm:"column:original_order_id;size:64;comment:Original order ID for exchange or reship orders" json:"original_order_id"`
	PackageType              int             `gorm:"column:package_type;not null;default:0;comment:Upstream order type code" json:"package_type"`
	Module                   string          `gorm:"column:module;size:64;not null;default:'';comment:Business module dimension" json:"module"`
	OrderStatus              int             `gorm:"column:order_status;not null;default:0;comment:Upstream order status code" json:"order_status"`
	AfterSaleStatus          int             `gorm:"column:after_sale_status;not null;default:0;comment:Upstream after-sale status code" json:"after_sale_status"`
	OrderTime                time.Time       `gorm:"column:order_time;type:datetime(3);not null;index:idx_order_time;comment:Order creation time" json:"order_time"`
	PayTime                  *time.Time      `gorm:"column:pay_time;type:datetime(3);index:idx_pay_time;comment:Order payment time" json:"pay_time"`
	DeliveryTime             *time.Time      `gorm:"column:delivery_time;type:datetime(3);index:idx_delivery_time;comment:Order shipment time" json:"delivery_time"`
	ConfirmTime              *time.Time      `gorm:"column:confirm_time;type:datetime(3);index:idx_confirm_time;comment:Order receipt confirmation or finish time" json:"confirm_time"`
	CancelTime               *time.Time      `gorm:"column:cancel_time;type:datetime(3);comment:Order cancellation time" json:"cancel_time"`
	PromiseLastDeliveryTime  *time.Time      `gorm:"column:promise_last_delivery_time;type:datetime(3);comment:Promised latest delivery deadline" json:"promise_last_delivery_time,omitempty"`
	PresaleDeliveryStartTime *time.Time      `gorm:"column:presale_delivery_start_time;type:datetime(3);comment:Presale delivery window start time" json:"presale_delivery_start_time,omitempty"`
	PresaleDeliveryEndTime   *time.Time      `gorm:"column:presale_delivery_end_time;type:datetime(3);comment:Presale delivery window end time" json:"presale_delivery_end_time,omitempty"`
	ExtUpdatedAt             time.Time       `gorm:"column:ext_updated_at;type:datetime(3);not null;index:idx_ext_updated;comment:Upstream last update time" json:"ext_updated_at"`
	GoodsAmount              decimal.Decimal `gorm:"column:goods_amount;type:decimal(14,2);not null;default:0;comment:Paid goods amount excluding shipping" json:"goods_amount" swaggertype:"string"`
	ShippingFee              decimal.Decimal `gorm:"column:shipping_fee;type:decimal(14,2);not null;default:0;comment:Shipping fee paid by buyer" json:"shipping_fee" swaggertype:"string"`
	TotalPayAmount           decimal.Decimal `gorm:"column:total_pay_amount;type:decimal(14,2);not null;default:0;comment:Total buyer payment including shipping" json:"total_pay_amount" swaggertype:"string"`
	DepositAmount            decimal.Decimal `gorm:"column:deposit_amount;type:decimal(14,2);not null;default:0;comment:Presale deposit amount paid" json:"deposit_amount" swaggertype:"string"`
	MerchantDiscount         decimal.Decimal `gorm:"column:merchant_discount;type:decimal(14,2);not null;default:0;comment:Discount borne by merchant" json:"merchant_discount" swaggertype:"string"`
	PlatformDiscount         decimal.Decimal `gorm:"column:platform_discount;type:decimal(14,2);not null;default:0;comment:Discount subsidized by platform" json:"platform_discount" swaggertype:"string"`
	MerchantActualReceive    decimal.Decimal `gorm:"column:merchant_actual_receive;type:decimal(14,2);not null;default:0;comment:Actual merchant receivable amount" json:"merchant_actual_receive" swaggertype:"string"`
	ChangePriceAmount        decimal.Decimal `gorm:"column:change_price_amount;type:decimal(14,2);not null;default:0;comment:Manual order price adjustment amount" json:"change_price_amount" swaggertype:"string"`
	PaymentType              int             `gorm:"column:payment_type;not null;default:0;comment:Upstream payment method code" json:"payment_type"`
	ExpressCompanyCode       string          `gorm:"column:express_company_code;size:64;comment:Primary shipment carrier code" json:"express_company_code,omitempty"`
	ExpressTrackingNo        string          `gorm:"column:express_tracking_no;size:128;comment:Primary shipment tracking number" json:"express_tracking_no,omitempty"`
	LogisticsMode            string          `gorm:"column:logistics_mode;size:64;comment:Upstream logistics mode" json:"logistics_mode,omitempty"`
	PlanInfoName             string          `gorm:"column:plan_info_name;size:128;comment:Logistics plan name" json:"plan_info_name,omitempty"`
	IsUnpack                 bool            `gorm:"column:is_unpack;not null;default:false;comment:Whether order was split into multiple packages" json:"is_unpack"`
	PackageCount             int             `gorm:"column:package_count;not null;default:0;comment:Number of outbound logistics packages (0 if unshipped, >=1 if shipped)" json:"package_count"`
	ReceiverCountry          string          `gorm:"column:receiver_country;size:64;comment:Receiver country name" json:"receiver_country,omitempty"`
	ReceiverProvince         string          `gorm:"column:receiver_province;size:64;comment:Receiver province name" json:"receiver_province,omitempty"`
	ReceiverCity             string          `gorm:"column:receiver_city;size:64;comment:Receiver city name" json:"receiver_city,omitempty"`
	ReceiverDistrict         string          `gorm:"column:receiver_district;size:64;comment:Receiver district name" json:"receiver_district,omitempty"`
	CustomerRemark           string          `gorm:"column:customer_remark;size:512;comment:Buyer order remark" json:"customer_remark,omitempty"`
	SellerRemark             string          `gorm:"column:seller_remark;size:512;comment:Seller internal order remark" json:"seller_remark,omitempty"`
	SellerRemarkFlag         int             `gorm:"column:seller_remark_flag;not null;default:0;comment:Seller remark flag color code" json:"seller_remark_flag"`
	OpenAddressID            string          `gorm:"column:open_address_id;size:128;comment:Opaque address lookup handle" json:"open_address_id,omitempty"`
	IsPaid                   bool            `gorm:"column:is_paid;not null;default:false;index:idx_buyer_draw,priority:3;comment:Whether the order has been paid" json:"is_paid"`
	IsConfirmed              bool            `gorm:"column:is_confirmed;not null;default:false;comment:Whether buyer confirmed receipt" json:"is_confirmed"`
	IsMixedOrder             bool            `gorm:"column:is_mixed_order;not null;default:false;comment:Whether order contains both spot and presale lines" json:"is_mixed_order"`
	Stage                    string          `gorm:"column:stage;size:16;not null;default:'before';index:idx_pay_time;index:idx_order_time;comment:Receipt confirmation stage (before or after)" json:"stage"`
	BuyerKey                 string          `gorm:"column:buyer_key;size:64;index:idx_buyer_draw,priority:2;comment:Hashed or anonymized buyer identifier" json:"buyer_key"`
	IsRepurchase             bool            `gorm:"column:is_repurchase;not null;default:false;comment:Repurchase flag for draw modules" json:"is_repurchase"`
	IsBuyerRepurchase        bool            `gorm:"column:is_buyer_repurchase;not null;default:false;comment:Repurchase flag across all modules for the buyer on this channel" json:"is_buyer_repurchase"`
	DrawKind                 string          `gorm:"column:draw_kind;size:16;not null;default:'';comment:Draw settlement kind (official or self_made)" json:"draw_kind,omitempty"`
	DrawBatchID              string          `gorm:"column:draw_batch_id;size:64;comment:Draw pool or batch identifier" json:"draw_batch_id,omitempty"`
	BatchCompletedAt         *time.Time      `gorm:"column:batch_completed_at;type:datetime(3);comment:Official draw full-batch completion time for profit recognition" json:"batch_completed_at,omitempty"`
	RawJSON                  JSONRaw         `gorm:"column:raw_json;type:json;comment:Raw upstream order detail JSON" json:"-"`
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
	Barcode          string           `gorm:"column:barcode;size:64;comment:SKU barcode" json:"barcode,omitempty"`
	ProductName      string           `gorm:"column:product_name;size:255;comment:Product display name" json:"product_name"`
	SkuSpec          string           `gorm:"column:sku_spec;size:255;comment:SKU specification label" json:"sku_spec,omitempty"`
	ImageURL         string           `gorm:"column:image_url;size:512;comment:Item or SKU image URL" json:"image_url,omitempty"`
	IP               string           `gorm:"column:ip;size:64;not null;default:'未分类';index:idx_dim;comment:Business IP dimension" json:"ip"`
	Category         string           `gorm:"column:category;size:64;not null;default:'未分类';index:idx_dim;comment:Business category dimension" json:"category"`
	Quantity         int              `gorm:"column:quantity;not null;default:0;comment:Purchased item quantity" json:"quantity"`
	RawPrice         decimal.Decimal  `gorm:"column:raw_price;type:decimal(14,2);not null;default:0;comment:Original list price per SKU" json:"raw_price" swaggertype:"string"`
	UnitPrice        decimal.Decimal  `gorm:"column:unit_price;type:decimal(14,2);not null;default:0;comment:Unit price per SKU" json:"unit_price" swaggertype:"string"`
	PaidAmount       decimal.Decimal  `gorm:"column:paid_amount;type:decimal(14,2);not null;default:0;comment:Total paid goods amount for this line" json:"paid_amount" swaggertype:"string"`
	MerchantDiscount decimal.Decimal  `gorm:"column:merchant_discount;type:decimal(14,2);not null;default:0;comment:Line merchant discount amount" json:"merchant_discount" swaggertype:"string"`
	PlatformDiscount decimal.Decimal  `gorm:"column:platform_discount;type:decimal(14,2);not null;default:0;comment:Line platform subsidy amount" json:"platform_discount" swaggertype:"string"`
	TaxAmount        decimal.Decimal  `gorm:"column:tax_amount;type:decimal(14,2);not null;default:0;comment:Line tax amount" json:"tax_amount" swaggertype:"string"`
	DepositAmount    decimal.Decimal  `gorm:"column:deposit_amount;type:decimal(14,2);not null;default:0;comment:Line presale deposit amount" json:"deposit_amount" swaggertype:"string"`
	IsGift           bool             `gorm:"column:is_gift;not null;default:false;comment:Whether this line is a complimentary gift" json:"is_gift"`
	IsPresale        bool             `gorm:"column:is_presale;not null;default:false;index:idx_order_presale;comment:Whether this line is a presale item excluded from gross profit" json:"is_presale"`
	DeliveryMode     string           `gorm:"column:delivery_mode;size:32;comment:Upstream SKU delivery mode" json:"delivery_mode,omitempty"`
	UnitCostSnapshot *decimal.Decimal `gorm:"column:unit_cost_snapshot;type:decimal(12,2);comment:Snapshot of unit cost at ingestion time" json:"unit_cost_snapshot" swaggertype:"string"`
}

func (FactOrderItem) TableName() string {
	return "fact_order_items"
}
