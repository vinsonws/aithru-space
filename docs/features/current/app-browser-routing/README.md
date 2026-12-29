# 子应用浏览器路由与授权

每个子应用在 Platform 登记一个 `appKey` 和一个私网上游地址。Gateway 按应用选择上游，子应用在自己的路由上决定浏览器可以执行哪些操作。新增业务 API 只需随应用发布。

## Gateway 如何处理请求

LAN 和 Cloud 共用 `/_apps/{appKey}/`。内网入口移除 `/space`，Cloud 移除[带组织标识的前缀](../workspace-org-routing/README.md) `/o/{orgCode}/space`，Gateway 从 [Platform 应用挂载](../platform-app-mounts/README.md) 查找上游，剥离挂载前缀，保留应用内路径和查询参数。应用未登记返回 404，登记列表不可用返回 503。Platform 自身的登录、会话和门户入口继续使用各自的处理器。

| 应用内路径，按顺序匹配 | Gateway 行为 |
| --- | --- |
| 路径含歧义分隔符、重复编码或目录穿越片段 | 在转发前拒绝。 |
| `/api/internal`、`/internal`、`/aithru`、`/_auth`、`/_apps` 本身及其子路径 | 对所有方法返回 404。按完整路径段匹配，例如 `/api/internal-tools` 属于普通 API。 |
| `/modules` 本身及其子路径 | 仅允许 GET 读取已登记的当前版本。入口与每个文件均需校验。 |
| `/shared/api` 本身及其子路径 | 支持 GET、HEAD 和经来源检查的 POST。内网无会话时以访客身份转发，有会话 Cookie 时必须验证成功。Cloud 隧道须验证成员会话，或通过[公网访客检查](../public-guest-sharing/README.md)。响应禁止缓存。 |
| `/api` 本身及其子路径 | 逐请求验证会话、用户及当前组织。Cloud 入口还须匹配隧道传入的成员和组织。对 GET、HEAD 以外的方法执行现有的来源检查。 |
| 其他路径 | 允许 GET、HEAD 读取页面或静态资源，其他方法返回 405。 |

Gateway 清除浏览器提供的凭据和身份头，仅对已验证的 API 请求注入用户及组织身份。应用上游仅在私网接受该身份。Gateway 不向应用传递浏览器会话句柄。

## 模块资源与分享页面

Platform 的私有应用快照可附带 `modules.release` 与 `modules.entries`。Gateway 保留 `/_apps/{appKey}/modules/{release}/`，从登记端点获取并校验 index.json，按应用、ABI 和入口核对快照。每个文件校验大小和 SHA-256 后才返回，不转发浏览器凭据或上游 Cookie。未获准的路径不会回落到普通静态代理。快照变化后重新加载索引。

内网无 Gateway 会话 Cookie 或公网通过访客检查时，允许 GET 读取 `/api/portal/apps/{appKey}/shared-entry` 与该版本 `shared/` 下的入口、分块和样式。普通应用模块、Widget 和携带 Gateway 会话的请求继续执行会话检查。分享业务数据仍走应用的 `/shared/api/`。

## Cloud 浏览器缓存

Cloud 默认返回 `private, no-store`。唯一例外是通过成员会话检查的 `GET /o/{orgCode}/space/_apps/{appKey}/assets/{名称}-{8 位构建哈希}.{js|mjs|css}`。请求不得带查询串、Range 或 Authorization。上游必须返回 200、对应的 JavaScript 或 CSS 媒体类型和 `Cache-Control: public, max-age=31536000, immutable`。Cloud 收到 Set-Cookie 时保留禁止缓存策略。

符合条件的响应使用 `private, max-age=86400, immutable`，在上游 Vary 之外追加 `Vary: Cookie`，让浏览器按登录会话区分同一站点下不同组织的构建文件。应用必须在内容变化时更换文件名，构建文件不得携带用户或组织数据。HTML、`widgets.assets.json`、目录、API、错误和重定向继续禁止缓存。

## Agent 接管的职责

以 `POST /_apps/agent/api/v1/threads/123/runs` 为例，Gateway 将其转到 Agent 的 `/api/v1/threads/123/runs`。Agent 判断路由是否向浏览器开放，向 Platform 校验 `agent.user.personal.threads.write` 和 `agent.user.personal.runs.execute`，再确认用户可操作会话 `123`。缺少任一权限都应在创建 Run 前拒绝。应用侧还要保留个人视图与应用级视图的访问边界。

Agent 在事件流期间复核业务权限和资源归属。Gateway 复核仍在进行中的业务请求，包括事件流和 WebSocket。短请求结束后取消复核定时器，长请求的会话校验窗口最多五秒，并受登录到期时间限制。复核失败、身份变化或期限届满时取消上游请求。

工作台在浏览器处于用户激活状态时为 SDK 请求标记交互活动。对同源且返回 2xx 的交互 API 请求，Gateway 向 Platform 私网提交 `POST /sessions/activity`。Platform 验证会话和成员状态后延长[滚动登录期限](../rolling-login/README.md)。后台会话复核只读。交互续期失败时保留应用原响应，避免客户端重试已完成的写入。

内网分享链接使用 `/space/apps/{appKey}/shared/…`。工作台直接挂载已注册的子应用。Agent 对话例如 `/space/apps/agent/shared/threads/{id}`，由 Agent 通过 `/shared/api/threads/{id}` 在线核验当前分享策略并返回只读正文。普通工作页和分享管理继续要求登录。
