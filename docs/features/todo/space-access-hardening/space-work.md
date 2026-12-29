# Space 改动清单

[总体排期与依赖](implementation-plan.md) · [J00 管理接口](j00-management.md) · [Platform 改动](platform-work.md) · [联合验收](rollout.md#拟验收场景)

下列路径相对 `aithru-space` 仓库根目录。每个编号是一项可独立验收的交付。新增接口名称和存储布局在 J00 对齐，本文列出已有修改入口。涉及 Cloud 业务的测试使用数据库模式。

## P0 接入与登录

### SP01 部署默认值与入口保护

**保护两条浏览器入口和运维登录。** 可独立开发和验收。

- [Compose](../../../../gateway/deploy/compose/docker-compose.yml) 和 [环境模板](../../../../gateway/deploy/compose/.env.example) 将新安装的 Web、API 默认值对齐实际服务名，按当前模板验证 `http://aithru-platform:80`。`gateway/internal/relay/config.go` 保留显式覆盖。不探测替代认证地址，不改其他服务端口。
- **局域网发布端口默认 80。** 将 `GATEWAY_HTTP_PORT` 作为宿主机发布端口，保留自定义值。[Compose](../../../../gateway/deploy/compose/docker-compose.yml)、[环境模板](../../../../gateway/deploy/compose/.env.example) 和[启动入口](../../../../gateway/deploy/entrypoint.sh) 将发布端口与容器业务监听分开。建议默认 `80:18088`，自定义示例 `8080:18088`。容器内业务监听、`-status-host` 和健康探测统一使用业务目标端口，例如 `http://localhost:18088/api/health`。管理端口 80 不参加发布或健康探测。
- **按浏览器可见端口校验。** `gateway/main.go` 向 `gateway/internal/relay/lan.go` 的 `LANHandler`、`matchesListenerIP` 传递实际发布端口，调整 `-published-ip` 目前要求容器和宿主机端口相同的假设。`-site` 按发布端口生成。IP 和域名入口统一处理 HTTP 省略端口与显式 `:80`，自定义端口仍须精确匹配，禁止直接取消端口校验。
- [公网代理](../../../../cloud/backend/portal.go) 和 `cloud/backend/product.go` 在转发或改写前检查公网 HTTPS 来源。`gateway_auth.go`、`routes.go`、`app_registry.go` 同步处理局域网写入、GET Upgrade 握手和转发时的来源改写，保留访客分享范围。设备注册和隧道仍独立认证。
- 局域网入口和隧道业务入口均拒绝 `/internal/cloud/` 及带 `/space` 前缀的内部路由。应用挂载、通用代理和重定向都不能把用户请求送到管理监听器。业务 URL 和跳转中不泄露容器目标端口。
- `cloud/web/index.html`、`cloud/web/assets/ops.js` 和 `adminLogin` 固定安全提交方式，脚本失效时禁止带密码导航，按账号和来源限流。`/api/admin/` 单独核验 Cloud 管理员。成员、Platform 管理员和设备身份不能取得运维权限。

**验收**　扩展 `gateway/internal/relay/lan_test.go`，覆盖默认值、显式 `:80`、自定义及错误端口、健康探测与重定向。用真实 Docker 映射验证 IP、域名、写入和 WS。宿主机 80 已占用时明确提示自定义业务发布端口，不自动改用管理监听。内外网分别测试来源、无脚本提交、Cookie 隔离和管理权限。停掉 Cloud 仍可通过局域网登录和改密。

### SP02 Cloud 会话结构与成员隐私

**直接定义首版 Cloud 数据结构。** 同步调整[初始化 SQL](../../../../cloud/backend/internal/access/schema.sql) 和 [存储入口](../../../../cloud/backend/internal/access/store.go) 的 `Open`，让空库一次建成目标结构。直接调整 `remote_session`，复用随机主键 `id`，去掉 `local_user_id`、`local_session_ref`，不引入 `refresh_box`。只保留一套会话读写逻辑，无需并行表、历史回填或组织切换标志。

| 新增或调整的记录 | 关键约束 |
| --- | --- |
| 组织、设备绑定与注册授权 | 每组织最多一个活动绑定和一个待激活绑定。注册码摘要唯一，按绑定和用途核验，详见 [SP09](#sp09-按组织注册-gateway) |
| 邀请和管理操作结果 | 按组织、绑定和操作号保证结果唯一。原写入与取消互斥提交，查无记录也可先写入取消结果，清理邀请不得丢失取消记录。邀请按版本校验，保存验码摘要、可空限制及累计值。有效码只定位一家组织 |
| 浏览器授权 | 组织、绑定、随机授权编号、凭据摘要、来源版本和状态独立保存。清理或更换邀请不删除授权 |
| 添加确认与 `login_attempt` | 两个用途分开。前者处理浏览器重复确认，后者关联授权、原绑定和唯一有效的登录尝试 |
| 公网会话 | 每次登录生成独立随机编号，关联本组织的授权与绑定。按请求校验秘密凭据，编号仅供核对。支持按授权批量撤销和按组织统计 |

- 调整 `cloud/backend/product.go` 的 `adminState`、`adminSessions`、清理逻辑，核对 `cloud/backend/admin_metrics.go` 与 `cloud/web/assets/space.js`。去除成员 ID 和按人统计，保留按组织的有效会话数、时间、编号和状态。同步调整相关查询、索引、关联表和过期清理逻辑。
- 核查 `cloud/backend/request_log_dev.go`、`gateway/internal/relay/dev_http_log.go`、代理、审计及错误采样。使用合成标记核对数据库、缓存和日志，排除成员资料、本地会话 ID、密码、凭据、完整邀请和正文。

**独立验收**　从隔离空库初始化，使用测试数据读写邀请、授权和会话。验证版本冲突、事务回滚、重复操作、取消与原写入并发、重启后结果一致、组织隔离和敏感字段排除。无需先完成真实公网登录。SP05 联验首次登录，SP07 和 J01 再核对撤销、断流与重启后的业务行为。

### SP09 按组织注册 Gateway

**P0，依赖 SP02。** 按 [D15](p1-gateway.md#d15-安装与标识预检) 与 [D18](p1-gateway.md#d18-更换出口) 调整首次安装和换机。开发阶段直接更新空库初始化及协议，不提供双版本兑换。

1. **Cloud 数据和接口。** `cloud/backend/internal/access/schema.sql`、`store.go` 移除独立的 `gateway_identifier` 及其唯一索引，保留组织下活动和待注册绑定的条件唯一索引、前任校验与历史。注册码摘要唯一。修改 `Issue`、`Redeem`、核对与取消、组织状态查询、审计和断流。按组织统一加锁，处理重发、并发、停用及旧凭证迟到。
2. **注册协议。** 同步 `shared` 的设备请求结构、`cloud/backend/product.go`、`gateway/internal/enrollment/enroll.go`。首次兑换根据注册码定位，成功及持有凭证后的核对都返回相同组织标识、绑定 ID、凭证 ID。区分首次或换机的激活与原绑定换证，拒绝用途混用。恢复未确认结果后再写正式身份。握手和管理流从有效凭证解析归属，不能按相同组织标识复用旧绑定的权限。
3. **管理页面。** `cloud/web` 将“组织与出口”收进“组织管理”。组织详情仅显示公网组织、注册与连接状态、最近错误及历史。首装签发，已注册时区分换证、吊销和重新注册。换机前说明旧授权与会话影响。移除独立出口输入、列表筛选及命名校验。
4. **Gateway 安装。** `gateway/main.go`、`gateway/deploy/entrypoint.sh`、Compose、环境模板及启动脚本从 `GATEWAY_CLOUD_URL` 推导三种传输的地址。删除正式接入的 `GATEWAY_CLOUD_ORG`、`GATEWAY_CLOUD_ID` 和单独 WSS 配置要求，保留身份卷、私有注册码文件、可选信任证书及纯内网模式。更新开发自动签发和集成测试，测试建组织的参数不能充当设备声明的归属。
5. **验证和交付。** 更新注册、轮换、重连单测和 `tests/access` 容器及浏览器用例。按[首次接入流程](rollout.md#首次接入流程) 验证，交付时同步 README、开发接口和操作手册。不得将设备密钥、明文注册码写入诊断输出。

### SP16 Cloud 仅管理公网组织

**P0，依赖 SP09 和 J04 契约。** 按[自动识别方案](platform-organization.md)改造，移除 SP09 保留的本地 ID。

1. `cloud/backend/internal/access/schema.sql` 更新开发空库版本，删除 `gateway_binding.local_org_id` 及相关约束。`store.go`、`product.go` 移除默认回填、签发、换机、查询和审计中的内网组织字段。清理 `cloud/web/index.html`、`assets/space.js` 及开发注册工具的输入、展示、参数和样例。
2. 注册协议增加只读预览、有效码检查和限流。兑换、恢复、轮换和隧道握手只使用公网归属与设备凭证。验证预览后重发、撤销、并发换机均不能绕过最终事务校验。
3. `cloud/backend/member.go`、`portal.go` 清除本地组织查询、转发头和对 `currentOrg.id` 的认证依赖。保留原尝试、绑定、会话及授权校验。拆分 `shared/tunnel/management.go` 隧道消息和内网请求，`internal/access/management.go` 从活动隧道取组织，按公网组织返回退役绑定分页，配套 PL10 核对。
4. 使用独特的测试组织 ID 检查表结构、管理页和接口、注册及隧道控制消息、错误和日志。覆盖嵌套字段、取消和恢复，禁止写入 ID 或其替代摘要。保留成员有权查看的工作台数据。

### SP17 Gateway 保存本机映射

**P0，依赖 SP16、PL09，与 PL10 联调。**

1. 在 `gateway/internal/enrollment` 和启动流程加入组织读取、预览、比对和本机待确认状态。确认期间保持内网服务可用。复用现有上游地址和私网 80，不增加用户配置项。旧版 Platform 先升级，缺少可信接口时暂停公网接入。
2. 把候选映射与凭证一并保护和原子提交。复用原候选处理断电、回执丢失和重试。启动、重连、上游切换及轮换复核原绑定。映射异常时阻止公网业务，保留内网及本地诊断，不能仅凭同名自动重建。
3. 在 `gateway/internal/relay/gateway_auth.go`、`routes.go`、`management.go` 校验内网组织，拒绝外部身份头影响选路，仅向固定 Platform 注入本地目标。按允许字段重建认证和管理消息，验证查询、取消、登出、长流及旧操作隔离。对两种业务入口和挂载路径封锁内部组织查询和配对端点。
4. 更新 `gateway/dev_registration.go`、启动脚本和 `tests/access`，删除手填本地 ID 的捷径。设备未注册、待确认、已注册但组织异常、隧道已连接和业务可用分开报告。

### SP03 Gateway 传递管理操作

**按 [J00 通信 C、服务认证 A](j00-management.md) 实现私网监听与隧道管理流。** [PL02](platform-work.md#pl02-组织权限与邀请管理) 是主动调用方。两端依靠 Docker 网络隔离。Gateway 限制可用操作、开流和传递响应，邀请生成、管理员权限及本地操作状态归 Platform。

**第一阶段先做只读查询。** 完成以下第 1–3 项和 `invitation.get`，与 PL02 进行[首次通信联调](implementation-plan.md#首次通信联调)。第二阶段再补齐其余管理操作。

1. **内部管理默认 80。** 在 `gateway/main.go` 和 `gateway/internal/relay/` 为状态、管理请求、按号查询建立独立监听和路由。通过 Compose 和启动入口接入与 PL02 约定的隔离网络，管理监听只绑定该网络上的容器地址，不使用 `0.0.0.0:80` 或 `[::]:80`，不发布到宿主机。确认 `aithru-space-gateway` 仅指向管理地址，必要时调整多网别名。无法确定管理地址时只停管理接口并提示配置问题。不增加服务密钥、凭证卷或签名校验。
2. **隧道协议。** 在 `shared/tunnel/` 定义管理流用途、允许动作、消息大小、独立并发限制与超时。在 [Gateway 建连](../../../../gateway/internal/relay/connect.go) 中按连接代次管理可用会话，确认 Cloud 已发布后才开放需转发到 Cloud 的管理调用。本机配对独立于隧道。按需通过 `Session.Open` 发送一项请求，读取结果后关闭流。心跳继续独占控制流，注册仍走原 HTTPS 接口。
3. **Cloud 接收。** 在 [Cloud 的 accept](../../../../cloud/backend/main.go) 完成认证和连接发布后，与心跳并行运行 `Session.Accept`，只接收已定义的管理流。仅在有真实设备绑定的产品模式启用。连接退出时取消对应处理，不增加公网 HTTP 路由，不使用普通业务代理。提交前复核设备、组织、绑定及当前连接代次。
4. **管理操作。** 在 `cloud/backend/internal/access/` 实现[操作清单](j00-management.md#管理流中的操作)。按操作号和内容核对重复请求，按预期版本防止并发重置。停用组织时即使尚无邀请也推进版本，防止迟到的首次发布在重新启用后生效。重置归零、停止添加和单独撤销授权遵循 [D04](p0-identity.md#重置和撤销)。
5. **取消待确认操作。** Gateway 负责转发 [`operation.cancel`](j00-management.md#取消待确认操作)。Cloud 从当前连接确定组织和绑定，按 `targetOperationId` 与原写入在同一个操作号上互斥提交。已提交就返回原结果，未提交则持久化“已取消”并拒绝迟到写入。重复取消和 `operation.get` 均能读到同一结果。查询本身不写入。

**第一阶段验收**　用模拟 Platform 验证协议，再用真实容器核对服务名、双 80 隔离、管理流和 Cloud 返回的“尚未创建邀请”。局域网、其他应用网络及普通业务流不能访问管理接口。即使未启用公网或管理网络不可用，内网工作台仍能启动。普通重连后管理查询可用。

**第二阶段验收**　并发运行心跳、下载和管理请求，单个流中断或超时不干扰其他流，也不代替主动取消。验证设备吊销、连接接替、并发重置、回执丢失和离线不补发。覆盖取消先于原写入、原写入先提交、同时到达、重复取消、取消回执丢失和重启后迟到写入。跨组织或跨绑定不能取消目标操作。Gateway 不轮询 Platform，也不维护管理操作队列。

### SP04 邀请确认与浏览器授权

**把邀请兑换为本浏览器的组织授权。** [Cloud 登录](../../../../cloud/backend/member.go)与 `product.go` 增加核对、确认、列表和移除操作，事务集中在 `cloud/backend/internal/access/`。

1. 页面预览不公开组织、不计次。Cloud 使用 `SameSite=Strict`，跨站打开链接时先加载无副作用的页面，再发同源请求复核当前登录和已添加组织，不能以首个导航缺少 Cookie 判定为新浏览器。三种方式经同一核对流程显示组织全称和标识。限制验证频率，无效邀请对外统一提示。避免原码进入访问日志、回跳目标或长期浏览器存储。
2. 用户确认时复查绑定、邀请版本、启用状态和已设置的限制。先让同一浏览器的多标签页复用已确认的短期浏览器上下文，再按浏览器和组织核对已有授权，在一个事务内完成授权和计数。原浏览器凭同一确认上下文可取回响应丢失前的成功结果。移除不退次数。
3. 每组织独立的授权 Cookie 使用 Cloud 保留命名空间，和账号登录分开。列表只由本次有效凭据得出。`portal.go` 的 `reservedCookie` 双向过滤。私人设备持久保留，临时使用不写长期凭据。移除当前组织须先确认退出。

**验收**　覆盖[四种限制组合](p0-identity.md#谁来发码)、多入口重复、同一新浏览器双标签首次并发只计一次、两机争最后一次、重置与确认并发、清除后重加。确认成功后未登录仍能选组织，无业务权限。

### SP05 公网登录与代理核验

**在整个代理链核验同一次登录。** 与 [PL01](platform-work.md#pl01-公网编号与本地会话关联) 一起联调。

| 改动位置 | 交付 |
| --- | --- |
| `cloud/backend/member.go` 的 `startLogin`、`memberLogin` | 只接受已验证的浏览器授权。密码和改密提交前核对尝试号、当前浏览器、组织、原绑定及在线出口。已有登录不得被静默替换。向 Platform 传本次登录的随机公网编号，在签发前再次核验并消费尝试。Cloud 落库失败时不发 Cookie，释放对应本地登录 |
| `memberMe`、`memberLogout`、`platformGet`、`sessionCommand` 及 `cloud/backend/portal.go` | 替换 `activeMember`、`boundPortalSession` 对本地标识的依赖。按公网会话编号、绑定与受保护句柄恢复、复核、退出。只分发当前登录的非秘密代次，旧页提交的代次不符时在转发前拒绝 |
| `gateway/internal/relay/gateway_auth.go`、`routes.go` | 调整 `matchesPortalBinding`、`loadSession`、`portalSession`、`verifiedSession`、`watchSession`、业务代理和活动上报。去掉对 `X-Space-Member-Id` 的依赖。清除浏览器自报的内部头，只有已认证的隧道可注入公网上下文，真实成员身份由 Platform 核验后供内网应用使用 |

**验收**　没有授权或旧表单已失效时，目标 Gateway 收到的密码请求为零。覆盖恢复、刷新、本人信息、改密、活动、业务、长连接复核和退出。切换后旧页不能按新身份写入。服务暂不可用保留有效 Cookie，未完成认证不能进入业务。

### SP06 组织列表与共享登录页

**让成员完成添加、登录与切换。** 修改 `cloud/web/index.html`、`cloud/web/assets/home.js`、`shared/loginpage/page.go`、[登录模板](../../../../shared/loginpage/login.html) 及 `shared/loginpage/login-assets/` 的 `login.js`、`messages.js`、`login.css`。第二阶段先交付添加页和浏览器组织列表，第三阶段接入 SP05 的登录、改密、恢复与切换，和 PL03 完成[首次业务联调](implementation-plan.md#首次业务联调)。

- 公网先恢复有效登录。未登录时按零家、一家、多家分别展示添加、该组织密码页、最近使用的组织列表。移除首页按组织名称或 ID 直接登录的路径，`?org=` 不能代替浏览器授权。二维码和链接打开同一确认页，提示用户在目标浏览器确认。手机扫码只添加到手机使用的浏览器。
- 已登录甲可以添加乙并留在甲。确认切换才退出甲，通知 [PL04](platform-work.md#pl04-工作台切换与写入保护) 清理旧工作台。提交携带原尝试号，换组织清空敏感输入。支持“退出并移除”和“仅本次使用”。后者在登录、续期和退出时均保留临时属性。
- 内网仍直接进入账号密码页。两端识别首次改密、错误、最终成功和临时离线。统一使用约定的登录步骤和错误码，验证多标签页切换、刷新与改密。

**验收**　桌面和手机分别完成三种添加路径。添加不自动登录，退出保留组织，私人设备重开可恢复，共用电脑退出不残留本次授权或登录。内网登录页不调用 Cloud。

### SP07 分级撤销与主动断流

**撤销后立即拒绝新请求，主动取消目标传输。**

- 扩展 `cloud/backend/internal/access/store.go` 的 `Change`、`product.go` 管理接口和 `cloud/web/assets/space.js`。运维按组织及完整编号复核目标，区分单次公网退出与“撤销授权并退出”，组合操作先显示添加时间和影响数量。单独撤销授权走 SP03。
- `cloud/backend/portal.go` 按公网会话登记请求与可取消资源。覆盖排队、普通响应、下载、SSE 和升级连接。登记后复核状态，堵住撤销与开流竞态。事务提交后通知取消、释放 `cloud/backend/main.go` 中的流名额，关闭时移除登记。定期复核兜底，不关闭其他人共用的设备隧道。
- 组织停用时使未完成的添加、邀请、登录尝试和公网会话失效。重新启用后只保留原组织、原绑定下仍有效的浏览器授权。普通断线和同绑定换证不按停用处理。

**验收**　两台公网浏览器加一个独立内网登录，并发撤销、登录和续期。分别记录从 Cloud 提交撤销到最后一次转发的耗时，目标为 5 秒内。单独撤销授权时原登录继续可用。验证旧邀请即使无限制也不随组织启用恢复。

## P1 成员体验与设备恢复

### SP08 错误处理与安全恢复

**恢复正确页面，避免重复写入。** `member.go`、`portal.go`、`gateway_auth.go` 和共享登录页按 [D10–D14](p1-experience.md) 统一入口错误格式，保留业务错误体和请求编号。区分认证未通过、权限不足、限流、临时故障和超时。改密被拒留在原步骤。以 [PL06](platform-work.md#pl06-登录回跳与前台活动) 约定的站内 GET 白名单一次性恢复页面。转发层不得重放可能已送达的写入，安全读取由一层负责恢复。

**验收**　按可控时间验证前台成功交互续期，默认滚动 30 天。后台轮询、健康检查和失败请求不续期。续期失败不能改变原业务结果。核对临时登录、业务 403 和登录 503。

### SP10 凭证轮换与取消

**核对轮换结果后再取消候选。** Cloud 增加受权的结果查询和取消，在同一组织内与兑换互斥。`gateway/main.go` 提供受控操作，`enroll.go` 沿用身份目录锁及 `.pending`。已生效则原子转正，未知则保留候选。仅在确认未生效、原授权已终止且原凭证仍有效时允许取消。覆盖响应丢失、并发兑换、重启、写盘失败和新凭证上线后旧凭证失效。

### SP11 组织暂停与连接接替

**Cloud 和 Gateway 按同一协议实现暂停与恢复。** `shared/tunnel/wire.go`、`cloud/backend/main.go` 及存储层 `Authenticate`、`Ready` 明确已验证设备的暂停状态。`gateway/internal/relay/connect.go` 和 `gateway/main.go` 用同一拨号循环低频复核、启用后重新认证。收到通用 `REJECT` 不推断停用，吊销、退役或证书错误停止重试。

数据库模式下普通抢占立即关闭旧连接。仅 [D20](p1-reliability.md#d20-正常连接切换) 核验通过的自动回切允许旧隧道继续处理在途请求。验证候选失败、旧 ACK 迟到、连续切换、旧连接释放及吊销。普通重连保留有效会话，停用再启用要求重新登录。静态模式的等待行为不能作为产品验收依据。

### SP12 应用路由与故障隔离

**按完整清单更新挂载。** 对接 [PL07](platform-work.md#pl07-应用登记与完整清单)，在 `gateway/internal/relay/app_registry.go`、`routes.go`、`module_assets.go` 一次更新路由、故障键、门户路径和模块缓存。完整批次中能确定 `appKey` 的地址错误或重复项仅该键 503，撤下返回 404，空列表撤下全部，无法判断归属或批次不完整时暂停全部应用转发。两端验证健康应用、恢复后缓存及旧地址新请求数为零。

### SP13 分层状态与诊断

**分层诊断。** `gateway/internal/relay/lan.go` 保留存活检查，结合 `connect.go`、应用发现、Cloud `adminState`、`admin_metrics.go` 和运维页面分别报告进程、认证、发现、隧道、业务及最近确认时间。发送 `READY_ACK` 后等待 Cloud 实际发布证据。分别模拟已应答未发布、认证不可用、发现失败和单应用异常。诊断细节只向受权管理端展示。

## P2 传输与文件

### SP14 传输优先级与回退

**按优先级自动回退。** 标准部署和开发脚本按 [D23](p2-capacity.md#d23-传输与心跳) 共用 HTTPS 的主机和端口号。每轮依次尝试 QUIC、TCP + TLS、WSS。网络不可达或共享 TCP 入口未协商出隧道 ALPN 时回退。保留专用地址和固定协议配置。验证仅 WSS、多端点、证书拒绝、暂停与静默断网，沿用现有心跳规则。

**高优先级协议自动回切。** 双方支持且使用自动模式时，每 60 秒按优先级探测更高的候选。连续 3 次成功后复用第三条探测连接完成接替。验证各候选独立计数、旧版本兼容、固定协议不探测、接替失败不影响原连接，以及在途请求自然结束后释放旧隧道。

### SP15 文件中转与资源释放

**测量文件中转并释放资源。** `portal.go`、`main.go`、`shared/tunnel/http.go` 和 Gateway 代理联动 SP07。按组织与传输类型统计流量、时长、重传量和并行小请求表现，排除文件名、路径和正文。与 [PL08](platform-work.md#pl08-文件恢复能力核对) 联调取消、断线、文件换版、撤销和隧道切换，验证上下游与流名额释放，不自动重传写入。

## 实现后的验证入口

| 入口 | 用途与需补范围 |
| --- | --- |
| `go test ./cloud/... ./gateway/... ./shared/...` | 状态转换、数据库并发、来源检查、Cookie 过滤、协议与连接释放。为新增事务补 PostgreSQL 集成用例 |
| `python3 tests/access/integration.py` | 真实 Cloud、Gateway、PostgreSQL 与模拟 Platform。同步首版协议样例，覆盖首次注册、添加、登录、撤销与拒绝降级 |
| `./tests/tunnel/run.sh` 和 `./tests/tunnel/run.sh --network` | 静态隧道与网络故障，验证传输行为。产品会话、组织暂停与撤销另做数据库模式测试 |
| [首次通信联调](implementation-plan.md#首次通信联调)与[首次业务联调](implementation-plan.md#首次业务联调) | 真实 Platform 先查询本组织邀请，再用限用一次的邀请验证手机添加、电脑被拒及手机登录 |
| J01、J02、J03 新增联调 | 用真实 Platform 和浏览器验证最终页面、本地会话、业务副作用、切换与恢复。记录实际时间和失败情况 |
