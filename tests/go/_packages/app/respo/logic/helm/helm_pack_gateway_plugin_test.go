package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestPackGatewayPluginToHelm(t *testing.T) {
	outputDir := t.TempDir()
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name:        "限流插件",
			Identifie:   "demo-rate-limit",
			Description: "Higress 限流插件",
			Type:        commonlogic.GatewayPluginApp,
			Version:     "1.2.3",
		},
		Platform: commonlogic.Platform{
			GatewayPlugin: commonlogic.GatewayPlugin{
				Supports: commonlogic.GatewayPluginSupports{Global: true},
				DefaultConfig: map[string]interface{}{
					"requests": 100,
				},
				Runtime: commonlogic.GatewayPluginRuntime{
					Driver: commonlogic.GatewayPluginDriverHigressWasmV1,
					Config: commonlogic.GatewayPluginRuntimeConfig{
						URL:      "oci://registry.example/rate-limit:1.2.3",
						Phase:    "AUTHZ",
						Priority: 20,
					},
				},
			},
		},
	}

	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}

	chartDir := filepath.Join(outputDir, manifest.Application.Identifie)
	templateDir := filepath.Join(chartDir, "templates")
	entries, err := os.ReadDir(templateDir)
	if err != nil {
		t.Fatal(err)
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)
	wantFiles := []string{"_w7panel-appgroup.tpl", "_w7panel-sidecars.tpl", "higress-gateway-plugin.yaml", "w7panel-sidecar-resources.yaml"}
	if strings.Join(files, ",") != strings.Join(wantFiles, ",") {
		t.Fatalf("gateway plugin templates = %v, want %v", files, wantFiles)
	}

	pluginTemplate, err := os.ReadFile(filepath.Join(templateDir, "higress-gateway-plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(pluginTemplate)
	for _, expected := range []string{
		"kind: WasmPlugin",
		"namespace: higress-system",
		"addon.w7panel.com/plugin-support-global",
		"addon.w7panel.com/plugin-support-rule",
	} {
		if !strings.Contains(content, expected) {
			t.Fatalf("gateway plugin template does not contain %q", expected)
		}
	}
	valuesContent, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(valuesContent), "oci://registry.example/rate-limit:1.2.3") {
		t.Fatal("gateway plugin URL is missing from values.yaml")
	}

	if _, err := exec.LookPath("helm"); err == nil {
		rendered, err := exec.Command("helm", "template", "demo-rate-limit", chartDir).CombinedOutput()
		if err != nil {
			t.Fatalf("render generated chart: %v\n%s", err, rendered)
		}
		renderedContent := string(rendered)
		if !strings.Contains(renderedContent, "addon.w7panel.com/plugin-support-global: \"true\"") {
			t.Fatalf("rendered plugin does not contain global support annotation:\n%s", renderedContent)
		}
		if strings.Contains(renderedContent, "frontendUrl:") {
			t.Fatalf("gateway plugin without a frontend package must not expose frontendUrl:\n%s", renderedContent)
		}
	}

	manifest.Web.Url = "https://example.invalid/plugin.zip"
	resources := renderContractChart(t, packContractChart(t, manifest), nil)
	for _, kind := range []string{"WasmPlugin", "MicroApp"} {
		items := contractObjectsOfKind(resources, kind)
		if len(items) != 1 || items[0].GetName() != "contract" || items[0].GetLabels()["w7panel.com/group-name"] != "isolated.contract" || items[0].GetLabels()["w7.cc/group-name"] != "isolated.contract" {
			t.Fatalf("%s must use the release namespace for grouping: %v", kind, items)
		}
		if kind == "WasmPlugin" && items[0].GetNamespace() != "higress-system" {
			t.Fatal("plugin must stay in higress-system")
		}
	}

	for _, unexpected := range []string{
		"workload.yaml",
		"service.yaml",
		"ingress.yaml",
	} {
		if _, err := os.Stat(filepath.Join(templateDir, unexpected)); !os.IsNotExist(err) {
			t.Fatalf("gateway plugin chart unexpectedly contains %s", unexpected)
		}
	}
}

func TestGatewayPluginRendererValidation(t *testing.T) {
	tests := []struct {
		name   string
		plugin commonlogic.GatewayPlugin
	}{
		{
			name: "unknown driver",
			plugin: commonlogic.GatewayPlugin{
				Runtime: commonlogic.GatewayPluginRuntime{Driver: "unknown/v1"},
			},
		},
		{
			name: "missing Higress URL",
			plugin: commonlogic.GatewayPlugin{
				Runtime: commonlogic.GatewayPluginRuntime{Driver: commonlogic.GatewayPluginDriverHigressWasmV1},
			},
		},
		{
			name: "invalid Higress phase",
			plugin: commonlogic.GatewayPlugin{
				Runtime: commonlogic.GatewayPluginRuntime{
					Driver: commonlogic.GatewayPluginDriverHigressWasmV1,
					Config: commonlogic.GatewayPluginRuntimeConfig{URL: "oci://plugin", Phase: "INVALID"},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := getGatewayPluginRenderer(tt.plugin); err == nil {
				t.Fatal("expected renderer validation error")
			}
		})
	}
}

func TestPackDisabledGatewayPluginToHelm(t *testing.T) {
	disabled := false
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name:        "默认关闭插件",
			Identifie:   "demo-disabled-plugin",
			Description: "安装后默认关闭",
			Type:        commonlogic.GatewayPluginApp,
			Version:     "1.0.0",
		},
		Platform: commonlogic.Platform{
			GatewayPlugin: commonlogic.GatewayPlugin{
				DefaultEnabled: &disabled,
				Supports:       commonlogic.GatewayPluginSupports{Global: true},
				Runtime: commonlogic.GatewayPluginRuntime{
					Driver: commonlogic.GatewayPluginDriverHigressWasmV1,
					Config: commonlogic.GatewayPluginRuntimeConfig{URL: "oci://registry.example/disabled:1.0.0"},
				},
			},
		},
	}

	outputDir := t.TempDir()
	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}

	chartDir := filepath.Join(outputDir, manifest.Application.Identifie)
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	rendered, err := exec.Command("helm", "template", "demo-disabled-plugin", chartDir).CombinedOutput()
	if err != nil {
		t.Fatalf("render generated chart: %v\n%s", err, rendered)
	}
	renderedContent := string(rendered)
	if !strings.Contains(renderedContent, "defaultConfigDisable: true") {
		t.Fatalf("rendered WasmPlugin is not disabled by default:\n%s", renderedContent)
	}
	if strings.Contains(renderedContent, "w7.cc/plugin-enabled") {
		t.Fatalf("rendered plugin contains the legacy enabled annotation:\n%s", renderedContent)
	}
}
