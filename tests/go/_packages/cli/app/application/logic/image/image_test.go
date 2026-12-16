package image

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	clicommon "github.com/w7panel/w7panel-zpk/cli/app/application/logic/common"
)

func TestImagePushReference(t *testing.T) {
	for _, test := range []struct{ source, want string }{
		{"demo:local", "registry.test/developer/demo:local"},
		{"other.test/team/demo:1.2.3", "registry.test/developer/demo:1.2.3"},
		{"demo", "registry.test/developer/demo:latest"},
	} {
		got, err := imagePushReference(test.source, "registry.test", "developer")
		if err != nil || got != test.want {
			t.Fatalf("reference = %s, %v; want %s", got, err, test.want)
		}
	}
}
func TestPushImageUsesIsolatedDockerConfigAndPasswordStdin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	directory := t.TempDir()
	executable := filepath.Join(directory, "docker")
	script := `#!/bin/sh
printf '%s\n' "$@" >> "$ZPK_DOCKER_TEST_LOG"
if [ "$3" = "login" ]; then
  IFS= read -r task_password
  [ "$task_password" = "fixture-password" ] || exit 41
fi
if [ "$3" = "$ZPK_DOCKER_TEST_FAIL" ]; then exit 42; fi
`
	if err := os.WriteFile(executable, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	log := filepath.Join(directory, "calls")
	t.Setenv("ZPK_DOCKER_TEST_LOG", log)
	t.Setenv("ZPK_DOCKER_TEST_FAIL", "")
	session := imageSession(t, "registry.test")
	if err := PushImage(context.Background(), "demo:local", session, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "fixture-password") || !strings.Contains(string(data), "--password-stdin") || !strings.Contains(string(data), "\ntag\n") || !strings.Contains(string(data), "\npush\n") {
		t.Fatalf("unexpected Docker invocation: %s", data)
	}
	if strings.Count(string(data), "registry.test/fixture/demo:local") != 2 {
		t.Fatalf("Docker did not tag and push the default target: %s", data)
	}
	lines := strings.Split(string(data), "\n")
	if _, err := os.Stat(lines[1]); !os.IsNotExist(err) {
		t.Fatal("temporary Docker credentials were not cleaned up")
	}
	t.Setenv("ZPK_DOCKER_TEST_FAIL", "push")
	if err := PushImage(context.Background(), "demo:local", session, io.Discard, io.Discard); err == nil {
		t.Fatal("Docker push failure was reported as success")
	}
	if err := PushImage(context.Background(), "demo:local", clicommon.Session{}, io.Discard, io.Discard); err == nil {
		t.Fatal("image push without login was accepted")
	}
}

func imageSession(t *testing.T, host string) clicommon.Session {
	t.Helper()
	password, err := clicommon.EncryptPassword("fixture-password")
	if err != nil {
		t.Fatal(err)
	}
	return clicommon.Session{Host: host, Username: "fixture", Password: password}
}
