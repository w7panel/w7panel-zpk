package helm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/logic"
	"go.yaml.in/yaml/v3"
)

func appGroupOnlyAnnotation(key string) bool {
	if strings.HasPrefix(key, formulalogic.AddonPrefix) {
		return true
	}
	switch key {
	case "w7panel.com/core-app", "w7panel.com/deny-delete", "w7.cc/core-app", "w7.cc/deny-delete", "w7.cc/parent":
		return true
	}
	return false
}

type annotationTarget struct {
	Identify    string
	Custom      bool
	SidecarHost bool
}

// WithResourceMetadataMigration migrates labels, annotations and related selectors
// on the download copy of the root chart and its subcharts.
// Custom Helm inputs may still have a ZPK-generated MicroApp beside their templates.
func WithResourceMetadataMigration(root logic.Manifest, manifests []*logic.Manifest) DynamicHelmPackageOption {
	targets := map[string]annotationTarget{}
	for _, manifest := range append([]*logic.Manifest{&root}, manifests...) {
		if manifest == nil {
			continue
		}
		custom := manifest.Application.Type != logic.GatewayPluginApp && (&HelmPack{Manifest: *manifest}).isHelmPackage()
		host := shouldGenerateRegisterSite(root) && manifest.Application.Type != logic.GatewayPluginApp
		if custom && !host && !shouldPackageMicroApp(*manifest) {
			continue
		}
		id := manifest.Application.Identifie
		if id == "" || id == "." || id == ".." || filepath.Base(id) != id {
			return func(*dynamicHelmPackageOptions) error { return fmt.Errorf("无效的制品 Chart 标识 %q", id) }
		}
		path := "values.yaml"
		if id != root.Application.Identifie {
			path = "charts/" + id + "/values.yaml"
		}
		targets[path] = annotationTarget{id, custom, host}
	}
	if len(targets) == 0 {
		return nil
	}
	return func(options *dynamicHelmPackageOptions) error {
		cacheValue := struct {
			Kind    string
			Targets map[string]annotationTarget
		}{"resource-metadata-v19", targets}
		return options.addTransform(cacheValue, func(chartDir string) error {
			for path, target := range targets {
				values := filepath.Join(chartDir, path)
				if err := migrateChartAnnotations(values, target); err != nil {
					return fmt.Errorf("处理 %s 的应用属性失败: %w", path, err)
				}
			}
			return nil
		})
	}
}

// Edit generated templates, application flags and affinity keys on the download copy.
// Keep scalar types from values.yaml, including numeric-looking strings.
func migrateChartAnnotations(path string, target annotationTarget) error {
	templates := filepath.Join(filepath.Dir(path), "templates")
	if target.Custom && !target.SidecarHost {
		return migrateResourceTemplate(templates, "microapp.yaml", target.Identify)
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err = yaml.Unmarshal(raw, &doc); err != nil {
		return err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	root := doc.Content[0]
	if !target.Custom {
		id := mappingField(mappingField(root, "app"), "identify")
		if id == nil || id.Value != target.Identify {
			return nil
		}
	}
	files, err := os.ReadDir(templates)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, entry := range files {
		file := entry.Name()
		if !entry.Type().IsRegular() {
			continue
		}
		if target.Custom && file != "microapp.yaml" && file != "_w7panel-sidecars.tpl" {
			continue
		}
		switch file {
		case "storage.yaml", "_w7panel-sidecars.tpl", "workload.yaml", "microapp.yaml", "shell-job.yaml", "_helpers.tpl", "container-build-image.yaml", "higress-gateway-plugin.yaml":
		default:
			if !strings.HasSuffix(file, "-ingress.yaml") {
				continue
			}
		}
		if err := migrateResourceTemplate(templates, file, target.Identify); err != nil {
			return err
		}
	}
	if refs := mappingField(root, "w7panelSidecars"); refs != nil {
		for _, ref := range refs.Content {
			chart := mappingField(ref, "chart")
			if chart == nil || !filepath.IsLocal(chart.Value) || chart.Value == "." || filepath.Base(chart.Value) != chart.Value {
				return errors.New("无效的 Sidecar Chart 标识")
			}
			if err := migrateSidecarChart(filepath.Join(filepath.Dir(path), "charts", chart.Value)); err != nil {
				return err
			}
		}
	}
	changed := false
	for _, key := range []string{"annotations", "podAnnotations"} {
		annotations := mappingField(root, key)
		changed = migratePodAnnotations(annotations, key == "annotations", target.Custom) || changed
	}
	if !target.Custom {
		changed = migrateAffinity(mappingField(mappingField(root, "affinity"), "podAffinity")) || changed
		job := mappingField(root, "job")
		for _, key := range []string{"affinity", "preferredAffinity"} {
			changed = migrateAffinity(mappingField(mappingField(job, key), "podAffinity")) || changed
		}
		if ingress := mappingField(root, "ingress"); ingress != nil && ingress.Kind == yaml.MappingNode {
			keys := []string{"deny-delete", "require-https", "ssl-redirect", "ingress-backends"}
			for j := 1; j < len(ingress.Content); j += 2 {
				annotations := mappingField(ingress.Content[j], "annotations")
				changed = renameKeys(annotations, "w7panel.com/", formulalogic.AddonPrefix, "tls-route") || changed
				changed = renameKeys(annotations, "w7.cc/", formulalogic.AddonPrefix, keys...) || changed
			}
		}
	}
	if !changed {
		return nil
	}
	return writeMetadataYAML(path, &doc)
}

func mappingField(node *yaml.Node, key string) *yaml.Node {
	if node != nil && node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				return node.Content[i+1]
			}
		}
	}
	return nil
}

// Convert aliases in place without parsing templated values. Custom Chart
// values belong to the author, except for the managed site CA.
func migratePodAnnotations(node *yaml.Node, application, custom bool) bool {
	if node == nil || node.Kind != yaml.MappingNode {
		return false
	}
	keys := []string{"inject-root-ca"}
	if !custom {
		keys = formulalogic.PodSettings
	}
	changed := renameKeys(node, "w7.cc/", formulalogic.AppPrefix, keys...)
	if custom {
		return changed
	}
	for i := len(node.Content) - 2; i >= 0; i -= 2 {
		key := node.Content[i].Value
		if (application && !formulalogic.IsPodAnnotation(key)) || appGroupOnlyAnnotation(key) {
			node.Content = slices.Delete(node.Content, i, i+2)
			changed = true
		}
	}
	return changed
}

// Rename mapping keys without converting scalar values or rewriting unrelated fields.
func renameKeys(node *yaml.Node, from, to string, names ...string) bool {
	if node == nil || node.Kind != yaml.MappingNode {
		return false
	}
	changed := false
	for i := len(node.Content) - 2; i >= 0; i -= 2 {
		name, old := strings.CutPrefix(node.Content[i].Value, from)
		if !old || !slices.Contains(names, name) {
			continue
		}
		next := to + name
		if mappingField(node, next) != nil {
			node.Content = slices.Delete(node.Content, i, i+2)
		} else {
			node.Content[i].Value = next
		}
		changed = true
	}
	return changed
}

func migrateSidecarChart(dir string) error {
	path := filepath.Join(dir, "Chart.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err = yaml.Unmarshal(raw, &doc); err != nil {
		return err
	}
	if len(doc.Content) == 0 {
		return errors.New("empty Sidecar Chart.yaml")
	}
	if !renameKeys(mappingField(doc.Content[0], "annotations"), "w7.cc/", "w7panel.com/", "sidecar-pod-annotations-template", "sidecar-job-container-template", "sidecar-host-aliases-template", "sidecar-volumes-template", "sidecar-init-template", "sidecar-container-template", "sidecar-resources-template") {
		return nil
	}
	return writeMetadataYAML(path, &doc)
}

func writeMetadataYAML(path string, doc *yaml.Node) error {
	data, err := yaml.Marshal(doc)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

// Call only on generated affinity and job affinity values.
func migrateAffinity(node *yaml.Node) bool {
	if node == nil {
		return false
	}
	changed := false
	if key := mappingField(node, "key"); key != nil && (key.Value == "w7.cc/group-name" || key.Value == "w7.cc/identifie") {
		key.Value = strings.Replace(key.Value, "w7.cc/", "w7panel.com/", 1)
		changed = true
	}
	for _, child := range node.Content {
		changed = migrateAffinity(child) || changed
	}
	return changed
}

// Only ZPK templates reach this function. Replace literal keys, never values
// supplied by users (titles, script bodies and arbitrary annotations).
func migrateResourceTemplate(dir, file, id string) error {
	path := filepath.Join(dir, file)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	text := string(data)
	if file == "microapp.yaml" && (!strings.Contains(text, "frontendUrl: /ui/microapp/"+id+"/") ||
		!strings.Contains(text, `$applicationIdentify := "`+id+`"`) || !strings.Contains(text, "kind: MicroApp\nmetadata:")) {
		return nil
	}
	if strings.HasSuffix(file, "-ingress.yaml") && !strings.HasPrefix(text, "{{- $config := .Values.ingress.") {
		return nil
	}

	// generateHelpersTpl 将安装资源函数追加到文件末尾。旧包只更新这段及对应的模板插入点。
	if file == "_helpers.tpl" && !strings.Contains(text, `"podLimits"`) {
		const start = "{{/* Resource startup values are optional application inputs, never env entries. */}}"
		if prefix, _, ok := strings.Cut(text, start); ok {
			helper, err := loadHelmTemplate("_resource-params.tpl")
			if err != nil {
				return err
			}
			text = prefix + helper
		}
	}
	if file == "workload.yaml" && strings.Contains(text, `include "common.installResourceLimits"`) && !strings.Contains(text, "$resourceLimits.podLimits") {
		const podSpec = "\n    spec:\n"
		text = strings.Replace(text, podSpec, podSpec+`      {{- with $resourceLimits.podLimits }}
      resources:
        limits: {{- toYaml . | nindent 10 }}
      {{- end }}
`, 1)
		text = strings.Replace(text, "{{- with .resources }}", "{{- with (get $resourceLimits.containers .name) }}", 1)
	}

	// 已发布的生成型 Chart 在下载副本中补齐安装任务标记。自定义 Chart 不走这里。
	const skipScheduling = `    w7panel.com/skip-appgroup-scheduling: "true"`
	if (file == "container-build-image.yaml" || file == "shell-job.yaml") && !strings.Contains(text, "\n"+skipScheduling) {
		var podStart string
		switch file {
		case "container-build-image.yaml":
			podStart = "      {{- $jobPodAnnotations := omit "
			if strings.Contains(text, "\n  annotations:\n") {
				text = strings.Replace(text, "\n  annotations:\n", "\n  annotations:\n"+skipScheduling+"\n", 1)
			} else {
				text = strings.Replace(text, "\nmetadata:\n", "\nmetadata:\n  annotations:\n"+skipScheduling+"\n", 1)
			}
		case "shell-job.yaml":
			podStart = `      {{- $podAnnotations := include "w7panel.jobPodAnnotations" `
			text = strings.Replace(text, "\n    helm.sh/hook:", "\n"+skipScheduling+"\n    helm.sh/hook:", 1)
		}
		// 仅替换已知的 Pod 注解片段，沿用打包模板，保留原有的脚本和容器配置。
		if before, rest, found := strings.Cut(text, podStart); found {
			current, err := loadHelmTemplate(file + ".tpl")
			if err != nil {
				return err
			}
			const podSpec = "\n    spec:\n"
			_, tail, hasStart := strings.Cut(current, podStart)
			annotations, _, hasEnd := strings.Cut(tail, podSpec)
			if _, after, ok := strings.Cut(rest, podSpec); ok && hasStart && hasEnd {
				text = before + podStart + annotations + podSpec + after
			}
		}
	}
	pod := file == "workload.yaml" || file == "shell-job.yaml" || file == "container-build-image.yaml"
	seen := map[string]bool{}
	var groupLabel string
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "{{-") {
			line = generatedLookups.Replace(line)
		} else if m := generatedKey.FindStringSubmatch(line); m != nil {
			indent, suffix, value := m[1], m[2], line[len(m[0]):]
			prefix := "w7panel.com/"
			if m[3] != "" {
				prefix, suffix = formulalogic.AddonPrefix, m[3]
			}
			current := indent + prefix + suffix + ":"
			// Prefer the new key even when a stale legacy value appears first.
			if seen[current] || (m[0] != current && strings.Contains("\n"+text, "\n"+current)) {
				continue
			}
			seen[current] = true
			line = current + value
			if indent == "    " && suffix == "group-name" {
				groupLabel = line
			}
			if file == "shell-job.yaml" && suffix == "custom-hook" && groupLabel != "" {
				out = append(out, groupLabel)
			}
			if suffix == "group-name" || suffix == "manifest-type" || (pod && indent == "        " && suffix == "identifie") {
				out = append(out, line)
				line = indent + "w7.cc/" + suffix + ":" + value
			}
		}
		out = append(out, line)
		// Labels identify the release. Only workloads and custom Jobs opt in to scheduling.
		if file == "workload.yaml" && line == "  annotations:" && groupLabel != "" {
			out = append(out, groupLabel, strings.Replace(groupLabel, "w7panel.com/", "w7.cc/", 1))
		}
	}
	updated := strings.Join(out, "\n")
	if updated == string(data) {
		return nil
	}
	return os.WriteFile(path, []byte(updated), 0600)
}

var generatedKey = regexp.MustCompile(
	`^((?:    ){0,2})(?:` +
		`(?:w7[.]cc(?:[.]app)?|w7panel[.]com)/(group-name|job-source|job-source-name|job-source-title|identifie|title|version|order|storage-owner)|` +
		`(?:w7[.]cc|addon[.]w7panel[.]com)/(presentation-key|manifest-type|presentation-mode|custom-hook|plugin-support-global|plugin-support-rule|tradition-runtime-config)):`,
)

var generatedLookups = strings.NewReplacer(
	`"w7.cc/tradition-tool-restart-revision"`, `"app.w7panel.com/tradition-tool-restart-revision"`,
	`"w7.cc/group-name"`, `"w7panel.com/group-name"`,
	`"w7.cc/ingress-backends must`, `"addon.w7panel.com/ingress-backends must`,
	`"w7.cc/ingress-backends"`, `"addon.w7panel.com/ingress-backends"`,
	`"w7.cc/tradition-runtime-config"`, `"addon.w7panel.com/tradition-runtime-config"`,
	`"w7.cc/require-https"`, `"addon.w7panel.com/require-https"`,
	`"w7panel.com/tls-route"`, `"addon.w7panel.com/tls-route"`,
	`"w7.cc/storage-owner"`, `"w7panel.com/storage-owner"`,
	`"w7.cc/sidecar-`, `"w7panel.com/sidecar-`,
)
