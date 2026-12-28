# space

[接入实现和验收记录](docs/features/todo/space-access-hardening/implementation-status.md) · [管理和会话接口](docs/developer/space-access.md) · [分发邀请与登录](docs/manual/space-local-registration.md#分发邀请与登录)

space 用于连接公网、设备组和用户，由公网端和内网端组成。

- 公网端的 Go 后端位于 [cloud/backend/](cloud/backend/)，页面和静态资源位于 [cloud/web/](cloud/web/)，构建时一并打包进 Cloud。
- 内网端的命令入口位于 [gateway/main.go](gateway/main.go)，注册和本地转发分别位于 [enrollment/](gateway/internal/enrollment/) 和 [relay/](gateway/internal/relay/)。
- 两端共用的隧道协议和凭证处理位于 [shared/](shared/)。

Cloud、Gateway 和 shared 各自维护 `go.mod` 和 `go.sum`。仓库根目录的 [go.work](go.work) 将三个模块组成工作区。在根目录运行 `go test ./cloud/... ./gateway/... ./shared/...` 可测试全部 Go 包。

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

启用管理功能时先启动 Platform Compose，创建 `aithru-platform` 和 `aithru-space-management` 网络。确认已有配置的基础设施网络。Platform 在专用网络注册 `aithru-space-platform`，Gateway 按此别名校验管理请求的 TCP 来源。启动脚本仅在确认专用管理网络为内部网络后加载管理配置。缺少它时，已有业务网络仍能提供局域网访问，补齐网络后重新运行 Gateway 的启动脚本。仅部署内网入口时，Cloud 组织和出口标识留空。接入 Cloud 时按[持久身份注册](docs/manual/space-local-registration.md#手动授权和持久身份注册)签发授权，填写 `GATEWAY_CLOUD_ORG` 和 `GATEWAY_CLOUD_ID`，把注册码保存到 `gateway/deploy/compose/state/registration-code`。首次注册成功后保留整个 `state/` 目录，后续启动复用设备身份。私有 CA 可放在同一目录的 `ca.pem`。登录页就绪与 Cloud 隧道上线独立，隧道状态以 Cloud 后台或 Gateway 的 `online transport=wss` 日志为准。

## 运行开发 Gateway

在仓库根目录执行：

```sh
./gateway/scripts/run.sh dev
```

开发组织默认是 `devorg`，用 `-org` 指定 Cloud 登录组织标识。新应用使用 Cloud 组织 UUID 和名称，旧 Platform 可通过 `-local-org` 绑定原组织 ID。Gateway 每次启动都会注册新出口并接替同组织的旧出口，使用新凭证建立 WSS 隧道。终端显示本次的 org 和 gateway；出现 `online transport=wss` 后，可在 Cloud 管理后台按该 org 查看在线出口。仅测试设备注册时可运行 `GATEWAY_PLATFORM_WEB_URL='' ./gateway/scripts/run.sh dev`。联调成员登录时可指定 Platform 上游地址和本地组织 ID，见[开发模式自动注册](docs/manual/space-local-registration.md#开发模式自动注册)。

[滚动登录](docs/features/current/rolling-login/README.md)在本版使用 Platform V23、配套工作台和 Gateway、Cloud 空库初始化版本 8。版本 7 的数据库会自动新增演示预约表，更早的开发库不自动转换。成员会话默认在最后一次获准的前台交互后 30 天到期。恢复原登录需保留浏览器 Cookie、Platform 数据库以及公网入口原有的出口绑定。开发模式自动替换出口时，原公网登录失效。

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

成员首次在 Cloud 的 `/login` 确认添加组织，选择已添加的组织并用 Platform 账号登录后直接进入同域的 `/space/apps`。开发环境工作台位于 `https://localhost:18443/space/apps`。Cloud 按登录组织选择 Gateway，上游提供原生 Platform 工作台。部署时同步更新 Cloud 与支持 `/space` 基础路径的 Platform 前端。见[本地注册指南](docs/manual/space-local-registration.md)。

## 运行隧道集成测试

在仓库根目录执行：

```sh
./tests/tunnel/run.sh
```

需要 Go（版本见 [cloud/go.mod](cloud/go.mod) 和 [gateway/go.mod](gateway/go.mod)）、Python 3.9+ 和 OpenSSL。脚本在本机回环地址启动两个真实程序与 HTTP 回显服务，生成临时证书及一组设备凭证，结束后清理。使用 `GOFLAGS=-race ./tests/tunnel/run.sh` 可在相同场景启用 Go 竞态检测。

运行 `./tests/tunnel/run.sh --network` 可单独验证网络故障恢复。脚本先连续切断两次已就绪的 TCP 隧道，检查 WSS 能否接手业务，再让 TCP 连接保持打开但停止转发数据，检查 cloud 何时将 gateway 标为离线。恢复转发后，以首个成功的 API 回显确认恢复。测试沿用实际心跳超时。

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
