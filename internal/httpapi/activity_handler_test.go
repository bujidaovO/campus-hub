package httpapi

import (
	"bytes"
	"campus_hub/internal/activity"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

/*activity_handler_test.go
│
├── TestHealthHandler
│   └── 健康检查返回 200 和 {"status":"OK"}
│
├── TestActivitiesHandlerGET
│   ├── 默认分页
│   ├── 指定分页
│   ├── 空页
│   ├── 非法分页参数与合法边界
│   └── 数据库失败 → 500
│
├── TestActivitiesHandlerPOST
│   ├── 创建成功 → 201
│   ├── 非法 JSON → 400
│   ├── 名称、容量不合法 → 400
│   └── INSERT 或生成 ID 失败 → 500
│
├── TestActivityDetailHandlerGET
│   ├── 查询成功 → 200
│   ├── 非法 ID → 400
│   ├── 活动不存在 → 404
│   └── 数据库失败 → 500
│
└── TestActivityDetailHandlerPATCH
    ├── 更新成功 → 200
    ├── 更新内容不合法 → 400
    ├── 活动不存在 → 404
    └── 查询、更新或回查失败 → 500*/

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
	//一：建立测试集，此处测试为非法分页参数测试。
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
		// 补充整数解析的边界，空格通过 URL 编码传入。
		{"decimal page", "/activities?page=1.5", "invalid Page parameter"},
		{"leading space page", "/activities?page=%201", "invalid Page parameter"},
		{"trailing space page", "/activities?page=1%20", "invalid Page parameter"},
		{"page integer overflow", "/activities?page=999999999999999999999999", "invalid Page parameter"},
		{"decimal page size", "/activities?page_size=1.5", "invalid PageSize parameter"},
		{"leading space page size", "/activities?page_size=%202", "invalid PageSize parameter"},
		{"trailing space page size", "/activities?page_size=2%20", "invalid PageSize parameter"},
		{"page size integer overflow", "/activities?page_size=999999999999999999999999", "invalid PageSize parameter"},
		//offset参数溢出测试
		{
			"offset overflow",
			"/activities?page=" + strconv.Itoa(math.MaxInt/100+2) + "&page_size=100",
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

	//二：模拟数据库子测试
	//默认URL:/activities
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
		wantActivities := []activity.Activity{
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

	//三：正常分页测试
	//URL:/activities?page=3&page_size=2
	t.Run("specified pagination", func(t *testing.T) {
		//#region创建模拟数据库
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
		//设计预期SQL、参数和返回结果
		mock.ExpectQuery(`
			SELECT id, name, capacity, open
			FROM activities
			ORDER BY id ASC
			LIMIT ?
			OFFSET ?
		`).
			WithArgs(2, 4).
			WillReturnRows(rows)
		//#endregion模拟数据库创建完成

		//调用模拟请求
		handler := activitiesHandler(db)
		req := httptest.NewRequest(http.MethodGet, "/activities?page=3&page_size=2", nil)
		rec := httptest.NewRecorder()
		handler(rec, req)
		//调用完成，开始检查返回数据是否符合预期
		if rec.Code != http.StatusOK {
			t.Fatalf(
				"unexpected status: got %d, want %d, Body: %s",
				rec.Code,
				http.StatusOK,
				rec.Body.String(),
			)
		}
		if rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf(
				"unexpected Content-type: got %q, want %q",
				rec.Header().Get("Content-Type"),
				"application/json",
			)
		}
		//检查返回的Page与PageSize
		var bodyData ActivityListResponse
		if err := json.NewDecoder(rec.Body).Decode(&bodyData); err != nil {
			t.Fatalf("failed to decode response body: %v", err)
		}
		if bodyData.Page != 3 {
			t.Errorf("unexpected Page: got %d, want %d", bodyData.Page, 3)
		}
		if bodyData.PageSize != 2 {
			t.Errorf("unexpected PageSize : got %d, want %d", bodyData.PageSize, 2)
		}
		//期望返回的活动数据
		wantActivities := []activity.Activity{
			{ID: 1, Name: "Activity A", Capacity: 30, Open: true},
			{ID: 2, Name: "Activity B", Capacity: 20, Open: false},
		}
		//这里在比较活动是否相等前先检测数目是否相等，防止panic
		if len(bodyData.Data) != len(wantActivities) {
			t.Fatalf(
				"unexpected activities count: got %d, want %d",
				len(bodyData.Data),
				len(wantActivities),
			)
		}
		//检查活动是否相等
		for i, want := range wantActivities {
			if bodyData.Data[i] != want {
				t.Errorf(
					"unexpected Activity: got %+v, want %+v",
					bodyData.Data[i],
					want,
				)
			}
		}
		//显式检查mock操作是否全部完成
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet SQL expectations: %+v", err)
		}
	})

	//四：空页测试
	//这里的空页指的是传入了正确的参数，但是页面没有对应的活动数据
	//URL:/activities?page=3&page_size=100
	t.Run("empty result", func(t *testing.T) {
		//创建模拟数据库
		db, mock, err := sqlmock.New(
			sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual),
		)
		if err != nil {
			t.Fatalf("failed to create mock database: %v", err)
		}
		defer db.Close()
		//期望返回（空）
		rows := sqlmock.NewRows(
			[]string{"id", "name", "capacity", "open"},
		)
		//期望查询
		mock.ExpectQuery(`
		SELECT id, name, capacity, open
		FROM activities
		ORDER BY id ASC
		LIMIT ?
		OFFSET ?
		`).
			WithArgs(100, 200).
			WillReturnRows(rows)

		//创建模拟请求
		handler := activitiesHandler(db)
		req := httptest.NewRequest(http.MethodGet, "/activities?page=3&page_size=100", nil)
		rec := httptest.NewRecorder()
		handler(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("unexpected status: got %d, want %d", rec.Code, http.StatusOK)
		}
		if rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf(
				"unexpected Content-Type: got %q, want %q",
				rec.Header().Get("Content-Type"),
				"application/json",
			)
		}
		var bodyData ActivityListResponse
		//准备检查返回的json内容：Page、PageSize与活动列表
		if err := json.NewDecoder(rec.Body).Decode(&bodyData); err != nil {
			t.Fatalf("failed to decode response body: %v", err)
		}
		//检查返回的Page与PageSize
		if bodyData.Page != 3 {
			t.Errorf("unexpected Page: got %d, want %d", bodyData.Page, 3)
		}
		if bodyData.PageSize != 100 {
			t.Errorf("unexpected PageSize: got %d, want %d", bodyData.PageSize, 100)
		}
		//检查活动是否一致，必须是空切片（非nil）
		if len(bodyData.Data) != 0 {
			t.Errorf("unexpected Activity: got %+v, want no activity", bodyData.Data)
		}
		if bodyData.Data == nil {
			t.Error("unexpected data: got nil, want empty slice")
		}
		//显式检查mock预期操作是否全部完成
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet SQL expectations: %+v", err)
		}

	})
	// 分别检查最小每页数量、只提供一个参数以及最大安全 Offset。
	paginationTests := []struct {
		name     string
		url      string
		page     int
		pageSize int
		offset   int
	}{
		{"minimum page size", "/activities?page=2&page_size=1", 2, 1, 1},
		{"page only", "/activities?page=3", 3, 10, 20},
		{"page size only", "/activities?page_size=2", 1, 2, 0},
		{"largest safe offset", "/activities?page=" + strconv.Itoa(math.MaxInt/100+1) + "&page_size=100", math.MaxInt/100 + 1, 100, math.MaxInt / 100 * 100},
	}
	for _, tc := range paginationTests {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newMockDB(t)
			mock.ExpectQuery(`
				SELECT id, name, capacity, open
				FROM activities
				ORDER BY id ASC
				LIMIT ? OFFSET ?
			`).WithArgs(tc.pageSize, tc.offset).
				WillReturnRows(sqlmock.NewRows([]string{"id", "name", "capacity", "open"}).
					AddRow(7, "Go Workshop", 30, false))

			req := httptest.NewRequest(http.MethodGet, tc.url, nil)
			rec := httptest.NewRecorder()
			activitiesHandler(db)(rec, req)

			var bodyData ActivityListResponse
			assertJSONResponse(t, rec, http.StatusOK, &bodyData)
			if bodyData.Page != tc.page || bodyData.PageSize != tc.pageSize {
				t.Errorf("unexpected pagination: got page=%d page_size=%d, want page=%d page_size=%d",
					bodyData.Page, bodyData.PageSize, tc.page, tc.pageSize)
			}
			want := activity.Activity{ID: 7, Name: "Go Workshop", Capacity: 30, Open: false}
			if len(bodyData.Data) != 1 {
				t.Fatalf("unexpected activity count: got %d, want 1", len(bodyData.Data))
			}
			if bodyData.Data[0] != want {
				t.Errorf("unexpected activity: got %+v, want %+v", bodyData.Data[0], want)
			}
		})
	}

	t.Run("query failure", func(t *testing.T) {
		db, mock := newMockDB(t)
		logs := captureTestLogs(t)
		dbError := errors.New("mock list database failure")
		mock.ExpectQuery(`
			SELECT id, name, capacity, open FROM activities
			ORDER BY id ASC LIMIT ? OFFSET ?
		`).WithArgs(10, 0).WillReturnError(dbError)

		rec := httptest.NewRecorder()
		activitiesHandler(db)(rec, httptest.NewRequest(http.MethodGet, "/activities", nil))
		assertJSONError(t, rec, http.StatusInternalServerError, "failed to load activities")
		if !strings.Contains(logs.String(), dbError.Error()) {
			t.Errorf("database error missing from server log: %q", logs.String())
		}
	})
}

func TestActivityDetailHandlerGET(t *testing.T) {
	//单个活动查询
	t.Run("found", func(t *testing.T) {
		db, mock, err := sqlmock.New(
			sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual),
		)
		if err != nil {
			t.Fatalf("failed to create mock database: %v", err)
		}
		defer db.Close()

		// 检查路径中的 ID 是否传入详情查询，并返回一条活动记录。
		rows := sqlmock.NewRows([]string{"id", "name", "capacity", "open"}).
			AddRow(7, "Go Workshop", 30, false)
		mock.ExpectQuery(`
			SELECT id, name, capacity, open
			FROM activities
			WHERE id = ?
		`).WithArgs(7).WillReturnRows(rows)

		req := httptest.NewRequest(http.MethodGet, "/activities/7", nil)
		rec := httptest.NewRecorder()
		activityDetailHandler(db)(rec, req)

		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet SQL expectations: %v", err)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("unexpected status: got %d, want %d, body: %s",
				rec.Code, http.StatusOK, rec.Body.String())
		}
		if rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("unexpected Content-Type: got %q, want %q",
				rec.Header().Get("Content-Type"), "application/json")
		}

		// 详情响应是单个活动对象，直接比较全部字段。
		var bodyData activity.Activity
		if err := json.NewDecoder(rec.Body).Decode(&bodyData); err != nil {
			t.Fatalf("failed to decode response body: %v", err)
		}
		wantActivity := activity.Activity{ID: 7, Name: "Go Workshop", Capacity: 30, Open: false}
		if bodyData != wantActivity {
			t.Errorf("unexpected activity: got %+v, want %+v", bodyData, wantActivity)
		}
	})
	//参数不合法（不允许的id）
	t.Run("invalid id", func(t *testing.T) {
		//建立测试集匿名结构体
		tests := []struct {
			name string
			url  string
		}{
			{"letters", "/activities/abc"}, //
			{"decimal", "/activities/1.5"},
			{"empty", "/activities/"},
			{"extra segment", "/activities/7/8"},
			{"overflow", "/activities/999999999999999999999999"},
			{"zero", "/activities/0"},
			{"negative", "/activities/-1"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// 非法 ID 应在校验阶段返回，因此传入 nil 数据库。
				handler := activityDetailHandler(nil)
				req := httptest.NewRequest(http.MethodGet, tc.url, nil)
				rec := httptest.NewRecorder()
				handler(rec, req)

				if rec.Code != http.StatusBadRequest {
					t.Fatalf("unexpected status: got %d, want %d, body: %s",
						rec.Code, http.StatusBadRequest, rec.Body.String())
				}
				if rec.Header().Get("Content-Type") != "application/json" {
					t.Errorf("unexpected Content-Type: got %q, want %q",
						rec.Header().Get("Content-Type"), "application/json")
				}

				var bodyData struct {
					Error string `json:"error"`
				}
				if err := json.NewDecoder(rec.Body).Decode(&bodyData); err != nil {
					t.Fatalf("failed to decode response body: %v", err)
				}
				if bodyData.Error != "invalid activity id" {
					t.Errorf("unexpected error: got %q, want %q",
						bodyData.Error, "invalid activity id")
				}
			})
		}
	})
	// 查询成功但零行，由 QueryRow.Scan 返回 sql.ErrNoRows。
	t.Run("not found", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`
			SELECT id, name, capacity, open FROM activities WHERE id = ?
		`).WithArgs(7).
			WillReturnRows(sqlmock.NewRows([]string{"id", "name", "capacity", "open"}))

		rec := httptest.NewRecorder()
		activityDetailHandler(db)(rec, httptest.NewRequest(http.MethodGet, "/activities/7", nil))
		assertJSONError(t, rec, http.StatusNotFound, "activity not found")
	})

	t.Run("query failure", func(t *testing.T) {
		db, mock := newMockDB(t)
		logs := captureTestLogs(t)
		dbError := errors.New("mock detail database failure")
		mock.ExpectQuery(`
			SELECT id, name, capacity, open FROM activities WHERE id = ?
		`).WithArgs(7).WillReturnError(dbError)

		rec := httptest.NewRecorder()
		activityDetailHandler(db)(rec, httptest.NewRequest(http.MethodGet, "/activities/7", nil))
		assertJSONError(t, rec, http.StatusInternalServerError, "failed to load activity")
		if !strings.Contains(logs.String(), dbError.Error()) {
			t.Errorf("database error missing from server log: %q", logs.String())
		}
	})
}

func TestActivitiesHandlerPOST(t *testing.T) {
	t.Run("created", func(t *testing.T) {
		db, mock := newMockDB(t)
		// 新活动默认开放，检查写入参数和数据库生成的 ID。
		mock.ExpectExec("INSERT INTO activities (name, capacity, open) VALUES (?, ?, ?)").
			WithArgs("Go Workshop", 30, true).
			WillReturnResult(sqlmock.NewResult(42, 1))

		req := httptest.NewRequest(http.MethodPost, "/activities",
			strings.NewReader(`{"name":"Go Workshop","capacity":30}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		activitiesHandler(db)(rec, req)

		var bodyData map[string]int64
		assertJSONResponse(t, rec, http.StatusCreated, &bodyData)
		if len(bodyData) != 1 || bodyData["id"] != 42 {
			t.Errorf("unexpected created response: got %v, want id=42", bodyData)
		}
	})

	t.Run("invalid body", func(t *testing.T) {
		tests := []struct {
			name      string
			body      string
			wantError string
		}{
			{"malformed json", `{"name":`, "invalid request body"},
			{"empty body", "", "invalid request body"},
			{"wrong name type", `{"name":123,"capacity":30}`, "invalid request body"},
			{"wrong capacity type", `{"name":"Go Workshop","capacity":"30"}`, "invalid request body"},
			{"missing name", `{"capacity":30}`, "name cannot be empty"},
			{"empty name", `{"name":"","capacity":30}`, "name cannot be empty"},
			{"whitespace name", `{"name":" \t ","capacity":30}`, "name cannot be empty"},
			{"missing capacity", `{"name":"Go Workshop"}`, "capacity must be greater than 0"},
			{"zero capacity", `{"name":"Go Workshop","capacity":0}`, "capacity must be greater than 0"},
			{"negative capacity", `{"name":"Go Workshop","capacity":-1}`, "capacity must be greater than 0"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodPost, "/activities", strings.NewReader(tc.body))
				rec := httptest.NewRecorder()
				activitiesHandler(nil)(rec, req)
				assertJSONError(t, rec, http.StatusBadRequest, tc.wantError)
			})
		}
	})

	t.Run("database failure", func(t *testing.T) {
		dbError := errors.New("mock create database failure")
		tests := []struct {
			name      string
			execError error
			result    driver.Result
			wantError string
		}{
			{"insert failure", dbError, nil, "failed to create activity"},
			{"insert id failure", nil, sqlmock.NewErrorResult(dbError), "failed to create activity"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				db, mock := newMockDB(t)
				logs := captureTestLogs(t)
				expectation := mock.ExpectExec("INSERT INTO activities (name, capacity, open) VALUES (?, ?, ?)").
					WithArgs("Go Workshop", 30, true)
				if tc.execError != nil {
					expectation.WillReturnError(tc.execError)
				} else {
					expectation.WillReturnResult(tc.result)
				}

				req := httptest.NewRequest(http.MethodPost, "/activities",
					strings.NewReader(`{"name":"Go Workshop","capacity":30}`))
				rec := httptest.NewRecorder()
				activitiesHandler(db)(rec, req)
				assertJSONError(t, rec, http.StatusInternalServerError, tc.wantError)
				if !strings.Contains(logs.String(), dbError.Error()) {
					t.Errorf("database error missing from server log: %q", logs.String())
				}
			})
		}
	})
}

func TestActivityDetailHandlerPATCH(t *testing.T) {
	t.Run("updated", func(t *testing.T) {
		tests := []struct {
			name         string
			body         string
			query        string
			args         []driver.Value
			rowsAffected int64
			want         activity.Activity
		}{
			{
				"name only", `{"name":"Renamed"}`,
				"UPDATE activities SET name = ? WHERE id = ?",
				[]driver.Value{"Renamed", 7}, 1,
				activity.Activity{ID: 7, Name: "Renamed", Capacity: 30, Open: true},
			},
			{
				"capacity only", `{"capacity":1}`,
				"UPDATE activities SET capacity = ? WHERE id = ?",
				[]driver.Value{1, 7}, 1,
				activity.Activity{ID: 7, Name: "Go Workshop", Capacity: 1, Open: true},
			},
			{
				"explicit false", `{"open":false}`,
				"UPDATE activities SET open = ? WHERE id = ?",
				[]driver.Value{false, 7}, 1,
				activity.Activity{ID: 7, Name: "Go Workshop", Capacity: 30, Open: false},
			},
			{
				"multiple fields", `{"name":"Renamed","capacity":40,"open":false}`,
				"UPDATE activities SET name = ?, capacity = ?, open = ? WHERE id = ?",
				[]driver.Value{"Renamed", 40, false, 7}, 1,
				activity.Activity{ID: 7, Name: "Renamed", Capacity: 40, Open: false},
			},
			{
				"unchanged value", `{"name":"Go Workshop"}`,
				"UPDATE activities SET name = ? WHERE id = ?",
				[]driver.Value{"Go Workshop", 7}, 0,
				activity.Activity{ID: 7, Name: "Go Workshop", Capacity: 30, Open: true},
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				db, mock := newMockDB(t)
				// 三次数据库操作按顺序匹配，分别为存在性查询、更新、回查。
				mock.ExpectQuery(`SELECT id, name, capacity, open FROM activities WHERE id = ?`).
					WithArgs(7).
					WillReturnRows(sqlmock.NewRows([]string{"id", "name", "capacity", "open"}).
						AddRow(7, "Go Workshop", 30, true))
				mock.ExpectExec(tc.query).WithArgs(tc.args...).
					WillReturnResult(sqlmock.NewResult(0, tc.rowsAffected))
				mock.ExpectQuery(`SELECT id, name, capacity, open FROM activities WHERE id = ?`).
					WithArgs(7).
					WillReturnRows(sqlmock.NewRows([]string{"id", "name", "capacity", "open"}).
						AddRow(tc.want.ID, tc.want.Name, tc.want.Capacity, tc.want.Open))

				req := httptest.NewRequest(http.MethodPatch, "/activities/7", strings.NewReader(tc.body))
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				activityDetailHandler(db)(rec, req)

				var bodyData activity.Activity
				assertJSONResponse(t, rec, http.StatusOK, &bodyData)
				if bodyData != tc.want {
					t.Errorf("unexpected updated activity: got %+v, want %+v", bodyData, tc.want)
				}
				// 单独确认 open 字段存在，防止缺少字段时被解码为默认 false。
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(rec.Body.Bytes(), &fields); err != nil {
					t.Fatalf("failed to decode response fields: %v", err)
				}
				if string(fields["open"]) != strconv.FormatBool(tc.want.Open) {
					t.Errorf("unexpected open field: got %s, want %t", fields["open"], tc.want.Open)
				}
			})
		}
	})

	t.Run("invalid id", func(t *testing.T) {
		tests := []struct {
			name string
			url  string
		}{
			{"letters", "/activities/abc"},
			{"decimal", "/activities/1.5"},
			{"empty", "/activities/"},
			{"extra segment", "/activities/7/8"},
			{"overflow", "/activities/999999999999999999999999"},
			{"zero", "/activities/0"},
			{"negative", "/activities/-1"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodPatch, tc.url, strings.NewReader(`{"open":false}`))
				rec := httptest.NewRecorder()
				activityDetailHandler(nil)(rec, req)
				assertJSONError(t, rec, http.StatusBadRequest, "invalid activity id")
			})
		}
	})

	t.Run("invalid body", func(t *testing.T) {
		tests := []struct {
			name      string
			body      string
			wantError string
		}{
			{"malformed json", `{"name":`, "invalid request body"},
			{"empty body", "", "invalid request body"},
			{"wrong name type", `{"name":123}`, "invalid request body"},
			{"wrong capacity type", `{"capacity":"30"}`, "invalid request body"},
			{"wrong open type", `{"open":"false"}`, "invalid request body"},
			{"empty name", `{"name":""}`, "name cannot be empty"},
			{"whitespace name", `{"name":" \t "}`, "name cannot be empty"},
			{"zero capacity", `{"capacity":0}`, "capacity must be greater than 0"},
			{"negative capacity", `{"capacity":-1}`, "capacity must be greater than 0"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodPatch, "/activities/7", strings.NewReader(tc.body))
				rec := httptest.NewRecorder()
				activityDetailHandler(nil)(rec, req)
				assertJSONError(t, rec, http.StatusBadRequest, tc.wantError)
			})
		}
	})

	t.Run("empty update", func(t *testing.T) {
		db, mock := newMockDB(t)
		// 当前实现先查存在性，查到已有活动后才返回 ErrNoFields。
		mock.ExpectQuery(`SELECT id, name, capacity, open FROM activities WHERE id = ?`).
			WithArgs(7).
			WillReturnRows(sqlmock.NewRows([]string{"id", "name", "capacity", "open"}).
				AddRow(7, "Go Workshop", 30, true))

		req := httptest.NewRequest(http.MethodPatch, "/activities/7", strings.NewReader(`{}`))
		rec := httptest.NewRecorder()
		activityDetailHandler(db)(rec, req)
		assertJSONError(t, rec, http.StatusBadRequest, "update payload must not be empty")
	})

	t.Run("not found", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT id, name, capacity, open FROM activities WHERE id = ?`).
			WithArgs(7).
			WillReturnRows(sqlmock.NewRows([]string{"id", "name", "capacity", "open"}))

		req := httptest.NewRequest(http.MethodPatch, "/activities/7", strings.NewReader(`{"open":false}`))
		rec := httptest.NewRecorder()
		activityDetailHandler(db)(rec, req)
		assertJSONError(t, rec, http.StatusNotFound, "activity not found")
	})

	t.Run("database failure", func(t *testing.T) {
		dbError := errors.New("mock update database failure")
		tests := []struct {
			name      string
			wantError string
		}{
			{"existence query", "internal server error"},
			{"update execution", "internal server error"},
			{"rows affected", "internal server error"},
			{"read updated activity", "failed to load updated activity"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				db, mock := newMockDB(t)
				logs := captureTestLogs(t)
				existenceQuery := mock.ExpectQuery(`SELECT id, name, capacity, open FROM activities WHERE id = ?`).
					WithArgs(7)
				if tc.name == "existence query" {
					existenceQuery.WillReturnError(dbError)
				} else {
					existenceQuery.WillReturnRows(sqlmock.NewRows([]string{"id", "name", "capacity", "open"}).
						AddRow(7, "Go Workshop", 30, true))
					update := mock.ExpectExec("UPDATE activities SET open = ? WHERE id = ?").WithArgs(false, 7)
					switch tc.name {
					case "update execution":
						update.WillReturnError(dbError)
					case "rows affected":
						update.WillReturnResult(sqlmock.NewErrorResult(dbError))
					case "read updated activity":
						update.WillReturnResult(sqlmock.NewResult(0, 1))
						mock.ExpectQuery(`SELECT id, name, capacity, open FROM activities WHERE id = ?`).
							WithArgs(7).WillReturnError(dbError)
					}
				}

				req := httptest.NewRequest(http.MethodPatch, "/activities/7", strings.NewReader(`{"open":false}`))
				rec := httptest.NewRecorder()
				activityDetailHandler(db)(rec, req)
				assertJSONError(t, rec, http.StatusInternalServerError, tc.wantError)
				if !strings.Contains(logs.String(), dbError.Error()) {
					t.Errorf("database error missing from server log: %q", logs.String())
				}
			})
		}
	})
}

// newMockDB 统一初始化和清理，每个子测试使用独立的 mock 数据库。
// 使用 Cleanup，确保响应断言提前失败时也会检查未完成的 SQL 预期。
func newMockDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("failed to create mock database: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet SQL expectations: %v", err)
		}
		db.Close()
	})
	return db, mock
}

// assertJSONResponse 检查状态码、响应头，并把完整 JSON 响应解码到指定对象。
func assertJSONResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, body any) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("unexpected status: got %d, want %d, body: %s", rec.Code, wantStatus, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("unexpected Content-Type: got %q, want %q", rec.Header().Get("Content-Type"), "application/json")
	}
	if err := json.Unmarshal(rec.Body.Bytes(), body); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}
}

// assertJSONError 检查统一的错误对象，防止内部错误详情混入响应。
func assertJSONError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantError string) {
	t.Helper()
	var bodyData map[string]string
	assertJSONResponse(t, rec, wantStatus, &bodyData)
	if len(bodyData) != 1 || bodyData["error"] != wantError {
		t.Errorf("unexpected error response: got %v, want error=%q", bodyData, wantError)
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
