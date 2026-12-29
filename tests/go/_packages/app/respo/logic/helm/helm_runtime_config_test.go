package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTraditionRuntimeConfigSelection(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	helpers, err := os.ReadFile("helm_templates/_helpers.tpl")
	if err != nil {
		t.Fatal(err)
	}
	// Replace only cluster lookups with fixtures, retaining the real selection logic.
	source := strings.ReplaceAll(string(helpers), `lookup "apps/v1" (.Values.workload.kind | default "Deployment") .Release.Namespace (include "common.fullname" .)`, `.Values.fixtureWorkload`)
	source = strings.ReplaceAll(source, `lookup "v1" "Service" .Release.Namespace (include "common.fullname" .)`, `.Values.fixtureService`)
	serviceTemplate, err := os.ReadFile("helm_templates/service.yaml.tpl")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "templates"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := ensureAppGroupHelper(filepath.Join(dir, "templates")); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"Chart.yaml":             "apiVersion: v2\nname: runtime-test\nversion: 0.1.0\n",
		"templates/_helpers.tpl": source,
		"templates/service.yaml": string(serviceTemplate),
		"templates/result.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  name: result
data:
  result: {{ include "common.runtimeConfig" . | quote }}
`,
		"values.yaml": `preserveRuntimeConfig: true
service:
  type: ClusterIP
  ports: []
workload:
  kind: Deployment
fixtureWorkload:
  metadata:
    uid: workload-uid
    annotations:
      addon.w7panel.com/tradition-runtime-config: '{"containers":{"php":["command","args","ports"]},"servicePorts":true}'
  spec:
    template:
      spec:
        containers:
          - name: php
            command: [custom-command]
            ports: [{containerPort: 8080}]
            workingDir: /do-not-copy
          - name: helper
            command: [do-not-copy]
fixtureService:
  metadata:
    labels:
      app.kubernetes.io/managed-by: Helm
    annotations:
      meta.helm.sh/release-name: test
      meta.helm.sh/release-namespace: default
    ownerReferences:
      - apiVersion: apps/v1
        kind: Deployment
        name: test-runtime-test
        uid: workload-uid
      - apiVersion: v1
        kind: ConfigMap
        name: additional-owner
        uid: additional-owner-uid
  spec:
    type: NodePort
    ports: [{name: http, port: 80, targetPort: 8080, protocol: TCP, nodePort: 30080}]
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command("helm", "template", "test", dir).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	rendered := string(out)
	for _, want := range []string{"custom-command", "8080", `\"args\":\"\"`, "servicePorts", "kind: Service", "type: NodePort", "targetPort: 8080", `meta.helm.sh/release-name: "test"`} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("missing %q: %s", want, rendered)
		}
	}
	for _, forbidden := range []string{"do-not-copy", "30080", "ownerReferences", "serviceOwnerReferences", "additional-owner-uid"} {
		if strings.Contains(rendered, forbidden) {
			t.Fatalf("unexpected %q: %s", forbidden, rendered)
		}
	}
	out, err = exec.Command("helm", "template", "test", dir, "--set", "preserveRuntimeConfig=false").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(string(out), "kind: Service") {
		t.Fatalf("no default ports must not render Service: %s", out)
	}
	if strings.Contains(string(out), "custom-command") {
		t.Fatalf("disabled preservation: %s", out)
	}
	// Rendering does not enforce Helm ownership; Helm performs its own adoption checks.
	for _, metadata := range []string{
		`{"labels":{"app.kubernetes.io/managed-by":"Helm"},"annotations":{"meta.helm.sh/release-name":"other","meta.helm.sh/release-namespace":"default"}}`,
		`{"labels":{"app.kubernetes.io/managed-by":""}}`,
	} {
		out, err = exec.Command("helm", "template", "test", dir, "--set-json", "fixtureService.metadata="+metadata).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "targetPort: 8080") {
			t.Fatalf("expected preserved Service ports, got %v: %s", err, out)
		}
	}
	// A workload without a marker does not adopt the tool's Service.
	out, err = exec.Command("helm", "template", "test", dir, "--set-json", `fixtureWorkload.metadata.annotations={"addon.w7panel.com/tradition-runtime-config":""}`).CombinedOutput()
	if err != nil || strings.Contains(string(out), "kind: Service") {
		t.Fatalf("unmarked Service: %v: %s", err, out)
	}
	// A missing Service falls back to the empty chart defaults.
	out, err = exec.Command("helm", "template", "test", dir, "--set-json", "fixtureService=null").CombinedOutput()
	if err != nil || strings.Contains(string(out), "kind: Service") {
		t.Fatalf("missing Service: %v: %s", err, out)
	}

}
