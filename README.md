# campus_hub

A campus activity backend built with Go, `net/http`, and MySQL.

This guide describes code commit **`131438d`**. Anyone can read activities. Only administrators can create or update them.

## Features

- Local HTTPS at `https://127.0.0.1:8080`, a health check, and a zsh client.
- Registration with a database-generated UID and an Argon2id password hash.
- UID and password login with a random Bearer token and a one-hour session.
- A protected `GET /me` endpoint that returns the current session owner's UID.
- Activity listing with stable ordering and offset pagination.
- Activity details and administrator-only creation and partial updates backed by MySQL.
- JSON responses, input validation, and HTTP error classification.
- Automated tests for TLS, registration, login, sessions, activity permissions, and error handling.

## Requirements and local configuration

Use Go **1.27.1 or newer**, MySQL, and a local TLS certificate and matching private key. The client instructions assume macOS and zsh.

### Database

For an empty database, select the target database in a MySQL client and run these scripts with a schema owner account in order. Each script creates a table. Skip tables already present and check their definitions before applying later scripts.

1. [001_create_activities.sql](sql/001_create_activities.sql)
2. [002_create_users.sql](sql/002_create_users.sql)
3. [003_create_sessions.sql](sql/003_create_sessions.sql) references `users.id` and deletes a user's sessions when the user is deleted.

All three scripts were verified in order on an empty MySQL 8.4.13 database. The application connects over TCP. Check the grants for the account MySQL actually selects on that connection. The current application uses the following privileges.

| Table | Application privileges |
| --- | --- |
| `activities` | `SELECT`, `INSERT`, `UPDATE` |
| `users` | `SELECT (id, password_hash, role)`, `INSERT (display_name, password_hash)` |
| `sessions` | `SELECT (token_hash, user_id, expires_at)`, `INSERT (token_hash, user_id, expires_at)`, `DELETE` |

The application reads `users.role` for each protected activity write. Keep role assignment with a separate database operator. Leave `INSERT` and `UPDATE` on the `role` column off the application account.

### Server configuration

Define these seven variables in the Git-ignored `.env.local` file in the repository root.

```text
DB_HOST
DB_PORT
DB_NAME
DB_USER
DB_PASSWORD
TLS_CERT_FILE
TLS_KEY_FILE
```

Set `TLS_CERT_FILE` and `TLS_KEY_FILE` to the certificate and key paths. The local setup keeps `cert.pem` and `key.pem` in `~/Library/Application Support/campus-hub/tls/` with mode `600`. Quote paths containing spaces in `.env.local`. The certificate must cover the IP address `127.0.0.1`. Keep private keys, passwords, tokens, and connection strings out of Git.

## Run

From the repository root, load the server configuration and start the service.

```zsh
set -a
source .env.local
set +a
go run .
```

The service connects to MySQL at startup and listens only on `https://127.0.0.1:8080`. Missing configuration, a failed database connection, an unusable certificate or key, or a busy port prevents startup.

In a second zsh terminal, run the following from the repository root. The client needs only the local certificate. The login examples use macOS `/usr/bin/plutil` to read JSON fields.

```zsh
source scripts/client.zsh
campus_curl /health
campus_curl "/activities?page=1&page_size=2"
```

`campus_curl` uses `--cacert` with `~/Library/Application Support/campus-hub/tls/cert.pem` for each request. It prints the response body to stdout and the HTTP status to stderr. The client leaves browser and system trust settings unchanged.

The optional `/test.html` page requires a browser that trusts the certificate. It has no Bearer token input. Use the page for public reads and `campus_curl --bearer` for protected requests.

Stop the server with Ctrl+C. Close the client shell or run `unfunction campus_curl` to remove the helper from that shell. When retiring this local setup, remove the two TLS settings from `.env.local` and delete the dedicated certificate and key only if no other service uses them.

## API

| Method | Path | Access | Successful response |
| --- | --- | --- | --- |
| GET | `/health` | Public | 200, `{"status":"OK"}` |
| POST | `/register` | Public | 201, generated `uid` |
| POST | `/login` | Public | 200, session `token` with `Cache-Control: no-store` |
| GET | `/me` | Valid session | 200, session owner's `uid` with `Cache-Control: no-store` |
| GET | `/activities` | Public | 200, paginated activities |
| POST | `/activities` | Administrator | 201, generated activity ID |
| GET | `/activities/{id}` | Public | 200, one activity |
| PATCH | `/activities/{id}` | Administrator | 200, updated activity |

JSON responses use `Content-Type: application/json`. Send JSON request bodies with the same content type. IDs in detail and update requests must be positive integers.

### Register and log in

These calls create a user and a session in the configured database. Use a test database. At each prompt, enter one line of JSON. The helper hides typed input. The login command discards the response body so the token stays out of the terminal.

```zsh
campus_curl /register --json @-
campus_curl /login --json @- > /dev/null
```

| Request | Example input at the prompt | Expected result |
| --- | --- | --- |
| Register | `{"display_name":"Taylor","password":"<test password>"}` | 201 with a UID, for example `{"uid":7}` |
| Log in | `{"uid":7,"password":"<test password>"}` | 200 with a JSON `token` field |

Use the UID returned by registration and the same nonempty password, including any spaces. Both endpoints accept one JSON object and reject unknown fields. Registration trims the display name, allows 1–50 Unicode characters after trimming, and permits duplicate names. The database assigns the `user` role. Registration rejects a supplied `role` field. Login requires a numeric UID from 1 through 2147483647.

Login verifies the password with the stored Argon2id salt and parameters. An unknown UID and a wrong password both return 401 with `{"error":"invalid UID or password"}`. Unknown UIDs skip password hashing, so response times can differ.

Each successful login returns a new 43-character, unpadded Base64url token generated from 32 random bytes. The database stores the SHA-256 digest of the token text, the user ID, and a UTC expiration time. The session expires one hour after creation. `GetSessionUserID` accepts only an unexpired match. `DeleteSession` revokes just that session and tolerates repeated deletion. Both functions are internal to [the user package](internal/user/session.go). There is no HTTP logout endpoint.

### Identify the current user

Send the token from `POST /login` in a single `Authorization` header. The server accepts the Bearer scheme case-insensitively and preserves the token's case.

```http
GET /me HTTP/1.1
Host: 127.0.0.1:8080
Authorization: Bearer <token-from-login>
```

For a session belonging to UID 7, the response is `200 OK` with `{"uid":7}`. The server takes the UID from the active session. Query parameters such as `uid` and `role` cannot change it. This lookup requires no additional privileges on `users`.

To log in and call `/me` in one step on macOS, enter the login JSON at the hidden prompt. The subshell keeps the token out of the command history and discards the variable on exit.

```zsh
(
  set -o pipefail
  token=$(campus_curl /login --json @- | /usr/bin/plutil -extract token raw -o - -) || exit 1
  printf '%s\n' "$token" | campus_curl /me --bearer
)
```

You can also run `campus_curl /me --bearer` and enter the raw token without the `Bearer` prefix at the hidden prompt. When combining `--bearer` with `--json @-`, supply the token on the first line and the JSON body on the second.

Missing, repeated, malformed, unknown, expired, or revoked credentials return `401` with `WWW-Authenticate: Bearer`. A session lookup failure returns `500`. Other methods on `/me` return `405` with `Allow: GET`.

### Prepare a local administrator

Register a dedicated test user and record the returned UID. Start the MySQL client from the repository root using an account authorized to change roles. Select the **test database**, verify the target UID, then replace `<uid>` with that number in the following commands. Run both lines in the same MySQL session.

```sql
SET @target_uid = <uid>, @target_role = 'admin';
SOURCE scripts/set-local-role.sql
```

Check that [set-local-role.sql](scripts/set-local-role.sql) returns the intended ID and `admin`. To revoke access, repeat both lines with the same UID and `'user'` in place of `'admin'`. Confirm the returned role is `user`.

For each activity write, the server validates the session and reads the current role for its UID before validating the activity ID or body. Only `admin` passes. A role change takes effect on the next write with the same token. Client-supplied IDs, roles, or custom headers cannot grant access.

### List activities

```text
GET /activities?page=1&page_size=2
```

```json
{
  "data": [
    {"id": 1, "name": "Go Workshop", "capacity": 30, "open": true},
    {"id": 2, "name": "Database Workshop", "capacity": 40, "open": false}
  ],
  "page": 1,
  "page_size": 2
}
```

`page` defaults to 1 and must be at least 1. `page_size` defaults to 10 and must be between 1 and 100. Each parameter may occur once. Blank values, decimals, surrounding whitespace, invalid integers, and offset overflow return 400.

The database query orders activities by `id ASC` and uses `OFFSET = (page - 1) * page_size`. A valid page beyond the available records returns 200 with an empty array.

```json
{"data": [], "page": 3, "page_size": 100}
```

### Get one activity

```text
GET /activities/7
```

```json
{"id": 7, "name": "Go Workshop", "capacity": 30, "open": true}
```

An invalid ID returns 400. A positive integer ID with no matching activity returns 404.

### Create an activity

Requires `Authorization: Bearer <token-from-login>` for an administrator.

```text
POST /activities
```

```json
{"name": "Go Workshop", "capacity": 30}
```

A successful request returns 201 with the generated ID.

```json
{"id": 7}
```

The database generates the ID, and the application creates the activity with `open=true`. The name must contain a non-whitespace character, and capacity must be a positive integer.

### Partially update an activity

Requires `Authorization: Bearer <token-from-login>` for an administrator.

```text
PATCH /activities/7
```

```json
{"capacity": 40, "open": false}
```

```json
{"id": 7, "name": "Go Workshop", "capacity": 40, "open": false}
```

Supported fields are `name`, `capacity`, and `open`. Omitted fields retain their existing values. An explicit `open:false` closes the activity. A supplied name must contain a non-whitespace character, and supplied capacity must be positive.

For an existing activity, an empty update such as `{}` returns 400. The current implementation checks existence before checking for empty updates. A valid update targeting a missing activity returns 404. Updating an existing activity to its current value still returns 200, even if MySQL reports zero affected rows.

The update flow queries the activity, executes a parameterized `UPDATE`, and queries the updated activity for the response. Concurrency consistency across those operations remains a follow-up item.

## Error responses

API handlers report errors in a JSON object with an `error` field.

```json
{"error": "activity not found"}
```

| Status | Meaning and representative messages |
| --- | --- |
| 400 | Malformed JSON, missing password, invalid UID or display name, invalid activity ID or fields, empty update, or invalid pagination |
| 401 | `/login` rejects an unknown UID or wrong password (`invalid UID or password`). `/me` and protected activity writes reject missing or invalid sessions (`unauthorized`) with `WWW-Authenticate: Bearer`. |
| 403 | A signed-in user without the `admin` role attempts to create or modify an activity (`forbidden`). |
| 404 | Activity does not exist (`activity not found`) |
| 405 | Unsupported method (`method not allowed`), with an `Allow` header |
| 500 | Database or internal failure, with a general client message such as `failed to verify session`, `failed to log in`, or `failed to load activity` |

If the user disappears between session and role lookups, the write returns 401. Other role lookup failures return 500 (`internal server error`). Authentication and role checks log internal errors without including credentials or database error details.

## Automated tests

Run the suite and additional checks from the repository root. These tests use mock database connections and run without a configured MySQL server or local TLS files.

```bash
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
```

To run a single group during development, select its test name.

```bash
go test -count=1 -run '^TestLoginHandler' -v ./internal/httpapi
go test -count=1 -run '^Test(ParseBearerToken|RequireLogin|MeHandler)' -v ./internal/httpapi
go test -count=1 -run '^Test(RequireAdmin|ActivityPublicReads|ActivityWrite|ActivityDetailHandlerPATCH)' -v ./internal/httpapi
go test -count=1 -run '^TestGetRole$' -v ./internal/user
```

The suite for `131438d` passed **261 test cases** on macOS arm64 with Go 1.27.3. Counts exclude parent tests that group subtests.

| Location | Cases | Coverage |
| --- | --- | --- |
| [main_test.go](main_test.go) | 4 | TLS environment configuration |
| [internal/httpapi](internal/httpapi) | 210 | Health, registration, login, session checks, `/me`, public reads, administrator writes, and error responses |
| [internal/user](internal/user) | 47 | Password hashing and verification, authentication, roles, token generation, session lookup, and revocation |

Separate HTTPS checks against isolated MySQL instances covered registration, login, the stored session digest, UID, expiry, and `GET /me`. The endpoint returned the session owner's UID even when the request supplied a different UID and role. It returned 200 one second before expiry, 401 at expiry and after revocation, and 500 when the database was unavailable. Revoking one session left another session for the same user valid.

The access checks used an isolated MySQL instance and 75 HTTPS requests. Of these, 64 exercised the API and 11 tested the client helper. Anonymous writes returned 401, ordinary users received 403, and administrators received 201 for creation and 200 for updates. Promotion and demotion took effect within the same session. Removing read access to `users.role` caused writes to return 500 while public reads and `/me` continued to work.

## Manual activity persistence check

Use a test database. Start the server, load `scripts/client.zsh` in a second terminal, then [register a test user](#register-and-log-in) and [grant that UID administrator access](#prepare-a-local-administrator). The following block creates one activity. Enter the administrator's login JSON at the hidden prompt.

```zsh
(
  set -o pipefail
  token=$(campus_curl /login --json @- | /usr/bin/plutil -extract token raw -o - -) || exit 1
  activity_id=$(
    printf '%s\n' "$token" | campus_curl /activities --bearer \
      --json '{"name":"Go Workshop","capacity":30}' |
      /usr/bin/plutil -extract id raw -o - -
  ) || exit 1
  printf 'Activity ID: %s\n' "$activity_id"
  campus_curl "/activities/$activity_id"
  printf '%s\n' "$token" | campus_curl "/activities/$activity_id" -X PATCH \
    --bearer --json '{"open":false}'
  campus_curl "/activities/$activity_id"
)
```

Check for 201 on creation, 200 on the reads and update, and a change from `"open":true` to `"open":false`. Record the printed activity ID. Restart the Go service against the same database, then run `campus_curl /activities/7` with the recorded activity ID in place of `7`. Confirm that the same activity still has capacity 30 and remains closed. Revoke the test user's administrator role when finished.

**Verified on `131438d`.** A separate HTTPS server connected to the same MySQL database before and after a restart of the Go process. All four requests (list and detail before and after restart) returned 200. Both views showed the same activity with capacity 30 and `open: false` throughout. The check used read-only requests and left the original server running.
