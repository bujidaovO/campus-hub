package user

import (
	"database/sql"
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
