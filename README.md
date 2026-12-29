# space

[接入实现和验收记录](docs/features/todo/space-access-hardening/implementation-status.md) · [管理和会话接口](docs/developer/space-access.md) · [分发邀请与登录](docs/manual/space-local-registration.md#分发邀请与登录)

space 用于连接公网、设备组和用户，由公网端和内网端组成。

- 公网端的 Go 后端位于 [cloud/backend/](cloud/backend/)，页面和静态资源位于 [cloud/web/](cloud/web/)，构建时一并打包进 Cloud。
- 内网端的命令入口位于 [gateway/main.go](gateway/main.go)，注册和本地转发分别位于 [enrollment/](gateway/internal/enrollment/) 和 [relay/](gateway/internal/relay/)。
- 两端共用的隧道协议和凭证处理位于 [shared/](shared/)。

Cloud、Gateway 和 shared 各自维护 `go.mod` 和 `go.sum`。仓库根目录的 [go.work](go.work) 将三个模块组成工作区。在根目录运行 `go test ./cloud/... ./gateway/... ./shared/...` 可测试全部 Go 包。

## 独立部署 Cloud

在公网主机安装 Docker 和 Compose 插件后，从仓库根目录运行。Cloud 镜像内置官网、管理后台、组织登录页和隧道服务。默认同时启动专用 PostgreSQL 17，无需部署 Gateway 或 Platform。

```sh
cp -n cloud/deploy/compose/.env.example cloud/deploy/compose/.env
chmod 600 cloud/deploy/compose/.env
# 填写公网 HTTPS 地址、管理员初始密码和数据库密码，按下方手册准备证书。
./cloud/scripts/run.sh up
```

默认同时发布 UDP 443 和 TCP 443。QUIC 使用 UDP，原生 TCP + TLS、HTTPS 和 WSS 共用 TCP。用 `https://<域名>/admin/login` 验证首次登录。保存好管理员密码后清空环境文件中的 `SPACE_ADMIN_PASSWORD` 并再次运行 `up`。`./cloud/scripts/run.sh down` 停止服务并保留数据库卷。外部 PostgreSQL、TLS 文件权限和备份见[首次部署 Cloud](docs/manual/space-local-registration.md#首次部署-cloud)。

## 本地运行 Space

在仓库根目录执行以下命令，启动 HTTPS Cloud 和专用的轻量 PostgreSQL 测试实例。

```sh
cd cloud
./scripts/run.sh dev
```

首次运行会下载并缓存 PostgreSQL 17 的测试用二进制包，无需安装数据库服务或 Docker。按 Ctrl-C 可同时停止 Cloud 和数据库。打开 [Space 首页](https://localhost:18443/)，从页脚的“Cloud 管理员登录”进入后台。开发模式会预填 `admin` 和 `123456`，直接点击“进入运维后台”即可。数据库初始化及 Gateway 首次接入、轮换和吊销步骤见[本地注册指南](docs/manual/space-local-registration.md)。

回到仓库根目录，执行 `python3 tests/access/integration.py` 可在临时集群验证注册、组织隔离、真实隧道握手、凭证更新、撤销和用户登录。此测试额外使用 `psql` 客户端，并使用模拟的本地 Platform API，Cloud、Gateway 和 PostgreSQL 均为真实进程。

## 使用 Docker Compose 启动 Gateway

首次部署，复制 [Gateway 环境模板](gateway/deploy/compose/.env.example)。在环境文件中用 `GATEWAY_PLATFORM_WEB_URL` 指定容器可达的 Platform 工作台地址。Gateway 默认加入已有的 `aithru-platform` 网络。

```sh
cp gateway/deploy/compose/.env.example gateway/deploy/compose/.env
# 填写 .env 后启动
./gateway/scripts/run.sh up
```

`up` 构建正式镜像，在后台启动容器，通过 `GET /api/health` 检查 Gateway 自身是否就绪。默认仅发布业务入口 `80:18088`，局域网用户打开 `http://<宿主机IP>/`。内部管理端口 80 只监听管理网络地址。使用内网域名时可额外设置 `GATEWAY_LAN_HOST`。可用 `GATEWAY_HTTP_PORT` 修改端口。变更路由后再次运行 `up`；停止用 `./gateway/scripts/run.sh down`。

启用管理功能时先启动 Platform Compose，创建 `aithru-platform` 和 `aithru-space-management` 网络。确认已有配置的基础设施网络。Platform 在专用网络注册 `aithru-space-platform`，Gateway 按此别名校验管理请求的 TCP 来源。启动脚本仅在确认专用管理网络为内部网络后加载管理配置。缺少它时，已有业务网络仍能提供局域网访问，补齐网络后重新运行 Gateway 的启动脚本。

**接入 Cloud 只需 HTTPS 地址和一次性注册码。** 已有部署先原库升级 Platform，保留密钥和组织。Gateway 自动读取内网组织，标识不一致或更换设备时由内网组织管理员在“公网访问”确认。在 Cloud 的“组织管理”选择公网组织，点击“生成 Gateway 注册码”。在 Gateway 环境文件中设置 `GATEWAY_CLOUD_URL`，按[持久身份注册](docs/manual/space-local-registration.md#手动授权和持久身份注册)将注册码放入私有文件 `gateway/deploy/compose/state/registration-code`（0600）。仅用内网时将地址留空。自签证书另放受信任的公开证书 `state/ca.pem`。Gateway 自动获取组织标识，并从 HTTPS 地址推导三种隧道的主机和端口。保留整个身份目录，后续启动无需注册码。请在组织详情确认在线，LAN 健康检查仅反映本地入口。

Gateway 首次连接和断线后每轮按 **QUIC → TCP + TLS → WSS** 尝试。自动模式下，每 60 秒探测优先级更高的协议，连续成功 3 次后切换新请求，已有请求和长连接可在原隧道上继续。使用 QUIC 需放通 Cloud 的同号 UDP 端口。仅支持 HTTPS 和 WebSocket 的代理可通过 WSS 接入。专用端点、固定协议和排查方法见[隧道连接与回退](docs/manual/space-local-registration.md#隧道连接与回退)。

## 运行开发 Gateway

在仓库根目录执行：

```sh
./gateway/scripts/run.sh dev
```

联调 Platform 时开发组织默认沿用本地短标识，空上游测试使用 `devorg`，仅开发模式用 `-org` 选择后台签发注册码的测试组织。不必查询或传入 Platform 内部组织 ID。Gateway 每次启动都会注册新出口并接替同组织的旧出口，使用新凭证按上述顺序建立隧道。终端显示 Cloud 返回的组织和绑定编号。出现 `online transport=quic`、`online transport=tcp` 或 `online transport=wss` 后，可在 Cloud 管理后台按该 org 查看在线出口。仅测试设备注册时可运行 `GATEWAY_PLATFORM_WEB_URL='' ./gateway/scripts/run.sh dev`。联调成员登录时可指定 Platform 上游地址，见[开发模式自动注册](docs/manual/space-local-registration.md#开发模式自动注册)。

[滚动登录](docs/features/current/rolling-login/README.md)在本版使用 Platform V24、配套工作台和 Gateway。Cloud 和 Gateway 沿用原隧道协议，需配套部署。Cloud 只使用一份建库脚本，请准备独立空库并保留旧开发库。成员会话默认在最后一次获准的前台交互后 30 天到期。恢复原登录需保留浏览器 Cookie、Platform 数据库以及公网入口原有的出口绑定。开发模式自动替换出口时，原公网登录失效。

Gateway 通过受信内网调用 Platform 会话接口。Agent 和其他子应用自行校验操作权限与资源归属。Compose 默认直连 `http://aithru-platform:80`；跨主机部署可通过 `GATEWAY_PLATFORM_API_URL` 指定受信后端地址。内网门户提交到 `POST /space/api/auth/session/login`，Gateway 调用 `POST /api/internal/gateway/sessions`。恢复、刷新和退出分别调用同一内部前缀下的 `/sessions/restore`、`/sessions/refresh` 和 `/sessions/logout`。退出只请求 Platform 一次。升级时配套部署 Cloud、Gateway、Platform 和 Agent。Space 自身的成员登录仍使用 Cloud 根路径下的 `/api/auth/login`。

开发脚本默认使用工作台 `http://192.168.1.26:8090`，可通过 `GATEWAY_PLATFORM_WEB_URL` 更改。内网 IP 入口与 Cloud 隧道共用 Platform 的应用列表。启用的 internal / Wujie 子系统登记 endpoint 后，Gateway 自动生成 `/_apps/{appKey}/` 挂载。新增、迁址和停用在下一次成功刷新时生效。局域网用户打开 `http://Gateway的内网IP/`，未登录时跳转到 Gateway 提供的 `/space/login`，会话有效或登录成功后进入 `/space`。工作台位于 `/space/apps`，分享中心位于 `/space/sharing`。内网 `/space/login` 使用原有 Platform 账号登录。Gateway 默认监听所有接口，并按原配置连接 Cloud。只运行设备注册时，监听范围默认是本机回环地址。

```sh
./gateway/scripts/run.sh dev platform=http://192.168.1.26:8090
```

[Gateway 健康检查](http://localhost/api/health) 返回 `{"gateway":"running"}` 表示本地监听器已就绪。先启动 Gateway 也可以，本机开发 Cloud 就绪后会自动继续注册。按 Ctrl-C 停止时清除本次临时身份文件，Cloud 保留这次注册记录。用 `SPACE_GATEWAY_DEV_PORT` 更改内网端口；两端使用相同的 `SPACE_DEV_PORT` 和 `SPACE_DEV_DIR` 定位开发 Cloud 及其证书。

如果已有 HTTP 服务监听在本机 8080 端口，可将它发布到单独的站点。以下两个命令分别在两个终端运行：

```sh
./gateway/scripts/run.sh dev -site demo.localhost=demo demo=http://127.0.0.1:8080
```

```sh
curl --noproxy '*' --resolve demo.localhost:80:127.0.0.1 http://demo.localhost/
```

`-site` 可重复指定，每项将浏览器访问的主机名和端口绑定到一个已配置服务。请求的路径、业务认证和 WebSocket 升级沿用上游协议。只在隧道中使用的服务可以省略站点绑定。

可用 `-listen` 限定监听地址。使用自定义站点名时，为其配置内网 DNS；启用 HTTPS 时用 `-cert` 和 `-key` 提供与站点名匹配的 HTTPS 证书。应用生成绝对链接或设置 Cookie 域时，须使用该站点的对外地址。需要使用固定身份时，把[本地注册指南](docs/manual/space-local-registration.md)中的隧道和凭证参数放在服务映射之前。首次注册等待 Cloud 或隧道重连时，内网入口仍可独立转发。

成员在 Cloud 的 `/login` 添加组织，用 Platform 账号登录后进入 `/o/{orgCode}/space/apps`。例如公网组织 `east` 的开发地址为 `https://localhost:18443/o/east/space/apps`。工作台和分享链接都保留公网组织标识。成员页面需要登录目标组织，分享页按内网原有权限支持匿名查看和提取码访问。内网仍用 `/space/apps`。升级顺序和旧链接处理见[公网工作台与分享链接](docs/manual/space-local-registration.md#公网工作台与分享链接)。

## 运行隧道集成测试

在仓库根目录执行：

```sh
./tests/tunnel/run.sh
```

需要 Go（版本见 [cloud/go.mod](cloud/go.mod) 和 [gateway/go.mod](gateway/go.mod)）、Python 3.9+ 和 OpenSSL。脚本在本机回环地址启动两个真实程序与 HTTP 回显服务，生成临时证书及一组设备凭证，结束后清理。使用 `GOFLAGS=-race ./tests/tunnel/run.sh` 可在相同场景启用 Go 竞态检测。

运行 `./tests/tunnel/run.sh --network` 可单独验证网络故障恢复。脚本验证 WSS 断开后能否重新选用已恢复的 TCP + TLS，再连续切断两次 TCP 隧道，检查 WSS 能否接手业务。最后让 TCP 连接保持打开但停止转发数据，检查 Cloud 何时将 Gateway 标为离线。恢复转发后，以首个成功的 API 回显确认恢复。测试沿用实际心跳超时。

运行 `./tests/tunnel/run.sh --upgrade` 可验证自动回切，耗时约 3 分钟。脚本在 WSS 上保持一条 SSE 事件流，恢复 UDP 后等待三轮探测，检查 QUIC 接手新请求、原事件流继续接收数据，以及 WSS 在流结束后释放。

### 手动运行

下面使用一个预登记的设备绑定。准备服务器 TLS 证书和私钥，证书须覆盖 gateway 使用的主机名或 IP。一次性生成设备密钥文件及供 cloud 使用的摘要：

```sh
(umask 077; openssl rand 32 | openssl base64 -A | tr '/+' '_-' | tr -d '=' > .env.gateway.secret)
digest=$(python3 -c 'import base64,hashlib,pathlib; print(hashlib.sha256(base64.urlsafe_b64decode(pathlib.Path(".env.gateway.secret").read_bytes()+b"=")).hexdigest())')
go run ./cloud/backend -cert server.crt -key server.key -credential-id demo -secret-sha256 "$digest" \
  -quic 127.0.0.1:7443 -tcp 127.0.0.1:7443 -wss 127.0.0.1:8443
```

在另一个终端启动 gateway。下例将 `echo` 映射到已有本地 HTTP 服务，可追加其他 `服务名=上游地址` 参数：

```sh
./gateway/scripts/dev.sh -credential-id demo -secret-file .env.gateway.secret -ca ca.crt \
  -quic 127.0.0.1:7443 -tcp 127.0.0.1:7443 -wss 127.0.0.1:8443 echo=http://127.0.0.1:8080
```

gateway 默认按 QUIC、TCP + TLS、WSS 的顺序尝试已配置的入口，使用系统信任库验证 cloud；私有 CA 可通过 `-ca` 补充。联调时可用 `-transport quic|tcp|wss` 固定传输。日志中的 `online` 包含实际协议和会话 ID。

cloud 提供仅限回环地址的 HTTP 测试入口，路径为 `/proxy/{服务名}/{上游路径}`。例如：

```sh
curl -H 'X-Aithru-Tunnel-Test: 1' http://127.0.0.1:9080/proxy/echo/
```

此入口供静态凭证模式下的本机工具测试。数据库模式的公网注册与登录见[组织接入需求](docs/features/todo/organization-access/README.md)，隧道与内网入口见[通信设计](docs/features/todo/gateway-tunnel/README.md)。
