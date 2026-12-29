package helm

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/viper"
	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	batchv1 "k8s.io/api/batch/v1"
	v1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

// Feed legacy fixtures through the same loading boundary as the editor and publisher.
func loadTraditionFixture(t *testing.T, raw commonlogic.Manifest) commonlogic.Manifest {
	t.Helper()
	data, err := yaml.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	m, err := formulalogic.ParseFormulaManifest(string(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.Platform.Tradition == nil || m.Platform.Tradition.NginxVhostTemplate != raw.Application.Annotation["w7panel.com/nginx_vhost_template"] {
		t.Fatal("legacy vhost template lost")
	}
	return *m
}

func TestTraditionAppAddsManagedShells(t *testing.T) {
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Type: commonlogic.TraditionApp,
			Annotation: map[string]interface{}{
				"w7panel.com/nginx_vhost_template": "server { root {ROOT_DIR}; }",
			},
		},
		Source: commonlogic.Source{Type: "zip", Url: "file://application.zip"},
	}
	options := NewHelmPack(loadTraditionFixture(t, manifest), nil, t.TempDir(), "0.1.0", false, "").traditionAppHelmValuesOptions()
	if len(options.platform.Shells) != 4 {
		t.Fatalf("managed shells = %#v, want code and NGINX install/uninstall jobs", options.platform.Shells)
	}
	want := []struct {
		title string
		type_ string
		image string
	}{
		{title: traditionCodeInstallJobTitle, type_: "pre-install,pre-upgrade", image: pluginInstallerImage},
		{title: traditionCodeUninstallJobTitle, type_: internalPostDeleteShellType, image: managedCodeInstallShellImage},
		{title: traditionNginxVhostJobTitle, type_: "pre-install,pre-upgrade", image: managedCodeInstallShellImage},
		{title: traditionNginxVhostUninstallJobTitle, type_: internalPostDeleteShellType, image: managedCodeInstallShellImage},
	}
	for index, expected := range want {
		got := options.platform.Shells[index]
		if got.Title != expected.title || got.Type != expected.type_ || got.Image != expected.image {
			t.Fatalf("shell %d = %#v, want title=%q type=%q", index, got, expected.title, expected.type_)
		}
	}
	for _, expected := range []string{"tradition-code.XXXXXX", "w7-tradition-plugin app update"} {
		if !strings.Contains(options.platform.Shells[0].Shell, expected) {
			t.Fatalf("code install shell does not contain %q: %s", expected, options.platform.Shells[0].Shell)
		}
	}
	if !strings.Contains(options.platform.Shells[0].Shell, `${TRADITION_PLUGIN_POLICY:-}`) ||
		!strings.Contains(options.platform.Shells[0].Shell, `policy_base64='eyJwbGF0Zm9ybSI6eyJ0cmFkaXRpb24iOnsicGx1Z2lucyI6W119fX0='`) ||
		!strings.Contains(options.platform.Shells[0].Shell, `echo -n "$policy_base64" | base64 -d > "$policy_file"`) {
		t.Fatalf("traditional application update must decode the Base64 priority policy: %s", options.platform.Shells[0].Shell)
	}
	if !strings.Contains(options.platform.Shells[1].Shell, `rm -rf -- "$plugin_state_dir"`) {
		t.Fatalf("traditional application uninstall must remove its OCI state: %s", options.platform.Shells[1].Shell)
	}
	if !strings.Contains(options.platform.Shells[2].Shell, "nginxVhostTemplate") {
		t.Fatalf("NGINX shell does not render the configured template: %s", options.platform.Shells[2].Shell)
	}
}

func TestApplyTraditionPluginStateVolumeMountUsesFunctionalSubPaths(t *testing.T) {
	installContainer := map[string]interface{}{
		"volumeMounts": []v1.VolumeMount{{
			Name: traditionStorageVolumeName, MountPath: "/www/wwwroot", SubPath: "www/{{ .Release.Name }}/wwwroot",
		}},
	}
	uninstallContainer := map[string]interface{}{}
	unrelatedContainer := map[string]interface{}{}
	values := map[string]interface{}{
		"jobs": []map[string]interface{}{
			{"title": traditionCodeInstallJobTitle, "container": installContainer},
			{"title": traditionCodeUninstallJobTitle, "container": uninstallContainer},
			{"title": "unrelated", "container": unrelatedContainer},
		},
	}

	applyTraditionPluginStateVolumeMount(values)

	mounts := installContainer["volumeMounts"].([]v1.VolumeMount)
	if len(mounts) != 2 || mounts[1].Name != traditionStorageVolumeName ||
		mounts[1].MountPath != pluginInstallerDataMount ||
		mounts[1].SubPath != `www/{{ .Release.Name }}/server/tradition-plugin` {
		t.Fatalf("traditional application update mounts = %#v", mounts)
	}
	uninstallMounts := uninstallContainer["volumeMounts"].([]v1.VolumeMount)
	if len(uninstallMounts) != 1 || uninstallMounts[0].Name != traditionStorageVolumeName ||
		uninstallMounts[0].MountPath != pluginInstallerDataMount ||
		uninstallMounts[0].SubPath != `www/{{ .Release.Name }}/server/tradition-plugin` {
		t.Fatalf("traditional application uninstall mounts = %#v", uninstallMounts)
	}
	if _, ok := unrelatedContainer["volumeMounts"]; ok {
		t.Fatalf("unrelated job must not receive plugin installer storage: %#v", unrelatedContainer)
	}
}

func TestTraditionHelmValuesPreserveEditorIngress(t *testing.T) {
	ingresses := []commonlogic.Ingress{{
		Name: "root",
		Routes: []commonlogic.IngressRoute{{
			Path:    "/",
			Backend: commonlogic.IngressBackend{Name: "w7-traditiontool", Port: 8080},
		}},
	}}
	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{Type: commonlogic.TraditionApp},
		Platform:    commonlogic.Platform{Ingress: ingresses},
	}
	options := NewHelmPack(manifest, nil, t.TempDir(), "0.1.0", false, "").traditionAppHelmValuesOptions()
	if !reflect.DeepEqual(options.platform.Ingress, ingresses) {
		t.Fatalf("editor ingress was rewritten: got %#v, want %#v", options.platform.Ingress, ingresses)
	}
}

func TestApplyTraditionToolJobVolumeMountsUsesIsolatedSiteManagerPath(t *testing.T) {
	installContainer := map[string]interface{}{"workingDir": traditionApplicationWorkingDir}
	uninstallContainer := map[string]interface{}{"workingDir": traditionApplicationWorkingDir}
	unrelatedContainer := map[string]interface{}{}
	values := map[string]interface{}{
		"jobs": []map[string]interface{}{
			{"title": traditionNginxVhostJobTitle, "container": installContainer},
			{"title": traditionNginxVhostUninstallJobTitle, "container": uninstallContainer},
			{"title": "unrelated", "container": unrelatedContainer},
		},
	}
	applyTraditionToolJobVolumeMounts(values)
	for _, container := range []map[string]interface{}{installContainer, uninstallContainer} {
		mounts := container["volumeMounts"].([]v1.VolumeMount)
		if mount := mounts[0]; mount.Name != traditionStorageVolumeName ||
			mount.MountPath != "/www/server/nginx" || mount.SubPath != `www/{{ .Release.Name }}/server/nginx` {
			t.Fatalf("NGINX job mount = %#v", mount)
		}
		if _, ok := container["workingDir"]; ok {
			t.Fatalf("NGINX job must not use application workingDir: %#v", container)
		}
	}
	for _, container := range []map[string]interface{}{installContainer, uninstallContainer} {
		if len(container["volumeMounts"].([]v1.VolumeMount)) != 1 {
			t.Fatal("NGINX hooks must only mount the current domain")
		}
	}
	if _, ok := unrelatedContainer["volumeMounts"]; ok {
		t.Fatalf("unrelated job must not receive NGINX storage: %#v", unrelatedContainer)
	}
}

func TestTraditionNginxVhostJobUsesFixedSiteManagerStorage(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	oldConfig := facade.Config
	config := viper.New()
	config.Set("setting.depot.external_domain", "zpk.example.com")
	config.Set("setting.secret", "test-secret")
	facade.Config = config
	t.Cleanup(func() { facade.Config = oldConfig })

	nginxTemplate := "server { root {ROOT_DIR}; fastcgi_pass {K8S_DOMAIN}:9000; fastcgi_param SCRIPT_FILENAME /www/wwwroot/index.php; }"
	storageVolume := func() v1.Volume {
		return v1.Volume{Name: traditionStorageVolumeName, VolumeSource: v1.VolumeSource{
			PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{},
		}}
	}
	parent := commonlogic.Manifest{
		Application: commonlogic.Application{
			Identifie: "php-env",
			Version:   "1.0.0",
			Type:      commonlogic.TraditionApp,
			Annotation: map[string]interface{}{
				"w7panel.com/nginx_vhost_template": nginxTemplate,
				"w7panel.com/nginx-gateway":        "true",
			},
		},
		Source: commonlogic.Source{Type: "zip", Url: "file://application.zip"},
		Platform: commonlogic.Platform{
			Workload:     commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			ContainerV2s: []commonlogic.ContainerV2{{Name: "php", Image: "php:8.3"}},
			StartParams:  []commonlogic.StartParams{{Name: "DOMAIN_URL", ValuesText: "demo.example.test"}},
			Volumes:      []v1.Volume{storageVolume()},
		},
	}
	child := &commonlogic.Manifest{
		Application: commonlogic.Application{Identifie: "w7-traditiontool"},
		Platform: commonlogic.Platform{
			Workload:     commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			ContainerV2s: []commonlogic.ContainerV2{{Name: "nginx", Image: "nginx:alpine"}},
			Volumes:      []v1.Volume{storageVolume()},
		},
	}

	outputDir := t.TempDir()
	loaded := loadTraditionFixture(t, parent)
	if len(loaded.Application.Annotation) != 0 || loaded.Platform.Tradition.NginxGateway == nil || !*loaded.Platform.Tradition.NginxGateway {
		t.Fatalf("gateway settings were not moved to platform.tradition: %#v", loaded.Platform.Tradition)
	}
	if err := PackManifestToHelm(loaded, []*commonlogic.Manifest{child}, outputDir, false, ""); err != nil {
		t.Fatal(err)
	}
	chartDir := filepath.Join(outputDir, parent.Application.Identifie)
	parentValues, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var values struct {
		Tradition struct {
			Site struct {
				NginxVhostTemplate string `json:"nginxVhostTemplate"`
			} `json:"site"`
		} `json:"tradition"`
	}
	if err := yaml.Unmarshal(parentValues, &values); err != nil {
		t.Fatal(err)
	}
	if values.Tradition.Site.NginxVhostTemplate != nginxTemplate || strings.Contains(string(parentValues), "nginx_vhost_template") || strings.Contains(string(parentValues), "nginx-gateway") {
		t.Fatalf("NGINX settings must use tradition.site: %s", parentValues)
	}
	for _, expected := range []string{
		"title: " + traditionCodeUninstallJobTitle,
		"title: " + traditionNginxVhostJobTitle,
		"title: " + traditionNginxVhostUninstallJobTitle,
		"type: post-delete",
		"mountPath: /www/server/nginx",
		"subPath: www/{{ .Release.Name }}/server/nginx",
	} {
		if !strings.Contains(string(parentValues), expected) {
			t.Fatalf("parent NGINX Job values do not contain %q:\n%s", expected, parentValues)
		}
	}
	childValues, err := os.ReadFile(filepath.Join(chartDir, "charts", child.Application.Identifie, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(childValues), "tradition-tool-restart-revision") || len(child.Application.Annotation) != 0 {
		t.Fatalf("tool revision must be generated only on the workload Pod: %s", childValues)
	}
	if strings.Contains(string(childValues), traditionNginxVhostJobTitle) {
		t.Fatalf("NGINX configuration Job must keep the parent value context:\n%s", childValues)
	}

	rendered, err := exec.Command("helm", "template", "php-env-instance", chartDir,
		"--set-string", "DOMAIN_URL=site.example.test",
		"--set", "TRADITION_PLUGIN_POLICY=eyJwbGF0Zm9ybSI6eyJ0cmFkaXRpb24iOnsicGx1Z2lucyI6W119fX0=").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	renderedContent := string(rendered)
	if strings.Count(renderedContent, "app.w7panel.com/tradition-tool-restart-revision:") != 1 || !strings.Contains(renderedContent, `app.w7panel.com/tradition-tool-restart-revision: "1"`) {
		t.Fatalf("expected a single tool restart revision on the generated Pod: %s", renderedContent)
	}
	expectedConfig := "server { root /www/wwwroot; fastcgi_pass php-env-instance.default.svc.cluster.local:9000; fastcgi_param SCRIPT_FILENAME /www/wwwroot/index.php; }"
	for _, expected := range []string{
		`rm -rf -- \"$code_install_path\"`,
		`nginx_vhost_file=\"php-env-instance.conf\"`,
		base64.StdEncoding.EncodeToString([]byte(expectedConfig)),
		`rm -f -- \"/www/server/nginx/conf.d/$nginx_vhost_file\"`,
		"mountPath: /www/server/nginx",
		"subPath: www/php-env-instance/server/nginx",
	} {
		if !strings.Contains(renderedContent, expected) {
			t.Fatalf("rendered NGINX Job does not contain %q:\n%s", expected, renderedContent)
		}
	}
	for _, document := range strings.Split(renderedContent, "\n---") {
		var job batchv1.Job
		if err := yaml.Unmarshal([]byte(document), &job); err != nil {
			t.Fatal(err)
		}
		if job.Kind != "Job" {
			continue
		}
		for _, container := range job.Spec.Template.Spec.Containers {
			if len(container.Args) != 1 || !strings.Contains(container.Args[0], "nginx_vhost_file=") {
				continue
			}
			if mount := container.VolumeMounts[0]; mount.SubPath != "www/php-env-instance/server/nginx" || mount.MountPath != "/www/server/nginx" {
				t.Fatalf("rendered NGINX hook is not scoped: %#v", mount)
			}
		}
	}
	testTraditionNginxVhostFileLifecycle(t, renderedContent, expectedConfig)

	multiDomainOutput, err := exec.Command("helm", "template", "php-env-instance", chartDir,
		"--set-string", `DOMAIN_URL=site.example.test\,alias.example.test`).CombinedOutput()
	if err != nil {
		t.Fatalf("comma-separated DOMAIN_URL must remain supported: err=%v\n%s", err, multiDomainOutput)
	}
	multiDomainConfig := "server { root /www/wwwroot; fastcgi_pass php-env-instance.default.svc.cluster.local:9000; fastcgi_param SCRIPT_FILENAME /www/wwwroot/index.php; }"
	if !strings.Contains(string(multiDomainOutput), base64.StdEncoding.EncodeToString([]byte(multiDomainConfig))) {
		t.Fatalf("comma-separated DOMAIN_URL must keep the first domain as the site directory:\n%s", multiDomainOutput)
	}
}

// Execute the actual rendered hook against isolated storage, including legacy
// files without a baseline or an annotation from tradition-tool.
func testTraditionNginxVhostFileLifecycle(t *testing.T, rendered, expectedConfig string) {
	t.Helper()
	var script, uninstallScript string
	for _, document := range strings.Split(rendered, "\n---") {
		var job batchv1.Job
		if err := yaml.Unmarshal([]byte(document), &job); err != nil {
			t.Fatal(err)
		}
		if job.Kind != "Job" {
			continue
		}
		for _, container := range job.Spec.Template.Spec.Containers {
			if len(container.Args) == 1 && strings.Contains(container.Args[0], "nginx_vhost_config_b64=") {
				script = container.Args[0]
			}
			if len(container.Args) == 1 && strings.Contains(container.Args[0], `rm -f -- "/www/server/nginx/conf.d/$nginx_vhost_file"`) {
				uninstallScript = container.Args[0]
			}
		}
	}
	if script == "" || uninstallScript == "" {
		t.Fatal("rendered NGINX vhost initialization or uninstall hook not found")
	}
	for _, tc := range []struct {
		name        string
		exists      bool
		content     string
		previous    string
		hasTemplate bool
		preserve    bool
	}{
		{name: "missing configuration is generated"},
		{name: "unchanged configuration follows upgrades", exists: true, content: expectedConfig, previous: expectedConfig, hasTemplate: true},
		{name: "blank lines and CRLF do not prevent upgrades", exists: true, content: "\r\nserver {\r\n \t\r\n    listen 80;\r\n}\r\n\r\n", previous: "server {\n    listen 80;\n}\n", hasTemplate: true},
		{name: "quotes in comments do not affect blank line comparison", exists: true, content: "# user's comment\n \t\nserver { listen 80; }\n", previous: "# user's comment\nserver { listen 80; }\n", hasTemplate: true},
		{name: "user configuration is preserved", exists: true, content: "# user configuration\nserver { listen 8080; }\n", previous: expectedConfig, hasTemplate: true, preserve: true},
		{name: "empty configuration is preserved", exists: true, previous: expectedConfig, hasTemplate: true, preserve: true},
		{name: "legacy configuration without baseline is preserved", exists: true, content: "server { listen 8080; }\n", preserve: true},
		{name: "nonblank whitespace is preserved", exists: true, content: "server {\n     listen 80;\n}\n", previous: "server {\n    listen 80;\n}\n", hasTemplate: true, preserve: true},
		{name: "whitespace inside arguments is preserved", exists: true, content: "server { return 200 \"a  b\"; }\n", previous: "server { return 200 \"a b\"; }\n", hasTemplate: true, preserve: true},
		{name: "blank lines inside double quotes are preserved", exists: true, content: "server { return 200 \"a\n\nb\"; }\n", previous: "server { return 200 \"a\nb\"; }\n", hasTemplate: true, preserve: true},
		{name: "blank lines inside single quotes are preserved", exists: true, content: "server { return 200 'a\n\nb'; }\n", previous: "server { return 200 'a\nb'; }\n", hasTemplate: true, preserve: true},
		{name: "escaped quotes and hash inside quotes are preserved", exists: true, content: "server { return 200 \"a\\\"#\n\nb\"; }\n", previous: "server { return 200 \"a\\\"#\nb\"; }\n", hasTemplate: true, preserve: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nginxDir := t.TempDir()
			configDir := filepath.Join(nginxDir, "conf.d")
			if err := os.MkdirAll(configDir, 0755); err != nil {
				t.Fatal(err)
			}
			configFile := filepath.Join(configDir, "php-env-instance.conf")
			if tc.exists {
				if err := os.WriteFile(configFile, []byte(tc.content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			templateDir := filepath.Join(nginxDir, "template-configs")
			if err := os.MkdirAll(templateDir, 0755); err != nil {
				t.Fatal(err)
			}
			templateFile := filepath.Join(templateDir, "php-env-instance.conf")
			if tc.hasTemplate {
				if err := os.WriteFile(templateFile, []byte(tc.previous), 0600); err != nil {
					t.Fatal(err)
				}
			}
			isolatedScript := strings.ReplaceAll(script, "/www/server/nginx", nginxDir)
			if output, err := exec.Command("/bin/sh", "-c", isolatedScript).CombinedOutput(); err != nil {
				t.Fatalf("execute NGINX hook: %v\n%s", err, output)
			}
			got, err := os.ReadFile(configFile)
			if err != nil {
				t.Fatal(err)
			}
			want := expectedConfig
			if tc.preserve {
				want = tc.content
			}
			if string(got) != want {
				t.Fatalf("NGINX configuration = %q, want %q", got, want)
			}
			latest, err := os.ReadFile(templateFile)
			if err != nil || string(latest) != expectedConfig {
				t.Fatalf("latest NGINX template = %q, want %q: %v", latest, expectedConfig, err)
			}
			// A second upgrade follows the previous template only when the live file matches.
			newConfig := expectedConfig + "\n# new application template\n"
			upgradedScript := strings.ReplaceAll(isolatedScript, base64.StdEncoding.EncodeToString([]byte(expectedConfig)), base64.StdEncoding.EncodeToString([]byte(newConfig)))
			if output, err := exec.Command("/bin/sh", "-c", upgradedScript).CombinedOutput(); err != nil {
				t.Fatalf("execute upgraded NGINX hook: %v\n%s", err, output)
			}
			latest, err = os.ReadFile(templateFile)
			if err != nil || string(latest) != newConfig {
				t.Fatalf("upgraded NGINX template = %q, want %q: %v", latest, newConfig, err)
			}
			got, err = os.ReadFile(configFile)
			if !tc.preserve {
				want = newConfig
			}
			if err != nil || string(got) != want {
				t.Fatalf("upgraded live NGINX configuration = %q, want %q: %v", got, want, err)
			}
			otherFile := filepath.Join(templateDir, "other.example.test.conf")
			if err := os.WriteFile(otherFile, []byte("other application"), 0600); err != nil {
				t.Fatal(err)
			}
			isolatedUninstall := strings.ReplaceAll(uninstallScript, "/www/server/nginx", nginxDir)
			if output, err := exec.Command("/bin/sh", "-c", isolatedUninstall).CombinedOutput(); err != nil {
				t.Fatalf("execute NGINX uninstall hook: %v\n%s", err, output)
			}
			for _, removed := range []string{configFile, templateFile} {
				if _, err := os.Stat(removed); !os.IsNotExist(err) {
					t.Fatalf("uninstall did not remove %s: %v", removed, err)
				}
			}
			if _, err := os.Stat(otherFile); err != nil {
				t.Fatalf("uninstall affected another application's template: %v", err)
			}
		})
	}
	for _, command := range []string{"awk", "cmp"} {
		t.Run(command+" failure keeps live configuration and previous template", func(t *testing.T) {
			nginxDir := t.TempDir()
			configFile := filepath.Join(nginxDir, "conf.d", "php-env-instance.conf")
			templateFile := filepath.Join(nginxDir, "template-configs", "php-env-instance.conf")
			for _, file := range []string{configFile, templateFile} {
				if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte("old template"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			isolatedScript := command + "() { return 2; }\n" + strings.ReplaceAll(script, "/www/server/nginx", nginxDir)
			if output, err := exec.Command("/bin/sh", "-c", isolatedScript).CombinedOutput(); err == nil {
				t.Fatalf("expected %s failure, got success: %s", command, output)
			}
			for _, file := range []string{configFile, templateFile} {
				got, err := os.ReadFile(file)
				if err != nil || string(got) != "old template" {
					t.Fatalf("failed comparison changed %s: %q: %v", file, got, err)
				}
			}
		})
	}
}
