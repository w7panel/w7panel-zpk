package helm

import (
	"net/url"
	"strings"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

const resourceSellerChartName = "zpk-resource-seller"

// BuildResourceSellerHelmOptions injects the selling menu through the same dynamic
// subchart mechanism as the market menu, leaving the base archive unchanged.
func BuildResourceSellerHelmOptions(application commonlogic.Application, artifactURL string) []DynamicHelmPackageOption {
	if artifactURL == "" || strings.ReplaceAll(application.Identifie, "_", "-") == "w7panel-seller" {
		return nil
	}
	title := application.Name
	if title == "" {
		title = application.Identifie
	}
	query := url.Values{"artifactURL": {artifactURL}, "title": {title}}
	application.Name = "资源售卖"
	application.Order = 9998
	return []DynamicHelmPackageOption{WithPresentedMicroAppSubchart(resourceSellerChartName, application, []commonlogic.Bindings{{
		Name: "founder", Title: "资源售卖", Support: "thirdparty_cd",
		Menu:          []commonlogic.Menu{{Title: "资源售卖", Do: "app:w7panel-seller?namespace=default#/artifact-config?" + query.Encode(), Location: "left"}},
		BackendConfig: commonlogic.BackendConfig{Type: "external"},
	}}, MicroAppPresentation{Key: resourceSellerChartName, Mode: MicroAppPresentationModeMultiple})}
}
