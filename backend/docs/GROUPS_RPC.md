# Groups, notifications and authenticated User RPC

All public group operations require an access credential. Actor IDs in request
bodies or paths are optional where the authenticated actor is sufficient; if
provided they must match that actor. IDs are decimal strings at HTTP/WS boundaries.

## Groups

| Method | Path | Behavior |
|---|---|---|
| POST | `/api/group` | Create with `memberIds`, optional `name` and `clientRequestId` |
| POST | `/api/group/invite` | Owner/admin invites with `sessionId`, `inviteeIds` |
| POST | `/api/group/kick` | Owner/admin removes `memberIds` |
| POST | `/api/group/exit` | Non-owner exits a group |
| GET | `/api/group/:sessionId/members` | Member-only paginated member list |
| GET | `/api/group/user/:userId` | Current user's paginated groups |
| GET | `/api/group/:sessionId/count` | Member-only membership count |
| POST | `/api/group/transfer` | Owner transfers to active `newOwnerId` |
| POST | `/api/group/role` | Owner sets `targetUserId` to role 1 or 2 |
| POST | `/api/group/dissolve` | Owner dissolves the group |
| POST | `/api/group/rename` | Owner/admin changes the group name |

Roles are 0 owner, 1 administrator, 2 member. A group has exactly one owner.
Administrators cannot remove the owner or other administrators, assign roles or
transfer ownership. Owners must transfer before exiting, or explicitly dissolve.
Group names contain 1–64 characters when supplied for rename; creation can derive
a name automatically. Active membership is limited to 200 including the owner.
Repeated IDs, self-targets and malformed IDs are rejected.

Invited users must be active mutual friends of the inviter. Creation/invitation
reports failed IDs for non-friends, inactive/missing accounts and existing members;
creation requires at least one valid other member. Batch kicking reports invalid
targets without elevating the caller's authority. Disabled contacts remain
removable. Group operations, memberships, read boundaries, notifications and
outbox events commit together.

Supplying a stable `clientRequestId` makes group creation idempotent; repeat the
same request to obtain the original response. Reusing it for different input is
rejected. A dissolved group's request ID is not reusable for a different group.

Group WS requests use `sessionType:1` and omit `receiverId`. The server derives
the sender's role, assigns the durable conversation sequence and snapshots
eligible recipients while holding the group transaction lock. Group sends and
membership changes serialize, so a kicked member cannot send after removal.
New/rejoined members start at the next committed sequence and cannot query or
receive prior membership history, including delayed old push events. History
reply references are checked against this visibility boundary too.

## System notifications

All `/api/offline/notification/:userId/...` paths must belong to the authenticated
actor. Each notification is already persisted in the originating domain transaction.

- `GET /unread` and `/unread/count` return unread items and count.
- `POST /read/:notificationId` marks one; repeating it is harmless.
- `POST /read/batch` accepts `notificationIds` (1–1000 unique IDs). If any item
  belongs to another account or is missing, the entire batch is rejected.
- `POST /read/all` marks the actor's unread items; no notification ID is required.

Mark results include `success` and actual `changed` count. Notification `content`
is a JSON object, not a JSON string containing another document. Notification
IDs remain strings without conversion through floating point. Group event types
are 103 invitation/new group, 104 removal, 107 exit, 108 role change, 109 owner
transfer, 110 dissolution and 111 rename. B08 adds retryable live Kafka delivery
for these durable notifications.

## User RPC

`setup.ps1` generates a private `RPC_SECRET` when absent. Every unary RPC requires
metadata `authorization: Bearer <RPC_SECRET>`. Share it only with trusted backend
services. The local listener binds `127.0.0.1:8105`; production should use a
private network and TLS/mTLS according to deployment topology.

The generated protobuf contract preserves `Health` and adds all six reference
methods: `GetGroupMemberIds`, `GetUserInfo`, `BatchGetUserInfos`,
`GetUserSessionRole`, `ValidateSingleMessage`, `ValidateGroupMessage`.
Batch lookups deduplicate inputs, cap at 100, and omit unavailable users.
Message validators check actual session type/ownership, memberships, account
state and direct friend/block state using the authoritative database. Business
denials return `allowed:false` with a reason/code; invalid transport requests and
store failures use gRPC status errors. There is no robot-type validation bypass.

`cmd/check-rpc` checks the actual authenticated Health RPC using `RPC_SECRET` and
optional `RPC_ADDR`. `start-backend.ps1` builds this probe and starts User API,
User RPC, Offline and Realtime. Core local dependencies now also include etcd;
its health probe calls the binary directly because the image contains no shell.

## Verification

Tests cover all eleven group HTTP operations and five notification operations,
forged actor IDs, unauthorized roles, notification ownership/atomic batches,
idempotent creation, partial invites, group sends, joins/rejoins, queued old
events, concurrent sends/kicks and concurrent ownership transfers. Actual TCP
gRPC tests exercise all methods and reject missing/wrong service authentication.
Existing three chat fixtures are reused; total fixed test identities remain ten.
