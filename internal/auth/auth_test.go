package auth

import "testing"

func TestToken(t *testing.T) {
	token, err := GenerateToken(123)
	if err != nil || token == "" {
		t.Fatalf("Ошибка генерации токена: %v, получено %q", err, token)
	}

	uid, err := ValidateToken(token)
	if err != nil || uid != 123 {
		t.Errorf("Ошибка валидации: %v, получено %d", err, uid)
	}

	_, err = ValidateToken("bad-token")
	if err != ErrInvalidToken {
		t.Errorf("Ожидается ErrInvalidToken, получено: %v", err)
	}
}
