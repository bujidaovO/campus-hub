package httpapi

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"campus_hub/internal/activity"

	"github.com/DATA-DOG/go-sqlmock"
)

const selectActivitySQL = "SELECT id, name, capacity, open FROM activities WHERE id = ?"

// GET /activities/{id} 查询单个活动。
func TestActivityDetailHandlerGET(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		db, mock := newMockDB(t)
		rows := sqlmock.NewRows([]string{"id", "name", "capacity", "open"}).
			AddRow(7, "Go Workshop", 30, false)
		mock.ExpectQuery(selectActivitySQL).WithArgs(7).WillReturnRows(rows)

		req := httptest.NewRequest(http.MethodGet, "/activities/7", nil)
		rec := httptest.NewRecorder()
		activityDetailHandler(db)(rec, req)

		var body activity.Activity
		assertJSONResponse(t, rec, http.StatusOK, &body)
		want := activity.Activity{ID: 7, Name: "Go Workshop", Capacity: 30, Open: false}
		if body != want {
			t.Errorf("unexpected activity: got %+v, want %+v", body, want)
		}
	})

	t.Run("invalid id", func(t *testing.T) {
		testInvalidActivityIDs(t, http.MethodGet, "")
	})

	t.Run("not found", func(t *testing.T) {
		db, mock := newMockDB(t)
		// SQL 正常执行但没有匹配的行，处理函数应返回 404。
		rows := sqlmock.NewRows([]string{"id", "name", "capacity", "open"})
		mock.ExpectQuery(selectActivitySQL).WithArgs(7).WillReturnRows(rows)

		req := httptest.NewRequest(http.MethodGet, "/activities/7", nil)
		rec := httptest.NewRecorder()
		activityDetailHandler(db)(rec, req)
		assertJSONError(t, rec, http.StatusNotFound, "activity not found")
	})

	t.Run("query failure", func(t *testing.T) {
		db, mock := newMockDB(t)
		logs := captureTestLogs(t)
		dbError := errors.New("mock detail database failure")
		mock.ExpectQuery(selectActivitySQL).WithArgs(7).WillReturnError(dbError)

		req := httptest.NewRequest(http.MethodGet, "/activities/7", nil)
		rec := httptest.NewRecorder()
		activityDetailHandler(db)(rec, req)

		assertJSONError(t, rec, http.StatusInternalServerError, "failed to load activity")
		if !strings.Contains(logs.String(), dbError.Error()) {
			t.Error("database error missing from server log")
		}
	})
}

// TestActivityDetailHandlerPATCH 验证管理员修改活动时的输入校验、更新结果和错误响应。
func TestActivityDetailHandlerPATCH(t *testing.T) {
	t.Run("updated", testUpdateFields)
	t.Run("invalid id", func(t *testing.T) {
		testInvalidActivityIDs(t, http.MethodPatch, `{"open":false}`)
	})
	t.Run("invalid body", testInvalidUpdateBody)

	t.Run("empty update", func(t *testing.T) {
		db, mock, req := newAdminActivityRequest(t, http.MethodPatch, "/activities/7", `{}`)
		// 当前实现先确认活动存在，再检查是否提供了待更新的字段。
		expectExistingActivity(mock)

		rec := httptest.NewRecorder()
		activityDetailHandler(db)(rec, req)
		assertJSONError(t, rec, http.StatusBadRequest, "update payload must not be empty")
	})

	t.Run("not found", func(t *testing.T) {
		db, mock, req := newAdminActivityRequest(t, http.MethodPatch, "/activities/7", `{"open":false}`)
		rows := sqlmock.NewRows([]string{"id", "name", "capacity", "open"})
		mock.ExpectQuery(selectActivitySQL).WithArgs(7).WillReturnRows(rows)

		rec := httptest.NewRecorder()
		activityDetailHandler(db)(rec, req)
		assertJSONError(t, rec, http.StatusNotFound, "activity not found")
	})

	t.Run("database failure", testUpdateDatabaseFailure)
}

// testInvalidActivityIDs 验证公开 GET 和通过授权的 PATCH 都在查询活动之前拒绝非法 ID。
func testInvalidActivityIDs(t *testing.T, method, body string) {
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
			var db *sql.DB
			var req *http.Request
			if method == http.MethodPatch {
				db, _, req = newAdminActivityRequest(t, method, tc.url, body)
			} else {
				req = httptest.NewRequest(method, tc.url, strings.NewReader(body))
			}
			rec := httptest.NewRecorder()
			activityDetailHandler(db)(rec, req)
			assertJSONError(t, rec, http.StatusBadRequest, "invalid activity id")
		})
	}
}

// 每个更新场景都从同一条活动记录开始。
func expectExistingActivity(mock sqlmock.Sqlmock) {
	rows := sqlmock.NewRows([]string{"id", "name", "capacity", "open"}).
		AddRow(7, "Go Workshop", 30, true)
	mock.ExpectQuery(selectActivitySQL).WithArgs(7).WillReturnRows(rows)
}

// testUpdateFields 核对管理员修改各字段时的 SQL 参数和返回的活动数据。
func testUpdateFields(t *testing.T) {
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
			db, mock, req := newAdminActivityRequest(t, http.MethodPatch, "/activities/7", tc.body)
			// 授权后依次检查活动、执行更新并回查，即使值没有变化也要回查。
			expectExistingActivity(mock)
			mock.ExpectExec(tc.query).WithArgs(tc.args...).
				WillReturnResult(sqlmock.NewResult(0, tc.rowsAffected))
			updated := sqlmock.NewRows([]string{"id", "name", "capacity", "open"}).
				AddRow(tc.want.ID, tc.want.Name, tc.want.Capacity, tc.want.Open)
			mock.ExpectQuery(selectActivitySQL).WithArgs(7).WillReturnRows(updated)

			rec := httptest.NewRecorder()
			activityDetailHandler(db)(rec, req)

			var body activity.Activity
			assertJSONResponse(t, rec, http.StatusOK, &body)
			if body != tc.want {
				t.Errorf("unexpected updated activity: got %+v, want %+v", body, tc.want)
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
}

// testInvalidUpdateBody 验证管理员提交非法请求体时返回 400，且不查询活动。
func testInvalidUpdateBody(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantError string
	}{
		{"malformed json", `{"name":`, "invalid request body"},
		{"empty body", "", "invalid request body"},
		{"second object", `{"open":false} {"open":true}`, "invalid request body"},
		{"trailing text", `{"open":false} junk`, "invalid request body"},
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
			db, _, req := newAdminActivityRequest(t, http.MethodPatch, "/activities/7", tc.body)
			rec := httptest.NewRecorder()
			activityDetailHandler(db)(rec, req)
			assertJSONError(t, rec, http.StatusBadRequest, tc.wantError)
		})
	}
}

// testUpdateDatabaseFailure 在管理员通过检查后逐步模拟更新故障，核对错误响应和日志。
func testUpdateDatabaseFailure(t *testing.T) {
	const updateSQL = "UPDATE activities SET open = ? WHERE id = ?"
	const body = `{"open":false}`
	dbError := errors.New("mock update database failure")

	checkFailure := func(t *testing.T, db *sql.DB, req *http.Request, wantError string) {
		t.Helper()
		logs := captureTestLogs(t)
		rec := httptest.NewRecorder()
		activityDetailHandler(db)(rec, req)

		assertJSONError(t, rec, http.StatusInternalServerError, wantError)
		if !strings.Contains(logs.String(), dbError.Error()) {
			t.Error("database error missing from server log")
		}
	}

	t.Run("existence query", func(t *testing.T) {
		db, mock, req := newAdminActivityRequest(t, http.MethodPatch, "/activities/7", body)
		mock.ExpectQuery(selectActivitySQL).WithArgs(7).WillReturnError(dbError)
		checkFailure(t, db, req, "internal server error")
	})

	t.Run("update execution", func(t *testing.T) {
		db, mock, req := newAdminActivityRequest(t, http.MethodPatch, "/activities/7", body)
		expectExistingActivity(mock)
		mock.ExpectExec(updateSQL).WithArgs(false, 7).WillReturnError(dbError)
		checkFailure(t, db, req, "internal server error")
	})

	t.Run("rows affected", func(t *testing.T) {
		db, mock, req := newAdminActivityRequest(t, http.MethodPatch, "/activities/7", body)
		expectExistingActivity(mock)
		mock.ExpectExec(updateSQL).WithArgs(false, 7).WillReturnResult(sqlmock.NewErrorResult(dbError))
		checkFailure(t, db, req, "internal server error")
	})

	t.Run("read updated activity", func(t *testing.T) {
		db, mock, req := newAdminActivityRequest(t, http.MethodPatch, "/activities/7", body)
		expectExistingActivity(mock)
		mock.ExpectExec(updateSQL).WithArgs(false, 7).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery(selectActivitySQL).WithArgs(7).WillReturnError(dbError)
		checkFailure(t, db, req, "failed to load updated activity")
	})
}
