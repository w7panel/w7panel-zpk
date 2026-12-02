package common

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestSessionReadsCredentialsWithoutSelectedApplication(t *testing.T) {
	password, err := EncryptPassword("test-password")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]interface{}{
		"host": "registry.test", "username": "developer", "encrypted_password": password,
		"artifact": "old-app", "oci_repository": "zpk_oci/old_app",
		"attachments": []interface{}{map[string]interface{}{"path": "old.zip", "type": "backend"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var session Session
	if err = json.Unmarshal(data, &session); err != nil {
		t.Fatal(err)
	}
	credential, err := session.RegistryCredential("registry.test")
	if err != nil || credential.Username != "developer" || credential.Password != "test-password" {
		t.Fatalf("saved credentials were not preserved: %v", err)
	}
	data, err = json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]interface{}
	if err = json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"artifact", "oci_registry", "oci_repository", "oci_tag", "attachments"} {
		if _, exists := saved[key]; exists {
			t.Fatalf("session still saves obsolete field %s", key)
		}
	}
}

func TestSessionPasswordRoundTripAndAuthentication(t *testing.T) {
	for _, password := range []string{"", "secret", "中文🔐\npassword"} {
		t.Run(password, func(t *testing.T) {
			first, err := EncryptPassword(password)
			if err != nil {
				t.Fatal(err)
			}
			second, err := EncryptPassword(password)
			if err != nil {
				t.Fatal(err)
			}
			if first == second {
				t.Fatal("encryption reused a nonce")
			}
			plain, err := DecryptPassword(first)
			if err != nil || plain != password {
				t.Fatalf("round trip = %q, %v", plain, err)
			}
			raw, err := base64.StdEncoding.DecodeString(first)
			if err != nil {
				t.Fatal(err)
			}
			raw[len(raw)-1] ^= 1
			if _, err := DecryptPassword(base64.StdEncoding.EncodeToString(raw)); err == nil {
				t.Fatal("accepted tampered ciphertext")
			}
		})
	}
	for _, invalid := range []string{"", "not base64!", base64.StdEncoding.EncodeToString(make([]byte, 11)), base64.StdEncoding.EncodeToString(make([]byte, 12))} {
		if _, err := DecryptPassword(invalid); err == nil {
			t.Fatalf("accepted invalid ciphertext %q", invalid)
		}
	}
}
