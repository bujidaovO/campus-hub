# campus_hub

A campus activity backend built with Go, `net/http`, and MySQL.

Last verified against code commit **`5119633`** (`feat: add UID login and revocable sessions over local HTTPS`).

## Features

- Local HTTPS at `https://127.0.0.1:8080`, a health check, and a zsh client.
- Registration with a database-generated UID and an Argon2id password hash.
- UID and password login with a random Bearer token and a one-hour session.
- Activity listing with stable ordering and offset pagination.
- Activity creation, detail queries, and partial updates persisted in MySQL.
- JSON responses, input validation, and HTTP error classification.
- Automated tests for TLS configuration, HTTP handlers, password verification, and sessions.

**Current access rules.** Activity reads, creation, and updates are public. The server can issue tokens and look up or revoke sessions internally. HTTP handlers do not yet check Bearer tokens or administrator roles.

## Requirements and local configuration

Use Go **1.27.1 or newer**, MySQL, and a local TLS certificate and matching private key. The client instructions assume macOS and zsh.

### Database

For an empty database, select the target database in a MySQL client and run these scripts with a schema owner account in order. Each script creates a table. Skip tables already present and check their definitions before applying later scripts.

1. [001_create_activities.sql](sql/001_create_activities.sql)
2. [002_create_users.sql](sql/002_create_users.sql)
3. [003_create_sessions.sql](sql/003_create_sessions.sql) references `users.id` and deletes a user's sessions when the user is deleted.

The application connects over TCP. Check the grants for the account MySQL actually selects on that connection. The current application uses the following privileges.

| Table | Application privileges |
| --- | --- |
| `activities` | `SELECT`, `INSERT`, `UPDATE` |
| `users` | `SELECT (id, password_hash)`, `INSERT (display_name, password_hash)` |
| `sessions` | `SELECT (token_hash, user_id, expires_at)`, `INSERT (token_hash, user_id, expires_at)`, `DELETE` |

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

In a second zsh terminal, run the following from the repository root. The client needs only the local certificate.

```zsh
source scripts/client.zsh
campus_curl /health
campus_curl "/activities?page=1&page_size=2"
```

`campus_curl` uses `--cacert` with `~/Library/Application Support/campus-hub/tls/cert.pem` for each request. It prints the response body to stdout and the HTTP status to stderr. The optional activity testing page at `/test.html` requires a browser that already trusts the certificate. The client leaves browser and system trust settings unchanged.

Stop the server with Ctrl+C. Close the client shell or run `unfunction campus_curl` to remove the helper from that shell. When retiring this local setup, remove the two TLS settings from `.env.local` and delete the dedicated certificate and key only if no other service uses them.

## API

| Method | Path | Successful response |
| --- | --- | --- |
| GET | `/health` | 200, `{"status":"OK"}` |
| POST | `/register` | 201, generated `uid` |
| POST | `/login` | 200, session `token` with `Cache-Control: no-store` |
| GET | `/activities` | 200, paginated activities |
| POST | `/activities` | 201, generated activity ID |
| GET | `/activities/{id}` | 200, one activity |
| PATCH | `/activities/{id}` | 200, updated activity |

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

Use the UID returned by registration and the same nonempty password, including any spaces. Both endpoints accept one JSON object and reject unknown fields. Registration trims the display name, allows 1–50 Unicode characters after trimming, and permits duplicate names. The database assigns the `user` role. Login requires a numeric UID from 1 through 2147483647.

Login verifies the password with the stored Argon2id salt and parameters. An unknown UID and a wrong password both return 401 with `{"error":"invalid UID or password"}`. Unknown UIDs skip password hashing, so response times can differ.

Each successful login returns a new 43-character, unpadded Base64url token generated from 32 random bytes. The database stores the SHA-256 digest of the token text, the user ID, and a UTC expiration time. The session expires one hour after creation. `GetSessionUserID` accepts only an unexpired match. `DeleteSession` revokes just that session and tolerates repeated deletion. Both functions are internal to [the user package](internal/user/session.go).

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
| 401 | Unknown UID or wrong password (`invalid UID or password`) |
| 404 | Activity does not exist (`activity not found`) |
| 405 | Unsupported method (`method not allowed`), with an `Allow` header |
| 500 | Database or internal failure, with a general client message such as `failed to log in` or `failed to load activity` |

Registration and login log a short failure message without credentials or database error details. The client receives a generic 500 response for internal failures.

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
go test -count=1 -run '^TestActivityDetailHandlerPATCH$' -v ./internal/httpapi
```

At the code commit listed above, **183 test cases** passed with Go 1.27.3 on macOS arm64. The count excludes parent tests that group subtests.

| Location | Cases | Coverage |
| --- | --- | --- |
| [main_test.go](main_test.go) | 4 | TLS environment configuration |
| [internal/httpapi](internal/httpapi) | 137 | Health, activity handlers, registration, login, error responses, and session digest matching |
| [internal/user](internal/user) | 42 | Password hashing and verification, authentication, token generation, session lookup, and revocation |

Separately, a local HTTPS check used the project router, `campus_curl`, and an isolated MySQL instance. It verified registration, login, failure responses, and the stored token digest, UID, and expiry. The check then called the session functions directly to confirm lookup and revocation.

## Manual activity persistence check

1. Start the server with a test database and load `campus_curl` in a second terminal.
2. Create an activity with `POST /activities` and record the returned ID.
3. Query that ID and check its fields.
4. Update it with PATCH, including `open:false`, and query it again.
5. Stop and restart the server, then query the same ID and confirm the values persist.
