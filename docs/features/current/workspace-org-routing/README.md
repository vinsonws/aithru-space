# 公网工作台的组织路径

公网工作台的链接直接指明目标组织。甲公司的成员把对话链接发给同事后，即使同事尚未登录，或当前登录的是乙公司，Cloud 也能识别出链接指向甲公司。内网仍由 Gateway 地址确定组织。

## 地址约定

公网工作台在 `/space` 前面加 `/o/{orgCode}`。使用 Cloud 的[公网组织标识](../../../../cloud/backend/internal/access/schema.sql)，它全局唯一，修改显示名称或更换 Gateway 时保持不变。内网组织短标识可能与它不同。固定的 `/o/` 可以避免与 Cloud 现有路由冲突，例如组织标识 `static` 合法，而 [`/static/space/`](../../../../cloud/backend/product.go) 已用于 Cloud 自身资源。

| 访问方式 | 工作台地址示例 |
| --- | --- |
| 内网，保持现状 | `http://192.168.1.100/space/apps` |
| 公网，采用路径 | `https://space.ailink.work/o/acme/space/apps` |
| 未来可选的组织子域名 | `https://acme.space.ailink.work/space/apps` |

内外网分享使用相同的业务路径 `/apps/agent/shared/threads/123`。工作台将业务路径接到对应的工作台基础地址后，得到可复制的链接，例如 `https://space.ailink.work/o/acme/space/apps/agent/shared/threads/123`。分享记录沿用原有资源标识和业务路径，无需存入公网域名或组织前缀。

首页、统一登录 `/login`、邀请 `/login#add=…`、Cloud 后台、Cloud 自身 API 和隧道入口保持原样。

## 把改动集中在入口

以公网组织 `acme` 为例，[Cloud 入口](../../../../cloud/backend/workspace.go) 解析并移除 `/o/acme/space`，由[工作台代理](../../../../cloud/backend/portal.go)在转发前核对登录组织。查询参数按原规则保留。

| 浏览器请求 | Gateway 收到的路径 |
| --- | --- |
| `/o/acme/space/apps/agent/shared/threads/123` | `/apps/agent/shared/threads/123` |
| `/o/acme/space/sharing?tab=links` | `/sharing?tab=links` |
| `/o/acme/space/api/portal/apps` | `/api/portal/apps` |
| `/o/acme/space/_apps/agent/shared/api/threads/123` | `/_apps/agent/shared/api/threads/123` |

- **Cloud** 统一解析和生成工作台地址。把上游工作台跳转的 `Location` 和 [Gateway 返回的应用路径](../../../../gateway/internal/relay/routes.go) `X-Aithru-App-Paths` 转为当前入口的路径。后者已经带有 `/space`，例如 `/space/apps/agent` 应变成 `/o/acme/space/apps/agent`。路径改造沿用现有注册、隧道协议和 Gateway 上游路由。
- **Platform** 在 `frontend/src/lib/env/index.ts` 统一识别工作台基础路径 `workspaceBase`。独立部署沿用空前缀，内网沿用 `/space`，公网路径模式取 `/o/acme/space`。路由、API、模块、WebSocket、分享复制、登录回跳和会话切换都使用该路径。
- **资源与子应用** Platform 生产构建使用相对资源地址，公网从 `/o/acme/space/assets/` 加载，Gateway 仍收到 `/assets/`。Agent、Drive 和 Page 生成浏览器链接时保留工作台前缀。Page 根据宿主返回的请求地址确定协作连接路径，使用 Cloud 在子应用 POST 成功响应中返回的 `X-Space-Generation` 发起同一登录代次的 WebSocket。Cloud 校验并移除 `__space_generation` 后才转发。

## 打开和复制分享链接

1. **成员访问。** Cloud 核对路径中的组织、当前成员会话和有效的 Gateway 绑定。三者一致才转发。检查涵盖页面、资源、API、会话恢复与退出、WebSocket。切换组织后，旧标签页不能操作新组织。
2. **打开成员专用页面或从分享页主动登录。** 从邮件或聊天工具打开时，沿用[跨站访问的会话检查](../../todo/space-access-hardening/p0-identity.md)，先在 Cloud 页面同源确认登录状态。未登录时由[统一登录页](../../../../shared/loginpage/login-assets/login.js)保留目标组织和允许回跳的站内页面，包括[允许回跳的分享页](../../../../shared/workspace/path.go)。已登录乙公司时打开甲公司的成员链接，先提示确认切换，取消则保留乙公司的登录。完成甲公司的登录或首次改密后再回原页。业务链接不能代替添加组织的邀请。
3. **复制链接。** 公网复制时使用当前工作台地址。内网保留原有复制行为。要分发公网链接，需从对应的公网工作台复制。未接入 Cloud 时仍可在内网分享。
4. **访客访问。** [公网访客分享](../public-guest-sharing/README.md)复用内网的匿名和提取码访问规则。未登录或当前登录的是另一个组织时，Cloud 以访客身份获取分享页、相关资源和分享 API，保留原登录。

## 兼容与验收

- 按[升级顺序](../../../manual/space-local-registration.md#公网工作台与分享链接)先部署前端和 Gateway，再切换 Cloud。旧的 `/space/apps` 等通用书签按已验证的当前组织跳转。无组织的旧公网分享链接返回 410，提示重新获取。旧路径的 API 请求不会转发。
- [隧道集成测试](../../../../tests/access/integration.py)用模拟 Platform 和应用核对请求路径、跨组织拒绝、下载、流和 WebSocket。[浏览器联调](../../../../tests/access/workspace.py)启动两套真实 Platform 和 Gateway，验证组织切换和取消、分享回跳、旧标签页与内网登录。可用 `SPACE_TEST_AGENT_DIST` 接入真实 Agent 分享模块验证访客流程。
- 以后启用子域名时，Cloud 通过已登记的主机名找到组织，工作台基础路径恢复为 `/space`。保留已分发的路径链接。现有组织标识可含下划线或以连字符结尾，需支持单独分配域名。届时还需处理证书、Host 与 Origin 校验，以及[当前仅在签发主机有效的登录 Cookie](../../../../cloud/backend/product.go)。
