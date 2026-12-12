# Account API and deployment configuration

Start local dependencies using `deploy/local/setup.ps1 -CoreOnly`, then start the
API from the repository root using `deploy/local/run-user.ps1`. HTTP listens on
`127.0.0.1:8104` (the development YAML binds all interfaces; place a private
network and TLS gateway in front when deploying). `GET /healthz` is process
liveness and deliberately does not replace dependency readiness.

## Verification and login

1. `GET /api/user/sendCaptcha?account=you@example.com&purpose=register` sends an
   actual email to the local Mailpit SMTP inbox at `http://127.0.0.1:18025`.
2. `POST /api/user/register` accepts `account`, `password`, `confirmPassword`,
   `nickname`, and `code`. Passwords must contain 10–72 UTF-8 bytes. Registration
   creates a zero-balance account and its first login session atomically.
3. `POST /api/user/loginPassword` accepts `account` and `password`.
4. Alternatively request a code with `purpose=login`, then call
   `POST /api/user/loginCode` with `account` and `code`.
5. For password reset request a code with `purpose=reset`, then call
   `POST /api/user/updatePassword` with `account`, `password`, `confirmPassword`,
   and `code`. Existing sessions are revoked.

Codes expire after five minutes, allow five verification attempts and are
consumed once. Purposes cannot be interchanged. A normal deployment allows one
send per account/purpose per minute and ten send attempts per account per hour.
Failed delivery invalidates the reserved code. Neither API responses nor logs
contain codes. The local inbox is a development-only delivery destination.

## Sessions and identity

Login responses contain `token`, `refreshToken`, `expiresIn`, and user information.
IDs are decimal strings to preserve 64-bit precision. Send `Authorization: Bearer
<token>` on protected calls. These are opaque random credentials, not JWTs;
authoritative session state makes revocation effective on the next request.
Access lasts 15 minutes, refresh has an absolute seven-day lifetime.

- `POST /api/user/auth/refresh` accepts `refreshToken` and returns a complete new
  login response. Both secrets rotate. The previous access secret stops working.
- Reusing a spent refresh credential revokes that session, including credentials
  returned by its successful rotation. Clients must serialize refresh attempts
  and persist the new pair before sending more requests.
- `POST /api/user/logout` revokes the authenticated session and both credentials.
- A new login revokes previous sessions, matching the reference single-login
  policy. Password reset, account disable and soft deletion prevent future access.
- `GET /api/user/getUserInfo` returns the current account. Optional `userId` must
  match the verified account. Client identity headers are ignored and removed.
- `POST /api/user/profile` updates `nickname`, `description`, `gender` for the
  current account. Gender values are 0, 1, or 2.
- `GET /api/user/refresh/uri` returns configured `wsServerUri`. Realtime service
  discovery and WS connection validation are delivered in subsequent stages.

Success responses follow the explicit `.api` contract. Failures use meaningful
HTTP status codes and `{ "code": 401, "message": "..." }`. Responses cannot be
cached. SQL/transport errors are not exposed to callers. Account routes disable
go-zero request logging to keep credentials out of error logs.

## Delivery configuration

`setup.ps1` generates `OTP_SECRET` in the ignored `.env`. All API replicas must
share this secret. Changing it invalidates outstanding codes. Do not use the
example placeholder. Bcrypt cost is 12 by default.

Production SMTP is configured in `Account.SMTPHost`, `SMTPPort`, `SMTPFrom`,
`SMTPUser`, `SMTPPassword`, `SMTPRequireTLS`. Remote SMTP requires STARTTLS and
certificate verification. Only loopback development SMTP can disable TLS.

Phone accounts use the `SMS_URL`/`SMS_KEY` provider adapter. The provider must
accept HTTPS POST with `Authorization: Bearer <SMS_KEY>` and JSON
`{"phone":"13800000000","purpose":"register","code":"..."}`, returning a 2xx
status after accepting delivery. HTTP is allowed only for loopback tests. Without
a configured provider, phone delivery returns 503; there is no fixed-code bypass.

Rate limits use persistent database state and trusted direct peer addresses.
Deployments behind a reverse proxy should also enforce per-client IP limits at
that proxy; the application deliberately ignores client-supplied forwarded IPs.

## Verification

`deploy/local/verify.ps1 -Integration` exercises actual MySQL and SMTP delivery,
generated HTTP routing and handlers, permissions, single-login revocation,
refresh replay/concurrency, logout, profile updates, password reset, code expiry,
failed attempts, delivery failures and purpose isolation. The three fixture
identities are `alice@infinitechat.test`, `bob@infinitechat.test`, and
`http@infinitechat.test`; test rows and newly captured mail are cleaned afterward.
No test accounts are created in the application database.
