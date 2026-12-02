package command

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestAppUpdateManifestIsLocalAndAcceptsPatch(t *testing.T) {
	root := t.TempDir()
	filename := filepath.Join(root, "manifest.yaml")
	if err := os.WriteFile(filename, []byte("application:\n  identifie: demo\n  type: docker\ncustom:\n  keep: true\n"), 0644); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	cmd := &cobra.Command{Use: "app"}
	App{}.Configure(cmd)
	cmd.SetOut(&output)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"update", "manifest", "--path", root, "--patch", `{"application":{"name":"updated"}}`})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filename)
	if err != nil || !strings.Contains(string(content), "name: updated") || !strings.Contains(string(content), "keep: true") || !strings.Contains(output.String(), "manifest.yaml") {
		t.Fatalf("local update: %s, %s, %v", content, output.String(), err)
	}
}

func TestAppUpdateRejectsInvalidFlagsBeforeReadingProject(t *testing.T) {
	for _, test := range []struct {
		args    []string
		message string
	}{
		{[]string{"update", "manifest"}, "required"},
		{[]string{"update", "manifest", "--file", "manifest.yaml", "--patch", "{}"}, "group"},
		{[]string{"update", "manifest", "--patch", "{}", "--patch-file", "patch.yaml"}, "group"},
		{[]string{"update", "frontend", "--patch", "{}"}, "仅适用于 manifest"},
		{[]string{"update", "manifest", "--patch", "{}", "--type", "strategic"}, "--type"},
		{[]string{"update", "frontend", "--file", "frontend.zip"}, "--target"},
		{[]string{"update", "frontend", "--dir", "dist", "--file", "index.html"}, "group"},
		{[]string{"update", "frontend", "--dir", "dist", "--target", "index.html"}, "--dir 与 --target"},
		{[]string{"update", "manifest", "--dir", "dist"}, "manifest 不支持"},
		{[]string{"update", "frontend", "--dir", "dist", "--create"}, "--create"},
		{[]string{"update", "unknown", "--patch", "{}"}, "invalid argument"},
		{[]string{"update", "manifest", "--patch", ""}, "不能为空"},
		{[]string{"update", "manifest", "--patch", "{}", "--app", "../outside"}, "应用标识无效"},
		{[]string{"update", "frontend", "--file", "index.html", "--target", "../../outside"}, "相对路径无效"},
		{[]string{"update", "manifest", "--file", "manifest.yaml", "--type", "json"}, "--type"},
	} {
		cmd := &cobra.Command{Use: "app"}
		App{}.Configure(cmd)
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(test.args)
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), test.message) {
			t.Fatalf("args=%v: error=%v, want %q", test.args, err, test.message)
		}
	}
}

func TestAppPushRejectsInvalidVersionBeforeReadingProject(t *testing.T) {
	for _, version := range []string{"release", "2026.11", "1.2.3-rc1", "1.2.9999999999999999999999999"} {
		cmd := &cobra.Command{Use: "app"}
		App{}.Configure(cmd)
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		cmd.SetArgs([]string{"push", "demo:" + version})
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "版本格式") {
			t.Fatalf("version=%s: error=%v", version, err)
		}
	}
}

func TestAppPushRejectsRemoteReferences(t *testing.T) {
	for _, reference := range []string{"registry.example.com/team/demo:1.2.3", "https://registry.example.com/team/demo:1.2.3", "team/demo:1.2.3"} {
		t.Run(reference, func(t *testing.T) {
			cmd := &cobra.Command{Use: "app"}
			App{}.Configure(cmd)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs([]string{"push", reference, "--path", t.TempDir()})
			if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "默认仓库") {
				t.Fatalf("remote push reference was not rejected: %v", err)
			}
		})
	}
}

func TestRemovedPushOverridesAreRejected(t *testing.T) {
	for _, tt := range []struct {
		name      string
		configure func(*cobra.Command)
		args      []string
	}{
		{"app host", App{}.Configure, []string{"push", "demo", "--host", "remote.test"}},
		{"image host", Image{}.Configure, []string{"push", "demo:local", "--host", "remote.test"}},
		{"image name", Image{}.Configure, []string{"push", "demo:local", "--name", "remote.test/team/demo:1.2.3"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "test"}
			tt.configure(cmd)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(tt.args)
			if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "unknown flag") {
				t.Fatalf("removed override was not rejected: %v", err)
			}
		})
	}
}
