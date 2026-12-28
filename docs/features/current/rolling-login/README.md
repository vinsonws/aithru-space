# 内网与公网滚动登录

Gateway 通过 Platform 的 auth_session 校验不透明句柄。内网浏览器持有持久的 AITHRU_GATEWAY Cookie，Gateway 无需持久化用户凭据。内网根路径、工作台恢复、门户 API、Bot 和子应用共用该登录。Cloud 离线时内网仍可用。

Cloud 通过成员 Cookie 校验 remote_session、组织和活动出口，并只使用与该成员会话绑定的 Gateway 引用。Cloud 不持有 Platform 刷新令牌。恢复需核对用户、当前公司和本地会话标识。退出先撤销公网访问，再撤销对应的本地会话。管理员会话期限不变。

Platform 决定到期时间，默认 30 天。成功的同源前台 API 交互通过私网 sessions/activity 延长会话，并同步入口 Cookie 和公网记录。工作台显式标注用户触发的业务请求，包括用户主动发起的日志筛选。会话查询、恢复、后台轮询、自动核对待确认记录、流复查和失败的操作不续期。续期失败保留业务响应，防止重复提交。临时不可用保留凭据，拒绝未验证的请求。

Cloud 数据库版本 5 删除 `remote_session.refresh_box`。原有的成员 Cookie 和加密 Gateway 引用 Cookie 继续有效，前端看不到明文句柄。Cloud 只有在 Gateway 返回对应句柄的更新期限时才同步延长仍有效的公网记录与两个 Cookie。恢复页面不续期。旧会话在当前期限内成功交互后才获得滚动延长。登录主机变化或缺少 Cookie 时需重新登录。生产入口应使用 HTTPS。

配套升级 Platform V19、Gateway、Cloud 和工作台。验证内外网登录、重启恢复、续期与到期、退出、撤销和组织隔离。数据库升级前备份，旧版本不应与新版混跑。
