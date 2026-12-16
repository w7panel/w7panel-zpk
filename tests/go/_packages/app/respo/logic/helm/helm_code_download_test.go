package helm

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

func TestCodePackageDownloadRetry(t *testing.T) {
	if _, err := exec.LookPath("unzip"); err != nil {
		t.Skip("unzip is not installed")
	}
	for _, tool := range []string{"curl", "wget"} {
		for _, failAll := range []bool{false, true} {
			name := "recover"
			if failAll {
				name = "exhausted"
			}
			t.Run(tool+"/"+name, func(t *testing.T) {
				dir := t.TempDir()
				write := func(name, content string, mode os.FileMode) {
					t.Helper()
					if err := os.WriteFile(filepath.Join(dir, name), []byte(content), mode); err != nil {
						t.Fatal(err)
					}
				}
				file, err := os.Create(filepath.Join(dir, "valid.zip"))
				if err != nil {
					t.Fatal(err)
				}
				archive := zip.NewWriter(file)
				entry, err := archive.Create("code.txt")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := entry.Write([]byte("complete")); err != nil {
					t.Fatal(err)
				}
				if err := archive.Close(); err != nil {
					t.Fatal(err)
				}
				if err := file.Close(); err != nil {
					t.Fatal(err)
				}
				write("wget", `#!/bin/sh
set -eu
n=0
if [ -f "$TEST_DIR/count" ]; then n=$(cat "$TEST_DIR/count"); fi
n=$((n + 1))
echo "$n" > "$TEST_DIR/count"
test "$1" = -q && test "$2" = -T && test "$3" = 600 && test "$4" = -O
if [ "$FAIL_ALL" = true ] || [ "$n" = 1 ]; then
  echo partial > "$5"
  echo "wget: connection closed prematurely: $6" >&2
  exit 1
fi
if [ "$n" = 2 ]; then
  echo invalid-zip > "$5"
else
  cp "$TEST_DIR/valid.zip" "$5"
fi
`, 0700)
				write("curl", `#!/bin/sh
set -eu
test "$1" = -fLsS && test "$2" = --connect-timeout && test "$3" = 30
test "$4" = --speed-limit && test "$5" = 1 && test "$6" = --speed-time && test "$7" = 600 && test "$8" = -o
shift 8
echo curl > "$TEST_DIR/tool"
exec wget -q -T 600 -O "$1" "$2"
`, 0700)
				write("sleep", "#!/bin/sh\necho \"$1\" >> \"$TEST_DIR/delays\"\n", 0700)
				write("date", `#!/bin/sh
set -eu
test "$1" = '+%s'
n=100
if [ -f "$TEST_DIR/time" ]; then n=$(cat "$TEST_DIR/time"); fi
echo "$n"
echo "$((n + 7))" > "$TEST_DIR/time"
`, 0700)
				script := `set -eu
tmp_dir="$TEST_DIR/work"
tmp_zip="$tmp_dir/code.zip"
package_dir="$tmp_dir/package"
code_package_url="https://example.invalid/secret-token"
mkdir -p "$package_dir"
` + codePackageDownloadShell + `
echo installed > "$TEST_DIR/installed"
`
				// Exercise the values writer too: it strips literal percent signs.
				valuesPath := filepath.Join(dir, "values.yaml")
				if err := writeYAMLFile(valuesPath, map[string]string{"shell": script}); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(valuesPath)
				if err != nil {
					t.Fatal(err)
				}
				var values map[string]string
				if err := yaml.Unmarshal(data, &values); err != nil {
					t.Fatal(err)
				}
				script = values["shell"]
				if tool == "wget" {
					// Simulate the older image with no curl installed.
					script = "command() { return 1; }\n" + script
				}
				cmd := exec.Command("sh", "-c", script)
				cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_DIR="+dir, "FAIL_ALL="+strconv.FormatBool(failAll))
				output, runErr := cmd.CombinedOutput()
				if strings.Contains(string(output), "secret-token") {
					t.Fatal("signed URL leaked in logs")
				}
				for _, want := range []string{"wget: connection closed prematurely: [download URL hidden]", "download failed (exit 1)", "failed after 7 seconds", "Code package download tool: " + tool} {
					if !strings.Contains(string(output), want) {
						t.Fatalf("missing diagnostic %q: %s", want, output)
					}
				}
				count, _ := os.ReadFile(filepath.Join(dir, "count"))
				delays, _ := os.ReadFile(filepath.Join(dir, "delays"))
				if failAll {
					if runErr == nil || string(count) != "4\n" || string(delays) != "5\n10\n15\n" {
						t.Fatalf("expected bounded failure, count=%s delays=%s err=%v output=%s", count, delays, runErr, output)
					}
					if _, err := os.Stat(filepath.Join(dir, "installed")); !os.IsNotExist(err) {
						t.Fatal("installation continued after download failure")
					}
				} else {
					content, err := os.ReadFile(filepath.Join(dir, "work/package/code.txt"))
					if runErr != nil || err != nil || string(content) != "complete" || string(count) != "3\n" || string(delays) != "5\n10\n" {
						t.Fatalf("retry did not recover: err=%v content=%s count=%s delays=%s output=%s", runErr, content, count, delays, output)
					}
				}
				if _, err := os.Stat(filepath.Join(dir, "work/code.zip.part")); !os.IsNotExist(err) {
					t.Fatal("partial download was not cleaned up")
				}
			})
		}
	}
}
