package user

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"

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
