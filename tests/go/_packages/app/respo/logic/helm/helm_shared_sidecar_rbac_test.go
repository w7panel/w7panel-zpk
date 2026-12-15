package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSharedSidecarResourcesBindIndependentServiceAccount(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	helper, err := os.ReadFile("helm_templates/_w7panel-sidecars.tpl")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	files := map[string]string{
		"Chart.yaml":               "apiVersion: v2\nname: child\nversion: 0.1.0\n",
		"values.yaml":              "w7panelSidecars:\n  - chart: probe\nw7panelArtifact:\n  serviceAccountName: seller-account\n  sharedSidecarResources: true\n",
		"templates/_sidecars.tpl":  string(helper),
		"templates/resources.yaml": `{{ include "w7panel.sidecars.resources" . }}`,
		"charts/probe/Chart.yaml":  "apiVersion: v2\nname: probe\nversion: 0.1.0\nannotations:\n  w7panel.com/sidecar-resources-template: probe.resources\n",
		"charts/probe/templates/_resources.tpl": `{{ define "probe.resources" }}
apiVersion: v1
kind: Service
metadata:
  name: shared-service
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: shared-role
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: shared-role
  namespace: {{ .Release.Namespace }}
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: shared-role
subjects:
  - kind: ServiceAccount
    name: {{ get (.W7PanelArtifact | default dict) "serviceAccountName" | default "sidecar-default" }}
    namespace: {{ .Release.Namespace }}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: shared-cluster-role
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: shared-cluster-role
subjects:
  - kind: ServiceAccount
    name: {{ get (.W7PanelArtifact | default dict) "serviceAccountName" | default "sidecar-default" }}
    namespace: {{ .Release.Namespace }}
{{ end }}`,
	}
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	render := func(args ...string) string {
		t.Helper()
		cmd := append([]string{"template", "parent", root, "--namespace", "tenant"}, args...)
		out, err := exec.Command("helm", cmd...).CombinedOutput()
		if err != nil {
			t.Fatalf("helm: %v\n%s", err, out)
		}
		return string(out)
	}
	// Shared children must not duplicate root resources without an account.
	for _, account := range []string{"null", "", "   "} {
		out := ""
		if account != "null" {
			out = render("--set-string", "w7panelArtifact.serviceAccountName="+account)
		}
		if account == "null" {
			out = render("--set", "w7panelArtifact.serviceAccountName=null")
		}
		if strings.Contains(out, "kind:") {
			t.Fatalf("shared resources rendered without an account (%q):\n%s", account, out)
		}
	}
	shared := render()
	for _, want := range []string{"kind: RoleBinding", "kind: ClusterRoleBinding", "name: seller-account", "namespace: tenant", "name: shared-role-", "name: shared-cluster-role-"} {
		if !strings.Contains(shared, want) {
			t.Fatalf("missing %q:\n%s", want, shared)
		}
	}
	if strings.Contains(shared, "\nkind: Service\n") || strings.Contains(shared, "\nkind: Role\n") {
		t.Fatalf("shared objects duplicated:\n%s", shared)
	}
	parent := render("--set", "w7panelArtifact.sharedSidecarResources=false")
	if !strings.Contains(parent, "\nkind: Service\n") || !strings.Contains(parent, "\nkind: Role\n") {
		t.Fatalf("parent resources missing:\n%s", parent)
	}
	other := render("--set", "w7panelArtifact.serviceAccountName=another-account")
	if shared == other || strings.Contains(other, "name: seller-account") {
		t.Fatal("independent account binding not rendered")
	}
	// Exercise the actual entry point with multiple shared children, as used by
	// traditional applications and their tool charts.
	entry, err := os.ReadFile("helm_templates/sidecar-resources.yaml.tpl")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "templates/resources.yaml"), entry, 0600); err != nil {
		t.Fatal(err)
	}
	for _, child := range []struct{ name, account string }{
		{"tool", "seller-account"},
		{"nginx", "seller-account"},
		{"independent", "another-account"},
		{"independent-copy", "another-account"},
	} {
		for name, body := range files {
			switch name {
			case "Chart.yaml":
				body = "apiVersion: v2\nname: " + child.name + "\nversion: 0.1.0\n"
			case "values.yaml":
				body = strings.ReplaceAll(body, "seller-account", child.account)
			case "templates/resources.yaml":
				body = string(entry)
			}
			path := filepath.Join(root, "charts", child.name, name)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	combined := render("--set", "w7panelArtifact.sharedSidecarResources=false")
	for _, kind := range []string{"RoleBinding", "ClusterRoleBinding"} {
		if count := strings.Count(combined, "kind: "+kind+"\n"); count != 2 {
			t.Fatalf("expected one %s per account, got %d:\n%s", kind, count, combined)
		}
	}
	for _, account := range []string{"seller-account", "another-account"} {
		if count := strings.Count(combined, "name: "+account+"\n"); count != 2 {
			t.Fatalf("expected two binding subjects for %s, got %d:\n%s", account, count, combined)
		}
	}
	if strings.Count(combined, "kind: Service\n") != 1 || strings.Count(combined, "\nkind: Role\n") != 1 {
		t.Fatalf("shared resources must be emitted once:\n%s", combined)
	}

}
