package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// GET /health 是最简单的例子，完整展示一次 HTTP 测试。
func TestHealthHandler(t *testing.T) {
	// 1. 准备请求和响应记录器。整个过程都在内存中完成。
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	// 2. 调用处理函数。它会把状态码、响应头和正文写入 rec。
	healthHandler(rec, req)

	// 3. 逐项检查响应。其他接口用 assertJSONResponse 复用这些检查。
	if rec.Code != http.StatusOK {
		t.Errorf("unexpected status: got %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("unexpected Content-Type: got %q, want application/json", got)
	}

	var body struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}
	if body.Status != "OK" {
		t.Errorf("unexpected status field: got %q, want OK", body.Status)
	}
}
