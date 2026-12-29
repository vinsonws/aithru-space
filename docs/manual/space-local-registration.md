# 本地运行 Space 并注册 Gateway

## 启动 Cloud 和测试数据库

在 macOS 或使用 glibc 的 Linux（arm64、x86_64）上准备 Go（版本见 [cloud/go.mod](../../cloud/go.mod)）、Python 3.9+、curl、支持 xz 的 tar 和 OpenSSL，用普通用户从仓库根目录启动 Cloud。

```sh
(cd cloud && ./scripts/run.sh dev)
```

首次启动会从 Maven Central 下载 [Zonky 的 PostgreSQL 测试包](https://github.com/zonkyio/embedded-postgres-binaries)，校验 SHA-256 后缓存在仓库的 `.cache/space-postgres/`。以后启动会复用该缓存。脚本使用 PostgreSQL 17.12、16 MB 共享缓冲区和 32 个连接槽，无需预装 PostgreSQL 服务或 Docker。

默认入口是 [本地 Space](https://localhost:18443/)。脚本启动独立的 PostgreSQL 集群，数据库名为 `space_test`，仅在权限受限的 Unix socket 上监听。数据和证书位于 `.cache/space-dev/`，重启后沿用。浏览器本地预览需接受该测试证书或将其配置为本地测试信任。按 Ctrl-C 停止这次启动的 Cloud 和测试集群。可用 `SPACE_DEV_DIR` 和 `SPACE_DEV_PORT` 更改本地数据目录和端口。

终端显示测试数据库和 HTTPS 监听状态。访问页面或 API 时会记录请求方法、路由、状态码和耗时。按 Ctrl-C 后，终端会显示 Cloud 和 PostgreSQL 的关闭结果。PostgreSQL 运行日志位于数据目录中的 `postgres.log`。

打开页脚的“Cloud 管理员登录”或 [管理员登录](https://localhost:18443/admin/login)。开发模式会预填账号 `admin` 和密码 `123456`，点击“进入运维后台”即可。已有测试库在启动时也会更新该账号的密码。普通成员在组织登录页使用自己组织的 Aithru 账号。

## 官网演示与预约

首页的三个示例和「平台与应用」可免登录查看。点示例下的来源即可跳转到相应实拍。看图时，鼠标停在实拍上或用 Tab 键进入轮播可暂停自动播放。使用方向键切换画面，手机可左右滑动。右上角「登录我的 Aithru」进入组织登录。

访客在「预约演示」填写工作邮箱并提交后，Cloud 将预约保存到本地数据库。管理员可从后台侧栏或「运行总览」的快捷操作打开[演示预约列表](#演示预约)。请由团队通过工作邮箱联系访客确认时间。系统不自动发送邮件或创建日程。

## 开发模式自动注册

在仓库根目录运行 `./gateway/scripts/run.sh dev`。默认连接本机开发 Cloud（端口 18443），联调时默认使用本地短标识，纯注册测试默认使用 `devorg`。每次启动会申请一次性注册码，生成新的 Gateway 出口和设备凭证；新出口注册成功时接替同一组织的旧出口，原绑定下的成员需要重新添加组织并登录。同一进程内的断线重连沿用本次身份。

本机开发默认只允许回环地址直接查询组织。联调时将 `GATEWAY_PLATFORM_API_URL` 设为本机后端地址，避免通过前端代理查询。正式 Docker 部署使用管理网络专用别名。

本机联调管理功能时，为 Gateway 进程设置 `GATEWAY_MANAGEMENT_HOST=127.0.0.1:18089`，为 Platform 进程设置 `AITHRU_SPACE_GATEWAY=http://127.0.0.1:18089`。这组地址仅供两端在同一受信开发机运行。若本机 80 不可用，设置 `SPACE_GATEWAY_DEV_PORT=18088` 并在浏览器地址中加上该端口。正式容器使用独立网络，无需配置管理地址。

联调成员登录时，将 `-org` 设为公网组织登录标识，用 `platform=` 指向 Gateway 可达、同时提供 `/apps` 网页和 API 的套件 Web 入口。例如：

```sh
./gateway/scripts/run.sh dev -org east platform=http://127.0.0.1:18080
```

**局域网登录。** 局域网用户打开 `http://Gateway的内网IP/`。未登录或会话过期时，Gateway 跳转到自己提供的 `/space/login`。使用本地 Platform 成员账号登录后进入 `/space`，再打开 Platform 工作台 `/space/apps`。已有有效会话时，根路径直接跳转到 `/space`。Cloud 离线时仍可登录。开发进程默认监听所有接口；需要指定端口时设置 `SPACE_GATEWAY_DEV_PORT`。通过 `GET /api/health` 可在本机或内网工作台地址检查 Gateway 自身是否运行，无需登录。工作台客户端可用 `GET /api/auth/session` 查询当前网关会话。

配置了 Platform 上游时，Gateway 会在启动时请求该地址下的 `/api/system/bootstrap/status`。接口须在 3 秒内返回 HTTP 200 并确认 Platform 已完成初始化。检查失败时，终端显示原因，启动在注册出口前结束。

打开 [Cloud 组织登录页](https://localhost:18443/login)，按[分发邀请与登录](#分发邀请与登录)先添加组织。使用该 Platform 组织中已有成员的账号和密码。接入已有 Platform 时先升级服务，保留原库和密钥。Gateway 自动读取原组织。Cloud 的组织标识允许 1 至 63 个小写字母、数字、下划线或连字符，首字符为字母或数字。

Cloud 和 Gateway 可以按任意顺序启动。若更改 Cloud 的 `SPACE_DEV_PORT` 或 `SPACE_DEV_DIR`，启动 Gateway 时使用相同设置。默认先尝试 QUIC。联调单一协议时可用 `./gateway/scripts/run.sh dev -transport tcp`，也可将 `tcp` 换成 `quic` 或 `wss`。终端显示 `online transport=quic`、`online transport=tcp` 或 `online transport=wss` 后，可在 Cloud 管理后台按 org 查看活动出口。停止 Gateway 后，注册历史保留在测试数据库。

开发终端会显示 Platform 就绪检查的地址和耗时、公网组织标识、注册码签发、设备身份就绪及隧道连接结果。业务请求会记录服务名、方法、上游状态码及收到响应头的耗时。按 Ctrl-C 后，可在终端看到关闭活动隧道、清理临时身份、关闭监听器的结果，以及本次运行时长。

普通构建会记录监听地址、设备身份就绪、隧道上线及异常断开。候选协议全部连接失败时，每轮输出一条摘要，包含最后一次错误和下次重试时间。收到停止信号和进程退出时各记录一条，退出行包含运行时长。逐次拨号、逐请求的上游日志及正常清理细节只在开发构建中输出。

## 验证子系统自动挂载

Gateway 通过 `GATEWAY_PLATFORM_WEB_URL` 访问工作台。开发模式默认使用内网端口 `80`。Cloud 在工作台路径前加上 `/o/{orgCode}`，通过已认证的隧道访问相同的上游。

| 浏览器路径示例 | 匹配服务 | 上游收到的路径 |
| --- | --- | --- |
| `/space/login`（内网） | Gateway | Gateway 直接返回登录表单 |
| `/space/_apps/drive/files?folder=1` | Drive | `/files?folder=1` |
| `/space/_apps/agent/chat` | Agent | `/chat` |
| `/o/east/space/_apps/agent/chat`（公网） | Agent | `/chat` |

站点配置只需指定 Platform Web 入口。子系统在自身部署环境提供 `AITHRU_APP_ENDPOINT`，由 SDK 登记。升级时先从 Gateway 网络查询 Platform 后端的 `GET /api/internal/gateway/apps`，核对所有应发布的 appKey 和地址。格式示例为 `{"apps":[{"appKey":"drive","endpoint":"http://drive-frontend:80"}]}`。

Gateway 每五秒读取完整列表，并将符合条件的应用发布到相同的 LAN 和 Cloud 挂载。新请求从下一次成功刷新起使用新地址。已撤下的挂载返回 404，查询失败期间返回 503。子系统的真实地址只供私网使用。

Platform 的 Web 入口用于页面转发。登录、会话恢复、校验和活动续期由 Gateway 调用 Platform 后端的 `/api/internal/gateway` 接口，用户仍使用自己的 Platform 账号登录。Compose 默认通过共享 Docker 网络访问 `http://aithru-platform:80`。开发模式默认使用 `platform` 路由的上游地址；如果该地址是屏蔽内部接口的 Web 入口，需要给 Gateway 设置 `GATEWAY_PLATFORM_API_URL`，指向它能通过受信内网访问的后端。

子系统挂载自动剥离 `/_apps/{appKey}`，保留应用内路径和查询参数。子系统前端的资源地址、API 和 WebSocket 地址也应使用各自的对外前缀。经同一个 IP 和端口发布的前端共享浏览器来源，适用于互相信任的子系统。

开发时可用 `platform=URL` 覆盖工作台地址。仅测试设备注册时，运行 `GATEWAY_PLATFORM_WEB_URL='' ./gateway/scripts/run.sh dev`，此时默认仅在回环地址提供健康检查接口。直接运行二进制时，可设置 `GATEWAY_PLATFORM_WEB_URL`，用 `-listen :80` 开启内网入口。

## 手动授权和持久身份注册

每个组织只有一个 Gateway。**首次接入只给 Gateway 提供 Cloud 地址和设备注册码。** 不需要手填组织标识、设备名称、WSS 地址或本地组织 ID。不要把设备注册码发给成员。

1. 登录 Cloud 管理后台，打开“组织管理”并创建或选择组织。点击“生成 Gateway 注册码”。建议沿用 Platform 的短标识。无需查询或填写内部组织 ID。核对后生成，注册码仅显示一次，15 分钟内有效。
2. 在 `gateway/deploy/compose/.env` 填写 `GATEWAY_CLOUD_URL=https://space.example.com`，或使用实际 HTTPS 地址，如 `https://192.168.1.29`。只填来源，非默认端口需保留。自签环境先核对公开证书及 IP 或域名，保存到同目录的 `state/ca.pem`。不要复制 Cloud 私钥。
3. 在 Gateway 主机的仓库根目录执行以下 Bash 命令，输入时不会回显注册码。若身份目录由 Docker 建立且归 root 所有，请使用目录所有者权限写入，保持文件私有。自定义 `GATEWAY_STATE_DIR` 时用实际目录替换下例路径。

   ```bash
   state=gateway/deploy/compose/state
   mkdir -p -m 700 "$state"
   (
     set -e
     umask 077
     read -rs -p 'Gateway 注册码: ' code
     printf '\n'
     test -n "$code"
     tmp=$(mktemp "$state/.code.XXXXXXXX")
     printf '%s\n' "$code" > "$tmp"
     mv "$tmp" "$state/registration-code"
   ) && ./gateway/scripts/run.sh up
   ```

4. Gateway 自动识别唯一有效的本地组织。首次接入且短标识一致时自动完成。若两边标识不同或在正式环境重新注册，组织管理员从局域网登录 Platform，打开“管理中心 → 公网访问”，核对本地组织、Cloud 地址及公网标识后点击“确认接入”。选错时点击“取消接入”，由 Cloud 管理员撤销错误注册码后重新签发。换机前先确认旧授权、邀请和公网登录将失效。
5. 在 Cloud 组织详情刷新，确认目标组织和 Gateway 在线。Gateway 的 `Device identity ready` 表示已登记，`online transport=` 后显示实际连接协议。再到 Platform 的“Space 网关”（旧版为“公网访问”）确认管理查询和应用发现。局域网健康检查通过不代表公网已连通。
6. Gateway 自动清理已兑换的注册码。只读挂载需手动移除原码。保留整个私有目录，包括 `identity.json` 及未确认时的 `identity.json.pending`，重启复用设备凭证。不要把目录复制给其他组织，或用更改地址的方式切换 Cloud。

直接运行正式二进制时，等价接入参数为 `-cloud-url https://space.example.com -identity-file state/identity.json -registration-code-file state/registration-code`，首次成功后去掉注册码文件参数。省略 `-identity-file` 时正式二进制把身份保存在当前目录下的 `.cache/space-gateway/identity.json`。自签部署加 `-ca state/ca.pem`。开发模式的 `-org` 只用于测试后台签发。

### 隧道连接与回退

默认只需配置 `GATEWAY_CLOUD_URL`。例如使用 `https://space.example.com:8443` 时，三种协议都访问 `space.example.com` 的 8443 端口。省略端口时使用 443。

| 顺序 | 协议 | 入口要求 |
| --- | --- | --- |
| 1 | QUIC | 防火墙允许 Gateway 访问 Cloud 的同号 UDP 端口 |
| 2 | TCP + TLS | 直连 Cloud 或通过四层代理透传 TLS，握手时协商 ALPN `aithru-tunnel/1` |
| 3 | WSS | HTTPS 入口允许 `/tunnel` 升级 WebSocket |

每轮按表中顺序尝试。网络超时、端口不通或共享 TCP 入口不支持隧道 ALPN 时自动尝试下一种协议。每种协议的拨号与隧道握手共用 5 秒，三种都不可达时按退避间隔重试。证书校验失败或设备凭证被拒时停止连接，组织暂停时每 30 秒复核。活动隧道断开时，立即按优先级重连。

**网络恢复后会自动回切。** 在自动模式下，Gateway 每 60 秒探测一次优先级更高的协议。使用 WSS 时依次探测 QUIC 和 TCP + TLS，使用 TCP + TLS 时只探测 QUIC。每种协议独立计数，连续成功 3 次后切换。某次探测失败，只清零该协议的计数，原隧道继续服务。

回切后，新请求走新隧道。正在进行的下载、事件流和 WebSocket 继续使用原隧道，最后一个请求结束后才释放它。原网络实际中断、设备被替换、凭证吊销或组织停用时，相关连接仍可能结束。

使用 Docker Compose 时，先更新 Cloud，再更新 Gateway，保留原有身份目录。自动回切需要两端都支持。旧版本配套时，健康的隧道保持当前协议，断线后重新选择。Cloud 同时占用同号 TCP 和 UDP 端口。若公网入口由反向代理接管，确认宿主机端口空闲并分别设置转发。只有 HTTPS 反向代理时，保留公网 Host，允许 WebSocket 升级即可使用 WSS。

- Cloud 有独立端点时，在 Gateway 的 `.env` 中用 `GATEWAY_CLOUD_QUIC` 或 `GATEWAY_CLOUD_TCP` 覆盖对应地址，格式为 `主机:端口`。只使用受信的 Cloud 地址，证书须覆盖对应主机。
- 默认 `GATEWAY_CLOUD_TRANSPORT=auto`。已知网络只允许 WSS 时可设为 `wss` 跳过前两次尝试。也可固定为 `quic` 或 `tcp`。固定协议后不再自动回退或探测其他协议。改动后重新运行 `./gateway/scripts/run.sh up`。
- 从内网进入 Platform 的“管理中心 → Space 网关 → 连接诊断 → 网关进程”，核对“已配置协议”和“当前协议”。也可刷新 Cloud 的组织详情，查看“当前 Gateway”。从 WSS 切回 QUIC 时，Gateway 日志会出现 `Cloud tunnel upgraded from=wss to=quic`。

## 已有 Platform 升级

1. 备份并验证原 Platform 数据库，保留原安装配置及加密密钥。先用最新配套 Platform 镜像和 Compose 模板启动，Flyway 在原库上升级到 V24。检查原组织、成员和内网登录，切勿再次初始化。未升级的旧服务不能直接接入。
2. 确认 Platform 已建立 `aithru-space-management` 隔离网络，再按上节配置新版 Gateway。公网接入要求配套版本的 Cloud 和 Gateway。Cloud 单独准备空库，旧开发设备使用新身份目录和新注册码，原卷留作备份。不要清空 Platform 库。
3. 组织不可用、存在多个有效组织或 ID 与已保存映射不符时，公网暂停。检查上游、管理网络及原身份目录，恢复原组织后自动重连。确需更换组织或无法找回映射时，使用“重新注册 Gateway”，不得手工修改身份文件。确认超时或更换注册码后重新启动 Gateway。
4. 如需回退，先关闭新公网入口，按备份恢复配套的 Platform 版本和数据库，复验原账号与业务。切换已提交时旧设备无法重新上线。

## 独立启动局域网入口

已有 Platform 业务网络和基础设施网络时，可直接执行 `./gateway/scripts/run.sh up`。脚本检查 `aithru-space-management` 是否为 Docker 内部网络。网络缺失或属性不符时，脚本只加载基础配置并提示未启用管理监听。组织管理员届时无法通过工作台发码。补齐管理网络后重新执行同一命令即可。

直接使用 Compose 时，基础文件为 `gateway/deploy/compose/docker-compose.yml`。启用管理功能需同时用第二个 `-f` 指定同目录下的 `docker-compose.management.yml`。管理端口只绑定专用网络的地址，不能映射到宿主机。

## 分发邀请与登录

1. 先启动 Platform，再启动 Gateway。Compose 的 `aithru-space-management` 网络只连接这两个容器。Platform 调用 `http://aithru-space-gateway`，容器端口 80 不发布。局域网默认访问宿主机 80，转到容器 18088。调整 `GATEWAY_HTTP_PORT` 只改变业务入口。Platform 在管理网络使用专用别名 `aithru-space-platform`。Gateway 会核对它的来源地址。不要接入其他容器。新建部署中 Platform 自身的宿主机映射默认仅监听 `127.0.0.1:18080`，已有环境文件中的显式设置仍优先。
2. 组织管理员从局域网登录工作台，打开管理中心的“公网访问”。确认出口在线，设置截止时间和可成功添加的次数。任一项留空表示该项无限制。生成后可复制添加码或链接，也可下载二维码。邀请可被转发，建议按实际人数和使用时间设置限制。
3. 手机用系统相机扫描二维码，在打算长期使用的浏览器打开。电脑可直接打开链接，或在 `/login` 输入添加码。核对组织名称和标识，再点“确认添加”。链接预览不会计次。三种方式共用同一计数器。二维码只添加到打开链接的浏览器。
4. 输入本地账号和密码。首次登录如需改密，按页面提示设置新密码。日常只需选已添加组织。只有一家时直接显示账号输入框。共享设备在确认添加前勾选“仅本次使用”，用完主动退出。
5. 从工作台账号菜单选择“添加或切换组织”。添加其他组织可保留当前登录。确认切换前保存未提交内容，所有标签页共用当前登录。普通退出保留已添加组织，移除后再次访问需重新添加。

添加成功后如果网络中断，请在五分钟内刷新原标签页。页面只找回这次已经完成的添加，不会重新消耗次数。共用设备建议在确认添加前选择临时使用。密码输入有误或要求首次改密时仍可改选临时登录。临时选择不受五分钟添加确认期限影响。原先已保存的组织会保留。退出时若提示本地撤销未确认，公网访问已终止，请联系内网管理员核对本地会话。

密码错误时页面保留账号并清空密码。频率受限时请等倒计时结束再提交。服务异常时可将页面显示的请求编号提供给管理员。若登录过程中断，请刷新页面。上次公网登录已完成而凭证未送达时，确认结束那次公网登录后再登录。若另一页已经切换账号，请核对刷新后的账号后再操作。

管理员可让成员在组织列表核对浏览器编号和添加日期。短编号只用于查找，重名时请对照添加时间和完整记录。若设备丢失，还需核查该浏览器已建立的会话。

**邀请失效和待确认操作**

停止添加或重置使旧码、二维码、链接同时失效，已添加的浏览器不受影响。只撤销某份浏览器授权会阻止后续登录，当前会话需另行撤销。若邀请已泄漏，先停止或重置。管理操作无回执时，点击“核对结果”或“取消待确认操作”。取消成功后原操作不再执行。如果原操作已经提交，页面会显示原结果。离线期间仍显示原操作号和出口，恢复连接后可核对原结果。其他出口的记录单独显示。已确认退役的出口会归档未决操作。进入页面、手动刷新、回到标签页或浏览器恢复联网时会按原操作号查询结果。页面不会自动重发管理写入。

每次复制添加码、链接或下载二维码时都会重新核对邀请。状态已变化时请确认最新邀请再分发。

重置邀请时会带回原有时间和次数限制，请核对确认框中的截止时间与次数。原码无法解密时仍可停止或重置邀请。进入 Gateway 详情可分别查看隧道、认证、应用发现及最近业务成功时间。空白时间表示进程启动后还未观察到相应事件。

## 公网工作台与分享链接

浏览器地址栏中的 `/o/east/` 表示公网组织 `east`。请以 Cloud 的组织标识为准，内网短标识可能不同。

| 入口 | 示例地址 |
| --- | --- |
| 公网工作台 | `https://space.ailink.work/o/east/space/apps` |
| 公网对话分享 | `https://space.ailink.work/o/east/space/apps/agent/shared/threads/123` |
| 本机开发 Cloud | `https://localhost:18443/o/east/space/apps` |
| 内网工作台 | `http://<Gateway 内网 IP>/space/apps` |

要通过外网分享，请在公网工作台打开资源，设置分享范围并复制链接。内网复制的链接继续使用内网地址。两种入口使用同一份分享设置，有效期、撤销和可执行的操作都以应用当前的权限为准。

- **允许匿名查看**　收件人打开链接即可查看，无需先添加组织或登录。
- **需要提取码**　将提取码与链接分开发给收件人。收件人在分享页输入提取码，验证通过后查看。提取码只用于这份分享，不能用来添加组织。
- **需要成员权限**　收件人可在分享页点“登录”，使用目标组织账号登录后回到原资源。尚未添加该组织时需向管理员获取邀请。已登录其他组织时，打开分享链接会保留原登录，主动登录目标组织时才会提示切换。

**升级顺序**　先更新 Platform 及相关子应用前端，再更新 Gateway，最后更新 Cloud。旧版 Gateway 会拒绝公网访客的分享请求。保留原有 Gateway 身份、组织和数据库。反向代理将完整路径和 Host 交给 Cloud，支持 WebSocket Upgrade。`SPACE_PUBLIC_URL` 仍只填 HTTPS 来源，例如 `https://space.ailink.work`。升级后刷新已打开的工作台。旧的 `/space/apps` 书签会转到当前组织。旧公网分享链接没有组织标识，需要分享者重新复制。

Cloud 管理页面与各组织的工作台共享浏览器来源。组织路径无法隔离不同组织的浏览器脚本。仅接入可信的 Gateway、Platform 和子应用。访客请求不会向上游发送浏览器 Cookie，访客响应也不能写入 Cookie。

## 换出口、轮换与撤销

- **重新注册 Gateway**　换机或丢失身份时，在原组织详情点击“重新注册 Gateway”，使用新的独立身份目录。签发后至新设备兑换成功前，旧设备继续服务。兑换成功后旧设备断开，原邀请、浏览器授权和公网会话失效。待新隧道上线并重新生成邀请后，成员需重新添加组织并登录。内网账号和组织不变。
- **轮换凭证**　仍持有有效原凭证时点击“轮换凭证”，将新码放入原身份目录的 `registration-code` 并重启 Gateway。新凭证上线后旧凭证立即失效，最长过渡十分钟。轮换保留绑定和有效浏览器授权。原凭证已被吊销且没有其他可用凭证时，请重新注册。
- **撤销注册码**：在尚未兑换的授权旁点击“撤销注册码”。注册码有效期为十五分钟，限单次使用。
- **吊销凭证**：在凭证旁点击“吊销凭证”并确认目标组织。Cloud 关闭使用该凭证的连接，并拒绝后续握手。
- **停用组织**：停用后中断公网接入，撤销该组织的公网会话、未完成登录和未使用授权。重新启用后设备等待下一次复核并重新认证。原绑定下仍有效的浏览器授权保留，用户需重新登录，旧邀请不会恢复。可在“接入记录”查看审批、兑换、上线、断线及撤销事件。

首次注册尚无正式身份时，如果授权过期或填错，可重新签发目标组织的注册码后重新启动。保留挂起文件，Gateway 会复用同一候选身份。

同一出口换证中断时保留身份文件、原注册码和 `.pending`。常规重启使用同一目录核对候选。需要放弃未完成的轮换时，先在 Cloud 撤销原注册码或等其到期。停止原进程，沿用相同注册参数追加 `-cancel-rotation <候选凭证ID>`。候选已生效时按已生效处理，结果不明时保留文件。不要手工删除候选文件。

使用 Compose 时，将环境文件中的 `GATEWAY_CANCEL_ROTATION` 临时设为 `identity.json.pending` 中的 `ID`，然后运行启动脚本。核对完成后清空该变量并再次启动。请勿公开文件中的 `Secret`。

## 后台日常管理

进入 Cloud 管理中心后，从左侧导航切换页面。点侧栏右上角的图标收起导航，点左上角的展开按钮或 AT 图标重新展开。手机上点左上角选择页面。从右上角的「管」菜单可退出登录。

在「用户活动」和「接入记录」中，点组织名称可按名称或标识搜索。筛选菜单内的对勾表示当前选项。可以用上下方向键移动，按 Enter 选中，按 Esc 取消。

「运行总览」显示在线组织与组织总数、在线 Gateway 数、上线和断开次数。点右上角的「近 7 天」或「近 30 天」，切换按北京时间自然日统计的次数和连接趋势。将鼠标移到折线上，或聚焦图表后按左右方向键，可查看每日次数。点击更新时间旁的刷新按钮重新读取数据。

松绿色实线和圆点表示上线，陶橙色虚线和方点表示断开。数值相同的日期会显示方框套圆点。点击图例的「上线」或「断开」会淡化另一条曲线，再点一次恢复。组织详情的连接趋势也支持这一操作。

在「组织状态」中，把鼠标移到环图扇区或对应的图例上，环图中心会显示状态和组织数量。也可以用 Tab 键聚焦图例后按方向键切换状态，按 Esc 恢复总数。

「近 24 小时」始终从当前时刻向前计算。接入事件包括上线、断开和首次注册，包含已退役入口在统计窗口内的记录。「组织用量」显示当前活跃公网会话和有效浏览器授权，可按任一项排序。点击组织名称或「需要关注的组织」中的一行打开详情。

在“组织管理”搜索组织名称、组织标识或 Cloud 组织 ID，可按状态筛选。点击组织打开独立页面 `/admin/orgs/<org>`。页面展示当前 Gateway、待激活和历史注册。注册码失效时重新签发，重发会撤销同一用途的未用旧码。

组织详情页头显示组织名称和启用状态。下方可查看组织标识、复制 Cloud 组织 ID，并核对 Gateway 最近接入时间。「当前 Gateway」显示连接状态和在线时使用的隧道协议。组织处于启用状态时，Gateway 仍可能离线。Cloud 异常停止时可能没有断开记录，当前在线状态以实际隧道为准。

近 7 天连接趋势和最近接入记录仅显示当前组织的数据。点击“全部记录”查看该组织的完整接入记录。下方有四个页签。

- **Gateway 管理**　可查看当前凭证、待激活的注册和历史注册。展开“绑定时间记录”可核对创建、启用、退役时间和近 24 小时的上线与断开次数。点击对应绑定的“查看接入记录”追溯签发、注册、上下线和凭证操作。
- **公网会话**　也可点击顶部的公网会话数进入。核对会话编号、浏览器授权编号和期限后，可单独撤销一次公网登录，或确认添加时间及影响数量后选择“撤销授权并退出”。内网登录由 Platform 管理员在成员页单独撤销。
- **流量统计**　按隧道协议查看 Cloud 本次运行期间的请求数、传输中请求数、上下行流量、范围请求数和中断次数。Cloud 重启后重新计数。
- **组织设置**　可停用或启用组织。点击“修改组织名称”或页首的铅笔图标更新 Cloud 显示名称。已添加组织保留原标识，已有内网组织映射继续生效。

### 用户活动

选择组织后，顶部显示有效公网会话数、这些会话关联的浏览器授权数、临时会话数和 1 小时内到期的会话数。同一份浏览器授权可能关联多次登录。筛选列表不改变顶部统计，点刷新可更新统计和列表。

- **公网会话**　输入会话编号或浏览器授权编号的一部分，按常规会话、临时会话或 1 小时内到期筛选。临时会话指使用临时登录 Cookie 的会话。点“管理会话”进入该组织的公网会话页签，核对编号后可撤销会话或授权。
- **组织活动**　显示所选组织最近的 50 条记录。点“全部接入记录”保留组织范围，继续查看更早的操作。
- **内网用户**　内网设备活动由组织内的 Gateway 管理，Cloud 暂无设备访问明细。

### 接入记录

在“接入记录”选择组织，或从组织详情打开某次注册的记录。顶部汇总当前范围内近 24 小时的记录，分别列出 Gateway 上线、断开、注册与凭证、管理操作的次数。下方可以按事件分类和时间范围筛选明细，顶部汇总保持近 24 小时的口径。

“Gateway 连接”包含上线和断开。“注册与凭证”包含注册码签发、兑换、轮换和撤销等事件。“管理操作”包含组织变更、会话和授权撤销等操作。每行列出时间、组织、事件、操作者和操作对象。每次最多显示 50 条，点击“加载更早记录”继续追溯。

### 演示预约

在侧栏点「演示预约」，按提交时间从新到旧查看访客的称呼、工作邮箱和想了解的内容。点邮箱旁的复制按钮可复制地址。列表每次加载 50 条，点「加载更早预约」继续查看。点右上角的刷新按钮回到最新预约。

## 首次部署 Cloud

### 使用 Docker Compose

在公网主机使用单个 Cloud 实例。安装 Docker Engine 和带有 `config --environment`、`up --wait` 的 Compose 插件。构建需要仓库的 `cloud/` 和 `shared/`。官网、演示预约、组织登录页、运维后台、注册接口及三种隧道服务随正式镜像一起发布。没有 Gateway 在线时也能登录后台、建组织、签发注册码。组织成员登录和进入工作台需要对应的 Gateway 连通内网 Platform。

1. 在仓库根目录执行以下命令。已有环境文件时保留原文件和密码。

   ```sh
   cp -n cloud/deploy/compose/.env.example cloud/deploy/compose/.env
   chmod 600 cloud/deploy/compose/.env
   mkdir -p cloud/deploy/compose/tls
   ```

2. 在 `cloud/deploy/compose/.env` 设置以下参数。建议用密码管理器分别生成两个随机密码。值包含 `$` 或 `#` 时用单引号包围。环境文件只保存在部署机上。

   | 参数 | 如何设置 |
   | --- | --- |
   | `SPACE_PUBLIC_URL` | 浏览器使用的 HTTPS 来源，如 `https://space.example.com`。不要带路径。非标准公网端口要写在来源中 |
   | `CLOUD_HTTPS_PORT`、`CLOUD_BIND_ADDRESS` | 默认在宿主机 `0.0.0.0:443` 发布 TCP 和 UDP，分别转到容器的 TCP 和 UDP 8443。若由本机反向代理对外提供入口，可绑定 `127.0.0.1` 和空闲端口。见[隧道连接与回退](#隧道连接与回退) |
   | `SPACE_ADMIN_LOGIN`、`SPACE_ADMIN_PASSWORD` | 首次初始化的 Cloud 管理员，默认账号 `admin`，密码 12–72 字节。正式版没有默认密码。已有账号时修改环境变量不会重置密码 |
   | `CLOUD_DB_PASSWORD` | 内置数据库必填。首次初始化后继续保留。只改环境文件无法修改已建库的密码 |
   | `SPACE_DATABASE_URL` | 可选。填写容器可达的外部 PostgreSQL 连接串后，脚本只部署 Cloud。首次用有建表权限的独立空库，无需设置 `CLOUD_DB_PASSWORD`。切换数据库前先用旧配置执行 `down`，数据不会自动转移 |
   | `CLOUD_TLS_DIR` | 默认为 `cloud/deploy/compose/tls/`。相对路径均以 Compose 目录为准。只读挂载整个目录，容器需能读取证书和私钥 |

3. 在证书目录放置与公网域名匹配的证书链 `fullchain.pem` 和私钥 `privkey.pem`。容器以 UID、GID 65532 运行。以下为普通 Linux Docker 主机的权限示例。证书更新时同步替换两份文件并保持权限。若使用证书工具的符号链接，确保目标也在挂载目录中。

   ```sh
   sudo chgrp 65532 cloud/deploy/compose/tls cloud/deploy/compose/tls/*.pem
   sudo chmod 750 cloud/deploy/compose/tls
   sudo chmod 640 cloud/deploy/compose/tls/*.pem
   ./cloud/scripts/run.sh up
   ```

4. 脚本构建正式镜像、后台启动服务并等待健康检查。检查使用容器内回环地址及配置的公网主机名，核对 HTTPS、数据库和可用管理员。无须已有组织或隧道。再从公网执行 `curl -fsS https://space.example.com/api/health`，将域名替换为自己的地址。预期得到 `{"cloud":"ready"}`。打开 `/admin/login` 验证登录，在“组织管理”创建组织。保存好初始管理员密码后，清空环境文件里的 `SPACE_ADMIN_PASSWORD` 并再次执行 `up`。
5. 更新时重复执行 `./cloud/scripts/run.sh up`。停止用 `./cloud/scripts/run.sh down`，不会删除命名数据卷。使用其他环境文件时，在两条命令前都指定 `CLOUD_COMPOSE_ENV_FILE=/绝对路径/cloud.env`。不带参数或使用 `dev` 只会启动开发环境。

内置 PostgreSQL 17 位于专用内部网络，不发布数据库端口。Cloud 用非超级用户 `space` 访问数据库。默认项目名为 `aithru-space-cloud`，数据卷为 `aithru-space-cloud_pgdata`。以下命令适用于默认环境文件。在仓库根目录查看 Cloud 日志或备份内置数据库。备份包含管理员和组织接入数据，按敏感文件保管，并在隔离环境验证恢复。

```sh
docker compose -f cloud/deploy/compose/docker-compose.yml logs --tail 80 cloud
umask 077
docker compose -f cloud/deploy/compose/docker-compose.yml \
  -f cloud/deploy/compose/docker-compose.postgres.yml \
  exec -T postgres pg_dump -U space -d space -Fc > "$HOME/cloud-$(date +%Y%m%d-%H%M%S).dump"
```

首次启动失败时先检查域名、证书目录权限、两个密码和数据库连接。修正后再运行 `up`，不要为排障删除数据卷。健康检查只说明 Cloud 自身就绪。公网 DNS、证书信任和隧道连通性要从实际客户端确认。

### 直接运行二进制

Cloud 的数据库模式读取 `SPACE_DATABASE_URL`，首次通过一份建库脚本初始化空 PostgreSQL 库。正常重启复用该库。旧开发库不自动迁移，请为本版准备独立空库并保留旧数据卷。开发模式使用新的 `SPACE_DEV_DIR`。首次初始化管理员时设置 `SPACE_ADMIN_LOGIN` 与 `SPACE_ADMIN_PASSWORD`。正式版在数据库中没有可用管理员时会终止启动，日志中会说明原因。后续启动可移除这两个环境变量，已有账号的密码不会被覆盖。指定 `-cert`、`-key` 和 `-quic :8443 -tcp :8443 -wss :8443` 可使用与正式镜像相同的监听方式。`-tcp` 和 `-wss` 使用同一地址时按 ALPN 分流，使用不同地址时分别监听。仅指定 `-wss` 仍可提供 HTTPS 和 WSS。Cloud 的 TLS 监听在新握手时加载证书链与私钥，部署续期证书时应成对更新。公有 CA 签发的证书使用系统信任库，可省略 Gateway 的 `-ca`。

当前活动隧道属于持有连接的单个 Cloud 进程，本版本按单 Cloud 实例运行。旧的静态凭证模式和回环代理供隧道集成测试使用，在数据库模式下关闭该测试代理。
