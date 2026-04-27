package hash

import "golang.org/x/crypto/bcrypt"

// Cost untuk bcrypt. 12 = aman untuk produksi (~250ms).
const cost = 12

// Hash menghasilkan bcrypt hash dari plaintext password.
func Hash(plain string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(plain), cost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Compare mengembalikan nil bila plaintext cocok dengan hash; error bila tidak.
func Compare(hashed, plain string) error {
	return bcrypt.CompareHashAndPassword([]byte(hashed), []byte(plain))
}
