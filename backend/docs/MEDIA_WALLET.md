# 对象存储、头像、余额与注册引导

所有业务接口使用 `Authorization: Bearer <access token>`。ID 和分为单位的金额以十进制字符串输出；金额计算使用 int64，不经过浮点数。头像文件可公开读取，聊天文件需要成员权限。

## 图片上传与读取

1. `GET /api/user/uploadUrl?fileName=avatar.png&mime=image/png&purpose=avatar` 获取上传授权。聊天图片使用 `purpose=chat&sessionId=<会话ID>`，并验证当前成员资格。可提供 `size` 作为更小的上传上限。
2. 将响应 `uploadFields` 的全部键值作为 multipart 字段，最后将文件放入 `file` 字段，向 `uploadUrl` 发送 **POST**。`uploadMethod` 为 POST，不能作为原始 PUT 地址使用。成功返回 S3 的 204。
3. `POST /api/user/upload/complete`，JSON `{"uploadId":"..."}`，校验成功返回稳定 `downloadUrl`。头像也可直接进入下一步，后端会先完成校验。
4. `POST /api/user/update/avatar`，JSON `{"uploadId":"..."}` 更新当前用户头像。兼容 `uri` 字段，但必须是这个服务已授权的头像地址；可选 `userId` 必须与身份一致。
5. `GET /api/media/:uploadId` 输出校验后的文件。`GET /api/user/downloadUrl?uploadId=...` 返回有效期 60 秒的 S3 GET 地址。

上传授权五分钟有效，固定私有 bucket、对象键、MIME 与字节上限。支持 PNG/JPEG/GIF；头像最多 2 MiB/4 百万像素，聊天图片最多 5 MiB/16 百万像素。用户最多同时持有 10 个未过期上传授权，按用户行锁串行化检查，HTTP 另限每小时 60 次。

后端检查实际格式、尺寸并完整解码，最多同时处理两张图片。校验后的字节写入独立的内容哈希对象，数据库提交后才发布。原 POST 重放只能改写 pending 对象，不能覆盖已发布文件；重复 complete 返回原结果。`pending/` 配置一天过期的 bucket lifecycle，保留 bucket 中原有其他规则。

聊天消息 `type=1` 的 `body.content` 必须使用当前发送者在同一会话中完成上传的 `downloadUrl`。不能将任意外部 URL、头像文件或他人的图片作为聊天图片发送。读取时检查当前成员资格，其他成员还必须能看到引用该图片的消息序号，遵守加入/重新加入后的历史边界。短期 S3 地址在签发后最长可继续使用 60 秒；严格即时撤销场景使用受保护的 `/api/media/:uploadId`。

`Minio.Endpoint` 是客户端能访问的 S3 地址；`Minio.BaseURL` 是稳定媒体服务地址（部署时通常是 Gateway 公网 HTTPS 域名）。生产环境设置专用私有 bucket 和服务凭据；凭据需要对象读写/删除、bucket 检查及生命周期读写权限，初次创建还需要建 bucket 权限。不得向前端提供这些凭据。S3 跨域上传的 CORS 允许来源按实际前端域名配置。

本地 MinIO 由 `deploy/local/minio/Dockerfile` 从[上游固定 release](https://github.com/minio/minio/releases/tag/RELEASE.2025-10-15T17-29-55Z) 的提交 `9e49d5e7a648f00e26f2246f4dc28e6b07f8c84a` 构建。镜像包含上游 LICENSE，以非 root 用户运行，提供独立健康检查。`setup.ps1 -CoreOnly` 包含 MinIO，私有凭据由忽略的 `.env` 提供。

## 余额与流水

- `GET /api/user/balance/:userId`：仅可查询自己，返回 `balanceFen` 与两位小数 `balance`。
- `GET /api/user/balanceDetail/:userId?pageNum=1&pageSize=20`：自己的流水分页，每页最多 100，返回有符号 `amountFen`、`amount`、类型、关联 ID 与 UTC 时间。

类型为 0 扣款、1 领取、2 退款、3 注册赠送。钱包只提供查询 HTTP 接口；写入由账户/红包领域调用 `wallet.ApplyTx`，在调用者事务中更新余额、流水和操作幂等记录。余额行锁防止超支，检测整数溢出；同一操作键参数冲突返回 409，重试不会重复记账。B07 使用此基础完成红包扣款/领取/退款及对账。

## 注册引导

账户配置 `InitialBalanceFen` 默认 0，`OnboardingBotID` 默认 0（关闭）。本地 YAML 显式使用参考项目的 100000 分演示赠送、系统机器人 ID 123。生产部署应按业务政策设置初始额度。

启用时自动初始化无邮箱、手机号和密码的系统主体；若该 ID 属于普通账户，启动失败并保留原账户。它不增加测试登录身份。可配置 `BotName`、`BotGreeting`、`BotHelp`；未配置时使用内置欢迎语和操作指引。

注册事务一起完成用户、零余额、赠送流水、双向机器人好友、唯一单聊会话、欢迎消息及 Outbox，然后签发凭据。失败全部回滚，重复执行不会重复赠送或发欢迎语。向机器人正常单聊时，用户消息和内置帮助回复原子持久化，双方经过正常好友/成员权限检查。WS 推送两条消息，重试不重复回复；历史/离线接口可以恢复。此功能提供注册帮助，不依赖外部 AI 服务。

## 验证

`deploy/local/verify.ps1 -Integration` 使用隔离 MySQL、Mailpit、MinIO 测试 bucket；`verify-linux.ps1` 对实际依赖运行 Go race。继续复用原有 10 个固定测试邮箱，机器人测试复用 chat-b，注册复用 chat-c；只删除测试库和测试对象前缀。

覆盖真实 POST/GET、MIME/大小校验、重放不可变、头像归属、聊天文件会话和加入历史边界、并发授权上限；钱包重复/冲突、并发防超支和回滚对账；注册后半段失败回滚、赠送/欢迎幂等、机器人 WS 回复与拉黑。
