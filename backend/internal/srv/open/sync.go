package open

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/service/revenue"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/shopspring/decimal"
)

const (
	defaultSyncLimit = 50
	maxSyncLimit     = 200
	minMySQLDateYear = 1000
	maxMySQLDateYear = 9999
	maxMySQLUnixSec  = 253402271999 // 9999-12-31T15:59:59Z == 9999-12-31T23:59:59+08:00
)

func validateMySQLDateTime(t time.Time) (time.Time, error) {
	if t.IsZero() {
		return time.Time{}, fmt.Errorf("timestamp must not be zero")
	}
	local := t.In(revenue.ShanghaiLocation())
	y := local.Year()
	if y < minMySQLDateYear || y > maxMySQLDateYear {
		return time.Time{}, fmt.Errorf("timestamp year %d is outside supported range [%d, %d]", y, minMySQLDateYear, maxMySQLDateYear)
	}
	return local, nil
}

type syncCursor struct {
	TS time.Time
	ID uint
}

type syncCursorWire struct {
	TS string `json:"ts"`
	ID uint   `json:"id"`
}

func encodeSyncCursor(cur *syncCursor) string {
	if cur == nil || cur.TS.IsZero() {
		return ""
	}
	b, err := json.Marshal(syncCursorWire{
		TS: cur.TS.In(revenue.ShanghaiLocation()).Format(time.RFC3339Nano),
		ID: cur.ID,
	})
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeSyncCursor(raw string) (*syncCursor, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid cursor encoding")
	}
	var wire syncCursorWire
	if err := json.Unmarshal(b, &wire); err != nil {
		return nil, fmt.Errorf("invalid cursor payload")
	}
	ts, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(wire.TS))
	if err != nil {
		return nil, fmt.Errorf("invalid cursor timestamp")
	}
	localTS, err := validateMySQLDateTime(ts)
	if err != nil {
		return nil, fmt.Errorf("invalid cursor timestamp: %w", err)
	}
	return &syncCursor{
		TS: localTS,
		ID: wire.ID,
	}, nil
}

func parseUpdatedAfter(raw string) (*time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	loc := revenue.ShanghaiLocation()
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		tt, verr := validateMySQLDateTime(t)
		if verr != nil {
			return nil, fmt.Errorf("invalid updated_after %q: %w", raw, verr)
		}
		return &tt, nil
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, loc); err == nil {
		tt, verr := validateMySQLDateTime(t)
		if verr != nil {
			return nil, fmt.Errorf("invalid updated_after %q: %w", raw, verr)
		}
		return &tt, nil
	}
	if t, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
		tt, verr := validateMySQLDateTime(t)
		if verr != nil {
			return nil, fmt.Errorf("invalid updated_after %q: %w", raw, verr)
		}
		return &tt, nil
	}
	if sec, err := strconv.ParseInt(s, 10, 64); err == nil && sec >= 0 {
		if sec > maxMySQLUnixSec {
			return nil, fmt.Errorf("invalid updated_after %q: timestamp exceeds supported range", raw)
		}
		tt, verr := validateMySQLDateTime(time.Unix(sec, 0))
		if verr != nil {
			return nil, fmt.Errorf("invalid updated_after %q: %w", raw, verr)
		}
		return &tt, nil
	}
	return nil, fmt.Errorf("invalid updated_after %q: expected RFC3339, YYYY-MM-DD HH:MM:SS, YYYY-MM-DD, or unix seconds", raw)
}

// --- Sync DTOs ---

type SyncOrderItemOut struct {
	ExtItemID        string           `json:"ext_item_id"`
	ExtSkuCode       string           `json:"ext_sku_code"`
	ErpCode          string           `json:"erp_code"`
	Barcode          string           `json:"barcode,omitempty"`
	ProductName      string           `json:"product_name"`
	SkuSpec          string           `json:"sku_spec,omitempty"`
	ImageURL         string           `json:"image_url,omitempty"`
	IP               string           `json:"ip"`
	Category         string           `json:"category"`
	Quantity         int              `json:"quantity"`
	RawPrice         decimal.Decimal  `json:"raw_price" swaggertype:"string"`
	UnitPrice        decimal.Decimal  `json:"unit_price" swaggertype:"string"`
	PaidAmount       decimal.Decimal  `json:"paid_amount" swaggertype:"string"`
	MerchantDiscount decimal.Decimal  `json:"merchant_discount" swaggertype:"string"`
	PlatformDiscount decimal.Decimal  `json:"platform_discount" swaggertype:"string"`
	TaxAmount        decimal.Decimal  `json:"tax_amount" swaggertype:"string"`
	DepositAmount    decimal.Decimal  `json:"deposit_amount" swaggertype:"string"`
	IsGift           bool             `json:"is_gift"`
	IsPresale        bool             `json:"is_presale"`
	DeliveryMode     string           `json:"delivery_mode,omitempty"`
	UnitCostSnapshot *decimal.Decimal `json:"unit_cost_snapshot,omitempty" swaggertype:"string"`
}

type SyncOrderOut struct {
	ID                       uint               `json:"id"`
	Channel                  string             `json:"channel"`
	SellerID                 string             `json:"seller_id"`
	ExtOrderID               string             `json:"ext_order_id"`
	OriginalOrderID          string             `json:"original_order_id,omitempty"`
	PackageType              int                `json:"package_type"`
	Module                   string             `json:"module"`
	OrderStatus              int                `json:"order_status"`
	AfterSaleStatus          int                `json:"after_sale_status"`
	OrderTime                time.Time          `json:"order_time"`
	PayTime                  *time.Time         `json:"pay_time,omitempty"`
	DeliveryTime             *time.Time         `json:"delivery_time,omitempty"`
	ConfirmTime              *time.Time         `json:"confirm_time,omitempty"`
	CancelTime               *time.Time         `json:"cancel_time,omitempty"`
	PromiseLastDeliveryTime  *time.Time         `json:"promise_last_delivery_time,omitempty"`
	PresaleDeliveryStartTime *time.Time         `json:"presale_delivery_start_time,omitempty"`
	PresaleDeliveryEndTime   *time.Time         `json:"presale_delivery_end_time,omitempty"`
	ExtUpdatedAt             time.Time          `json:"ext_updated_at"`
	GoodsAmount              decimal.Decimal    `json:"goods_amount" swaggertype:"string"`
	ShippingFee              decimal.Decimal    `json:"shipping_fee" swaggertype:"string"`
	TotalPayAmount           decimal.Decimal    `json:"total_pay_amount" swaggertype:"string"`
	DepositAmount            decimal.Decimal    `json:"deposit_amount" swaggertype:"string"`
	MerchantDiscount         decimal.Decimal    `json:"merchant_discount" swaggertype:"string"`
	PlatformDiscount         decimal.Decimal    `json:"platform_discount" swaggertype:"string"`
	MerchantActualReceive    decimal.Decimal    `json:"merchant_actual_receive" swaggertype:"string"`
	ChangePriceAmount        decimal.Decimal    `json:"change_price_amount" swaggertype:"string"`
	PaymentType              int                `json:"payment_type"`
	ExpressCompanyCode       string             `json:"express_company_code,omitempty"`
	ExpressTrackingNo        string             `json:"express_tracking_no,omitempty"`
	LogisticsMode            string             `json:"logistics_mode,omitempty"`
	PlanInfoName             string             `json:"plan_info_name,omitempty"`
	IsUnpack                 bool               `json:"is_unpack"`
	PackageCount             int                `json:"package_count"`
	ReceiverCountry          string             `json:"receiver_country,omitempty"`
	ReceiverProvince         string             `json:"receiver_province,omitempty"`
	ReceiverCity             string             `json:"receiver_city,omitempty"`
	ReceiverDistrict         string             `json:"receiver_district,omitempty"`
	CustomerRemark           string             `json:"customer_remark,omitempty"`
	SellerRemark             string             `json:"seller_remark,omitempty"`
	SellerRemarkFlag         int                `json:"seller_remark_flag"`
	OpenAddressID            string             `json:"open_address_id,omitempty"`
	IsPaid                   bool               `json:"is_paid"`
	IsConfirmed              bool               `json:"is_confirmed"`
	IsMixedOrder             bool               `json:"is_mixed_order"`
	Stage                    string             `json:"stage"`
	BuyerKey                 string             `json:"buyer_key,omitempty"`
	IsRepurchase             bool               `json:"is_repurchase"`
	IsBuyerRepurchase        bool               `json:"is_buyer_repurchase"`
	DrawKind                 string             `json:"draw_kind,omitempty"`
	DrawBatchID              string             `json:"draw_batch_id,omitempty"`
	BatchCompletedAt         *time.Time         `json:"batch_completed_at,omitempty"`
	Items                    []SyncOrderItemOut `json:"items"`
}

type SyncOrdersOut struct {
	Items      []SyncOrderOut `json:"items"`
	NextCursor string         `json:"next_cursor"`
	HasMore    bool           `json:"has_more"`
}

type SyncRefundItemOut struct {
	ExtItemID        string          `json:"ext_item_id"`
	ExtSkuCode       string          `json:"ext_sku_code"`
	Barcode          string          `json:"barcode,omitempty"`
	ProductName      string          `json:"product_name"`
	ImageURL         string          `json:"image_url,omitempty"`
	IP               string          `json:"ip"`
	Category         string          `json:"category"`
	UnitPrice        decimal.Decimal `json:"unit_price" swaggertype:"string"`
	BoughtQty        int             `json:"bought_qty"`
	AppliedQty       int             `json:"applied_qty"`
	RefundedQty      int             `json:"refunded_qty"`
	RefundAmount     decimal.Decimal `json:"refund_amount" swaggertype:"string"`
	ExchangeItemID   string          `json:"exchange_item_id,omitempty"`
	ExchangeItemName string          `json:"exchange_item_name,omitempty"`
	ExchangeSkuCode  string          `json:"exchange_sku_code,omitempty"`
	ExchangeBarcode  string          `json:"exchange_barcode,omitempty"`
}

type SyncRefundOut struct {
	ID                       uint                `json:"id"`
	Channel                  string              `json:"channel"`
	SellerID                 string              `json:"seller_id"`
	ExtRefundID              string              `json:"ext_refund_id"`
	ExtOrderID               string              `json:"ext_order_id"`
	ExchangePackageID        string              `json:"exchange_package_id,omitempty"`
	ReturnType               int                 `json:"return_type"`
	AfterSaleStatus          int                 `json:"after_sale_status"`
	RefundStatus             int                 `json:"refund_status"`
	IsRefunded               bool                `json:"is_refunded"`
	ApplyTime                *time.Time          `json:"apply_time,omitempty"`
	RefundFinishTime         *time.Time          `json:"refund_finish_time,omitempty"`
	FillExpressTime          *time.Time          `json:"fill_express_time,omitempty"`
	ExpressSignTime          *time.Time          `json:"express_sign_time,omitempty"`
	AutoReceiveDeadline      *time.Time          `json:"auto_receive_deadline,omitempty"`
	ExtUpdatedAt             time.Time           `json:"ext_updated_at"`
	RefundGoodsAmount        decimal.Decimal     `json:"refund_goods_amount" swaggertype:"string"`
	RefundFreightAmount      decimal.Decimal     `json:"refund_freight_amount" swaggertype:"string"`
	ReturnExpressRefundable  bool                `json:"return_express_refundable"`
	ReturnExpressRefunded    bool                `json:"return_express_refunded"`
	ReceiveAbnormalType      int                 `json:"receive_abnormal_type"`
	ShipNeeded               bool                `json:"ship_needed"`
	ReturnExpressNo          string              `json:"return_express_no,omitempty"`
	ReturnExpressCompany     string              `json:"return_express_company,omitempty"`
	ReturnExpressCompanyCode string              `json:"return_express_company_code,omitempty"`
	OpenAddressID            string              `json:"open_address_id,omitempty"`
	Desc                     string              `json:"desc,omitempty"`
	Note                     string              `json:"note,omitempty"`
	ProofPhotos              []string            `json:"proof_photos,omitempty"`
	Stage                    string              `json:"stage"`
	DelayBand                int8                `json:"delay_band"`
	ExtReasonID              string              `json:"ext_reason_id,omitempty"`
	ExtReasonText            string              `json:"ext_reason_text,omitempty"`
	StdReason                string              `json:"std_reason"`
	Items                    []SyncRefundItemOut `json:"items"`
}

type SyncRefundsOut struct {
	Items      []SyncRefundOut `json:"items"`
	NextCursor string          `json:"next_cursor"`
	HasMore    bool            `json:"has_more"`
}

type syncHandler struct {
	reader SyncReader
}

func (h *syncHandler) parseSyncQuery(c fiber.Ctx) (SyncQuery, error) {
	client := ClientFromCtx(c)
	if client == nil {
		return SyncQuery{}, &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.Unauthorized, Message: "Missing authenticated client context"}
	}
	channels, err := resolveAuthorizedChannels(parseCSVParam(c.Query("channels")), client.AllowedChannels)
	if err != nil {
		return SyncQuery{}, err
	}

	limit := defaultSyncLimit
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		v, perr := strconv.Atoi(raw)
		if perr != nil || v < 1 || v > maxSyncLimit {
			return SyncQuery{}, &fext.Fail{
				Status:  fiber.StatusBadRequest,
				Code:    internal.InvalidData,
				Message: fmt.Sprintf("limit must be an integer between 1 and %d", maxSyncLimit),
			}
		}
		limit = v
	}

	cur, err := decodeSyncCursor(c.Query("cursor"))
	if err != nil {
		return SyncQuery{}, &fext.Fail{
			Status:  fiber.StatusBadRequest,
			Code:    internal.OpenAPICursorInvalid,
			Message: err.Error(),
		}
	}

	updatedAfter, err := parseUpdatedAfter(c.Query("updated_after"))
	if err != nil {
		return SyncQuery{}, &fext.Fail{
			Status:  fiber.StatusBadRequest,
			Code:    internal.InvalidData,
			Message: err.Error(),
		}
	}

	return SyncQuery{
		Channels:     channels,
		UpdatedAfter: updatedAfter,
		Cursor:       cur,
		Limit:        limit,
	}, nil
}

// @Summary		Incremental Normalized Orders Sync
// @Description	Cursor-paginated incremental pull of normalized orders and SKU line items ordered by (ext_updated_at, id).
// @Tags			open-sync
// @ID				OpenSync__orders
// @Produce		json
// @Security		OpenAppKey || OpenTimestamp || OpenNonce || OpenSignature
// @Param			updated_after	query	string	false	"Inclusive lower bound on ext_updated_at (RFC3339, YYYY-MM-DD HH:MM:SS, YYYY-MM-DD, or unix seconds)"
// @Param			cursor			query	string	false	"Opaque cursor returned by previous page (takes precedence over updated_after)"
// @Param			channels		query	string	false	"Comma-separated channel list (defaults to client allowed_channels)"
// @Param			limit			query	int		false	"Maximum records per page (1..200)"	default(50)
// @Success		200	{object}	SyncOrdersOut
// @Failure		400	{object}	fext.Fail
// @Failure		401	{object}	fext.Fail
// @Failure		403	{object}	fext.Fail
// @Failure		429	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/open/api/v1/sync/orders [get]
func (h *syncHandler) Orders(c fiber.Ctx) error {
	q, err := h.parseSyncQuery(c)
	if err != nil {
		return err
	}
	items, hasMore, nextCur, err := h.reader.ListOrders(c.Context(), q)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to query orders", System: err}
	}
	if items == nil {
		items = []SyncOrderOut{}
	}
	return c.JSON(SyncOrdersOut{
		Items:      items,
		NextCursor: encodeSyncCursor(nextCur),
		HasMore:    hasMore,
	})
}

// @Summary		Incremental Normalized Refunds Sync
// @Description	Cursor-paginated incremental pull of normalized after-sale refunds and SKU line items ordered by (ext_updated_at, id).
// @Tags			open-sync
// @ID				OpenSync__refunds
// @Produce		json
// @Security		OpenAppKey || OpenTimestamp || OpenNonce || OpenSignature
// @Param			updated_after	query	string	false	"Inclusive lower bound on ext_updated_at (RFC3339, YYYY-MM-DD HH:MM:SS, YYYY-MM-DD, or unix seconds)"
// @Param			cursor			query	string	false	"Opaque cursor returned by previous page (takes precedence over updated_after)"
// @Param			channels		query	string	false	"Comma-separated channel list (defaults to client allowed_channels)"
// @Param			limit			query	int		false	"Maximum records per page (1..200)"	default(50)
// @Success		200	{object}	SyncRefundsOut
// @Failure		400	{object}	fext.Fail
// @Failure		401	{object}	fext.Fail
// @Failure		403	{object}	fext.Fail
// @Failure		429	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/open/api/v1/sync/refunds [get]
func (h *syncHandler) Refunds(c fiber.Ctx) error {
	q, err := h.parseSyncQuery(c)
	if err != nil {
		return err
	}
	items, hasMore, nextCur, err := h.reader.ListRefunds(c.Context(), q)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to query refunds", System: err}
	}
	if items == nil {
		items = []SyncRefundOut{}
	}
	return c.JSON(SyncRefundsOut{
		Items:      items,
		NextCursor: encodeSyncCursor(nextCur),
		HasMore:    hasMore,
	})
}
