package controller

import (
	"encoding/json"
	logic "github.com/w7panel/w7panel-zpk/common/logic"
	"reflect"
	"testing"
)

func TestInstallFormulaIngressMetadata(t *testing.T) {
	required, optional := true, false
	parent := logic.Platform{Ingress: []logic.Ingress{{Name: "parent", DomainParam: "DOMAIN_URL", Required: &required, Routes: []logic.IngressRoute{{Path: "/"}}}}}
	child := logic.Platform{Ingress: []logic.Ingress{
		{Name: "child-web", DomainParam: "DOMAIN_URL", Required: &required, Routes: []logic.IngressRoute{{Path: "/"}}},
		{Name: "child-admin", DomainParam: "DOMAIN_URL_2", AutoSSL: true, Required: &optional, Routes: []logic.IngressRoute{{Path: "/admin"}}},
	}}
	for _, platform := range []logic.Platform{parent, child} {
		routes := installFormulaIngress(platform)
		if !reflect.DeepEqual(routes, platform.Ingress) {
			t.Fatal("application ingress metadata changed")
		}
		data, err := json.Marshal(struct {
			Ingress []logic.Ingress `json:"ingress"`
		}{routes})
		if err != nil {
			t.Fatal(err)
		}
		var decoded struct {
			Ingress []logic.Ingress `json:"ingress"`
		}
		if err = json.Unmarshal(data, &decoded); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(decoded.Ingress, platform.Ingress) {
			t.Fatalf("ingress fields lost: %s", data)
		}
	}
	for _, platform := range []logic.Platform{{}, {Ingress: []logic.Ingress{}}} {
		data, err := json.Marshal(installFormulaIngress(platform))
		if err != nil || string(data) != "[]" {
			t.Fatalf("empty ingress must serialize as [], got %s, %v", data, err)
		}
	}
}
