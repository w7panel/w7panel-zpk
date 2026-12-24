package helm

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

func TestDomainGroupsRenderIndependentIngresses(t *testing.T) {
	manifest := contractManifest()
	if err := yaml.Unmarshal([]byte(`startParams:
  - {name: DOMAIN_URL, values_text: "%DOMAIN_URL%"}
  - {name: DOMAIN_URL_2, values_text: "%DOMAIN_SSL_URL%"}
ingress:
  - name: web
    domainParam: DOMAIN_URL
    routes:
      - path: /
        backend: {name: contract-app, port: 8080, match: Prefix}
  - name: admin
    domainParam: DOMAIN_URL_2
    required: false
    autoSSL: true
    routes:
      - path: /
        backend:
          name: contract-app
          port: 8081
          match: Prefix
          strategy: {cert-manager.io/cluster-issuer: w7-dns-test}
`), &manifest.Platform); err != nil {
		t.Fatal(err)
	}
	chart := packContractChart(t, manifest)
	placeholderHostPattern := regexp.MustCompile(`^[0-9a-f]{12}\.private\.cluster\.invalid$`)
	for _, adminHost := range []string{"admin.example.com", ""} {
		objects := renderContractChart(t, chart, map[string]interface{}{
			"domainGroups": map[string]interface{}{
				"DOMAIN_URL":   map[string]interface{}{"host": "web.example.com"},
				"DOMAIN_URL_2": map[string]interface{}{"host": adminHost},
			},
		})
		ingresses := contractObjectsOfKind(objects, "Ingress")
		if len(ingresses) != 2 {
			t.Fatalf("ingresses=%d", len(ingresses))
		}
		for _, ingress := range ingresses {
			spec := ingress.Object["spec"].(map[string]interface{})
			host := spec["rules"].([]interface{})[0].(map[string]interface{})["host"].(string)
			ann := ingress.GetAnnotations()
			if host == "web.example.com" {
				if ann["addon.w7panel.com/deny-delete"] != "true" || ann["addon.w7panel.com/require-https"] != "false" {
					t.Fatal(ann)
				}
				if spec["tls"] != nil || ann["cert-manager.io/cluster-issuer"] != "" {
					t.Fatal(ingress)
				}
			} else {
				if ann["addon.w7panel.com/deny-delete"] != "false" || ann["addon.w7panel.com/require-https"] != "true" || ann["cert-manager.io/cluster-issuer"] != "w7-dns-test" {
					t.Fatal(ann)
				}
				if adminHost == "" {
					if !placeholderHostPattern.MatchString(host) || spec["tls"] != nil {
						t.Fatal(ingress)
					}
				} else if host != adminHost || spec["tls"] == nil {
					t.Fatal(ingress)
				}
			}
		}
	}
	objects := renderContractChart(t, chart, nil)
	hosts := map[string]bool{}
	for _, ingress := range contractObjectsOfKind(objects, "Ingress") {
		spec := ingress.Object["spec"].(map[string]interface{})
		host := spec["rules"].([]interface{})[0].(map[string]interface{})["host"].(string)
		if hosts[host] || !placeholderHostPattern.MatchString(host) || spec["tls"] != nil {
			t.Fatal(ingress)
		}
		hosts[host] = true
	}
}

func TestDomainGroupsUpgradePreservesOnlyHost(t *testing.T) {
	for _, ssl := range []bool{false, true} {
		manifest := contractManifest()
		if err := yaml.Unmarshal([]byte(`startParams:
  - {name: DOMAIN_URL, values_text: "%DOMAIN_URL%"}
  - {name: DOMAIN_URL_2, values_text: "%DOMAIN_SSL_URL%"}
ingress:
  - name: web
    domainParam: DOMAIN_URL
    routes:
      - path: /new
        backend: {name: contract-app, port: 9090, match: Prefix}
`), &manifest.Platform); err != nil {
			t.Fatal(err)
		}
		manifest.Platform.Ingress[0].AutoSSL = ssl
		chart := packContractChart(t, manifest)
		paths, err := filepath.Glob(filepath.Join(chart, "templates", "*"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			text := string(raw)
			// Substitute only the actual domain lookup; no running cluster is used.
			start := strings.Index(text, `lookup "networking.k8s.io/v1" "Ingress" .Release.Namespace (print $fullName`)
			if start < 0 {
				continue
			}
			end := strings.Index(text[start:], `) | default dict`)
			if end < 0 {
				t.Fatal("domain lookup missing default")
			}
			text = text[:start] + `(.Values.fixtureIngress | default dict)` + text[start+end+1:]
			if err := os.WriteFile(path, []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
		}
		objects := renderContractChart(t, chart, map[string]interface{}{
			"domainGroups": map[string]interface{}{"DOMAIN_URL": map[string]interface{}{"host": "install.example.com", "autoSSL": ssl}},
			"fixtureIngress": map[string]interface{}{
				"metadata": map[string]interface{}{"annotations": map[string]interface{}{"old-setting": "old", "cert-manager.io/cluster-issuer": "old-issuer"}},
				"spec": map[string]interface{}{
					"ingressClassName": "old-class",
					"rules":            []interface{}{map[string]interface{}{"host": "edited.example.com"}},
					"tls":              []interface{}{map[string]interface{}{"secretName": "old-secret", "hosts": []interface{}{"edited.example.com"}}},
				},
			},
		})
		ingresses := contractObjectsOfKind(objects, "Ingress")
		if len(ingresses) != 1 {
			t.Fatal(ingresses)
		}
		ingress := ingresses[0]
		spec := ingress.Object["spec"].(map[string]interface{})
		rule := spec["rules"].([]interface{})[0].(map[string]interface{})
		if rule["host"] != "edited.example.com" || ingress.GetAnnotations()["old-setting"] != "" || spec["ingressClassName"] == "old-class" {
			t.Fatal(ingress)
		}
		path := rule["http"].(map[string]interface{})["paths"].([]interface{})[0].(map[string]interface{})
		if path["path"] != "/new" || path["backend"].(map[string]interface{})["service"].(map[string]interface{})["port"].(map[string]interface{})["number"] != int64(9090) {
			t.Fatal(path)
		}
		if ssl {
			tls := spec["tls"].([]interface{})[0].(map[string]interface{})
			if tls["secretName"] == "old-secret" || ingress.GetAnnotations()["cert-manager.io/cluster-issuer"] != "" {
				t.Fatal(ingress)
			}
		} else if spec["tls"] != nil || ingress.GetAnnotations()["cert-manager.io/cluster-issuer"] != "" {
			t.Fatal(ingress)
		}
	}
}
