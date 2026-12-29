package helm

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/function"
	"github.com/w7panel/w7panel-zpk/common/logic"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

var compatibilityLines = regexp.MustCompile(`(?m)^(?:        w7[.]cc/identifie| {4,8}w7[.]cc/(?:group-name|manifest-type)): .*\n`)

func TestDynamicPackageLegacyAppAttributes(t *testing.T) {
	root, child := contractManifest(), contractManifest()
	root.Application.ClusterPrivileged = true
	child.Application.Identifie = "worker"
	child.Platform.BaseInfo.Identifie = "worker"
	manifests := []*logic.Manifest{&root, &child}
	tmp := t.TempDir()
	if err := PackManifestToHelm(root, manifests, tmp, false, ""); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(tmp, root.Application.Identifie)
	accountPath := filepath.Join("templates", "serviceaccount.yaml")
	account, err := os.ReadFile(filepath.Join(dir, accountPath))
	if err != nil || !bytes.Contains(account, []byte(`w7panel.com/restrict-resources: "true"`)) || bytes.Contains(account, []byte("founder")) {
		t.Fatalf("unexpected ServiceAccount restrictions: %v", err)
	}
	archive := filepath.Join(tmp, "legacy.tgz")
	if err := function.ZipHelmChart(dir, archive); err != nil {
		t.Fatal(err)
	}
	clean, err := BuildDynamicHelmPackage(archive, WithResourceMetadataMigration(root, manifests))
	if err != nil || clean == archive {
		t.Fatalf("missing clean package cache: %s %v", clean, err)
	}
	if again, err := BuildDynamicHelmPackage(archive, WithResourceMetadataMigration(root, manifests)); err != nil || again != clean {
		t.Fatalf("clean package cache miss: %s %v", again, err)
	}
	cleanDir := t.TempDir()
	if err := function.UnzipHelmPackage(clean, cleanDir); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"", "charts/worker"} {
		path := filepath.Join(dir, sub, "values.yaml")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		assertFileContent(t, filepath.Join(cleanDir, sub, "values.yaml"), raw)
		var values map[string]interface{}
		legacyValues := bytes.ReplaceAll(raw, []byte("key: w7panel.com/"), []byte("key: w7.cc/"))
		if bytes.Equal(raw, legacyValues) {
			t.Fatal("expected generated job affinity")
		}
		if err = yaml.Unmarshal(legacyValues, &values); err != nil {
			t.Fatal(err)
		}
		template := filepath.Join(dir, sub, "templates", "workload.yaml")
		data, err := os.ReadFile(template)
		if err != nil {
			t.Fatal(err)
		}
		// Emulate the historical template which copied values.annotations
		// directly. The modern helper would hide a broken download migration.
		data = bytes.Replace(data, []byte(`include "w7panel.podAnnotations" $rootCtx | fromYaml`), []byte(`merge (deepCopy ($rootCtx.Values.annotations | default dict)) ($rootCtx.Values.podAnnotations | default dict)`), 1)
		data = compatibilityLines.ReplaceAll(data, nil)
		data = bytes.ReplaceAll(data, []byte("addon.w7panel.com/tradition-runtime-config:"), []byte("w7.cc/tradition-runtime-config:"))
		for _, name := range []string{"group-name", "identifie"} {
			data = bytes.ReplaceAll(data, []byte("w7panel.com/"+name+":"), []byte("w7.cc/"+name+":"))
		}
		data = bytes.Replace(data, []byte("    w7panel.com/title:"), []byte("    w7.cc/group-name: {{ .Release.Name }}\n    w7.cc.app/title:"), 1)
		if err = os.WriteFile(template, data, 0600); err != nil {
			t.Fatal(err)
		}
		values["ingress"] = map[string]any{"example": map[string]any{"annotations": map[string]string{"w7.cc/require-https": "true", "w7panel.com/tls-route": "passthrough", "w7.cc/dns-profile": "keep", "w7.cc/ssl-redirect": "false", "addon.w7panel.com/ssl-redirect": "true", "higress.io/ssl-redirect": "true"}}}
		values["podAnnotations"] = map[string]string{"w7panel.com/core-app": "true", "w7panel.com/deny-delete": "true", "example.org/native": "001", "w7.cc/official-app": "custom", "w7.cc/root-ca-bundle-image": "custom"}
		values["annotations"] = map[string]string{
			"app.w7panel.com/extra": "001", "addon.w7panel.com/extra": "no", "w7panel.com/skip-appgroup-scheduling": "true",
			"w7.cc/inject-root-ca": "true", "w7.cc/image_version": "001", "w7.cc/title": "user-defined", "example.org/value": "w7.cc/title",
			"w7.cc/core-app": "true", "w7.cc/deny-delete": "true", "w7.cc/official-app": "true", "w7.cc/parent": "suite", "example.org/custom": "001",
			"w7.cc/lxcfs": "true", "w7.cc/create-pod": "false", "w7.cc/system-reboot-restore": "true",
		}
		if err = writeYAMLFile(path, values); err != nil {
			t.Fatal(err)
		}
	}
	if err := function.ZipHelmChart(dir, archive); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	legacy := contractObjectsOfKind(renderContractChart(t, archive, nil), "Deployment")
	if len(legacy) != 2 {
		t.Fatalf("expected two workloads, got %d", len(legacy))
	}
	for _, obj := range legacy {
		attrs, _, _ := unstructured.NestedStringMap(obj.Object, "spec", "template", "metadata", "annotations")
		if attrs["w7.cc/deny-delete"] != "true" {
			t.Fatalf("fixture has no legacy annotations: %v", attrs)
		}
	}
	download, err := BuildDynamicHelmPackage(archive, WithResourceMetadataMigration(root, manifests))
	if err != nil || download == archive {
		t.Fatalf("missing dynamic download: %s %v", download, err)
	}
	again, err := BuildDynamicHelmPackage(archive, WithResourceMetadataMigration(root, manifests))
	if err != nil || again != download {
		t.Fatalf("cache miss: %s %v", again, err)
	}
	after, err := os.ReadFile(archive)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("published archive changed")
	}
	converted := t.TempDir()
	if err := function.UnzipHelmPackage(download, converted); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, filepath.Join(converted, accountPath), account)
	for _, sub := range []string{"", "charts/worker"} {
		data, err := os.ReadFile(filepath.Join(converted, sub, "values.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		var values struct {
			PodAnnotations map[string]any `json:"podAnnotations"`
		}
		if err := yaml.Unmarshal(data, &values); err != nil {
			t.Fatal(err)
		}
		for key := range values.PodAnnotations {
			if appGroupOnlyAnnotation(key) {
				t.Fatalf("%s still contains %s in podAnnotations", filepath.Join(sub, "values.yaml"), key)
			}
		}
		if !bytes.Contains(data, []byte("addon.w7panel.com/tls-route: passthrough")) || !bytes.Contains(data, []byte("addon.w7panel.com/require-https:")) || !bytes.Contains(data, []byte("w7.cc/dns-profile: keep")) || bytes.Contains(data, []byte("w7.cc/ssl-redirect:")) || !bytes.Contains(data, []byte("addon.w7panel.com/ssl-redirect: \"true\"")) {
			t.Fatal("ingress annotations were not migrated")
		}
		if bytes.Contains(data, []byte("key: w7.cc/")) || !bytes.Contains(data, []byte("key: w7panel.com/group-name")) || !bytes.Contains(data, []byte("key: w7panel.com/identifie")) {
			t.Fatalf("affinity not migrated for %s", sub)
		}
	}
	objects := contractObjectsOfKind(renderContractChart(t, download, nil), "Deployment")
	if len(objects) != 2 {
		t.Fatalf("expected root and child deployments, got %d", len(objects))
	}
	for _, obj := range objects {
		attrs, _, err := unstructured.NestedStringMap(obj.Object, "spec", "template", "metadata", "annotations")
		labels, _, errLabel := unstructured.NestedStringMap(obj.Object, "spec", "template", "metadata", "labels")
		if errLabel != nil || labels["w7panel.com/group-name"] == "" || labels["w7panel.com/identifie"] == "" || labels["w7.cc/group-name"] != labels["w7panel.com/group-name"] || labels["w7.cc/identifie"] != labels["w7panel.com/identifie"] {
			t.Fatalf("incorrect Pod labels: %v", labels)
		}
		if attrs["app.w7panel.com/inject-root-ca"] != "true" || attrs["w7panel.com/image_version"] != "" || attrs["w7.cc/inject-root-ca"] != "" {
			t.Fatal("pod annotations missing")
		}
		group := obj.GetLabels()["w7panel.com/group-name"]
		if group == "" || obj.GetLabels()["w7.cc/group-name"] != group || obj.GetAnnotations()["w7panel.com/group-name"] != group || obj.GetAnnotations()["w7.cc/group-name"] != group || labels["w7panel.com/group-name"] != group {
			t.Fatalf("inconsistent Workload group: %v %v", obj.GetLabels(), obj.GetAnnotations())
		}
		if obj.GetAnnotations()["w7panel.com/title"] == "" || attrs["example.org/value"] != "" || attrs["w7.cc/title"] != "" || attrs["w7panel.com/skip-appgroup-scheduling"] != "" {
			t.Fatalf("incorrect annotation migration: %v %v", obj.GetAnnotations(), attrs)
		}
		if err != nil || attrs["example.org/custom"] != "" || attrs["app.w7panel.com/extra"] != "001" || attrs["example.org/native"] != "001" {
			t.Fatalf("lost custom annotation: %v %v", attrs, err)
		}
		if attrs["w7.cc/official-app"] != "custom" || attrs["app.w7panel.com/root-ca-bundle-image"] != "custom" ||
			attrs["app.w7panel.com/create-pod"] != "false" || attrs["app.w7panel.com/lxcfs"] != "true" {
			t.Fatalf("explicit podAnnotations changed: %v", attrs)
		}
		for _, key := range []string{"w7.cc/root-ca-bundle-image", "w7.cc/create-pod", "w7.cc/lxcfs", "app.w7panel.com/system-reboot-restore", "w7.cc/system-reboot-restore"} {
			if _, exists := attrs[key]; exists {
				t.Fatalf("unexpected Pod annotation %s: %v", key, attrs)
			}
		}
		for name := range attrs {
			if appGroupOnlyAnnotation(name) {
				t.Fatalf("unexpected Pod annotation %s", name)
			}
		}
	}
	// The same package may also need a menu transform. A no-op cleanup
	// must not discard another option's output or share its cache entry.
	seller := BuildResourceSellerHelmOptions(root.Application, "https://repo.example/contract-app")
	combined, err := BuildDynamicHelmPackage(archive, append([]DynamicHelmPackageOption{WithResourceMetadataMigration(root, manifests)}, seller...)...)
	if err != nil || combined == download {
		t.Fatalf("combined package: %q %v", combined, err)
	}
	rendered := renderContractChart(t, combined, nil)
	if len(contractObjectsOfKind(rendered, "MicroApp")) != 1 {
		t.Fatal("missing seller menu")
	}
	for _, obj := range contractObjectsOfKind(rendered, "Deployment") {
		attrs, _, _ := unstructured.NestedStringMap(obj.Object, "spec", "template", "metadata", "annotations")
		if attrs["w7.cc/deny-delete"] != "" {
			t.Fatal("old attributes in combined package")
		}
	}
	menuOnly, err := BuildDynamicHelmPackage(download, append(seller, WithResourceMetadataMigration(root, manifests))...)
	if err != nil || menuOnly == download {
		t.Fatalf("unchanged cleanup discarded menu: %s %v", menuOnly, err)
	}
	root.Platform.Helm.ChartName = "user-chart"
	childOnly, err := BuildDynamicHelmPackage(archive, WithResourceMetadataMigration(root, manifests))
	if err != nil || childOnly == download || childOnly == archive {
		t.Fatalf("child-only package: %q %v", childOnly, err)
	}
	unpacked := t.TempDir()
	if err := function.UnzipHelmPackage(childOnly, unpacked); err != nil {
		t.Fatal(err)
	}
	rootValues, err := os.ReadFile(filepath.Join(dir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, filepath.Join(unpacked, "values.yaml"), rootValues)
	childValues, err := os.ReadFile(filepath.Join(unpacked, "charts", "worker", "values.yaml"))
	if err != nil || bytes.Contains(childValues, []byte("w7.cc/deny-delete")) {
		t.Fatalf("child cleanup failed: %v", err)
	}
	child.Platform.Helm.Repository = "custom"
	if WithResourceMetadataMigration(root, manifests) != nil {
		t.Fatal("unexpected transform for user charts")
	}
}

func TestDynamicPackageGeneratedTemplateAnnotations(t *testing.T) {
	dir := t.TempDir()
	app := contractManifest().Application
	if err := writeMicroAppTemplate(dir, app, true, MicroAppPresentation{Key: "market", Mode: "singleton"}); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"microapp.yaml", "workload.yaml", "shell-job.yaml", "_helpers.tpl", "higress-gateway-plugin.yaml", "container-build-image.yaml", "main-ingress.yaml", "storage.yaml", "_w7panel-sidecars.tpl"} {
		path := filepath.Join(dir, file)
		if file != "microapp.yaml" {
			source := file + ".tpl"
			if file == "_helpers.tpl" || file == "_w7panel-sidecars.tpl" {
				source = file
			}
			if file == "main-ingress.yaml" {
				source = "ingress.yaml.tpl"
			}
			if err := writeHelmTemplateFile(dir, file, source); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if file == "shell-job.yaml" || file == "container-build-image.yaml" {
			if bytes.Count(want, []byte("w7panel.com/job-source: appgroup")) != 2 {
				t.Fatalf("%s: Job and Pod must both retain the task source label", file)
			}
		}
		current := compatibilityLines.ReplaceAll(want, nil)
		old := bytes.ReplaceAll(current, []byte("addon.w7panel.com/tls-route"), []byte("w7panel.com/tls-route"))
		for _, key := range []string{"job-source", "title", "identifie", "tradition-tool-restart-revision", "order", "version", "presentation-key", "presentation-mode", "manifest-type", "group-name", "custom-hook", "plugin-support-global", "plugin-support-rule", "tradition-runtime-config", "ingress-backends", "storage-owner", "require-https", "sidecar-"} {
			old = bytes.ReplaceAll(old, []byte("app.w7panel.com/"+key), []byte("w7.cc/"+key))
			old = bytes.ReplaceAll(old, []byte("addon.w7panel.com/"+key), []byte("w7.cc/"+key))
			old = bytes.ReplaceAll(old, []byte("w7panel.com/"+key), []byte("w7.cc/"+key))
		}
		if file == "microapp.yaml" {
			old = bytes.Replace(old, []byte("  annotations:\n"), []byte("  annotations:\n    w7.cc/version: \""+app.Version+"\"\n"), 1)
		}
		if bytes.Equal(old, want) {
			t.Fatal("no legacy fixture")
		}
		stale := bytes.ReplaceAll(want, []byte("w7.cc/group-name: "), []byte("w7.cc/group-name: stale-"))
		if file == "microapp.yaml" {
			stale = bytes.Replace(current, []byte("addon.w7panel.com/manifest-type: "), []byte("w7.cc/manifest-type: stale\n    addon.w7panel.com/manifest-type: "), 1)
		}
		for _, input := range [][]byte{old, current, stale, want} {
			if err = os.WriteFile(path, input, 0600); err != nil {
				t.Fatal(err)
			}
			if err = migrateResourceTemplate(dir, file, app.Identifie); err != nil {
				t.Fatal(err)
			}
			assertFileContent(t, path, want)
		}
	}
	path := filepath.Join(dir, "microapp.yaml")
	custom := []byte("kind: MicroApp\nmetadata:\n  annotations:\n    w7.cc/manifest-type: custom\nspec:\n  frontendUrl: /ui/microapp/" + app.Identifie + "/custom")
	if err := os.WriteFile(path, custom, 0600); err != nil {
		t.Fatal(err)
	}
	if err := migrateResourceTemplate(dir, "microapp.yaml", app.Identifie); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, path, custom)
}
