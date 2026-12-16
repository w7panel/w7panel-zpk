package function

import (
	"encoding/base64"
	"testing"
)

func TestAesRoundTrip(t *testing.T) {
	key := GetMd5("test-secret")
	encrypted, err := AesEncrypt("ticket-content", key)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	decrypted, err := AesDecrypt(encrypted, key)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if decrypted != "ticket-content" {
		t.Fatalf("unexpected plaintext: %q", decrypted)
	}
}

func TestAesDecryptRejectsInvalidPadding(t *testing.T) {
	key := GetMd5("test-secret")
	invalidCiphertext := base64.StdEncoding.EncodeToString(make([]byte, 16))
	if _, err := AesDecrypt(invalidCiphertext, key); err == nil {
		t.Fatal("invalid padded ciphertext should be rejected")
	}
}
