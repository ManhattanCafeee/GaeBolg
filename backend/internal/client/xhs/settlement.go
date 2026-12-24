package xhs

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	DefaultMethodMonthlySettlementURL = "finance.getMonthSettleBillUrl"
	maxSettlementBillBytes            = 50 * 1024 * 1024 // 50 MB safety cap
)

// MonthlySettlementURLResp maps the response of the monthly settlement bill download URL API.
// Supports common field name variants (url / downloadUrl / billUrl).
type MonthlySettlementURLResp struct {
	URL         string `json:"url"`
	DownloadURL string `json:"downloadUrl"`
	BillURL     string `json:"billUrl"`
	ExpireTime  int64  `json:"expireTime"` // optional unix s/ms
}

// EffectiveURL returns the first non-empty download URL field.
func (r *MonthlySettlementURLResp) EffectiveURL() string {
	if r == nil {
		return ""
	}
	for _, u := range []string{r.DownloadURL, r.URL, r.BillURL} {
		if t := strings.TrimSpace(u); t != "" {
			return t
		}
	}
	return ""
}

// ParsedSettlementBill summarizes monetary totals parsed from a downloaded XHS monthly bill file.
type ParsedSettlementBill struct {
	Format           string          `json:"format"` // csv | xlsx | zip_csv | zip_xlsx
	Headers          []string        `json:"headers"`
	RowCount         int             `json:"row_count"`
	ServiceFeeActual decimal.Decimal `json:"service_fee_actual"`
	CommissionActual decimal.Decimal `json:"commission_actual"`
	GoodsAmount      decimal.Decimal `json:"goods_amount"`
	RefundAmount     decimal.Decimal `json:"refund_amount"`
	HasServiceFeeCol bool            `json:"has_service_fee_col"`
}

func (c *Client) settlementBillMethod() string {
	if m := strings.TrimSpace(c.cfg.SettlementBillMethod); m != "" {
		return m
	}
	return DefaultMethodMonthlySettlementURL
}

// GetMonthlySettlementURL fetches the temporary (2-hour) monthly reconciliation bill download URL for month ("YYYY-MM").
func (c *Client) GetMonthlySettlementURL(ctx context.Context, accessToken, month string) (*MonthlySettlementURLResp, json.RawMessage, error) {
	m := strings.TrimSpace(month)
	if len(m) != 7 || m[4] != '-' {
		return nil, nil, fmt.Errorf("invalid settlement month %q: expected YYYY-MM", month)
	}
	params := map[string]any{
		"month": m,
	}
	var out MonthlySettlementURLResp
	raw, err := c.Call(ctx, c.settlementBillMethod(), accessToken, params, &out)
	if err != nil {
		return nil, raw, err
	}
	// Fallback: some endpoints return a bare JSON string URL inside data.
	if out.EffectiveURL() == "" && len(raw) > 0 && raw[0] == '"' {
		var bare string
		if uerr := json.Unmarshal(raw, &bare); uerr == nil {
			out.DownloadURL = strings.TrimSpace(bare)
		}
	}
	return &out, raw, nil
}

// DownloadAndParseSettlementBill downloads a monthly settlement file from downloadURL and parses CSV / ZIP / XLSX with zero external dependencies.
func (c *Client) DownloadAndParseSettlementBill(ctx context.Context, downloadURL string) (*ParsedSettlementBill, error) {
	parsedURL, err := url.Parse(strings.TrimSpace(downloadURL))
	if err != nil || parsedURL.Host == "" {
		return nil, fmt.Errorf("invalid settlement download URL")
	}
	scheme := strings.ToLower(parsedURL.Scheme)
	if scheme != "https" && !(scheme == "http" && c.cfg.AllowInsecureBillURL) {
		return nil, fmt.Errorf("settlement download URL must use https scheme")
	}

	httpClient := c.cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create bill download request: %w", err)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download settlement bill: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download settlement bill http=%d", resp.StatusCode)
	}

	limited := io.LimitReader(resp.Body, maxSettlementBillBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read settlement bill body: %w", err)
	}
	if len(data) > maxSettlementBillBytes {
		return nil, fmt.Errorf("settlement bill exceeds %d byte limit", maxSettlementBillBytes)
	}
	return ParseSettlementBillBytes(data)
}

// ParseSettlementBillBytes detects CSV, ZIP-wrapped CSV/XLSX, or XLSX and extracts settlement totals.
func ParseSettlementBillBytes(data []byte) (*ParsedSettlementBill, error) {
	if len(data) == 0 {
		return &ParsedSettlementBill{Format: "empty"}, nil
	}
	// Check ZIP magic header "PK\x03\x04" (covers both .xlsx and .zip archives).
	if len(data) >= 4 && data[0] == 'P' && data[1] == 'K' && data[2] == 0x03 && data[3] == 0x04 {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, fmt.Errorf("open zip/xlsx bill: %w", err)
		}
		if isXLSXArchive(zr) {
			rows, err := readXLSXRows(zr)
			if err != nil {
				return nil, fmt.Errorf("parse xlsx bill: %w", err)
			}
			return summarizeTabularBill("xlsx", rows), nil
		}
		// Generic ZIP containing a CSV or XLSX file.
		for _, f := range zr.File {
			lower := strings.ToLower(f.Name)
			if f.FileInfo().IsDir() {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			entryData, readErr := io.ReadAll(io.LimitReader(rc, maxSettlementBillBytes))
			_ = rc.Close()
			if readErr != nil {
				return nil, readErr
			}
			if strings.HasSuffix(lower, ".xlsx") {
				innerZR, zerr := zip.NewReader(bytes.NewReader(entryData), int64(len(entryData)))
				if zerr != nil {
					return nil, fmt.Errorf("open inner xlsx %s: %w", f.Name, zerr)
				}
				rows, xerr := readXLSXRows(innerZR)
				if xerr != nil {
					return nil, fmt.Errorf("parse inner xlsx %s: %w", f.Name, xerr)
				}
				return summarizeTabularBill("zip_xlsx", rows), nil
			}
			if strings.HasSuffix(lower, ".csv") {
				rows, cerr := readCSVRows(entryData)
				if cerr != nil {
					return nil, fmt.Errorf("parse inner csv %s: %w", f.Name, cerr)
				}
				return summarizeTabularBill("zip_csv", rows), nil
			}
		}
		return nil, fmt.Errorf("zip archive contains no supported .csv or .xlsx bill file")
	}

	rows, err := readCSVRows(data)
	if err != nil {
		return nil, fmt.Errorf("parse csv bill: %w", err)
	}
	return summarizeTabularBill("csv", rows), nil
}

func readCSVRows(data []byte) ([][]string, error) {
	// Strip UTF-8 BOM if present.
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data)
		if err == nil {
			data = decoded
		}
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	return r.ReadAll()
}

func isXLSXArchive(zr *zip.Reader) bool {
	for _, f := range zr.File {
		if strings.HasPrefix(strings.ToLower(f.Name), "xl/worksheets/sheet") {
			return true
		}
	}
	return false
}

func readXLSXRows(zr *zip.Reader) ([][]string, error) {
	var shared []string
	var sheetFile *zip.File
	for _, f := range zr.File {
		name := strings.ToLower(f.Name)
		if name == "xl/sharedstrings.xml" {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			raw, rerr := io.ReadAll(io.LimitReader(rc, maxSettlementBillBytes))
			_ = rc.Close()
			if rerr != nil {
				return nil, rerr
			}
			shared = parseXLSXSharedStrings(raw)
		}
		if sheetFile == nil && strings.HasPrefix(name, "xl/worksheets/sheet") && strings.HasSuffix(name, ".xml") {
			sheetFile = f
		}
	}
	if sheetFile == nil {
		return nil, fmt.Errorf("xlsx worksheet not found")
	}
	rc, err := sheetFile.Open()
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(rc, maxSettlementBillBytes))
	_ = rc.Close()
	if err != nil {
		return nil, err
	}
	return parseXLSXSheetXML(raw, shared)
}

func parseXLSXSharedStrings(data []byte) []string {
	type si struct {
		T  string `xml:"t"`
		Rs []struct {
			T string `xml:"t"`
		} `xml:"r"`
	}
	type sst struct {
		Items []si `xml:"si"`
	}
	var doc sst
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	out := make([]string, len(doc.Items))
	for i, item := range doc.Items {
		if len(item.Rs) > 0 {
			var sb strings.Builder
			for _, r := range item.Rs {
				sb.WriteString(r.T)
			}
			out[i] = sb.String()
		} else {
			out[i] = item.T
		}
	}
	return out
}

func parseXLSXSheetXML(data []byte, shared []string) ([][]string, error) {
	type cell struct {
		R  string `xml:"r,attr"`
		T  string `xml:"t,attr"`
		V  string `xml:"v"`
		IS struct {
			T string `xml:"t"`
		} `xml:"is"`
	}
	type row struct {
		Cells []cell `xml:"c"`
	}
	type worksheet struct {
		Rows []row `xml:"sheetData>row"`
	}
	var ws worksheet
	if err := xml.Unmarshal(data, &ws); err != nil {
		return nil, err
	}
	out := make([][]string, 0, len(ws.Rows))
	for _, r := range ws.Rows {
		if len(r.Cells) == 0 {
			continue
		}
		maxCol := 0
		vals := make(map[int]string, len(r.Cells))
		for idx, c := range r.Cells {
			col := xlsxColIndex(c.R)
			if col < 0 {
				col = idx
			}
			if col > maxCol {
				maxCol = col
			}
			v := strings.TrimSpace(c.V)
			switch c.T {
			case "s":
				if si, err := strconv.Atoi(v); err == nil && si >= 0 && si < len(shared) {
					v = shared[si]
				}
			case "inlineStr":
				v = c.IS.T
			}
			vals[col] = strings.TrimSpace(v)
		}
		line := make([]string, maxCol+1)
		for col, v := range vals {
			line[col] = v
		}
		out = append(out, line)
	}
	return out, nil
}

func xlsxColIndex(ref string) int {
	col := 0
	found := false
	for i := 0; i < len(ref); i++ {
		ch := ref[i]
		if ch >= 'A' && ch <= 'Z' {
			col = col*26 + int(ch-'A'+1)
			found = true
		} else if ch >= 'a' && ch <= 'z' {
			col = col*26 + int(ch-'a'+1)
			found = true
		} else {
			break
		}
	}
	if !found {
		return -1
	}
	return col - 1
}

func summarizeTabularBill(format string, rows [][]string) *ParsedSettlementBill {
	res := &ParsedSettlementBill{Format: format}
	if len(rows) == 0 {
		return res
	}
	// Locate the first header row matching any known financial column label (skipping title/note preamble rows).
	headerIdx := 0
	for i := 0; i < len(rows) && i < 10; i++ {
		if rowHasKnownBillHeader(rows[i]) {
			headerIdx = i
			break
		}
	}

	headers := make([]string, len(rows[headerIdx]))
	for i, h := range rows[headerIdx] {
		headers[i] = strings.TrimSpace(h)
	}
	res.Headers = headers

	feeCols := matchHeaderIndices(headers, []string{"平台服务费", "技术服务费", "平台技术服务费", "服务费", "service_fee", "platform_service_fee"})
	commCols := matchHeaderIndices(headers, []string{"达人佣金", "分销佣金", "带货佣金", "cps佣金", "佣金", "kol_commission", "commission"})
	goodsCols := matchHeaderIndices(headers, []string{"商品金额", "实付商品金额", "商品实付", "成交金额", "货款", "goods_amount"})
	refundCols := matchHeaderIndices(headers, []string{"退款金额", "售后退款", "退货退款", "refund_amount"})

	res.HasServiceFeeCol = len(feeCols) > 0

	for _, row := range rows[headerIdx+1:] {
		if isEmptyTabularRow(row) || isSummaryTabularRow(row) {
			continue
		}
		res.RowCount++
		res.ServiceFeeActual = res.ServiceFeeActual.Add(sumRowColsAbs(row, feeCols))
		res.CommissionActual = res.CommissionActual.Add(sumRowColsAbs(row, commCols))
		res.GoodsAmount = res.GoodsAmount.Add(sumRowCols(row, goodsCols))
		res.RefundAmount = res.RefundAmount.Add(sumRowColsAbs(row, refundCols))
	}
	res.ServiceFeeActual = res.ServiceFeeActual.Round(2)
	res.CommissionActual = res.CommissionActual.Round(2)
	res.GoodsAmount = res.GoodsAmount.Round(2)
	res.RefundAmount = res.RefundAmount.Round(2)
	return res
}

func rowHasKnownBillHeader(row []string) bool {
	keywords := []string{"服务费", "佣金", "订单号", "结算", "商品金额", "退款", "service_fee", "order"}
	for _, cell := range row {
		low := strings.ToLower(strings.TrimSpace(cell))
		for _, kw := range keywords {
			if strings.Contains(low, kw) {
				return true
			}
		}
	}
	return false
}

func matchHeaderIndices(headers, keywords []string) []int {
	var out []int
	for i, h := range headers {
		low := strings.ToLower(strings.TrimSpace(h))
		if low == "" {
			continue
		}
		for _, kw := range keywords {
			if strings.Contains(low, strings.ToLower(kw)) {
				out = append(out, i)
				break
			}
		}
	}
	return out
}

func isEmptyTabularRow(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func isSummaryTabularRow(row []string) bool {
	if len(row) == 0 {
		return false
	}
	first := strings.TrimSpace(row[0])
	return first == "合计" || first == "总计" || strings.EqualFold(first, "total")
}

func parseBillDecimal(raw string) decimal.Decimal {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "--" {
		return decimal.Zero
	}
	s = strings.NewReplacer(",", "", "¥", "", "￥", "", " ", "").Replace(s)
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero
	}
	return d
}

func sumRowCols(row []string, cols []int) decimal.Decimal {
	sum := decimal.Zero
	for _, idx := range cols {
		if idx >= 0 && idx < len(row) {
			sum = sum.Add(parseBillDecimal(row[idx]))
		}
	}
	return sum
}

func sumRowColsAbs(row []string, cols []int) decimal.Decimal {
	sum := decimal.Zero
	for _, idx := range cols {
		if idx >= 0 && idx < len(row) {
			sum = sum.Add(parseBillDecimal(row[idx]).Abs())
		}
	}
	return sum
}
