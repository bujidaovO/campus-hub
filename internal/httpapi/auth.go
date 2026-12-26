package httpapi

import (
	"campus_hub/internal/user"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strings"
)

// parseBearerToken 从唯一的 Authorization 请求头中提取 Token，保留原始大小写。
// ok 为 true 只表示请求头格式和 Token 字符检查通过。此时还没有查询会话。
func parseBearerToken(r *http.Request) (string, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}

	before, token, found := strings.Cut(values[0], " ")
	if !strings.EqualFold("Bearer", before) {
		return "", false
	}
	if !found {
		return "", false
	}

	token = strings.TrimLeft(token, " ")
	if len(token) == 0 {
		return "", false
	}

	// 只接受本项目签发的无填充 Base64URL 字符。
	for _, ch := range token {
		allowed := (ch >= 'A' && ch <= 'Z') ||
			(ch >= 'a' && ch <= 'z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '-' || ch == '_'
		if !allowed {
			return "", false
		}
	}
	return token, true
}

// writeUnauthorized 提示客户端提供 Bearer 凭据，并返回统一的 401 响应。
func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeJSONError(w, http.StatusUnauthorized, "unauthorized")
}

// requireLogin 检查当前请求是否已登录。
// 它先用 parseBearerToken 提取 Token，再用 user.GetSessionUserID 查询有效会话。
// ok 为 true 时，调用方可以使用返回的 UID 继续处理请求。
// ok 为 false 时，已写入 401（凭据缺失或无效）或 500（查询失败），调用方应直接返回。
func requireLogin(db *sql.DB, w http.ResponseWriter, r *http.Request) (int, bool) {
	token, ok := parseBearerToken(r)
	if !ok {
		writeUnauthorized(w)
		return 0, false
	}

	uid, err := user.GetSessionUserID(db, token)
	if errors.Is(err, user.ErrInvalidSession) {
		writeUnauthorized(w)
		return 0, false
	}
	if err != nil {
		log.Println("failed to verify session")
		writeJSONError(w, http.StatusInternalServerError, "failed to verify session")
		return 0, false
	}

	return uid, true
}

// requireAdmin 先验证会话，再按会话所属的 UID 查询当前角色，只允许管理员继续。
// 返回 false 时已经写入错误响应，调用方应直接返回。
func requireAdmin(db *sql.DB, w http.ResponseWriter, r *http.Request) bool {
	uid, ok := requireLogin(db, w, r)
	if !ok {
		return false
	}

	role, err := user.GetRole(db, uid)
	if errors.Is(err, sql.ErrNoRows) {
		// 用户可能在查询会话和查询角色之间被删除。
		writeUnauthorized(w)
		return false
	}
	if err != nil {
		log.Println("failed to look up user role")
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return false
	}
	if role != "admin" {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return false
	}

	return true
}
