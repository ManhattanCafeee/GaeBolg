package db

import (
	"time"

	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Standard 7 refund reasons matching the revenue dashboard specification.
const (
	StdReasonDontWant     = "不想要了"
	StdReasonQualityIssue = "商品质量问题"
	StdReasonWrongMissing = "发错货 / 漏发"
	StdReasonLogisticsDmg = "物流破损"
	StdReasonSlowShipping = "发货太慢"
	StdReasonCSNegotiated = "客服协商退款"
	StdReasonOther        = "其他"
)

// IsValidStdReason reports whether reason matches one of the 7 standard refund reason categories.
func IsValidStdReason(reason string) bool {
	switch reason {
	case StdReasonDontWant,
		StdReasonQualityIssue,
		StdReasonWrongMissing,
		StdReasonLogisticsDmg,
		StdReasonSlowShipping,
		StdReasonCSNegotiated,
		StdReasonOther:
		return true
	default:
		return false
	}
}

// SkuDimMapping maps upstream channel item/SKU identifiers to business IP, category, module override, presale flag, unit cost, and catalog metadata.
type SkuDimMapping struct {
	orms.Model[uint]
	Channel          string           `gorm:"column:channel;size:32;not null;uniqueIndex:uk_channel_sku;comment:Channel identifier" json:"channel"`
	ExtItemID        string           `gorm:"column:ext_item_id;size:64;not null;uniqueIndex:uk_channel_sku;comment:External item ID" json:"ext_item_id"`
	ExtSkuCode       string           `gorm:"column:ext_sku_code;size:64;not null;default:'';uniqueIndex:uk_channel_sku;comment:External SKU code" json:"ext_sku_code"`
	ErpCode          string           `gorm:"column:erp_code;size:64;index:idx_erp_code;comment:Merchant ERP code" json:"erp_code"`
	Barcode          string           `gorm:"column:barcode;size:64;comment:SKU barcode from catalog" json:"barcode,omitempty"`
	ProductName      string           `gorm:"column:product_name;size:255;comment:Product display name" json:"product_name"`
	Spec             string           `gorm:"column:spec;size:255;comment:SKU specification label" json:"spec,omitempty"`
	ImageURL         string           `gorm:"column:image_url;size:512;comment:SKU or item image URL" json:"image_url,omitempty"`
	IP               string           `gorm:"column:ip;size:64;not null;default:'未分类';comment:Business IP dimension" json:"ip"`
	Category         string           `gorm:"column:category;size:64;not null;default:'未分类';comment:Business category dimension" json:"category"`
	ModuleOverride   string           `gorm:"column:module_override;size:64;comment:Optional business module override" json:"module_override"`
	IsPresale        *bool            `gorm:"column:is_presale;comment:Optional presale flag override (excludes line from gross profit)" json:"is_presale,omitempty"`
	IsGift           bool             `gorm:"column:is_gift;not null;default:false;comment:Whether SKU is marked as a gift in catalog" json:"is_gift"`
	UnitCost         *decimal.Decimal `gorm:"column:unit_cost;type:decimal(12,2);comment:Optional unit cost for gross profit" json:"unit_cost" swaggertype:"string"`
	OriginalPrice    *decimal.Decimal `gorm:"column:original_price;type:decimal(12,2);comment:Catalog original list price" json:"original_price,omitempty" swaggertype:"string"`
	BrandID          string           `gorm:"column:brand_id;size:64;comment:Upstream brand ID" json:"brand_id,omitempty"`
	BrandName        string           `gorm:"column:brand_name;size:128;comment:Upstream brand name" json:"brand_name,omitempty"`
	XhsCategoryID    string           `gorm:"column:xhs_category_id;size:64;comment:Upstream XHS leaf category ID" json:"xhs_category_id,omitempty"`
	XhsCategoryName  string           `gorm:"column:xhs_category_name;size:128;comment:Upstream XHS leaf category name" json:"xhs_category_name,omitempty"`
	DeliveryMode     string           `gorm:"column:delivery_mode;size:64;comment:Upstream delivery mode" json:"delivery_mode,omitempty"`
	UnionItemDetails JSONRaw          `gorm:"column:union_item_details;type:json;comment:Optional bundle union item details JSON" json:"union_item_details,omitempty"`
	MetaSource       string           `gorm:"column:meta_source;size:32;not null;default:'manual';comment:Metadata source (manual or xhs_catalog)" json:"meta_source"`
	CatalogSyncedAt  *time.Time       `gorm:"column:catalog_synced_at;type:datetime(3);comment:Last catalog enrichment timestamp" json:"catalog_synced_at,omitempty"`
}

func (SkuDimMapping) TableName() string {
	return "sku_dim_mappings"
}

func UpsertSkuDimMapping(tx *gorm.DB, rec *SkuDimMapping) error {
	if rec.MetaSource == "" {
		rec.MetaSource = "manual"
	}
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "channel"}, {Name: "ext_item_id"}, {Name: "ext_sku_code"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"erp_code",
			"product_name",
			"ip",
			"category",
			"module_override",
			"is_presale",
			"unit_cost",
			"meta_source",
			"updated_at",
		}),
	}).Create(rec).Error
}

// RefundReasonMapping maps upstream platform after-sale reason IDs to standard 7-category refund reasons.
type RefundReasonMapping struct {
	orms.Model[uint]
	Channel        string `gorm:"column:channel;size:32;not null;uniqueIndex:uk_channel_reason;comment:Channel identifier" json:"channel"`
	ExtReasonID    string `gorm:"column:ext_reason_id;size:64;not null;uniqueIndex:uk_channel_reason;comment:External platform reason ID" json:"ext_reason_id"`
	ExtReasonText  string `gorm:"column:ext_reason_text;size:255;comment:External platform reason description" json:"ext_reason_text"`
	StdReason      string `gorm:"column:std_reason;size:64;not null;comment:Standardized 7-category refund reason" json:"std_reason"`
	IsControllable bool   `gorm:"column:is_controllable;not null;default:false;comment:Whether reason belongs to controllable product or fulfillment cost" json:"is_controllable"`
}

func (RefundReasonMapping) TableName() string {
	return "refund_reason_mappings"
}

func UpsertRefundReasonMapping(tx *gorm.DB, rec *RefundReasonMapping) error {
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "channel"}, {Name: "ext_reason_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"ext_reason_text",
			"std_reason",
			"is_controllable",
			"updated_at",
		}),
	}).Create(rec).Error
}
