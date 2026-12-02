package helm

import (
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/yaml"
	"testing"
)

func TestGeneratedIngressIgnoresBlankMatchKeys(t *testing.T) {
	manifest := contractManifest()
	if err := yaml.Unmarshal([]byte(`startParams:
- name: DOMAIN_URL
  values_text: "%DOMAIN_URL%"
ingress:
- name: default
  domainParam: DOMAIN_URL
  required: true
  routes:
  - path: /fdsgfdgs
    backend:
      name: contract-app
      port: 8080
      match: Prefix
      moreMatch:
        header:
        - {key: '', type: prefix, value: ''}
        - {key: '  ', type: exact, value: unused}
        - {key: ' x-tenant ', type: exact, value: ''}
        query:
        - {key: '', type: regex, value: ''}
        - {key: 'version', type: regex, value: 'v.*'}
        method: [GET]
      rewrite: {path: /target}
`), &manifest.Platform); err != nil {
		t.Fatal(err)
	}
	objects := renderContractChart(t, packContractChart(t, manifest), map[string]interface{}{"DOMAIN_URL": "http://web.example.com"})
	ingresses := contractObjectsOfKind(objects, "Ingress")
	if len(ingresses) != 1 {
		t.Fatalf("ingresses=%d", len(ingresses))
	}
	annotations := ingresses[0].GetAnnotations()
	for key := range annotations {
		if problems := validation.IsQualifiedName(key); len(problems) > 0 {
			t.Fatalf("invalid annotation %q: %v", key, problems)
		}
	}
	if value, ok := annotations["higress.io/exact-match-header-x-tenant"]; !ok || value != "" {
		t.Fatalf("valid empty header match lost: %+v", annotations)
	}
	for key, want := range map[string]string{"higress.io/regex-match-query-version": "v.*", "higress.io/match-method": "GET", "higress.io/rewrite-target": "/target"} {
		if annotations[key] != want {
			t.Fatalf("annotation %s=%q want %q", key, annotations[key], want)
		}
	}
	for _, key := range []string{"higress.io/prefix-match-header-", "higress.io/regex-match-query-"} {
		if _, ok := annotations[key]; ok {
			t.Fatalf("blank condition rendered: %q", key)
		}
	}
}
