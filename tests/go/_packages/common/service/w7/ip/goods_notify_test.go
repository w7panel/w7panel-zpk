package ip

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type goodsNotifyRoundTripper func(*http.Request) (*http.Response, error)

func (f goodsNotifyRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestSetOrderSettingUsesConsolePut(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		status    int
		body      string
		wantError bool
	}{
		{"success", http.StatusOK, "{}", false},
		{"http error", http.StatusBadRequest, "{\"error\":\"配置失败\"}", true},
		{"business error", http.StatusOK, "{\"error\":\"配置失败\"}", true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			oldTransport := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = oldTransport })
			calls := 0
			http.DefaultTransport = goodsNotifyRoundTripper(func(request *http.Request) (*http.Response, error) {
				calls++
				var params map[string]string
				if err := json.NewDecoder(request.Body).Decode(&params); err != nil {
					t.Fatal(err)
				}
				status, responseBody := http.StatusOK, "{}"
				if calls == 1 {
					if request.URL.Path != "/util/app/convert-sign" || params["target_host"] != "console.example.test" {
						t.Fatalf("wrong signing target: %s, %#v", request.URL, params)
					}
					content, err := json.Marshal(params)
					if err != nil {
						t.Fatal(err)
					}
					responseBody = string(content)
				} else {
					if calls != 2 || request.Method != http.MethodPut || request.URL.Host != "console.example.test" ||
						request.URL.Path != "/api/sdk/thirdparty-pay/pay-goods-ip/modify-notify-url" {
						t.Fatalf("unexpected request: %s %s", request.Method, request.URL)
					}
					if params["origin_appid"] != "wa-market" || params["goods_id"] != "25" ||
						params["product_id"] != "35" || params["user_id"] != "7" || params["return_notify_url"] != "https://market.test/refund" {
						t.Fatalf("wrong notify params: %#v", params)
					}
					if _, exists := params["refund_notify_url"]; exists {
						t.Fatal("old refund field is still sent")
					}
					status, responseBody = testCase.status, testCase.body
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(responseBody)), Header: make(http.Header)}, nil
			})
			service := GoodsService{NotifyBaseUrl: "https://console.example.test/"}
			err := service.SetOrderSetting(SetGoodsSettingReq{
				GoodsId: 25, ProductId: 35, Appid: "wa-market", ConsoleUid: 7,
				PayNotifyUrl: "https://market.test/pay", ReturnNotifyUrl: "https://market.test/refund",
			})
			if (err != nil) != testCase.wantError {
				t.Fatalf("error = %v, wantError = %v", err, testCase.wantError)
			}
			if calls != 2 {
				t.Fatalf("calls = %d, want 2", calls)
			}
		})
	}
}

func TestSetOrderSettingRejectsMissingOwner(t *testing.T) {
	service := GoodsService{}
	if err := service.SetOrderSetting(SetGoodsSettingReq{GoodsId: 25, Appid: "wa-market"}); err == nil {
		t.Fatal("missing owner was accepted")
	}
}
