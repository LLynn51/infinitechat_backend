# 参考 HTTP 契约逐项映射

基线 infinitechatgo `52c4009bd62da9657d6e63cb2b263f40c3d83b00`。路径参数名称和末尾斜线规范化后比较；每条同时关联真实行为集成测试。契约检查只证明路由和证据存在，行为结论依赖执行测试、故障场景及 [完整验收记录](ACCEPTANCE.md)。

| 方法 | 参考路径 | 行为集成证据 |
|---|---|---|
| GET | `/api/user/sendCaptcha` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| POST | `/api/user/loginPassword` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| POST | `/api/user/loginCode` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| POST | `/api/user/register` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| POST | `/api/user/logout` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| GET | `/api/user/getUserInfo` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| POST | `/api/user/updatePassword` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| GET | `/api/user/refresh/uri` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| GET | `/api/user/uploadUrl` | [TestIntegrationMediaAndWalletHTTP](../integration/media_wallet_test.go) |
| POST | `/api/user/update/avatar` | [TestIntegrationMediaAndWalletHTTP](../integration/media_wallet_test.go) |
| GET | `/api/user/balance/:userId` | [TestIntegrationMediaAndWalletHTTP](../integration/media_wallet_test.go) |
| GET | `/api/user/balanceDetail/:userId` | [TestIntegrationMediaAndWalletHTTP](../integration/media_wallet_test.go) |
| POST | `/api/user/auth/refresh` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| GET | `/api/contact/:userId/user/search` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| GET | `/api/contact/:userId/friend` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| POST | `/api/contact/:userId/friend/:receiveuserId` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| GET | `/api/contact/:userId/apply` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| GET | `/api/contact/:userId/applyCount` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| DELETE | `/api/contact/:userId/friend/:receiveuserId` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| POST | `/api/contact/:userId/block/:receiveuserId` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| DELETE | `/api/contact/:userId/block/:receiveuserId` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| POST | `/api/contact/:userId/application/:status` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| GET | `/api/contact/:userId/friend/:friendId` | [TestIntegrationHTTPAccountsAndSMTP](../service/user/api/internal/handler/accounts_integration_test.go) |
| POST | `/api/group` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| POST | `/api/group/invite` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| POST | `/api/group/kick` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| POST | `/api/group/exit` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| GET | `/api/group/:sessionId/members` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| GET | `/api/group/user/:userId` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| GET | `/api/group/:sessionId/count` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| GET | `/api/offline/data` | [TestIntegrationWebSocketOfflineReplayAndRevocation](../integration/websocket_test.go) |
| POST | `/api/offline/messages` | [TestIntegrationWebSocketOfflineReplayAndRevocation](../integration/websocket_test.go) |
| POST | `/api/offline/historical/messages` | [TestIntegrationWebSocketOfflineReplayAndRevocation](../integration/websocket_test.go) |
| GET | `/api/offline/notification/:userId/unread` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| GET | `/api/offline/notification/:userId/unread/count` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| POST | `/api/offline/notification/:userId/read/:notificationId` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| POST | `/api/offline/notification/:userId/read/batch` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| POST | `/api/offline/notification/:userId/read/all` | [TestIntegrationGroupAndNotificationHTTP](../integration/group_http_rpc_test.go) |
| POST | `/api/chat/redPacket/send` | [TestIntegrationPacketHTTP](../integration/packet_http_test.go) |
| POST | `/api/chat/redPacket/receive` | [TestIntegrationPacketHTTP](../integration/packet_http_test.go) |
| GET | `/api/chat/redPacket` | [TestIntegrationPacketHTTP](../integration/packet_http_test.go) |
| GET | `/api/chat/redPacket/basic` | [TestIntegrationPacketHTTP](../integration/packet_http_test.go) |
