package httpapi

type RegisterRequest struct {
	DisplayName string `json:"display_name"`

	Password string `json:"password"`
}

type RegisterResponse struct {
	UID int `json:"uid"`
}
