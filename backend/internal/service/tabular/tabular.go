// Package tabular provides zero-dependency CSV (UTF-8 / BOM / GB18030) and XLSX parsing
// plus Excel-safe UTF-8-BOM CSV export for admin bulk import/export workflows.
package tabular

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	MaxFileBytes = 10 << 20 // 10 MiB
	MaxRows      = 10000
)

// ParseTable decodes a CSV (UTF-8, UTF-8 BOM, or GB18030) or XLSX file into trimmed header names and data rows.
func ParseTable(data []byte) (headers []string, rows [][]string, err error) {
	if len(data) == 0 {
		return nil, nil, fmt.Errorf("empty file")
	}
	if len(data) > MaxFileBytes {
		return nil, nil, fmt.Errorf("file size %d exceeds maximum %d bytes", len(data), MaxFileBytes)
	}
	// XLSX is a ZIP archive starting with PK\x03\x04.
	if len(data) >= 4 && data[0] == 'P' && data[1] == 'K' && data[2] == 0x03 && data[3] == 0x04 {
		return parseXLSX(data)
	}
	return parseCSV(data)
}

func parseCSV(data []byte) ([]string, [][]string, error) {
	// Strip UTF-8 BOM if present; otherwise decode GB18030 when bytes are not valid UTF-8.
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		data = data[3:]
	} else if !utf8.Valid(data) {
		decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(data)
		if derr == nil && utf8.Valid(decoded) {
			data = decoded
		}
	}

	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	var all [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("parse csv row %d: %w", len(all)+1, err)
		}
		if len(all) > MaxRows {
			return nil, nil, fmt.Errorf("file exceeds maximum %d data rows", MaxRows)
		}
		all = append(all, rec)
	}
	return splitHeaderAndRows(all)
}

func parseXLSX(data []byte) ([]string, [][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, fmt.Errorf("open xlsx archive: %w", err)
	}
	files := make(map[string]*zip.File, len(zr.File))
	var firstSheet *zip.File
	for _, f := range zr.File {
		files[f.Name] = f
		if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
			if firstSheet == nil || f.Name < firstSheet.Name {
				firstSheet = f
			}
		}
	}
	if firstSheet == nil {
		return nil, nil, fmt.Errorf("xlsx archive has no worksheet xml")
	}

	var sharedStrings []string
	if sstFile, ok := files["xl/sharedStrings.xml"]; ok {
		rc, err := sstFile.Open()
		if err != nil {
			return nil, nil, fmt.Errorf("open sharedStrings.xml: %w", err)
		}
		sstBytes, rerr := io.ReadAll(io.LimitReader(rc, MaxFileBytes*2))
		_ = rc.Close()
		if rerr != nil {
			return nil, nil, fmt.Errorf("read sharedStrings.xml: %w", rerr)
		}
		var sst struct {
			Items []struct {
				T string `xml:"t"`
				R []struct {
					T string `xml:"t"`
				} `xml:"r"`
			} `xml:"si"`
		}
		if err := xml.Unmarshal(sstBytes, &sst); err == nil {
			sharedStrings = make([]string, len(sst.Items))
			for i, si := range sst.Items {
				if si.T != "" {
					sharedStrings[i] = si.T
				} else if len(si.R) > 0 {
					var sb strings.Builder
					for _, run := range si.R {
						sb.WriteString(run.T)
					}
					sharedStrings[i] = sb.String()
				}
			}
		}
	}

	rc, err := firstSheet.Open()
	if err != nil {
		return nil, nil, fmt.Errorf("open worksheet %s: %w", firstSheet.Name, err)
	}
	sheetBytes, rerr := io.ReadAll(io.LimitReader(rc, MaxFileBytes*4))
	_ = rc.Close()
	if rerr != nil {
		return nil, nil, fmt.Errorf("read worksheet: %w", rerr)
	}

	var sheet struct {
		Rows []struct {
			Cells []struct {
				Ref string `xml:"r,attr"`
				T   string `xml:"t,attr"`
				V   string `xml:"v"`
				IS  struct {
					T string `xml:"t"`
					R []struct {
						T string `xml:"t"`
					} `xml:"r"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(sheetBytes, &sheet); err != nil {
		return nil, nil, fmt.Errorf("parse worksheet xml: %w", err)
	}
	if len(sheet.Rows) > MaxRows+1 {
		return nil, nil, fmt.Errorf("xlsx exceeds maximum %d data rows", MaxRows)
	}

	all := make([][]string, 0, len(sheet.Rows))
	for _, r := range sheet.Rows {
		if len(r.Cells) == 0 {
			continue
		}
		row := make([]string, 0, len(r.Cells))
		for idx, c := range r.Cells {
			col := idx
			if parsedCol := xlsxColIndex(c.Ref); parsedCol >= 0 {
				col = parsedCol
			}
			for len(row) <= col {
				row = append(row, "")
			}
			var val string
			switch c.T {
			case "s":
				if si, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && si >= 0 && si < len(sharedStrings) {
					val = sharedStrings[si]
				}
			case "inlineStr":
				if c.IS.T != "" {
					val = c.IS.T
				} else if len(c.IS.R) > 0 {
					var sb strings.Builder
					for _, run := range c.IS.R {
						sb.WriteString(run.T)
					}
					val = sb.String()
				}
			default:
				val = c.V
			}
			row[col] = val
		}
		all = append(all, row)
	}
	return splitHeaderAndRows(all)
}

func xlsxColIndex(ref string) int {
	if ref == "" {
		return -1
	}
	col := 0
	seen := false
	for i := 0; i < len(ref); i++ {
		ch := ref[i]
		if ch >= 'A' && ch <= 'Z' {
			col = col*26 + int(ch-'A'+1)
			seen = true
		} else if ch >= 'a' && ch <= 'z' {
			col = col*26 + int(ch-'a'+1)
			seen = true
		} else {
			break
		}
	}
	if !seen {
		return -1
	}
	return col - 1
}

func splitHeaderAndRows(all [][]string) ([]string, [][]string, error) {
	headerIdx := -1
	for i, row := range all {
		if !isBlankRow(row) {
			headerIdx = i
			break
		}
	}
	if headerIdx < 0 {
		return nil, nil, fmt.Errorf("file contains no header row")
	}
	headers := make([]string, len(all[headerIdx]))
	for i, h := range all[headerIdx] {
		headers[i] = strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF"))
	}
	rows := make([][]string, 0, len(all)-headerIdx-1)
	for _, r := range all[headerIdx+1:] {
		if isBlankRow(r) {
			continue
		}
		cleaned := make([]string, len(headers))
		for i := 0; i < len(headers) && i < len(r); i++ {
			cleaned[i] = strings.TrimSpace(r[i])
		}
		rows = append(rows, cleaned)
	}
	return headers, rows, nil
}

func isBlankRow(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

// WriteCSVWithBOM encodes headers and rows as UTF-8 CSV with a leading BOM for Chinese Excel compatibility,
// neutralizing spreadsheet formula-injection prefixes on untrusted string cells.
func WriteCSVWithBOM(headers []string, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	if err := w.Write(headers); err != nil {
		return nil, err
	}
	for _, row := range rows {
		safe := make([]string, len(row))
		for i, cell := range row {
			safe[i] = sanitizeCSVCell(cell)
		}
		if err := w.Write(safe); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sanitizeCSVCell(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '@', '\t', '\r':
		return "'" + s
	case '-':
		// Allow plain negative numbers like "-12.50" while neutralizing formulas like "-CMD|..."
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return "'" + s
		}
	}
	return s
}

// MapHeaders builds a normalized (lowercase, trimmed) column name -> index map.
func MapHeaders(headers []string) map[string]int {
	out := make(map[string]int, len(headers))
	for i, h := range headers {
		k := strings.ToLower(strings.TrimSpace(h))
		if k != "" {
			if _, exists := out[k]; !exists {
				out[k] = i
			}
		}
	}
	return out
}

// Cell returns the trimmed value of the first matching header alias in row.
func Cell(row []string, idx map[string]int, aliases ...string) (string, bool) {
	for _, a := range aliases {
		if col, ok := idx[strings.ToLower(a)]; ok && col >= 0 && col < len(row) {
			return strings.TrimSpace(row[col]), true
		}
	}
	return "", false
}
