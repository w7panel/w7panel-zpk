package formula

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/w7panel/w7panel-zpk/common/logic"
)

const sysboxRootFSKey = "sysbox/rootfs-rw-layer"

// Only keys owned by the editor are reserved. In particular, an arbitrary
// plugin-* or image_* key supplied by the user is not a built-in setting.
func typeAnnotation(key string) bool {
	switch key {
	case sysboxRootFSKey, "w7.cc/system-reboot-restore", AppPrefix + "system-reboot-restore", AppPrefix + "tradition-tool-restart-revision",
		"w7panel.com/image_language", "w7panel.com/image_template", "w7panel.com/image_version", "w7panel.com/system_image_category",
		"w7panel.com/nginx_vhost_template", "w7panel.com/nginx-gateway",
		"w7.cc/plugin-enabled", "w7.cc/plugin-support-global", "w7.cc/plugin-support-rule", "w7.cc/plugin-microapp":
		return true
	}
	return false
}

func supportsTypeConfig(kind string) bool {
	switch kind {
	case logic.TraditionApp, logic.SystemImageApp, logic.CloudDesktopApp, logic.GatewayPluginApp, logic.PluginApp:
		return true
	}
	return false
}

func removeTypeAnnotations(kind string, annotations map[string]interface{}) {
	if supportsTypeConfig(kind) {
		maps.DeleteFunc(annotations, func(key string, _ interface{}) bool { return typeAnnotation(key) })
	}
}

func hasTraditionRuntime(t *logic.Tradition) bool {
	return t != nil && (t.ImageLanguage != "" || t.ImageVersions != nil ||
		t.NginxGateway != nil || t.NginxVhostTemplate != "" || t.RootFS != nil)
}

// loadManifest is the only legacy type conversion boundary. The raw version
// and its optional BaseInfo must both be available before either is filtered.
func loadManifest(m logic.Manifest, root *Formula) (*logic.Manifest, error) {
	kind := m.Application.Type
	legacy := NormalizeArtifactAnnotations(m.Application.Annotation)
	m.Platform.Ingress = normalizeIngressStrategies(m.Platform.Ingress)
	if root != nil && root.Setting != nil && root.Setting.BaseInfo != nil {
		// Keep the normalized settings on this formula without changing the source record.
		setting := *root.Setting
		base := *setting.BaseInfo
		base.Annotation = NormalizeArtifactAnnotations(base.Annotation)
		setting.BaseInfo = &base
		root.Setting = &setting
		if legacy == nil {
			legacy = map[string]interface{}{}
		}
		maps.Copy(legacy, base.Annotation)
		root.ApplyBaseInfo(&m)
	} else {
		m.Application.Annotation = legacy
		// Type conversion below still needs the original fields.
		defer removeTypeAnnotations(kind, legacy)
	}
	p := &m.Platform
	switch kind {
	case logic.TraditionApp:
		// A legacy tradition section may contain only the plugin order.
		if hasTraditionRuntime(p.Tradition) {
			return &m, nil
		}
	case logic.SystemImageApp:
		if p.SystemImage != nil {
			return &m, nil
		}
	case logic.CloudDesktopApp:
		if p.CloudDesktop != nil {
			return &m, nil
		}
	default:
		// Plugin manifests already use platform.plugin or platform.gatewayPlugin.
		return &m, nil
	}

	read := func(name string) string {
		if v := legacy["w7panel.com/"+name]; v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	var versions []string
	for _, version := range strings.Split(read("image_version"), ",") {
		if version = strings.TrimSpace(version); version != "" {
			versions = append(versions, version)
		}
	}
	var rootfs []logic.SysboxRootFS
	if raw, ok := legacy[sysboxRootFSKey]; ok {
		if err := json.Unmarshal([]byte(fmt.Sprint(raw)), &rootfs); err != nil {
			return nil, fmt.Errorf("解析旧版 %s 配置失败: %w", sysboxRootFSKey, err)
		}
	}
	if image := strings.TrimSpace(read("image_template")); image != "" {
		i := slices.IndexFunc(p.ContainerV2s, func(c logic.ContainerV2) bool { return !c.IsInitContainer })
		if i < 0 {
			p.ContainerV2s = append(slices.Clone(p.ContainerV2s), logic.ContainerV2{Name: m.Application.Identifie, Image: image})
		} else if strings.TrimSpace(p.ContainerV2s[i].Image) == "" {
			p.ContainerV2s = slices.Clone(p.ContainerV2s)
			p.ContainerV2s[i].Image = image
		}
	}
	switch m.Application.Type {
	case logic.TraditionApp:
		t := logic.Tradition{ImageLanguage: read("image_language"), ImageVersions: versions,
			NginxVhostTemplate: read("nginx_vhost_template"), RootFS: rootfs}
		if p.Tradition != nil {
			t.Plugins = p.Tradition.Plugins
		}
		if raw := read("nginx-gateway"); raw != "" {
			enabled := strings.EqualFold(strings.TrimSpace(raw), "true")
			t.NginxGateway = &enabled
		}
		if hasTraditionRuntime(&t) {
			p.Tradition = &t
		}
	case logic.SystemImageApp:
		if category := read("system_image_category"); category != "" || versions != nil || rootfs != nil {
			p.SystemImage = &logic.SystemImage{Category: category, ImageVersions: versions, RootFS: rootfs}
		}
	case logic.CloudDesktopApp:
		if versions != nil || rootfs != nil {
			p.CloudDesktop = &logic.CloudDesktop{ImageVersions: versions, RootFS: rootfs}
		}
	}
	return &m, nil
}
