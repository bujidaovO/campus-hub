package user

import (
	"database/sql"
	"errors"
)

// ErrInvalidSession 表示没有与 Token 匹配的有效会话。
var ErrInvalidSession = errors.New("invalid session")

// CreateSession 为已通过身份验证的用户创建一小时的会话。
// 数据库只保存 Token 摘要，写入成功后才返回原始 Token。
func CreateSession(db *sql.DB, uid int) (string, error) {
	token := generateToken()
	digest := hashToken(token)

	_, err := db.Exec(`
		INSERT INTO sessions (token_hash, user_id, expires_at)
		VALUES (?, ?, UTC_TIMESTAMP() + INTERVAL 1 HOUR)
	`, digest[:], uid)
	if err != nil {
		return "", err
	}

	return token, nil
}

// GetSessionUserID 根据原始 Token 查询未过期的会话，返回会话所属用户的 UID。
func GetSessionUserID(db *sql.DB, token string) (int, error) {
	if token == "" {
		return 0, ErrInvalidSession
	}

	digest := hashToken(token)
	row := db.QueryRow(`
		SELECT user_id
		FROM sessions
		WHERE token_hash = ? AND expires_at > UTC_TIMESTAMP()
	`, digest[:])

	var uid int
	err := row.Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrInvalidSession
	}
	if err != nil {
		return 0, err
	}

	return uid, nil
}

// DeleteSession 只撤销指定 Token 对应的会话。记录已不存在时也视为成功。
func DeleteSession(db *sql.DB, token string) error {
	if token == "" {
		return ErrInvalidSession
	}

	digest := hashToken(token)
	_, err := db.Exec("DELETE FROM sessions WHERE token_hash = ?", digest[:])
	return err
}
