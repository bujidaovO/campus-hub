package user

import (
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

const insertSessionSQL = `
	INSERT INTO sessions (token_hash, user_id, expires_at)
	VALUES (?, ?, UTC_TIMESTAMP() + INTERVAL 1 HOUR)
`

const selectSessionUserIDSQL = `
	SELECT user_id
	FROM sessions
	WHERE token_hash = ? AND expires_at > UTC_TIMESTAMP()
`

const deleteSessionSQL = "DELETE FROM sessions WHERE token_hash = ?"

func newSessionMockDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			// 不在测试输出中打印可能包含凭据或摘要的 SQL 参数。
			t.Error("session SQL expectations were not met")
		}
		db.Close()
	})
	return db, mock
}

// Token 在 CreateSession 内部随机生成，先记录传给数据库的摘要，再与返回值核对。
type capturedTokenHash [sha256.Size]byte

func (h *capturedTokenHash) Match(value driver.Value) bool {
	b, ok := value.([]byte)
	if !ok || len(b) != len(h) {
		return false
	}
	copy(h[:], b)
	return true
}

func TestCreateSession(t *testing.T) {
	t.Run("two logins for the same user", func(t *testing.T) {
		db, mock := newSessionMockDB(t)
		var previous string
		for range 2 {
			var stored capturedTokenHash
			mock.ExpectExec(insertSessionSQL).WithArgs(&stored, 7).
				WillReturnResult(sqlmock.NewResult(0, 1))

			token, err := CreateSession(db, 7)
			if err != nil {
				t.Fatal("session insert failed")
			}
			raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
			if err != nil || len(raw) != 32 || len(token) != 43 {
				t.Fatal("expected the original token in unpadded Base64url")
			}
			if stored != sha256.Sum256([]byte(token)) {
				t.Fatal("stored digest does not match the returned token")
			}
			if token == previous {
				t.Fatal("two sessions reused the same token")
			}
			previous = token
		}
	})

	t.Run("insert failure returns no token", func(t *testing.T) {
		db, mock := newSessionMockDB(t)
		dbErr := errors.New("mock session insert failure")
		mock.ExpectExec(insertSessionSQL).WithArgs(&capturedTokenHash{}, 12).
			WillReturnError(dbErr)

		token, err := CreateSession(db, 12)
		if !errors.Is(err, dbErr) || token != "" {
			t.Fatal("expected the insert error and an empty token")
		}
	})
}

func TestGetSessionUserID(t *testing.T) {
	token := generateToken()
	digest := sha256.Sum256([]byte(token))

	t.Run("valid session", func(t *testing.T) {
		db, mock := newSessionMockDB(t)
		rows := sqlmock.NewRows([]string{"user_id"}).AddRow(7)
		mock.ExpectQuery(selectSessionUserIDSQL).WithArgs(digest[:]).WillReturnRows(rows)

		uid, err := GetSessionUserID(db, token)
		if err != nil || uid != 7 {
			t.Fatal("expected the session owner's UID")
		}
	})

	t.Run("empty token", func(t *testing.T) {
		db, _ := newSessionMockDB(t)
		uid, err := GetSessionUserID(db, "")
		if !errors.Is(err, ErrInvalidSession) || uid != 0 {
			t.Fatal("expected an empty token to be rejected without a query")
		}
	})

	t.Run("no active session", func(t *testing.T) {
		db, mock := newSessionMockDB(t)
		// 未知、过期和已撤销的 Token 都查不到有效记录。
		rows := sqlmock.NewRows([]string{"user_id"})
		mock.ExpectQuery(selectSessionUserIDSQL).WithArgs(digest[:]).WillReturnRows(rows)

		uid, err := GetSessionUserID(db, token)
		if !errors.Is(err, ErrInvalidSession) || uid != 0 {
			t.Fatal("expected ErrInvalidSession and no UID")
		}
	})

	t.Run("query failure", func(t *testing.T) {
		db, mock := newSessionMockDB(t)
		dbErr := errors.New("mock session lookup failure")
		mock.ExpectQuery(selectSessionUserIDSQL).WithArgs(digest[:]).WillReturnError(dbErr)

		uid, err := GetSessionUserID(db, token)
		if !errors.Is(err, dbErr) || uid != 0 {
			t.Fatal("expected the database error and no UID")
		}
	})

	t.Run("scan failure", func(t *testing.T) {
		db, mock := newSessionMockDB(t)
		rows := sqlmock.NewRows([]string{"user_id"}).AddRow(nil)
		mock.ExpectQuery(selectSessionUserIDSQL).WithArgs(digest[:]).WillReturnRows(rows)

		uid, err := GetSessionUserID(db, token)
		if err == nil || errors.Is(err, ErrInvalidSession) || uid != 0 {
			t.Fatal("expected a scan error and no UID")
		}
	})
}

func TestDeleteSession(t *testing.T) {
	token := generateToken()
	digest := sha256.Sum256([]byte(token))

	t.Run("delete and retry", func(t *testing.T) {
		db, mock := newSessionMockDB(t)
		// 第一次删除一行，重试时已没有匹配记录。
		mock.ExpectExec(deleteSessionSQL).WithArgs(digest[:]).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(deleteSessionSQL).WithArgs(digest[:]).WillReturnResult(sqlmock.NewResult(0, 0))

		if err := DeleteSession(db, token); err != nil {
			t.Fatal("failed to revoke the session")
		}
		if err := DeleteSession(db, token); err != nil {
			t.Fatal("expected repeated revocation to succeed")
		}
	})

	t.Run("empty token", func(t *testing.T) {
		db, _ := newSessionMockDB(t)
		if err := DeleteSession(db, ""); !errors.Is(err, ErrInvalidSession) {
			t.Fatal("expected an empty token to be rejected without a delete")
		}
	})

	t.Run("delete failure", func(t *testing.T) {
		db, mock := newSessionMockDB(t)
		dbErr := errors.New("mock session deletion failure")
		mock.ExpectExec(deleteSessionSQL).WithArgs(digest[:]).WillReturnError(dbErr)

		if err := DeleteSession(db, token); !errors.Is(err, dbErr) {
			t.Fatal("expected the database error")
		}
	})
}
