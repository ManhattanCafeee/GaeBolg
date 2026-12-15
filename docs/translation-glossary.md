# Translation Glossary (CN → EN)

Single source of truth for the repository-wide English-ification (2026-08-27).
Rules:
- Identifiers, error codes (`err.*`), slugs, route paths, storage keys, env vars are ALREADY English — never touch.
- Keep string formatting verbs/placeholders (`%s`, `{{ n }}`, `{name}`) exactly as-is.
- Use American English; sentence case for messages; Title Case for standalone UI labels.
- If a mapping is missing, follow the Fixed Terminology table and note the new mapping in your agent report.

## 1. Fixed Terminology

| CN | EN |
|---|---|
| 门店 | Store |
| 管理员 | Admin / Administrator |
| 超级管理员 | Super Admin |
| 系统管理员 | System Administrator |
| 角色 | Role |
| 权限 | Permission |
| 工作台 | Dashboard |
| 我的 | Profile |
| 首页 | Home |
| 登录 | Sign In |
| 退出登录 | Sign Out |
| 登录失败 | Sign-in failed |
| 全部门店 | All Stores |
| 暂无数据 | No data |
| 加载中... | Loading... |
| 保存 | Save |
| 取消 | Cancel |
| 删除 | Delete |
| 编辑 | Edit |
| 新增/创建 | Create |
| 重置 | Reset |
| 确认 | Confirm |
| 正常 | Active |
| 禁用 | Disabled |
| 停用 | Suspended |
| 用户名 | Username |
| 密码 | Password |
| 手机号 | Phone |
| 状态 | Status |
| 备注 | Remark |
| 内容管理 | Content Management |
| 系统设置 | System Settings |
| 系统管理 | System Management |
| 门店管理 | Store Management |
| 媒体/媒体库 | Media |
| 封禁 | Ban |
| 解封/解禁 | Unban |
| 永久封禁 | Permanent ban |
| 封禁原因 | Ban reason |
| 操作失败 | Operation failed |
| 上传失败 | Upload failed |
| 上传成功 | Upload succeeded |
| 删除失败 | Delete failed |
| 请求数据错误 | Invalid request data |
| 记录未找到 | Record not found |
| 更新失败 | Update failed |
| 权限不足 | Insufficient permissions |
| 搜索关键词 | Search keyword |
| 页码 | Page number |
| 每页数量 | Page size |
| 上传中... | Uploading... |
| 登录已过期 | Session expired |
| 请求失败 | Request failed |
| 智能门店项目 | Smart Store Project |

## 2. Backend Runtime Messages (`fext.Fail{Message}`)

| CN | EN |
|---|---|
| 用户名或密码错误 | Incorrect username or password |
| 账户已被禁用 | Account has been disabled |
| 该微信已绑定其他账号 | This WeChat account is already bound to another account |
| 未绑定 | WeChat account not bound |
| 密码不能为空 | Password must not be empty |
| 门店编码已存在 | Store code already exists |
| 角色标识已存在 | Role slug already exists |
| 系统角色不可修改 | System roles cannot be modified |
| 认证信息异常 | Invalid credentials |
| OSS 未启用 | OSS is not enabled |
| 无效的文件Key | Invalid file key |
| 该IP已在封禁中 | This IP is already banned |
| 不能封禁当前操作者IP | Cannot ban the current operator's IP |
| 无效的模块 | Invalid module |
| 删除 OSS 文件失败 | Failed to delete OSS file |
| 无效的门店ID | Invalid store ID |
| 无权访问该门店 | No access to this store |
| IP 已被封禁，请稍后再试 | IP is banned, please try again later |
| 登录尝试过于频繁，请稍后再试 | Too many sign-in attempts, please try again later |
| 登录失败次数过多（系统自动封禁） | Too many failed sign-in attempts (auto-banned by system) |
| 操作失败 | Operation failed |

## 3. Startup / Config / OSS Errors (logs)

| CN | EN |
|---|---|
| 配置校验失败: %v | Config validation failed: %v |
| conf.toml 以下字段仍为示例占位符: %s，请填写真实值（参考 conf.example.toml） | The following fields in conf.toml are still example placeholders: %s. Fill in real values (see conf.example.toml) |
| 缺少必填配置: %s | Missing required config: %s |
| oss.prefix 不能包含 /, 当前 %q | oss.prefix must not contain '/', got %q |
| ErrOSSInit OSS 初始化失败：配置校验失败。 | ErrOSSInit OSS initialization failed: config validation failed. |

## 4. Seed Data (persisted to DB)

| CN | EN |
|---|---|
| 查看管理员 | View Admins |
| 查看管理员列表与详情 | View admin list and details |
| 创建管理员 | Create Admin |
| 查看角色 | View Roles |
| 查看封禁IP | View Banned IPs |
| 查看门店 | View Stores |
| 切换门店状态 | Toggle Store Status |
| 上传媒体 | Upload Media |
| 管理媒体 | Manage Media |
| 超级管理员 | Super Admin |
| 系统超级管理员，拥有全部权限 | System super admin with all permissions |
| 管理员 | Admin |
| 后台管理员，管理系统用户/角色/门店/媒体等 | Backend admin who manages system users/roles/stores/media etc. |
| 系统管理员 | System Administrator |
| 侧边栏隐藏菜单项ID，逗号分隔 | Sidebar hidden menu item IDs, comma-separated |
| 侧边栏分组排序，JSON数组，如["首页","系统设置"] | Sidebar group ordering, JSON array, e.g. ["Home","System Settings"] |
| 登录失败次数过多（系统自动封禁） | Too many failed sign-in attempts (auto-banned by system) |

## 5. Schema Comments (GORM `comment:` tags — become DB column COMMENTs)

| CN | EN |
|---|---|
| 用户名 | Username |
| 密码(bcrypt) | Password (bcrypt) |
| 显示名称 | Display name |
| 门店ID(0=不限) | Store ID (0 = all stores) |
| 角色ID | Role ID |
| 角色名称 | Role name |
| 系统保留不可删除 | System-reserved, cannot be deleted |
| 签发时间 | Issued at |
| 轮转来源 (前一个RT的hash) | Rotation source (previous refresh token hash) |
| 文件名 | File name |
| 被封禁的IP | Banned IP |
| 过期时间，NULL=永久封禁 | Expiry time, NULL = permanent ban |
| 附加信息 | Extra info |
| 基准货币代码 | Base currency code |
| 配置键 | Config key |
| 头像URL | Avatar URL |
| 微信昵称 | WeChat nickname |
| 汇率 | Exchange rate |
| 核心系统用户 | Core system users |
| IP封禁记录 | IP ban records |

## 6. Admin UI Strings

| CN | EN |
|---|---|
| 门店管理系统 | Store Management System |
| 欢迎回来 | Welcome back |
| 管理后台模板… | Admin dashboard template… |
| 快捷入口 | Shortcuts |
| 共 N 条 | N items in total |
| 共 N 条记录 | N records in total |
| 共 {{ total }} 条 | {{ total }} items in total |
| 暂无门店 | No stores yet |
| 所属门店 | Store |
| 选择日期 | Select a date |
| 页面加载出错 | Failed to load page |
| 未知错误 | Unknown error |
| 重试 | Retry |
| 编辑快捷入口 | Edit shortcuts |
| 恢复默认 | Restore defaults |
| 确认删除 | Confirm delete |
| 删除中... | Deleting... |
| 请输入用户名和密码 | Enter username and password |
| 切换主题模式 | Toggle theme mode |
| 第一页/上一页/下一页/最后一页 | First page / Previous page / Next page / Last page |
| 系统角色/自定义角色 | System role / Custom role |
| 基本身份 | Basic identity |
| 时间记录 | Timestamps |
| 权限(n) | Permissions (n) |
| 商品图 | Product images |
| 调拨凭证 | Allocation vouchers |
| 头像 | Avatar |
| 媒体库 | Media library |
| 预览图片 | Preview image |
| 登录已过期，请重新登录 | Session expired, please sign in again |
| 图片上传失败 | Image upload failed |
| 导出失败 (HTTP …) | Export failed (HTTP …) |
| 图片解码失败 | Image decode failed |
| 图片编码失败 | Image encode failed |

## 7. Uniapp UI Strings

| CN | EN |
|---|---|
| 登录 | Sign In |
| 微信一键登录 | One-tap WeChat sign-in |
| 微信登录 | Sign in with WeChat |
| 登录中... | Signing in... |
| 登录并绑定微信 | Sign in and bind WeChat |
| 绑定中... | Binding... |
| 开发环境 | Development environment |
| 微信登录失败，请重试 | WeChat sign-in failed, please retry |
| 绑定失败 | Bind failed |
| 请输入用户名和密码 | Enter username and password |
| 登录失败：服务器未返回登录凭证 | Sign-in failed: server returned no credentials |
| 早上好/下午好/晚上好 | Good morning / Good afternoon / Good evening |
| 未分配门店 | No store assigned |
| 当前门店 | Current store |
| 个人资料与设置 | Profile & Settings |
| 我的业绩 | My performance |
| 消息通知 | Notifications |
| 设置 | Settings |
| 请输入昵称 | Enter a nickname |
| 头像已更新 | Avatar updated |
| 昵称已更新 | Nickname updated |
| 保存失败 | Save failed |
| 请使用浏览器打开 | Please open in a browser |
| 暂无数据 | No data |
| 已显示全部 N 条 | Showing all N items |
| 上传失败 N 张，成功 M 张 | N uploads failed, M succeeded |
| 图片上传失败 | Image upload failed |
| 添加图片 | Add image |
| OSS 上传失败 (N) | OSS upload failed (N) |
| 读取文件失败 | Failed to read file |
| 当前平台不支持图片上传 | Image upload not supported on this platform |
| 组件实例不可用 | Component instance unavailable |
| canvas 节点获取失败 | Failed to get canvas node |
| H5 不需要 canvas 节点 | H5 does not need a canvas node |
| 缺少 canvas 节点（getCanvas） | Missing canvas node (getCanvas) |
| canvas 2d 上下文不可用 | Canvas 2D context unavailable |
| 无法创建 canvas 上下文 | Failed to create canvas context |
| 周/日/一/二/三/四/五/六 | Sun / Mon / Tue / Wed / Thu / Fri / Sat (weekday prefix: 周 → weekday char) |
| 门店 #${id} | Store #${id} |

## 8. Lockstep Items (MUST be translated together)

1. **`未绑定`** — backend `internal/srv/root/auth.go` `fext.Fail{Message: "该微信已绑定其他账号"}` + the message containing "未绑定" that uniapp `src/pages/login/index.vue:57` matches with `includes('未绑定')`. Prefer switching the uniapp check to the stable error `Code` if the backend assigns a distinct code; otherwise update both literals to the same English text.
2. **Test payloads** — `backend/tests/api_test.go` and `backend/tests/api_test.sh` must use the SAME English test data: 测试门店 → Test Store, 重复门店 → Duplicate Store, 测试角色 → Test Role, 门店已改名 → Store Renamed, 角色已改名 → Role Renamed.
3. **`sidebar.order`** — menu group labels in `frontend/apps/admin/app/config/menu-registry.ts` (`DEFAULT_GROUP_ORDER`), `config/perm-labels.ts`, backend seed `system_config.go` note, and the admin sidebar rendering must use the same English group names: 首页 → Home, 内容管理 → Content Management, 系统设置 → System Settings. (Existing DBs keep old values — sidebar falls back to defaults; acceptable, document in migrations.md.)
4. **`登录已过期`** — admin `app/plugins/authAdapter.client.ts` and uniapp `src/api/generated/index.ts.handwritten` both use this exact string → Session expired.
5. **migrations.sql COMMENT literals** (`头像URL`, `微信昵称`, `汇率`) must match the translated GORM comment tags in `sys_user_model.go` / `rate.go` (Avatar URL / WeChat nickname / Exchange rate).
