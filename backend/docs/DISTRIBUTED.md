# Gateway、发现与可靠事件

本地完整入口为 `http://127.0.0.1:10010`、`ws://127.0.0.1:10010/ws/chat`。用户登录/刷新返回稳定的 Gateway WS 地址；节点变化由后端发现处理。媒体地址也使用 Gateway，上传仍直接提交到 MinIO 授权地址。

## 进程与路由

`start-backend.ps1` 构建并启动 User API 8104、User RPC 8105、Offline API 8101、Red Packet API 8103、Realtime HTTP 8102/WS 9101、Eventbus 8106、Gateway 10010。启动脚本检查所有进程健康、认证 RPC，以及 Gateway 的完整发现就绪状态。

Gateway 路由 `/api/user`、`/api/contact`、`/api/group`、`/api/media` 到 `user.api`，`/api/offline`（包含通知）到 `offline.api`，`/api/chat/redPacket` 到 `redpacket.api`，`/ws/chat` 到 `realtime`。HTTP 与 WS 升级都使用 etcd 的有效节点轮询；不把查询参数或客户端用户 Header 当作身份。当前多节点投递采用各节点消费事件并匹配本机连接的方式；同一用户可以在不同节点有连接。

注册位置为 `<Registry.Prefix>/<service>/<nodeID>`，默认前缀 `/infinitechat/services`。`Registry.AdvertiseURL` 是内部可达 HTTP 根地址；Realtime 另配置 `AdvertiseWSURL`，路径必须为 `/ws/chat`。每个服务的各副本必须使用不同 `NodeID`；未配置时使用主机名。开发 YAML 显式使用各自的 local 节点 ID。

注册使用默认 10 秒的独立 lease（允许 3–60 秒），持续续租，失去 lease 后自动重新注册。存活的相同节点 ID 不允许被覆盖。正常关闭撤销自己的 lease，异常退出由 TTL 清理。Resolver 先取带 revision 的快照，再从下一 revision 监听，处理撤销/过期/更新；失联时通过限时线性读探测撤下缓存，恢复后重取快照，不永久使用无法更新的节点列表。

`/healthz` 表示进程运行；Gateway `/readyz` 还要求数据库可用、发现可用且四类后端都有节点。已升级 WS 的连接由原节点持有，节点退出后客户端重新连接到 Gateway，并用会话序号补收。

## 鉴权与代理边界

Gateway 和业务服务各自校验 Access Token；业务权限和事务内凭据检查仍由领域服务执行。WS 的 Bearer 或一次性票据交给目标 Hub 验证，Gateway 不提前消费票据。注册、验证码、登录、重置密码和 Refresh 路径公开；媒体路径由媒体服务区分公开头像与受保护聊天文件。

CORS 使用精确来源列表，只允许业务实际使用的 GET/POST/DELETE 和 Authorization/Content-Type/Accept；不使用通配来源或任意请求头。Gateway 清除客户端身份、转发和内部 peer Header，转发地址本身不赋予用户权限。

`PROXY_SECRET` 为至少 32 字节的独立私有部署密钥，配置到 Gateway 和各业务服务；setup 在缺少时生成，不提交 Git。Gateway 用 HMAC 签名客户端 IP 和当前时间，业务限流仅接受有效且 30 秒内的签名，否则使用 TCP 对端。普通 `X-Forwarded-For` 无法选择身份或 IP 限流桶。公网部署应在入口 TLS 终止层配置真实来源的限流与允许来源，内部服务只开放给可信网络，主机保持时间同步。

## Outbox 与 Kafka

业务事务先写完整领域状态和 `event_outbox`，不要求 Kafka 在线。`Eventbus` 使用连接级 MySQL 领导锁协调多个发布器；它同步等待 Kafka 全副本确认，再标记 `published_at`。发送失败保留未发布记录，按 1–60 秒退避；同一流的后续消息不能越过失败的前序，其他流可以继续。忙碌时连续排空，空闲时短轮询。

物理 topic 默认 `infinitechat-events`，通过 `Bus.Topic` 可隔离环境。逻辑 topic 为 `message-topic` 和 `system-notification-topic`，消息 key 为 `逻辑topic:会话/接收者ID`。Envelope 包含字符串 `eventId`、逻辑 `topic`、`key`、原始 `payload` 和 `createdAt`。同一会话按照数据库消息序号发布；不依赖随机 ID 或相同时间戳的顺序。新增迁移为 Outbox 流查询创建索引，并验证索引 DDL 的断点恢复。

每个 Realtime 使用独立、稳定消费组 `ic.<物理topic>.<NodeID>`，因此所有节点都能为自己的连接处理事件。首次从保留日志起点读取，已有组继续已提交 offset。消费端核对 Envelope schema、事件 ID、逻辑 topic/key、时间和规范化内容是否匹配权威 Outbox；无法伪造另一用户的通知或消息。数字规范化使用 `json.Number`，不经过 float64。

只有处理完成或持久写入 `event_dead_letter` 后才提交 offset；数据库/处理暂时失败时保留 offset 并重试。坏 JSON、未知事件或被篡改内容进入带 topic/partition/offset、原因和内容哈希的死信。数据库中本来就损坏的事件进入 `outbox_quarantine`，原始 Outbox 保留，其他事件继续。系统不会默默将这些事件当作发布成功。

发布 ACK 后、SQL 标记前崩溃可能重投。Hub 按连接内消息序号去重，并缓存最近通知 ID；客户端仍应按消息 ID/通知 ID 去重，在重连或序号缺口时调用非破坏性的历史/离线接口。WS 出站队列满会断开连接以便重新同步，数据库消息和通知不会被消费删除。不能把推入连接队列等同于客户端已读。

WS 消息事件为 `{"event":"message","message":...}`；系统通知为 `{"event":"notification","notification":...}`。通知含字符串 `notificationId`、`messageId`、`receiverId`、类型、内容与 UTC 时间。每次写出前重查登录状态、消息成员/加入边界、通知归属和已读状态；撤销凭据关闭旧连接，被移出某群后不再推送该群消息。红包和机器人消息使用同一条持久事件路径。

## 依赖与恢复配置

Kafka 开发实例的 EXTERNAL listener 公布 host 的 `127.0.0.1:19092`，INTERNAL listener 公布 `kafka:9092`，解决容器客户端拿到不可达 metadata 的问题。默认 3 分区、开发副本数 1；生产通过 `Bus.Partitions`、`Bus.ReplicationFactor` 和 Kafka 本身配置副本/ISR/保留期。使用已管理 topic 时可设置 `SkipCreate`，其余情况启动会检查创建结果。

Kafka 支持 TLS 和 TLS 上的 SASL PLAIN（`TLS`、`Username`、`Password`）。etcd 支持 TLS 与用户名/密码；带凭据的明文配置会拒绝启动。自定义根证书可安装到运行环境的系统信任库。生产凭据和地址只由部署提供。Outbox 保留期必须覆盖 Kafka 可重放窗口；本阶段不自动删除这两类恢复数据。

真实依赖验证覆盖 Gateway 认证/CORS、双节点 WS、通知与 HTTP 红包投递、重复事件去重、篡改/坏消息死信、真实生产者连接失败后恢复、稳定消费组重启补收、节点撤销后的重新连接、lease 丢失自动重建、异常节点 TTL 和发现失联保护。继续复用原有十个固定测试邮箱，测试 registry 前缀与 Kafka topic 独立且清理。
