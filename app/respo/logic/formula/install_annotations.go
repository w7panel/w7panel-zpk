package formula

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/w7panel/w7panel-zpk/common/logic"
)

const (
	PanelPrefix = "w7panel.com/"
	AddonPrefix = "addon.w7panel.com/"
	AppPrefix   = "app.w7panel.com/"
)

var applicationFlags = []string{"core-app", "deny-delete"}

// PodSettings lists legacy names shared by manifest and Chart migration.
// The panel Webhook still consumes the CA, LXCFS and Pod admission settings.
var PodSettings = []string{"inject-root-ca", "root-ca-bundle-image", "lxcfs", "create-pod", "tradition-tool-restart-revision"}

// IsPodAnnotation checks an already normalized application annotation.
func IsPodAnnotation(key string) bool {
	switch key {
	case "sysbox/rootfs-rw-layer", "kubernetes.io/ingress-bandwidth", "kubernetes.io/egress-bandwidth":
		return true
	}
	return strings.HasPrefix(key, AppPrefix)
}

// InstallAnnotations formats the independent switches for the panel.
// The panel decodes YAML annotations through JSON into map[string]string.
func InstallAnnotations(source map[string]interface{}) map[string]interface{} {
	result := maps.Clone(source)
	for key, value := range result {
		if b, ok := value.(bool); ok {
			result[key] = fmt.Sprint(b)
		}
	}
	for _, name := range applicationFlags {
		key := PanelPrefix + name
		if value, exists := result[key]; exists {
			if strings.EqualFold(fmt.Sprint(value), "true") {
				result[key] = "true"
			} else {
				delete(result, key)
			}
		}
	}
	return result
}

// On manifest load, a present canonical field wins even when empty or false.
func moveAnnotations(fields map[string]interface{}, from, to string, names ...string) {
	for _, name := range names {
		old := from + name
		if value, ok := fields[old]; ok {
			if _, exists := fields[to+name]; !exists {
				fields[to+name] = value
			}
			delete(fields, old)
		}
	}
}

func NormalizeArtifactAnnotations(source map[string]interface{}) map[string]interface{} {
	fields := maps.Clone(source)
	// Prefer an explicit panel value, then the previous addon declaration.
	moveAnnotations(fields, AddonPrefix, PanelPrefix, applicationFlags...)
	moveAnnotations(fields, "w7.cc/", PanelPrefix, applicationFlags...)
	moveAnnotations(fields, "w7.cc/", AddonPrefix, "parent")
	moveAnnotations(fields, "w7.cc/", AppPrefix, PodSettings...)
	moveAnnotations(fields, "w7.cc/", PanelPrefix, "nginx-gateway", "nginx_vhost_template", "image_language", "image_version", "image_template", "system_image_category")
	return fields
}

// Older manifests can supply these Ingress policy keys in backend.strategy.
func normalizeIngressStrategies(ingresses []logic.Ingress) []logic.Ingress {
	result := slices.Clone(ingresses)
	for i, ingress := range result {
		routes := slices.Clone(ingress.Routes)
		for j, route := range routes {
			if len(route.Backend.Strategy) == 0 {
				continue
			}
			fields := maps.Clone(route.Backend.Strategy)
			moveAnnotations(fields, "w7.cc/", AddonPrefix, "deny-delete", "require-https", "ssl-redirect")
			routes[j].Backend.Strategy = fields
		}
		result[i].Routes = routes
	}
	return result
}
