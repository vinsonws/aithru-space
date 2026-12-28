# Platform 改动清单

[总体排期与依赖](implementation-plan.md) · [J00 管理接口](j00-management.md) · [Space 改动](space-work.md) · [联合验收](rollout.md#拟验收场景)

对应 `aithru-platform` 仓库。以下 Java 路径相对 `backend/src/main/java/com/aithru/platform/`，前端路径相对 `frontend/src/`。数据库结构沿用 Platform 的 Flyway 管理方式，脚本位于 `backend/src/main/resources/db/migration/`。本页只规划首版接入所需的结构和行为。

**Platform 继续负责本地账号、成员资格、组织管理权限和业务授权。** 每个部署由服务端解析当前公司。公网浏览器选多家组织的功能在 Space 完成，Platform 不新增跨公司账号选择器。断开 Cloud 后本地认证与工作台仍能使用，只有公网管理操作需等待 Cloud 确认。

## P0 既有组织接入

[SP09](space-work.md#sp09-按组织注册-gateway) 使用原有 Platform 接口。本轮按[自动识别方案](platform-organization.md)补齐下列能力。日本部署先原库升级至配套 Platform。不得重建客户库、重置管理员、改写组织 ID 或要求用户重新开户。

### PL09 组织识别与兼容

1. 在组织目录和初始化服务复用现有组织模型，由服务器确定唯一有效组织。在 `shared/security/SecurityConfig.java` 和网络边界限制 [J00 组织查询](j00-management.md#组织识别与首次确认)。只读返回原始 `id/name/slug`，无副作用，不扩展公开的初始化状态接口。未初始化、停用、歧义和暂不可用返回可区分的内部错误。
2. 在 `identity/GatewaySessions.java`、`AuthService.java` 核对来自可信 Gateway 的本地目标与实际组织，覆盖登录前、恢复、刷新、注销、工作台和业务授权。禁止公网请求降级为内网登录，继续验证绑定、会话编号及句柄。保留原有本地登录配置和接口。
3. J04 用历史版本建立测试库并原库升级。V24 在 `space_operation` 增加 `cloud_origin` 和 `public_org`，不回填历史记录。不能以首次确认替代运行期组织校验。

### PL10 内网确认与旧绑定核对

1. 扩展 `settings/SpaceAccessController`、`SpaceGateway` 和 `features/admin/SpaceAccessPage.tsx`。在邀请查询前先显示本机接入状态，未建隧道时仍可打开。仅限已登录的内网组织管理员查询、确认或取消，组织取自当前会话。展示双方名称或标识、Cloud 地址、有效期与影响，提供日中英提示。不得要求复制 ID、注册码或设备密钥。
2. `SpaceOperations` 在管理调用中保留本地组织校验，按本地组织、Cloud 来源、公网组织和绑定留存归属证据，核对[退役编号](j00-management.md#离线核对与退役)。历史证据不足的候选保持隔离。管理员确认和取消留本地审计，与邀请写入取消分别处理。
3. 验证无隧道时确认成功，普通成员、公网会话、跨组织和过期确认被拒绝。换机后旧操作不可重发，原本地账号和权限仍有效。

## P0 本地身份与组织管理

### PL01 公网编号与本地会话关联

**让 Gateway 持有的会话可以安全核对公网登录。** 与 [SP05](space-work.md#sp05-公网登录与代理核验) 共用会话样例，优先提供成功、跨绑定、已撤销、首次改密和临时故障五组响应。

| 位置 | 需要完成的改动 |
| --- | --- |
| Flyway 与 `identity/GatewaySessions.java` | 会话基于 `V13__gateway_session.sql` 和 `V19__rolling_login.sql`。评审提交截至 `V20__pending_member_revocation.sql`，工作区已有 `V21__workspace_app_open.sql`。PL01 与 PL02 各自追加建表脚本，合并前核对编号无冲突。建议以 `gateway_session.session_id` 关联入口、Gateway、目标组织、绑定和每次登录的随机公网编号。核对唯一性、过期及删除关联。`auth_session` 继续表达全局登录，组织限制放在 Gateway 关联层 |
| `identity/AuthService.java` | 保留 `verifyLogin` 的账号状态、失败锁定、成员资格和首次改密规则。先确定受信入口并核对目标组织与本地公司，再允许改密等副作用。任何未完成步骤都不建立可用会话 |
| `identity/GatewayAuthController.java`、`identity/GatewaySessions.java` | 扩展 `/api/internal/gateway/sessions` 及 `restore`、`refresh`、`current`、`activity`、`logout`。创建时保存关联，后续统一按句柄和可信上下文核验。专项核对 `logout` 的独立查询分支与句柄更新路径。返回给 Cloud 的会话核对结果不依赖成员 ID 或本地会话 ID |
| `shared/security/GatewaySessionFilter.java`、`GatewaySessions.portalPrincipal` | 覆盖经 `X-Aithru-Portal-Session` 访问工作台 API 的路径，与 `X-Aithru-Session` 的会话接口执行一致的公网关联校验。真实成员和组织从本地有效记录解析，继续核验当下权限 |

**入口校验**　只区分公网隧道和内网直连。公网必须提供与本地会话一致的随机编号、组织和绑定。缺失或不匹配时直接拒绝，不能转作内网调用。内网登录无需公网编号。

**独立验收**　用模拟 Gateway 请求建立同一人的两条公网关联和一条内网会话。交换句柄、编号、绑定或入口均被拒绝。停用成员、失去成员资格后不得恢复。模拟 Cloud 创建公网会话失败时，清理请求只结束对应的本地登录，未清理完成的记录不能用于后续公网请求。

**联合验收**　第三阶段与 SP05 验证真实登录、改密、恢复和退出。J01 再用两个公网浏览器和一次独立内网登录，核对会话隔离及撤销范围。

### PL02 组织权限与邀请管理

**按 [J00 通信 C、服务认证 A](j00-management.md) 在本地管理邀请，主动调用 Gateway。** 建议独立组织管理模块，沿用 Controller、Service、Repository 和 JdbcTemplate 分层。第一阶段先完成权限和只读调用，第二阶段补齐管理写入及结果处理。

**第一阶段**

1. **核实管理权限。** 参考 `settings/PasswordPolicySettingsAdminController.java`、`authorization/PermissionChecker.java` 和 `authorization/PlatformRoleModel.java`。每次管理请求都从受信会话解析组织，实时检查直接登录、有效成员和本组织管理员资格。查看原码、查询状态、核对结果和取消待确认操作同样需要这些检查。禁止应用、代办身份或客户端自选组织操作。内网管理入口来源由 Gateway 可信上下文识别，`isPortalUser()` 只能判断主体类型。
2. **配置管理网络和客户端。** 后端默认访问 `http://aithru-space-gateway`（HTTP 80），不配置服务密钥、签名、证书或凭证卷。建议在仓库根目录的 `deploy/compose/docker-compose.yml` 自动创建只供两端接入的管理网络，由 Gateway 引用。与 [SP03](space-work.md#sp03-gateway-传递管理操作) 约定网络名称、地址和网络别名，确保同名解析不会落到共享应用网络。使用[固定的三个私网接口](j00-management.md#私网接口)，不跟随跨地址重定向。浏览器不能指定出口或 Cloud 组织。Platform 不持有 Cloud 设备密钥。
3. **只读联调。** 与 SP03 用真实容器核对管理地址解析、网络成员和端口隔离。调用 `invitation.get` 取得 Cloud 的“尚未创建邀请”结果，完成[首次通信联调](implementation-plan.md#首次通信联调)。管理网络未配置或 Cloud 离线时仍能启动内网工作台。

**第二阶段**

1. **保存可再次分发的邀请。** 单独建表，保留当前和待确认版本、操作号、原版本、状态及可空的期限与次数。参考 `token/KeyEncryptionService.java` 和 `sharing/SharingAccessCodes.java` 的受保护存储方式。生成随机添加码，基于同一版本和可信公网地址构造 HTTPS 添加链接与二维码。文件分享码、设备注册码和组织邀请互不通用。
2. **发起操作。** 先在本地事务中保存原绑定、动作、目标和唯一操作号，邀请变更另存预期版本及必要的候选，提交后再经 Gateway 调用 Cloud。只传必要的校验材料和策略。核对响应中的操作号、版本和结果，再用独立事务更新本地状态。`shared/audit/AuditService.java` 记录操作人、组织、时间、编号和结果，排除原码、二维码、完整链接与凭据。
3. **核对结果。** 明确未发送时提示未提交，明确拒绝时保留已确认状态。重启后无法判断是否已发送、响应丢失或本地确认失败时保留候选及操作号，不分发候选。管理页再次打开、刷新或服务恢复时按原号查询，不定时轮询、不自动重发。即使历史操作成功，再次分发前也要核实 Cloud 当前版本和状态，避免迟到回执覆盖已停止或重置的邀请。
4. **[主动取消](j00-management.md#取消待确认操作)。** 从本组织、本绑定的待确认记录取得原操作号，核实管理员权限和目标后，按 `targetOperationId` 发起 `operation.cancel`。记录本地操作人、目标、时间和结果。Cloud 确认取消后，将原操作标为已取消，只清除对应候选，保留审计。原操作已提交时按原结果处理。刷新邀请或授权状态后，新的操作使用新编号。取消超时、离线或回执丢失时保留原待确认记录，恢复后只查询原号。

**验收**　先用模拟 Gateway 验证固定地址、无需额外凭证、请求范围、本地事务与错误处理。联调覆盖撤权、越组织、绑定变更、重复操作、并发重置和提交后断线。模拟保存候选后尚未发送就重启，验证按原号查询无结果时允许管理员主动取消。确认取消、取消回执丢失、原操作已生效三种结果分别处理，迟到响应不得覆盖更新的状态。

### PL03 公网访问管理页

**增加“组织管理 → 公网访问”独立页面。** 由 Platform 负责生成和管理，成员的添加确认页由 Space 负责。

- 在 `app/router.tsx`、`components/layout/adminNavigation.ts` 与 `lib/auth/useAdminPermission.ts` 接入页面和可见性。建议将页面、查询和操作放入单独的功能目录。核对本地路径与 `/space/` 前缀的行为，区分 Platform 组织管理和 Cloud `/admin/`。同步 `i18n/resources/` 下中、英、日三套 `admin.ts`。
- 一个邀请对应复制添加码、下载二维码、复制添加链接。期限和次数可分别设限或不限制。显示截止时间及时区、成功添加次数、有限时的剩余次数、当前状态和上次确认时间。区分“未提交”、“操作待确认”、“已取消”和“已生效”，离线时标明上次确认时间。停止或重置尚未确认时提醒旧邀请可能仍有效。
- 对待确认项并列提供“核对结果”和“取消待确认操作”。确认框显示原动作与目标，说明“已经生效的操作无法撤回”。只有 Cloud 确认取消后才显示“已取消”。若原操作已生效，展示实际结果和最新状态。若取消的是停止添加或重置请求，提醒管理员原邀请仍可能有效。网络中断时保留核对入口，不能仅凭查询无记录就显示已取消。
- 停止添加与重置分开确认，说明三入口一起失效及既有授权不变。按来源版本、添加时间和授权参考号核对浏览器，只提供本组织单独撤销授权，提示已建立的登录仍需单独处理。Cloud 的组合撤销留在 Cloud 运维端。

**验收**　管理员可重复分发同一邀请，四种限制组合均可保存。扫码与链接进入相同确认流程。无权限用户没有可用操作。模拟邀请版本冲突、响应丢失、重复取消、授权已撤销及管理员权限失效，界面不误报成功，不重复生成。与 SP06 完成[首次业务联调](implementation-plan.md#首次业务联调)。

### PL04 工作台切换与写入保护

**切换组织后停止旧工作台的操作。** 第三阶段先接入登录代次和工作台切换，第四阶段补齐多标签页、迟到响应和写入保护。在新公网入口开放前全部验收。

| 位置 | 当前差异与实施项 |
| --- | --- |
| `lib/auth/authStore.tsx`、`app/queryClient.ts` | 将登录代次纳入会话识别。同一账号退出再登录也算新一代。切换或退出时通知其他标签页，取消旧请求与订阅，隔离查询缓存，丢弃迟到结果。添加另一组织不清空当前工作台 |
| `lib/api/httpClient.ts` | 目前 401 后可能重发原方法。发送前绑定当前代次，写入由服务端再核对。只为同一登录合并恢复，明确允许的 GET、HEAD 最多恢复一次，和查询层的再次请求不能叠加。写入超时、401 或断线保留结果待核对，不自动重做 |
| `features/hosted-app/WujiePanel.tsx`、`features/bot/agentTransport.ts` | 覆盖不经过通用客户端的请求和流。保留原业务响应，切换时停止旧流，新订阅重新鉴权。核对仓库根目录 `subsystem-sdks/front-hosted-app-sdk/src/wujie.ts` 和 `modules.ts` 的宿主调用约定。优先在宿主实现，公开接口有变化时再同步 SDK |

**验收**　两个标签页先后登录甲乙，旧页面、面板和机器人请求都不能借用乙的 Cookie 写入。相同用户重登、切换失败、旧请求迟到也不能污染当前页面。按业务记录确认一次写入至多产生一次副作用。

### PL05 本地会话查询与单条撤销

**让本地管理员按人核对并只撤销目标内网登录。**

- `directory/UserAdminController.java`、`directory/DirectoryAdminService.java` 现有 `revokeUserSessions` 会结束该用户全部登录，`directory/MeController.java` 支持本人管理。新增按成员查看、按单条内网会话撤销的受权操作，保留既有全撤操作的独立语义。
- 从 PL01 的可信关联读取公网参考编号供本地排查。单条内网撤销先核实管理员权限、组织、成员、目标会话和来源，再复用 `identity/AuthRepository.java` 的 `revokeActiveUserSession`。不提升用户全局会话版本。来源不明时不标为可单独处理的内网登录。
- `features/directory/api.ts`、`features/directory/PeoplePages.tsx` 增加会话查看及单条确认。按人查找留在 Platform，公网单次撤销和组合撤销由 Cloud 运维按参考号处理。

**验收**　同一人有两次独立内网登录和一次公网登录时，撤销一条内网登录只使目标失效。不能用另一组织或其他成员的会话编号操作。对照 Cloud 列表确认无成员身份字段。

## P1 错误、导航与应用发现

### PL06 登录回跳与前台活动

**让恢复后的页面和滚动期限符合实际操作。**

- `features/auth/api.ts`、`features/auth/LoginPage.tsx` 和 `identity/GatewayAuthController.java` 配合 [SP08](space-work.md#sp08-错误处理与安全恢复) 对齐错误码与请求编号。仅最终成功才导航。首次改密的策略错误留在原步骤，503 不清空登录，业务 403 不触发登录循环。
- `app/router.tsx` 的 `workspaceLogin`、`lib/router/guard.tsx` 和 `lib/auth/loginNavigation.ts` 对齐内网与公网前缀。只暂存当前标签页允许的站内 GET 路径和参数。完成、取消或换组织时清理。`features/sharing/SharingCenterPage.tsx` 目前以本地偏好选择视图，需要显式解析允许的目标并复核权限。测试实际选中视图，不能只比对 URL。
- `lib/auth/sessionActivity.ts`、`lib/api/httpClient.ts`、面板与机器人入口仅对前台主动操作提示活动。`identity/GatewaySessions.java` 核对仍有效的会话并返回期限。成功的主动读取可以续期，自动轮询、恢复、心跳和失败请求排除。到期前提示保存未提交内容。

**验收**　分别测深链接进入、改密后回跳、取消、无权资源、换组织、共享电脑、断云内网访问和临近到期的并发续期。已撤销的会话不会复活。

### PL07 应用登记与完整清单

**先提供可信完整的应用列表，再与 Gateway 隔离单项错误。**

- `appregistry/AppInstanceController.java` 核对调用应用和允许登记的服务地址。`appregistry/ModuleRuntimeController.java` 的 `/api/internal/gateway/apps` 返回完整挂载清单，明确成功空清单、可识别坏项和整批失败的区别。实例心跳停止不自动撤下应用。与 Gateway 使用统一的清单格式。
- `appregistry/PortalAppController.java`、`/api/portal/runtime` 和前端 `features/portal-apps/AppsPage.tsx`、`features/module-runtime/runtime.ts`、`features/hosted-app/WorkspaceAppPage.tsx` 对齐 [SP12](space-work.md#sp12-应用路由与故障隔离) 的状态和资源刷新。定义好展示约定即可用样例开发，最终页面与实际路由在 J02 一起确认。

**验收**　同时登记两个应用。完整批次里一个错误时另一个仍可用。删除、空列表、重复键、整批截断和恢复后的门户状态与 Gateway 一致。

## P2 文件中断与恢复

### PL08 文件恢复能力核对

**核实现有应用能力，再确定具体适配。** 从 `lib/api/httpClient.ts` 和 `features/hosted-app/WujiePanel.tsx` 追踪到实际上传、下载调用方。逐应用记录是否支持取消、分段读取、文件版本确认、上传进度查询和结果核对。由宿主传递取消信号与登录变化，由掌握文件或任务的应用核验权限和版本。若缺少续传能力，明确提示重新下载或先核对上传结果。无需为本项新增 Platform 文件代理。

**验收**　与 [SP15](space-work.md#sp15-文件中转与资源释放) 验证断线、更换文件版本、撤销登录、用户取消和重连。核对内容一致、任务未重复和旧登录不能续传。应用侧缺口单列，不把未支持能力标成已交付。

## 实现后的验证入口

| 目录与命令 | 重点回归 |
| --- | --- |
| `backend/` 执行 `mvn test` | 以 `GatewaySessionFixture`、`AithruPlatformV74IntegrationTests`、`AithruPlatformModuleRuntimeIntegrationTests` 为基础，新增私网客户端、建表、并发管理、原操作核对、主动取消与单条撤销测试 |
| `frontend/` 执行 `npm run typecheck`、`npm test` | 扩展登录导航、认证状态、HTTP 客户端、管理导航、成员管理和应用列表测试 |
| `frontend/` 执行 `npm run test:layout` | 扩展 `guest-navigation.spec.ts`、`wujie-panel.spec.ts`、`module-runtime.spec.ts`，补充管理页面、双标签和移动端场景。真实 Space 联调按[两次早期联调及 J01–J03](implementation-plan.md#分阶段实施顺序)独立记录 |
