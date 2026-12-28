# 企业私有网站内部 REST API 接入契约（M5 / Phase 2）

> 本文档定义 `backend/internal/client/private_site/` 默认适配的企业私有网站内部 HTTP 接口契约。所有路径、鉴权请求头与金额单位均可通过 `conf.toml` 的 `[private_site]` 配置节调整，便于后续与真实业务系统快速对接。

---

## 1. 鉴权方式

支持两种静态凭证模式（由 `conf.toml` 控制）：

- **Bearer Token（默认）**：
  - `auth_header = "Authorization"`，`auth_scheme = "Bearer"`
  - 请求头：`Authorization: Bearer <api_token>`
- **自定义静态 API Key**：
  - `auth_header = "X-API-Key"`，`auth_scheme = ""`
  - 请求头：`X-API-Key: <api_token>`

---

## 2. 响应包装格式（双兼容）

客户端同时兼容以下两种 JSON 响应结构：

1. **标准包装**（`code == 0` 且 `success != false` 视为成功）：
   ```json
   {
     "code": 0,
     "success": true,
     "message": "ok",
     "data": { ... }
   }
   ```
2. **扁平直出**（无 `code`/`success`/`data` 外层时直接反序列化顶层对象）：
   ```json
   {
     "items": [ ... ],
     "total": 120,
     "has_more": true
   }
   ```

---

## 3. 订单列表与可选详情接口

### 3.1 订单列表（默认 `GET /internal/v1/orders`）

**Query 参数**：
| 参数 | 类型 | 说明 |
|---|---|---|
| `time_type` | `created \| updated` | 回溯传 `created`，常规增量传 `updated` |
| `start_time` | RFC3339 | 区间起始时间（含） |
| `end_time` | RFC3339 | 区间截止时间（含） |
| `page` | int | 页码，从 1 开始 |
| `page_size` | int | 每页条数，默认 100 |
| `seller_id` | string | 可选租户/店铺标识（配置 `private_site.seller_id`） |

**单笔订单字段（`data.items[]`）**：
```json
{
  "order_id": "PS202612010001",
  "original_order_id": "",
  "seller_id": "default",
  "module": "一番赏",
  "order_status": 2,
  "after_sale_status": 0,
  "order_time": "2026-12-01T10:00:00+08:00",
  "pay_time": "2026-12-01T10:01:00+08:00",
  "delivery_time": null,
  "confirm_time": null,
  "cancel_time": null,
  "updated_at": "2026-12-01T10:01:00+08:00",
  "goods_amount": "59.00",
  "shipping_fee": "0.00",
  "total_pay_amount": "59.00",
  "is_paid": true,
  "is_confirmed": false,
  "package_count": 1,
  "buyer_id": "user_10086",
  "buyer_key": "",
  "is_repurchase": null,
  "draw_kind": "official",
  "draw_batch_id": "POOL-202612-01",
  "batch_completed_at": "2026-12-05T18:30:00+08:00",
  "items": [
    {
      "item_id": "ITEM-101",
      "sku_code": "SKU-A",
      "erp_code": "ERP-101A",
      "product_name": "限定一番赏",
      "ip": "原神",
      "category": "一番赏",
      "quantity": 1,
      "unit_price": "59.00",
      "paid_amount": "59.00",
      "unit_cost": "22.50",
      "is_presale": false,
      "is_gift": false
    }
  ]
}
```

**关键口径说明**：
- **`module`**：抽赏复购订单占比（`drawRepurchaseRate`）统计抽赏模块：`一番赏`、`盲盒机`、`吃谷机`（及对应 `小程序*` 前缀变体，含 `小程序官方抽赏`、`小程序自制抽赏`）；其他模块（默认 `小程序商城`）正常计入营收与售后指标。
- **V9.6 可选抽赏/预售字段**（全部向后兼容，可省略）：
  - `draw_kind`：`official`（官方赏，毛利按整套完售日 `batch_completed_at` 归期）或 `self_made`（自制赏，毛利按支付日实时归期）；省略时根据 `module` 名称自动推导（默认自制赏）。
  - `draw_batch_id`：官方赏整套池/批次号。
  - `batch_completed_at`：官方赏整套抽完时间；为空时 DWS 写入哨兵 `profit_date = "9999-12-31"`，计入「待核算净营业额」而不计入本期毛利。
  - `items[].is_presale`：行级预售标识（用于识别预售/现货混合单，预售行不计毛利；亦可由 `sku_dim_mappings.is_presale` 覆盖）。
  - `items[].is_gift`：行级赠品标识。
- **`buyer_id` / `buyer_key`**：若上游传原始 `buyer_id`，本服务入库前自动以 `SHA-256("buyer:private_site:" + buyer_id)` 脱敏存入 `fact_orders.buyer_key`；如上游已提供脱敏 `buyer_key` 则直接使用。
- **`is_repurchase`（三态）**：
  - 上游显式返回 `true` / `false` 时直接采信；
  - 上游省略或传 `null` 时，对抽赏模块已支付订单自动查询 `fact_orders` 中同一 `buyer_key` 是否存在更早的抽赏已支付订单来推导；同时为所有具备 `buyer_key` 的订单自动推导全模块复购标记 `is_buyer_repurchase`（驱动 `repurchaseRate` 订单复购占比）。
- **`package_count`（可选）**：拆包发货包裹数；未发货时为 `0`，已发货且上游未传时默认按 `1` 计入 `shippingPackages`。
- **金额单位与时间格式**：支持 `amount_unit = "yuan" | "cent"`；时间字段兼容 RFC3339、`YYYY-MM-DD HH:MM:SS`、Unix 毫秒或秒时间戳。

### 3.2 订单详情（可选 `order_detail_path`）
- 若列表接口已内嵌完整订单及 `items`，将 `order_detail_path` 留空即可（零 N+1 请求）。
- 若列表仅返回精简字段或售后同步需回查缺失父订单，可配置 `order_detail_path = "/internal/v1/orders/{id}"`。

---

## 4. 售后退款列表与可选详情接口

### 4.1 售后列表（默认 `GET /internal/v1/refunds`）

Query 参数同订单列表；**单笔售后字段（`data.items[]`）**：
```json
{
  "refund_id": "RF202612010001",
  "order_id": "PS202612010001",
  "seller_id": "default",
  "return_type": 1,
  "after_sale_status": 4,
  "refund_status": 2,
  "is_refunded": true,
  "apply_time": "2026-12-01T10:15:00+08:00",
  "refund_finish_time": "2026-12-01T10:20:00+08:00",
  "updated_at": "2026-12-01T10:20:00+08:00",
  "refund_goods_amount": "59.00",
  "refund_freight_amount": "0.00",
  "reason_id": "R02",
  "reason_text": "商品质量瑕疵",
  "std_reason": "",
  "items": [
    {
      "item_id": "ITEM-101",
      "sku_code": "SKU-A",
      "product_name": "限定一番赏",
      "ip": "原神",
      "category": "一番赏",
      "applied_qty": 1,
      "refunded_qty": 1,
      "refund_amount": "59.00"
    }
  ]
}
```
- `std_reason` 可留空，入库时优先匹配 `refund_reason_mappings`，未命中自动按关键词归类至 7 类标准退款原因。

---

## 5. 可选库存快照接口（Stage 3 预留）

若后续需将企业私有网站（小程序）SKU 库存纳入 `fact_inventory_daily`（驱动 `inventory` / `inventoryAmount` 指标），建议提供分页只读快照端点：

- **默认路径**：`GET /internal/v1/inventory?page=1&page_size=200`
- **单条记录字段**：
  ```json
  {
    "seller_id": "default",
    "item_id": "ITEM-101",
    "sku_code": "SKU-A",
    "product_name": "限定一番赏",
    "ip": "原神",
    "category": "一番赏",
    "stock_qty": 120,
    "buyable": true,
    "unit_cost": "22.50"
  }
  ```
- 每日抓取一次按 `Asia/Shanghai` 当日落库 `fact_inventory_daily`（`uk_inv_daily` 幂等覆盖）。
