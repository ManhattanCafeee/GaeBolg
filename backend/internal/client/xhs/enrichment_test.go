package xhs

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestPhaseAExtendedOrderAndAfterSaleDecoding(t *testing.T) {
	orderJSON := `{
		"orderId": "ORD-100",
		"originalOrderId": "ORIG-99",
		"orderType": 1,
		"orderStatus": 4,
		"createdTime": 1733011200000,
		"paidTime": 1733011260000,
		"updateTime": 1733014800000,
		"promiseLastDeliveryTime": 1733184000000,
		"presaleDeliveryStartTime": 1733270400000,
		"presaleDeliveryEndTime": 1733443200000,
		"totalPayAmount": 25000,
		"totalShippingFree": 1000,
		"totalDepositAmount": 5000,
		"totalMerchantDiscount": 2000,
		"totalRedDiscount": 1500,
		"merchantActualReceiveAmount": 26500,
		"totalChangePriceAmount": -500,
		"paymentType": "2",
		"planInfoName": "国内标准物流",
		"logistics": "red_express",
		"expressTrackingNo": "SF123456",
		"expressCompanyCode": "sf",
		"receiverCountryName": "中国",
		"receiverProvinceName": "上海市",
		"receiverCityName": "上海市",
		"receiverDistrictName": "徐汇区",
		"customerRemark": "请加固包装",
		"sellerRemark": "VIP",
		"sellerRemarkFlag": 3,
		"openAddressId": "addr-opaque-1",
		"unpack": true,
		"skuList": [{
			"skuId": "SKU-1",
			"itemId": "ITEM-1",
			"itemName": "限定手办",
			"skuSpec": "初版/豪华",
			"skuImage": "https://img.example.com/1.png",
			"erpcode": "ERP-01",
			"barcode": "690001",
			"skuTag": "1",
			"deliveryMode": "presale",
			"isChannel": "true",
			"skuQuantity": 2,
			"totalPaidAmount": 24000,
			"skuDetailList": [{
				"itemId": "ITEM-1",
				"skuId": "SKU-1",
				"skuCode": "SC-1",
				"quantity": 2,
				"pricePerSku": 14000,
				"rawPricePerSku": 15000,
				"paidAmountPerSku": 12000,
				"merchantDiscountPerSku": 1000,
				"redDiscountPerSku": 750,
				"taxPerSku": 200,
				"depositAmountPerSku": 2500
			}]
		}]
	}`
	var ord GetOrderDetailResp
	if err := json.Unmarshal([]byte(orderJSON), &ord); err != nil {
		t.Fatalf("unmarshal order: %v", err)
	}
	if ord.OriginalOrderID != "ORIG-99" || ord.TotalDepositAmount != 5000 || ord.MerchantActualReceiveAmount != 26500 {
		t.Fatalf("unexpected header fields: %+v", ord)
	}
	if ord.ReceiverProvinceName != "上海市" || ord.ExpressTrackingNo != "SF123456" || int(ord.PaymentType) != 2 {
		t.Fatalf("unexpected logistics/region/payment: %+v", ord)
	}
	if len(ord.SkuList) != 1 || ord.SkuList[0].SkuSpec != "初版/豪华" || int(ord.SkuList[0].SkuTag) != 1 || string(ord.SkuList[0].DeliveryMode) != "presale" {
		t.Fatalf("unexpected live skuList fields: %+v", ord.SkuList)
	}

	asJSON := `{
		"returnsId": "RET-1",
		"orderId": "ORD-100",
		"returnType": 2,
		"reasonId": 101,
		"reason": "物流破损",
		"refundFee": 120.50,
		"returnExpressRefundable": true,
		"returnExpressRefunded": "true",
		"receiveAbnormalType": "4",
		"returnExpressNo": "YT999",
		"returnExpressCompany": "圆通",
		"returnExpressCompanyCode": "yto",
		"shipNeeded": "1",
		"fillExpressTime": 1733100000000,
		"expressSignTime": 1733150000000,
		"proofPhotos": ["https://img.example.com/p1.jpg"],
		"desc": "盒子压坏",
		"note": "同意退换",
		"skus": [{
			"itemId": "ITEM-1",
			"itemName": "限定手办",
			"price": 120.50,
			"boughtCount": 2,
			"appliedCount": 1,
			"refundedCount": 1,
			"returnPrice": 120.50,
			"exchangeItemId": "ITEM-2",
			"exchangeItemName": "限定手办-替换",
			"exchangeSkucode": "SC-2",
			"exchangeBarcode": "690002"
		}]
	}`
	var as AfterSaleDetailResp
	if err := json.Unmarshal([]byte(asJSON), &as); err != nil {
		t.Fatalf("unmarshal after_sale: %v", err)
	}
	if int(as.ReceiveAbnormalType) != 4 || !bool(as.ShipNeeded) || as.ReturnExpressNo != "YT999" || len(as.ProofPhotos) != 1 {
		t.Fatalf("unexpected after_sale fields: %+v", as)
	}
	if len(as.Skus) != 1 || as.Skus[0].ExchangeItemID != "ITEM-2" || as.Skus[0].BoughtCount != 2 {
		t.Fatalf("unexpected after_sale sku fields: %+v", as.Skus)
	}
}

func TestPhaseCProductSettlementAndCpsClients(t *testing.T) {
	var billURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bill.csv" {
			// GBK encoded CSV bill with a summary row that must be skipped.
			csvUTF8 := "订单号,商品金额,退款金额,平台技术服务费,达人佣金\n" +
				"O1,100.00,0.00,-6.00,-5.00\n" +
				"O2,200.00,50.00,-9.00,-7.50\n" +
				"合计,300.00,50.00,-15.00,-12.50\n"
			gbkBytes, _ := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(csvUTF8))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(gbkBytes)
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		method, _ := req["method"].(string)
		switch method {
		case DefaultMethodProductDetailItemList:
			_, _ = w.Write([]byte(`{"error_code":0,"success":true,"data":{"total":1,"data":[{"itemId":"IT-1","name":"手办A","brandId":"B1","brandName":"GoodSmile","categoryId":"C1","deliveryMode":"presale","skuList":[{"skuId":"S1","skucode":"SC1","erpCode":"E1","barcode":"6901","originalPrice":19900,"isGift":false,"variants":[{"name":"款式","value":"限定"}]}]}]}}`))
		case MethodCommonGetCategories:
			_, _ = w.Write([]byte(`{"error_code":0,"success":true,"data":{"categoryV3s":[{"id":"C1","name":"潮玩手办","isLeaf":true}]}}`))
		case DefaultMethodMonthlySettlementURL:
			_, _ = w.Write([]byte(`{"error_code":0,"success":true,"data":{"downloadUrl":"` + billURL + `"}}`))
		case DefaultMethodCpsUserSettleDetail:
			_, _ = w.Write([]byte(`{"error_code":0,"success":true,"data":{"cpsUserSettleDetails":[{"orderId":"O1","kolUserId":"KOL-1","kolUserName":"潮玩达人","dealTotalAmount":10000,"carryingTotalAmount":10000,"sellerRate":10,"kolUserRate":8,"kolUserCommissionAmount":800,"settleStatus":2,"settleTime":1733184000000}]}}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	billURL = srv.URL + "/bill.csv"

	client := NewClient(Config{
		Gateway:              srv.URL,
		AppID:                "app1",
		AppSecret:            "sec1",
		AllowInsecureBillURL: true,
		HTTPClient:           srv.Client(),
	})

	ctx := context.Background()
	itemsResp, _, err := client.ListDetailItems(ctx, "tok", ListDetailItemsReq{PageNo: 1, PageSize: 20})
	if err != nil || len(itemsResp.EffectiveItems()) != 1 {
		t.Fatalf("ListDetailItems failed: %v %+v", err, itemsResp)
	}
	if itemsResp.EffectiveItems()[0].EffectiveSkus()[0].SpecSummary() != "款式:限定" {
		t.Fatalf("unexpected spec summary: %q", itemsResp.EffectiveItems()[0].EffectiveSkus()[0].SpecSummary())
	}

	cats, _, err := client.GetCategories(ctx, "tok", "")
	if err != nil || len(cats.EffectiveCategories()) != 1 || cats.EffectiveCategories()[0].Name != "潮玩手办" {
		t.Fatalf("GetCategories failed: %v %+v", err, cats)
	}

	urlResp, _, err := client.GetMonthlySettlementURL(ctx, "tok", "2026-11")
	if err != nil || urlResp.EffectiveURL() != billURL {
		t.Fatalf("GetMonthlySettlementURL failed: %v %+v", err, urlResp)
	}
	bill, err := client.DownloadAndParseSettlementBill(ctx, billURL)
	if err != nil {
		t.Fatalf("DownloadAndParseSettlementBill failed: %v", err)
	}
	if bill.RowCount != 2 || bill.ServiceFeeActual.StringFixed(2) != "15.00" || bill.CommissionActual.StringFixed(2) != "12.50" {
		t.Fatalf("unexpected parsed GBK CSV bill: %+v", bill)
	}

	cpsResp, _, err := client.GetCpsUserSettleDetail(ctx, "tok", "O1")
	if err != nil || len(cpsResp.CpsUserSettleDetails) != 1 || cpsResp.CpsUserSettleDetails[0].KolUserName != "潮玩达人" {
		t.Fatalf("GetCpsUserSettleDetail failed: %v %+v", err, cpsResp)
	}
}

func TestParseSettlementBillXLSXAndZip(t *testing.T) {
	// Build a minimal valid XLSX archive in-memory using stdlib archive/zip.
	var xlsxBuf bytes.Buffer
	zw := zip.NewWriter(&xlsxBuf)
	writeEntry := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	writeEntry("xl/sharedStrings.xml", `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>订单号</t></si>
  <si><t>平台服务费</t></si>
  <si><t>商品实付</t></si>
  <si><t>ORD-X1</t></si>
  <si><t>合计</t></si>
</sst>`)
	writeEntry("xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c></row>
    <row r="2"><c r="A2" t="s"><v>3</v></c><c r="B2"><v>-18.45</v></c><c r="C2"><v>307.50</v></c></row>
    <row r="3"><c r="A3" t="s"><v>4</v></c><c r="B3"><v>-18.45</v></c><c r="C3"><v>307.50</v></c></row>
  </sheetData>
</worksheet>`)
	_ = zw.Close()

	parsed, err := ParseSettlementBillBytes(xlsxBuf.Bytes())
	if err != nil {
		t.Fatalf("parse xlsx: %v", err)
	}
	if parsed.Format != "xlsx" || parsed.RowCount != 1 || parsed.ServiceFeeActual.StringFixed(2) != "18.45" || parsed.GoodsAmount.StringFixed(2) != "307.50" {
		t.Fatalf("unexpected xlsx parse result: %+v", parsed)
	}

	// Wrap the same XLSX inside a .zip archive.
	var outerZip bytes.Buffer
	ozw := zip.NewWriter(&outerZip)
	fw, _ := ozw.Create("2026-11-settlement.xlsx")
	_, _ = fw.Write(xlsxBuf.Bytes())
	_ = ozw.Close()

	zipParsed, err := ParseSettlementBillBytes(outerZip.Bytes())
	if err != nil {
		t.Fatalf("parse zip_xlsx: %v", err)
	}
	if zipParsed.Format != "zip_xlsx" || zipParsed.ServiceFeeActual.StringFixed(2) != "18.45" {
		t.Fatalf("unexpected zip_xlsx parse result: %+v", zipParsed)
	}
}

func TestProduct30DetailSkuListDecoding(t *testing.T) {
	payload := `{
		"pageNO": 1,
		"pageSize": 2,
		"total": 1615,
		"data": [
			{
				"item": {
					"id": "ITEM-30",
					"name": "【现货】轻松熊挂件",
					"categoryId": "CAT-1",
					"deliveryMode": 0,
					"attributes": [
						{"propertyId": "p1", "name": "IP名", "value": "轻松熊"},
						{"propertyId": "p2", "name": "玩具类型", "value": "毛绒玩具"}
					],
					"images": ["https://img.example.com/item.jpg"]
				},
				"sku": {
					"id": "SKU-A",
					"itemId": "ITEM-30",
					"scSkucode": "XHS-AAA",
					"barcode": "4974413799775",
					"price": 10000,
					"stock": 3,
					"specImage": "https://img.example.com/skuA.jpg",
					"variants": [{"id": "v1", "name": "颜色分类", "value": "樱花熊哥"}],
					"buyable": true,
					"isGift": false
				}
			},
			{
				"item": {
					"id": "ITEM-30",
					"name": "【现货】轻松熊挂件",
					"categoryId": "CAT-1",
					"deliveryMode": 0,
					"attributes": [
						{"propertyId": "p1", "name": "IP名", "value": "轻松熊"},
						{"propertyId": "p2", "name": "玩具类型", "value": "毛绒玩具"}
					]
				},
				"sku": {
					"id": "SKU-B",
					"itemId": "ITEM-30",
					"scSkucode": "XHS-BBB",
					"price": 12000,
					"stock": 5,
					"buyable": true
				}
			}
		]
	}`
	var resp ListDetailItemsResp
	if err := json.Unmarshal([]byte(payload), &resp); err != nil {
		t.Fatalf("unmarshal product 3.0 response: %v", err)
	}
	if resp.PageNo != 1 || resp.Total != 1615 || resp.RawCount() != 2 {
		t.Fatalf("unexpected pagination/raw count: page=%d total=%d raw=%d", resp.PageNo, resp.Total, resp.RawCount())
	}
	items := resp.EffectiveItems()
	if len(items) != 1 || len(items[0].EffectiveSkus()) != 2 {
		t.Fatalf("expected 1 grouped item with 2 SKUs, got %d items", len(items))
	}
	if items[0].ExtractAttribute("IP名") != "轻松熊" || items[0].ExtractAttribute("玩具类型") != "毛绒玩具" {
		t.Fatalf("unexpected extracted attributes: ip=%q cat=%q", items[0].ExtractAttribute("IP名"), items[0].ExtractAttribute("玩具类型"))
	}
	sku0 := items[0].EffectiveSkus()[0]
	if sku0.EffectiveSkuCode() != "XHS-AAA" || sku0.EffectiveSpecImage() != "https://img.example.com/skuA.jpg" || int(sku0.Stock) != 3 {
		t.Fatalf("unexpected sku0 fields: %+v", sku0)
	}
}
