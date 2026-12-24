package helm

import (
	"testing"

	"sigs.k8s.io/yaml"
)

func TestGeneratedIngressPreservesMatchingRewriteAndBackend(t *testing.T) {
	manifest := contractManifest()
	if err := yaml.Unmarshal([]byte(`startParams:
  - name: DOMAIN_URL
    values_text: "%DOMAIN_URL%"
ingress:
  - name: public
    routes:
      - path: /api
        backend:
          name: contract-app
          port: 8080
          match: Prefix
          moreMatch:
            header:
              - {key: x-tenant, value: demo, type: exact}
            query:
              - {key: version, value: "v.*", type: regex}
            method: [GET, POST]
          rewrite: {host: internal.example, path: /v1}
          strategy:
            higress.io/proxy-read-timeout: "42"
      - path: /assets
        backend: {name: child, port: 9000, match: Exact}
`), &manifest.Platform); err != nil {
		t.Fatal(err)
	}
	objects := renderContractChart(t, packContractChart(t, manifest), map[string]interface{}{
		"DOMAIN_URL": "https://public.example", "child": map[string]interface{}{"fullnameOverride": "child-service"},
	})
	ingresses := contractObjectsOfKind(objects, "Ingress")
	if len(ingresses) != 2 {
		t.Fatalf("ingresses = %d", len(ingresses))
	}
	seen := map[string]bool{}
	for _, ingress := range ingresses {
		spec := ingress.Object["spec"].(map[string]interface{})
		rules := spec["rules"].([]interface{})
		rule := rules[0].(map[string]interface{})
		paths := rule["http"].(map[string]interface{})["paths"].([]interface{})
		path := paths[0].(map[string]interface{})
		url := path["path"].(string)
		seen[url] = true
		service := path["backend"].(map[string]interface{})["service"].(map[string]interface{})
		if url == "/assets" {
			if service["name"] != "child-service" || path["pathType"] != "Exact" {
				t.Fatalf("child route = %#v", path)
			}
			continue
		}
		if path["pathType"] != "Prefix" || service["port"].(map[string]interface{})["number"] != int64(8080) {
			t.Fatalf("self route = %#v", path)
		}
		for key, want := range map[string]string{
			"higress.io/exact-match-header-x-tenant": "demo", "higress.io/regex-match-query-version": "v.*", "higress.io/match-method": "GET POST",
			"higress.io/enable-rewrite": "true", "higress.io/upstream-vhost": "internal.example", "higress.io/rewrite-target": "/v1", "higress.io/proxy-read-timeout": "42",
		} {
			if got := ingress.GetAnnotations()[key]; got != want {
				t.Errorf("annotation %s = %q, want %q", key, got, want)
			}
		}
	}
	if !seen["/api"] || !seen["/assets"] {
		t.Fatalf("routes lost: %v", seen)
	}
}

func TestGeneratedIngressHTTPSSettings(t *testing.T) {
	manifest := contractManifest()
	if err := yaml.Unmarshal([]byte(`startParams:
  - name: DOMAIN_SSL_URL
    values_text: "%DOMAIN_SSL_URL%"
ingress:
  - name: public
    domainParam: DOMAIN_SSL_URL
    routes:
      - path: /
        backend:
          name: contract-app
          port: 8080
          match: Prefix
          strategy:
            addon.w7panel.com/tls-route: passthrough
`), &manifest.Platform); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{true, false} {
		manifest.Platform.Ingress[0].AutoSSL = enabled
		chart := packContractChart(t, manifest)
		objects := renderContractChart(t, chart, map[string]interface{}{
			"DOMAIN_SSL_URL": "https://secure.example.test",
			"domainGroups":   map[string]interface{}{"DOMAIN_SSL_URL": map[string]interface{}{"host": "secure.example.test", "autoSSL": enabled}},
		})
		ingresses := contractObjectsOfKind(objects, "Ingress")
		if len(ingresses) != 1 {
			t.Fatalf("ingresses = %d", len(ingresses))
		}
		ingress := ingresses[0]
		annotations := ingress.GetAnnotations()
		if got := annotations["addon.w7panel.com/tls-route"]; got != "termination" {
			t.Fatalf("TLS route mode = %q, want termination", got)
		}
		spec := ingress.Object["spec"].(map[string]interface{})
		for _, key := range []string{"cert-manager.io/cluster-issuer", "cert-manager.io/renew-before"} {
			if _, ok := annotations[key]; ok {
				t.Fatalf("Chart unexpectedly sets panel certificate configuration %s", key)
			}
		}
		if !enabled {
			if _, ok := spec["tls"]; ok {
				t.Fatal("HTTP route unexpectedly has TLS")
			}
			for _, key := range []string{"addon.w7panel.com/ssl-redirect", "higress.io/ssl-redirect", "cert-manager.io/cluster-issuer", "cert-manager.io/renew-before"} {
				if _, ok := annotations[key]; ok {
					t.Fatalf("HTTP route unexpectedly has %s", key)
				}
			}
			continue
		}
		for key, want := range map[string]string{"addon.w7panel.com/ssl-redirect": "true", "higress.io/ssl-redirect": "true"} {
			if got := annotations[key]; got != want {
				t.Fatalf("%s = %q, want %q", key, got, want)
			}
		}
		entries, ok := spec["tls"].([]interface{})
		if !ok || len(entries) != 1 {
			t.Fatalf("invalid TLS: %#v", spec["tls"])
		}
		tls := entries[0].(map[string]interface{})
		hosts := tls["hosts"].([]interface{})
		if tls["secretName"] != ingress.GetName()+"-tls-secret" || len(hosts) != 1 || hosts[0] != "secure.example.test" {
			t.Fatalf("invalid TLS reference: %#v", tls)
		}
	}
}

func TestGeneratedIngressSSLPassthrough(t *testing.T) {
	for _, domainParam := range []string{"", "DOMAIN_URL"} {
		manifest := contractManifest()
		if err := yaml.Unmarshal([]byte(`startParams:
  - {name: DOMAIN_URL, values_text: "%DOMAIN_SSL_URL%"}
ingress:
  - name: tls
    sslPassthrough: true
    autoSSL: true
    routes:
      - path: /
        backend:
          name: contract-app
          port: 8443
          match: Prefix
          strategy:
            cert-manager.io/cluster-issuer: old-issuer
            cert-manager.io/issuer: old-issuer
            cert-manager.io/renew-before: 24h
            w7.cc/dns-profile: old-profile
            w7.cc/dns-grant: old-grant
            addon.w7panel.com/ssl-redirect: "true"
            higress.io/ssl-redirect: "true"
            custom: keep
`), &manifest.Platform); err != nil {
			t.Fatal(err)
		}
		manifest.Platform.Ingress[0].DomainParam = domainParam
		chart := packContractChart(t, manifest)
		objects := renderContractChart(t, chart, map[string]interface{}{
			"DOMAIN_URL": "secure.example.test", "ingressForceHttps": true,
			"domainGroups": map[string]interface{}{"DOMAIN_URL": map[string]interface{}{"host": "secure.example.test", "autoSSL": true}},
		})
		ingresses := contractObjectsOfKind(objects, "Ingress")
		if len(ingresses) != 1 {
			t.Fatalf("ingresses = %d", len(ingresses))
		}
		ingress := ingresses[0]
		ann := ingress.GetAnnotations()
		if ann["addon.w7panel.com/tls-route"] != "passthrough" || ann["addon.w7panel.com/require-https"] != "false" || ann["custom"] != "keep" {
			t.Fatal(ann)
		}
		if ingress.Object["spec"].(map[string]interface{})["tls"] != nil {
			t.Fatal("passthrough unexpectedly has certificate TLS")
		}
		for _, key := range []string{"cert-manager.io/cluster-issuer", "cert-manager.io/issuer", "cert-manager.io/renew-before", "w7.cc/dns-profile", "w7.cc/dns-grant", "addon.w7panel.com/ssl-redirect", "higress.io/ssl-redirect"} {
			if _, ok := ann[key]; ok {
				t.Fatalf("passthrough unexpectedly has %s", key)
			}
		}
	}
}
