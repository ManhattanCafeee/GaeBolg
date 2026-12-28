package private_site

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

var shanghaiLoc = loadShanghai()

func loadShanghai() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// ListRequest defines pagination and time-window parameters for private-site list endpoints.
type ListRequest struct {
	SellerID  string
	TimeType  string // "created" or "updated"
	StartTime time.Time
	EndTime   time.Time
	Page      int
	PageSize  int
}

// FlexInt decodes either a JSON integer or a quoted integer string.
type FlexInt int

func (f *FlexInt) UnmarshalJSON(data []byte) error {
	b := bytes.TrimSpace(data)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*f = 0
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			*f = 0
			return nil
		}
		v, err := strconv.Atoi(s)
		if err != nil {
			return err
		}
		*f = FlexInt(v)
		return nil
	}
	var v int
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*f = FlexInt(v)
	return nil
}

// FlexDecimal decodes either a JSON number or a quoted decimal string.
type FlexDecimal struct {
	Value decimal.Decimal
	Valid bool
}

func (f *FlexDecimal) UnmarshalJSON(data []byte) error {
	b := bytes.TrimSpace(data)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		f.Value = decimal.Zero
		f.Valid = false
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			f.Value = decimal.Zero
			f.Valid = false
			return nil
		}
		d, err := decimal.NewFromString(s)
		if err != nil {
			return err
		}
		f.Value = d
		f.Valid = true
		return nil
	}
	var num json.Number
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&num); err != nil {
		return err
	}
	d, err := decimal.NewFromString(num.String())
	if err != nil {
		return err
	}
	f.Value = d
	f.Valid = true
	return nil
}

// FlexTime decodes RFC3339, "YYYY-MM-DD HH:MM:SS", "YYYY-MM-DD", Unix ms, or Unix s timestamps.
type FlexTime struct {
	Time time.Time
}

func (f *FlexTime) UnmarshalJSON(data []byte) error {
	b := bytes.TrimSpace(data)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		f.Time = time.Time{}
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" || s == "0" {
			f.Time = time.Time{}
			return nil
		}
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			f.Time = t.In(shanghaiLoc)
			return nil
		}
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, shanghaiLoc); err == nil {
			f.Time = t
			return nil
		}
		if t, err := time.ParseInLocation("2006-01-02", s, shanghaiLoc); err == nil {
			f.Time = t
			return nil
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			f.Time = unixAutoToTime(n)
			return nil
		}
		return fmt.Errorf("unsupported timestamp string %q", s)
	}
	var n int64
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	f.Time = unixAutoToTime(n)
	return nil
}

func unixAutoToTime(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	if v >= 1e12 {
		return time.UnixMilli(v).In(shanghaiLoc)
	}
	return time.Unix(v, 0).In(shanghaiLoc)
}

// Ptr returns nil when Time is zero, otherwise a pointer to a copy.
func (f FlexTime) Ptr() *time.Time {
	if f.Time.IsZero() {
		return nil
	}
	t := f.Time
	return &t
}

// Order represents one normalized order returned by the private-site internal API.
type Order struct {
	OrderID          string          `json:"order_id"`
	OriginalOrderID  string          `json:"original_order_id"`
	SellerID         string          `json:"seller_id"`
	Module           string          `json:"module"` // e.g. "一番赏", "盲盒机", "吃谷机", "小程序现货", "小程序预售", "小程序预售/现货"
	OrderStatus      FlexInt         `json:"order_status"`
	AfterSaleStatus  FlexInt         `json:"after_sale_status"`
	OrderTime        FlexTime        `json:"order_time"`
	PayTime          FlexTime        `json:"pay_time"`
	DeliveryTime     FlexTime        `json:"delivery_time"`
	ConfirmTime      FlexTime        `json:"confirm_time"`
	CancelTime       FlexTime        `json:"cancel_time"`
	UpdatedAt        FlexTime        `json:"updated_at"`
	GoodsAmount      FlexDecimal     `json:"goods_amount"`
	ShippingFee      FlexDecimal     `json:"shipping_fee"`
	TotalPayAmount   FlexDecimal     `json:"total_pay_amount"`
	IsPaid           *bool           `json:"is_paid"`
	IsConfirmed      *bool           `json:"is_confirmed"`
	PackageCount     *FlexInt        `json:"package_count"` // optional outbound package count (defaults to 1 when shipped)
	BuyerID          string          `json:"buyer_id"`
	BuyerKey         string          `json:"buyer_key"`          // optional pre-hashed buyer key
	IsRepurchase     *bool           `json:"is_repurchase"`      // nil -> derive from prior paid draw orders
	DrawKind         string          `json:"draw_kind"`          // optional: "official" | "self_made" (or "官方赏" | "自制赏")
	DrawBatchID      string          `json:"draw_batch_id"`      // optional draw pool/batch ID
	BatchCompletedAt FlexTime        `json:"batch_completed_at"` // optional official draw full-batch completion time
	Items            []OrderItem     `json:"items"`
	RawJSON          json.RawMessage `json:"-"`
}

// OrderItem represents one SKU line in a private-site order.
type OrderItem struct {
	ItemID      string      `json:"item_id"`
	SkuCode     string      `json:"sku_code"`
	ErpCode     string      `json:"erp_code"`
	ProductName string      `json:"product_name"`
	IP          string      `json:"ip"`
	Category    string      `json:"category"`
	Quantity    FlexInt     `json:"quantity"`
	UnitPrice   FlexDecimal `json:"unit_price"`
	PaidAmount  FlexDecimal `json:"paid_amount"`
	UnitCost    FlexDecimal `json:"unit_cost"`
	IsPresale   *bool       `json:"is_presale"` // optional line-level presale flag for V9.6 mixed orders
	IsGift      *bool       `json:"is_gift"`
}

// OrderListResp represents a paginated list of orders from the private-site internal API.
type OrderListResp struct {
	Items   []json.RawMessage `json:"items"`
	Total   FlexInt           `json:"total"`
	HasMore bool              `json:"has_more"`
}

// DecodeOrders decodes each raw item into an Order while preserving its individual RawJSON.
func (r *OrderListResp) DecodeOrders() ([]Order, error) {
	if r == nil || len(r.Items) == 0 {
		return nil, nil
	}
	out := make([]Order, 0, len(r.Items))
	for i, raw := range r.Items {
		var o Order
		if err := json.Unmarshal(raw, &o); err != nil {
			return nil, fmt.Errorf("decode private_site order[%d]: %w", i, err)
		}
		o.RawJSON = append(json.RawMessage(nil), raw...)
		out = append(out, o)
	}
	return out, nil
}

// Refund represents one after-sale refund returned by the private-site internal API.
type Refund struct {
	RefundID            string          `json:"refund_id"`
	OrderID             string          `json:"order_id"`
	SellerID            string          `json:"seller_id"`
	ReturnType          FlexInt         `json:"return_type"`
	AfterSaleStatus     FlexInt         `json:"after_sale_status"`
	RefundStatus        FlexInt         `json:"refund_status"`
	IsRefunded          *bool           `json:"is_refunded"`
	ApplyTime           FlexTime        `json:"apply_time"`
	RefundFinishTime    FlexTime        `json:"refund_finish_time"`
	UpdatedAt           FlexTime        `json:"updated_at"`
	RefundGoodsAmount   FlexDecimal     `json:"refund_goods_amount"`
	RefundFreightAmount FlexDecimal     `json:"refund_freight_amount"`
	ReasonID            string          `json:"reason_id"`
	ReasonText          string          `json:"reason_text"`
	StdReason           string          `json:"std_reason"`
	Items               []RefundItem    `json:"items"`
	RawJSON             json.RawMessage `json:"-"`
}

// RefundItem represents one SKU line in a private-site refund.
type RefundItem struct {
	ItemID       string      `json:"item_id"`
	SkuCode      string      `json:"sku_code"`
	ProductName  string      `json:"product_name"`
	IP           string      `json:"ip"`
	Category     string      `json:"category"`
	AppliedQty   FlexInt     `json:"applied_qty"`
	RefundedQty  FlexInt     `json:"refunded_qty"`
	RefundAmount FlexDecimal `json:"refund_amount"`
}

// RefundListResp represents a paginated list of refunds from the private-site internal API.
type RefundListResp struct {
	Items   []json.RawMessage `json:"items"`
	Total   FlexInt           `json:"total"`
	HasMore bool              `json:"has_more"`
}

// DecodeRefunds decodes each raw item into a Refund while preserving its individual RawJSON.
func (r *RefundListResp) DecodeRefunds() ([]Refund, error) {
	if r == nil || len(r.Items) == 0 {
		return nil, nil
	}
	out := make([]Refund, 0, len(r.Items))
	for i, raw := range r.Items {
		var rf Refund
		if err := json.Unmarshal(raw, &rf); err != nil {
			return nil, fmt.Errorf("decode private_site refund[%d]: %w", i, err)
		}
		rf.RawJSON = append(json.RawMessage(nil), raw...)
		out = append(out, rf)
	}
	return out, nil
}
