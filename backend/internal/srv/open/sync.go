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
	ProductName      string           `json:"product_name"`
	IP               string           `json:"ip"`
	Category         string           `json:"category"`
	Quantity         int              `json:"quantity"`
	UnitPrice        decimal.Decimal  `json:"unit_price" swaggertype:"string"`
	PaidAmount       decimal.Decimal  `json:"paid_amount" swaggertype:"string"`
	UnitCostSnapshot *decimal.Decimal `json:"unit_cost_snapshot,omitempty" swaggertype:"string"`
}

type SyncOrderOut struct {
	ID              uint               `json:"id"`
	Channel         string             `json:"channel"`
	SellerID        string             `json:"seller_id"`
	ExtOrderID      string             `json:"ext_order_id"`
	OriginalOrderID string             `json:"original_order_id,omitempty"`
	PackageType     int                `json:"package_type"`
	Module          string             `json:"module"`
	OrderStatus     int                `json:"order_status"`
	AfterSaleStatus int                `json:"after_sale_status"`
	OrderTime       time.Time          `json:"order_time"`
	PayTime         *time.Time         `json:"pay_time,omitempty"`
	DeliveryTime    *time.Time         `json:"delivery_time,omitempty"`
	ConfirmTime     *time.Time         `json:"confirm_time,omitempty"`
	CancelTime      *time.Time         `json:"cancel_time,omitempty"`
	ExtUpdatedAt    time.Time          `json:"ext_updated_at"`
	GoodsAmount     decimal.Decimal    `json:"goods_amount" swaggertype:"string"`
	ShippingFee     decimal.Decimal    `json:"shipping_fee" swaggertype:"string"`
	TotalPayAmount  decimal.Decimal    `json:"total_pay_amount" swaggertype:"string"`
	IsPaid          bool               `json:"is_paid"`
	IsConfirmed     bool               `json:"is_confirmed"`
	Stage           string             `json:"stage"`
	BuyerKey        string             `json:"buyer_key,omitempty"`
	IsRepurchase    bool               `json:"is_repurchase"`
	Items           []SyncOrderItemOut `json:"items"`
}

type SyncOrdersOut struct {
	Items      []SyncOrderOut `json:"items"`
	NextCursor string         `json:"next_cursor"`
	HasMore    bool           `json:"has_more"`
}

type SyncRefundItemOut struct {
	ExtItemID    string          `json:"ext_item_id"`
	ExtSkuCode   string          `json:"ext_sku_code"`
	ProductName  string          `json:"product_name"`
	IP           string          `json:"ip"`
	Category     string          `json:"category"`
	AppliedQty   int             `json:"applied_qty"`
	RefundedQty  int             `json:"refunded_qty"`
	RefundAmount decimal.Decimal `json:"refund_amount" swaggertype:"string"`
}

type SyncRefundOut struct {
	ID                  uint                `json:"id"`
	Channel             string              `json:"channel"`
	SellerID            string              `json:"seller_id"`
	ExtRefundID         string              `json:"ext_refund_id"`
	ExtOrderID          string              `json:"ext_order_id"`
	ReturnType          int                 `json:"return_type"`
	AfterSaleStatus     int                 `json:"after_sale_status"`
	RefundStatus        int                 `json:"refund_status"`
	IsRefunded          bool                `json:"is_refunded"`
	ApplyTime           *time.Time          `json:"apply_time,omitempty"`
	RefundFinishTime    *time.Time          `json:"refund_finish_time,omitempty"`
	ExtUpdatedAt        time.Time           `json:"ext_updated_at"`
	RefundGoodsAmount   decimal.Decimal     `json:"refund_goods_amount" swaggertype:"string"`
	RefundFreightAmount decimal.Decimal     `json:"refund_freight_amount" swaggertype:"string"`
	Stage               string              `json:"stage"`
	DelayBand           int8                `json:"delay_band"`
	ExtReasonID         string              `json:"ext_reason_id,omitempty"`
	ExtReasonText       string              `json:"ext_reason_text,omitempty"`
	StdReason           string              `json:"std_reason"`
	Items               []SyncRefundItemOut `json:"items"`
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
