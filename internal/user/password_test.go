package user

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

func TestHashPassword(t *testing.T) {
	// 保留首尾空格，便于验证哈希使用了完整的原始密码。
	password := " " + rand.Text() + " "
	encoded := hashPassword(password)
	salt, digest := decodeTestHash(t, encoded)
	gotSalt, gotDigest, err := decodePasswordHash(encoded)
	if err != nil || !bytes.Equal(gotSalt, salt) || !bytes.Equal(gotDigest, digest) {
		t.Fatal("could not decode the salt and digest produced by hashPassword")
	}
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

func TestDecodePasswordHash(t *testing.T) {
	// 固定的测试字节只用来验证格式与解码，不需要数据库或真实密码。
	salt := bytes.Repeat([]byte{0xfb}, 16)
	digest := bytes.Repeat([]byte{0xff}, 32)
	encode := base64.RawStdEncoding.EncodeToString
	const header = "$argon2id$v=19$m=65536,t=3,p=4$"
	valid := header + encode(salt) + "$" + encode(digest)

	gotSalt, gotDigest, err := decodePasswordHash(valid)
	if err != nil {
		t.Fatal("rejected a valid stored hash")
	}
	if !bytes.Equal(gotSalt, salt) || !bytes.Equal(gotDigest, digest) {
		t.Fatal("decoded salt or digest differs from the original bytes")
	}

	cases := []struct {
		name    string
		encoded string
	}{
		{"empty", ""},
		{"missing prefix", valid[1:]},
		{"unexpected prefix", "x" + valid},
		{"missing digest", header + encode(salt)},
		{"extra field", valid + "$"},
		{"other algorithm", strings.Replace(valid, "argon2id", "argon2i", 1)},
		{"other version", strings.Replace(valid, "v=19", "v=16", 1)},
		{"unsupported memory", strings.Replace(valid, "m=65536", "m=32768", 1)},
		{"zero iterations", strings.Replace(valid, "t=3", "t=0", 1)},
		{"zero parallelism", strings.Replace(valid, "p=4", "p=0", 1)},
		{"extra parameter data", strings.Replace(valid, "p=4", "p=4x", 1)},
		{"embedded newline", header + "\n" + encode(salt) + "$" + encode(digest)},
		{"nonzero trailing bits", valid[:len(valid)-1] + "/"},
		{"bad salt encoding", header + "!$" + encode(digest)},
		{"short salt", header + encode(salt[:15]) + "$" + encode(digest)},
		{"long salt", header + encode(append(salt, 0)) + "$" + encode(digest)},
		{"bad digest encoding", header + encode(salt) + "$!"},
		{"short digest", header + encode(salt) + "$" + encode(digest[:31])},
		{"long digest", header + encode(salt) + "$" + encode(append(digest, 0))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotSalt, gotDigest, err := decodePasswordHash(tc.encoded)
			if err == nil {
				t.Fatal("accepted an invalid stored hash")
			}
			if gotSalt != nil || gotDigest != nil {
				t.Fatal("returned partial data on failure")
			}
		})
	}
}

func TestVerifyPassword(t *testing.T) {
	password := " " + rand.Text() + " "
	encoded := hashPassword(password)

	// 只改摘要的一个字节，保持整条记录的格式合法。
	_, digest := decodeTestHash(t, encoded)
	digest[0] ^= 1
	changed := encoded[:strings.LastIndexByte(encoded, '$')+1] + base64.RawStdEncoding.EncodeToString(digest)

	tests := []struct {
		name      string
		password  string
		encoded   string
		wantMatch bool
		wantErr   error
	}{
		{"original password", password, encoded, true, nil},
		{"wrong password", password + "x", encoded, false, nil},
		{"trimmed password", strings.TrimSpace(password), encoded, false, nil},
		{"changed digest", password, changed, false, nil},
		{"invalid stored hash", password, "$argon2id$v=19", false, errInvalidPasswordHash},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			match, err := verifyPassword(tt.password, tt.encoded)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("unexpected error result, want %v", tt.wantErr)
			}
			if match != tt.wantMatch {
				t.Errorf("match = %t, want %t", match, tt.wantMatch)
			}
		})
	}
}
