package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Render production helpers to verify that plugin and target releases remain distinct.
func TestPluginTraditionReleaseName(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	for _, tc := range []struct {
		name, target, want string
	}{
		{name: "separate plugin release", target: "php-env-target", want: "php-env-target"},
		{name: "another target with the same domain", target: "php-env-other", want: "php-env-other"},
		{name: "missing target"},
		{name: "unsafe target", target: "../escape"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "templates"), 0700); err != nil {
				t.Fatal(err)
			}
			helpers, err := loadHelmTemplate("_helpers.tpl")
			if err != nil {
				t.Fatal(err)
			}
			plugin, err := loadHelmTemplate("plugin-helpers.tpl")
			if err != nil {
				t.Fatal(err)
			}
			helperName, releaseName := "plugin.traditionReleaseName", "plugin-own-release"
			values := "plugin:\n  traditionIdentifie: php-env\nDOMAIN_URL: same.example.com\nPHP_ENV_RELEASE_NAME: " + strconv.Quote(tc.target) + "\n"
			for name, content := range map[string]string{
				"Chart.yaml":             "apiVersion: v2\nname: php-env\nversion: 0.1.0\n",
				"values.yaml":            values,
				"templates/_helpers.tpl": helpers + "\n" + plugin,
				"templates/result.yaml":  "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: result\ndata:\n  releaseName: {{ include \"" + helperName + "\" . | quote }}\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			out, err := exec.Command("helm", "template", releaseName, dir).CombinedOutput()
			if tc.want == "" {
				message := "invalid traditional application release name"
				if tc.target == "" {
					message = "应用插件必须指定传统应用 Release 名称"
				}
				if err == nil || !strings.Contains(string(out), message) {
					t.Fatalf("invalid target must fail with %q: %v\n%s", message, err, out)
				}
				return
			}
			if err != nil || !strings.Contains(string(out), `releaseName: "`+tc.want+`"`) {
				t.Fatalf("want target release name %q: %v\n%s", tc.want, err, out)
			}
		})
	}
}

func TestTraditionUninstallCleansOnlyMountedDirectoriesWithoutDomain(t *testing.T) {
	dir := t.TempDir()
	site, state := filepath.Join(dir, "site"), filepath.Join(dir, "state")
	for _, mount := range []string{site, state} {
		if err := os.Mkdir(mount, 0700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"index.php", ".hidden"} {
			if err := os.WriteFile(filepath.Join(mount, name), []byte("data"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	sibling := filepath.Join(dir, "another-release")
	if err := os.WriteFile(sibling, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	// Replace only the fixed container mount points with isolated local mounts.
	script := strings.ReplaceAll(traditionCodeUninstallShell, `code_install_path="/www/wwwroot"`, "code_install_path="+strconv.Quote(site))
	script = strings.ReplaceAll(script, `plugin_state_dir="/www/server/tradition-plugin"`, "plugin_state_dir="+strconv.Quote(state))
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = append(os.Environ(), "DOMAIN_URL=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("uninstall without domain: %v\n%s", err, out)
	}
	for _, mount := range []string{site, state} {
		entries, err := os.ReadDir(mount)
		if err != nil || len(entries) != 0 {
			t.Fatalf("mount must remain and be empty: %s: %v, %v", mount, entries, err)
		}
	}
	if content, err := os.ReadFile(sibling); err != nil || string(content) != "keep" {
		t.Fatalf("another release's data changed: %q, %v", content, err)
	}
}
