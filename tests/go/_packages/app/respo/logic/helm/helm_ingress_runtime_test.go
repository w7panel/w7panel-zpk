package helm

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	networkingv1 "k8s.io/api/networking/v1"
	"sigs.k8s.io/yaml"
)

func TestIngressRuntimeBackends(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	helpers, err := os.ReadFile("helm_templates/_helpers.tpl")
	if err != nil {
		t.Fatal(err)
	}
	ingress, err := os.ReadFile("helm_templates/ingress.yaml.tpl")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ingress), "tradition") || strings.Contains(string(ingress), "gateway") {
		t.Fatal("generic Ingress template must not depend on traditional gateway settings")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "templates"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := ensureAppGroupHelper(filepath.Join(dir, "templates")); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"Chart.yaml":             "apiVersion: v2\nname: app\nversion: 0.1.0\n",
		"templates/_helpers.tpl": strings.ReplaceAll(string(helpers), `lookup $apiVersion "Ingress" $root.Release.Namespace .name`, `(required "unexpected Ingress lookup" $root.Values.fixtureIngress)`),
		"templates/ingress.yaml": strings.NewReplacer("__INGRESS_NAME__", "main", "__PARENT_INGRESS_LABEL__", "").Replace(string(ingress)),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	enabled := `{"test-app":{"name":"proxy","port":{"number":8080}},"proxy":{"name":"proxy","port":{"number":8080}}}`
	disabled := `{"test-app":{"name":"test-app","port":{"number":9000}},"proxy":{"name":"test-app","port":{"number":9000}}}`
	for _, tc := range []struct {
		name, raw, valuesRaw, route, want       string
		port                                    int
		named, kubeVersion                      string
		tradition, invalid                      bool
		noPreserve, missingPreserve, failLookup bool
	}{
		{name: "ordinary application defaults", want: "test-app", port: 9000, missingPreserve: true, failLookup: true},
		{name: "unset preservation ignores saved forwarding", raw: enabled, want: "test-app", port: 9000, missingPreserve: true},
		{name: "disabled preservation ignores saved forwarding", raw: enabled, want: "test-app", port: 9000, noPreserve: true},
		{name: "disabled preservation skips lookup", want: "test-app", port: 9000, noPreserve: true, failLookup: true},
		{name: "disabled preservation ignores malformed marker", raw: `{`, want: "test-app", port: 9000, noPreserve: true},
		{name: "ordinary application switches backend", raw: enabled, want: "proxy", port: 8080},
		{name: "traditional gateway flag alone does not control routing", tradition: true, want: "test-app", port: 9000},
		{name: "publisher uses proxy without override", route: "proxy", want: "proxy", port: 9000},
		{name: "explicitly switch back from publisher proxy", raw: disabled, route: "proxy", want: "test-app", port: 9000},
		{name: "unrelated service follows publisher", raw: enabled, route: "other-service", want: "other-service", port: 9000},
		{name: "published annotation alone does not preserve forwarding", valuesRaw: enabled, want: "test-app", port: 9000},
		{name: "live override wins over annotation default", raw: disabled, valuesRaw: enabled, route: "proxy", want: "test-app", port: 9000},
		{name: "empty object clears override", raw: `{}`, valuesRaw: enabled, want: "test-app", port: 9000},
		{name: "named port", raw: `{"test-app":{"name":"proxy","port":{"name":"http"}}}`, want: "proxy", named: "http"},
		{name: "legacy ingress api", raw: enabled, want: "proxy", port: 8080, kubeVersion: "1.18.0"},
		{name: "legacy named port", raw: `{"test-app":{"name":"proxy","port":{"name":"http"}}}`, want: "proxy", named: "http", kubeVersion: "1.13.0"},
		{name: "bad json", raw: `{`, invalid: true},
		{name: "array", raw: `[]`, invalid: true},
		{name: "null", raw: `null`, invalid: true},
		{name: "invalid target", raw: `{"test-app":null}`, invalid: true},
		{name: "empty target name", raw: `{"test-app":{"name":"","port":{"number":80}}}`, invalid: true},
		{name: "missing target name", raw: `{"test-app":{"port":{"number":80}}}`, invalid: true},
		{name: "invalid port structure", raw: `{"test-app":{"name":"proxy","port":80}}`, invalid: true},
		{name: "missing port", raw: `{"test-app":{"name":"proxy"}}`, invalid: true},
		{name: "empty port", raw: `{"test-app":{"name":"proxy","port":{}}}`, invalid: true},
		{name: "unknown port field", raw: `{"test-app":{"name":"proxy","port":{"value":80}}}`, invalid: true},
		{name: "ambiguous port", raw: `{"test-app":{"name":"proxy","port":{"number":80,"name":"http"}}}`, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			route := tc.route
			if route == "" {
				route = "self"
			}
			liveAnnotations := map[string]interface{}{}
			if tc.raw != "" {
				liveAnnotations["addon.w7panel.com/ingress-backends"] = tc.raw
			}
			annotations := map[string]interface{}{"publisher-annotation": "new"}
			if tc.valuesRaw != "" {
				annotations["addon.w7panel.com/ingress-backends"] = tc.valuesRaw
			}
			values := map[string]interface{}{
				"global": map[string]interface{}{"name": "app"}, "DOMAIN_URL": "new.example.test",
				"preserveRuntimeConfig": !tc.noPreserve,
				"fixtureIngress":        map[string]interface{}{"metadata": map[string]interface{}{"annotations": liveAnnotations}},
				"ingress": map[string]interface{}{"main": map[string]interface{}{"enabled": true, "annotations": annotations, "hosts": []map[string]interface{}{{"paths": []map[string]interface{}{
					{"path": "/new", "pathType": "Prefix", "backend": map[string]interface{}{"service": map[string]interface{}{"name": route, "port": map[string]interface{}{"number": 9000}}}},
					{"path": "/other", "pathType": "Prefix", "backend": map[string]interface{}{"service": map[string]interface{}{"name": "unrelated", "port": map[string]interface{}{"number": 7000}}}},
				}}}}},
			}
			if tc.missingPreserve {
				delete(values, "preserveRuntimeConfig")
			}
			if tc.failLookup {
				delete(values, "fixtureIngress")
			}
			if tc.tradition {
				values["tradition"] = map[string]interface{}{"gatewayEnabled": true}
			}
			data, err := yaml.Marshal(values)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, "values.yaml"), data, 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"template", "test", dir}
			if tc.kubeVersion != "" {
				args = append(args, "--kube-version", tc.kubeVersion)
			}
			out, err := exec.Command("helm", args...).CombinedOutput()
			if tc.invalid {
				if err == nil {
					t.Fatalf("expected invalid override to fail: %s", out)
				}
				return
			}
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			var resource networkingv1.Ingress
			if err = yaml.Unmarshal(out, &resource); err != nil {
				t.Fatal(err)
			}
			if len(resource.Spec.Rules) != 1 || resource.Spec.Rules[0].Host != "new.example.test" || len(resource.Spec.Rules[0].HTTP.Paths) != 2 {
				t.Fatalf("new route configuration lost: %s", out)
			}
			paths := resource.Spec.Rules[0].HTTP.Paths
			if paths[0].Path != "/new" || resource.Annotations["publisher-annotation"] != "new" {
				t.Fatalf("chart changes lost: %s", out)
			}
			if tc.kubeVersion != "" {
				if !strings.Contains(string(out), `serviceName: "`+tc.want+`"`) {
					t.Fatalf("wrong legacy backend: %s", out)
				}
				if tc.named != "" && !strings.Contains(string(out), `servicePort: "http"`) {
					t.Fatalf("wrong legacy named port: %s", out)
				}
			} else {
				backend := paths[0].Backend.Service
				if backend == nil || backend.Name != tc.want || int(backend.Port.Number) != tc.port || backend.Port.Name != tc.named {
					t.Fatalf("wrong backend: %s", out)
				}
				if paths[1].Backend.Service.Name != "unrelated" || paths[1].Backend.Service.Port.Number != 7000 {
					t.Fatalf("unrelated backend changed: %s", out)
				}
			}
			wantRaw := tc.raw
			if wantRaw == "" {
				wantRaw = tc.valuesRaw
			}
			if wantRaw != "" && wantRaw != "{}" && !tc.noPreserve && !tc.missingPreserve && tc.raw != "" {
				var saved, want map[string]interface{}
				if err = json.Unmarshal([]byte(resource.Annotations["addon.w7panel.com/ingress-backends"]), &saved); err != nil {
					t.Fatalf("override annotation lost: %v\n%s", err, out)
				}
				if err = json.Unmarshal([]byte(wantRaw), &want); err != nil {
					t.Fatal(err)
				}
				savedJSON, _ := json.Marshal(saved)
				wantJSON, _ := json.Marshal(want)
				if string(savedJSON) != string(wantJSON) {
					t.Fatalf("override changed: %s", out)
				}
			}
		})
	}
}
