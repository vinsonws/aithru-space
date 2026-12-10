# 由 Platform 登记生成工作台应用挂载

Gateway 通过既有 Platform 私网连接读取 `GET /api/internal/gateway/apps`。响应为 `{"apps":[{"appKey":"drive","endpoint":"http://drive-frontend:80"}]}`。Platform 从持久登记中选择启用、已绑定的 internal / Wujie 应用。Gateway 在启动及运行期间每五秒读取完整列表，原子替换转发表和门户挂载提示。空列表撤下全部挂载；查询失败期间应用挂载返回 503，查询恢复后自动重新提供服务。

LAN 和 Cloud 共用 `/_apps/{appKey}/`，站点前缀由入口处理。Gateway 转发业务 API 前验证会话及组织，清除外来身份和凭据，应用后端校验 action 和资源。Agent 沿用随 Gateway 发布的权限策略，包括写操作、读取缓存和长流持续授权。子应用只在部署时登记一个入口。部署方通过该入口提供浏览器页面、静态资源及业务 API，内部服务接口另行隔离。

站点升级步骤及浏览器路径示例见[内网工作台部署手册](../../../manual/space-local-registration.md#验证子系统自动挂载)。

Agent 与其他子应用统一授权分工的迁移见[子应用浏览器路由与授权](../../todo/app-browser-routing/README.md)。
