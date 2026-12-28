package goods

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	EventBus "github.com/asaskevich/EventBus"
	"github.com/go-resty/resty/v2"
	"github.com/spf13/viper"
	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	"github.com/w7panel/w7panel-zpk/common/service/w7/base"
	"github.com/w7panel/w7panel-zpk/common/service/w7/cloudapi"
	zpk_market "github.com/w7panel/w7panel-zpk/common/service/w7/zpk-market"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type marketTransport func(*http.Request) (*http.Response, error)

func (f marketTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPublishThroughMarketWithoutDeveloperCenter(t *testing.T) {
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "repo.db")), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	oldQ, oldConfig, oldSDK, oldAttach, oldTransport := *dao.Q, facade.Config, w7.ZpkMarketSdk, w7.W7CloudAttach, http.DefaultTransport
	oldEvent := facade.Event
	facade.Event = EventBus.New()
	t.Cleanup(func() {
		facade.Event = oldEvent
		*dao.Q, facade.Config, w7.ZpkMarketSdk, w7.W7CloudAttach, http.DefaultTransport = oldQ, oldConfig, oldSDK, oldAttach, oldTransport
		_ = sqlDB.Close()
	})
	dao.SetDefault(db)
	facade.Config = viper.New()
	facade.Config.Set("setting.depot.external_domain", "repo.test")
	facade.Config.Set("setting.depot.storage.local.path", dir)
	icon := filepath.Join(dir, "demo.jpg")
	if err = os.WriteFile(icon, []byte("icon"), 0600); err != nil {
		t.Fatal(err)
	}
	facade.Config.Set("setting.depot.default_icon_path", icon)
	if err = db.AutoMigrate(&entity.Formula{}, &entity.Tag{}, &entity.TagFormula{}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{&entity.Formula{ID: 1, Name: "demo-app"}, &entity.Tag{ID: 2, Name: "工具"}, &entity.TagFormula{FormulaID: 1, TagID: 2}} {
		if err = db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	w7.ZpkMarketSdk = &zpk_market.ZpkMarketService{Base: base.Base{BaseUrl: "https://market.test", Appid: "fixture"}}
	var published []map[string]any
	detailResponse := `{"code":0,"data":{"id":42,"products":[{"id":99,"title":"Demo","unit_price":0}]}}`
	publishResponse := `{"code":0,"data":{"id":42,"products":[{"id":99,"unit_price":0}]}}`
	transport := marketTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Host + r.URL.Path {
		case "attach.test/oauth/access-token/js-ticket-api-v1":
			body = `{}`
		case "attach.test/attach/upload/image":
			body = `{"attach":{"path":"demo.jpg"}}`
		case "api.w7.cc/util/app/convert-sign":
			var envelope struct {
				Body string `json:"body"`
			}
			if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil {
				return nil, err
			}
			body = envelope.Body
		case "market.test/zpk-market/goods/labels":
			body = `{"code":0,"data":{"data":[{"id":3,"title":"工具"}]}}`
		case "market.test/zpk-market/goods/publish-detail":
			body = detailResponse
		case "market.test/zpk-market/goods/publish":
			var p map[string]any
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				return nil, err
			}
			published = append(published, p)
			body = publishResponse
		default:
			return nil, fmt.Errorf("unexpected endpoint %s%s", r.URL.Host, r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	http.DefaultTransport = transport
	w7.W7CloudAttach = &cloudapi.Attach{HttpClient: resty.New().SetTransport(transport).SetBaseURL("https://attach.test"), BaseUrl: "https://attach.test"}
	app := &formulalogic.Formula{ID: 1, Name: "demo-app", Version: "1.0.0", Manifest: &commonlogic.Manifest{Application: commonlogic.Application{Name: "Demo", Type: commonlogic.Docker_App}}}
	for i, price := range []float64{0, 12} {
		if i == 1 {
			publishResponse = `{"code":0,"data":{"id":42,"products":[{"id":99,"unit_price":12}]}}`
		}
		app.InstallServiceFee = price
		if err = PublishGoods(app, zpk_market.PublishGoodsReq{ConsoleUid: 7}); err != nil {
			t.Fatal(err)
		}
		row, err := dao.Q.Formula.Where(dao.Q.Formula.ID.Eq(1)).First()
		if err != nil || row.GoodsID != 42 || row.GoodsProductID != 0 || row.RemoteUID != 7 {
			t.Fatalf("invalid binding: %+v %v", row, err)
		}
		app.GoodsId = row.GoodsID
		app.GoodsProductId = row.GoodsProductID
		if len(published) != i+1 {
			t.Fatal("missing publish")
		}
		p := published[i]
		if p["user_id"] != float64(7) || p["label_ids"].([]any)[0] != float64(3) || p["console_uid"] != nil || p["id"] != nil || (i == 0 && p["goods_id"] != nil) || (i == 1 && p["goods_id"] != float64(42)) {
			t.Fatalf("invalid market fields: %+v", p)
		}
		products := p["products"].([]any)
		if len(products) != 1 {
			t.Fatalf("expected one product: %+v", products)
		}
		product := products[0].(map[string]any)
		if product["title"] != "Demo" || product["unit_price"] != price || product["id"] != nil {
			t.Fatalf("invalid product %+v", product)
		}
		ext := p["ext"].(map[string]any)
		if ext["respo_url"] != "https://repo.test/zpk/respo/info/demo-app" || ext["extra"].(map[string]any)["respo_identify"] != "demo-app" {
			t.Fatalf("invalid ext %+v", ext)
		}
	}

	// 升级前保存的规格即使与市场返回值不同，也不能因重新发布而被改写。
	if _, err := dao.Q.Formula.Where(dao.Q.Formula.ID.Eq(1)).Update(dao.Q.Formula.GoodsProductID, 99); err != nil {
		t.Fatal(err)
	}
	app.GoodsProductId = 99
	detailResponse = `{"code":0,"data":{"id":42,"products":[{"id":100,"unit_price":12}]}}`
	publishResponse = `{"code":0,"data":{"id":42,"products":[{"id":100,"unit_price":12}]}}`
	if err := PublishGoods(app, zpk_market.PublishGoodsReq{ConsoleUid: 7}); err != nil {
		t.Fatal(err)
	}

	for _, invalid := range []string{
		`{"code":0,"data":{"id":42,"products":[{"id":0,"unit_price":12}]}}`,
		`{"code":0,"data":{"id":42,"products":[{"id":101,"unit_price":12}]}}`,
		`{"code":0,"data":{"id":43,"products":[{"id":99,"unit_price":12}]}}`,
		`{"code":0,"data":{"id":42,"products":[]}}`,
		`{"code":0,"data":{"id":42,"products":[{"id":99,"unit_price":12},{"id":100,"unit_price":8}]}}`,
		`{"code":0,"data":{"id":42,"products":[{"id":-1,"unit_price":12}]}}`,
		`{"code":0,"data":{"id":42,"products":[{"id":99}]}}`,
		`{"code":0,"data":{"id":42,"products":[{"id":99,"unit_price":0}]}}`,
		`{"code":500,"error":"publish failed"}`,
	} {
		publishResponse = invalid
		if err := PublishGoods(app, zpk_market.PublishGoodsReq{ConsoleUid: 7}); err == nil {
			t.Fatal("accepted invalid market response")
		}
		row, err := dao.Q.Formula.Where(dao.Q.Formula.ID.Eq(1)).First()
		if err != nil || row.GoodsID != 42 || row.GoodsProductID != 99 {
			t.Fatalf("binding changed on failure: %+v %v", row, err)
		}
	}

	count := len(published)
	for _, invalid := range []string{
		`{"code":0,"data":{"id":42,"products":[]}}`,
		`{"code":0,"data":{"id":42,"products":[{"id":-1,"unit_price":12}]}}`,
		`{"code":0,"data":{"id":42,"products":[{"id":99,"unit_price":12},{"id":100,"unit_price":8}]}}`,
		`{"code":0,"data":{"id":42,"products":[{"id":99,"unit_price":null}]}}`,
	} {
		detailResponse = invalid
		if err := PublishGoods(app, zpk_market.PublishGoodsReq{ConsoleUid: 7}); err == nil || len(published) != count {
			t.Fatalf("invalid detail reached publish: %s", invalid)
		}
	}

	for _, binding := range []entity.Formula{
		{GoodsID: 43, GoodsProductID: 99, RemoteUID: 7},
		{GoodsID: 42, GoodsProductID: 99, RemoteUID: 8},
	} {
		if err := savePublishedGoods(app, binding); err == nil {
			t.Fatalf("overwrote existing binding with %+v", binding)
		}
	}
	row, err := dao.Q.Formula.Where(dao.Q.Formula.ID.Eq(1)).First()
	if err != nil || row.GoodsID != 42 || row.GoodsProductID != 99 || row.RemoteUID != 7 {
		t.Fatalf("binding changed: %+v %v", row, err)
	}
}
