package httpapi

import (
	"campus_hub/internal/user"
	"database/sql"
	"encoding/json"
	"log"
	"math"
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

// loginHandler 验证 UID 和密码，成功创建会话后才把 Token 发给客户端。
func loginHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}

		var req LoginRequest
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		err := decodeSingleJSON(decoder, &req)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		// users.id 是 MySQL 的有符号 INT 自增主键。
		if req.UID <= 0 || req.UID > math.MaxInt32 {
			writeJSONError(w, http.StatusBadRequest, "invalid UID")
			return
		}
		if req.Password == "" {
			writeJSONError(w, http.StatusBadRequest, "password is required")
			return
		}

		ok, err := user.Authenticate(db, req.UID, req.Password)
		if err != nil {
			log.Println("failed to authenticate user")
			writeJSONError(w, http.StatusInternalServerError, "failed to log in")
			return
		}
		if !ok {
			// UID 不存在和密码错误对外使用相同的响应。
			writeJSONError(w, http.StatusUnauthorized, "invalid UID or password")
			return
		}

		token, err := user.CreateSession(db, req.UID)
		if err != nil {
			log.Println("failed to create session")
			writeJSONError(w, http.StatusInternalServerError, "failed to log in")
			return
		}

		// 响应含有原始 Token，禁止缓存。
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, LoginResponse{Token: token})
	}
}

// meHandler 返回当前用户的 UID，身份只取自服务端验证过的会话。
func meHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}

		w.Header().Set("Cache-Control", "no-store")
		uid, ok := requireLogin(db, w, r)
		if !ok {
			// requireLogin 已经写入错误响应。
			return
		}

		writeJSON(w, http.StatusOK, MeResponse{UID: uid})
	}
}
