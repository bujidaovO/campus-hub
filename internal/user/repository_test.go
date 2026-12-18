package user

import (
	"crypto/rand"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAuthenticate(t *testing.T) {
	const query = "SELECT password_hash FROM users WHERE id = ?"
	password := " " + rand.Text() + " "
	encoded := hashPassword(password)
	dbErr := errors.New("mock query failure")

	tests := []struct {
		name      string
		uid       int
		password  string
		rows      *sqlmock.Rows
		queryErr  error
		wantMatch bool
		wantErr   error
	}{
		{
			name: "correct credentials", uid: 7, password: password,
			rows:      sqlmock.NewRows([]string{"password_hash"}).AddRow(encoded),
			wantMatch: true,
		},
		{
			name: "wrong password", uid: 7, password: password + "x",
			rows: sqlmock.NewRows([]string{"password_hash"}).AddRow(encoded),
		},
		{
			name: "unknown UID", uid: 42, password: password,
			rows: sqlmock.NewRows([]string{"password_hash"}),
		},
		{
			name: "malformed stored hash", uid: 9, password: password,
			rows:    sqlmock.NewRows([]string{"password_hash"}).AddRow("invalid"),
			wantErr: errInvalidPasswordHash,
		},
		{
			name: "query failure", uid: 11, password: password,
			queryErr: dbErr, wantErr: dbErr,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			expected := mock.ExpectQuery(query).WithArgs(tt.uid)
			if tt.queryErr != nil {
				expected.WillReturnError(tt.queryErr)
			} else {
				expected.WillReturnRows(tt.rows)
			}

			match, err := Authenticate(db, tt.uid, tt.password)
			if match != tt.wantMatch || !errors.Is(err, tt.wantErr) {
				t.Errorf("got match=%t, hasError=%t, want match=%t, err=%v", match, err != nil, tt.wantMatch, tt.wantErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Error("expected a password_hash lookup by UID")
			}
		})
	}
}
