package httpapi

type RegisterRequest struct {
	DisplayName string `json:"display_name"`

	Password string `json:"password"`
}

type RegisterResponse struct {
	UID int `json:"uid"`
}

type LoginRequest struct {
	UID      int    `json:"uid"`
	Password string `json:"password"`
}

type LoginResponse struct {
	Token string `json:"token"`
}

type MeResponse struct {
	UID int `json:"uid"`
}
