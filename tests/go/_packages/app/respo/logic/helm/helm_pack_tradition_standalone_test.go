package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	v1 "k8s.io/api/core/v1"
)

func TestTraditionAppHelmValuesPreserveEditorStorage(t *testing.T) {
	platform := commonlogic.Platform{
		Volumes: []v1.Volume{{
			Name: "data", VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{ClaimName: "environment-data"}},
		}, {
			Name: traditionStorageVolumeName, VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{ClaimName: "w7-sitemanager-site-manager"}},
		}},
		ContainerV2s: []commonlogic.ContainerV2{{Name: "runtime", VolumeMounts: []v1.VolumeMount{{
			Name: traditionStorageVolumeName, MountPath: "/www/wwwroot", SubPath: `www/{{ .Release.Name }}/wwwroot`,
		}}}},
	}
	packer := NewHelmPack(commonlogic.Manifest{Platform: platform}, nil, t.TempDir(), "0.1.0", false, "")
	got := packer.traditionAppHelmValuesOptions().platform
	if len(got.Volumes) != 2 || got.Volumes[0].PersistentVolumeClaim.ClaimName != "environment-data" {
		t.Fatalf("editor storage must be preserved: %#v", got.Volumes)
	}
	if got.Volumes[1].Name != traditionStorageVolumeName || got.Volumes[1].PersistentVolumeClaim == nil ||
		got.Volumes[1].PersistentVolumeClaim.ClaimName != "w7-sitemanager-site-manager" {
		t.Fatalf("site storage PVC was not preserved: %#v", got.Volumes)
	}
	mounts := got.ContainerV2s[0].VolumeMounts
	if len(mounts) != 1 || mounts[0].Name != "site-storage" ||
		mounts[0].MountPath != "/www/wwwroot" || mounts[0].SubPath != `www/{{ .Release.Name }}/wwwroot` {
		t.Fatalf("site storage mount was not preserved: %#v", mounts)
	}
	if got.ContainerV2s[0].WorkingDir != traditionApplicationWorkingDir {
		t.Fatalf("traditional application workingDir = %q", got.ContainerV2s[0].WorkingDir)
	}
}

func TestPackTraditionAsStandaloneApplication(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	oldConfig := facade.Config
	config := viper.New()
	config.Set("setting.depot.external_domain", "zpk.example.com")
	facade.Config = config
	t.Cleanup(func() { facade.Config = oldConfig })

	manifest := commonlogic.Manifest{
		Application: commonlogic.Application{
			Name:         "PHP",
			Identifie:    "php-env",
			Version:      "1.0.0",
			Type:         commonlogic.TraditionApp,
			RegisterSite: true,
		},
		Platform: commonlogic.Platform{
			BaseInfo: commonlogic.BaseInfo{Name: "PHP", Identifie: "php-env"},
			Workload: commonlogic.Workload{Type: commonlogic.K8sWorkloadTypeDeployment},
			ContainerV2s: []commonlogic.ContainerV2{{
				Name: "php", Image: "php:{version}-fpm", Command: []string{"php-fpm", "-F"},
				VolumeMounts: []v1.VolumeMount{{
					Name:      traditionStorageVolumeName,
					MountPath: "/www/wwwroot",
					SubPath:   "www/{{ .Release.Name }}/wwwroot",
				}},
			}},
			StartParams: []commonlogic.StartParams{{
				Name: "IMAGE_VERSION", Title: "环境版本", Type: "select", Required: true, ValuesText: "8.2|8.3",
			}, {
				Name: "DOMAIN_URL", Title: "站点域名", Required: true, ValuesText: "demo.example.test",
			}},
			Volumes: []v1.Volume{{
				Name: traditionStorageVolumeName,
				VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{
					ClaimName: "w7-sitemanager-site-manager",
				}},
			}},
		},
		Source: commonlogic.Source{Type: "zip", Url: "file://environment.zip"},
	}

	packer := NewHelmPack(manifest, nil, t.TempDir(), "0.1.0", false, "")
	traditionPlatform := withTraditionAppImages(manifest.Platform)
	image := packer.getImageValues(traditionPlatform.ContainerV2s[0])
	if image["repository"] != "php" || image["tag"] != "{{ .Values.IMAGE_VERSION }}-fpm" {
		t.Fatalf("unexpected environment image values: %#v", image)
	}
	if !shouldGenerateRegisterSite(manifest) {
		t.Fatal("standalone environment with registerSite enabled must generate site registration")
	}
	manifest.Platform.Shells = []commonlogic.Shell{{Type: "pre-install", Shell: "echo custom"}}
	packer.Manifest.Platform.Shells = manifest.Platform.Shells
	jobs := packer.buildShellJobValues(packer.Manifest.Platform.Shells)
	if len(jobs) != 1 {
		t.Fatalf("environment jobs = %#v", jobs)
	}
	if jobs[0]["weight"] != -7 {
		t.Fatalf("environment pre-install job must run before managed package installation: %#v", jobs[0])
	}
	jobContainer := packer.getShellJobContainerValues(manifest.Platform, "")
	if jobContainer["name"] != "php" {
		t.Fatalf("environment job must use the application container: %#v", jobContainer)
	}
	templateDir := t.TempDir()
	if err := packer.generateRegisterSiteJobTemplate(templateDir, manifest); err != nil {
		t.Fatalf("generateRegisterSiteJobTemplate() error = %v", err)
	}
	content, err := os.ReadFile(filepath.Join(templateDir, "site-register-site.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "kind: Site") {
		t.Fatalf("unexpected site registration template:\n%s", content)
	}

	outputDir := t.TempDir()
	// Site registration sidecars are fetched remotely; they are unrelated to
	// the environment workload scheduling contract covered by this render.
	manifest.Application.RegisterSite = false
	if err := PackManifestToHelm(manifest, nil, outputDir, false, ""); err != nil {
		t.Fatalf("PackManifestToHelm() error = %v", err)
	}
	chartDir := filepath.Join(outputDir, manifest.Application.Identifie)
	if _, err := os.Stat(filepath.Join(chartDir, "templates", "root-ingress.yaml")); !os.IsNotExist(err) {
		t.Fatalf("environment app must not generate the standard application ingress: %v", err)
	}
	shellTemplate, err := os.ReadFile(filepath.Join(chartDir, "templates", "shell-job.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"helm.sh/hook: {{ $job.type }}",
		"helm.sh/hook-weight: \"{{ $job.weight }}\"",
	} {
		if !strings.Contains(string(shellTemplate), expected) {
			t.Fatalf("shell job template does not contain %q:\n%s", expected, shellTemplate)
		}
	}
	valuesContent, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(valuesContent), `mktemp -d /tmp/tradition-code.XXXXXX`) {
		t.Fatalf("traditional code installer does not use the expected temporary path:\n%s", valuesContent)
	}
	if strings.Contains(string(valuesContent), "tradition-code.XXXXXX.zip") {
		t.Fatalf("traditional code installer uses a BusyBox-incompatible mktemp template:\n%s", valuesContent)
	}
	if !strings.Contains(string(valuesContent), `code_install_path="/www/wwwroot"`) {
		t.Fatalf("traditional code must be extracted at the release subPath mount root:\n%s", valuesContent)
	}
	if !strings.Contains(string(valuesContent), `echo -n "$policy_base64" | base64 -d > "$policy_file"`) ||
		strings.Contains(string(valuesContent), `printf 's' "$policy_base64"`) {
		t.Fatalf("traditional code installer must preserve the Base64 decode command in values.yaml:\n%s", valuesContent)
	}
	rendered, err := exec.Command("helm", "template", "php-env", chartDir,
		"--set-string", "IMAGE_VERSION=8.3").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template failed: %v\n%s", err, rendered)
	}
	renderedContent := string(rendered)
	for _, expected := range []string{
		"claimName: \"w7-sitemanager-site-manager\"",
		"mountPath: /www/wwwroot",
		`workingDir: "/www/wwwroot"`,
		"subPath: www/php-env/wwwroot",
		"subPath: www/php-env/server/tradition-plugin",
	} {
		if strings.Count(renderedContent, expected) < 2 {
			t.Fatalf("environment workload and job must both contain %q:\n%s", expected, renderedContent)
		}
	}
	if !strings.Contains(renderedContent, "name: DOMAIN_URL") ||
		!strings.Contains(renderedContent, `name: "DOMAIN_URL"`) {
		t.Fatalf("environment workload and job must both contain DOMAIN_URL:\n%s", renderedContent)
	}
	if !strings.Contains(renderedContent, `echo -n \"$policy_base64\" | base64 -d > \"$policy_file\"`) ||
		strings.Contains(renderedContent, `printf 's' "$policy_base64"`) {
		t.Fatalf("rendered traditional code installer has an invalid Base64 decode command:\n%s", renderedContent)
	}
	rendered, err = exec.Command("helm", "template", "php-env", chartDir,
		"--set-string", "IMAGE_VERSION=8.3", "--set-string", "DOMAIN_URL=test.example.test").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template with site path failed: %v\n%s", err, rendered)
	}
	if !strings.Contains(string(rendered), "subPath: www/php-env/wwwroot") {
		t.Fatalf("site release must map to its isolated PVC subPath:\n%s", rendered)
	}
}
