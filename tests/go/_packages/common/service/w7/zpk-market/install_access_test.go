package zpk_market

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/service/w7/base"
)

type installAccessTestTransport func(*http.Request) (*http.Response, error)

func (f installAccessTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestFormulaAccessErrorsFromMarket(t *testing.T) {
	tests := []struct {
		name, body, reason string
		status             int
		signFailure        bool
		transportFailure   bool
	}{
		{"VIP required", `{"code":40302,"error":"需要开通会员（新文案）"}`, AccessReasonVIPRequired, 500, false, false},
		{"VIP level", `{"code":40303,"error":"会员等级不足"}`, AccessReasonVIPLevel, 500, false, false},
		{"VIP expired", `{"code":40304,"error":"会员过期"}`, AccessReasonVIPExpired, 500, false, false},
		{"wrapped business error", `{"code":40302,"error":"任意展示文案"}`, AccessReasonVIPRequired, 200, false, false},
		{"no order", `{"code":40301,"error":"order not exists"}`, AccessReasonPurchaseRequired, 500, false, false},
		{"legacy text is not classified", `{"code":500,"error":"该应用需要 VIP2，请先开通 VIP"}`, "", 500, false, false},
		{"database error", `{"error":"database unavailable"}`, "", 500, false, false},
		{"not substring matching", `{"error":"upstream failed: 该应用需要 VIP2，请先开通 VIP"}`, "", 500, false, false},
		{"malformed response", `invalid json`, "", 500, false, false},
		{"signing error", `{"error":"该应用需要 VIP2，请先开通 VIP"}`, "", 500, true, false},
		{"transport error", "", "", 500, false, true},
	}
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			http.DefaultTransport = installAccessTestTransport(func(req *http.Request) (*http.Response, error) {
				status, body := tt.status, tt.body
				if req.URL.Host == "api.w7.cc" && !tt.signFailure {
					status, body = 200, `{}`
				} else if tt.transportFailure {
					return nil, errors.New("该应用需要 VIP2，请先开通 VIP")
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
			})
			sdk := ZpkMarketService{Base: base.Base{BaseUrl: "https://market.example"}}
			_, installErr := sdk.CheckFormulaCanInstallOrUpgrade(1, 2, "ORDER", false, false, "", "")
			_, upgradeErr := sdk.GetFormulaCanUpgradeVersion(1, 2, "ORDER")
			for _, err := range []error{installErr, upgradeErr} {
				if err == nil {
					t.Fatal("expected failure")
				}
				var accessErr *InstallAccessError
				classified := errors.As(err, &accessErr)
				if classified != (tt.reason != "") {
					t.Fatalf("unexpected classification: %v", err)
				}
				if classified && accessErr.Reason != tt.reason {
					t.Fatalf("reason = %s, want %s", accessErr.Reason, tt.reason)
				}
			}
		})
	}
}

func TestFormulaInstallDenialMetadata(t *testing.T) {
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = installAccessTestTransport(func(req *http.Request) (*http.Response, error) {
		body := `{}`
		if req.URL.Host == "market.example" {
			body = `{"data":{"can_install_or_upgrade":false,"entitlement_status":"trial_expired","order_sn":"ORDER","trial_expire_at":"2026-10-14"}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	sdk := ZpkMarketService{Base: base.Base{BaseUrl: "https://market.example"}}
	result, err := sdk.CheckFormulaCanInstallOrUpgrade(1, 2, "ORDER", false, false, "", "")
	if err != nil || result.CanInstallOrUpgrade || result.EntitlementStatus != EntitlementStatusTrialExpired || result.OrderSn != "ORDER" || result.TrialExpireAt != "2026-10-14" {
		t.Fatalf("unexpected result: %+v, err=%v", result, err)
	}
}
