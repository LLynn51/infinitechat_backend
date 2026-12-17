# User 模块复现演进记录

本文档是 `backend/service/user` 的演进台账。每个阶段必须在同一个 Git 提交中记录目标、范围、验证结果、已知问题和下一步。

## 基线

- 目标仓库：`D:\LLynn_Projects\My_Go\infinitechat`
- 参考仓库：`D:\LLynn_Projects\infinitechatgo`
- 参考提交：`52c4009`
- 技术路线：Go、go-zero、HTTP API、gRPC
- 复现原则：保留主要领域结构，但不复制参考项目中的密钥、阻塞缺陷或不必要耦合。

## 状态

| 步骤 | 状态 | 内容 | 提交主题 |
|---|---|---|---|
| USR-001 | 已完成 | 建立可启动、可验证的 API/RPC 最小骨架 | `[USR-001] chore(user): scaffold api and rpc services` |
| USR-002 | 已完成 | 建立本地依赖底座与环境配置 | `[USR-002] chore(deploy): add local dependency foundation` |
| USR-003 | 已完成 | 建立数据库迁移、显式事务边界与隔离集成测试 | `[B01] feat(storage): add reproducible schema and transaction foundation` |
| B02 | 已完成 | 账户、验证码、可撤销登录会话与 HTTP 鉴权 | `[B02] feat(auth): complete account lifecycle and revocable sessions` |
| B03 | 已完成 | 好友、单聊会话与可靠通知记录 | `[B03] feat(contacts): complete friend lifecycle and atomic direct sessions` |
| B04 | 已完成 | 认证 WS、可靠单聊、序号游标和离线恢复 | `[B04] feat(messaging): add durable websocket chat and offline replay` |
| B05 | 已完成 | 群生命周期、群消息、系统通知和认证 User RPC | `[B05] feat(groups): complete group lifecycle notifications and user rpc` |
| B06 | 已完成 | 私有媒体、钱包和原子注册引导 | `[B06] feat(media): complete private uploads wallet and registration guidance` |
| B07 | 已完成 | 红包资金、幂等领取、自动退款和只读对账 | `[B07] feat(redpacket): add atomic claims refunds and reconciliation` |
| B08 | 已完成 | Gateway/etcd/Kafka 跨节点可靠事件 | `[B08] feat(distributed): connect gateway discovery and reliable Kafka delivery` |
| B09 | 已完成 | 容器部署、维护工具和完整逐项验收 | `[B09] feat(deploy): finish container operations and backend acceptance` |

## USR-001：建立最小骨架

### 目标

- 建立 user-api HTTP 进程。
- 建立 user-rpc gRPC 进程。
- 两个进程均不依赖 MySQL、Redis、Kafka、etcd 或 MinIO 即可启动。
- 提供可自动验证的健康接口，为后续部署和监控留下稳定入口。

### 实现范围

#### HTTP API

- `api/user.api` 定义 `GET /healthz`。
- 使用 `goctl api go` 生成入口、配置、路由、Handler、Logic、ServiceContext 和类型。
- 健康响应读取当前服务配置，返回：

  ```json
  {"service":"user-api","status":"ok"}
  ```

#### gRPC

- `rpc/user.proto` 定义 `UserRpc.Health`。
- 使用 `goctl rpc protoc` 生成 protobuf、gRPC Server、Client 和 Logic 脚手架。
- 健康响应返回服务名 `user.rpc` 和状态 `ok`。
- 开发和测试模式启用 gRPC reflection。

#### 配置

- user-api 默认监听 `0.0.0.0:8104`。
- user-rpc 默认监听 `0.0.0.0:8105`。
- 当前配置只包含启动和控制台日志所需字段，不包含任何凭据。

#### 测试

- API 健康 Logic 单元测试。
- RPC 健康 Logic 单元测试。

### 生成命令

在对应目录执行：

```powershell
goctl api go --api user.api --dir . --style go_zero
goctl rpc protoc user.proto --go_out=. --go-grpc_out=. --zrpc_out=. --style go_zero --module backend
```

生成器版本：`goctl 1.10.2`。

### 验证结果

- `go test ./service/user/api/... ./service/user/rpc/...`：通过。
- `go test ./...`：通过。
- user-api 启动成功，访问 `GET http://127.0.0.1:8104/healthz` 返回 HTTP 200 和预期 JSON。
- user-rpc 启动成功并监听 `0.0.0.0:8105`。
- `git diff --check`：通过。

### 本步明确不包含

- 用户注册、登录、验证码、Token 或资料接口。
- MySQL、Redis、Kafka、etcd、MinIO 和 SMTP 初始化。
- 数据库迁移及运行时数据。
- Gateway 和 Realtime 集成。
- 生产部署配置。

### 已知问题

- 当前 gRPC 依赖来自 go-zero 的完整 zrpc 依赖图，因此 `go mod tidy` 会引入 etcd 和 Kubernetes 客户端等传递依赖；这不是本步的运行时外部依赖。
- 已存在的 Model 目录尚未接入 API/RPC ServiceContext，本阶段只验证其仍可编译。

### 下一步

`USR-002` 建立可重复启动的本地依赖底座和环境配置，先明确 MySQL、Redis、etcd、Kafka、MinIO 的职责、版本、端口、健康检查与 Secret 注入方式，再连接业务代码。

## USR-002：建立本地依赖底座

### 目标

- 提供一套可替换旧示例容器的新本地 Compose 栈。
- 所有凭据从未提交的 `.env` 注入，仓库只保存变量名和占位符。
- 允许在过渡期复用 infinitechatgo 的 Redis、etcd 和 Kafka。
- 在应用 YAML 中明确标记旧项目连接信息及未来切换点。
- 在真正初始化数据库、缓存和消息客户端之前验证配置映射。

### 实现范围

#### 新本地 Compose 栈

`deploy/local/compose.yaml` 定义：

- MySQL 8.0：端口 `3306`、独立数据卷和健康检查。
- Redis 7.4：端口 `6379`、密码认证、AOF 和健康检查。
- etcd 3.5.21：端口 `2379`、独立数据卷和健康检查。
- Kafka 3.9.2：KRaft 单节点、端口 `9092` 和健康检查。
- MinIO：端口 `9000/9001`、独立数据卷和健康检查。

所有端口只绑定到 `127.0.0.1`。`docker compose down` 默认保留命名卷。

#### Secret 和环境变量

- `deploy/local/.env.example` 只包含 `CHANGE_ME` 占位符和非敏感默认值。
- `.gitignore` 排除 `deploy/local/.env`。
- `deploy/local/import-env.ps1` 将本地 `.env` 加载到当前 PowerShell 进程，但不打印值。
- API/RPC 使用 `conf.UseEnv()` 展开 YAML 中的 `${VARIABLE}`。

#### 应用配置

- user-api 增加 MySQL、Redis、go-zero Cache、etcd、Kafka 和 MinIO 配置结构。
- user-rpc 增加 MySQL、UserRedis、Cache 和 etcd 注册配置。
- 所有来自参考项目的地址、键名和无认证假设都使用 `LEGACY-INFINITECHATGO` 注释标记。
- 参考项目的 MySQL、MinIO 密码没有复制到目标仓库。

#### 旧容器过渡复用

本阶段启动并验证了：

- `infinitechatgo-redis`：`redis-cli ping` 返回 `PONG`。
- `infinitechatgo-etcd`：endpoint health 成功提交 proposal。
- `infinitechatgo-kafka`：broker 可列出既有 topics。

MySQL 的主机端口 `3306` 可连接，但没有猜测或验证其账号密码。没有发现可复用的 MinIO 容器。

### 验证结果

- `docker compose --env-file .env.example -f compose.yaml config --quiet`：通过。
- `import-env.ps1`：成功加载 16 个占位符变量，未输出凭据值。
- API/RPC 环境变量配置解析测试：通过。
- `go test ./...`：通过。
- user-api 使用环境化 YAML 启动，`GET /healthz` 返回 HTTP 200。
- user-rpc 使用环境化 YAML 启动，并在旧 etcd 下创建 `user.rpc/<lease>` 注册键。

### 本步明确不包含

- 创建或提交真实 `.env`。
- 使用未知密码登录现有 MySQL。
- 启动新 Compose 栈；当前 `3306` 已被现有服务占用，且新密码仍待用户填写。
- 执行建表、数据库迁移或初始化 MinIO Bucket。
- 在 ServiceContext 中创建真实数据库、缓存、消息和对象存储客户端。

### 已知问题

- 旧 Redis 无密码且绑定到所有主机接口，只能作为临时本地依赖使用。
- 新 Compose 栈尚未进行镜像拉取和全服务健康检查，需在用户填写 `.env` 并处理端口占用后验证。
- 当前 Kafka advertised listener 面向宿主机进程；应用容器化时需要增加容器内部 listener。

### 下一步

`USR-003` 审计已有 7 组 SQL/Model，建立可重复执行的数据库迁移顺序，修正生成边界和事务接口，并在用户提供本地 MySQL 凭据后运行迁移与 Model 集成测试。

## USR-003 / B01：可验证的数据底座（2026-12-12）

- 修复工具链要求：原 go.mod 要求本机不存在的 Go 1.27.4；使用本机 Go 1.26.1 和参考项目已使用的依赖版本，go mod tidy 后全量编译测试通过。
- 新增嵌入式 11 表迁移，不执行原红包 DDL 的 DROP TABLE，不继承外部默认头像地址；迁移文件校验忽略 CRLF/LF 差异，使用数据库命名锁串行启动并记录完成状态。
- 生成的 Model 保持生成边界。新增 common/storage 显式 SQL 事务边界，领域操作将使用同一个 sql.Tx，避免事务期间缓存读取与提交前缓存失效。
- 新增 setup.ps1 和 verify.ps1。独立 infinitechat-local 项目使用 MySQL 13306、Redis 16379；随机本地凭据仅保存在 Git 忽略的 .env，没有修改 pilot 容器。
- 验证：verify.ps1 -Integration 全部通过，包括三个并发迁移、重复执行、11 表存在性、错误回滚、panic 回滚、唯一约束及校验和篡改拒绝；应用库迁移成功。
- 测试没有创建用户账户。测试使用独立 infinitechat_test 库，事务夹具在测试结束清理。
- 本阶段仅启动 MySQL/Redis；etcd、Kafka、MinIO 在对应业务集成阶段启动和验证。
- 后续全后端阶段见 docs/BACKEND_PLAN.md；下一阶段实现账户、验证码和可撤销 Token，补齐 HTTP 身份上下文。

## B02：账户和鉴权（2026-12-12）

- 从 user.api 通过 goctl 生成 10 个业务接口（9 个参考项目账户接口，加资料编辑），实现注册、密码/验证码登录、资料查询/编辑、找回密码、刷新、退出和配置的 WS 地址查询。
- 使用 bcrypt 成本 12；Access/Refresh 为独立随机不透明凭据，仅保存哈希。新登录撤销旧会话；刷新轮换两类凭据，重放旧 Refresh 撤销当前会话；退出、改密、封禁和软删除都阻止访问。
- 验证码按 register/login/reset 隔离，五分钟有效、五次尝试、一次消费，持久化发送频率限制。实现 SMTP STARTTLS 和 HTTPS 短信网关适配，无固定验证码或日志验证码。
- 业务身份来自可信上下文，忽略客户端身份 Header。受保护接口约束资源归属。解析错误返回 400，未登录 401，越权 403，频率限制 429，未配置的投递服务返回 503。
- 本地新增仅绑定 loopback 的 Mailpit；生产 SMTP/SMS 凭据仍由部署配置提供，见 backend/docs/AUTH.md。
- verify.ps1 -Integration 全量通过：生命周期、密码哈希、OTP 用途/过期/暴力尝试/重用、失败投递、并发刷新和重放撤销，以及真实 SMTP + HTTP 接口流程。修复测试发现的 MySQL 微秒舍入误判问题。
- go vet 账户/HTTP/User API 包通过；可执行程序通过实际 YAML 启动，healthz 返回 ok，匿名资料请求返回 401。
- 三个固定测试邮箱仅在 infinitechat_test 库创建和清理；应用库未创建测试账户。迁移历史测试改用独立 infinitechat_migrations_test 库，避免并行测试相互干扰。
- WS 地址当前由配置返回，真正 WS 认证和动态服务发现分别由 B04/B08 交付；头像和余额接口由 B06 交付。

## B03：好友和单聊会话（2026-12-12）

- 通过 goctl 从 user.api 生成并实现 10 个好友接口，全部绑定登录身份；批量处理支持全部请求，不保留参考实现只接受第一个的缺陷。
- 新增 canonical direct_session 唯一用户对映射，接受申请时原子创建双向好友、会话、成员、持久通知和 Outbox。按用户 ID 排序加锁，重复/并发接受返回同一会话。
- 已读与处理状态独立，支持双向申请关闭、七天过期与重新申请、拒绝后重新申请、删除后重新加好友。历史会话保留，拉黑/删除立即影响权威权限查询。
- 实现未缓存的单聊权限策略，校验双方状态、双方好友关系、双方成员资格和会话确实属于此用户对，为 B04/RPC 共用。
- 通知写入与业务同事务，保存待发布事件，不使用仅记日志或启动不受跟踪 goroutine 的通知方式；Kafka 重试和实时投递在 B08 完成。
- verify.ps1 -Integration 全量通过，覆盖十个 HTTP 路由、越权拒绝、晚失败批量回滚、并发唯一性、拉黑/解除、删除/重加、双向申请、过期续期和精确 ID 往返。
- 测试身份增加到 7 个固定邮箱，均仅使用隔离测试库并清理；用户应用库无测试账号。使用受 _test 库名保护的清理工具，不修改其他项目数据。
- 接口语义和事件边界见 backend/docs/CONTACTS.md。下一阶段是 WS 单聊、可靠持久化确认、历史游标与离线恢复。

## B04：实时消息与离线恢复（2026-12-12）

- 新增可启动 Realtime/Offline 服务，以及三个服务的统一构建、启动、健康验证和仅限本任务进程的停止脚本。
- 原生 WS 使用 Bearer，浏览器通过受保护 HTTP 接口获取绑定会话的一次性 30 秒票据；校验 Origin，不信任用户 ID Header，不接受 URL Access Token。
- WS 每连接只有一个写协程，有界发送队列、心跳和超时；在发送/推送前及空闲周期验证会话，刷新/退出/过期会关闭旧连接。
- 消息、客户端幂等键、会话递增序号和 Outbox 同一事务提交后才返回 durable ACK；权限和登录凭据在事务内再次校验。重复请求返回同一消息，不重复入库。
- 生成并实现 Offline 业务契约：非破坏性会话摘要、升序补消息、降序历史、显式且单调的已读游标。所有查询校验成员资格，采用序号游标，不再依赖时间戳或 Redis 七天边界。
- 全量 verify.ps1 -Integration 通过，包含实际 WS/HTTP、并发消息、数据库约束注入失败回滚、相同时间分页、越权读取、票据重用、会话撤销和断线补消息。
- 相关包 go vet 通过。Windows 竞态运行器启动错误后，改用只读挂载源码的 Linux Go 1.26.1 容器运行 go test -race ./integration，通过；最终 WebSocket 依赖为 v1.5.3。
- 测试新增三个 chat 固定邮箱，完整测试身份数量达到 10 个，全部使用隔离测试库并清理；后续阶段复用这三个集成测试角色。
- 协议与边界见 backend/docs/MESSAGING.md。当前交付单节点即时推送，数据库与 Outbox 保证恢复基础；跨节点 Kafka 投递仍由 B08 完成，不据此声称整体完成。

## B05：群聊、系统通知和 User RPC（2026-12-12）

- 通过 goctl 生成并实现 11 个群接口，包含参考 7 个接口及群主转让、管理员设置、解散、改名。所有操作者绑定登录身份，角色为 Owner/Admin/Member，最多 200 人。
- 创建支持请求 ID 幂等，邀请/踢人返回部分失败 ID。群主不可直接退出，必须先转让或解散；并发转让后恰好保留一个群主。禁用成员仍可被移除。
- 群发送与成员修改通过用户行和会话行锁串行化；角色和接收者由服务端产生。新加入/重新加入的成员有独立 joined_seq 边界，历史、引用和延迟 WS 推送均不能越过边界。
- 生成并实现 5 个系统通知接口，单个/批量/全部已读均检查归属，混入其他账户通知的批量请求整体失败；全部已读不再错误要求 notificationId。
- 通过 goctl/protoc 生成六个业务 RPC，保留 Health，使用服务密钥认证。实际 TCP 测试覆盖每个 RPC、非法输入和无/错误密钥；权限查询使用权威状态，不保留陈旧拉黑缓存。
- 增加 cmd/check-rpc，统一启动脚本新增 User RPC；setup 自动生成私有 RPC_SECRET，核心依赖新增 etcd。实际发现镜像无 shell，已将健康检查改为直接 etcdctl 并验证健康。
- 所有本地 HTTP/RPC 服务绑定 loopback，关闭默认共享 6060 调试监听。MySQL 连接强制 UTC session，避免通知和群默认时间受数据库系统时区影响；集成测试验证此配置。
- 最终 verify.ps1 -Integration、相关 go vet 和 verify-linux.ps1 的 Go race 检测全部通过，实际四个服务和认证 RPC 健康探测通过。
- 继续复用已有 chat 三角色，完整测试身份保持 10 个；未在应用库创建测试账户。协议说明见 backend/docs/GROUPS_RPC.md。
- Kafka 实时通知与跨节点投递仍属于 B08；下一阶段实现对象存储/头像、余额流水和可配置注册引导。

## B06：对象存储、余额和注册引导（2026-12-16）

- 固定官方 MinIO release 提交构建本地镜像，以非 root 用户运行，完成真实 MinIO 启动与健康检查；CoreOnly 依赖包含 MinIO。私有 bucket 和凭据未提交。
- 从 user.api 经 goctl 生成四个参考存储/余额接口及上传完成、短期下载授权、二进制媒体接口。上传使用限制键/MIME/大小/有效期的 S3 POST policy，按用户行锁限制并发未完成授权数。
- 实际解码 PNG/JPEG/GIF，限制字节和像素；发布到独立内容哈希对象。POST 重放不改变已发布文件，更新头像验证身份/归属/用途。pending 对象配置一天过期 lifecycle，保留其他规则。
- 图片消息只引用本人在同一会话完成的聊天上传。聊天文件读取检查成员资格与消息加入序号，阻止未发送链接、他人文件、跨会话和入群前图片泄露；头像公开读取。短期 S3 GET 授权为 60 秒。
- 钱包采用 int64 分金额、余额行锁、操作幂等键和同事务流水，阻止超支/溢出/冲突重试；实现仅本人余额及流水分页。注册赠送可配置，生产默认 0，本地显式配置参考演示额度 100000 分。
- 注册时原子创建机器人双向好友/唯一会话、赠送和欢迎消息/Outbox。自动初始化无登录凭据的系统主体，拒绝占用普通账户 ID。提供配置的内置操作指引回复，与用户消息同事务持久化并通过 WS 推送；重试无重复，拉黑立即生效。
- 复用十个固定测试身份，机器人测试复用 chat-b、注册复用 chat-c。实际应用库只初始化系统机器人，没有测试邮箱。测试只清理隔离库和对应 MinIO 测试对象前缀。
- 全量回归发现清理 Outbox 的无索引 DELETE 与并行业务写入死锁；通过读取测试事件 ID 后按主键删除修复，最终全量回归通过。
- 最终 verify.ps1 -Integration、go vet、verify-linux.ps1 均通过；后者包含真实 MinIO/MySQL 和新增入群图片/并发上传额度/机器人 WS 场景。四个实际服务、认证 RPC 和 MinIO 健康验证通过，迁移 006/007 均非 dirty。
- 接口与部署配置见 backend/docs/MEDIA_WALLET.md。B07 红包、B08 分布式投递及 B09 容器部署/最终验收仍待完成，整体目标保持进行中。

## B07：红包资金闭环（2026-12-16）

- 从 redpacket.api 经 goctl 生成并实现参考四个业务接口及健康接口；服务监听 loopback 8103，使用现有 Access 身份和事务内凭据校验，加入统一启动脚本。
- 元字符串精确解析为分，支持普通/拼手气，最多 200 份、每份 1 分至 200 元；安全随机分配固定次数，修复参考切点算法在小余量时无限循环的问题。
- 扣款、流水/幂等、红包、完整金额池、成员资格快照、红包消息和 Outbox 同事务提交；发送重试不会重复扣款。普通 WS 拒绝伪造红包消息，历史/离线可以恢复真实红包。
- 领取序列化分配一份，领取记录、钱包入账和通知同事务；唯一约束和操作键使重试返回原金额。单聊限定对方，群聊限定发送时成员和当前成员/加入序号，禁止新加入或重新加入者领取旧红包。
- 到期任务扫描数据库，支持重启恢复和多副本幂等；未领取资金退回发送者，即使发送者被禁用。失败事务完整回滚，持久化退避 1–60 秒，不阻塞其他到期红包。
- 新增 cmd/reconcile 的一致快照只读对账，核验金额守恒、完整份额、领取记录与资金流水、扣款/退款归属、持久消息、钱包净额和操作记录；差异返回非零退出码。
- 真实 MySQL 测试覆盖 20 路发送/领取幂等、群金额守恒、加入资格、消息键碰撞回滚、入账后领取记录失败、退款通知失败和重试恢复、后台重启/禁用发送者退款及人工差异检测。HTTP 四接口覆盖鉴权/越权/非法金额/余额不足/精确字符串返回。
- 最终 verify.ps1 -Integration、相关 go vet 和 verify-linux.ps1 均通过；实际五个服务启动健康、认证 RPC 健康，应用库只读对账返回零差异，迁移 008/009 非 dirty。继续复用原有十个固定测试身份。
- 详细语义见 backend/docs/REDPACKETS.md。跨节点即时投递与 Gateway/Kafka 属于 B08，生产容器和完整验收属于 B09，整体目标仍在进行。

## B08：Gateway、服务发现与可靠事件（2026-12-16）

- 实现 Gateway HTTP/WS 代理、精确 CORS、Token 校验和四类后端发现；业务服务再次校验身份，客户端身份 Header 不被信任。登录/刷新与媒体使用稳定 Gateway 地址 10010。
- 新增独立 PROXY_SECRET 私有配置，签名客户端 IP 与时间；后端只接受有效且新鲜的签名选择限流桶，普通转发 Header 不能伪造身份或限流 IP。
- HTTP/Realtime 节点使用独立 etcd lease 续租、自动重注册，拒绝覆盖存活的相同 NodeID；Resolver 使用 revision 快照/监听、撤销和 TTL 处理，失联时限时探测并撤下缓存，恢复后重取快照。
- 新增 Eventbus 进程。Outbox 通过数据库领导锁协调发布器，按消息序号阻止同流越过失败前序；Kafka 全确认后标记发布，失败持久退避 1–60 秒，忙碌时连续排空。
- 使用参考项目锁定版本 kafka-go v0.4.47。每个 Realtime 节点独立稳定消费组，事件匹配本机连接；消息、系统通知、机器人与红包共用已持久化事件路径。主机/容器 Kafka listener 分离，真实 Linux 客户端可用。
- 消费者检查 Envelope 与权威 Outbox 的 ID、topic/key、时间和内容，拒绝伪造消息；数字规范化保留 json.Number。暂时失败保留 offset，坏记录持久死信后跳过，源记录损坏进入隔离表。
- WS 按消息序号和最近通知 ID 去重，写前重查凭据、成员/加入边界、通知归属/已读。客户端重连或序号缺口仍通过历史/离线恢复，不将入队视为客户端已读。
- 新增 Outbox 流索引及安全可恢复的 plain-column CREATE INDEX 迁移支持；实际验证索引 DDL 提交后、迁移标记前中断可继续。原 SQL 历史保持不变。
- 真实 MySQL/Kafka/etcd 测试覆盖发布失败/顺序/领导互斥、双节点 Gateway WS、通知及 HTTP 红包推送、重复去重、坏 JSON/篡改死信、真实生产者连接失败后的补投递、消费组重启恢复、节点撤销重连、lease 丢失/重复节点/TTL 和发现失联保护。
- 最终 verify.ps1 -Integration、全量 go vet ./... 和 verify-linux.ps1 通过；实际七服务健康、认证 RPC、Gateway readyz 200 和匿名资料 401 验证通过，六个独立依赖健康，迁移 010 非 dirty。
- 详细边界和部署配置见 backend/docs/DISTRIBUTED.md。继续使用原十个固定测试身份；整体目标尚待 B09 容器部署和逐项完整验收。

## B09：完整验收与部署维护（2026-12-16）

- 重新读取参考仓库三个 .api / user.proto，独立核对 42 HTTP/6 业务 RPC 清单；全部路径与实现证据齐全。新增 10 个业务 HTTP 补足资料编辑、上传完成/授权、WS 票据、已读和群维护，当前 52 业务路径加两个健康路径。逐项映射见 backend/docs/REFERENCE_HTTP_MATRIX.md，完整 15 项范围复核见 backend/docs/ACCEPTANCE.md。
- 交付统一 scratch 后端镜像及 Compose overlay；八个应用容器均以 10001 运行、只读根文件系统、cap_drop ALL、日志轮转。六个依赖与八个应用真实启动健康，Gateway readyz=200；User RPC 使用服务密钥探测。保留宿主机模式并拒绝端口冲突导致的假成功。
- 从 .api 经 goctl 生成 User/Offline/Red Packet readyz，接入数据库依赖检查；Eventbus/Realtime 增加内部 Prometheus 指标，真实 SQL 测试证明没有采集错误。所有服务/维护程序支持有边界的 *_FILE Secret 注入，配置冲突拒绝启动且不输出值。
- 分离 MinIO 私有操作 endpoint 与公开签名 endpoint，region 显式配置，签名不依赖公开地址可达。修复本地容器 Mailpit 主机名与 SMTP 明文保护冲突：仅显式无认证开发接收器可例外，远程带凭据投递仍要求 TLS。
- 完成 Gateway 可信 TLS 入口 CIDR 配置，仅接受可信直接对端覆盖的单值 X-Real-IP；拒绝全网信任、重复/链式伪造。默认不信任转发头，内部 peer IP 继续使用 HMAC。给出不记录票据查询串的 nginx HTTPS/WS/S3 示例。
- 新增 storagectl 对已发布媒体导出/校验导入/安全 GC；manifest 限量和严格对象格式、SHA256、路径穿越拒绝。backup/restore 提供单事务 SQL、数据库/manifest 校验、显式 Replace、异桶确认和还原后资金对账。发布对象不可变，备份期间禁止并行 GC；Secret 与备份需由部署独立保管。
- acceptance.ps1 在专用 acceptance_test 库/bucket/topic 复用 chat 三角色，真实执行 11 组公开 HTTP/WS/SMTP/S3 场景，包括重启 Realtime、停止 Kafka 后 durable ACK/离线读取/恢复推送、踢人重入边界、红包重试和自动退款、Token/旧 WS 撤销。最终镜像完整场景再次通过，报告 completed=true、accounts=3。
- 对 2 个红包/4 个钱包对账零差异，备份还原至独立 infinitechat_restore_test 库和 infinitechat-restore-test 桶；13 条消息、2 个已发布图片（148 字节）、300000 分余额全部恢复，对象 SHA256 校验和还原资金对账通过。finally 恢复正常应用栈，正常应用库测试邮箱数为 0，所有 14 个容器健康。
- 最终 verify.ps1 -Integration 全部通过（integration 21.558s），全量 go vet ./... 与 contractcheck 通过（missing=[]）；最终 Linux go test -race ./integration 通过（24.683s）。全部测试身份仍为十个固定邮箱，未增加新测试身份。
- B01–B09 的业务与部署验收均完成。剩余由部署填写公网域名/证书、生产 SMTP/SMS、Secret、基础设施地址及容灾配置，见 backend/docs/DEPLOYMENT.md；没有遗留需用户实现的参考后端业务。前端未纳入本次工作。
