package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func TestPlatformRuntimeChart(t *testing.T) {
	for kind, key := range map[string]string{logic.TraditionApp: "tradition", logic.SystemImageApp: "systemImage", logic.CloudDesktopApp: "cloudDesktop"} {
		t.Run(kind, func(t *testing.T) {
			var m logic.Manifest
			raw := `application:
  type: ` + kind + `
  identifie: demo-runtime
  annotation:
    w7.cc/image_version: stale
    w7panel.com/nginx_vhost_template: stale
    w7panel.com/nginx-gateway: 'true'
    sysrunc.io/rootfs-rw-layer: stale
    app.w7panel.com/custom: keep
platform:
  baseInfo: {name: Demo, identifie: demo-runtime}
  workload: {type: Deployment}
  container-v2:
    - {name: main, image: 'registry.example.org/demo:{version}'}
  startParams:
    - {name: IMAGE_VERSION, values_text: '02'}
  ` + key + `:
    imageVersions: ['01', '02']
    rootfs:
      - name: main
        volumeName: 'data-${RELEASE_NAME}'
        path: 'root/${RELEASE_NAME}/${IMAGE_VERSION}'
`
			if kind == logic.TraditionApp {
				raw += "    imageLanguage: php\n    nginxGateway: false\n"
			}
			if err := yaml.Unmarshal([]byte(raw), &m); err != nil {
				t.Fatal(err)
			}
			loaded, err := formulalogic.ParseFormulaManifest(raw, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(loaded.Application.Annotation) != 1 || loaded.Application.Annotation["app.w7panel.com/custom"] != "keep" {
				t.Fatal(loaded.Application.Annotation)
			}
			dir := t.TempDir()
			if err := PackManifestToHelm(*loaded, nil, dir, false, ""); err != nil {
				t.Fatal(err)
			}
			chart := filepath.Join(dir, m.Application.Identifie)
			values, err := os.ReadFile(filepath.Join(chart, "values.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(values), "stale") || (kind == logic.TraditionApp && !strings.Contains(string(values), "language: php")) {
				t.Fatalf("unexpected config: %s", values)
			}
			var config struct {
				Workload struct {
					RootFS []logic.SysboxRootFS `json:"rootfs"`
				} `json:"workload"`
				Annotations map[string]any `json:"annotations"`
			}
			if err := yaml.Unmarshal(values, &config); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(values), "sysrunc.io/rootfs-rw-layer") || len(config.Annotations) != 1 || config.Annotations["app.w7panel.com/custom"] != "keep" {
				t.Fatalf("unexpected chart annotations: %s", values)
			}
			want := logic.SysboxRootFS{Name: "main", VolumeName: "data-{{ .Release.Name }}", Path: "root/{{ .Release.Name }}/{{ .Values.IMAGE_VERSION }}"}
			if len(config.Workload.RootFS) != 1 || config.Workload.RootFS[0] != want {
				t.Fatalf("unexpected workload.rootfs: %#v", config.Workload.RootFS)
			}
			if kind == logic.TraditionApp && (strings.Contains(string(values), traditionNginxVhostJobTitle) || strings.Contains(string(values), traditionNginxVhostUninstallJobTitle)) {
				t.Fatal("obsolete NGINX annotations created jobs for a disabled gateway")
			}
			if m.Application.Annotation["sysrunc.io/rootfs-rw-layer"] != "stale" {
				t.Fatal("source annotation changed")
			}
			if _, err := exec.LookPath("helm"); err != nil {
				t.Skip("helm unavailable")
			}
			out, err := exec.Command("helm", "template", "runtime", chart).CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			for _, part := range []string{
				"registry.example.org/demo:02", "sysrunc.io/rootfs-rw-layer", "root/runtime/02", "app.w7panel.com/custom: keep",
				`sysrunc.io/rootfs-disk-volume: "data-runtime"`, `"volumeName":"data-runtime"`,
			} {
				if !strings.Contains(string(out), part) {
					t.Fatalf("missing %q in %s", part, out)
				}
			}
		})
	}
}

func TestPlatformRuntimeLegacyAndNewChartsMatch(t *testing.T) {
	const common = `application:
  type: tradition
  identifie: demo-php
  annotation:
    app.w7panel.com/custom: keep
`
	const legacy = `    w7.cc/image_language: php
    w7panel.com/image_version: '8.2,8.3'
    w7.cc/image_template: 'php:{version}'
    w7panel.com/nginx-gateway: 'true'
    w7.cc/nginx_vhost_template: 'server { root {ROOT_DIR}; }'
    sysrunc.io/rootfs-rw-layer: '[{"name":"main","volumeName":"site-storage","path":"www/${RELEASE_NAME}/server/system/${IMAGE_VERSION}"}]'
`
	const platform = `platform:
  workload: {type: Deployment}
  startParams:
    - {name: IMAGE_VERSION, values_text: '8.3'}
  volumes:
    - name: site-storage
      persistentVolumeClaim: {claimName: demo}
  container-v2:
    - name: main
`
	const current = `      image: 'php:{version}'
  tradition:
    imageLanguage: php
    imageVersions: ['8.2', '8.3']
    nginxGateway: true
    nginxVhostTemplate: 'server { root {ROOT_DIR}; }'
    rootfs:
      - name: main
        volumeName: site-storage
        path: 'www/${RELEASE_NAME}/server/system/${IMAGE_VERSION}'
`
	build := func(raw string) string {
		t.Helper()
		m, err := formulalogic.ParseFormulaManifest(raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Application.Annotation) != 1 || m.Application.Annotation["app.w7panel.com/custom"] != "keep" {
			t.Fatalf("unexpected shared metadata: %v", m.Application.Annotation)
		}
		dir := t.TempDir()
		if err := PackManifestToHelm(*m, nil, dir, false, ""); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(dir, m.Application.Identifie)
	}
	oldChart := build(common + legacy + platform)
	newChart := build(common + platform + current)
	// The packer generates a new 12-letter name for each shell Job on every build.
	jobName := regexp.MustCompile(`^[a-z]{12}$`)
	readValues := func(chart string) map[string]any {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(chart, "values.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		var values map[string]any
		if err := yaml.Unmarshal(data, &values); err != nil {
			t.Fatal(err)
		}
		jobs, ok := values["jobs"].([]any)
		if !ok || len(jobs) != 2 {
			t.Fatalf("expected both NGINX jobs, got %v", jobs)
		}
		for _, raw := range jobs {
			job := raw.(map[string]any)
			name, _ := job["name"].(string)
			if !jobName.MatchString(name) {
				t.Fatalf("invalid generated Job name: %q", name)
			}
			delete(job, "name")
		}
		return values
	}
	if !reflect.DeepEqual(readValues(oldChart), readValues(newChart)) {
		t.Fatal("migrated and current manifests generated different Helm values")
	}
	for _, file := range []string{"templates/workload.yaml", "templates/shell-job.yaml"} {
		want, err := os.ReadFile(filepath.Join(newChart, file))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(oldChart, file))
		if err != nil || string(got) != string(want) {
			t.Fatalf("%s differs after migration: %v\n%s\n%s", file, err, got, want)
		}
	}
}
