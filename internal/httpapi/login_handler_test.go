package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

const loginLookupSQL = "SELECT password_hash FROM users WHERE id = ?"
const loginInsertSQL = `
	INSERT INTO sessions (token_hash, user_id, expires_at)
	VALUES (?, ?, UTC_TIMESTAMP() + INTERVAL 1 HOUR)
`

func postLogin(router http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// 让登录读取注册真正写入的 Argon2id 编码，测试里不用再实现一次密码哈希。
type registeredHash string

func (h *registeredHash) Match(value driver.Value) bool {
	s, ok := value.(string)
	if !ok || !strings.HasPrefix(s, "$argon2id$") {
		return false
	}
	*h = registeredHash(s)
	return true
}

// 记录写入 sessions 的摘要，等拿到 HTTP 响应后再比对。
type loginTokenHash [sha256.Size]byte

func (h *loginTokenHash) Match(value driver.Value) bool {
	digest, ok := value.([]byte)
	if !ok || len(digest) != len(h) {
		return false
	}
	copy(h[:], digest)
	return true
}

func TestLoginHandler(t *testing.T) {
	password := " " + rand.Text() + " "
	body := `{"uid":7,"password":"` + password + `"}`
	var encoded registeredHash
	db, mock := newMockDB(t)
	mock.ExpectExec(insertUserSQL).WithArgs("同学", &encoded).
		WillReturnResult(sqlmock.NewResult(7, 1))
	rec := postRegistration(NewRouter(db), `{"display_name":"同学","password":"`+password+`"}`)
	var registered RegisterResponse
	assertJSONResponse(t, rec, http.StatusCreated, &registered)
	if registered.UID != 7 || encoded == "" {
		t.Fatal("registration did not provide the expected UID and stored hash")
	}

	t.Run("login after registration", func(t *testing.T) {
		logs := captureTestLogs(t)
		db, mock := newMockDB(t)
		var stored loginTokenHash
		mock.ExpectQuery(loginLookupSQL).WithArgs(7).
			WillReturnRows(sqlmock.NewRows([]string{"password_hash"}).AddRow(string(encoded)))
		mock.ExpectExec(loginInsertSQL).WithArgs(&stored, 7).
			WillReturnResult(sqlmock.NewResult(0, 1))

		rec := postLogin(NewRouter(db), body)
		var response map[string]string
		assertJSONResponse(t, rec, http.StatusOK, &response)
		assertNoRegistrationLeaks(t, rec, logs.String(), strings.TrimSpace(password))
		token := response["token"]
		raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
		if len(response) != 1 || err != nil || len(raw) != 32 || len(token) != 43 {
			t.Fatal("expected only a Base64url session token")
		}
		if sha256.Sum256([]byte(token)) != stored {
			t.Fatal("login response token does not match the stored session digest")
		}
		if rec.Result().Header.Get("Cache-Control") != "no-store" {
			t.Error("expected no-store for the login response")
		}
		if strings.Contains(logs.String(), token) {
			t.Error("token leaked in server log")
		}
	})

	dbErr := errors.New("private database error details")
	rows := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"password_hash"}) }
	tests := []struct {
		name       string
		body       string
		rows       *sqlmock.Rows
		queryErr   error
		insertErr  error
		wantStatus int
		wantError  string
	}{
		{
			name: "wrong password without original spaces", body: strings.Replace(body, password, strings.TrimSpace(password), 1),
			rows:       rows().AddRow(string(encoded)),
			wantStatus: http.StatusUnauthorized, wantError: "invalid UID or password",
		},
		{
			name: "unknown UID", body: body, rows: rows(),
			wantStatus: http.StatusUnauthorized, wantError: "invalid UID or password",
		},
		{
			name: "invalid stored hash", body: body, rows: rows().AddRow("invalid"),
			wantStatus: http.StatusInternalServerError, wantError: "failed to log in",
		},
		{
			name: "lookup failure", body: body, queryErr: dbErr,
			wantStatus: http.StatusInternalServerError, wantError: "failed to log in",
		},
		{
			name: "session insert failure", body: body,
			rows: rows().AddRow(string(encoded)), insertErr: dbErr,
			wantStatus: http.StatusInternalServerError, wantError: "failed to log in",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureTestLogs(t)
			db, mock := newMockDB(t)
			query := mock.ExpectQuery(loginLookupSQL).WithArgs(7)
			if tc.queryErr != nil {
				query.WillReturnError(tc.queryErr)
			} else {
				query.WillReturnRows(tc.rows)
			}
			if tc.insertErr != nil {
				mock.ExpectExec(loginInsertSQL).WithArgs(sqlmock.AnyArg(), 7).WillReturnError(tc.insertErr)
			}

			rec := postLogin(NewRouter(db), tc.body)
			assertJSONError(t, rec, tc.wantStatus, tc.wantError)
			assertNoRegistrationLeaks(t, rec, logs.String(), strings.TrimSpace(password))
			if strings.Contains(logs.String(), dbErr.Error()) {
				t.Error("database error details leaked in server log")
			}
		})
	}
}

func TestLoginHandlerInvalidInput(t *testing.T) {
	// 这些请求都应该在查询数据库之前被拒绝。
	router := NewRouter(nil)
	password := rand.Text()
	body := `{"uid":7,"password":"` + password + `"}`
	tests := []struct {
		name, body, wantError string
	}{
		{"empty body", "", "invalid request body"},
		{"malformed JSON", `{"uid":`, "invalid request body"},
		{"string UID", `{"uid":"7","password":"` + password + `"}`, "invalid request body"},
		{"fractional UID", `{"uid":1.5,"password":"` + password + `"}`, "invalid request body"},
		{"numeric password", `{"uid":7,"password":123}`, "invalid request body"},
		{"unknown field", `{"uid":7,"password":"` + password + `","role":"admin"}`, "invalid request body"},
		{"second JSON value", body + " {}", "invalid request body"},
		{"trailing text", body + " junk", "invalid request body"},
		{"missing UID", `{"password":"` + password + `"}`, "invalid UID"},
		{"zero UID", `{"uid":0,"password":"` + password + `"}`, "invalid UID"},
		{"negative UID", `{"uid":-1,"password":"` + password + `"}`, "invalid UID"},
		{"UID exceeds MySQL INT", `{"uid":2147483648,"password":"` + password + `"}`, "invalid UID"},
		{"missing password", `{"uid":7}`, "password is required"},
		{"empty password", `{"uid":7,"password":""}`, "password is required"},
		{"null password", `{"uid":7,"password":null}`, "password is required"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureTestLogs(t)
			rec := postLogin(router, tc.body)
			assertJSONError(t, rec, http.StatusBadRequest, tc.wantError)
			assertNoRegistrationLeaks(t, rec, logs.String(), password)
		})
	}
}

func TestLoginHandlerMethodNotAllowed(t *testing.T) {
	router := NewRouter(nil)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			req := httptest.NewRequest(method, "/login", nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			assertJSONError(t, rec, http.StatusMethodNotAllowed, "method not allowed")
			if rec.Header().Get("Allow") != http.MethodPost {
				t.Error("expected Allow: POST")
			}
		})
	}
}
