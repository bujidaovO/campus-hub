package httpapi

import (
	"database/sql"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"campus_hub/internal/activity"

	"github.com/DATA-DOG/go-sqlmock"
)

const listActivitiesSQL = `
	SELECT id, name, capacity, open FROM activities
	ORDER BY id ASC LIMIT ? OFFSET ?
`

// GET /activities 先验证分页参数，再检查数据库查询和返回的活动列表。
func TestActivitiesHandlerGET(t *testing.T) {
	testInvalidPagination(t)
	testValidPagination(t)

	t.Run("query failure", func(t *testing.T) {
		db, mock := newMockDB(t)
		logs := captureTestLogs(t)
		dbError := errors.New("mock list database failure")
		mock.ExpectQuery(listActivitiesSQL).WithArgs(10, 0).WillReturnError(dbError)

		req := httptest.NewRequest(http.MethodGet, "/activities", nil)
		rec := httptest.NewRecorder()
		activitiesHandler(db)(rec, req)

		assertJSONError(t, rec, http.StatusInternalServerError, "failed to load activities")
		if !strings.Contains(logs.String(), dbError.Error()) {
			t.Error("database error missing from server log")
		}
	})
}

func testInvalidPagination(t *testing.T) {
	tests := []struct {
		name      string
		url       string
		wantError string
	}{
		// 页码和每页数量都只能传一次，且必须是正整数。
		{"zero page", "/activities?page=0", "invalid Page parameter"},
		{"negative page", "/activities?page=-1", "invalid Page parameter"},
		{"non-numeric page", "/activities?page=abc", "invalid Page parameter"},
		{"empty page", "/activities?page=", "invalid Page parameter"},
		{"duplicate page", "/activities?page=1&page=2", "invalid Page parameter"},
		// 每页最多返回 100 条。
		{"zero page size", "/activities?page_size=0", "invalid PageSize parameter"},
		{"negative page size", "/activities?page_size=-1", "invalid PageSize parameter"},
		{"too large page size", "/activities?page_size=101", "invalid PageSize parameter"},
		{"non-numric page size", "/activities?page_size=abc", "invalid PageSize parameter"},
		{"empty page size", "/activities?page_size=", "invalid PageSize parameter"},
		{"duplicate page size", "/activities?page_size=1&page_size=2", "invalid PageSize parameter"},
		// 补充整数解析的边界，空格通过 URL 编码传入。
		{"decimal page", "/activities?page=1.5", "invalid Page parameter"},
		{"leading space page", "/activities?page=%201", "invalid Page parameter"},
		{"trailing space page", "/activities?page=1%20", "invalid Page parameter"},
		{"page integer overflow", "/activities?page=999999999999999999999999", "invalid Page parameter"},
		{"decimal page size", "/activities?page_size=1.5", "invalid PageSize parameter"},
		{"leading space page size", "/activities?page_size=%202", "invalid PageSize parameter"},
		{"trailing space page size", "/activities?page_size=2%20", "invalid PageSize parameter"},
		{"page size integer overflow", "/activities?page_size=999999999999999999999999", "invalid PageSize parameter"},
		// page 本身合法，但 (page - 1) * page_size 会溢出。
		{
			"offset overflow",
			"/activities?page=" + strconv.Itoa(math.MaxInt/100+2) + "&page_size=100",
			"invalid pagination parameters",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.url, nil)
			rec := httptest.NewRecorder()
			// 非法参数应在查询前返回 400。
			activitiesHandler(nil)(rec, req)
			assertJSONError(t, rec, http.StatusBadRequest, tc.wantError)
		})
	}
}

func testValidPagination(t *testing.T) {
	twoActivities := []activity.Activity{
		{ID: 1, Name: "Activity A", Capacity: 30, Open: true},
		{ID: 2, Name: "Activity B", Capacity: 20, Open: false},
	}
	oneActivity := []activity.Activity{{ID: 7, Name: "Go Workshop", Capacity: 30, Open: false}}
	largestPage := math.MaxInt/100 + 1
	pages := []struct {
		name     string
		url      string
		page     int
		pageSize int
		offset   int
		want     []activity.Activity
	}{
		{"default pagination", "/activities", 1, 10, 0, twoActivities},
		{"specified pagination", "/activities?page=3&page_size=2", 3, 2, 4, twoActivities},
		{"empty result", "/activities?page=3&page_size=100", 3, 100, 200, []activity.Activity{}},
		{"minimum page size", "/activities?page=2&page_size=1", 2, 1, 1, oneActivity},
		{"page only", "/activities?page=3", 3, 10, 20, oneActivity},
		{"page size only", "/activities?page_size=2", 1, 2, 0, oneActivity},
		{"largest safe offset", "/activities?page=" + strconv.Itoa(largestPage) + "&page_size=100",
			largestPage, 100, math.MaxInt / 100 * 100, oneActivity},
	}

	for _, tc := range pages {
		t.Run(tc.name, func(t *testing.T) {
			// 准备数据库返回的行，并检查 SQL 实际收到的分页参数。
			db, mock := newMockDB(t)
			rows := sqlmock.NewRows([]string{"id", "name", "capacity", "open"})
			for _, item := range tc.want {
				rows.AddRow(item.ID, item.Name, item.Capacity, item.Open)
			}
			mock.ExpectQuery(listActivitiesSQL).WithArgs(tc.pageSize, tc.offset).WillReturnRows(rows)

			req := httptest.NewRequest(http.MethodGet, tc.url, nil)
			rec := httptest.NewRecorder()
			activitiesHandler(db)(rec, req)

			var body ActivityListResponse
			assertJSONResponse(t, rec, http.StatusOK, &body)
			if body.Page != tc.page || body.PageSize != tc.pageSize {
				t.Errorf("unexpected pagination: got page=%d page_size=%d, want page=%d page_size=%d",
					body.Page, body.PageSize, tc.page, tc.pageSize)
			}
			// 空页应返回 []。null 和 [] 的长度都为 0，需单独检查 nil。
			if body.Data == nil {
				t.Fatal("missing or null data, want a JSON array")
			}
			if len(body.Data) != len(tc.want) {
				t.Fatalf("got %d activities, want %d", len(body.Data), len(tc.want))
			}
			for i, want := range tc.want {
				if body.Data[i] != want {
					t.Errorf("activity %d: got %+v, want %+v", i, body.Data[i], want)
				}
			}
		})
	}
}

const insertActivitySQL = "INSERT INTO activities (name, capacity, open) VALUES (?, ?, ?)"

// TestActivitiesHandlerPOST 使用管理员请求验证活动创建、输入校验和写入失败。
func TestActivitiesHandlerPOST(t *testing.T) {
	const validBody = `{"name":"Go Workshop","capacity":30}`

	t.Run("created", func(t *testing.T) {
		// 新活动默认开放，检查写入参数和数据库生成的 ID。
		// 一个完整的 JSON 后面允许有空白字符。
		db, mock, req := newAdminActivityRequest(t, http.MethodPost, "/activities", validBody+" \t\n")
		mock.ExpectExec(insertActivitySQL).
			WithArgs("Go Workshop", 30, true).
			WillReturnResult(sqlmock.NewResult(42, 1))

		rec := httptest.NewRecorder()
		activitiesHandler(db)(rec, req)

		var body map[string]int
		assertJSONResponse(t, rec, http.StatusCreated, &body)
		if len(body) != 1 || body["id"] != 42 {
			t.Errorf("unexpected created response: got %v, want id=42", body)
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
			{"second object", validBody + " {}", "invalid request body"},
			{"trailing text", validBody + " junk", "invalid request body"},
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
				db, _, req := newAdminActivityRequest(t, http.MethodPost, "/activities", tc.body)
				rec := httptest.NewRecorder()
				activitiesHandler(db)(rec, req)
				assertJSONError(t, rec, http.StatusBadRequest, tc.wantError)
			})
		}
	})

	t.Run("database failure", func(t *testing.T) {
		dbError := errors.New("mock create database failure")

		checkFailure := func(t *testing.T, db *sql.DB, req *http.Request) {
			t.Helper()
			logs := captureTestLogs(t)
			rec := httptest.NewRecorder()
			activitiesHandler(db)(rec, req)

			assertJSONError(t, rec, http.StatusInternalServerError, "failed to create activity")
			if !strings.Contains(logs.String(), dbError.Error()) {
				t.Error("database error missing from server log")
			}
		}

		t.Run("insert failure", func(t *testing.T) {
			db, mock, req := newAdminActivityRequest(t, http.MethodPost, "/activities", validBody)
			mock.ExpectExec(insertActivitySQL).WithArgs("Go Workshop", 30, true).WillReturnError(dbError)
			checkFailure(t, db, req)
		})

		t.Run("insert id failure", func(t *testing.T) {
			// INSERT 成功，读取 LastInsertId 时才出错。
			db, mock, req := newAdminActivityRequest(t, http.MethodPost, "/activities", validBody)
			mock.ExpectExec(insertActivitySQL).WithArgs("Go Workshop", 30, true).
				WillReturnResult(sqlmock.NewErrorResult(dbError))
			checkFailure(t, db, req)
		})
	})
}
