package helm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	v1 "k8s.io/api/core/v1"
)

func TestPluginShellJobUsesSiteWorkingDir(t *testing.T) {
	packer := NewHelmPack(commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "demo-shop", Type: commonlogic.PluginApp},
	}, nil, t.TempDir(), "0.1.0", false, "")
	container := packer.getPluginShellJobContainerValues()
	if container["workingDir"] != traditionApplicationWorkingDir {
		t.Fatalf("plugin job workingDir = %#v", container["workingDir"])
	}
}

func TestPluginTemplatesUseTraditionStorageAtInstallTime(t *testing.T) {
	oldConfig := facade.Config
	facade.Config = viper.New()
	facade.Config.Set("setting.depot.external_domain", "zpk.example.com")
	t.Cleanup(func() { facade.Config = oldConfig })
	packer := NewHelmPack(commonlogic.Manifest{
		// NewHelmPack receives the canonical identifier produced by the manifest boundary.
		Application: commonlogic.Application{Identifie: "demo-shop", Type: commonlogic.PluginApp},
		Source:      commonlogic.Source{Url: "file://demo-shop.zip"},
		Platform: commonlogic.Platform{
			Plugin: &commonlogic.Plugin{
				TraditionName:    "php-env",
				TraditionVersion: "8.3",
			},
			Shells: []commonlogic.Shell{
				{Type: "post-install", Title: "安装配置", Shell: "php install.php"},
				{Type: "post-delete", Title: "清理插件数据", Shell: "php uninstall.php"},
			},
		},
	}, nil, t.TempDir(), "0.1.0", false, "")

	values := map[string]interface{}{}
	if err := packer.addPluginAppValues(values); err != nil {
		t.Fatal(err)
	}
	pluginValues := values["plugin"].(map[string]interface{})
	if pluginValues["traditionIdentifie"] != "php-env" {
		t.Fatalf("unexpected traditional application identify: %#v", pluginValues)
	}
	if pluginValues["identifie"] != "demo-shop" {
		t.Fatalf("unexpected plugin identify: %#v", pluginValues)
	}
	if _, exists := pluginValues["traditionReleaseName"]; exists {
		t.Fatalf("traditional application release name must only be supplied through the dependency start parameter: %#v", pluginValues)
	}
	if _, exists := pluginValues["siteRoot"]; exists {
		t.Fatalf("site root must be defined by the install template: %#v", pluginValues)
	}
	if _, exists := pluginValues["installPath"]; exists {
		t.Fatalf("install path must be determined by archive root: %#v", pluginValues)
	}
	pluginShells := packer.getPluginAppShells()
	foundInstall := false
	foundUninstall := false
	for _, shell := range pluginShells {
		switch shell.Title {
		case pluginCodeInstallJobTitle:
			foundInstall = shell.Type == "pre-install,pre-upgrade" && shell.Image == pluginInstallerImage &&
				strings.Contains(shell.Shell, "w7-tradition-plugin plugin install")
		case pluginCodeUninstallJobTitle:
			foundUninstall = shell.Type == internalFinalPostDeleteShellType && shell.Image == pluginInstallerImage &&
				strings.Contains(shell.Shell, "w7-tradition-plugin plugin uninstall")
		}
	}
	if !foundInstall || !foundUninstall {
		t.Fatalf("plugin applications must include managed install and uninstall jobs: %#v", pluginShells)
	}
	weights := map[string]int{}
	for _, job := range packer.buildShellJobValues(pluginShells) {
		weights[job["title"].(string)] = job["weight"].(int)
	}
	if weights["清理插件数据"] != -1 || weights[pluginCodeUninstallJobTitle] != 0 {
		t.Fatalf("managed uninstall must run after the developer post-delete hook: %#v", weights)
	}
	jobContainer := packer.getPluginShellJobContainerValues()
	if jobContainer["workingDir"] != traditionApplicationWorkingDir {
		t.Fatalf("plugin job workingDir = %#v", jobContainer["workingDir"])
	}
	mounts := jobContainer["volumeMounts"].([]v1.VolumeMount)
	if len(mounts) != 2 || mounts[0].MountPath != "/www/wwwroot" ||
		mounts[0].SubPath != `www/{{ include "plugin.traditionReleaseName" . }}/wwwroot` {
		t.Fatalf("plugin job must mount the traditional application's release directory: %#v", mounts)
	}
	if mounts[1].MountPath != pluginInstallerDataMount ||
		mounts[1].SubPath != `www/{{ include "plugin.traditionReleaseName" . }}/server/tradition-plugin` {
		t.Fatalf("plugin job must isolate installer state by function and target release: %#v", mounts)
	}
	if !strings.Contains(pluginCodeInstallShell, `code_install_path="/www/wwwroot"`) {
		t.Fatalf("plugin code must be installed at the release subPath mount root: %s", pluginCodeInstallShell)
	}
	if !strings.Contains(pluginCodeInstallShell, `plugin_state_dir="/www/server/tradition-plugin"`) {
		t.Fatalf("plugin OCI state must use its isolated mount: %s", pluginCodeInstallShell)
	}
	if !strings.Contains(pluginCodeInstallShell, `--plugin-state-dir "$plugin_state_dir"`) {
		t.Fatalf("plugin installer must use the explicit plugin state parameter: %s", pluginCodeInstallShell)
	}
	if !strings.Contains(pluginCodeInstallShell, `*'"managed":false'*) unzip`) {
		t.Fatalf("unmanaged plugins must retain direct extraction: %s", pluginCodeInstallShell)
	}
	rootDir := t.TempDir()
	if err := packer.generatePluginAppTemplates(rootDir); err != nil {
		t.Fatal(err)
	}
	for name, expected := range map[string][]string{
		"_plugin.tpl": {
			`.Values.PVC_NAME`,
			`_RELEASE_NAME`,
			`define "plugin.traditionStorageClaimName"`,
			`define "plugin.traditionReleaseName"`,
		},
		"shell-job.yaml": {
			`w7panel.com/job-source: appgroup`,
			`common.jobVolumeMountsToYaml`,
		},
	} {
		content, err := os.ReadFile(filepath.Join(rootDir, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range expected {
			if !strings.Contains(string(content), item) {
				t.Fatalf("%s does not contain %q", name, item)
			}
		}
		if name == "_plugin.tpl" && (strings.Contains(string(content), "AppGroup") || strings.Contains(string(content), "lookup ")) {
			t.Fatal("plugin Helm helpers must use values resolved through module_name")
		}
	}
}

func TestPluginPolicyShellsDecodeBase64(t *testing.T) {
	for _, shell := range []string{pluginCodeInstallShell, pluginCodeUninstallShell} {
		if !strings.Contains(shell, `${TRADITION_PLUGIN_POLICY:-}`) ||
			!strings.Contains(shell, `policy_base64='eyJwbGF0Zm9ybSI6eyJ0cmFkaXRpb24iOnsicGx1Z2lucyI6W119fX0='`) ||
			!strings.Contains(shell, `echo -n "$policy_base64" | base64 -d > "$policy_file"`) {
			t.Fatalf("plugin operations must decode the Base64 priority policy: %s", shell)
		}
	}
}

func TestPluginAppWithoutSourceDoesNotAddManagedCodeShells(t *testing.T) {
	custom := commonlogic.Shell{Type: "post-delete", Title: "清理数据", Shell: "true"}
	packer := NewHelmPack(commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "demo-shop", Type: commonlogic.PluginApp},
		Platform: commonlogic.Platform{
			Plugin: &commonlogic.Plugin{TraditionName: "php-env", TraditionVersion: "8.3"},
			Shells: []commonlogic.Shell{custom},
		},
	}, nil, t.TempDir(), "0.1.0", false, "")

	shells := packer.getPluginAppShells()
	if len(shells) != 1 || shells[0].Title != custom.Title {
		t.Fatalf("plugin without a code package must retain only custom shells: %#v", shells)
	}
}
