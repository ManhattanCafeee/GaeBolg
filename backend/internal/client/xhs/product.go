package xhs

import (
	"context"
	"encoding/json"
	"strings"
)

const (
	DefaultMethodProductDetailItemList = "product.getDetailSkuList"
	MethodCommonGetCategories          = "common.getCategories"
	MethodCommonGetBrand               = "common.getBrand"
	MethodCommonGetAttributeLists      = "common.getAttributeLists"
	MethodInventoryGetSkuStock         = "inventory.getSkuStock"
)

// ListDetailItemsReq defines query parameters for product.getDetailItemList.
type ListDetailItemsReq struct {
	PageNo      int
	PageSize    int
	Buyable     *bool
	Status      int
	StartTimeMs int64
	EndTimeMs   int64
}

// ProductVariant represents one variant attribute (e.g. color/size/edition) on a SKU.
type ProductVariant struct {
	ID    FlexString `json:"id"`
	Name  string     `json:"name"`
	Value string     `json:"value"`
}

// ProductAttribute represents an item-level attribute pair.
type ProductAttribute struct {
	PropertyID FlexString `json:"propertyId"`
	Name       string     `json:"name"`
	Value      string     `json:"value"`
}

// ProductSKUDetail models a SKU entry inside product.getDetailItemList.
type ProductSKUDetail struct {
	ID               string           `json:"id"`
	SkuID            string           `json:"skuId"`
	ItemID           string           `json:"itemId"`
	Name             string           `json:"name"`
	SkuCode          string           `json:"skucode"`
	SkuCodeAlt       string           `json:"skuCode"`
	SCSkuCode        string           `json:"scSkuCode"`
	SCSkuCodeLower   string           `json:"scSkucode"`
	ErpCode          string           `json:"erpCode"`
	ErpCodeLower     string           `json:"erpcode"`
	Barcode          string           `json:"barcode"`
	Price            json.Number      `json:"price"`
	OriginalPrice    json.Number      `json:"originalPrice"`
	Stock            FlexInt          `json:"stock"`
	Variants         []ProductVariant `json:"variants"`
	SpecImageURL     string           `json:"specImageUrl"`
	SpecImage        string           `json:"specImage"`
	IsGift           FlexBool         `json:"isGift"`
	Buyable          FlexBool         `json:"buyable"`
	LogisticsName    string           `json:"logisticsName"`
	DeliveryMode     FlexString       `json:"deliveryMode"`
	UnionItemDetails json.RawMessage  `json:"unionItemDetails"`
}

// EffectiveSkuCode resolves the canonical SKU code across XHS naming variants.
func (s ProductSKUDetail) EffectiveSkuCode() string {
	for _, v := range []string{s.SCSkuCodeLower, s.SCSkuCode, s.SkuCode, s.SkuCodeAlt, s.SkuID, s.ID} {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

// EffectiveSpecImage returns specImageUrl or specImage.
func (s ProductSKUDetail) EffectiveSpecImage() string {
	if t := strings.TrimSpace(s.SpecImageURL); t != "" {
		return t
	}
	return strings.TrimSpace(s.SpecImage)
}

// EffectiveErpCode resolves ERP code across erpCode/erpcode casing variants.
func (s ProductSKUDetail) EffectiveErpCode() string {
	if t := strings.TrimSpace(s.ErpCode); t != "" {
		return t
	}
	return strings.TrimSpace(s.ErpCodeLower)
}

// SpecSummary joins SKU variant names/values into a concise spec string.
func (s ProductSKUDetail) SpecSummary() string {
	if len(s.Variants) == 0 {
		return ""
	}
	parts := make([]string, 0, len(s.Variants))
	for _, v := range s.Variants {
		val := strings.TrimSpace(v.Value)
		if val == "" {
			continue
		}
		if name := strings.TrimSpace(v.Name); name != "" {
			parts = append(parts, name+":"+val)
		} else {
			parts = append(parts, val)
		}
	}
	return strings.Join(parts, " / ")
}

// ProductItemDetail models one SPU/item with nested SKUs from product.getDetailItemList.
type ProductItemDetail struct {
	ID               string             `json:"id"`
	ItemID           string             `json:"itemId"`
	Name             string             `json:"name"`
	BrandID          FlexString         `json:"brandId"`
	BrandName        string             `json:"brandName"`
	CategoryID       FlexString         `json:"categoryId"`
	ArticleNo        string             `json:"articleNo"`
	DeliveryMode     FlexString         `json:"deliveryMode"`
	MainImageURL     string             `json:"mainImageUrl"`
	Images           []string           `json:"images"`
	Attributes       []ProductAttribute `json:"attributes"`
	SkuList          []ProductSKUDetail `json:"skuList"`
	Skus             []ProductSKUDetail `json:"skus"`
	UnionItemDetails json.RawMessage    `json:"unionItemDetails"`
}

// EffectiveItemID resolves itemId or id.
func (p ProductItemDetail) EffectiveItemID() string {
	if t := strings.TrimSpace(p.ItemID); t != "" {
		return t
	}
	return strings.TrimSpace(p.ID)
}

// EffectiveSkus returns SkuList or Skus depending on upstream field name.
func (p ProductItemDetail) EffectiveSkus() []ProductSKUDetail {
	if len(p.SkuList) > 0 {
		return p.SkuList
	}
	return p.Skus
}

// EffectiveImageURL returns the primary item image URL.
func (p ProductItemDetail) EffectiveImageURL() string {
	if t := strings.TrimSpace(p.MainImageURL); t != "" {
		return t
	}
	if len(p.Images) > 0 {
		return strings.TrimSpace(p.Images[0])
	}
	return ""
}

// ExtractAttribute returns the first non-empty attribute value whose name matches any candidate (case-insensitive).
func (p ProductItemDetail) ExtractAttribute(names ...string) string {
	for _, target := range names {
		t := strings.ToLower(strings.TrimSpace(target))
		for _, attr := range p.Attributes {
			if strings.ToLower(strings.TrimSpace(attr.Name)) == t {
				if val := strings.TrimSpace(attr.Value); val != "" {
					return val
				}
			}
		}
	}
	return ""
}

// ListDetailItemsResp models the paginated response of product.getDetailSkuList (3.0) or legacy product.getDetailItemList.
type ListDetailItemsResp struct {
	CurrentPage   int                 `json:"currentPage"`
	PageNo        int                 `json:"pageNo"`
	PageSize      int                 `json:"pageSize"`
	Total         int                 `json:"total"`
	Items         []ProductItemDetail `json:"data"`
	ItemList      []ProductItemDetail `json:"itemList"`
	RawEntryCount int                 `json:"-"`
}

// UnmarshalJSON accepts both XHS Product 3.0 ({data: [{item, sku}], pageNO}) and legacy ({data/itemList: [item]}).
func (r *ListDetailItemsResp) UnmarshalJSON(data []byte) error {
	type rawResp struct {
		CurrentPage int                 `json:"currentPage"`
		PageNo      int                 `json:"pageNo"`
		PageNO      int                 `json:"pageNO"`
		PageSize    int                 `json:"pageSize"`
		Total       int                 `json:"total"`
		Data        []json.RawMessage   `json:"data"`
		ItemList    []ProductItemDetail `json:"itemList"`
	}
	var raw rawResp
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	r.CurrentPage = raw.CurrentPage
	r.PageNo = raw.PageNo
	if r.PageNo == 0 {
		r.PageNo = raw.PageNO
	}
	r.PageSize = raw.PageSize
	r.Total = raw.Total
	r.ItemList = raw.ItemList
	r.Items = nil
	r.RawEntryCount = len(raw.Data)
	if r.RawEntryCount == 0 {
		r.RawEntryCount = len(raw.ItemList)
	}
	if len(raw.Data) == 0 {
		return nil
	}

	// Detect Product 3.0 pair entries ({item: {...}, sku: {...}}) vs flat item entries.
	type skuPair struct {
		Item *ProductItemDetail `json:"item"`
		Sku  *ProductSKUDetail  `json:"sku"`
	}
	var grouped []ProductItemDetail
	idxByItemID := make(map[string]int)
	usedPairs := false
	for _, elem := range raw.Data {
		var pair skuPair
		if err := json.Unmarshal(elem, &pair); err == nil && (pair.Item != nil || pair.Sku != nil) {
			usedPairs = true
			var item ProductItemDetail
			if pair.Item != nil {
				item = *pair.Item
			}
			itemID := item.EffectiveItemID()
			if itemID == "" && pair.Sku != nil {
				itemID = strings.TrimSpace(pair.Sku.ItemID)
				item.ItemID = itemID
			}
			idx, exists := idxByItemID[itemID]
			if !exists {
				idx = len(grouped)
				if itemID != "" {
					idxByItemID[itemID] = idx
				}
				grouped = append(grouped, item)
			}
			if pair.Sku != nil {
				grouped[idx].SkuList = append(grouped[idx].SkuList, *pair.Sku)
			}
			continue
		}
		var flat ProductItemDetail
		if err := json.Unmarshal(elem, &flat); err == nil {
			grouped = append(grouped, flat)
		}
	}
	if usedPairs || len(grouped) > 0 {
		r.Items = grouped
	}
	return nil
}

// RawCount returns the raw page entry count returned by upstream (before 3.0 item grouping).
func (r *ListDetailItemsResp) RawCount() int {
	if r == nil {
		return 0
	}
	if r.RawEntryCount > 0 {
		return r.RawEntryCount
	}
	return len(r.EffectiveItems())
}

// EffectiveItems returns Items or ItemList depending on upstream wrapper field.
func (r *ListDetailItemsResp) EffectiveItems() []ProductItemDetail {
	if r == nil {
		return nil
	}
	if len(r.Items) > 0 {
		return r.Items
	}
	return r.ItemList
}

// CategoryInfo represents one XHS taxonomy node from common.getCategories.
type CategoryInfo struct {
	ID           FlexString `json:"id"`
	Name         string     `json:"name"`
	EnName       string     `json:"enName"`
	ParentID     FlexString `json:"parentId"`
	IsLeaf       FlexBool   `json:"isLeaf"`
	CategoryType FlexInt    `json:"categoryType"`
}

// GetCategoriesResp wraps the taxonomy list returned by common.getCategories.
type GetCategoriesResp struct {
	CategoryV3s []CategoryInfo `json:"categoryV3s"`
	Categories  []CategoryInfo `json:"categories"`
}

// EffectiveCategories returns whichever list key upstream returned.
func (r *GetCategoriesResp) EffectiveCategories() []CategoryInfo {
	if r == nil {
		return nil
	}
	if len(r.CategoryV3s) > 0 {
		return r.CategoryV3s
	}
	return r.Categories
}

// BrandInfo represents one XHS brand from common.getBrand.
type BrandInfo struct {
	ID     FlexString `json:"id"`
	Name   string     `json:"name"`
	EnName string     `json:"enName"`
}

// GetBrandResp wraps the brand list returned by common.getBrand.
type GetBrandResp struct {
	Brands []BrandInfo `json:"brands"`
	Total  int         `json:"total"`
}

// AttributeDef represents one category attribute definition from common.getAttributeLists.
type AttributeDef struct {
	ID         FlexString `json:"id"`
	Name       string     `json:"name"`
	IsRequired FlexBool   `json:"isRequired"`
}

// GetAttributesResp wraps the attribute list returned by common.getAttributeLists.
type GetAttributesResp struct {
	Attributes []AttributeDef `json:"attributeV3s"`
}

func (c *Client) productListMethod() string {
	if m := strings.TrimSpace(c.cfg.ProductListMethod); m != "" {
		return m
	}
	return DefaultMethodProductDetailItemList
}

// ListDetailItems calls product.getDetailItemList (or configured override) to fetch SPU & SKU metadata.
func (c *Client) ListDetailItems(ctx context.Context, accessToken string, req ListDetailItemsReq) (*ListDetailItemsResp, json.RawMessage, error) {
	pageNo := req.PageNo
	if pageNo <= 0 {
		pageNo = 1
	}
	pageSize := req.PageSize
	if pageSize <= 0 || pageSize > 50 {
		pageSize = 50
	}
	params := map[string]any{
		"pageNo":   pageNo,
		"pageSize": pageSize,
	}
	if req.Buyable != nil {
		params["buyable"] = *req.Buyable
	}
	if req.Status > 0 {
		params["status"] = req.Status
	}
	if req.StartTimeMs > 0 {
		params["createTimeFrom"] = req.StartTimeMs
	}
	if req.EndTimeMs > 0 {
		params["createTimeTo"] = req.EndTimeMs
	}
	var out ListDetailItemsResp
	raw, err := c.Call(ctx, c.productListMethod(), accessToken, params, &out)
	if err != nil {
		return nil, raw, err
	}
	return &out, raw, nil
}

// SkuStockResp models the response of inventory.getSkuStock (Inventory 3.0).
type SkuStockResp struct {
	SkuID             string  `json:"skuId"`
	Stock             FlexInt `json:"stock"`
	Available         FlexInt `json:"available"`
	Standalone        FlexInt `json:"standalone"`
	Occupied          FlexInt `json:"occupied"`
	Reserved          FlexInt `json:"reserved"`
	Total             FlexInt `json:"total"`
	StockWithActivity FlexInt `json:"stockWithActivity"`
}

// EffectiveStock returns the primary on-hand/available stock quantity from inventory.getSkuStock.
func (s SkuStockResp) EffectiveStock() int {
	if s.Available > 0 {
		return int(s.Available)
	}
	if s.Stock > 0 {
		return int(s.Stock)
	}
	if s.Standalone > 0 {
		return int(s.Standalone)
	}
	return int(s.Total)
}

// GetSkuStock calls inventory.getSkuStock (Product/Inventory 3.0) to fetch live stock for a single skuId.
func (c *Client) GetSkuStock(ctx context.Context, accessToken, skuID string) (*SkuStockResp, json.RawMessage, error) {
	params := map[string]any{
		"skuId": strings.TrimSpace(skuID),
	}
	var out SkuStockResp
	raw, err := c.Call(ctx, MethodInventoryGetSkuStock, accessToken, params, &out)
	if err != nil {
		return nil, raw, err
	}
	return &out, raw, nil
}

// GetCategories calls common.getCategories to retrieve child categories for parentCategoryID (empty = root).
func (c *Client) GetCategories(ctx context.Context, accessToken, parentCategoryID string) (*GetCategoriesResp, json.RawMessage, error) {
	params := map[string]any{}
	if id := strings.TrimSpace(parentCategoryID); id != "" {
		params["categoryId"] = id
	}
	var out GetCategoriesResp
	raw, err := c.Call(ctx, MethodCommonGetCategories, accessToken, params, &out)
	if err != nil {
		return nil, raw, err
	}
	return &out, raw, nil
}

// GetBrands calls common.getBrand to query brand metadata for a category or keyword.
func (c *Client) GetBrands(ctx context.Context, accessToken, categoryID, keyword string, pageNo, pageSize int) (*GetBrandResp, json.RawMessage, error) {
	if pageNo <= 0 {
		pageNo = 1
	}
	if pageSize <= 0 || pageSize > 50 {
		pageSize = 50
	}
	params := map[string]any{
		"pageNo":   pageNo,
		"pageSize": pageSize,
	}
	if id := strings.TrimSpace(categoryID); id != "" {
		params["categoryId"] = id
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		params["keyword"] = kw
	}
	var out GetBrandResp
	raw, err := c.Call(ctx, MethodCommonGetBrand, accessToken, params, &out)
	if err != nil {
		return nil, raw, err
	}
	return &out, raw, nil
}

// GetAttributesByCategory calls common.getAttributeLists for a leaf category ID.
func (c *Client) GetAttributesByCategory(ctx context.Context, accessToken, categoryID string) (*GetAttributesResp, json.RawMessage, error) {
	params := map[string]any{
		"categoryId": strings.TrimSpace(categoryID),
	}
	var out GetAttributesResp
	raw, err := c.Call(ctx, MethodCommonGetAttributeLists, accessToken, params, &out)
	if err != nil {
		return nil, raw, err
	}
	return &out, raw, nil
}
