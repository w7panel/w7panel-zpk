package repository

import (
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/w7panel/w7panel-zpk/common/function"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
)

func TestDeployK8sConfigEncryption(t *testing.T) {
	old := facade.Config
	config := viper.New()
	config.Set("setting.secret", "deploy-config-test-secret")
	facade.Config = config
	t.Cleanup(func() { facade.Config = old })

	const plain = "apiVersion: v1\nkind: Config\nclusters:\n- name: test\n  cluster:\n    server: https://cluster.example.test\ncontexts:\n- name: test\n  context:\n    cluster: test\n    user: test\ncurrent-context: test\nusers:\n- name: test\n  user:\n    token: test-credential\n"
	l := Deploy{}
	encrypted, err := l.EncryptK8sConfig(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encrypted, encryptedK8sConfigPrefix) || strings.Contains(encrypted, "test-credential") {
		t.Fatal("expected marked ciphertext without plaintext credential")
	}
	// Verify interoperability with the existing AES helper and key derivation.
	decoded, err := function.AesDecrypt(strings.TrimPrefix(encrypted, encryptedK8sConfigPrefix), function.GetMd5(config.GetString("setting.secret")))
	if err != nil || decoded != plain {
		t.Fatal("ciphertext does not use existing system AES key")
	}
	for _, input := range []string{plain, encrypted} {
		decoded, err := l.DecryptK8sConfig(input)
		if err != nil || decoded != plain {
			t.Fatal("plaintext or ciphertext read failed")
		}
		restConfig, err := l.MakeK8sConfig(input)
		if err != nil || restConfig.Host != "https://cluster.example.test" || restConfig.BearerToken != "test-credential" {
			t.Fatal("could not create REST config from plaintext or ciphertext")
		}
	}
	resaved, err := l.EncryptK8sConfig(encrypted)
	if err != nil {
		t.Fatal(err)
	}
	if decoded, err := l.DecryptK8sConfig(resaved); err != nil || decoded != plain {
		t.Fatal("resaving must not double encrypt")
	}
	if resaved == encrypted {
		t.Fatal("expected a fresh random IV")
	}
	if got, err := l.EncryptK8sConfig(""); err != nil || got != "" {
		t.Fatal("empty in-cluster configuration must remain empty")
	}
	if got, err := l.DecryptK8sConfig(""); err != nil || got != "" {
		t.Fatal("empty legacy configuration must remain empty")
	}
	for _, invalid := range []string{encryptedK8sConfigPrefix, encryptedK8sConfigPrefix + "invalid"} {
		if _, err := l.DecryptK8sConfig(invalid); err == nil {
			t.Fatal("invalid ciphertext accepted as plaintext")
		}
		if _, err := l.MakeK8sConfig(invalid); err == nil {
			t.Fatal("invalid ciphertext must not fall back to in-cluster config")
		}
		if _, err := l.EncryptK8sConfig(invalid); err == nil {
			t.Fatal("invalid ciphertext must not be saved")
		}
	}
}
