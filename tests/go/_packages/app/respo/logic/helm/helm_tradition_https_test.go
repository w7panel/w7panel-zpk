package helm

import (
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestTraditionDomainGroupAutoSSLProducesTLS(t *testing.T) {
	for _, ssl := range []bool{false, true} {
		name := "http"
		if ssl {
			name = "https"
		}
		t.Run(name, func(t *testing.T) {
			manifest := contractManifest()
			manifest.Application.Type = commonlogic.TraditionApp
			placeholder := "%DOMAIN_URL%"
			if ssl {
				placeholder = "%DOMAIN_SSL_URL%"
			}
			manifest.Platform.StartParams = []commonlogic.StartParams{{Name: "DOMAIN_URL", ValuesText: placeholder}}
			manifest.Platform.Ingress = []commonlogic.Ingress{{Name: "default", DomainParam: "DOMAIN_URL", AutoSSL: ssl,
				Routes: []commonlogic.IngressRoute{{Path: "/", Backend: commonlogic.IngressBackend{
					Name: manifest.Application.Identifie, Port: 8080, Match: "Prefix",
				}}},
			}}
			objects := renderContractChart(t, packContractChart(t, manifest), map[string]interface{}{
				"DOMAIN_URL":   "site.example.test",
				"domainGroups": map[string]interface{}{"DOMAIN_URL": map[string]interface{}{"host": "site.example.test", "autoSSL": ssl}},
			})
			ingresses := contractObjectsOfKind(objects, "Ingress")
			if len(ingresses) != 1 {
				t.Fatalf("ingresses = %d", len(ingresses))
			}
			ingress := ingresses[0]
			tls, _, err := unstructured.NestedSlice(ingress.Object, "spec", "tls")
			if err != nil {
				t.Fatal(err)
			}
			if (len(tls) > 0) != ssl {
				t.Fatalf("TLS = %#v, autoSSL = %v", tls, ssl)
			}
			annotations := ingress.GetAnnotations()
			if ssl && (annotations["addon.w7panel.com/require-https"] != "true" || annotations["addon.w7panel.com/ssl-redirect"] != "true") {
				t.Fatalf("SSL requirements missing: %#v", annotations)
			}
			if !ssl && annotations["addon.w7panel.com/require-https"] == "true" {
				t.Fatal("HTTP unexpectedly requires SSL")
			}
		})
	}
}
