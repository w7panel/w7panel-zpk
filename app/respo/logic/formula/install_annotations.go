package formula

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// InstallAnnotations projects historical application metadata onto the wire
// format without changing a published manifest, BaseInfo or an imported copy.
func InstallAnnotations(source map[string]interface{}) map[string]interface{} {
	const key = "w7panel.com/app-attribute"
	if len(source) == 0 {
		return source
	}
	var flags []string
	if raw, exists := source[key]; exists {
		value, ok := raw.(string)
		if !ok || json.Unmarshal([]byte(value), &flags) != nil {
			// Preserve unknown formats and their legacy switches together.
			return source
		}
	}
	result := NormalizeArtifactAnnotations(source)
	if enabled, ok := result[rootCAInjectionAnnotationKey]; ok {
		result["w7.cc/inject-root-ca"] = enabled
	}
	if parent, ok := result["w7.cc/parent"]; ok {
		if _, exists := result["w7panel.com/parent"]; !exists {
			result["w7panel.com/parent"] = parent
		}
		delete(result, "w7.cc/parent")
	}

	functional := []string{"core-app", "deny-delete", "official-app"}
	seen := make(map[string]bool)
	var attributes []string
	for _, name := range flags {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		if !slices.Contains(functional, name) {
			attributes = append(attributes, name)
		}
	}
	for _, name := range functional {
		value, ok := source["w7panel.com/"+name]
		if !ok {
			value = source["w7.cc/"+name]
		}
		delete(result, "w7.cc/"+name)
		delete(result, "w7panel.com/"+name)
		if seen[name] || strings.EqualFold(fmt.Sprint(value), "true") {
			result["w7panel.com/"+name] = "true"
		}
	}
	delete(result, key)
	if len(attributes) > 0 {
		data, _ := json.Marshal(attributes)
		result[key] = string(data)
	}
	return result
}

// NormalizeArtifactAnnotations upgrades only keys owned by the artifact format.
func NormalizeArtifactAnnotations(source map[string]interface{}) map[string]interface{} {
	result := maps.Clone(source)
	for _, name := range []string{"inject-root-ca", "nginx-gateway", "nginx_vhost_template", "tradition-tool-restart-revision", "image_language", "image_version", "image_template", "system_image_category"} {
		if value, ok := result["w7.cc/"+name]; ok {
			if _, exists := result["w7panel.com/"+name]; !exists {
				result["w7panel.com/"+name] = value
			}
			delete(result, "w7.cc/"+name)
		}
	}
	return result
}
