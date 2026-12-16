package zpkmarket

import "testing"

func TestBuildZpkMarketMenus(t *testing.T) {
	menus := buildMenus(123, "ORDER 1")
	if len(menus) != 1 {
		t.Fatalf("menus length = %d, want 1", len(menus))
	}
	menu := menus[0]
	if menu.Title != "授权与续费" || menu.Location != "left" {
		t.Fatalf("menu metadata = %#v", menu)
	}
	wantRoute := "#/user-orders?tab=orders&order_sn=ORDER+1&include_related=1"
	if menu.Do != wantRoute {
		t.Fatalf("menu route = %q, want %q", menu.Do, wantRoute)
	}
}

func TestBuildZpkMarketMenusSkipsIncompleteSource(t *testing.T) {
	tests := []struct {
		name    string
		goodsID int32
		orderSN string
	}{
		{name: "missing goods", orderSN: "ORDER-1"},
		{name: "missing order", goodsID: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildMenus(tt.goodsID, tt.orderSN); got != nil {
				t.Fatalf("menus = %#v, want nil", got)
			}
		})
	}
}
