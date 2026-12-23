package helm

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	v1 "k8s.io/api/core/v1"
)

func TestPluginMicroAppDomainUsesInjectedModuleValue(t *testing.T) {
	microAppTemplate, err := loadHelmTemplate("microapp.yaml.tpl")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(microAppTemplate, `serverUrl: {{ tpl .backend_url $ | quote }}`) {
		t.Fatal("MicroApp template must render the backend URL as a Helm template")
	}
	pluginHelpers, err := loadHelmTemplate("plugin-helpers.tpl")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		`_RELEASE_NAME`,
		`.Values.PVC_NAME`,
	} {
		if !strings.Contains(pluginHelpers, expected) {
			t.Fatalf("plugin helper does not contain %q", expected)
		}
	}
	if strings.Contains(pluginHelpers, "AppGroup") || strings.Contains(pluginHelpers, "lookup ") {
		t.Fatal("plugin Helm helpers must consume values resolved through module_name")
	}
}

func TestPluginMicroAppRendersTraditionModuleValues(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}

	oldConfig := facade.Config
	config := viper.New()
	config.Set("setting.depot.external_domain", "zpk.example.com")
	facade.Config = config
	t.Cleanup(func() { facade.Config = oldConfig })

	outputDir := t.TempDir()
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name: "Traditional App", Identifie: "traditional-app",
			Type: commonlogic.PluginApp, Version: "1.0.0",
		},
		Source: commonlogic.Source{Url: "file://traditional-app.zip"},
		Web:    commonlogic.Source{Url: "file://traditional-app-web.zip"},
		Platform: commonlogic.Platform{
			Plugin: &commonlogic.Plugin{
				TraditionName: "php-env", TraditionVersion: "8.3",
				TraditionImageTemplate: "php:{version}-fpm",
			},
			Depends: []commonlogic.Depend{{
				Identifie: "php-env", Name: "PHP Environment", Type: "out", Required: true,
			}},
			Volumes: []v1.Volume{{
				Name:         "site-storage",
				VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{}},
			}},
		},
		Bindings: []commonlogic.Bindings{{
			Name: "founder", LoadMode: "static_hosting",
			BackendConfig: commonlogic.BackendConfig{
				Type: "external", BackendUrl: "https://${DOMAIN_URL}/api",
			},
		}},
	}
	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatal(err)
	}
	chartDir := filepath.Join(outputDir, manifest.Application.Identifie)

	rendered, err := exec.Command(
		"helm", "template", "traditional-release", chartDir,
		"--namespace", "isolated",
		"--set-string", "DOMAIN_URL=environment.example.test",
		"--set-string", "PVC_NAME=environment-site-pvc",
		"--set-string", "PHP_ENV_RELEASE_NAME=php-env-release",
	).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	if !strings.Contains(string(rendered), `serverUrl: "https://environment.example.test/api"`) {
		t.Fatalf("traditional proxy did not use the environment module domain:\n%s", rendered)
	}
	if !strings.Contains(string(rendered), `claimName: "environment-site-pvc"`) {
		t.Fatalf("traditional jobs did not use the environment module PVC:\n%s", rendered)
	}
	if !strings.Contains(string(rendered), `w7panel.com/group-name: "isolated.traditional-release"`) ||
		!strings.Contains(string(rendered), "isolated.php-env-release") {
		t.Fatal("plugin Jobs must belong to the plugin group and target the host group for affinity")
	}
	if !strings.Contains(string(rendered), `mountPath: /www/wwwroot`) ||
		!strings.Contains(string(rendered), `subPath: www/php-env-release/wwwroot`) {
		t.Fatalf("plugin jobs did not mount the traditional application's release directory:\n%s", rendered)
	}
	for _, expected := range []string{
		`mountPath: /www/server/tradition-plugin`,
		`subPath: www/php-env-release/server/tradition-plugin`,
	} {
		if !strings.Contains(string(rendered), expected) {
			t.Fatalf("plugin jobs do not contain isolated state mount %q:\n%s", expected, rendered)
		}
	}
}
