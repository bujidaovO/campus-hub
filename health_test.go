package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestHealthHandler(t *testing.T) {
	//req用于模拟请求，rec用于保存未来产生的响应。
	req := httptest.NewRequest(
		"GET",
		"/health",
		nil,
	) //请求方法，请求路径，请求体
	rec := httptest.NewRecorder()

	//函数签名为func healthHandler(w http.ResponseWriter, r *http.Request)
	healthHandler(rec, req)
	//检查状态码
	if rec.Code != http.StatusOK {
		t.Errorf("unexpected status: got %d, want %d", rec.Code, http.StatusOK)
	}
	//检查响应头
	if rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("unexpected Content-Type: got %q, want %q", rec.Header().Get("Content-Type"), "application/json")
	}
	//检查返回的JSON
	var BodyData struct {
		Status string `json:"status"`
	}
	err := json.NewDecoder(rec.Body).Decode(&BodyData)
	if err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}
	if BodyData.Status != "OK" {
		t.Errorf("unexpected status field: got %q, want %q", BodyData.Status, "OK")
	}

}

func TestActivitiesHandlerGET(t *testing.T) {
	//建立测试集，此处测试为非法分页参数测试。
	tests := []struct {
		name      string
		url       string
		wantError string
	}{
		//以下为page参数测试
		{"zero page", "/activities?page=0", "invalid Page parameter"},
		{"negative page", "/activities?page=-1", "invalid Page parameter"},
		{"non-numeric page", "/activities?page=abc", "invalid Page parameter"},
		{"empty page", "/activities?page=", "invalid Page parameter"},
		{"duplicate page", "/activities?page=1&page=2", "invalid Page parameter"},
		//以下为page_size参数测试
		{"zero page size", "/activities?page_size=0", "invalid PageSize parameter"},
		{"negative page size", "/activities?page_size=-1", "invalid PageSize parameter"},
		{"too large page size", "/activities?page_size=101", "invalid PageSize parameter"},
		{"non-numric page size", "/activities?page_size=abc", "invalid PageSize parameter"},
		{"empty page size", "/activities?page_size=", "invalid PageSize parameter"},
		{"duplicate page size", "/activities?page_size=1&&page_size=2", "invalid PageSize parameter"},
		//offset参数溢出测试
		{
			"offset overflow",
			"/activities?page=92233720368547760&page_size=100",
			"invalid pagination parameters",
		},
	}
	//以上测试集期望返回：400BadRequest
	for _, tc := range tests {
		//t.Run(测试名称，测试函数（匿名）)
		t.Run(tc.name, func(t *testing.T) {
			//建立模拟请求
			req := httptest.NewRequest(
				http.MethodGet,
				tc.url,
				nil,
			)
			//rec用于记录response的具体内容
			rec := httptest.NewRecorder()
			handler := activitiesHandler(nil)
			handler(rec, req)
			//期望的：状态码：400BadRequest，响应头为JSON文件，错误报告为tc.wantError
			if rec.Code != http.StatusBadRequest {
				t.Errorf("unexpected status: got %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if rec.Header().Get("Content-Type") != "application/json" {
				t.Errorf("unexpected Content-Type: got %q, want %q", rec.Header().Get("Content-Type"), "application/json")
			}
			//检查返回的JSON内容
			var bodyData struct {
				Error string `json:"error"`
			}
			err := json.NewDecoder(rec.Body).Decode(&bodyData)
			if err != nil {
				t.Fatalf("failed to decode response body: %v", err)
			}
			if bodyData.Error != tc.wantError {
				t.Errorf("unexpected error: got %q, want %q", bodyData.Error, tc.wantError)
			}
		})
	}
	//非法分页参数测试完成。

	//模拟数据库子测试
	//默认URL/activities测试
	t.Run("default pagination", func(t *testing.T) {
		db, mock, err := sqlmock.New(
			sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual),
		)
		if err != nil {
			t.Fatalf("failed to create mock database: %v", err)
		}
		defer db.Close()

		//模拟数据库查询结果
		rows := sqlmock.NewRows(
			[]string{"id", "name", "capacity", "open"},
		).
			AddRow(1, "Activity A", 30, true).
			AddRow(2, "Activity B", 20, false)

		//设置预期SQL、参数和返回结果
		mock.ExpectQuery(`
			SELECT id, name, capacity, open
			FROM activities
			ORDER BY id ASC
			LIMIT ?
			OFFSET ?
		`).
			WithArgs(10, 0).
			WillReturnRows(rows)

		//创建并调用模拟请求
		handler := activitiesHandler(db)
		req := httptest.NewRequest(http.MethodGet, "/activities", nil)
		rec := httptest.NewRecorder()
		handler(rec, req)
		//检查状态码
		if rec.Code != http.StatusOK {
			t.Fatalf(
				"unexpected status: got %d, want %d, Body: %s",
				rec.Code,
				http.StatusOK,
				rec.Body.String(),
			)
		}
		//检查头文件
		if rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("unexpected Content-Type: got %q, want %q",
				rec.Header().Get("Content-Type"),
				"application/json",
			)
		}
		//检查返回的json内容：Page、PageSize与活动列表
		//检查Page与PageSize
		var bodyData ActivityListResponse
		if err := json.NewDecoder(rec.Body).Decode(&bodyData); err != nil {
			t.Fatalf("failed to decode response body: %v", err)
		}
		if bodyData.Page != 1 {
			t.Errorf("unexpected Page: got %d, want %d", bodyData.Page, 1)
		}
		if bodyData.PageSize != 10 {
			t.Errorf("unexpected PageSize: got %d, want %d", bodyData.PageSize, 10)
		}
		//期望返回的活动数据
		wantActivities := []Activity{
			{ID: 1, Name: "Activity A", Capacity: 30, Open: true},
			{ID: 2, Name: "Activity B", Capacity: 20, Open: false},
		}
		//检查返回数据条目是否相等，防止panic
		if len(bodyData.Data) != len(wantActivities) {
			t.Fatalf("unexpected activity count: got %d, want %d",
				len(bodyData.Data),
				len(wantActivities),
			)
		}
		//逐条比较预期返回的数据与实际数据
		for i, want := range wantActivities {
			if bodyData.Data[i] != want {
				t.Errorf("unexpected Activity: got %+v, want %+v",
					bodyData.Data[i],
					want,
				)
			}
		}
		//显式检查mock预期操作是否全部完成
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet SQL expectations: %v", err)
		}

	})
}
