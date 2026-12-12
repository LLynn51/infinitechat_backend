# Contacts, direct sessions and transactional notifications

All `/api/contact/:userId/...` routes require an access credential. The path
actor must equal the authenticated user. Response IDs are strings. Request JSON
and response structures are defined in `service/user/api/user.api`.

| Method | Suffix after `/api/contact/:userId` | Behavior |
|---|---|---|
| GET | `/user/search?keyword=...` | Exact user ID, email or phone search |
| GET | `/friend?pageNum=1&pageSize=20&key=...` | Friends including locally blocked contacts, optional nickname filter |
| POST | `/friend/:receiveuserId` | Send a request with optional `msg`, return `applicationId` |
| GET | `/apply` | Paginated sent and received applications |
| GET | `/applyCount` | Pending, unexpired, unread received request count |
| POST | `/application/:status` | Batch process `receiveuserIds`: 1 accept, 2 reject, 3 read |
| GET | `/friend/:friendId` | Profile and current relationship/session |
| POST | `/block/:receiveuserId` | Block a friend |
| DELETE | `/block/:receiveuserId` | Unblock a friend |
| DELETE | `/friend/:receiveuserId` | Delete both directions and hide the direct session |

Pages contain `list`, `total`, `pageNum`, `pageSize`, `pages`, `hasNext` and
`hasPrevious`. Page sizes are limited to 1–100. Batch decisions accept 1–50 unique
sender IDs and apply atomically. Only the recipient can decide a request.

Reading an application has its own read marker and never destroys its pending,
accepted or rejected status. Pending requests expire after seven days. Repeating
an active pending send is idempotent; a rejected/expired/deleted relationship can
be requested again without colliding with the unique sender/recipient key.
Accepting one direction also closes an opposite pending request. Repeating an
accept returns the same existing session.

Every pair has one canonical `direct_session` row with sorted user IDs. Approval
creates/restores its session, both memberships and both friend rows in one
transaction. User rows are locked in ascending order for pair mutations.
Deletion preserves conversation history, hides memberships/session and disables
sending until a new request is accepted. Re-adding restores the same session.
Disabled contacts can still be removed. Non-friend profile results omit email
and phone fields.

The common `ValidateDirect` policy checks exact session/pair identity, both friend
directions, both active memberships and both account states. It reads the database
without stale relationship caches. Blocking either direction rejects sends in
both directions until unblocked. Message persistence will call this policy in its
own transaction using the same user locks in B04.

Notifications are persisted in the same transaction as the domain change, along
with an `event_outbox` row: 101 request, 102 direct session, 105 relationship
change, 106 rejection. Each event has an immutable ID; all payload IDs use JSON
strings. B05 adds notification queries/read state and B08 adds retryable Kafka
publication and multi-node delivery. A pending outbox row is retained until
publication; the current stage does not claim realtime notification delivery.

Tests cover all ten HTTP routes, actor spoofing, unauthorized approval, failed
batch rollback, repeated/concurrent acceptance, unique sessions, block/unblock,
deletion/re-add, reverse requests, expiry renewal, disabled contacts, pagination
validation and exact 64-bit event ID round trips. Alongside the four account HTTP
and domain fixtures, three social identities keep the total at seven distinct
test identities, all confined to the test schema and removed after verification.
