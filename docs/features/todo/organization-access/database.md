# 组织接入数据库设计草案

本文按[组织自动识别目标设计](../space-access-hardening/platform-organization.md)更新。Cloud 只维护一份完整的空库结构，组织绑定不含内网组织 ID。当前接口见[开发文档](../../../developer/space-access.md)。

Cloud 使用 PostgreSQL 保存公网接入状态，当前结构见[初始化脚本](../../../../cloud/backend/internal/access/schema.sql)。Gateway 使用持久化的本机身份文件保存凭证和组织映射，局域网登录继续使用本地 Aithru。本地测试使用[独立 PostgreSQL 集群](../../../manual/space-local-registration.md)。对应需求见[组织接入需求](README.md)。

应用转发要求有效 Cloud 成员会话，并绑定对应组织和 Gateway 会话。旧版 `portal_app_token` 记录已停止读写。

## 核心关系

Cloud 创建公网组织时生成独立 UUID。`org_code` 用于展示和识别该组织的逻辑 Gateway，`gateway_binding.org_id` 仅关联公网组织。一次绑定对应一条记录，区分待注册、当前使用与已退役的设备。内网组织关联只在 Gateway 维护。

例如，组织 `east` 通过绑定 A 访问本地系统。增加一台 Drive 服务器只改 Gateway 的上游配置。Gateway 进程重启也继续使用 A。只有管理员批准更换整个出口身份时才创建绑定 B。原来在 A 上登录的浏览器始终引用 A，切换到 B 后需要重新添加组织并登录。

## Cloud 逻辑表

建议实体主键使用 UUID，时间使用带时区时间戳。下表列出参与业务决策的字段。同库引用使用外键。Platform 内部组织、成员和本地会话标识留在内网。

| 表 | 主要字段 | 约束与用途 |
| --- | --- | --- |
| `organization` | `id, org_code, display_name, enabled` | 唯一的 `org_code` 用于识别和展示组织。其他表引用稳定的 `id`。成员访问另行校验浏览器授权和登录。 |
| `gateway_binding` | `id, org_id, state, replaces_id, created_at, activated_at, retired_at` | 每次重新注册生成新的绑定 ID，记录同一公网组织的接入历史。换机由新 Gateway 重新识别内网组织。 |
| `registration_grant` | `id, binding_id, issued_by, purpose, code_digest, expires_at, used_at, revoked_at, last_rejected_at` | 一次性授权固定到一个绑定，`purpose` 区分激活待注册绑定和更新活动绑定的凭证。`issued_by` 引用 Cloud 管理员。高熵随机码只保存唯一摘要。 |
| `gateway_credential` | `id, binding_id, auth_method, secret_digest, created_at, expires_at, revoked_at` | 出口长期凭证与注册码分开管理。首版使用随机 Bearer 令牌。主键为 Gateway 生成的凭证 ID，Cloud 保存 32 字节 SHA-256 摘要，Gateway 持有原始密钥。一次正常轮换允许新旧凭证在限定时间内并存。 |
| `login_attempt` | `id, binding_id, grant_id, temporary, browser_nonce_digest, expires_at, consumed_at` | 短期登录上下文，绑定发起登录的浏览器与目标出口。首次改密和 MFA 可跨多个请求；仅最终成功时消费一次。 |
| `remote_session` | `id, token_digest, binding_id, grant_id, temporary, expires_at, revoked_at` | 每次登录独立随机编号，关联浏览器授权与公网绑定。由 Platform 关联本地登录，Cloud 不保存本地用户、会话 ID 或刷新令牌。 |
| `cloud_admin` | `id, login_name, password_hash, enabled` | Cloud 专用管理员账号，规范化登录名唯一。建议首版后台使用独立账号和密码哈希。 |
| `admin_session` | `id, admin_id, token_digest, expires_at, revoked_at` | 独立后台会话，令牌摘要唯一。管理接口只从此表解析会话，并检查管理员启用状态。 |
| `audit_event` | `id, occurred_at, actor_kind, actor_id, action, org_id, binding_id, target_id, outcome` | 仅追加。按组织或绑定和时间查询审批、注册、替换及凭证操作。保留标识与结果，过滤凭证及业务内容。 |

### 绑定约束

- `state` 取 `pending`、`active`、`retired`。对 `org_id` 建立条件唯一索引，条件为 `state = 'active'`。待注册出口可以和现用出口并存，注册失败不影响现用出口。
- 另对 `org_id` 建立 `state = 'pending'` 的条件唯一索引。每个组织只保留一份待激活绑定，重发时旧授权作废。取消独立的 `gateway_identifier` 和对应唯一索引。凭证轮换和重启沿用活动绑定。
- `replaces_id` 为空表示首次启用；有值时用复合外键保证前任绑定属于同一组织。启用时再核对它仍是当前绑定，防止过期审批覆盖之后的变更。已退役的绑定保留供审计。
- 登录记录只存 `binding_id`，避免在会话内重复保存可能互相矛盾的组织和出口。为凭证、注册码、用户会话的 `binding_id` 建索引，为短期登录记录和会话的 `expires_at` 建清理索引。

## Gateway 注册和认证方案

Gateway 按 Cloud 地址校验证书链及域名或 IP。公网使用受信证书，局域网自签部署预置专用信任证书。更换自签证书前先更新信任配置。TLS 证书更新不更换组织绑定和设备凭证。

1. **注册授权。** Cloud 管理员在组织详情选择首次注册、重新注册或轮换。Cloud 对目标绑定签发 32 字节随机码，Base64url 编码，15 分钟内一次有效。只存唯一摘要，明文仅展示一次。
2. **登记长期密钥。** Gateway 先读取内网组织，按码只读预览公网目标，必要时等待本地管理员确认，再持久化候选映射、凭证 ID 和独立密钥。校验 Cloud 的 TLS 身份后，首次或换机只提交注册码、凭证 ID 和密钥摘要。Cloud 按码定位授权，成功后返回组织标识、绑定 ID、凭证 ID。响应丢失时以原候选凭证核对结果和归属。凭证 ID 冲突不得覆盖已有记录。
3. **启动和重连。** Gateway 验证 Cloud 身份并完成加密握手后，在既有隧道控制流的 `HELLO` 中提交凭证 ID 和原始密钥的 Base64url 编码。Cloud 解码、计算 SHA-256，用 `crypto/subtle.ConstantTimeCompare` 比较定长摘要，再检查凭证有效期、吊销状态、绑定和组织状态。组织归属从凭证关联的绑定推导。认证成功才允许该连接承载业务流。凭证限于注册或握手环节，日志、URL 和转发给应用的请求均排除这些秘密。
4. **轮换与吊销。** 正常轮换由管理员授权，Gateway 在原绑定下登记新凭证。新凭证成功建连后撤销旧凭证，旧凭证最迟在轮换窗口结束时失效。若怀疑密钥泄露，管理员直接吊销并断开使用它的连接，无法证明持有有效凭证时通过重新注册替换绑定。为已生效绑定补发凭证时，授权限定为更新凭证，保留原绑定并核对它仍是该 org 的活动出口。

## 关键事务

| 动作 | 写入与校验 |
| --- | --- |
| 管理员批准首次注册或换出口 | 在同一事务创建待注册绑定、限时注册码和审批审计。换出口时记下当前绑定 ID，以便兑换时核对。注册码遗失可撤销重发。 |
| Gateway 兑换注册码 | 按摘要定位授权，锁定组织后复核注册码、用途、组织状态、绑定及预期前任。消费注册码、登记凭证、退役前任并撤销其凭证、激活新绑定与审计同事务提交。只有一个兑换者能成功。提交后断开原绑定连接，拒绝旧授权和会话。 |
| 更新活动绑定的凭证 | 核验原有效凭证，按组织锁定绑定及授权记录，核对更新凭证用途、活动绑定、启用的组织和有效期。在同一事务消费授权、登记新凭证并写审计。正常轮换时为旧凭证设定最迟失效时间，已吊销凭证维持吊销状态。 |
| 公网登录成功 | Gateway 与 Platform 核实本地组织和成员。Cloud 核验本次尝试、认证结果来源、绑定和随机会话编号。在同一事务检查组织和绑定仍有效、一次性消费登录尝试并创建公网会话。检查与出口切换按同一组织串行化。 |
| 撤销接入 | 校验每个公网会话时检查其原绑定仍生效、组织仍启用。停用组织时同时撤销该组织的公网会话和未完成登录，避免重新启用时恢复旧登录。出口退役后拒绝原绑定的凭证、登录尝试和会话。凭证吊销后拒绝用该凭证重连，并关闭由它认证的现有隧道。事务提交后由运行时关闭受影响的连接，重启时重新校验持久状态。 |

普通用户退出时撤销对应公网会话，并依本地登录接口结束对应本地会话。Cloud 不复制普通用户目录、成员表和业务权限。本地成员停用后的失效时限仍由两端登录设计约定，单靠一条未过期的 Cloud 会话不能证明本地成员仍然有效。

## Gateway 和运行时状态

| 数据 | 归属与恢复方式 |
| --- | --- |
| Cloud 地址、设备身份及本地上游映射 | Gateway 只需 Cloud 地址和一次性注册码完成接入。公网标识、绑定 ID 由 Cloud 返回，内网组织 ID 由 Platform 提供。映射与设备凭证一起持久化到本机受限文件。上游映射独立于注册。断开 Cloud 仍可在内网访问。 |
| 活动隧道、当前在线状态 | 从当前已认证连接取得。进程重启后随 Gateway 重连重建。后台需要的最近接入错误可从接入事件日志读取。 |
| 本地用户、局域网会话、队列中的业务消息 | 分别由本地 Aithru 和已有消息队列保存。Gateway 按既定目标转发。新增兼容的业务 API 无需新增 Cloud 记录或修改表结构。 |
