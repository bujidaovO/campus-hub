package user

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

const tokenByteLen = 32

// generateToken 生成发给客户端的原始凭据。服务端只保存它的摘要。
func generateToken() string {
	raw := make([]byte, tokenByteLen)
	rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func hashToken(token string) [32]byte {
	data := []byte(token)
	digest := sha256.Sum256(data)

	return digest
}
