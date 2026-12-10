# 本地运行 Space 并注册 Gateway

## 启动 Cloud 和测试数据库

在 macOS 或使用 glibc 的 Linux（arm64、x86_64）上准备 Go（版本见 [cloud/go.mod](../../cloud/go.mod)）、Python 3.9+、curl、支持 xz 的 tar 和 OpenSSL，用普通用户从仓库根目录启动 Cloud。

```sh
(cd cloud && ./scripts/run.sh dev)
```

首次启动会从 Maven Central 下载 [Zonky 的 PostgreSQL 测试包](https://github.com/zonkyio/embedded-postgres-binaries)，校验 SHA-256 后缓存在仓库的 `.cache/space-postgres/`。以后启动会复用该缓存。脚本使用 PostgreSQL 17.12、16 MB 共享缓冲区和 32 个连接槽，无需预装 PostgreSQL 服务或 Docker。

默认入口是 [本地 Space](https://localhost:18443/)。脚本启动独立的 PostgreSQL 集群，数据库名为 `space_test`，仅在权限受限的 Unix socket 上监听。数据和证书位于 `.cache/space-dev/`，重启后沿用。浏览器本地预览需接受该测试证书或将其配置为本地测试信任。按 Ctrl-C 停止这次启动的 Cloud 和测试集群。可用 `SPACE_DEV_DIR` 和 `SPACE_DEV_PORT` 更改本地数据目录和端口。

终端显示测试数据库和 HTTPS 监听状态。访问页面或 API 时会记录请求方法、路由、状态码和耗时。按 Ctrl-C 后，终端会显示 Cloud 和 PostgreSQL 的关闭结果。PostgreSQL 运行日志位于数据目录中的 `postgres.log`。

打开页脚的“平台运维”或 [管理员登录](https://localhost:18443/admin/login)。开发模式会预填账号 `admin` 和密码 `123456`，点击“进入管理后台”即可。已有测试库在启动时也会更新该账号的密码。普通成员在组织登录页使用自己组织的 Aithru 账号。

## 开发模式自动注册

在仓库根目录运行 `./gateway/scripts/run.sh dev`。默认连接本机开发 Cloud（端口 18443），以 `devorg` 作为 Cloud 登录组织标识。新组织的 Platform 组织 ID 默认使用 Cloud 生成的 UUID。每次启动会申请一次性注册码，生成新的 Gateway 出口和设备凭证；新出口注册成功时接替同一组织的旧出口，绑定旧出口的成员需要重新登录。同一进程内的断线重连沿用本次身份。

联调成员登录时，将 `-org` 设为公网组织登录标识，用 `platform=` 指向 Gateway 可达、同时提供 `/apps` 网页和 API 的套件 Web 入口。例如：

```sh
./gateway/scripts/run.sh dev -org east platform=http://127.0.0.1:18080
```

**局域网登录。** 局域网用户打开 `http://Gateway的内网IP:18088/`。未登录或会话过期时，Gateway 跳转到自己提供的 `/space/login`。使用本地 Platform 成员账号登录后进入 `/space`，再打开 Platform 工作台 `/space/apps`。已有有效会话时，根路径直接跳转到 `/space`。Cloud 离线时仍可登录。开发进程默认监听所有接口；需要指定端口时设置 `SPACE_GATEWAY_DEV_PORT`。本机状态页仍可通过 `http://localhost:18088/` 访问。

配置了 Platform 上游时，Gateway 会在启动时请求该地址下的 `/api/system/bootstrap/status`。接口须在 3 秒内返回 HTTP 200 并确认 Platform 已完成初始化。检查失败时，终端显示原因，启动在注册出口前结束。

打开 [Cloud 组织登录页](https://localhost:18443/login)，组织名称栏填写公网组织名称或登录标识（例如 `east`）。如提示重名，填写唯一的组织登录标识。使用该 Platform 组织中已有成员的账号和密码。接入已有 Platform 时，如果其组织 ID 与后台显示的 Cloud 组织 ID 不同，首次运行请在 `platform=` 前加上 `-local-org 原组织ID`。已有活动入口会沿用上次绑定。Cloud 的组织标识允许 1 至 63 个小写字母、数字、下划线或连字符，首字符为字母或数字。

Cloud 和 Gateway 可以按任意顺序启动。若更改 Cloud 的 `SPACE_DEV_PORT` 或 `SPACE_DEV_DIR`，启动 Gateway 时使用相同设置。终端显示 `online transport=wss` 后，可在 Cloud 管理后台按 org 查看活动出口。停止 Gateway 后，注册历史保留在测试数据库。

开发终端会显示 Platform 就绪检查的地址和耗时、Cloud 与 Platform 组织标识、注册码签发、设备身份就绪及隧道连接结果。业务请求会记录服务名、方法、上游状态码及收到响应头的耗时。按 Ctrl-C 后，可在终端看到关闭活动隧道、清理临时身份、关闭监听器的结果，以及本次运行时长。

普通构建会记录监听地址、设备身份就绪、隧道上线及异常断开。候选协议全部连接失败时，每轮输出一条摘要，包含最后一次错误和下次重试时间。收到停止信号和进程退出时各记录一条，退出行包含运行时长。逐次拨号、逐请求的上游日志及正常清理细节只在开发构建中输出。

## 验证子系统自动挂载

启动脚本读取 [gateway/routes.yaml](../../gateway/routes.yaml)。开发模式使用内网端口 `18088`，Cloud 工作台通过已认证的隧道访问同一组路径。Gateway 选择匹配请求的最长路径前缀。

| 浏览器路径示例 | 匹配服务 | 上游收到的路径 |
| --- | --- | --- |
| `/space/login`（内网） | Gateway | Gateway 直接返回登录表单 |
| `/space/_apps/drive/files?folder=1` | Drive | `/files?folder=1` |
| `/space/_apps/agent/chat` | Agent | `/chat` |

站点配置只需指定 Platform Web 入口。子系统在自身部署环境提供 `AITHRU_APP_ENDPOINT`，由 SDK 登记。升级时先从 Gateway 网络查询 Platform 后端的 `GET /api/internal/gateway/apps`，核对所有应发布的 appKey 和地址，再从旧站点配置移除 `/_apps/` 静态条目。格式示例为 `{"apps":[{"appKey":"drive","endpoint":"http://drive-frontend:80"}]}`。

Gateway 每五秒读取完整列表，并将符合条件的应用发布到相同的 LAN 和 Cloud 挂载。新请求从下一次成功刷新起使用新地址。已撤下的挂载返回 404，查询失败期间返回 503。子系统的真实地址只供私网使用。

Platform 的 Web 入口用于页面转发。登录、会话恢复、校验和活动续期由 Gateway 调用 Platform 后端的 `/api/internal/gateway` 接口，用户仍使用自己的 Platform 账号登录。Compose 默认通过共享 Docker 网络访问 `http://aithru-platform-backend:8080`。开发模式默认使用 `platform` 路由的上游地址；如果该地址是屏蔽内部接口的 Web 入口，需要给 Gateway 设置 `GATEWAY_PLATFORM_API_URL`，指向它能通过受信内网访问的后端。

子系统挂载自动剥离 `/_apps/{appKey}`，保留应用内路径和查询参数。子系统前端的资源地址、API 和 WebSocket 地址也应使用各自的对外前缀。经同一个 IP 和端口发布的前端共享浏览器来源，适用于互相信任的子系统。

开发和普通启动脚本均支持 `-routes /path/to/routes.yaml`。一次性调试可以用 `service=URL` 覆盖同名服务的上游，路径匹配规则仍取自文件。只测试开发注册时可运行 `./gateway/scripts/run.sh dev -routes ''`，此时默认仅在回环地址提供状态页。直接运行编译后的二进制时，用 `-routes` 指定文件，用 `-listen :18088` 开启内网入口。

## 手动授权和持久身份注册

1. 在“组织与出口”中选择“创建公网组织”，填写公网 org 和显示名称。选中该组织，点击“创建接入入口”，填写出口标识并签发注册码。首次创建入口时，Platform 组织 ID 默认填入 Cloud 组织 ID。新应用配置使用后台显示的 Cloud 组织 ID 和组织名称。接入旧部署时，只有 ID 不一致才需要填写旧 ID；旧名称可以保留。
2. 签发后，将只展示一次的注册码保存到 Gateway 的私有文件。以下命令从标准输入接收注册码，粘贴后按回车和 Ctrl-D。

   ```sh
   mkdir -p .cache/space-gateway
   (umask 077; cat > .cache/space-gateway/registration-code)
   ```

3. 启动 Gateway。下面的 `platform` 是组织登录流程使用的本地平台服务标识。把其值换成从 Gateway 可访问、同时提供 Aithru `/apps`、页面资源和 API 的真实套件 Web 地址。

   ```sh
   ./gateway/scripts/dev.sh \
     -cloud-url https://localhost:18443 -wss localhost:18443 \
     -org east -gateway-id east-gw \
     -ca .cache/space-dev/tls.crt \
     -identity-file .cache/space-gateway/identity.json \
     -registration-code-file .cache/space-gateway/registration-code \
     platform=http://127.0.0.1:18080
   ```

4. 在后台点“刷新”，确认活动出口显示在线。Gateway 后续重启沿用相同身份文件，可省略 `-registration-code-file`。容器部署需持久挂载身份文件所在目录（包括注册中的 `.pending` 文件）。若兑换提交后响应丢失，使用同一目录重试会验证已登记的候选凭证。

组织成员在 `/login` 输入公网组织名称或登录标识，再输入本地账号，登录后直接进入同域 `/space/apps`。开发地址为 `https://localhost:18443/space/apps`，公网默认地址为 `https://space.ailink.work/space/apps`。入口反向代理保留 Host 并支持 WebSocket Upgrade。使用 `SPACE_PUBLIC_URL` 指定部署的 HTTPS 来源。

部署时同时更新 Cloud 和支持 `/space` 基础路径的 Platform 前端。Cloud 把 `/space/apps` 经当前组织的 Gateway 转发到 Platform 的 `/apps`，Platform 的 API 从 `/space/api/` 访问。Platform 构建文件使用 `/assets/`，Cloud 自身的资源使用 `/static/space/`。内网通过 Gateway 访问同样使用 `/space/apps`。

Cloud 管理页面与各组织的工作台共享浏览器来源。仅发布由平台方信任的套件前端。Cloud 会过滤转发给上游的请求 Cookie 和上游写回的 Cookie，以保留 Space 会话的控制权。

## 换出口、轮换与撤销

- **更换出口**：在目标组织详情选择“创建接入入口”，填写新的出口标识。在新的 Gateway 安装目录兑换激活码。兑换成功前原出口继续服务。兑换的数据库事务提交后，原绑定退役，旧凭证和旧公网会话失效。新 Gateway 完成握手后显示在线。
- **轮换或补发凭证**：在当前活动绑定选择“轮换或补发凭证”，用新授权文件、同一出口标识和原身份目录重新启动 Gateway。旧凭证最迟十分钟后到期，新凭证首次成功建连时立即撤销旧凭证。轮换保留绑定。
- **撤销注册码**：在尚未兑换的授权旁点击“撤销注册码”。注册码有效期为十五分钟，限单次使用。
- **吊销凭证**：在凭证旁点击“吊销凭证”并确认目标组织。Cloud 关闭使用该凭证的连接，并拒绝后续握手。
- **停用组织**：停用后中断公网接入，撤销该组织的公网会话、未完成登录和未使用授权。重新启用后用户需重新登录。可在“接入记录”查看审批、兑换、上线、断线及撤销事件。

## 后台日常管理

在“组织与出口”中输入组织名称、登录标识、Cloud 组织 ID 或出口标识，可以再按接入状态筛选。组织列表显示当前活动出口的状态；点击组织进入独立页面 `/admin/orgs/<org>`，可收藏该地址。组织详情保留当前入口、待注册入口和已退役入口。如果显示“注册码失效”，可重新创建接入入口并签发新码。

在组织详情中，点“修改组织名称”更新 Cloud 显示名称。成员继续使用原登录标识，已有内网组织映射继续生效。

点“查看公网会话”可查看成员 ID、会话 ID 和到期时间。需要让某次登录失效时，核对组织和成员，点击相应的“撤销此会话”。该会话后续访问 Cloud 时需要重新登录。成员的其他公网会话和独立的内网登录仍可使用。

后台首页显示组织总数、在线和出口离线的组织数，以及有效公网会话数。24 小时上线、断开和首次注册次数按 Cloud 已记录的事件累计，包含已退役入口在统计窗口内的记录。展开“近 7 天连接记录”可查看按北京时间自然日汇总的上线和断开次数。点击“刷新”更新数据。

打开组织页后，指标限定到当前组织。每个入口显示当前状态、生命周期时间和近 24 小时的上线与断开次数。点击“查看入口记录”可追溯该绑定的签发、注册、上下线和凭证操作。同一出口标识再次使用时，可根据创建时间区分不同绑定。Cloud 异常停止时可能没有断开记录，当前在线状态以实际隧道为准。

在“接入记录”中选择组织，可查看操作时间、操作人及目标。每次显示最多 50 条，点击“加载更早记录”继续追溯。

## 接入已有部署

Cloud 的数据库模式读取 `SPACE_DATABASE_URL`，启动时在指定 PostgreSQL 数据库内执行版本化迁移。首次初始化管理员时设置 `SPACE_ADMIN_LOGIN` 与 `SPACE_ADMIN_PASSWORD`。后续启动可移除这两个环境变量，已有账号的密码不会被覆盖。指定 `-cert`、`-key` 和 `-wss` 开启 HTTPS 页面、注册 API 与 WSS 入口，也可配置现有 QUIC 或 TCP/TLS 监听。Cloud 的 TLS 监听在新握手时加载证书链与私钥，部署续期证书时应成对更新。公有 CA 签发的证书使用系统信任库，可省略 Gateway 的 `-ca`。

当前活动隧道属于持有连接的单个 Cloud 进程，本版本按单 Cloud 实例运行。旧的静态凭证模式和回环代理供隧道集成测试使用，在数据库模式下关闭该测试代理。
