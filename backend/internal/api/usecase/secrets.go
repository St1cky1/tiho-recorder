package usecase

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"math/big"
)

// tokenPrefix помогает сканерам секретов узнавать токены «Тихо», если они куда-то утекли.
const tokenPrefix = "tiho_"

// secrets генерирует одноразовые значения и хэширует их для хранения.
//
// Токены и poll_secret — 256 бит случайности, им хватает SHA-256. Код входа — всего 8 цифр,
// поэтому он хэшируется HMAC с перцем сервера: без перца утёкшую таблицу кодов не перебрать.
// Тем же перцем хэшируется IP для лимитов, чтобы не хранить сам адрес.
type secrets struct {
	pepper []byte
}

func randomString() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read не возвращает ошибок с Go 1.24
	return base64.RawURLEncoding.EncodeToString(b)
}

func sha(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func (s secrets) mac(purpose, value string) []byte {
	m := hmac.New(sha256.New, s.pepper)
	m.Write([]byte(purpose))
	m.Write([]byte{0})
	m.Write([]byte(value))
	return m.Sum(nil)
}

// newToken возвращает токен сеанса и его хэш для хранения.
func (secrets) newToken() (token string, hash []byte) {
	token = tokenPrefix + randomString()
	return token, sha(token)
}

func (secrets) tokenHash(token string) []byte { return sha(token) }

// newPollSecret возвращает секрет опроса заявки и его хэш.
func (secrets) newPollSecret() (secret string, hash []byte) {
	secret = randomString()
	return secret, sha(secret)
}

func (secrets) pollSecretHash(secret string) []byte { return sha(secret) }

var codeSpace = big.NewInt(100_000_000)

// newCode возвращает 8 равновероятных цифр.
func (secrets) newCode() string {
	n, err := rand.Int(rand.Reader, codeSpace)
	if err != nil {
		panic(fmt.Sprintf("crypto/rand: %v", err))
	}
	return fmt.Sprintf("%08d", n.Int64())
}

func (s secrets) codeHash(digits string) []byte { return s.mac("login-code", digits) }

func (s secrets) clientKey(ip string) []byte { return s.mac("client-ip", ip) }
