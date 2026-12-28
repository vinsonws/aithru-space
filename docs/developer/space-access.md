# Space 接入接口

适用 Cloud 空库版本 8、配套 Gateway 与 Platform V23。参见[部署与成员操作](../manual/space-local-registration.md)和[联调结果](../features/todo/space-access-hardening/implementation-status.md)。

## 组织管理

离线时 `pending` 返回本组织本地待确认记录，附带原 `binding`。在线时 `pending` 只含当前绑定，`otherPending` 为其他绑定下的只读摘要。重复查询或取消已终结的操作可直接返回本地终态。Cloud 在 `invitation.get` 的响应顶层可返回同一公网组织和本地组织已退役的 `retiredBindings`。每页最多 512 条，若 `moreRetiredBindings` 为真，保持绑定及本地组织不变，按已读取条数传入 `payload.offset` 继续核对。Platform 只对明确匹配的历史记录清除密文，将未决操作记为 `retired`，保留既有结果及审计。Cloud 离线、未找到结果、绑定不同都不等于已取消。

Platform 分两次提交候选与结果，每次状态写入与对应审计共用本地事务。中间的 Gateway 调用不持有数据库事务。复制添加码、复制链接和下载二维码前重新取得当前状态并比对绑定、邀请版本与有效性。

组织管理员通过内网工作台使用 `GET /space/api/admin/space?offset=0` 和 `POST /space/api/admin/space`。Gateway 去掉 `/space` 前缀。Platform 每次按会话查本组织管理员资格。浏览器不可指定本地组织或转发地址。成功查询包括在线状态、绑定、邀请版本、浏览器授权和待确认操作。浏览器授权每页 50 条。

Platform 在 Docker 管理网络使用以下接口。Platform 的专用别名为 `aithru-space-platform`，Gateway 的专用别名为 `aithru-space-gateway`。Gateway 每次核对 TCP 对端是否为前者唯一解析出的私网地址。来源不符、域名缺失或有歧义时拒绝请求。回环联调仅接受同一回环地址。**不要在浏览器、业务反向代理或应用清单中使用管理地址。**

| 请求 | 输入与结果 |
| --- | --- |
| `GET http://aithru-space-gateway/internal/cloud/status` | 本机诊断、探测时间、配置的传输方式。隧道发布后才有当前协议、绑定和公网来源 |
| `POST /internal/cloud/request` | 请求体为下述命令。Gateway 只在当前会话上打开短流，隧道不可用不排队 |
| `GET /internal/cloud/operations/{id}` | 请求头 `X-Space-Local-Org-Id`、`X-Space-Binding` 必须匹配原组织和绑定。只核对结果 |

首次查询示例，替换两个示例标识为部署实际值。

```json
{"action":"invitation.get","localOrg":"org-east","binding":"37f5bcdf-9f9a-42bb-a021-5c66a518af64"}
```

```json
{"operationId":"","status":"succeeded","result":{"version":0,"enabled":false,"usedCount":0}}
```

| action | 附加字段 |
| --- | --- |
| `invitation.create`、`invitation.reset` | `operationId`、`expectedVersion`，在 `payload` 中提供 `codeDigest`、可空的 `expiresAt` 和 `maxUses` |
| `invitation.stop` | `operationId`、`expectedVersion` |
| `authorization.list` | `payload.offset` |
| `authorization.revoke` | `operationId`、`payload.authorizationId` |
| `operation.cancel` | `targetOperationId` 是原操作号。浏览器调用 Platform 时使用 `operationId`，由 Platform 转换 |

Platform 保护添加码原文，只发校验摘要。Cloud 按组织串行提交，按绑定和操作号保留结果。明确未发送返回 `not_sent`。回执不明保留 `pending`，查询为 `unknown` 时不能推断失败。原操作与取消共用一个最终结果。成功、取消、版本冲突和拒绝分别返回 `succeeded`、`cancelled`、`conflict`、`denied`。断线后按原号查询，禁止自动重做写入。

## 公网浏览器

1. `GET /api/organizations` 只列出该浏览器已添加的组织和当前登录。添加链接由浏览器读取 URL 片段并清除。用 `POST /api/organizations/preview` 提交 `code`，核对返回的名称和标识。
2. `POST /api/organizations/confirm` 带 `confirmation` 和 `temporary`。确认成功返回 204。同一确认重复提交不重复扣次。移除时调用 `POST /api/organizations/remove` 并传 `org`。
3. `POST /api/auth/start` 带 `org` 和 `temporary`。再向 `POST /api/auth/login` 提交 `org`、`attempt`、`identifier` 和 `password`。428 时在原尝试上加 `newPassword`。仅 204 表示完成登录。成员校验、账号、密码策略及本地会话归 Platform。
4. `POST /space/api/auth/session/restore` 从 HttpOnly Cookie 恢复工作台，返回 `publicRef` 和 `expiresAt`。LAN 返回 `generation`。工作台请求携带 `X-Space-Generation`，WebSocket 用 `__space_generation`，入口校验并剥离。它们不是登录凭证。切换前使用当前代次调用 `POST /api/auth/logout`。过期代次遇到 409 应丢弃旧页面状态。
5. 浏览器写入使用同源 Origin 和 JSON。入口错误读取 `error.code`、`error.requestId`。业务失败保留业务响应，写入结果不明时先核对业务记录。应用上传、订阅和流应使用宿主传入的取消信号。

## Gateway 与 Platform

- 入口通过受信链路写入 `X-Space-Entry`。公网另传 `X-Space-Session`、`X-Space-Binding`、`X-Space-Local-Org-Id`。Gateway 过滤浏览器伪造的身份头，Platform 校验会话、入口和组织。业务侧使用经 Platform 核验的本地身份。
- `GET /api/internal/gateway/apps` 返回 `{"complete":true,"count":0,"apps":[]}` 表示撤下全部。批次不完整暂停发现，完整批次中可定位到键的异常仅影响该键。已发布连接采用 READY、READY_ACK、PUBLISHED 顺序。
- 本地验证可设置 `SPACE_TEST_DATABASE_URL` 指向有建 schema 权限的专用 PostgreSQL 测试库，运行 `go test -race ./cloud/... ./gateway/... ./shared/...`。测试创建独立 schema 并清理。不设置时跳过数据库并发用例。另运行 `python3 tests/access/integration.py`、`./tests/tunnel/run.sh` 和 `./tests/tunnel/run.sh --network`。

## 接入契约补充

- 邀请写入才传 `expectedVersion`。浏览器撤销传 `authorizationId`，成功允许返回空结果。核对和取消只指定原操作号。管理页出现 `codeUnavailable=AITHRU_SPACE_CODE_UNAVAILABLE` 时仍可管理授权和重置邀请。
- 预览和确认使用同一浏览器的短期 Cookie。用户确认前只把确认编号放入当前标签页的 sessionStorage。刷新后使用 `POST /api/organizations/recover` 并传 `confirmation`。仅已提交且授权仍有效的记录可恢复。成功返回 204，未提交或过期返回 409。原码不进入浏览器存储。
- 登录前先读取组织列表。组织记录含 `reference`、`addedAt`、`temporary`。本次浏览器新添加且尚未完成登录的组织还返回 `addition`，提交到 `/api/auth/start`，与会话级标记和组织授权共同核对。首次登录前可以改选临时使用，无需保留短期确认凭证。标记本身不能用于登录。新尝试令旧表单失效。提交密码时 Cloud 在短时浏览器记录上互斥，完成时再核对会话和授权。此记录五分钟过期。
- 登录回执丢失后，浏览器先读取当前登录。若已有有效会话，直接恢复。缺少会话凭证且同一浏览器、同一授权已有登录提交时，`/api/auth/start` 返回 409 `LOGIN_UNCONFIRMED` 和 `X-Space-Previous-Attempt`。仅在用户主动确认后将该编号作为 `replaceAttempt` 重开发起登录，撤销对应公网会话并重新提交本次填写的密码，不恢复旧凭证。
- LAN 请求带代次而凭证缺失时返回 401 `GATEWAY_SESSION_EXPIRED`。代次不符时返回 409 `GATEWAY_SESSION_CHANGED`，停止旧页面请求，不注销新会话。429 和 `AITHRU_AUTH_LOGIN_LOCKED` 按 `Retry-After` 等待。上游没有提供可用的等待时间时，页面默认等待 60 秒，实际解锁时间仍由 Platform 决定。工作台显式标记前台业务操作，后台日志查询和管理状态核对不续期。
- LAN 和公网已登录的写入与升级都校验登录代次。登录和首次恢复不需要预先知道代次。登录回跳只保留应用列表、单个应用和分享中心的 links 或 received 标签。无关查询和片段丢弃。
- 公网退出正常返回 204。本地撤销未确认时返回 200 和 `{"localConfirmed":false,"code":"LOGOUT_UNCONFIRMED"}`。两种结果均须清理工作台登录。会话已切换返回 409，禁止代替新账号重试。
- Cloud 限流按一分钟窗口分别计算预览、确认及恢复、发起登录、密码提交。各组上限为每浏览器 30、直连来源 240、全局 3000。登录另有组织上限 600。管理员按来源 120 和账号 12 独立限制，成功重置该账号计数。入口错误使用 JSON 的 `error.code`、`error.message`、`error.requestId`，并返回 `X-Request-ID`。
- 本机联调回环地址应用时，Gateway 显式设置 `GATEWAY_ALLOW_LOOPBACK_APPS=true`，Platform 使用 dev 配置或 `aithru.space.allow-loopback-apps=true`。生产环境保持关闭。静态地址校验仍需配合可信内部 DNS 和容器网络隔离。

## 真实工作台回归

在相邻的 aithru-platform 仓库完成后端打包和前端生产构建，安装 Playwright Chromium。测试依赖 Python requests、OpenSSL、本机 PostgreSQL 及当前用户的本机建库权限。运行 `python3 tests/access/workspace.py`。脚本启动单台 Cloud 和两套 Gateway、Platform，使用随机端口和三个独立临时库，退出时清理。覆盖发码、停止或用尽后再次分发、添加及登录回执丢失、临时登录、授权重新添加、切换组织、旧标签页退出和内网 Cookie 过期。使用 Chromium 的手机视口打开添加链接，实体手机扫码需另测。

运行 `python3 tests/access/integration.py` 可验证公网会话撤销、TLS WebSocket 升级、SSE、分段下载及隔离。

## 容器网络回归

在专用 Linux Docker 测试环境中运行 `python3 tests/access/docker_network.py`。需要 Docker Compose、Go、打包好的相邻 Platform JAR，并确保 Docker 主机的回环端口 80、18081 空闲。脚本读取 Compose 中的网络与别名配置，创建随机命名的隔离网络，使用 Alpine、Temurin 21 和 Python 官方基础镜像。以真实 Gateway 入口脚本、Platform 开发配置和临时 H2 数据库验证无 Cloud 时的登录、管理地址隔离与退出。退出时清理测试容器和网络，不操作已有部署。
