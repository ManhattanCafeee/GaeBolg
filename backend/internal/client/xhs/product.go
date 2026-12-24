package xhs

import (
	"context"
	"encoding/json"
	"strings"
)

const (
	DefaultMethodProductDetailItemList = "product.getDetailItemList"
	MethodCommonGetCategories          = "common.getCategories"
	MethodCommonGetBrand               = "common.getBrand"
	MethodCommonGetAttributeLists      = "common.getAttributeLists"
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
	ErpCode          string           `json:"erpCode"`
	ErpCodeLower     string           `json:"erpcode"`
	Barcode          string           `json:"barcode"`
	Price            json.Number      `json:"price"`
	OriginalPrice    json.Number      `json:"originalPrice"`
	Stock            FlexInt          `json:"stock"`
	Variants         []ProductVariant `json:"variants"`
	SpecImageURL     string           `json:"specImageUrl"`
	IsGift           FlexBool         `json:"isGift"`
	Buyable          FlexBool         `json:"buyable"`
	LogisticsName    string           `json:"logisticsName"`
	DeliveryMode     FlexString       `json:"deliveryMode"`
	UnionItemDetails json.RawMessage  `json:"unionItemDetails"`
}

// EffectiveSkuCode resolves the canonical SKU code across XHS naming variants.
func (s ProductSKUDetail) EffectiveSkuCode() string {
	for _, v := range []string{s.SkuCode, s.SkuCodeAlt, s.SCSkuCode, s.SkuID, s.ID} {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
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

// ListDetailItemsResp models the paginated response of product.getDetailItemList.
type ListDetailItemsResp struct {
	CurrentPage int                 `json:"currentPage"`
	PageNo      int                 `json:"pageNo"`
	PageSize    int                 `json:"pageSize"`
	Total       int                 `json:"total"`
	Items       []ProductItemDetail `json:"data"`
	ItemList    []ProductItemDetail `json:"itemList"`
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
