package helm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestGatewayPluginDefaultEnabledIsWrittenToHelmValues(t *testing.T) {
	disabled := false
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name:      "Higress 插件",
			Identifie: "w7panel-pluginexample",
		},
		Platform: commonlogic.Platform{
			GatewayPlugin: commonlogic.GatewayPlugin{
				DefaultEnabled: &disabled,
				ConfigSchema: map[string]interface{}{
					"openAPIV3Schema": map[string]interface{}{"type": "object"},
				},
				Runtime: commonlogic.GatewayPluginRuntime{
					Driver: commonlogic.GatewayPluginDriverHigressWasmV1,
					Config: commonlogic.GatewayPluginRuntimeConfig{URL: "oci://example.invalid/plugin:1.0.0"},
				},
			},
		},
	}

	outputDir := t.TempDir()
	pack := &HelmPack{Manifest: manifest}
	if err := pack.generateGatewayPluginValuesYaml(outputDir, higressWasmV1Renderer{}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(outputDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "defaultEnabled: false") {
		t.Fatalf("gateway plugin is not disabled in Helm values:\n%s", content)
	}
	if !strings.Contains(string(content), "configSchema:") {
		t.Fatalf("gateway plugin Helm values do not contain configSchema:\n%s", content)
	}
	if strings.Contains(string(content), "routeConfigSchema:") {
		t.Fatalf("gateway plugin Helm values must not contain routeConfigSchema:\n%s", content)
	}

	template, err := loadHelmTemplate("higress-gateway-plugin.yaml.tpl")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(template, `defaultConfigDisable: {{ or (not $plugin.supportGlobal) (not $plugin.defaultEnabled) }}`) {
		t.Fatalf("WasmPlugin spec does not use defaultEnabled:\n%s", template)
	}
	if strings.Contains(template, "w7.cc/plugin-enabled") {
		t.Fatalf("gateway plugin template must not retain the legacy enabled annotation:\n%s", template)
	}
}
