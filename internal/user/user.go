package user

type User struct {
	ID           int    `json:"uid"`
	DisplayName  string `json:"display_name"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
}
