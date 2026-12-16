package httpapi

import (
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

const insertUserSQL = "INSERT INTO users (display_name, password_hash) VALUES(?, ?)"

// 同名注册两次应分别返回数据库生成的 UID。昵称长度按去掉首尾空白后的字符数计算。
func TestRegisterHandlerSuccess(t *testing.T) {
	db, mock := newMockDB(t)

	longName := strings.Repeat("张", 50)
	tests := []struct {
		name        string
		displayName string
		wantName    string
		password    string
		wantUID     int
	}{
		{"first 张三", "张三", "张三", rand.Text(), 1001},
		{"second 张三", "张三", "张三", rand.Text(), 1002},
		{"50 characters after trimming", "  " + longName + "　", longName, rand.Text(), 1003},
	}

	router := NewRouter(db)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureTestLogs(t)
			mock.ExpectExec(insertUserSQL).
				WithArgs(tc.wantName, prefixMatcher{}).
				WillReturnResult(sqlmock.NewResult(int64(tc.wantUID), 1))

			validBody := `{"display_name":"` + tc.displayName + `","password":"` + tc.password + `"}`
			rec := postRegistration(router, validBody)

			assertNoRegistrationLeaks(t, rec, logs.String(), tc.password)
			var responseBody map[string]int
			assertJSONResponse(t, rec, http.StatusCreated, &responseBody)
			if len(responseBody) != 1 || responseBody["uid"] != tc.wantUID {
				t.Errorf("unexpected created response: got %v, want uid=%d", responseBody, tc.wantUID)
			}
		})
	}
}

// POST /register 只接受一个 JSON 对象，客户端不能指定角色。
func TestRegisterHandlerInvalidBody(t *testing.T) {
	password := rand.Text()
	validBody := `{"display_name":"同学","password":"` + password + `"}`
	tests := []struct {
		name string
		body string
	}{
		{"empty body", ""},
		{"malformed JSON", `{"display_name":`},
		{"wrong display name type", `{"display_name":123,"password":"` + password + `"}`},
		{"wrong password type", `{"display_name":"同学","password":123}`},
		{"unknown role", `{"role":"admin","display_name":"同学","password":"` + password + `"}`},
		{"client supplied uid", `{"uid":1001,"display_name":"同学","password":"` + password + `"}`},
		{"client supplied hash", `{"password_hash":"invalid","display_name":"同学","password":"` + password + `"}`},
		{"second object", validBody + ` {"role":"admin"}`},
		{"second null", validBody + " null"},
		{"trailing text", validBody + " junk"},
		{"unfinished second object", validBody + " {"},
	}

	// 经过真实路由。非法请求应在访问数据库前返回，所以这里可以传 nil。
	router := NewRouter(nil)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureTestLogs(t)
			rec := postRegistration(router, tc.body)

			assertNoRegistrationLeaks(t, rec, logs.String(), password)
			assertJSONError(t, rec, http.StatusBadRequest, "invalid request body")
		})
	}
}

// JSON 可以解码，但字段值不符合注册要求。
func TestRegisterHandlerInvalidInput(t *testing.T) {
	password := rand.Text()
	longName := strings.Repeat("张", 51)
	tests := []struct {
		name      string
		body      string
		wantError string
	}{
		{"null body", "null", "display_name is required"},
		{"empty object", `{}`, "display_name is required"},
		{"missing name", `{"password":"` + password + `"}`, "display_name is required"},
		{"empty name", `{"display_name":"","password":"` + password + `"}`, "display_name is required"},
		{"whitespace name", `{"display_name":" \t　","password":"` + password + `"}`, "display_name is required"},
		{"51 characters", `{"display_name":"` + longName + `","password":"` + password + `"}`,
			"display_name must not exceed 50 characters"},
		{"missing password", `{"display_name":"同学"}`, "password is required"},
		{"empty password", `{"display_name":"同学","password":""}`, "password is required"},
		{"null password", `{"display_name":"同学","password":null}`, "password is required"},
	}

	router := NewRouter(nil)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureTestLogs(t)
			rec := postRegistration(router, tc.body)

			assertNoRegistrationLeaks(t, rec, logs.String(), password)
			assertJSONError(t, rec, http.StatusBadRequest, tc.wantError)
		})
	}
}

func TestRegisterHandlerMethodNotAllowed(t *testing.T) {
	router := NewRouter(nil)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			req := httptest.NewRequest(method, "/register", nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			assertJSONError(t, rec, http.StatusMethodNotAllowed, "method not allowed")
			if got := rec.Header().Get("Allow"); got != http.MethodPost {
				t.Errorf("unexpected Allow header: got %q, want POST", got)
			}
		})
	}
}

func TestRegisterHandlerDatabaseError(t *testing.T) {
	password := rand.Text()
	body := `{"display_name":"张三","password":"` + password + `"}`
	dbError := errors.New("mock register database failure")

	checkFailure := func(t *testing.T, db *sql.DB) {
		t.Helper()
		logs := captureTestLogs(t)
		rec := postRegistration(NewRouter(db), body)

		// 注册日志只记录失败事件，数据库错误原文可能包含敏感信息。
		assertNoRegistrationLeaks(t, rec, logs.String(), password)
		assertJSONError(t, rec, http.StatusInternalServerError, "failed to register user")
		if !strings.Contains(logs.String(), "failed to register user") {
			t.Error("registration failure missing from server log")
		}
		if strings.Contains(logs.String(), dbError.Error()) {
			t.Error("database error details leaked in server log")
		}
	}

	t.Run("insert failure", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectExec(insertUserSQL).WithArgs("张三", prefixMatcher{}).WillReturnError(dbError)
		checkFailure(t, db)
	})

	t.Run("insert id failure", func(t *testing.T) {
		// INSERT 成功，读取 LastInsertId 时才出错。
		db, mock := newMockDB(t)
		mock.ExpectExec(insertUserSQL).WithArgs("张三", prefixMatcher{}).
			WillReturnResult(sqlmock.NewErrorResult(dbError))
		checkFailure(t, db)
	})
}

// 复用路由器，每次请求都创建新的请求体和响应记录器。
func postRegistration(router http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// 检查本次使用的随机密码和 Argon2id 编码前缀，失败时也不输出原文。
func assertNoRegistrationLeaks(t *testing.T, rec *httptest.ResponseRecorder, logs, password string) {
	t.Helper()
	for _, value := range []string{password, "$argon2id$"} {
		if strings.Contains(rec.Body.String(), value) || strings.Contains(logs, value) {
			t.Fatal("password or password hash leaked in response or logs")
		}
	}
}

// prefixMatcher 只检查写入的字符串是否具有 Argon2id 前缀。
type prefixMatcher struct{}

func (prefixMatcher) Match(value driver.Value) bool {
	s, ok := value.(string)
	if !ok {
		return false
	}

	return strings.HasPrefix(s, "$argon2id$")
}
