# 公网访客分享

在[组织路径](../workspace-org-routing/README.md)下打开分享链接，访客无需先添加组织。Cloud 根据公网组织标识选择已启用组织的活动绑定，Gateway 将请求交给该组织的 Platform 和已登记应用。沿用内网的分享记录、有效期、撤销、提取码验证及访问证明。Cloud 不保存提取码和分享授权。

- 同一组织的成员保留原有身份和权限检查。浏览器没有目标组织的登录时，分享页以访客身份启动。登录其他组织的访客可以继续浏览，无需切换或清除原组织会话。需要成员权限时，主动登录后回到原分享页。
- Cloud 与 Gateway 共同校验访客路径和方法。只开放分享页、必要的静态资源、分享入口查询、分享模块和应用的分享 API。访客 POST 只允许发往分享 API，需同源。普通工作页、成员 API、后台、WebSocket 和 Service Worker 不对访客开放。
- Cloud 隔离浏览器身份，按需转发应用证明和下载请求头，随隧道请求附加已验证的绑定。Gateway 在认证隧道入口核对绑定和访客标记，复用内网的访客处理。访客响应禁止缓存，禁止写入浏览器会话。

## 访客如何进入分享页

1. 分享者从公网复制带组织标识的地址，例如 `/o/east/space/apps/agent/shared/threads/123`。收件人可直接打开。没有组织标识的旧公网分享地址仍返回 410。
2. [Cloud 工作台代理](../../../../cloud/backend/portal.go)优先使用同组织的有效成员会话。分享页通过 `X-Space-Share: 1` 探测本组织会话，不存在时返回 401。其他组织的普通会话恢复仍返回 409。携带过期登录代次的请求不会改用访客通道。
3. Platform 获取 `shared-entry`，载入该应用的分享模块或 Wujie 入口，再由应用读取资源。若要求提取码，应用在原页面验证并用收到的证明重新读取。分享过期、撤销、提取码错误或权限不足时，保留应用的处理结果。Cloud 不签发访客会话。
4. 访客主动点击登录时，沿用工作台的目标组织确认和站内回跳。提取码和访问证明不进入回跳地址。

## 转发边界

[允许的路径与方法](../../../../shared/workspace/guest.go)由 Cloud 和 Gateway 共用。分享模块限于已登记版本的 `shared` 入口，文件仍由 Gateway 校验。访客可以读取 Platform 和应用的静态资源，包括云盘预览所需的本地化和查看器文件。分享业务请求限于应用的 `/shared/api` 及子路径。访客 POST 需经 Cloud 校验公网来源，再由 Gateway 核对隧道内来源。普通的应用 API 和分享管理继续要求成员身份。

[Cloud 请求头过滤](../../../../cloud/backend/guest.go)保留范围读取、条件请求、请求编号等字段。只有分享 API 可收到应用的提取码证明和 Page 媒体访问头。Cloud 生成 `X-Space-Guest: share` 与 `X-Space-Binding`，不转发浏览器提供的隧道标记、Cookie、Authorization 或成员身份。访客响应清除 Set-Cookie、会话代次和 Clear-Site-Data，并设置 `private, no-store`。

[Gateway 隧道入口](../../../../gateway/internal/relay/cloud_share.go)核对活动绑定和本地映射，转发分享 API 前再次核对 Platform 组织。组织停用或绑定替换时，Cloud 取消对应的在途请求。各组织路径仍共享同一浏览器来源，只能接入可信应用。升级顺序见[操作手册](../../../manual/space-local-registration.md#公网工作台与分享链接)。

## 验证

[隧道集成测试](../../../../tests/access/integration.py)在内外网对照匿名访问、提取码验证、证明读取、撤销与跨组织隔离。[浏览器联调](../../../../tests/access/workspace.py)使用两个真实 Platform 和 Gateway，可加载 Agent 生产模块搭配模拟分享 API。运行方法见[开发指南](../../../developer/space-access.md#真实工作台回归)。
