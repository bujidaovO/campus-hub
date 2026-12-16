package user

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

func TestHashPassword(t *testing.T) {
	// 保留首尾空格，便于验证哈希使用了完整的原始密码。
	password := " " + rand.Text() + " "
	salt, digest := decodeTestHash(t, hashPassword(password))
	otherSalt, otherDigest := decodeTestHash(t, hashPassword(password))

	if bytes.Equal(salt, otherSalt) {
		t.Fatal("two calls reused the same salt")
	}
	if bytes.Equal(digest, otherDigest) {
		t.Fatal("different salts produced the same digest")
	}
	newHash := argon2.IDKey([]byte(password), salt, argon2Time, argon2MemoryKiB, argon2Threads, argon2KeyLen)

	if !bytes.Equal(newHash, digest) {
		t.Fatal("recomputed Argon2id hash does not match the stored hash")
	}
}

// decodeTestHash 只解析本项目当前的存储格式，返回解码后的盐和摘要。
func decodeTestHash(t *testing.T, encoded string) ([]byte, []byte) {
	t.Helper()

	// 开头的 $ 会让 parts[0] 成为空字符串，最后两段分别是盐和摘要。
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" ||
		parts[2] != "v=19" || parts[3] != "m=65536,t=3,p=4" {
		t.Fatal("unexpected Argon2id format or parameters")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) != 16 {
		t.Fatal("expected a Base64-encoded 16-byte salt")
	}
	digest, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(digest) != 32 {
		t.Fatal("expected a Base64-encoded 32-byte digest")
	}
	return salt, digest
}
