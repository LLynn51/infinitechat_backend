# Durable realtime and offline messages

Start the development stack with `deploy/local/setup.ps1 -CoreOnly` and
`deploy/local/start-backend.ps1`. User API listens on 8104, Offline API on 8101,
Realtime health on 8102 and WebSocket on 9101. `stop-backend.ps1` stops only
recorded processes whose executable still matches a path inside this checkout's
ignored `.runtime` directory. All local processes share the same authoritative
MySQL database; test fixtures use a separate `_test` schema.

## Connecting

Native clients may set `Authorization: Bearer <access token>` on the WS upgrade.
Browser clients first call authenticated `POST /api/user/ws/ticket`, then connect
to `ws://127.0.0.1:9101/ws/chat?ticket=<ticket>`. The ticket expires after 30 seconds
and can be consumed once. It is bound to the exact access credential and session;
refreshing or revoking that credential invalidates unused tickets too.

UserId headers, identity query parameters, refresh credentials and access tokens
in URLs are not accepted. Browser Origin must match `AllowedOrigins` in the
Realtime YAML. Missing Origin is allowed for authenticated native clients. Apply
TLS at the production gateway and avoid logging ticket query strings.

Wait for `{"event":"ready"}` before sending. The server reads at most 64 KiB per
frame, uses one writer goroutine per connection, bounds each outbound queue, and
disconnects slow clients. Protocol ping/pong and text `ping` keep connections
alive. Session expiry/revocation is checked before every business send and push,
and periodically when idle (two seconds by default). Refresh requires reconnecting
with the new credential or ticket.

## Sending and confirming

```json
{
  "sessionId": "123",
  "receiverId": "456",
  "sessionType": 0,
  "type": 0,
  "clientMessageId": "device-a:unique-123",
  "body": {"content": "hello", "replyId": "789"}
}
```

`replyId` is optional and must belong to the same conversation. Sender identity
comes from the connection; supplying a different `senderId` is rejected. Message
type 0 is text, 1 an HTTPS image URL, and 2 a short emoji payload. Client-created
red-packet or robot messages are rejected. B05 adds group sends; B07 adds server
red-packet events. Client message IDs are 1–64 ASCII letters/digits or `_.:-`.

A success frame is `{"event":"ack","ack":{...}}`. Its ack contains `messageId`,
`sessionId`, `seq`, `clientMessageId`, `durable:true`, and `duplicate`. It confirms
the MySQL transaction committed, not that the recipient read the message.
Messages use `{"event":"message","message":{...}}`. IDs and sequence numbers
are decimal strings; `createdTime` is UTC RFC3339 with fractional precision.

Retry an unconfirmed send with exactly the same client ID and payload. It returns
the same persisted message/sequence with `duplicate:true` and does not create a
second database row or outbox event. Reusing the ID with another payload returns
409. Validation/storage failures use `{"event":"error","error":{...}}`, including
the client message ID. There is no success ack before durable commit.

Messages, sequence updates, dedupe records and delivery outbox events are one SQL
transaction. Pair/user locks serialize permission changes and the send; an
authenticated send also locks its session credential against logout/rotation.
Both friend directions, exact session ownership, memberships and account states
are checked. Local push is an optimization after commit. If a process stops in
that window, the persisted message remains replayable and its outbox remains for
B08 retryable publication. Clients dedupe pushed/replayed messages by message ID
and order them by conversation sequence. Cross-node Kafka delivery is B08.

## Offline and read state

All endpoints require the current access credential.

- `GET /api/offline/data?pageNum=1&pageSize=20` returns `{list:[...]}` conversation
  summaries with `lastSeq`, `readSeq`, unread `count`, and nullable `lastMessage`.
  Optional `userId` must equal the authenticated actor. Reading it never clears
  state. Unread counts exclude the actor's own sends.
- `POST /api/offline/messages` accepts `sessionId`, optional `afterSeq`, and
  `limit` (1–100, default 30). Without `afterSeq`, replay starts after the stored
  read position. Results are ascending conversation sequence order.
- `POST /api/offline/historical/messages` accepts `sessionId`, optional
  `beforeSeq` and `limit`. Without a cursor it starts from the latest message;
  results are descending sequence order.
- Both pages return `{list,nextCursor,hasMore}`. Keep requesting with the returned
  cursor until `hasMore` is false. Sequence cursors replace ambiguous time-only
  cursors and are stable even when many messages share a timestamp.
- `POST /api/offline/read` accepts `sessionId` and `seq`. This explicitly marks
  through that sequence as read. Read positions cannot decrease or advance beyond
  the conversation's committed sequence. Replay/history requests do not mark read.

Only active conversation members can fetch history or change read state. There
is no Redis hot/cold boundary that can hide recent persisted messages. Restarting
the service reconstructs conversation summaries and cursors directly from MySQL.

## Verification

`verify.ps1 -Integration` covers real HTTP/WS/SMTP/MySQL, concurrent sequence
allocation, duplicate payload conflicts, sender spoofing, one-use/expired tickets,
Origin rejection, blocked sends, durable acks, injected storage failures, history
pagination with equal timestamps, replay, monotonic read positions, unauthorized
reads, and live connection closure on refresh/logout/expiry. `verify-linux.ps1`
runs the messaging integration suite with Go's race detector in a Linux container.
Three chat fixture identities bring the complete suite to ten fixed test
identities; later stages reuse these fixtures rather than creating more accounts.
