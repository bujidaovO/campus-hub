package main

import (
	"net/http/httptest"
	"testing"
)

func TestHealthHandler(t *testing.T) {
	//req用于模拟请求，rec用于保存未来产生的响应。
	req := httptest.NewRequest("GET", "/health", nil) //请求方法，请求路径，请求体
	rec := httptest.NewRecorder()

	healthHandler(rec, req)

}
