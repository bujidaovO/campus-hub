package httpapi

import (
	"campus_hub/internal/user"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func getMe(router http.Handler, path, authorization string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestMeHandlerSession(t *testing.T) {
	for _, tt := range []struct {
		name   string
		revoke bool
	}{
		{name: "expired"},
		{name: "revoked", revoke: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureTestLogs(t)
			db, mock := newMockDB(t)
			router := NewRouter(db)

			// 复用登录测试的匹配器，核对后续查询使用了签发时写入的摘要。
			var stored loginTokenHash
			mock.ExpectExec(loginInsertSQL).WithArgs(&stored, 7).
				WillReturnResult(sqlmock.NewResult(0, 1))
			token, err := user.CreateSession(db, 7)
			if err != nil {
				t.Fatal("failed to create test session")
			}
			bearer := "Bearer " + token
			mock.ExpectQuery(sessionLookupSQL).WithArgs(stored[:]).
				WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(7))
			rec := getMe(router, "/me?uid=999&role=admin", bearer)
			var body map[string]int
			assertJSONResponse(t, rec, http.StatusOK, &body)
			if len(body) != 1 || body["uid"] != 7 {
				t.Fatal("expected only the session owner's UID")
			}
			if rec.Result().Header.Get("Cache-Control") != "no-store" {
				t.Error("expected no-store for the current user")
			}

			if tt.revoke {
				mock.ExpectExec("DELETE FROM sessions WHERE token_hash = ?").WithArgs(stored[:]).
					WillReturnResult(sqlmock.NewResult(0, 1))
				if err := user.DeleteSession(db, token); err != nil {
					t.Fatal("failed to revoke test session")
				}
			}
			// 模拟数据库按到期条件过滤或删除会话后，原 Token 已查不到有效记录。
			mock.ExpectQuery(sessionLookupSQL).WithArgs(stored[:]).
				WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
			rec = getMe(router, "/me", bearer)
			assertJSONError(t, rec, http.StatusUnauthorized, "unauthorized")
			if strings.Contains(logs.String(), token) {
				t.Error("session token leaked in server log")
			}
		})
	}
}

func TestMeHandlerFailures(t *testing.T) {
	const token = "unknown_session"
	digest := sha256.Sum256([]byte(token))
	dbErr := errors.New("private database details")
	tests := []struct {
		name, path, authorization string
		rows                      *sqlmock.Rows
		queryErr                  error
		wantStatus                int
		wantError                 string
	}{
		{
			name: "missing", path: "/me",
			wantStatus: http.StatusUnauthorized, wantError: "unauthorized",
		},
		{
			name: "forged identity", path: "/me?uid=7&role=admin",
			wantStatus: http.StatusUnauthorized, wantError: "unauthorized",
		},
		{
			name: "malformed", path: "/me", authorization: "Bearer abc def",
			wantStatus: http.StatusUnauthorized, wantError: "unauthorized",
		},
		{
			name: "unknown", path: "/me", authorization: "Bearer " + token,
			rows:       sqlmock.NewRows([]string{"user_id"}),
			wantStatus: http.StatusUnauthorized, wantError: "unauthorized",
		},
		{
			name: "database error", path: "/me", authorization: "Bearer " + token,
			queryErr: dbErr, wantStatus: http.StatusInternalServerError, wantError: "failed to verify session",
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
			rec := getMe(NewRouter(db), tt.path, tt.authorization)
			assertJSONError(t, rec, tt.wantStatus, tt.wantError)
			if strings.Contains(logs.String(), token) || strings.Contains(logs.String(), dbErr.Error()) {
				t.Error("sensitive details leaked in server log")
			}
			if tt.wantStatus == http.StatusUnauthorized && rec.Result().Header.Get("WWW-Authenticate") != "Bearer" {
				t.Error("expected a Bearer challenge")
			}
		})
	}
}

func TestMeHandlerMethodNotAllowed(t *testing.T) {
	router := NewRouter(nil)
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions} {
		t.Run(method, func(t *testing.T) {
			req := httptest.NewRequest(method, "/me", nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			assertJSONError(t, rec, http.StatusMethodNotAllowed, "method not allowed")
			if rec.Header().Get("Allow") != http.MethodGet {
				t.Error("expected Allow: GET")
			}
		})
	}
}
