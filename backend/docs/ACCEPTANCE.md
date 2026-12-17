# 完整后端验收与逐项复核

基线：infinitechatgo `52c4009bd62da9657d6e63cb2b263f40c3d83b00`。范围为其 42 个业务 HTTP、6 个业务 RPC，以及 WS、离线数据、通知、对象存储、钱包/红包和部署维护。没有前端工作。

对照方式：重新扫描参考仓库的三个 .api 和 user.proto，独立核对冻结清单；再分别核对当前路由、领域实现、行为测试和实际部署结果。不是仅用路由数量推断功能完整。

## 原复现计划的 15 项

| 项目 | 实现与证据 |
|---|---|
| 1 模块骨架 | 七类服务可构建、启动；八个应用容器（Realtime 双副本）通过健康检查 |
| 2 本地依赖 | 独立 MySQL/Redis/etcd/Kafka/MinIO/Mailpit 六个依赖，真实连接、私有凭据及持久卷 |
| 3 数据库/Model | 10 份有校验和迁移、命名锁/DDL 断点恢复、唯一约束、显式 SQL 事务；migrations 与领域集成测试 |
| 4 公共设施 | 可信身份上下文、统一安全错误、参数/限流、精确字符串 ID、UTC、事务失败及 panic 回滚；业务不依赖陈旧缓存授权 |
| 5 用户核心 | SMTP 验证注册、密码登录、资料读写；账户 HTTP 集成与公开 Gateway 容器场景 |
| 6 Token/鉴权 | Access/Refresh 分离、轮换/重放撤销、单登录、退出、WS 撤销、归属校验；并发/越权测试与容器验收 |
| 7 验证码/找回 | 用途隔离/一次消费/过期/尝试次数/频率；真实 SMTP、HTTPS 短信适配器、验证码登录和重置密码 |
| 8 头像/存储 | 受限 POST、真实图片解码、不可变发布、头像更新；公开签名地址与内部存储地址分离、聊天文件授权、还原哈希校验 |
| 9 余额 | 原子初始化、int64 分金额、幂等操作账/流水、分页；并发与回滚测试；验收三账户总额守恒 |
| 10 好友/会话 | 搜索、列表、申请、批量决定、拒绝、删除、拉黑、重加恢复唯一单聊会话；通知/Outbox 同事务 |
| 11 注册机器人 | 原子建立登录不可用的系统助手、欢迎消息、帮助回复；失败回滚和重复请求不重复回复 |
| 12 群聊 | 创建/邀请/移除/退出/成员和群列表，另补角色/转让/解散/改名；加入边界控制历史、引用、图片和延迟推送 |
| 13 User RPC | 六个业务方法加 Health，服务密钥认证；真实 TCP 调用、全部方法、非法输入及缺失/错误密钥 |
| 14 系统集成 | Gateway HTTP/WS、CORS、签名 peer IP、etcd lease/恢复、Outbox 排序退避、Kafka 双节点/去重/死信；真实停机恢复 |
| 15 部署维护 | 非 root 只读容器、存活/就绪、日志轮转、内部指标、Secret 文件、备份/异库异桶还原、对账、GC、入口及生产配置文档 |

Redis 服务和生成模型保留供兼容/后续缓存使用。权限、离线数据和资金以事务数据库为准，不为满足目录结构而引入双写缓存。

## HTTP、RPC 与协议

[42 项 HTTP 明细](REFERENCE_HTTP_MATRIX.md) 每条关联具体行为集成测试；`common/contracts/reference.json` 冻结原始路径/方法及参考 revision。`go run ./cmd/contractcheck` 检查路径、RPC 和证据函数存在性，输出 referenceHttp=42、referenceRpc=6、missing=[]。当前 54 个规范化 HTTP 路由包含 52 个业务路由和两个跨服务共用的 healthz/readyz 路径。

新增业务路由为资料编辑、WS 票据、上传完成、下载授权、媒体内容、显式已读，以及群角色/转让/解散/改名，共 10 个。RPC 六项由 `integration/group_http_rpc_test.go:TestIntegrationAuthenticatedUserRPC` 实际执行，不以生成的 Unimplemented 基类当实现。

HTTP 的身份不再接受客户端 userId Header。Token 为随机不透明凭据；ID 和分金额以字符串返回；消息 durable ACK 只表示持久入库。离线读取不删除、不隐式已读；重连按会话 seq 补收。头像上传改为受限 POST 加完成确认；群历史和红包资格按加入边界校验。旧前端若对接需按 [账户](AUTH.md)、[消息](MESSAGING.md)、[群/RPC](GROUPS_RPC.md)、[存储/钱包](MEDIA_WALLET.md)、[红包](REDPACKETS.md)、[分布式](DISTRIBUTED.md) 文档调整协议。

参考代码把 sessionType=2 标记为 AI，但其消费者明确“机器人消息暂不处理”，没有模型适配或可用 AI 链路。此次实现可用的注册引导/静态帮助助手；拒绝客户端绕过鉴权的机器人类型。外部大模型、支付充值、音视频等不属于参考已有可用功能，也未假装接入。

## 执行的自动化证据

- `verify.ps1 -Integration`：所有包通过真实依赖测试，含账户/联系人/群/消息/RPC/媒体/钱包/红包/事件/迁移；专用测试库有 _test 名称保护。
- `go vet ./...`：全量静态检查通过。
- `verify-linux.ps1`：Linux Go 1.26.1 的 `go test -race -count=1 -timeout=120s ./integration` 通过，Windows race 运行器不可用时不忽略检测。
- `TestIngressPeerTrustBoundary`：可信/非可信入口、IPv4/IPv6、重复/链式伪造头及全网信任拒绝。
- `TestIntegrationOperationalMetrics`：真实 SQL 采集所有指标，不含用户数据且无查询错误。
- `TestIntegrationPublicPresignerAndVerifiedMediaRestore`：公开地址不可达仍能离线签名、真实私网存储完成、删除本测试对象后恢复且字节相同、损坏文件和路径穿越清单拒绝。
- 原有可靠性测试继续覆盖数据库约束注入失败后的资金/消息回滚、并发重复领取、晚加入/重入群资格、退款失败退避、多发布器领导锁、有序流、毒事件隔离、篡改/伪造 Kafka 死信、lease/消费组恢复。

## 真实容器闭环

`deploy/local/acceptance.ps1` 从公开 Gateway 执行 11 组场景，使用真实 SMTP/Mailpit、S3 POST 和两节点 WS；不用测试假 Handler 替代部署服务：

1. 三固定邮箱注册、精确 ID、初始化钱包。
2. 真实公开 S3 签名上传、校验和头像更新。
3. 机器人帮助、浏览器一次性票据、跨节点 durable 单聊。
4. 聊天图片推送、接收者可读/其他用户 403。
5. 实际重启本项目 Realtime 容器，重连后继续推送。
6. 实际停止 Kafka，发送仍持久确认且可离线读取，恢复后补推。
7. 群聊推送、踢出后禁读、重新加入不能读旧历史。
8. 红包幂等领取、自动退还剩余金额、三账户合计 300000 分不变。
9. 管理员、群主转让、改名、退出、权限拒绝、解散及通知全部已读。
10. 拉黑禁止发送、解除、删除、重加恢复原 session。
11. Token 轮换、旧 WS/退出撤销、邮箱登录、密码重置和旧凭据失效。

随后对账：2 个红包、4 个钱包（含系统助手）、violations=[]；导出 SQL 和 2 个已发布图片（148 字节），还原到 infinitechat_restore_test 和 infinitechat-restore-test，全部对象 SHA256 验证通过，资金再次 violations=[]。finally 恢复正常应用配置，14 个容器健康（8 应用、6 依赖），正常应用库未创建测试邮箱。

完整测试复用 10 个固定邮箱身份；此次部署验收复用 chat-a/b/c 三个身份。系统助手无邮箱/手机/密码，不能登录。验收专用库保留结果供复查，不将测试赠送资金写入正常应用库。

私有运行证据：`.runtime/acceptance/report.json`（completed=true、accounts=3、11 步）、`.runtime/acceptance/recovery.json`（completed=true）、对应 `.runtime/backups/<timestamp>/backup.json` 与对象 manifest。运行文件含本机路径/数据，故不提交 Git；脚本和此记录可重跑复验。

## 交付边界

业务闭环、故障恢复及维护能力已完成；公网域名/证书、生产 SMTP/短信供应商、Secret、外部基础设施地址、副本/备份目标由部署填写，详见 [部署文档](DEPLOYMENT.md)。本地 Docker 单节点基础设施不等于跨机房高可用。没有遗留需用户继续实现的参考后端业务入口。
