# 组织接入数据库设计草案

Cloud 使用 PostgreSQL 保存公网接入状态。Gateway 首版使用持久化配置和密钥文件，局域网登录继续使用本地 Aithru。首版 PostgreSQL 表和索引见[初始迁移](../../../../cloud/backend/internal/access/schema.sql)，工作台交接由第二版迁移在 `remote_session` 增加票据摘要、有效期及用票据加密的会话标识，兑换时原子清空这三项。本地测试使用[独立 PostgreSQL 集群](../../../manual/space-local-registration.md)。对应需求见[组织接入需求](README.md)。

Platform 签发 hosted-token 后，Cloud 在第三版迁移新增的 `portal_app_token` 表中登记令牌的 SHA-256 摘要、对应的公网会话、应用标识和到期时间。浏览器省略 Cookie 时，仅该应用的代理路径可通过登记记录定位出口。每次仍校验会话、组织和出口状态，应用上游继续验证原始 Bearer 令牌。

## 核心关系

Cloud 创建组织时生成 UUID。新应用配置使用 `organization.id` 和 `display_name`；用户登录时填写单独的 `org_code`。接入入口通过 `gateway_binding.org_id` 关联公网组织，并用 `local_org_id` 保存相应 Platform 的内网组织 ID。内网 ID 只在所绑定的目标系统内解释。开户后、首次注册前可以没有出口；开通后，同一时刻最多有一个生效的出口绑定。把“一次绑定”作为独立记录，可以同时表达注册中、当前使用和已退役的出口，并保留每个公网会话实际登录的目标。

例如，组织 `east` 通过绑定 A 访问本地系统。增加一台 Drive 服务器只改 Gateway 的上游配置。Gateway 进程重启也继续使用 A。只有管理员批准更换整个出口身份时才创建绑定 B。原来在 A 上登录的浏览器始终引用 A，切换到 B 后需要重新登录。

## Cloud 逻辑表

建议实体主键使用 UUID，时间使用带时区时间戳。下表列出参与业务决策的字段。同库引用使用外键；本地 Aithru 的组织、用户和会话标识作为不透明值保存，由本地系统验证。

| 表 | 主要字段 | 约束与用途 |
| --- | --- | --- |
| `organization` | `id, org_code, display_name, enabled` | 公网登录按规范化后的 `org_code` 唯一查找，其他表引用稳定的 `id`。组织停用后停止公网接入。 |
| `gateway_binding` | `id, org_id, gateway_identifier, local_org_id, state, replaces_id, created_at, activated_at, retired_at` | `gateway_identifier` 是注册时核对的出口标识，可沿用现有设备号。`local_org_id` 首次开通时默认取 Cloud 组织 UUID，接入旧部署时可指定原组织 ID。更换出口时默认沿用活动绑定的值。绑定生效后归属和目标不可修改。 |
| `registration_grant` | `id, binding_id, issued_by, purpose, code_digest, expires_at, used_at, revoked_at` | 一次性授权固定到一个绑定，`purpose` 区分激活待注册绑定和更新活动绑定的凭证。`issued_by` 引用 Cloud 管理员。高熵随机码只保存唯一摘要。 |
| `gateway_credential` | `id, binding_id, auth_method, secret_digest, created_at, expires_at, revoked_at` | 出口长期凭证与注册码分开管理。首版使用随机 Bearer 令牌。主键为 Gateway 生成的凭证 ID，Cloud 保存 32 字节 SHA-256 摘要，Gateway 持有原始密钥。一次正常轮换允许新旧凭证在限定时间内并存。 |
| `login_attempt` | `id, binding_id, browser_nonce_digest, expires_at, consumed_at` | 短期登录上下文，绑定发起登录的浏览器与目标出口。首次改密和 MFA 可跨多个请求；仅最终成功时消费一次。 |
| `remote_session` | `id, token_digest, binding_id, local_user_id, local_session_ref, expires_at, revoked_at` | 浏览器持有随机会话令牌，摘要唯一。按绑定得到公网组织和本地组织，用户身份在该本地系统内解释。`local_session_ref` 用于关联本地登录态。当前实现还保存加密的本地刷新令牌，解密密钥由浏览器会话秘密派生，退出时据此通知本地 Platform。 |
| `cloud_admin` | `id, login_name, password_hash, enabled` | Cloud 专用管理员账号，规范化登录名唯一。建议首版后台使用独立账号和密码哈希。 |
| `admin_session` | `id, admin_id, token_digest, expires_at, revoked_at` | 独立后台会话，令牌摘要唯一。管理接口只从此表解析会话，并检查管理员启用状态。 |
| `audit_event` | `id, occurred_at, actor_kind, actor_id, action, org_id, binding_id, target_id, outcome` | 仅追加。按组织或绑定和时间查询审批、注册、替换及凭证操作。保留标识与结果，过滤凭证及业务内容。 |

### 绑定约束

- `state` 取 `pending`、`active`、`retired`。对 `org_id` 建立条件唯一索引，条件为 `state = 'active'`。待注册出口可以和现用出口并存，注册失败不影响现用出口。
- 建议采用全局唯一的在用出口标识。对 `gateway_identifier` 在 `pending`、`active` 范围内建唯一索引，以便发现重复登记。凭证轮换和带原凭证重启均沿用原绑定；在旧标识仍在用时，更换出口使用新标识。
- `replaces_id` 为空表示首次启用；有值时用复合外键保证前任绑定属于同一组织。启用时再核对它仍是当前绑定，防止过期审批覆盖之后的变更。已退役的绑定保留供审计。
- 登录记录只存 `binding_id`，避免在会话内重复保存可能互相矛盾的组织和出口。为凭证、注册码、用户会话的 `binding_id` 建索引，为短期登录记录和会话的 `expires_at` 建清理索引。

## Gateway 注册和认证方案

Cloud 使用 Let’s Encrypt 为公网域名签发和续期 TLS 证书。Gateway 按连接域名和系统信任的 CA 验证证书链。续期后，各 TLS 入口加载新证书和完整证书链，Gateway 继续使用已登记的出口凭证重连。

1. **注册授权。** Cloud 管理员在独立后台选定 org 和出口标识，Cloud 用 Go 的 `crypto/rand` 生成 32 字节随机注册码，使用 Base64url 编码供安装时录入。Cloud 仅保存原始随机字节的 SHA-256 摘要、绑定、有效期和使用状态。注册码通过受控安装渠道交付。
2. **登记长期密钥。** Gateway 本地生成随机凭证 ID 和独立的 32 字节随机密钥，先原子写入仅服务账号可读写的持久文件。验证 Cloud 的 TLS 证书及主机名后，经 HTTPS 提交 org、出口标识、注册码、凭证 ID 和密钥摘要。Cloud 完成下表的兑换事务。凭证 ID 冲突不能覆盖已有凭证。响应丢失时使用已保存的 ID 和密钥重连。
3. **启动和重连。** Gateway 验证 Cloud 身份并完成加密握手后，在既有隧道控制流的 `HELLO` 中提交凭证 ID 和原始密钥的 Base64url 编码。Cloud 解码、计算 SHA-256，用 `crypto/subtle.ConstantTimeCompare` 比较定长摘要，再检查凭证有效期、吊销状态、绑定和组织状态。组织归属从凭证关联的绑定推导。认证成功才允许该连接承载业务流。凭证限于注册或握手环节，日志、URL 和转发给应用的请求均排除这些秘密。
4. **轮换与吊销。** 正常轮换由管理员授权，Gateway 在原绑定下登记新凭证。新凭证成功建连后撤销旧凭证，旧凭证最迟在轮换窗口结束时失效。若怀疑密钥泄露，管理员直接吊销并断开使用它的连接，再通过新的限时注册授权为该出口登记替代凭证。为已生效绑定补发凭证时，授权限定为更新凭证，保留原绑定并核对它仍是该 org 的活动出口。

## 关键事务

| 动作 | 写入与校验 |
| --- | --- |
| 管理员批准首次注册或换出口 | 在同一事务创建待注册绑定、限时注册码和审批审计。换出口时记下当前绑定 ID，以便兑换时核对。注册码遗失可撤销重发。 |
| Gateway 兑换注册码 | 锁定组织和注册记录，核对激活用途、org、出口标识、绑定状态、预期前任及注册码有效性。一次提交完成消费注册码、登记长期凭证、退役前任、启用新绑定及审计。前任先退役再启用新绑定，任一步失败整体回滚。并发兑换只有一次成功。Gateway 预先保存长期密钥。若事务提交成功但响应丢失，可直接用该密钥重连。 |
| 更新活动绑定的凭证 | 锁定绑定及授权记录，核对更新凭证用途、活动绑定、启用的组织和有效期。在同一事务消费授权、登记新凭证并写审计。正常轮换时为旧凭证设定最迟失效时间，已吊销凭证维持吊销状态。 |
| 公网登录成功 | 核验本地登录结果对应本次尝试、目标出口和 `local_org_id`，并确认成员有效。在同一事务检查组织和绑定仍有效、一次性消费登录尝试并创建公网会话。检查与出口切换按同一组织串行化。 |
| 撤销接入 | 校验每个公网会话时检查其原绑定仍生效、组织仍启用。停用组织时同时撤销该组织的公网会话和未完成登录，避免重新启用时恢复旧登录。出口退役后拒绝原绑定的凭证、登录尝试和会话。凭证吊销后拒绝用该凭证重连，并关闭由它认证的现有隧道。事务提交后由运行时关闭受影响的连接，重启时重新校验持久状态。 |

普通用户退出时撤销对应公网会话，并依本地登录接口结束对应本地会话。Cloud 不复制普通用户目录、成员表和业务权限。本地成员停用后的失效时限仍由两端登录设计约定，单靠一条未过期的 Cloud 会话不能证明本地成员仍然有效。

## Gateway 和运行时状态

| 数据 | 归属与恢复方式 |
| --- | --- |
| 出口身份、Cloud 地址、目标组织、凭证及本地上游映射 | Gateway 本地持久化。凭证放受限密钥文件，服务到 HTTP、WebSocket 及指定队列投递路径的映射使用部署配置。断开 Cloud 仍可按本地配置访问。 |
| 活动隧道、当前在线状态 | 从当前已认证连接取得。进程重启后随 Gateway 重连重建。后台需要的最近接入错误可从接入事件日志读取。 |
| 本地用户、局域网会话、队列中的业务消息 | 分别由本地 Aithru 和已有消息队列保存。Gateway 按既定目标转发。新增兼容的业务 API 无需新增 Cloud 记录或修改表结构。 |
