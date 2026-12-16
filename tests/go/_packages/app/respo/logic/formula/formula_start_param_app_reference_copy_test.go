package formula

import (
	"reflect"
	"testing"

	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

func TestResolveStartParamAppReferencesCopyDoesNotMutateManifest(t *testing.T) {
	params := []commonlogic.StartParams{
		{Name: "DATABASE", ModuleName: "app[1].DB_NAME"},
	}
	manifests := []*commonlogic.Manifest{
		{
			Application: commonlogic.Application{Identifie: "vendor-root"},
			Platform:    commonlogic.Platform{StartParams: params},
		},
		{
			Application: commonlogic.Application{Identifie: "vendor-database"},
		},
	}

	resolved := ResolveStartParamAppReferencesCopy(params, manifests, "vendor-root")

	if got := resolved[0].ModuleName; got != "vendor-database.DB_NAME" {
		t.Fatalf("resolved module_name = %q, want %q", got, "vendor-database.DB_NAME")
	}
	if got := manifests[0].Platform.StartParams[0].ModuleName; got != "app[1].DB_NAME" {
		t.Fatalf("manifest module_name was mutated to %q", got)
	}
}

func TestResolveStartParamAppReferencesCopyMatchesPanelLockBehavior(t *testing.T) {
	cases := []struct {
		param    commonlogic.StartParams
		wantLock bool
	}{
		{commonlogic.StartParams{Name: "PVC_NAME", ModuleName: "app[1]", ValuesText: "%PVC_NAME%"}, true},
		{commonlogic.StartParams{Name: "PASSWORD", ModuleName: "storage-app", ValuesText: "%PASSWORD%"}, true},
		{commonlogic.StartParams{Name: "HOST", ModuleName: " STORAGE_APP ", ValuesText: "%HOST%"}, true},
		{commonlogic.StartParams{Name: "PORT", ModuleName: "external-app", ValuesText: "%PORT%"}, false},
		{commonlogic.StartParams{Name: "PASSWORD", ModuleName: "external-app", ValuesText: "%PASSWORD%", Lock: true}, true},
		{commonlogic.StartParams{Name: "DB_NAME", ModuleName: "w7_mysql.DB_NAME", ValuesText: "new_database"}, false},
		{commonlogic.StartParams{Name: "CONFIG", ModuleName: "storage-app.CONFIG", ValuesText: "editable"}, false},
		{commonlogic.StartParams{Name: "SELF", ModuleName: "app[0]", ValuesText: "%SELF%"}, false},
		{commonlogic.StartParams{Name: "CUSTOM", ValuesText: "editable"}, false},
		{commonlogic.StartParams{Name: "FIXED", Lock: true}, true},
		{commonlogic.StartParams{Name: "INTERNAL", ModuleName: "storage-app", Hidden: true}, true},
	}
	params := make([]commonlogic.StartParams, len(cases))
	for index, item := range cases {
		params[index] = item.param
	}
	original := append([]commonlogic.StartParams(nil), params...)
	manifests := []*commonlogic.Manifest{
		{Application: commonlogic.Application{Identifie: "root"}},
		{Application: commonlogic.Application{Identifie: "storage-app"}},
		nil,
	}
	resolved := ResolveStartParamAppReferencesCopy(params, manifests, "root")
	for index, param := range resolved {
		if param.Lock != cases[index].wantLock || param.Hidden != params[index].Hidden {
			t.Errorf("parameter %d: lock=%v hidden=%v, want lock=%v hidden=%v", index, param.Lock, param.Hidden, cases[index].wantLock, params[index].Hidden)
		}
		if param.ValuesText != params[index].ValuesText {
			t.Errorf("parameter %d value was changed by ZPK", index)
		}
	}
	if !reflect.DeepEqual(params, original) {
		t.Fatal("persisted parameter configuration was mutated")
	}
}
