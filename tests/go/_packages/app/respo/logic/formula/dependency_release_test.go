package formula

import (
	"strings"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestConfigureManifestExternalDependencies(t *testing.T) {
	manifest := &commonlogic.Manifest{Platform: commonlogic.Platform{Depends: []commonlogic.Depend{
		{Identifie: "w7-mysql", Type: "out"},
		{Identifie: "w7-php", Type: "out", MultipleInstances: true},
		{Identifie: "w7-redis", Type: "out", MultipleInstances: true},
		{Identifie: "internal", Type: "in"},
	}}}
	bindings := []DependencyOrderBinding{
		{Identify: "w7-mysql"},
		{Identify: "w7-php", AppReleaseName: "w7-php-existing", OrderSn: "ENV-ORDER"},
		{Identify: "w7-redis"},
	}
	if err := ConfigureManifestExternalDependencies(manifest, bindings); err != nil {
		t.Fatal(err)
	}

	mysql := manifest.Platform.Depends[0]
	if mysql.ReleaseName != "w7-mysql" || !mysql.ReleaseNameFixed {
		t.Fatalf("unexpected singleton dependency: %#v", mysql)
	}
	php := manifest.Platform.Depends[1]
	if php.OrderSn != "ENV-ORDER" {
		t.Fatalf("dependency order sn = %q, want %q", php.OrderSn, "ENV-ORDER")
	}
	if php.ReleaseName != "w7-php-existing" || !php.ReleaseNameFixed {
		t.Fatalf("unexpected installed dependency binding: %#v", php)
	}
	redis := manifest.Platform.Depends[2]
	if !strings.HasPrefix(redis.ReleaseName, "w7-redis-") || redis.ReleaseNameFixed {
		t.Fatalf("unexpected unused dependency binding: %#v", redis)
	}
	if manifest.Platform.Depends[3].ReleaseName != "" {
		t.Fatalf("internal dependency must not be resolved: %#v", manifest.Platform.Depends[3])
	}
	if len(manifest.Platform.StartParams) != 3 {
		t.Fatalf("unexpected dependency release params: %#v", manifest.Platform.StartParams)
	}
	for index, expected := range []struct {
		name  string
		value string
	}{
		{name: "W7_MYSQL_RELEASE_NAME", value: mysql.ReleaseName},
		{name: "W7_PHP_RELEASE_NAME", value: php.ReleaseName},
		{name: "W7_REDIS_RELEASE_NAME", value: redis.ReleaseName},
	} {
		param := manifest.Platform.StartParams[index]
		if param.Name != expected.name || param.ValuesText != expected.value || !param.Hidden {
			t.Fatalf("unexpected dependency release param: %#v", param)
		}
	}
}

func TestResolvePluginTraditionModuleParams(t *testing.T) {
	manifest := &commonlogic.Manifest{
		Application: commonlogic.Application{Type: commonlogic.PluginApp},
		Platform: commonlogic.Platform{
			Plugin: &commonlogic.Plugin{TraditionName: "php-env"},
			Depends: []commonlogic.Depend{{
				Identifie: "php-env", Type: "out", MultipleInstances: true,
			}},
			StartParams: []commonlogic.StartParams{
				{Name: "DOMAIN_URL", ValuesText: "%DOMAIN_URL%", ModuleName: "php-env", Hidden: true},
				{Name: "PVC_NAME", ValuesText: "%PVC_NAME%", ModuleName: "php-env", Hidden: true},
			},
		},
	}
	if err := ConfigureManifestExternalDependencies(manifest, []DependencyOrderBinding{
		{Identify: "php-env", AppReleaseName: "php-env-instance"},
	}); err != nil {
		t.Fatal(err)
	}

	if manifest.Platform.Depends[0].ReleaseName != "php-env-instance" {
		t.Fatalf("environment release binding was not preserved: %#v", manifest.Platform.Depends[0])
	}
	if len(manifest.Platform.StartParams) != 3 {
		t.Fatalf("unexpected traditional start params: %#v", manifest.Platform.StartParams)
	}
	paramsByName := make(map[string]commonlogic.StartParams, len(manifest.Platform.StartParams))
	for _, param := range manifest.Platform.StartParams {
		paramsByName[param.Name] = param
	}
	for _, expected := range []struct {
		name       string
		value      string
		moduleName string
	}{
		{name: "PHP_ENV_RELEASE_NAME", value: "php-env-instance", moduleName: "php-env"},
		{name: "DOMAIN_URL", value: "%DOMAIN_URL%", moduleName: "php-env"},
		{name: "PVC_NAME", value: "%PVC_NAME%", moduleName: "php-env"},
	} {
		param := paramsByName[expected.name]
		if param.Name != expected.name || param.ValuesText != expected.value || param.ModuleName != expected.moduleName || !param.Hidden {
			t.Fatalf("unexpected traditional dependency parameter: %#v", param)
		}
	}
}

func TestGenerateDependencyReleaseName(t *testing.T) {
	name, err := GenerateDependencyReleaseName(strings.Repeat("very_long_identify_", 5))
	if err != nil {
		t.Fatal(err)
	}
	if len(name) > 63 {
		t.Fatalf("releaseName exceeds DNS label limit: %s", name)
	}
	if !strings.HasPrefix(name, "very_long_identify_") {
		t.Fatalf("releaseName did not preserve the supplied identifier: %s", name)
	}
}

func TestConfigureManifestExternalDependenciesKeepsDependencyIdentifierVerbatim(t *testing.T) {
	manifest := &commonlogic.Manifest{Platform: commonlogic.Platform{Depends: []commonlogic.Depend{
		{Identifie: " w7-php ", Type: "out"},
	}}}
	if err := ConfigureManifestExternalDependencies(manifest, nil); err != nil {
		t.Fatal(err)
	}
	if got := manifest.Platform.Depends[0].ReleaseName; got != " w7-php " {
		t.Fatalf("dependency identifier was trimmed or rewritten: %q", got)
	}
}

func TestConfigureManifestExternalDependenciesPreservesBoundReleaseName(t *testing.T) {
	manifest := &commonlogic.Manifest{Platform: commonlogic.Platform{Depends: []commonlogic.Depend{
		{Identifie: "w7-php", Type: "out", MultipleInstances: true},
	}}}
	if err := ConfigureManifestExternalDependencies(manifest, []DependencyOrderBinding{
		{Identify: "w7-php", AppReleaseName: "---"},
	}); err != nil {
		t.Fatal(err)
	}
	dependency := manifest.Platform.Depends[0]
	if dependency.ReleaseName != "---" || !dependency.ReleaseNameFixed {
		t.Fatalf("bound release name was rewritten: %#v", dependency)
	}
}
