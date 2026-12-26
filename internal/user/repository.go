package user

import (
	"database/sql"
	"errors"
)

// Register执行用户的注册任务，允许跨包调用
func Register(db *sql.DB, displayName string, password string) (int, error) {
	password_hash := hashPassword(password)
	result, err := db.Exec(
		"INSERT INTO users (display_name, password_hash) VALUES(?, ?)",
		displayName,
		password_hash,
	)
	if err != nil {
		return 0, err
	}

	uid, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	return int(uid), nil
}

// Authenticate 验证 UID 和密码。UID 不存在和密码错误都返回 false, nil。
func Authenticate(db *sql.DB, uid int, password string) (bool, error) {
	var encoded string
	row := db.QueryRow("SELECT password_hash FROM users WHERE id = ?", uid)
	err := row.Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	return verifyPassword(password, encoded)
}

// GetRole 按 UID 查询并返回用户的当前角色，找不到用户时返回 sql.ErrNoRows。
func GetRole(db *sql.DB, uid int) (string, error) {
	var role string
	row := db.QueryRow("SELECT role FROM users WHERE id = ?", uid)
	err := row.Scan(&role)
	if err != nil {
		return "", err
	}

	return role, nil
}
