# 小红书数据采集与营收售后对外 API 实施计划

> **文档状态**：草案 v1.0（接口优先 · 第一阶段仅接入小红书开放平台）  
> **参考依据**：
> - 原型文档：[潮玩零售数据看板.html](./潮玩零售数据看板.html)（仅实现 **营收板块 → 营收与售后组**）
> - 小红书接口索引：[redbookapi.md](./redbookapi.md)
> - 仓库架构规范：[AGENTS.md](../AGENTS.md)

---

## 1. 项目目标与分期边界

本仓库基于 Go 1.25 + Fiber v3 + GORM/MySQL 8.4 + Redis 7 + Cron v3 构建。本次迭代不开发前端界面，**仅交付后端数据采集管道与标准化 API 接口**，为下游其他平台提供统一口径的营收与售后数据服务。

### 1.1 第一阶段（Phase 1 · 当前实施）
- **唯一上游数据源**：小红书开放平台（**商家自研应用**，`appId` + `appSecret` + OAuth2 店铺授权）。
- **业务模块范围**：对应原型中「营收页 → 营收与售后（`group: amount`）」板块的全部指标框架与下钻分析。
- **交付产物**：
  1. 小红书开放平台 OAuth2 授权管理与增量/回溯数据采集任务（订单、售后、商品基础信息）。
  2. 标准化订单/售后事实表（DWD）与日维度聚合表（DWS），保留原始报文（`raw_json`）以便后续口径调整时无损重算。
  3. 面向下游平台的 **Open API（`/open/api/v1`）**：提供看板聚合查询接口与标准明细增量拉取接口，配套 M2M 鉴权与限流。
  4. 面向运维/运营的 **管理接口（`/root/api/v1`）**：维护小红书授权、同步补数、下游客户端密钥、维度映射（SKU→IP/品类/模块、退款原因、月度目标）。
  5. OpenAPI 3.1 文档（`swag v2` 自动生成，Scalar UI `/docs/*` 可视化交付）。

### 1.2 第二阶段（Phase 2 · 预留扩展，本期不实现）
- 接入 **企业私有网站内部 API**（小程序订单/售后、抽赏玩法复购标识、SKU 真实成本价、经营计划月度目标等）。
- 接入其他第三方平台（如抖音等）——本期在代码与表结构中通过 `channel` 字段和统一 `ChannelConnector` 接口预留扩展点，避免返工。
- 待业务方统一跨渠道口径后，通过离线重算任务补齐历史汇总数据。

---

## 2. 总体架构与仓库目录映射

### 2.1 数据与调用流转

```mermaid
flowchart LR
    XHS["小红书开放平台\n(自研应用 OAuth2 + common_controller)"]
    PRIV["企业私有网站内部 API\n(Phase 2 预留)"]

    subgraph Backend["GaeBolg Go Backend"]
        CONN["internal/client/xhs/\n签名 · Token续期 · API封装"]
        SYNC["internal/task/\n定时增量 + CLI回溯 + 分布式锁"]
        CLEAN["internal/service/ingest/\n标准化清洗 · 维度映射 · 幂等Upsert"]
        DB[("MySQL 8.4\n凭证/映射表 + DWD事实表 + DWS日汇总")]
        REDIS[("Redis 7\nToken缓存/锁 · 同步锁 · 查询缓存 · 限流")]
        AGG["internal/service/revenue/\n营收与售后指标聚合引擎"]
        OPEN["internal/srv/open/\n/open/api/v1 (M2M签名鉴权)"]
        ROOT["internal/srv/root/\n/root/api/v1 (JWT+RBAC运维)"]
    end

    DOWN["下游其他平台\n(BI / 数仓 / 业务系统)"]
    OPS["内部运营 / 运维"]

    XHS --> CONN --> SYNC --> CLEAN --> DB
    PRIV -. Phase 2 .-> CLEAN
    SYNC <--> REDIS
    DB --> AGG --> OPEN --> DOWN
    REDIS <--> OPEN
    OPS --> ROOT --> DB
    ROOT --> SYNC
```

### 2.2 仓库目录规划（对齐现有 `backend/` 规范）

| 路径 | 职责 | 变更类型 |
|---|---|---|
| `backend/conf.example.toml` & `internal/conf/app.go` | 新增 `[xhs]`（`gateway`、`app_id`、`app_secret`、`redirect_uri`、`enabled`）与 `[open_api]`（签名时间窗、默认限流）配置项及生产占位符校验 | 修改 |
| `backend/internal/client/xhs/` | 小红书开放平台 SDK 封装：`client.go`（公共参数/MD5签名/重试）、`oauth.go`（Token 获取与自动刷新）、`order.go`、`after_sale.go`、`product.go`、`settlement.go` | 新增 |
| `backend/internal/db/` | 新增数仓与治理模型：`channel_app.go`、`sync_checkpoint.go`、`dim_mapping.go`、`monthly_target.go`、`open_api_client.go`、`fact_order.go`、`fact_refund.go`、`dws_revenue_daily.go`，并在 `db.go` 注册 AutoMigrate、`seed.go` 新增 RBAC 权限点 | 新增 / 修改 |
| `backend/internal/service/ingest/` | 统一 `Connector` 抽象、小红书订单/售后拉取与标准化清洗、原因映射、SKU 维度补全、DWS 日汇总增量刷新 | 新增 |
| `backend/internal/service/revenue/` | 营收与售后 10 项指标聚合引擎、环比与日序对齐、多维拆解、商品排行、退单延迟/原因分析、目标达成与三因素缺口归因 | 新增 |
| `backend/internal/task/` | 注册小红书定时增量同步（订单/售后）、每日 T-1~T-7 对账补偿、Token 保活刷新任务；扩展 `Sync()` 支持 CLI 回溯 | 修改 |
| `backend/internal/srv/open/` | 新增 `/open/api/v1` 路由组、M2M HMAC 鉴权中间件、Redis 限流、对外聚合查询与明细同步 Handler | 新增 |
| `backend/internal/srv/root/` | 新增小红书授权管理、同步任务触发/日志、SKU/原因映射、月度目标、OpenAPI 客户端管理 Handler | 新增 / 修改 |
| `backend/internal/srv/internal/txtcode.go` | 补充小红书同步、OAuth、OpenAPI 鉴权相关错误码（`err.xhs.*`、`err.open.*`） | 修改 |

---

## 3. 小红书开放平台接入设计（自研商家应用）

依据 [redbookapi.md](./redbookapi.md) 对应官方文档规范整理关键技术约束：

### 3.1 网关与签名协议
- **统一调用入口**：
  - 生产环境：`POST https://ark.xiaohongshu.com/ark/open_api/v3/common_controller`
  - 沙箱环境：`POST http://ark.sit.xiaohongshu.com/ark/open_api/v3/common_controller`
- **请求头**：`Content-Type: application/json;charset=utf-8`
- **公共系统参数（Body 顶层字段）**：`appId`、`timestamp`（秒级 Unix 时间戳字符串）、`version`（固定 `"2.0"`）、`method`、`sign`、`accessToken`（业务接口必传，**不参与签名**）。
- **MD5 签名算法**：
  ```text
  raw  = "{method}?appId={appId}&timestamp={timestamp}&version={version}{appSecret}"
  sign = hex(md5(raw)) // 32位小写十六进制
  ```
- **统一响应外层**：`{"error_code": 0, "success": true, "data": { ... }}`。

### 3.2 自研应用 OAuth2 授权与 Token 生命周期管理
- 自研应用最多绑定同一主体/关联主体的 **5 个企业店铺**；表结构按 `seller_id` 维度存储凭证，天然支持单店与多店扩展。
- **授权换取**：商家访问小红书授权页回调 `code`（有效期 **10 分钟**）→ 调用 `oauth.getAccessToken` 换取 `accessToken`（7 天）与 `refreshToken`（14 天），持久化至 `channel_apps`。
- **自动续期与防坑规则**（严格遵循官方文档约束）：
  1. `accessToken` 剩余有效期 **> 30 分钟** 时调用 `oauth.refreshToken` **不会下发新 Token**；
  2. 仅在剩余有效期 **≤ 30 分钟** 或已过期时执行刷新（旧 Token 保留 5 分钟宽限期）；
  3. 刷新操作必须加 Redis 分布式锁（`xhs:token:lock:<seller_id>`），防止多任务并发刷新导致覆盖；
  4. 定时任务每 20 分钟巡检即将过期的 Token；若 `refreshToken` 剩余不足 48 小时或刷新失败，记录告警状态并通知人工重新授权。

### 3.3 核心拉取接口与同步策略

| 业务域 | 小红书 Method | 时间窗约束 | 同步策略 |
|---|---|---|---|
| 订单列表 | `order.getOrderList` | `timeType=1`（创建时间）≤ **24h**；`timeType=2`（更新时间）≤ **30min**；`pageNo≤100`，`pageSize≤100` | **历史回溯**：按 `timeType=1` 拆分为 ≤24h 切片（大促期自适应拆为 1~6h 防超 10,000 条分页上限）。<br>**常规增量**：每 5~10 分钟按 `timeType=2` 拉取（窗口 ≤25min，带 5min 重叠回拨防边界漏单），从 `maxPageNo` **倒序翻页**至第 1 页防更新漂移。 |
| 订单详情 | `order.getOrderDetail` | 单笔按 `orderId` 查询 | 列表拿到新增/变更的 `packageId` 后按并发限速（如 5 QPS + 指数退避重试）补全详情与 `skuList`。 |
| 售后列表 | `afterSale.listAfterSaleApi` | `timeType=1` ≤ **24h**；`timeType=2` ≤ **30min**；官方建议单店轮询间隔 **≥ 5 分钟** | 每 5~10 分钟按 `timeType=2` 增量拉取（支持 `useHasNext=true`）；每日凌晨按 `timeType=1` 对 T-1~T-7 做兜底核对。 |
| 售后详情 | `afterSale.getAfterSaleDetail` | 单笔按 `afterSaleId` 查询 | 补全退款完成时间（`refundTime`）、退款状态（`refundStatus`）、退款金额（`refundFee`）、售后原因（`reasonId`/`reason`）及售后商品明细（`skus`）。 |
| 商品列表（可选补齐） | `product.getDetailSkuList` / `商品列表完整版（新）` | 按需低频同步 | 每日一次同步商品类目、规格、商家编码（`erpCode`），辅助自动填充 `sku_dim_mappings`。 |
| 月度结算单（可选对账） | `查询月度结算单下载地址` | 按 `month`（`yyyy-MM`）查询，链接 2h 有效 | 预留客户端封装，后续口径统一后用于核对真实平台服务费。 |

### 3.4 上游字段与单位防坑清单（联调必验）
1. **金额单位差异**：
   - `order.getOrderDetail` 中 `totalPayAmount`、`totalShippingFree`、`skuList[].pricePerSku`、`paidAmountPerSku` 等文档明确标注为 **分（integer）**。
   - `afterSale.getAfterSaleDetail` 中 `refundFee`、`expectedRefundAmount` 文档描述为 **元**（但 OpenAPI Schema 标注为 `integer`），**反序列化必须使用 `json.Number` / `decimal.Decimal`**，并在首次沙箱/生产抓包时实测确认实际单位后通过配置项锁定换算倍率。
2. **时间戳精度**：`createdTime / paidTime / updateTime / deliveryTime / finishTime` 为 **毫秒（ms）**，而请求参数 `startTime / endTime` 为 **秒（s）**，客户端层统一封装转换并显式命名（`UnixSec` / `UnixMs`）。
3. **运费剥离**：订单实付 `totalPayAmount` **含运费**，商品营业额需扣除 `totalShippingFree`（并结合 `skuList` 明细校验合计一致性）。
4. **敏感字段**：`order.getOrderDetail` 不返回收件人明文信息，营收与售后指标不需要个人隐私信息，**无需调用解密接口**，最小化数据合规风险。

---

## 4. 指标口径矩阵（原型「营收与售后」10 项指标）

对照 [潮玩零售数据看板.html](./潮玩零售数据看板.html#L588-L621)，明确 Phase 1 小红书单渠道口径及待统一项的处理方式：

| 序号 | 指标 Key | 中文名称 | 原型口径 | Phase 1（小红书）落地口径 | 口径状态 |
|---|---|---|---|---|---|
| 1 | `revenue` | 营业额 | 成交订单商品营业额合计（未扣退款，下单/支付日归期） | 小红书已支付订单（`paidTime > 0`）的商品实付合计（`totalPayAmount − totalShippingFree`），归期时间暂按 `paidTime`（可配置切 `createdTime`） | 🟡 归期日与状态过滤待最终确认 |
| 2 | `refundAmount` | 退款金额 | 实际退回买家金额（不含运费退款，退款完成日归期） | 售后单 `refundStatus == 2`（退款成功）且 `refunded == true` 的商品退款额，按 `refundTime` 归期 | 🟡 部分退款/运费剔除规则待实测核对 |
| 3 | `netRevenue` ★ | 净营业额 | `营业额 − 退款金额` | 同左（跨表汇总：本期 `revenue` − 本期 `refundAmount`） | 🟢 已确定 |
| 4 | `refundOrders` | 退款单数 | 发生退款的订单笔数（含部分退款，退款完成日归期） | 按 `refundTime` 落入区间的成功退款关联订单去重笔数（同时在明细保留售后单笔数） | 🟡 按原订单去重 vs 按售后单数待确认 |
| 5 | `netRefundRate` ★ | 净退款率 | `退款金额 ÷ 营业额` | 同左；分母为 0 时接口返回 `value: null, has_sample: false`（不返回假 `0.0`） | 🟢 已确定 |
| 6 | `serviceFee` | 平台服务费 | 小红书净营业额 × 6%（仅按渠道拆，不按商品分摊） | Phase 1 默认按 `净营业额 × 配置费率(默认0.06)` 估算，响应带 `estimated: true` 标记；后续可切换为月度结算单真实值 | 🟡 费率 vs 结算单口径待确认 |
| 7 | `targetRate` ★ | 目标达成率 | `净营业额 ÷ 本期目标`（月×渠道目标按自然日折算） | 依赖 `monthly_targets` 表；无对应月份目标时返回 `value: null, has_sample: false` | 🟡 目标来源（手工录入 vs 外部API）待确认 |
| 8 | `gapAttr` | 缺口归因 | `缺口 = 目标 − 净营业额 = 退款侵蚀 + 单量效应 + 客单价效应` | 完整实现三因素数学闭合公式（客单价 = `营业额 ÷ 支付订单数`）；无目标时返回 `has_sample: false` | 🟢 公式已确定（依赖目标配置） |
| 9 | `grossProfit` | 毛利 | 原型标注 `demo` 模拟口径 | **小红书无成本字段**；若 `sku_dim_mappings.unit_cost` 已维护则按 `营业额 − 净售出件数×成本` 计算，否则返回 `null` + `pending_definition: true` | 🔴 待统一（Phase 2 私有网站补成本） |
| 10 | `drawRepurchaseRate` | 抽赏复购率 | 一番赏/盲盒机/吃谷机的 `复购订单数 ÷ 支付订单数` | **仅私有网站（小程序）存在抽赏玩法**；小红书筛选下返回 `value: null, has_sample: false, reason: "no_draw_channel"` | 🔴 待统一（Phase 2 私有网站实现） |

### 4.1 公共筛选与下钻规则（与原型保持一致）
- **收货阶段（`stage`）**：`all`（全部）、`before`（确认收货前：`finishTime == 0` 或退款发生在 `finishTime` 之前）、`after`（确认收货后：`finishTime > 0` 且退款发生在 `finishTime` 之后）。
- **业务模块（`module`）**：小红书订单默认根据 `packageType` 映射（`1 普通 → 小红书现货商城`、`2 定金预售 / 3 全款预售 → 小红书预售商城`），并支持通过 `sku_dim_mappings` 人工覆写（如 `小红书预售/现货混合商城`）。
- **IP / 品类（`ip` / `category`）**：小红书原始订单不含潮玩业务意义的 `IP` 字段，Phase 1 通过 `sku_dim_mappings` 映射（未命中统一归入 `"未分类"`，便于运营及时补录）。
- **退单时间延迟 4 档（`delay_band`）**：`退款申请/完成时间 − 支付时间` → `0: ≤30分钟`、`1: 30分钟–1小时`、`2: 1–24小时`、`3: 1–7天`（超 7 天归入第 3 档或扩展档位，联调时确认）。
- **7 类标准退款原因**：`不想要了`、`商品质量问题`、`发错货 / 漏发`、`物流破损`、`发货太慢`、`客服协商退款`、`其他`（其中 `商品质量问题 / 物流破损 / 发错货·漏发` 归为可控成本「商品与履约问题」）。通过 `refund_reason_mappings` 表将小红书 `reasonId / reason` 映射至标准枚举。
- **比率类商品榜门槛**：沿用原型 `MIN_SAMPLE = 10`（可查询参数覆盖），避免 1 单全退产生 100% 霸榜噪声。

---

## 5. 数据库表结构设计（MySQL 8.4 / GORM）

所有表遵循仓库约定：嵌入 `orms.Model[uint]`、snake_case 列名、英文注释、金额统一使用 `DECIMAL(14,2)`（对应 Go `decimal.Decimal`），时间统一存储 `DATETIME(3)`（本地时区 `Asia/Shanghai`）。

### 5.1 渠道凭证与治理表

1. **`channel_apps`**（渠道应用与 OAuth 授权凭证）
   - 核心字段：`channel`（`xhs` / `private_site`）、`seller_id`（唯一）、`seller_name`、`app_id`、`access_token`（加密存储）、`access_token_expires_at`、`refresh_token`（加密存储）、`refresh_token_expires_at`、`status`（`active / expired / revoked`）、`last_refresh_at`。
   - 索引：`UNIQUE KEY uk_channel_seller (channel, seller_id)`。

2. **`sync_checkpoints`**（同步水位线与任务状态）
   - 核心字段：`channel`、`seller_id`、`biz_type`（`order_inc / order_backfill / after_sale_inc / after_sale_backfill / product`）、`cursor_time`（上次成功同步到的业务截止时间）、`last_run_at`、`last_status`（`ok / running / failed`）、`last_count`、`last_error`。
   - 索引：`UNIQUE KEY uk_checkpoint (channel, seller_id, biz_type)`。

3. **`open_api_clients`**（下游外部平台调用凭证）
   - 核心字段：`name`、`app_key`（唯一）、`app_secret_hash` / 加密密钥、`allowed_channels`（JSON 数组，如 `["xhs"]`）、`allowed_scopes`（如 `["revenue.read", "sync.orders", "sync.refunds"]`）、`rate_limit_rpm`（每分钟限流）、`ip_whitelist`（JSON）、`status`（`active / disabled`）。

4. **`sku_dim_mappings`**（商品维度与成本映射表）
   - 核心字段：`channel`、`ext_item_id`、`ext_sku_code`、`erp_code`、`product_name`、`ip`、`category`、`module_override`（可空）、`unit_cost`（`DECIMAL(12,2)` 可空）。
   - 索引：`UNIQUE KEY uk_channel_sku (channel, ext_item_id, ext_sku_code)`。

5. **`refund_reason_mappings`**（平台退款原因映射表）
   - 核心字段：`channel`、`ext_reason_id`、`ext_reason_text`、`std_reason`（7 类标准枚举）、`is_controllable`（是否属商品与履约可控成本）。
   - 索引：`UNIQUE KEY uk_channel_reason (channel, ext_reason_id)`。

6. **`monthly_targets`**（月度渠道营收目标表，为目标达成率与缺口归因供数）
   - 核心字段：`month`（`YYYY-MM`）、`channel`、`target_amount`（`DECIMAL(14,2)`）、`plan_name`、`source`（`manual / plan_api`）、`synced_at`。
   - 索引：`UNIQUE KEY uk_month_channel (month, channel)`。

### 5.2 标准化事实表（DWD 层，含原始报文留痕）

7. **`fact_orders`**（标准化订单主表）
   - 核心字段：`channel`、`seller_id`、`ext_order_id`（小红书 `packageId`）、`original_order_id`、`package_type`、`module`、`order_status`、`after_sale_status`、`order_time`、`pay_time`、`delivery_time`、`confirm_time`（小红书 `finishTime`）、`cancel_time`、`ext_updated_at`、`goods_amount`（不含运费商品实付）、`shipping_fee`、`total_pay_amount`、`is_paid`、`is_confirmed`、`stage`（`before / after`）、`buyer_key`（脱敏/哈希，供 Phase 2 复购计算）、`is_repurchase`（Phase 2）、`raw_json`（`JSON` 保留原始响应）。
   - 索引：`UNIQUE KEY uk_order (channel, ext_order_id)`、`KEY idx_pay_time (channel, pay_time, stage)`、`KEY idx_ext_updated (channel, ext_updated_at)`。

8. **`fact_order_items`**（标准化订单商品明细表）
   - 核心字段：`order_id`（关联 `fact_orders.id`）、`channel`、`ext_order_id`、`ext_item_id`、`ext_sku_code`、`erp_code`、`product_name`、`ip`、`category`、`quantity`、`unit_price`、`paid_amount`（该 SKU 实付商品额）、`unit_cost_snapshot`（可空）。
   - 索引：`KEY idx_order_id (order_id)`、`KEY idx_dim (channel, ip, category, ext_item_id)`。

9. **`fact_refunds`**（标准化售后退款主表）
   - 核心字段：`channel`、`seller_id`、`ext_refund_id`（小红书 `returnsId`）、`ext_order_id`（关联订单号）、`return_type`、`after_sale_status`、`refund_status`、`is_refunded`、`apply_time`（`createdAt`）、`refund_finish_time`（`refundTime`）、`ext_updated_at`、`refund_goods_amount`（不含运费退款额）、`refund_freight_amount`、`stage`（`before / after`，基于关联订单 `confirm_time` 判定）、`delay_band`（`0..3`，基于 `apply_time - order.pay_time`）、`ext_reason_id`、`ext_reason_text`、`std_reason`、`raw_json`。
   - 索引：`UNIQUE KEY uk_refund (channel, ext_refund_id)`、`KEY idx_refund_time (channel, refund_finish_time, is_refunded, stage)`、`KEY idx_ext_order (channel, ext_order_id)`、`KEY idx_ext_updated (channel, ext_updated_at)`。

10. **`fact_refund_items`**（标准化售后商品明细表）
    - 核心字段：`refund_id`、`channel`、`ext_refund_id`、`ext_order_id`、`ext_item_id`、`ext_sku_code`、`product_name`、`ip`、`category`、`applied_qty`、`refunded_qty`、`refund_amount`。
    - 索引：`KEY idx_refund_id (refund_id)`、`KEY idx_dim (channel, ip, category, ext_item_id)`。

### 5.3 日维度轻度汇总表（DWS 层，可选但强烈推荐）

11. **`dws_revenue_daily`**（按自然日预聚合）
    - 粒度：`(biz_date, channel, stage, module, ip, category, product_key)`
    - 指标列：`paid_orders`、`units_sold`、`revenue`（按支付日归期）、`refund_orders`、`refund_units`、`refund_amount`（按退款完成日归期）、`gross_profit`（可空）、`service_fee_est`。
    - 更新机制：每轮同步结束后仅重算受影响的 `biz_date`（近 N 天增量覆盖），避免全表扫描；退单延迟与原因分布直接基于带索引的 `fact_refunds` 实时聚合（日均万单以内毫秒级响应）。

---

## 6. API 接口设计（仅后端接口）

### 6.1 对外供数接口（新增路由组 `/open/api/v1`）

#### M2M 鉴权协议
所有 `/open/api/v1/*` 请求需携带以下 Header：
- `X-App-Key`：分配给下游平台的客户端标识
- `X-Timestamp`：秒级 Unix 时间戳（允许 ±300 秒偏差，防重放）
- `X-Nonce`：随机字符串（Redis 5 分钟防重放）
- `X-Signature`：`HMAC-SHA256(app_secret, "{METHOD}\n{PATH}\n{SORTED_QUERY}\n{TIMESTAMP}\n{NONCE}\n{BODY_SHA256}")`

#### 公共查询参数（适用于看板聚合类接口）
| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `start_date` / `end_date` | `YYYY-MM-DD` | 是 | 本期查询区间（闭区间） |
| `compare_start` / `compare_end` | `YYYY-MM-DD` | 否 | 环比期区间（不传则自动推算前一个等长区间） |
| `stage` | `all \| before \| after` | 否 | 收货阶段，默认 `all` |
| `channels` | 逗号分隔字符串 | 否 | 渠道筛选，Phase 1 默认 `xhs` |
| `modules` | 逗号分隔字符串 | 否 | 业务模块筛选 |
| `ips` | 逗号分隔字符串 | 否 | IP 筛选 |
| `categories` | 逗号分隔字符串 | 否 | 品类筛选 |

#### 接口清单

| 分组 | Method & Path | 用途 | 核心返回结构 |
|---|---|---|---|
| **看板聚合** | `GET /open/api/v1/revenue/summary` | 获取「营收与售后」全部 10 项指标卡片数据 | 每项含 `key`、`value`（无样本为 `null`）、`prev_value`、`delta`、`change_rate`、`pp_change`（百分点差，比率类专用）、`has_sample`、`estimated` / `pending_definition`、`definition`（口径元信息） |
| **看板聚合** | `GET /open/api/v1/revenue/trend` | 单指标整体趋势（含 `metric` 参数） | `day_index_aligned`（天数不同提示）、`series`（`current` / `compare` 按日序对齐；`targetRate`/`gapAttr` 返回累计序列） |
| **看板聚合** | `GET /open/api/v1/revenue/breakdown` | 单指标按维度拆解（`metric` + `dim=channel\|ip\|category\|module` + `view=summary\|trend` + `top_n=8`） | `items`（TOP N + 其他，带本期/环比及占比变化）或按日多系列趋势；比率类返回 `additive: false` 提示下游禁止画饼图 |
| **看板聚合** | `GET /open/api/v1/revenue/products` | 单指标商品排行（`metric`、`keyword`、`min_sample=10`、`page`、`page_size`） | 排序后的商品列表（含本期值、环比值、样本量、口径说明）；对 `targetRate`/`serviceFee`/`gapAttr` 返回 `supported: false` |
| **看板聚合** | `GET /open/api/v1/revenue/refund-analysis` | 退款专属下钻（`metric=refundOrders\|refundAmount\|netRefundRate`） | `overview`（退款单数/金额/净退款率/TOP原因/商品与履约可控问题占比）、`delay_bands`（4 档延迟分布）、`reasons`（7 类原因单数、金额、净退款率贡献、单笔均额） |
| **看板聚合** | `GET /open/api/v1/revenue/target-gap` | 目标达成与缺口归因（含已结束月份达成趋势） | `target_meta`（来源/同步时间）、`channel_targets`（各渠道+合计达成率/缺口）、`monthly_rates`（已结束月份曲线）、`gap_attribution`（总量 + 退款侵蚀/单量效应/客单价效应三因素闭合拆解 + 分渠道表） |
| **明细同步** | `GET /open/api/v1/sync/orders` | 下游增量拉取标准化订单明细 | `updated_after` + `cursor` + `limit`（≤200），返回标准订单及 SKU 明细列表与 `next_cursor`、`has_more` |
| **明细同步** | `GET /open/api/v1/sync/refunds` | 下游增量拉取标准化售后明细 | `updated_after` + `cursor` + `limit`（≤200），返回标准售后及 SKU 明细列表与 `next_cursor`、`has_more` |
| **元数据** | `GET /open/api/v1/revenue/filters` | 获取当前可用筛选枚举值 | 返回已入库的 `channels`、`modules`、`ips`、`categories` 及数据覆盖日期范围（`min_date` ~ `max_date`） |

### 6.2 内部管理与运维接口（挂在 `/root/api/v1`，JWT + RBAC）

新增权限组 `xhs`、`revenue_cfg`、`open_client`（在 [seed.go](../backend/internal/db/seed.go) 增量播种）：

- **小红书授权管理**：
  - `GET /root/api/v1/xhs/auth-url`：生成自研应用商家授权跳转链接
  - `POST /root/api/v1/xhs/oauth/exchange`：使用回调 `code` 换取并保存 `accessToken / refreshToken`
  - `POST /root/api/v1/xhs/oauth/refresh/:sellerId`：手动触发刷新 Token
  - `GET /root/api/v1/xhs/shops`：查看已绑定店铺授权状态与过期时间
- **同步控制与监控**：
  - `GET /root/api/v1/sync/checkpoints`：查看各任务水位线、上次执行状态与报错
  - `POST /root/api/v1/sync/trigger`：手动触发增量同步或指定日期范围的历史回溯补数（异步执行 + 防重入）
  - `POST /root/api/v1/sync/rebuild-dws`：指定日期范围重算 `dws_revenue_daily`（修改映射或口径后使用）
- **映射与配置维护**：
  - `GET / PUT / POST /root/api/v1/revenue-cfg/sku-mappings`（支持查询未映射 SKU 列表及批量维护 IP/品类/模块/成本）
  - `GET / PUT /root/api/v1/revenue-cfg/refund-reasons`（维护小红书原因到 7 类标准原因的映射）
  - `GET / PUT /root/api/v1/revenue-cfg/monthly-targets`（维护月度渠道目标）
- **下游客户端管理**：
  - `GET / POST / PUT / DELETE /root/api/v1/open-clients`（创建下游 AppKey/AppSecret、重置密钥、调整权限与限流）

---

## 7. 分阶段实施里程碑与验收标准

| 阶段 | 核心任务 | 交付与验收标准 |
|---|---|---|
| **M1：配置、建模与小红书基础客户端** | 1. 扩展 `conf.example.toml` / `internal/conf/app.go`<br>2. 新增 11 张表 GORM Model 与 AutoMigrate、RBAC 权限播种<br>3. 实现 `internal/client/xhs/` 签名算法、`oauth.getAccessToken`、`oauth.refreshToken` 及 Redis 刷新锁 | - 签名与 OAuth 刷新逻辑通过离线单测（`go test ./internal/client/xhs/`）<br>- `go run main.go -migration` 无报错建表成功<br>- 沙箱/生产环境成功完成 `code → token` 换取与自动刷新 |
| **M2：小红书订单/售后采集与清洗管道** | 1. 封装 `order.getOrderList` / `order.getOrderDetail`、`afterSale.listAfterSaleApi` / `afterSale.getAfterSaleDetail`<br>2. 实现历史回溯切片（≤24h）+ 增量切片（≤30min）+ 倒序翻页 + 幂等 `UPSERT`<br>3. 接入 `task.Setup()` 定时调度与 `-sync` CLI 参数<br>4. 实测验证金额单位（分/元）与时间戳 | - 拉取真实小红书沙箱/店铺数据入库 `fact_orders` & `fact_refunds`<br>- 重复拉取同一时间窗无重复行、金额与小红书商家后台订单抽样对账一致<br>- 定时任务加锁不重入，失败可断点续传 |
| **M3：营收与售后聚合引擎与 DWS 汇总** | 1. 实现 `dws_revenue_daily` 增量重算服务<br>2. 实现 `internal/service/revenue/` 10 项指标计算、环比/百分点差、日序对齐、多维拆解、退单分析、目标与缺口三因素归因 | - 单元测试覆盖全部 10 项指标公式、无样本（分母=0）、缺口三因素严格闭合（`退款侵蚀 + 单量效应 + 客单价效应 == 缺口`）、`MIN_SAMPLE=10` 过滤 |
| **M4：Open API、管理接口与文档交付** | 1. 实现 `/open/api/v1/*` 全部 9 个接口 + HMAC 鉴权中间件 + Redis 限流<br>2. 实现 `/root/api/v1/*` 授权/同步/映射/客户端管理接口<br>3. 补全 swag 注释，生成 `backend/docs/` OpenAPI 3.1<br>4. 编写集成测试（`backend/tests/`） | - `go vet ./...`、`go test ./...` 全部通过<br>- Scalar UI (`/docs/`) 完整展示 Open API 与管理接口规范<br>- 使用模拟下游 AppKey 完整跑通鉴权、限流、看板聚合与明细增量拉取 |
| **M5（Phase 2）** | 接入企业私有网站内部 API、打通统一跨渠道口径（毛利/抽赏复购/小程序/经营计划目标） | 仅需新增 `internal/client/private_site/` 与对应的 `Connector` 实现，无需改动 `/open/api/v1` 契约 |

---

## 8. 待统一口径清单（需业务/财务陆续拍板）

以下口径在 Phase 1 中**均设计为可配置或保留原始字段可重算**，不阻塞第一阶段接口开发，待确认后即可切换生效：

1. **营业额归期与订单状态口径**：按 `paidTime`（支付时间）还是 `createdTime`（下单时间）归期？`packageStatus` 中「已取消/已关闭但曾支付」的订单是否计入营业额（原型为毛口径：含后续全额退款单）？
2. **小红书售后金额实测单位与运费剥离**：首次接入真实店铺数据后，需实测 `afterSale.getAfterSaleDetail` 的 `refundFee` 与 `skus[].returnPrice` 是「元」还是「分」，以及仅退款/退货退款中运费部分如何准确剥离。
3. **退款单数计数口径**：同一笔订单分两次部分退款时，计为 1 笔退款订单（按 `ext_order_id` 去重）还是 2 笔售后单（按 `ext_refund_id` 计数）？
4. **IP / 品类 / 业务模块映射规则**：小红书商品如何自动归类到 `IP` 与 `品类`（是解析 `erpCode` 商家编码规则、商品标题关键词，还是由私有网站商品主数据同步映射表）？
5. **平台服务费与毛利口径**：平台服务费是长期按净营业额固定 6% 计算，还是次月通过小红书月度结算单回写覆盖？毛利成本表何时由企业私有网站提供？
6. **月度目标来源**：Phase 1 先走管理接口手工录入 `monthly_targets`，还是直接对接企业内部经营计划 API？
