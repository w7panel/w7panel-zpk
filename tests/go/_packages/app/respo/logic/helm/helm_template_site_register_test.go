package helm

import (
	"strings"
	"testing"
)

func TestSiteRegisterTemplateUsesPanelUsername(t *testing.T) {
	template, err := loadHelmTemplate("site-register-site.yaml.tpl")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(template, `userName: {{ .Values.global.panel.userName | quote }}`) {
		t.Fatalf("site register template does not use global panel username:\n%s", template)
	}
}
