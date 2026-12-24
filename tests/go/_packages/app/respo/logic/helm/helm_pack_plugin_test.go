package helm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
)

func TestPluginTemplatesUseExistingSiteDomain(t *testing.T) {
	oldConfig := facade.Config
	facade.Config = viper.New()
	facade.Config.Set("setting.depot.external_domain", "zpk.example.com")
	t.Cleanup(func() { facade.Config = oldConfig })
	packer := NewHelmPack(commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "demo-app", Type: commonlogic.PluginApp},
		Source:      commonlogic.Source{Url: "file://demo-app.zip"},
		Platform: commonlogic.Platform{
			Plugin: &commonlogic.Plugin{
				TraditionName: "php-env", TraditionVersion: "8.3",
			},
			Depends: []commonlogic.Depend{{Identifie: "php-env", Name: "PHP", Type: "out", Required: true}},
			StartParams: []commonlogic.StartParams{
				{Name: "DOMAIN_URL", ValuesText: "%DOMAIN_URL%", ModuleName: "php-env", Hidden: true},
				{Name: "PVC_NAME", ValuesText: "%PVC_NAME%", ModuleName: "php-env", Hidden: true},
			},
		},
	}, nil, t.TempDir(), "0.1.0", false, "")
	params := packer.Manifest.Platform.StartParams
	if len(params) != 3 {
		t.Fatalf("traditional application dependency parameters were not preserved for Helm packaging: %#v", params)
	}
	paramsByName := make(map[string]commonlogic.StartParams, len(params))
	for _, param := range params {
		paramsByName[param.Name] = param
	}
	for _, name := range []string{"DOMAIN_URL", "PVC_NAME"} {
		param := paramsByName[name]
		if param.ModuleName != "php-env" || !param.Hidden {
			t.Fatalf("traditional application dependency parameter must use the existing module_name protocol: %#v", param)
		}
	}
	if param := paramsByName["PHP_ENV_RELEASE_NAME"]; !param.Hidden {
		t.Fatalf("traditional application release parameter must remain internal: %#v", param)
	}
	if err := packer.generatePluginAppTemplates(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	values := map[string]interface{}{}
	if err := packer.addPluginAppValues(values); err != nil {
		t.Fatal(err)
	}
	pluginValues := values["plugin"].(map[string]interface{})
	if _, exists := pluginValues["siteRoot"]; exists {
		t.Fatalf("site root must be defined by the install template: %#v", values)
	}
	for _, key := range []string{"traditionVersion", "installType", "runtimeImage"} {
		if _, exists := pluginValues[key]; exists {
			t.Fatalf("plugin values must not contain %q: %#v", key, pluginValues)
		}
	}
	if pluginValues["traditionIdentifie"] != "php-env" {
		t.Fatalf("plugin chart must fix its traditional application identify: %#v", pluginValues)
	}
	if _, exists := pluginValues["traditionReleaseName"]; exists {
		t.Fatalf("traditional application release name must only be supplied through the dependency start parameter: %#v", pluginValues)
	}
	chartDir := t.TempDir()
	if err := packer.generatePluginAppTemplates(chartDir); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(chartDir, "shell-job.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"kind: Job",
		"w7panel.com/job-source: appgroup",
		"suspend: {{ eq $job.type \"custom\" }}",
		"common.jobVolumeMountsToYaml",
	} {
		if !strings.Contains(string(content), expected) {
			t.Fatalf("shell job does not contain %q", expected)
		}
	}
}
