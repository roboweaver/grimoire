package phpass

import (
	"crypto/rand"
	"fmt"
)

// hashCostIndex selects the cost character 'B' (itoa64[13]): 2^13 = 8192
// iterations, what PasswordHash(8, true) produces in WordPress.
const hashCostIndex = 13

// Hash returns a portable phpass hash of password in the form
// PasswordHash(8, true)->HashPassword() produces: "$P$B" + 8 salt characters
// from 6 random bytes + the iterated-MD5 digest, 34 characters in all. It exists
// for the post password cookie (M26) only; user passwords are hashed with bcrypt.
func Hash(password string) (string, error) {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("phpass: salt: %w", err)
	}
	setting := "$P$" + string(itoa64[hashCostIndex]) + encode64(raw[:], 6)
	return crypt(password, setting), nil
}
