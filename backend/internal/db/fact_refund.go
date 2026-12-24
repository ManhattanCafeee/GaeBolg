package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
)

// FactRefund stores normalized after-sale refund facts across channels, retaining raw upstream JSON.
type FactRefund struct {
	orms.Model[uint]
	Channel                  string          `gorm:"column:channel;size:32;not null;uniqueIndex:uk_refund;index:idx_refund_time;index:idx_ext_order;index:idx_ext_updated;comment:Channel identifier" json:"channel"`
	SellerID                 string          `gorm:"column:seller_id;size:64;not null;index:idx_seller_id;comment:External merchant seller ID" json:"seller_id"`
	ExtRefundID              string          `gorm:"column:ext_refund_id;size:64;not null;uniqueIndex:uk_refund;comment:External after-sale or returns ID" json:"ext_refund_id"`
	ExtOrderID               string          `gorm:"column:ext_order_id;size:64;not null;index:idx_ext_order;comment:Associated external order ID" json:"ext_order_id"`
	ExchangePackageID        string          `gorm:"column:exchange_package_id;size:64;comment:Replacement package ID for exchange after-sales" json:"exchange_package_id,omitempty"`
	ReturnType               int             `gorm:"column:return_type;not null;default:0;comment:Upstream after-sale type code" json:"return_type"`
	AfterSaleStatus          int             `gorm:"column:after_sale_status;not null;default:0;comment:Upstream after-sale status code" json:"after_sale_status"`
	RefundStatus             int             `gorm:"column:refund_status;not null;default:0;comment:Upstream refund status code" json:"refund_status"`
	IsRefunded               bool            `gorm:"column:is_refunded;not null;default:false;index:idx_refund_time;comment:Whether refund completed successfully" json:"is_refunded"`
	ApplyTime                *time.Time      `gorm:"column:apply_time;type:datetime(3);comment:After-sale application creation time" json:"apply_time"`
	RefundFinishTime         *time.Time      `gorm:"column:refund_finish_time;type:datetime(3);index:idx_refund_time;comment:Refund completion time" json:"refund_finish_time"`
	FillExpressTime          *time.Time      `gorm:"column:fill_express_time;type:datetime(3);comment:Time buyer uploaded return tracking number" json:"fill_express_time,omitempty"`
	ExpressSignTime          *time.Time      `gorm:"column:express_sign_time;type:datetime(3);comment:Time warehouse signed for returned package" json:"express_sign_time,omitempty"`
	AutoReceiveDeadline      *time.Time      `gorm:"column:auto_receive_deadline;type:datetime(3);comment:Deadline for automatic return receipt confirmation" json:"auto_receive_deadline,omitempty"`
	ExtUpdatedAt             time.Time       `gorm:"column:ext_updated_at;type:datetime(3);not null;index:idx_ext_updated;comment:Upstream last update time" json:"ext_updated_at"`
	RefundGoodsAmount        decimal.Decimal `gorm:"column:refund_goods_amount;type:decimal(14,2);not null;default:0;comment:Refunded goods amount excluding freight" json:"refund_goods_amount" swaggertype:"string"`
	RefundFreightAmount      decimal.Decimal `gorm:"column:refund_freight_amount;type:decimal(14,2);not null;default:0;comment:Refunded freight amount" json:"refund_freight_amount" swaggertype:"string"`
	ReturnExpressRefundable  bool            `gorm:"column:return_express_refundable;not null;default:false;comment:Whether shipping fee is eligible for refund" json:"return_express_refundable"`
	ReturnExpressRefunded    bool            `gorm:"column:return_express_refunded;not null;default:false;comment:Whether shipping fee was actually refunded" json:"return_express_refunded"`
	ReceiveAbnormalType      int             `gorm:"column:receive_abnormal_type;not null;default:0;comment:Warehouse receipt abnormality code" json:"receive_abnormal_type"`
	ShipNeeded               bool            `gorm:"column:ship_needed;not null;default:false;comment:Whether buyer needs to return physical goods" json:"ship_needed"`
	ReturnExpressNo          string          `gorm:"column:return_express_no;size:128;comment:Return shipment tracking number" json:"return_express_no,omitempty"`
	ReturnExpressCompany     string          `gorm:"column:return_express_company;size:64;comment:Return shipment carrier name" json:"return_express_company,omitempty"`
	ReturnExpressCompanyCode string          `gorm:"column:return_express_company_code;size:64;comment:Return shipment carrier code" json:"return_express_company_code,omitempty"`
	OpenAddressID            string          `gorm:"column:open_address_id;size:128;comment:Opaque address lookup handle" json:"open_address_id,omitempty"`
	Desc                     string          `gorm:"column:refund_desc;size:512;comment:Buyer after-sale description" json:"desc,omitempty"`
	Note                     string          `gorm:"column:refund_note;size:512;comment:Merchant after-sale note" json:"note,omitempty"`
	ProofPhotos              JSONRaw         `gorm:"column:proof_photos;type:json;comment:JSON array of buyer proof photo URLs" json:"proof_photos,omitempty"`
	Stage                    string          `gorm:"column:stage;size:16;not null;default:'before';index:idx_refund_time;comment:Receipt confirmation stage at refund time (before or after)" json:"stage"`
	DelayBand                int8            `gorm:"column:delay_band;not null;default:-1;comment:Refund delay band (-1 unknown, 0 <=30m, 1 30m-1h, 2 1-24h, 3 >24h)" json:"delay_band"`
	ExtReasonID              string          `gorm:"column:ext_reason_id;size:64;comment:Upstream after-sale reason ID" json:"ext_reason_id"`
	ExtReasonText            string          `gorm:"column:ext_reason_text;size:255;comment:Upstream after-sale reason text" json:"ext_reason_text"`
	StdReason                string          `gorm:"column:std_reason;size:64;not null;default:'其他';comment:Standardized 7-category refund reason" json:"std_reason"`
	RawJSON                  JSONRaw         `gorm:"column:raw_json;type:json;comment:Raw upstream after-sale detail JSON" json:"-"`
}

func (FactRefund) TableName() string {
	return "fact_refunds"
}

// FactRefundItem stores normalized SKU-level refund lines linked to FactRefund.
type FactRefundItem struct {
	orms.Model[uint]
	RefundID         uint            `gorm:"column:refund_id;not null;index:idx_refund_id;comment:Foreign key to fact_refunds.id" json:"refund_id"`
	Channel          string          `gorm:"column:channel;size:32;not null;index:idx_dim;comment:Channel identifier" json:"channel"`
	ExtRefundID      string          `gorm:"column:ext_refund_id;size:64;not null;index:idx_ext_refund_id;comment:External after-sale ID" json:"ext_refund_id"`
	ExtOrderID       string          `gorm:"column:ext_order_id;size:64;not null;comment:Associated external order ID" json:"ext_order_id"`
	ExtItemID        string          `gorm:"column:ext_item_id;size:64;not null;index:idx_dim;comment:External item ID" json:"ext_item_id"`
	ExtSkuCode       string          `gorm:"column:ext_sku_code;size:64;not null;default:'';comment:External SKU code" json:"ext_sku_code"`
	Barcode          string          `gorm:"column:barcode;size:64;comment:SKU barcode" json:"barcode,omitempty"`
	ProductName      string          `gorm:"column:product_name;size:255;comment:Product display name" json:"product_name"`
	ImageURL         string          `gorm:"column:image_url;size:512;comment:SKU image URL" json:"image_url,omitempty"`
	IP               string          `gorm:"column:ip;size:64;not null;default:'未分类';index:idx_dim;comment:Business IP dimension" json:"ip"`
	Category         string          `gorm:"column:category;size:64;not null;default:'未分类';index:idx_dim;comment:Business category dimension" json:"category"`
	UnitPrice        decimal.Decimal `gorm:"column:unit_price;type:decimal(14,2);not null;default:0;comment:Unit price per SKU" json:"unit_price" swaggertype:"string"`
	BoughtQty        int             `gorm:"column:bought_qty;not null;default:0;comment:Original purchased quantity" json:"bought_qty"`
	AppliedQty       int             `gorm:"column:applied_qty;not null;default:0;comment:Requested refund quantity" json:"applied_qty"`
	RefundedQty      int             `gorm:"column:refunded_qty;not null;default:0;comment:Actual refunded quantity" json:"refunded_qty"`
	RefundAmount     decimal.Decimal `gorm:"column:refund_amount;type:decimal(14,2);not null;default:0;comment:Actual refunded amount for this SKU" json:"refund_amount" swaggertype:"string"`
	ExchangeItemID   string          `gorm:"column:exchange_item_id;size:64;comment:Replacement item ID for exchange" json:"exchange_item_id,omitempty"`
	ExchangeItemName string          `gorm:"column:exchange_item_name;size:255;comment:Replacement item name for exchange" json:"exchange_item_name,omitempty"`
	ExchangeSkuCode  string          `gorm:"column:exchange_sku_code;size:64;comment:Replacement SKU code for exchange" json:"exchange_sku_code,omitempty"`
	ExchangeBarcode  string          `gorm:"column:exchange_barcode;size:64;comment:Replacement barcode for exchange" json:"exchange_barcode,omitempty"`
}

func (FactRefundItem) TableName() string {
	return "fact_refund_items"
}
