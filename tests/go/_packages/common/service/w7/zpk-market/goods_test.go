package zpk_market

import (
	"encoding/json"
	"github.com/w7panel/w7panel-zpk/common/service/w7/base"
	"io"
	"net/http"
	"strings"
	"testing"
)

type goodsSDKTransport func(*http.Request) (*http.Response, error)

func (f goodsSDKTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestGoodsSDKUsesSignedMarketEndpoints(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	paths := []string{}
	http.DefaultTransport = goodsSDKTransport(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Host == "api.w7.cc" {
			var signed map[string]string
			if err := json.Unmarshal(body, &signed); err != nil {
				t.Fatal(err)
			}
			if signed["body"] == "" {
				t.Fatal("missing signed JSON payload")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header)}, nil
		}
		if r.URL.Host != "market.test" {
			t.Fatalf("unexpected host %s", r.URL.Host)
		}
		paths = append(paths, r.URL.Path)
		payload := `{"code":0,"data":{"id":42,"products":[{"id":99,"unit_price":5}]}}`
		if strings.HasSuffix(r.URL.Path, "labels") {
			payload = `{"code":0,"data":{"data":[{"id":3,"title":"工具"}],"total":1}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload)), Header: make(http.Header)}, nil
	})
	sdk := ZpkMarketService{Base: base.Base{BaseUrl: "https://market.test", Appid: "fixture", Secret: "fixture"}}
	goods, err := sdk.PublishGoods(PublishGoodsReq{ConsoleUid: 7, Title: "test", Products: []GoodsProduct{{Title: "test", Price: 5}}})
	if err != nil || goods.Id != 42 || goods.Products[0].Id != 99 {
		t.Fatalf("goods=%+v err=%v", goods, err)
	}
	detail, err := sdk.PublishGoodsInfo(PublishGoodsInfoReq{ConsoleUid: 7, Id: 42})
	if err != nil || detail.Id != 42 {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}
	labels, err := sdk.GoodsLabels(GoodsLabelsReq{Page: 1, PageSize: 100})
	if err != nil || labels.List[0].Id != 3 {
		t.Fatalf("labels=%+v err=%v", labels, err)
	}
	if len(paths) != 3 || paths[0] != "/zpk-market/goods/publish" || paths[1] != "/zpk-market/goods/publish-detail" || paths[2] != "/zpk-market/goods/labels" {
		t.Fatalf("paths=%v", paths)
	}
}
