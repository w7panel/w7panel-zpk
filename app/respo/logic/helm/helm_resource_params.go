package helm

import (
	"strings"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

// Resource declarations stay in startParams. This is only generated Chart data.
func installResourceConfig(platform commonlogic.Platform) map[string]interface{} {
	parameters := map[string]string{}
	weights := map[string]map[string]int64{}
	for _, param := range platform.StartParams {
		kind := strings.TrimPrefix(param.Type, "resource-")
		if kind == param.Type {
			continue
		}
		switch kind {
		case "cpu", "memory", "gpu", "bandwidth":
		default:
			continue
		}
		parameters[kind] = param.Name
	}
	if _, ok := parameters["gpu"]; ok {
		weights["gpu"] = map[string]int64{}
		for _, container := range platform.ContainerV2s {
			if container.IsInitContainer {
				continue
			}
			q := container.Resources.Limits["nvidia.com/gpu"]
			if value := q.Value(); value > 0 {
				weights["gpu"][strings.ReplaceAll(container.Name, "_", "-")] = value
			}
		}
	}
	return map[string]interface{}{"parameters": parameters, "weights": weights}
}
