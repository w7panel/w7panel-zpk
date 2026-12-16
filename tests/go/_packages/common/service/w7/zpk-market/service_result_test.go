package zpk_market

import (
	"encoding/json"
	"testing"
)

func TestFormulaUpgradeVersionResultUsesExpireField(t *testing.T) {
	payload := []byte(`{"formula_version":"2.0.0","is_expire":true,"formula_identify":"demo","order_sn":"ORDER-1"}`)
	ret := FormulaUpgradeVersionResult{}
	if err := json.Unmarshal(payload, &ret); err != nil {
		t.Fatal(err)
	}

	if !ret.FormulaExpire {
		t.Fatal("is_expire was not decoded")
	}
	if ret.Version != "2.0.0" || ret.FormulaIdentify != "demo" || ret.OrderSn != "ORDER-1" {
		t.Fatalf("unexpected result: %#v", ret)
	}
}

func TestFormulaCategoryUsesClusterSetting(t *testing.T) {
	payload := []byte(`{"list":[{"id":1,"name":"传统应用","setting":{"support_cluster":"main"}}]}`)
	ret := FormulaCategoryListResult{}
	if err := json.Unmarshal(payload, &ret); err != nil {
		t.Fatal(err)
	}
	if len(ret.List) != 1 || ret.List[0].Setting.SupportCluster != "main" {
		t.Fatalf("unexpected result: %#v", ret)
	}
}
