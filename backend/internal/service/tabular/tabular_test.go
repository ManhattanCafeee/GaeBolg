package tabular

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestParseAndWriteCSV(t *testing.T) {
	headers := []string{"ext_item_id", "product_name", "unit_cost"}
	rows := [][]string{
		{"ITEM-1", "=HYPERLINK(\"http://evil\")", "45.50"},
		{"ITEM-2", "轻松熊玩偶", "-12.00"},
	}
	out, err := WriteCSVWithBOM(headers, rows)
	if err != nil {
		t.Fatalf("WriteCSVWithBOM failed: %v", err)
	}
	if !bytes.HasPrefix(out, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("expected UTF-8 BOM prefix")
	}

	gotHeaders, gotRows, err := ParseTable(out)
	if err != nil {
		t.Fatalf("ParseTable CSV failed: %v", err)
	}
	if len(gotHeaders) != 3 || gotHeaders[0] != "ext_item_id" || len(gotRows) != 2 {
		t.Fatalf("unexpected parsed csv: headers=%v rows=%v", gotHeaders, gotRows)
	}
	if !strings.HasPrefix(gotRows[0][1], "'=") {
		t.Fatalf("expected formula cell to be neutralized with leading quote, got %q", gotRows[0][1])
	}
	if gotRows[1][2] != "-12.00" {
		t.Fatalf("expected negative number preserved, got %q", gotRows[1][2])
	}

	// GB18030 encoded CSV auto-detection
	gbkBytes, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte("商品ID,IP,进货价\nIT-9,角落生物,32.5\n"))
	if err != nil {
		t.Fatal(err)
	}
	gh, gr, err := ParseTable(gbkBytes)
	if err != nil {
		t.Fatalf("ParseTable GB18030 failed: %v", err)
	}
	if len(gh) != 3 || gh[1] != "IP" || len(gr) != 1 || gr[0][1] != "角落生物" {
		t.Fatalf("unexpected GB18030 decode: headers=%v rows=%v", gh, gr)
	}
}

func TestParseXLSX(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeFile := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	writeFile("xl/sharedStrings.xml", `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>ext_item_id</t></si>
  <si><t>ip</t></si>
  <si><t>unit_cost</t></si>
  <si><t>IT-100</t></si>
  <si><t>轻松熊</t></si>
</sst>`)
	writeFile("xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c></row>
    <row r="2"><c r="A2" t="s"><v>3</v></c><c r="B2" t="s"><v>4</v></c><c r="C2"><v>58.8</v></c></row>
  </sheetData>
</worksheet>`)
	_ = zw.Close()

	headers, rows, err := ParseTable(buf.Bytes())
	if err != nil {
		t.Fatalf("ParseTable XLSX failed: %v", err)
	}
	if len(headers) != 3 || len(rows) != 1 {
		t.Fatalf("unexpected xlsx decode: headers=%v rows=%v", headers, rows)
	}
	idx := MapHeaders(headers)
	if v, ok := Cell(rows[0], idx, "ext_item_id"); !ok || v != "IT-100" {
		t.Fatalf("unexpected ext_item_id: %q %v", v, ok)
	}
	if v, ok := Cell(rows[0], idx, "unit_cost"); !ok || v != "58.8" {
		t.Fatalf("unexpected unit_cost: %q %v", v, ok)
	}
}
