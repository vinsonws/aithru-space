# 子应用浏览器路由与授权

每个子应用在 Platform 登记一个 `appKey` 和一个私网上游地址。Gateway 按应用选择上游，子应用在自己的路由上决定浏览器可以执行哪些操作。新增业务 API 只需随应用发布。

## Gateway 如何处理请求

LAN 和 Cloud 共用 `/_apps/{appKey}/`。入口处理站点前缀 `/space`，Gateway 从 [Platform 应用挂载](../../current/platform-app-mounts/README.md) 查找上游，剥离挂载前缀，保留应用内路径和查询参数。应用未登记返回 404，登记列表不可用返回 503。Platform 自身的登录、会话和门户入口继续使用各自的处理器。

| 应用内路径，按顺序匹配 | Gateway 行为 |
| --- | --- |
| 路径含歧义分隔符、重复编码或目录穿越片段 | 在转发前拒绝。 |
| `/api/internal`、`/internal`、`/aithru`、`/_auth`、`/_apps` 本身及其子路径 | 对所有方法返回 404。按完整路径段匹配，例如 `/api/internal-tools` 属于普通 API。 |
| `/api` 本身及其子路径 | 逐请求验证会话、用户及当前组织。Cloud 入口还须匹配隧道传入的成员和组织。对 GET、HEAD 以外的方法执行现有的来源检查。 |
| 其他路径 | 允许 GET、HEAD 读取页面或静态资源，其他方法返回 405。 |

Gateway 清除浏览器提供的凭据和身份头，仅对已验证的 API 请求注入用户及组织身份。应用上游仅在私网接受该身份。Gateway 不向应用传递浏览器会话句柄。

## Agent 接管的职责

以 `POST /_apps/agent/api/v1/threads/123/runs` 为例，Gateway 将其转到 Agent 的 `/api/v1/threads/123/runs`。Agent 判断路由是否向浏览器开放，向 Platform 校验 `agent.user.personal.threads.write` 和 `agent.user.personal.runs.execute`，再确认用户可操作会话 `123`。缺少任一权限都应在创建 Run 前拒绝。应用侧还要保留个人视图与应用级视图的访问边界。

对已打开的事件流，Agent 负责复核业务权限和资源归属，Gateway 负责浏览器会话的有效期与撤销。Gateway 按上游的 `text/event-stream` 响应或 `101` 协议升级识别 API 长连接。沿用现有最长 5 秒的复核窗口，并以会话的空闲和绝对到期时间为上限。复核超时或失败时关闭两端连接。这样退出登录能终止现有流，后台心跳也不会延长空闲会话。

## 迁移与验收

1. 先发布 Agent。将接受 Gateway 身份的路由显式标为浏览器可访问，校验全部所需权限，移除跳过 `gatewayAction` 的逻辑。验证线程、Run 和 Bot 事件流在撤权或失去资源访问权后停止投递。旧 Gateway 可在此阶段继续工作。
2. 让前端 SDK 直接请求同源应用挂载，确认受支持的版本已解除对 `GET /_auth/apps/agent/reads` 的依赖。验证交互请求按会话约定续期，后台轮询和流复核不会续期。
3. 在 Gateway 启用通用的长连接会话复核，再让 Agent 走普通子应用处理器。删除 Agent 专用分支、63 条方法与路径规则、读取策略接口及专用授权缓存。删除共享匹配器前检查静态路由配置里的 `actions` 使用方；对仍含已淘汰授权字段的配置，启动时报错，避免静默降级。
4. 分别从 LAN 和 Cloud 验证应用新开放的 API、有 action 但无资源权限的用户、仅缺少一项 action 的用户、内部路径和伪造身份头。对保持打开的流分别验证退出登录、会话过期和业务撤权。需要回退时先恢复旧 Gateway，再回退 Agent。
