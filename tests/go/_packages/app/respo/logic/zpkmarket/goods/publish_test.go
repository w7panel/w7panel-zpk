package goods

import (
	"reflect"
	"testing"

	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func TestBuildApplicationTypeExtra(t *testing.T) {
	tests := []struct {
		name     string
		manifest commonlogic.Manifest
		want     map[string]interface{}
	}{
		{
			name: "regular application",
			manifest: commonlogic.Manifest{
				Application: commonlogic.Application{Type: commonlogic.Docker_App},
			},
			want: map[string]interface{}{
				"application_type": commonlogic.Docker_App,
			},
		},
		{
			name: "gateway plugin",
			manifest: commonlogic.Manifest{
				Application: commonlogic.Application{Type: commonlogic.GatewayPluginApp},
				Platform: commonlogic.Platform{
					GatewayPlugin: commonlogic.GatewayPlugin{Category: "auth"},
				},
			},
			want: map[string]interface{}{
				"application_type": commonlogic.GatewayPluginApp,
				"plugin_type":      "auth",
			},
		},
		{
			name: "app plugin",
			manifest: commonlogic.Manifest{
				Application: commonlogic.Application{Type: commonlogic.PluginApp},
				Platform: commonlogic.Platform{
					Plugin: &commonlogic.Plugin{TraditionName: "w7-php"},
					Depends: []commonlogic.Depend{{
						Identifie: "w7-php",
						GoodsID:   123,
						Required:  true,
						Type:      "out",
					}},
				},
			},
			want: map[string]interface{}{
				"application_type": commonlogic.PluginApp,
				"dependencies": []goodsDependency{{
					Identifie: "w7-php",
					GoodsID:   123,
					Required:  true,
				}},
			},
		},
		{
			name: "multiple external dependencies",
			manifest: commonlogic.Manifest{
				Application: commonlogic.Application{Type: commonlogic.Docker_App},
				Platform: commonlogic.Platform{Depends: []commonlogic.Depend{
					{Identifie: "w7-mysql", GoodsID: 11, Required: true, Type: "out"},
					{Identifie: "w7-redis", GoodsID: 12, Type: "out"},
					{Identifie: "internal", GoodsID: 13, Type: "in"},
				}},
			},
			want: map[string]interface{}{
				"application_type": commonlogic.Docker_App,
				"dependencies": []goodsDependency{
					{Identifie: "w7-mysql", GoodsID: 11, Required: true},
					{Identifie: "w7-redis", GoodsID: 12},
				},
			},
		},
		{
			name: "traditional application",
			manifest: commonlogic.Manifest{
				Application: commonlogic.Application{
					Type: commonlogic.TraditionApp,
					Annotation: map[string]interface{}{
						"w7panel.com/image_version":  "8.1,8.2",
						"w7panel.com/image_language": "php",
						"w7panel.com/image_template": "php:{version}-fpm",
					},
				},
			},
			want: map[string]interface{}{
				"application_type": commonlogic.TraditionApp,
				"support_version":  "8.1,8.2",
				"env_language":     "php",
				"image":            "php:{version}-fpm",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := yaml.Marshal(tt.manifest)
			if err != nil {
				t.Fatal(err)
			}
			m, err := formulalogic.ParseFormulaManifest(string(data), nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := buildApplicationTypeExtra(*m); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("buildApplicationTypeExtra() = %#v, want %#v", got, tt.want)
			}
		})
	}
}
