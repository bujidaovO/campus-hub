package user

import (
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

func TestGenerateToken(t *testing.T) {
	first := generateToken()
	second := generateToken()
	if first == second {
		t.Fatal("two calls returned the same token")
	}

	for _, token := range []string{first, second} {
		if len(token) != 43 {
			t.Fatalf("token length = %d, want 43", len(token))
		}
		raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
		if err != nil || len(raw) != 32 {
			t.Fatal("expected 32 bytes encoded as unpadded Base64url")
		}
	}
}

func TestHashToken(t *testing.T) {
	token := generateToken()
	if len(token) != 43 {
		t.Fatal("unexpected token length")
	}
	digest := hashToken(token)
	if digest != sha256.Sum256([]byte(token)) {
		t.Fatal("expected SHA-256 of the exact token string")
	}
	if hashToken(token) != digest {
		t.Fatal("digest changed for the same token")
	}
	// 只替换首字符，保持 Token 长度和编码格式不变。
	changed := []byte(token)
	if changed[0] == 'a' {
		changed[0] = 'b'
	} else {
		changed[0] = 'a'
	}
	if hashToken(string(changed)) == digest {
		t.Fatal("a one-character change did not change the digest")
	}
}
