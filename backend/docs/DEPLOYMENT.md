# 后端部署与维护

入口为 Gateway，包含 User API、认证 User RPC、Offline、Red Packet、Eventbus 和两个 Realtime 副本。镜像使用 Go 1.26.1 构建，运行用户 10001、只读根文件系统、无额外 capability，日志输出到 stdout/stderr 并轮转。前端不在交付范围内。

## 本机启动

要求 Docker Desktop Linux engine、PowerShell 7；首次构建需要访问 Go 模块及基础镜像。

```powershell
.\deploy\local\start-containers.ps1
Invoke-WebRequest http://127.0.0.1:10010/readyz
```

setup 首次生成 Git 忽略的 `deploy/local/.env`，随后保留原值及命名卷。应用镜像只需构建一次；代码未变化时可用 `-SkipBuild`。完整 Compose 由 `compose.yaml` 和 `compose.container.yaml` 叠加，项目名始终为 `infinitechat-local`。只发布 Gateway 10010，依赖管理端口仅绑定主机 loopback。不要使用 `--remove-orphans` 或 `down -v` 清理现有数据。

```powershell
$stack=@('compose','--env-file','deploy/local/.env','-f','deploy/local/compose.yaml','-f','deploy/local/compose.container.yaml')
docker @stack ps
docker @stack logs --tail 100 gateway eventbus redpacket
docker @stack stop gateway user-api user-rpc offline redpacket realtime-a realtime-b eventbus
```

宿主机调试模式使用 `start-backend.ps1` / `stop-backend.ps1`。容器模式会停止本任务记录的宿主机进程；宿主机模式会拒绝被其他模式占用的端口。两者不要同时运行。所有启动/停止脚本只操作本项目，不操作 pilot 或参考项目。

## 公网部署需要填写的配置

本地 Compose 是可运行的单机部署基线。公网部署需替换地址、凭据和基础设施配置，业务实现无需再补写。

| 配置 | 部署要求 |
|---|---|
| PUBLIC_API_URL | 稳定 HTTPS 根地址，例如 https://chat.example.com |
| PUBLIC_WS_URL | 同入口的 wss://chat.example.com/ws/chat |
| ALLOWED_ORIGINS_JSON | 精确的浏览器来源数组，包括协议及非默认端口 |
| TRUSTED_PROXY_CIDRS_JSON | 默认空数组；仅填直接连接 Gateway 的可信 TLS 入口地址/CIDR，禁止全网信任 |
| MINIO_ENDPOINT | 后端可达的私有 S3/MinIO 地址 |
| MINIO_PUBLIC_ENDPOINT | 客户端可达的 HTTPS S3 地址；独立域名根路径，不允许路径前缀；签名后不要改写 Host 或路径 |
| MINIO_REGION / MINIO_BUCKET | 实际 region、私有 bucket；配置浏览器 POST 的精确 CORS 来源 |
| SMTP_HOST/PORT/FROM/USER/PASSWORD | 实际邮件服务，SMTP_REQUIRE_TLS=true、SMTP_INSECURE_LOCAL=false |
| SMS_URL / SMS_KEY | 自有 HTTPS 短信适配器，接收 JSON phone/purpose/code 和 Bearer Key；不接入时手机验证码明确返回 503 |
| INITIAL_BALANCE_FEN | 默认 0；仅验收显式设为 100000，生产不要默认赠送测试资金 |
| ONBOARDING_BOT_ID | 默认 123 的系统机器人；0 可关闭，不得指向普通用户 |
| PACKET_TTL_SECONDS | 默认 86400，验收临时设为 5 |
| OTP_SECRET / RPC_SECRET / PROXY_SECRET | 三份不同的随机密钥，至少 32 字节；所有副本使用一致配置 |

上传通过公开对象存储预签名 POST 直传，完成后再调用上传完成接口；聊天文件通过受保护媒体接口读取。内部 endpoint 与公开签名 endpoint 已分离，后端不会为生成公开签名去访问公网地址。

部署到外部 MySQL/Kafka/etcd 时，挂载自己的 YAML 替换 `/app/config/*.yaml`，并调整 Compose 的 environment/depends_on。MySQL DSN 可设置 `tls=true` 使用系统信任链；Kafka `Bus.TLS/Username/Password/SkipCreate/Partitions/ReplicationFactor`，etcd `Registry.TLS/Username/Password/Endpoints/Prefix` 见 [分布式说明](DISTRIBUTED.md)。RPC 的 go-zero Etcd 注册配置也需同步调整。自有 CA 挂载并通过系统信任库或 SSL_CERT_FILE 注入。内部 HTTP/RPC/etcd/Kafka 不公开发布；非可信网络需加 TLS 或私有加密网络。MySQL 使用应用专用账号；自动迁移需要 DDL 权限，若分离迁移账号，应先运行 migrate，再在各服务 YAML 关闭 AutoMigrate。

每个副本必须有唯一且重启稳定的 Registry.NodeID；Realtime 消费组绑定该 ID。扩容时同时更新内部 AdvertiseURL / AdvertiseWSURL。数据库、Kafka 的副本、备份目标和容量由部署环境配置；本地单节点不提供机房级容灾。

本地 Mailpit 是开发邮件接收器，SMTP_INSECURE_LOCAL=true 仅用于容器私网无认证投递；配置了 SMTP 账号或密码时仍拒绝无 TLS 的远程投递。

## HTTPS 入口示例

`deploy/container/nginx.conf.example` 提供 HTTP/WS 与对象存储反向代理示例。替换域名、证书和 upstream。Gateway 的 TrustedProxyCIDRs 只信任该入口的直接对端地址，入口必须覆盖 X-Real-IP。未配置可信入口时，任意客户端转发头均不能选择后端限流 IP。Gateway 给业务服务的 IP 仍使用独立 HMAC 签名。

入口访问日志不要记录 Authorization、请求体或查询串（一次性 WS ticket 在查询串中）；示例只记录不含参数的 URI。头像与聊天文件的边界、OTP、RPC Key、密码和 Token 均不可通过日志公开。

## Secret 注入

所有可执行服务和维护命令在解析 YAML 前支持 `NAME_FILE`，包含 MYSQL_PASSWORD、OTP_SECRET、RPC_SECRET、PROXY_SECRET、MINIO_ACCESS_KEY、MINIO_SECRET_KEY、SMTP_USER、SMTP_PASSWORD、SMS_KEY、BUS_USERNAME、BUS_PASSWORD、ETCD_USERNAME、ETCD_PASSWORD。

例如生产 overlay 将 `MYSQL_PASSWORD` 设为空，并设置 `MYSQL_PASSWORD_FILE=/run/secrets/mysql_password`，只读挂载 secret 文件。值与文件同时配置会拒绝启动，文件限制 16 KiB、单行，错误不会打印内容。生产 YAML 仍使用 `${MYSQL_PASSWORD}`，程序会先从文件加载。不要对包含真实凭据的 Compose 执行输出完整 config 或 inspect Env；使用 `config --quiet`。本地 .env、.runtime、备份和凭据不会进入构建上下文或 Git。

轮换数据库/S3/SMTP/Kafka/etcd 凭据后滚动重启对应服务；更换 OTP_SECRET 会使未完成验证码失效，更换 RPC_SECRET/PROXY_SECRET 应协调所有副本。数据库备份包含会话哈希与个人信息，需要加密、访问控制和异机保存；部署 Secret 单独备份。

## 健康、指标与故障处理

所有 HTTP 服务提供 /healthz（存活）、/readyz（依赖就绪）；User RPC 使用带 RPC_SECRET 的 `/app/check-rpc`。Gateway 就绪要求数据库和发现可用且四类路由都有节点。存活检查不能替代业务验收。

Eventbus :8106/metrics、Realtime :8102/metrics 仅用于内部 Prometheus 采集，Gateway 不转发。指标包括：

- infinitechat_db_up：数据库状态。
- infinitechat_ws_online_users：本节点在线用户数。
- infinitechat_outbox_pending / infinitechat_outbox_quarantined：待发布与隔离事件数。
- infinitechat_event_dead_letters：Kafka 持久死信数。
- infinitechat_refunds_due / infinitechat_refund_retries：到期未退红包与退款重试。
- infinitechat_metrics_query_error：出现时说明采集 SQL 失败，应同时报警。

建议对 db_up=0、readyz 非 200、隔离/死信增加、退款或 Outbox 持续堆积报警。Kafka 停机时消息仍可入库确认、离线可读，恢复后 Outbox 自动退避重发；不要手动将未发事件标为成功。Realtime 崩溃后客户端重新连接 Gateway 并按 seq 补消息。退款进程重启从 SQL 状态恢复，无需 Redis 计时任务。

隔离或死信先查原因/原始领域记录，修复数据或消费者后按具体事件审计重放；不要整表删除、重置全部消费 offset 或批量重发资金操作。权威业务状态已持久化，WS 通知不是到账凭证。

```powershell
docker @stack run --rm -T --no-deps operations /app/migrate -status
docker @stack run --rm -T --no-deps operations /app/reconcile
docker @stack run --rm -T --no-deps operations /app/storagectl -mode gc
```

reconcile 只读检查红包、领取、退款、流水和操作账，异常退出非零。gc 默认预览，实际删除必须显式 `-apply`；仅删除超过宽限期且无已发布数据库引用的严格格式 objects/ 对象，默认 24 小时、最短 1 小时，pending/ 由 bucket lifecycle 一天过期。不要在备份/还原期间执行对象 GC。

## 备份与恢复

```powershell
.\deploy\local\backup.ps1
# 恢复应用库前必须停止所有应用容器与宿主机进程，保留依赖
.\deploy\local\restore.ps1 -BackupDirectory '<backup目录>' -Replace
```

backup 先做 MySQL 单事务快照，再导出不可变的已发布对象及 SHA256 manifest；数据库 SQL 与 manifest 自身也有 SHA256。SQL 不硬编码库名，可恢复到预先创建/授权的不同库；改桶须显式 `-TargetBucket ... -AllowBucketChange`。restore 校验文件、还原 SQL、校验并导入数据库实际引用的对象，最后只读资金对账。先校验再恢复应用流量；失败时保持应用停止，修复或使用上一份已验证备份。部分恢复可重复执行。

在线备份依赖已发布对象不可变且不被并行 GC 删除。单份对象 manifest 限制 5 万条、64 MiB，超过时明确失败，应分批或采用对象存储原生版本化/复制方案。备份不含未完成 pending 上传；用户可重新上传。更换公开 API 域名需要迁移历史媒体 URL，建议保持稳定域名。

还原完成后检查 migrate -status 无 dirty、reconcile 无 violations、/readyz 正常、媒体内容可读，再启动全部应用。数据库恢复时间点后的 Kafka 内容可能超前于 SQL，会按权威 Outbox 拒绝并记录死信；灾备推荐使用新的物理 topic/消费组并通过历史接口恢复消息，不重复执行资金操作。

## 可重复验收

```powershell
.\deploy\local\verify.ps1 -Integration
.\deploy\local\verify-linux.ps1
.\deploy\local\acceptance.ps1
```

acceptance 会短暂停止本项目应用，切到专用 infinitechat_acceptance_test 库、独立 bucket/topic，复用 chat-a/b/c 三个固定账号，执行真实公开 HTTP/WS/SMTP/S3 流程、实际 Realtime 重启/Kafka 停机、自动退款、数据库/对象备份和异库异桶还原。finally 恢复正常应用配置，保留正常数据卷。运行报告在 .runtime/acceptance，备份在 .runtime/backups。完整测试身份合计 10 个，没有为此新增邮箱。
