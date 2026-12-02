package zpkmarket

import "testing"

func TestBuildZpkMarketBindings(t *testing.T) {
	bindings := buildBindings("https://market.example.com", 123, "ORDER 1")
	if len(bindings) != 1 {
		t.Fatalf("bindings length = %d, want 1", len(bindings))
	}
	binding := bindings[0]
	if binding.Name != "founder" || binding.Title != "云服务" || binding.Support != "thirdparty_cd" {
		t.Fatalf("binding metadata = %#v", binding)
	}
	if len(binding.Menu) != 1 {
		t.Fatalf("menus length = %d, want 1", len(binding.Menu))
	}
	menu := binding.Menu[0]
	if menu.Title != "授权与续费" || menu.Do != "#/user-orders?tab=orders&order_sn=ORDER+1&include_related=1" {
		t.Fatalf("menu = %#v", menu)
	}
	if menu.Location != "left" || binding.LoadMode != "iframe" || binding.BackendConfig.Type != "external" || binding.BackendConfig.BackendUrl != "https://market.example.com/" {
		t.Fatalf("binding microapp config = %#v", binding)
	}
}

func TestBuildBindingsRequiresMenuSource(t *testing.T) {
	for _, input := range []struct {
		goodsID int32
		orderSN string
	}{{orderSN: "ORDER-1"}, {goodsID: 123}} {
		if bindings := buildBindings("https://market.example.com", input.goodsID, input.orderSN); bindings != nil {
			t.Fatalf("buildBindings(%d, %q) = %#v, want nil", input.goodsID, input.orderSN, bindings)
		}
	}
}
