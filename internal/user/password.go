package user

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argon2SaltLen   int    = 16
	argon2Time      uint32 = 3
	argon2MemoryKiB uint32 = 64 * 1024
	argon2Threads   uint8  = 4
	argon2KeyLen    uint32 = 32
)

// func IDKey(password, salt []byte, time, memory uint32, threads uint8, keyLen uint32) []byte

func hashPassword(password string) string {
	salt := make([]byte, argon2SaltLen)
	rand.Read(salt)

	hash := argon2.IDKey([]byte(password), salt, argon2Time, argon2MemoryKiB, argon2Threads, argon2KeyLen)

	encodedSalt := base64.RawStdEncoding.EncodeToString(salt)
	encodedHash := base64.RawStdEncoding.EncodeToString(hash)

	//期望返回格式$argon2id$v=19$m=65536,t=3,p=4$<encodedSalt>$<encodedHash>
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argon2MemoryKiB,
		argon2Time,
		argon2Threads,
		encodedSalt,
		encodedHash,
	)
}

var errInvalidPasswordHash = errors.New("invalid stored password hash")

// decodePasswordHash 只接受当前注册流程生成的 Argon2id 格式和参数。
func decodePasswordHash(encoded string) (salt, digest []byte, err error) {
	parts := strings.Split(encoded, "$")
	version := fmt.Sprintf("v=%d", argon2.Version)
	params := fmt.Sprintf("m=%d,t=%d,p=%d", argon2MemoryKiB, argon2Time, argon2Threads)
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" ||
		parts[2] != version || parts[3] != params {
		return nil, nil, errInvalidPasswordHash
	}

	// Base64 解码器会忽略换行符，注册时生成的字符串里不应出现它们。
	if strings.ContainsAny(encoded, "\r\n") {
		return nil, nil, errInvalidPasswordHash
	}
	encoding := base64.RawStdEncoding.Strict()
	salt, err = encoding.DecodeString(parts[4])
	if err != nil || len(salt) != argon2SaltLen {
		return nil, nil, errInvalidPasswordHash
	}
	digest, err = encoding.DecodeString(parts[5])
	if err != nil || len(digest) != int(argon2KeyLen) {
		return nil, nil, errInvalidPasswordHash
	}
	return salt, digest, nil
}

// verifyPassword 使用注册时的盐复算摘要。密码不匹配时返回 false, nil。
func verifyPassword(password, encoded string) (bool, error) {
	salt, hash, err := decodePasswordHash(encoded)
	if err != nil {
		return false, err
	}

	newHash := argon2.IDKey([]byte(password), salt, argon2Time, argon2MemoryKiB, argon2Threads, argon2KeyLen)
	return subtle.ConstantTimeCompare(newHash, hash) == 1, nil
}
