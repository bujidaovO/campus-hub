package httpapi

import (
	"crypto/sha256"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// newAdminActivityRequest 为活动业务测试准备管理员请求，先安排会话和角色查询，再由各用例安排活动 SQL。
func newAdminActivityRequest(t *testing.T, method, path, body string) (*sql.DB, sqlmock.Sqlmock, *http.Request) {
	t.Helper()
	const token = "admin-test-session"
	db, mock := newMockDB(t)
	expectSessionRole(mock, token, 12, "admin")
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	return db, mock, req
}

// TestActivityPublicReads 验证列表与详情只查活动，缺少凭据或携带无效凭据也能读取。
func TestActivityPublicReads(t *testing.T) {
	for _, route := range []struct{ name, path string }{
		{"list", "/activities"},
		{"detail", "/activities/7"},
	} {
		for _, tt := range []struct{ name, header string }{
			{"anonymous", ""},
			{"user", "Bearer user-session"},
			{"admin", "Bearer admin-session"},
			{"invalid credentials", "Basic invalid"},
		} {
			t.Run(route.name+"/"+tt.name, func(t *testing.T) {
				db, mock := newMockDB(t)
				if route.path == "/activities" {
					rows := sqlmock.NewRows([]string{"id", "name", "capacity", "open"}).
						AddRow(7, "Go Workshop", 30, true)
					mock.ExpectQuery(listActivitiesSQL).WithArgs(10, 0).WillReturnRows(rows)
				} else {
					expectExistingActivity(mock)
				}
				req := httptest.NewRequest(http.MethodGet, route.path, nil)
				if tt.header != "" {
					req.Header.Set("Authorization", tt.header)
				}
				rec := httptest.NewRecorder()
				NewRouter(db).ServeHTTP(rec, req)
				var body map[string]any
				assertJSONResponse(t, rec, http.StatusOK, &body)
			})
		}
	}
}

// expectActivityWrite 为已获授权的创建或修改请求准备预期的活动 SQL。
func expectActivityWrite(mock sqlmock.Sqlmock, method string) {
	if method == http.MethodPost {
		mock.ExpectExec(insertActivitySQL).WithArgs("Go Workshop", 30, true).
			WillReturnResult(sqlmock.NewResult(7, 1))
		return
	}

	expectExistingActivity(mock)
	mock.ExpectExec("UPDATE activities SET open = ? WHERE id = ?").WithArgs(false, 7).
		WillReturnResult(sqlmock.NewResult(0, 1))
	updated := sqlmock.NewRows([]string{"id", "name", "capacity", "open"}).
		AddRow(7, "Go Workshop", 30, false)
	mock.ExpectQuery(selectActivitySQL).WithArgs(7).WillReturnRows(updated)
}

// TestActivityWritePermissions 通过路由验证写操作的权限矩阵，并确认拒绝时尚未读取请求体。
func TestActivityWritePermissions(t *testing.T) {
	for _, route := range []struct {
		method, path, body string
		success            int
	}{
		{http.MethodPost, "/activities", `{"name":"Go Workshop","capacity":30}`, http.StatusCreated},
		{http.MethodPatch, "/activities/7", `{"open":false}`, http.StatusOK},
	} {
		for _, tt := range []struct {
			name, token, role string
			wantStatus        int
		}{
			{"anonymous", "", "", http.StatusUnauthorized},
			{"no active session", "inactive-session", "", http.StatusUnauthorized},
			{"user", "user-session", "user", http.StatusForbidden},
			{"admin", "admin-session", "admin", route.success},
		} {
			t.Run(route.method+"/"+tt.name, func(t *testing.T) {
				db, mock := newMockDB(t)
				body := strings.NewReader(route.body)
				req := httptest.NewRequest(route.method, route.path, body)
				if tt.token != "" {
					req.Header.Set("Authorization", "Bearer "+tt.token)
				}
				switch {
				case tt.role != "":
					expectSessionRole(mock, tt.token, 12, tt.role)
				case tt.token != "":
					digest := sha256.Sum256([]byte(tt.token))
					mock.ExpectQuery(sessionLookupSQL).WithArgs(digest[:]).
						WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
				}
				if tt.role == "admin" {
					expectActivityWrite(mock, route.method)
				}

				rec := httptest.NewRecorder()
				NewRouter(db).ServeHTTP(rec, req)
				switch tt.wantStatus {
				case http.StatusUnauthorized:
					assertJSONError(t, rec, tt.wantStatus, "unauthorized")
					if rec.Result().Header.Get("WWW-Authenticate") != "Bearer" {
						t.Error("expected a Bearer challenge")
					}
				case http.StatusForbidden:
					assertJSONError(t, rec, tt.wantStatus, "forbidden")
					if rec.Result().Header.Get("WWW-Authenticate") != "" {
						t.Error("unexpected challenge for an authenticated user")
					}
				default:
					var result struct {
						ID int `json:"id"`
					}
					assertJSONResponse(t, rec, tt.wantStatus, &result)
					if result.ID != 7 {
						t.Error("unexpected activity ID")
					}
				}
				if tt.wantStatus != route.success && body.Len() != len(route.body) {
					t.Error("request body was read before authorization")
				}
			})
		}
	}
}

// TestActivityWriteDenials 验证伪造身份、非法 JSON 或错误的活动 ID 都不能绕过权限检查。
func TestActivityWriteDenials(t *testing.T) {
	for _, tt := range []struct {
		name, method, path, body string
	}{
		{"forged create", http.MethodPost, "/activities?uid=999&role=admin", `{"name":"Test","capacity":1,"uid":999,"role":"admin"}`},
		{"forged update", http.MethodPatch, "/activities/7?uid=999&role=admin", `{"open":false,"uid":999,"role":"admin"}`},
		{"invalid JSON on create", http.MethodPost, "/activities", `{`},
		{"invalid JSON on update", http.MethodPatch, "/activities/7", `{`},
		{"invalid activity ID", http.MethodPatch, "/activities/abc", `{"open":false}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db, mock := newMockDB(t)
			router := NewRouter(db)
			send := func(token string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
				req.Header.Set("X-Role", "admin")
				req.Header.Set("X-User-ID", "999")
				if token != "" {
					req.Header.Set("Authorization", "Bearer "+token)
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec
			}

			assertJSONError(t, send(""), http.StatusUnauthorized, "unauthorized")
			expectSessionRole(mock, "user-session", 12, "user")
			assertJSONError(t, send("user-session"), http.StatusForbidden, "forbidden")
		})
	}
}

// TestActivityMethodNotAllowed 验证未支持的方法保留 405 和原有的 Allow，无需会话。
func TestActivityMethodNotAllowed(t *testing.T) {
	for _, tt := range []struct{ name, path, allow string }{
		{"list", "/activities", "GET, POST"},
		{"detail", "/activities/7", "GET, PATCH"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodOptions, tt.path, nil)
			rec := httptest.NewRecorder()
			NewRouter(nil).ServeHTTP(rec, req)
			assertJSONError(t, rec, http.StatusMethodNotAllowed, "method not allowed")
			if rec.Result().Header.Get("Allow") != tt.allow {
				t.Error("unexpected allowed methods")
			}
		})
	}
}
