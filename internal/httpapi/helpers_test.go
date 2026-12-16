package httpapi

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"log"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// newMockDB 返回给处理函数用的 db 和给测试设置 SQL 预期用的 mock。
func newMockDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("failed to create mock database: %v", err)
	}
	// 即使测试提前失败，也会检查预期的 SQL 是否都已执行，再关闭数据库。
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet SQL expectations: %v", err)
		}
		db.Close()
	})
	return db, mock
}

// assertJSONResponse 检查状态码和响应头，再把完整的 JSON 解码到 dst 指向的变量中。
func assertJSONResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, dst any) {
	t.Helper()
	// 响应可能含敏感数据，断言失败时也不打印正文。
	if rec.Code != wantStatus {
		t.Fatalf("unexpected status: got %d, want %d", rec.Code, wantStatus)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("unexpected Content-Type: got %q, want application/json", got)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}
}

// assertJSONError 检查统一的错误对象，防止内部错误详情混入响应。
func assertJSONError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantError string) {
	t.Helper()
	var body map[string]string
	assertJSONResponse(t, rec, wantStatus, &body)
	if len(body) != 1 || body["error"] != wantError {
		t.Errorf("expected a single error field with message %q", wantError)
	}
}

// captureTestLogs 临时收集标准日志，测试结束后恢复原输出。
// 日志输出是全局状态，这些子测试按顺序运行。
func captureTestLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	original := log.Writer()
	var output bytes.Buffer
	log.SetOutput(&output)
	t.Cleanup(func() { log.SetOutput(original) })
	return &output
}
