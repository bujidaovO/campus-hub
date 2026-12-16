package httpapi

import (
	"campus_hub/internal/user"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"unicode/utf8"
)

/*
registerHandler

	│
	├── ① 检查 HTTP 请求方法
	├── ② 解码 JSON 请求体
	├── ③ 校验昵称和密码
	├── ④ 调用 user.Register()
	├── ⑤ 处理数据库错误
	└── ⑥ 返回 201 和 UID
*/
func registerHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeJSONError(
				w,
				http.StatusMethodNotAllowed,
				"method not allowed",
			)
			return
		}

		var req RegisterRequest

		decoder := json.NewDecoder(r.Body)
		// 注册请求只接受已声明的字段。
		decoder.DisallowUnknownFields()

		// decodeSingleJSON 读完注册信息后会再解码一次，只有遇到 io.EOF 才算正常结束。
		err := decodeSingleJSON(decoder, &req)
		if err != nil {
			writeJSONError(
				w,
				http.StatusBadRequest,
				"invalid request body",
			)
			return
		}

		req.DisplayName = strings.TrimSpace(req.DisplayName)

		if req.DisplayName == "" {
			writeJSONError(
				w,
				http.StatusBadRequest,
				"display_name is required",
			)
			return
		}

		if utf8.RuneCountInString(req.DisplayName) > 50 {
			writeJSONError(
				w,
				http.StatusBadRequest,
				"display_name must not exceed 50 characters",
			)
			return
		}

		if req.Password == "" {
			writeJSONError(
				w,
				http.StatusBadRequest,
				"password is required",
			)
			return
		}

		uid, err := user.Register(db, req.DisplayName, req.Password)

		//由于错误日志可能涉及密码，因此只简单记录注册失败
		if err != nil {
			log.Println("failed to register user")
			writeJSONError(
				w,
				http.StatusInternalServerError,
				"failed to register user",
			)
			return
		}

		writeJSON(
			w,
			http.StatusCreated,
			RegisterResponse{
				UID: uid,
			},
		)
	}
}
