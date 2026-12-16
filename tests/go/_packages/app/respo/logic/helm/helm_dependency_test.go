package helm

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	zpkservice "github.com/w7panel/w7panel-zpk/common/service/w7/zpk"
)

func TestRemoteFormulaInfoURL(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		chart   string
		want    string
		wantErr bool
	}{
		{
			name:  "service root",
			from:  "https://zpk.w7.cc",
			chart: "demo-chart",
			want:  "https://zpk.w7.cc/zpk/respo/info/demo-chart",
		},
		{
			name:  "service root with zpk prefix",
			from:  "https://zpk.w7.cc/zpk",
			chart: "demo-chart",
			want:  "https://zpk.w7.cc/zpk/respo/info/demo-chart",
		},
		{
			name:  "info endpoint",
			from:  "https://zpk.w7.cc/zpk/respo/info/demo-chart",
			chart: "demo-chart",
			want:  "https://zpk.w7.cc/zpk/respo/info/demo-chart",
		},
		{
			name:    "missing host",
			from:    "/zpk",
			chart:   "demo-chart",
			wantErr: true,
		},
		{
			name:    "invalid chart path",
			from:    "https://zpk.w7.cc",
			chart:   "../demo-chart",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := zpkservice.RemoteFormulaInfoURL(tt.from, tt.chart)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("RemoteFormulaInfoURL() error = nil, want error; got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("RemoteFormulaInfoURL() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("RemoteFormulaInfoURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWithCompleteManifestPreservesExistingQuery(t *testing.T) {
	got, err := zpkservice.WithCompleteManifest("https://zpk.example/zpk/respo/info/demo?order_sn=order-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://zpk.example/zpk/respo/info/demo?full_manifest=1&order_sn=order-1" {
		t.Fatalf("complete info URL = %q", got)
	}
}

func TestFormulaInfoRespAcceptsChildManifests(t *testing.T) {
	var got zpkservice.FormulaInfoResp
	err := json.Unmarshal([]byte(`{"manifest":"application:\n  identifie: parent\n","child_manifests":{"child":"application:\n  identifie: child\n"}}`), &got)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ChildManifests) != 1 || got.ChildManifests["child"] == "" {
		t.Fatalf("child_manifests = %#v", got.ChildManifests)
	}
}

func TestSidecarResourcesSeparateDocuments(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}

	chartDir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(chartDir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("Chart.yaml", `apiVersion: v2
name: host
version: 0.1.0
dependencies:
  - name: sidecar-a
    version: 0.1.0
    repository: file://charts/sidecar-a
  - name: sidecar-b
    version: 0.1.0
    repository: file://charts/sidecar-b
`)
	write("values.yaml", `w7panelSidecars:
  - chart: sidecar-a
  - chart: sidecar-b
`)
	helpers, err := loadHelmTemplate("_w7panel-sidecars.tpl")
	if err != nil {
		t.Fatal(err)
	}
	write("templates/_w7panel-sidecars.tpl", helpers)
	write("templates/resources.yaml", `{{ include "w7panel.sidecars.resources" . }}`)

	for _, sidecar := range []string{"sidecar-a", "sidecar-b"} {
		chartYAML := `apiVersion: v2
name: ` + sidecar + `
type: library
version: 0.1.0
annotations:
  w7panel.com/sidecar-resources-template: ` + sidecar + `.resources
`
		write(filepath.Join("charts", sidecar, "Chart.yaml"), chartYAML)
		write(filepath.Join("charts", sidecar, "values.yaml"), "{}\n")
		resourcesTemplate := `{{- define "` + sidecar + `.resources" -}}
apiVersion: v1
kind: ConfigMap
metadata:
  name: ` + sidecar + `-config
{{- end -}}
`
		write(filepath.Join("charts", sidecar, "templates", "_resources.tpl"), resourcesTemplate)
	}

	rendered, err := exec.Command("helm", "template", "host", chartDir).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	content := string(rendered)
	if strings.Count(content, "# Source: host/templates/resources.yaml") != 2 ||
		strings.Count(content, "apiVersion: v1") != 2 ||
		!strings.Contains(content, "name: sidecar-a-config") ||
		!strings.Contains(content, "name: sidecar-b-config") {
		t.Fatalf("sidecar resources are not separated into YAML documents:\n%s", content)
	}
}
