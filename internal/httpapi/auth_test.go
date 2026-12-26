package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestParseBearerToken(t *testing.T) {
	// 用示意值测试请求头格式，不连接数据库。
	const token = "AbC_9-x"
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	tests := []struct {
		name   string
		values []string
		want   string
		wantOK bool
	}{
		{"missing", nil, "", false},
		{"empty header", []string{""}, "", false},
		{"original token", []string{"Bearer " + token}, token, true},
		{"all Base64URL characters", []string{"Bearer " + alphabet}, alphabet, true},
		{"mixed case scheme", []string{"bEaReR " + token}, token, true},
		{"multiple spaces", []string{"Bearer   " + token}, token, true},
		{"wrong scheme", []string{"Basic " + token}, "", false},
		{"no separator", []string{"Bearer" + token}, "", false},
		{"missing token", []string{"Bearer"}, "", false},
		{"blank token", []string{"Bearer   "}, "", false},
		{"tab separator", []string{"Bearer\t" + token}, "", false},
		{"extra word", []string{"Bearer " + token + " extra"}, "", false},
		{"tab in token", []string{"Bearer AbC\t9-x"}, "", false},
		{"comma in token", []string{"Bearer AbC,9-x"}, "", false},
		{"at sign in token", []string{"Bearer AbC@9-x"}, "", false},
		{"non-ASCII in token", []string{"Bearer AbC中9-x"}, "", false},
		{"base64 plus", []string{"Bearer AbC+9-x"}, "", false},
		{"base64 slash", []string{"Bearer AbC/9-x"}, "", false},
		{"padding", []string{"Bearer " + token + "="}, "", false},
		{"dot", []string{"Bearer AbC.9-x"}, "", false},
		{"tilde", []string{"Bearer AbC~9-x"}, "", false},
		{"two credentials in one value", []string{"Bearer abc,Bearer xyz"}, "", false},
		{"identical duplicates", []string{"Bearer " + token, "Bearer " + token}, "", false},
		{"different duplicates", []string{"Bearer " + token, "Bearer xyz"}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/me", nil)
			for _, value := range tt.values {
				req.Header.Add("Authorization", value)
			}

			got, ok := parseBearerToken(req)
			if ok != tt.wantOK {
				t.Fatalf("got ok=%t, want %t", ok, tt.wantOK)
			}
			if got != tt.want {
				t.Error("unexpected token text")
			}
		})
	}
}

const sessionLookupSQL = `
	SELECT user_id
	FROM sessions
	WHERE token_hash = ? AND expires_at > UTC_TIMESTAMP()
`

func TestRequireLogin(t *testing.T) {
	token := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	digest := sha256.Sum256([]byte(token))
	bearer := "Bearer " + token
	dbErr := errors.New("private session lookup details")
	rows := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"user_id"}) }

	tests := []struct {
		name       string
		headers    []string
		rows       *sqlmock.Rows
		queryErr   error
		wantUID    int
		wantStatus int
	}{
		{
			name: "session owner overrides client claims", headers: []string{"bEaReR   " + token},
			rows: rows().AddRow(7), wantUID: 7,
		},
		{name: "missing credentials", wantStatus: http.StatusUnauthorized},
		{name: "malformed credentials", headers: []string{"Basic " + token}, wantStatus: http.StatusUnauthorized},
		{name: "duplicate headers", headers: []string{bearer, bearer}, wantStatus: http.StatusUnauthorized},
		{
			// 未知、过期和已撤销的凭据在这条查询中都没有有效记录。
			name: "no active session", headers: []string{bearer},
			rows: rows(), wantStatus: http.StatusUnauthorized,
		},
		{
			name: "query failure", headers: []string{bearer},
			queryErr: dbErr, wantStatus: http.StatusInternalServerError,
		},
		{
			name: "scan failure", headers: []string{bearer},
			rows: rows().AddRow(nil), wantStatus: http.StatusInternalServerError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureTestLogs(t)
			db, mock := newMockDB(t)
			if tt.queryErr != nil {
				mock.ExpectQuery(sessionLookupSQL).WithArgs(digest[:]).WillReturnError(tt.queryErr)
			} else if tt.rows != nil {
				mock.ExpectQuery(sessionLookupSQL).WithArgs(digest[:]).WillReturnRows(tt.rows)
			}

			req := httptest.NewRequest(http.MethodGet, "/me?uid=999&role=admin", nil)
			for _, value := range tt.headers {
				req.Header.Add("Authorization", value)
			}
			rec := httptest.NewRecorder()
			uid, ok := requireLogin(db, rec, req)
			if uid != tt.wantUID || ok != (tt.wantUID != 0) {
				t.Fatalf("unexpected login result: uid=%d, ok=%t", uid, ok)
			}

			switch tt.wantStatus {
			case http.StatusUnauthorized:
				assertJSONError(t, rec, tt.wantStatus, "unauthorized")
				if rec.Result().Header.Get("WWW-Authenticate") != "Bearer" {
					t.Error("expected a Bearer challenge")
				}
			case http.StatusInternalServerError:
				assertJSONError(t, rec, tt.wantStatus, "failed to verify session")
				if logs.Len() == 0 {
					t.Error("expected an internal error log")
				}
			default:
				// 成功后仍能由调用方决定响应状态码和正文。
				rec.WriteHeader(http.StatusNoContent)
				if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
					t.Error("login check wrote a response on success")
				}
			}
			if strings.Contains(logs.String(), token) || strings.Contains(logs.String(), dbErr.Error()) {
				t.Error("sensitive details leaked in server log")
			}
		})
	}
}

const roleLookupSQL = "SELECT role FROM users WHERE id = ?"

// expectSessionOwner 要求服务端按 Token 摘要查询有效会话，返回指定的 UID。
func expectSessionOwner(mock sqlmock.Sqlmock, token string, uid int) {
	digest := sha256.Sum256([]byte(token))
	mock.ExpectQuery(sessionLookupSQL).WithArgs(digest[:]).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(uid))
}

// expectSessionRole 模拟一次成功的会话和角色查询，要求两步使用同一个 UID。
func expectSessionRole(mock sqlmock.Sqlmock, token string, uid int, role string) {
	expectSessionOwner(mock, token, uid)
	mock.ExpectQuery(roleLookupSQL).WithArgs(uid).
		WillReturnRows(sqlmock.NewRows([]string{"role"}).AddRow(role))
}

// TestRequireAdmin 验证管理员检查如何处理会话故障、用户消失、角色读取失败和未知角色。
func TestRequireAdmin(t *testing.T) {
	const token = "example-session"
	dbErr := errors.New("private database details")
	tests := []struct {
		name                string
		sessionErr, roleErr error
		roles               *sqlmock.Rows
		wantStatus          int
		wantError           string
	}{
		{
			name: "session failure", sessionErr: dbErr,
			wantStatus: http.StatusInternalServerError, wantError: "failed to verify session",
		},
		{
			name: "user deleted after session lookup", roles: sqlmock.NewRows([]string{"role"}),
			wantStatus: http.StatusUnauthorized, wantError: "unauthorized",
		},
		{
			name: "role query failure", roleErr: dbErr,
			wantStatus: http.StatusInternalServerError, wantError: "internal server error",
		},
		{
			name: "role scan failure", roles: sqlmock.NewRows([]string{"role"}).AddRow(nil),
			wantStatus: http.StatusInternalServerError, wantError: "internal server error",
		},
		{
			name: "unknown role", roles: sqlmock.NewRows([]string{"role"}).AddRow("editor"),
			wantStatus: http.StatusForbidden, wantError: "forbidden",
		},
		{
			name: "noncanonical role", roles: sqlmock.NewRows([]string{"role"}).AddRow("Admin"),
			wantStatus: http.StatusForbidden, wantError: "forbidden",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureTestLogs(t)
			db, mock := newMockDB(t)
			if tt.sessionErr != nil {
				digest := sha256.Sum256([]byte(token))
				mock.ExpectQuery(sessionLookupSQL).WithArgs(digest[:]).WillReturnError(tt.sessionErr)
			} else {
				expectSessionOwner(mock, token, 12)
				lookup := mock.ExpectQuery(roleLookupSQL).WithArgs(12)
				if tt.roleErr != nil {
					lookup.WillReturnError(tt.roleErr)
				} else {
					lookup.WillReturnRows(tt.roles)
				}
			}

			req := httptest.NewRequest(http.MethodPost, "/activities", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			if requireAdmin(db, rec, req) {
				t.Fatal("unexpected administrator access")
			}
			assertJSONError(t, rec, tt.wantStatus, tt.wantError)
			if tt.wantStatus == http.StatusUnauthorized && rec.Result().Header.Get("WWW-Authenticate") != "Bearer" {
				t.Error("missing Bearer challenge")
			}
			if tt.wantStatus == http.StatusInternalServerError && logs.Len() == 0 {
				t.Error("missing server error log")
			}
			if strings.Contains(logs.String(), token) || strings.Contains(logs.String(), dbErr.Error()) {
				t.Error("sensitive details leaked in server log")
			}
		})
	}
}

// TestRequireAdminRoleChange 在同一会话中先提升再撤掉管理员权限，确认每次都读取当前角色。
func TestRequireAdminRoleChange(t *testing.T) {
	const token = "same-session"
	db, mock := newMockDB(t)
	for _, role := range []string{"user", "admin", "user"} {
		expectSessionRole(mock, token, 12, role)
		req := httptest.NewRequest(http.MethodPost, "/activities", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		ok := requireAdmin(db, rec, req)
		if ok != (role == "admin") {
			t.Fatalf("unexpected authorization for role %q", role)
		}
		if !ok {
			assertJSONError(t, rec, http.StatusForbidden, "forbidden")
			continue
		}
		// 成功后调用方仍能决定状态码和正文。
		rec.WriteHeader(http.StatusNoContent)
		if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
			t.Fatal("admin check wrote a response on success")
		}
	}
}
