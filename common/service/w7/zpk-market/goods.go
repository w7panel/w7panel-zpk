package zpk_market

import (
	"encoding/json"
	"errors"
)

const W7ZpkGoodsCategoryId = 13

type PublishGoodsReq struct {
	ConsoleUid  int                      `json:"console_uid"`
	Id          int                      `json:"id"`
	Title       string                   `json:"title"`
	Description string                   `json:"description"`
	Summary     string                   `json:"summary"`
	GoodsType   int                      `json:"category_id"`
	Logo        string                   `json:"logo"`
	WindowLogo  string                   `json:"window_logo"`
	GoodsImgs   []map[string]string      `json:"window_slides"`
	RespoUrl    string                   `json:"respo_url"`
	UnitPrice   float64                  `json:"unit_price"`
	Water       int                      `json:"water"`
	Products    []map[string]interface{} `json:"products"`
	LabelIds    []int                    `json:"label_ids"`
	Enable      int                      `json:"enable"`
	AuditStatus int                      `json:"audit_status"`
	OnShelf     int                      `json:"on_shelf"`
	Extra       interface{}              `json:"extra"`
}

type PublishGoodsResp struct {
	Id       int            `json:"id"`
	Products []GoodsProduct `json:"products"`
}

type PublishGoodsInfoReq struct {
	ConsoleUid int `json:"console_uid"`
	Id         int `json:"id"`
}

type GoodsProduct struct {
	Id    int     `json:"id"`
	Price float64 `json:"unit_price"`
}

type PublishGoodsInfo struct {
	Id            int                      `json:"id"`
	Title         string                   `json:"title"`
	Description   string                   `json:"description"`
	GoodsType     int                      `json:"category_id"`
	Logo          string                   `json:"logo"`
	WindowLogo    string                   `json:"window_logo"`
	GoodsImgs     []map[string]string      `json:"slides_arr"`
	Water         int                      `json:"water"`
	Products      []map[string]interface{} `json:"products"`
	ProductsInfo  []GoodsProduct
	Labels        []Label     `json:"labels"`
	Ext           interface{} `json:"ext"`
	AuditStatus   int         `json:"audit_status"`
	ServiceConfig struct {
		GiveMonth int `json:"give_month"`
	} `json:"service_config"`
	OnShelf int `json:"on_shelf"`
}

type GoodsLabelsReq struct {
	Title    string `json:"title"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
}

type Label struct {
	Id         int    `json:"id"`
	Title      string `json:"title"`
	GoodsCount int    `json:"goods_count"`
	CreatedAt  string `json:"created_at"`
}

type GoodsLabelsResp struct {
	CurrentPage int     `json:"current_page"`
	List        []Label `json:"data"`
	LastPage    int     `json:"last_page"`
	Total       int     `json:"total"`
}

type AddLabelReq struct {
	Title string `json:"title"`
}

type ChangeGoodsStatusReq struct {
	ConsoleUid int `json:"console_uid"`
	GoodsId    int `json:"goods_id"`
	Status     int `json:"on_shelf"`
}

func (s ZpkMarketService) PublishGoods(p PublishGoodsReq) (*PublishGoodsResp, error) {
	var result PublishGoodsResp
	err := postGoods(s, "/zpk-market/goods/publish", p, &result)
	if err != nil {
		return nil, err
	}
	if result.Id <= 0 {
		return nil, errors.New("市场未返回有效商品 ID")
	}
	return &result, nil
}
func (s ZpkMarketService) PublishGoodsInfo(p PublishGoodsInfoReq) (*PublishGoodsInfo, error) {
	var result PublishGoodsInfo
	err := postGoods(s, "/zpk-market/goods/publish-detail", p, &result)
	if err != nil {
		return nil, err
	}
	if result.Id != p.Id {
		return nil, errors.New("市场返回的商品 ID 不匹配")
	}
	return &result, nil
}
func (s ZpkMarketService) GoodsLabels(p GoodsLabelsReq) (*GoodsLabelsResp, error) {
	var result GoodsLabelsResp
	err := postGoods(s, "/zpk-market/goods/labels", p, &result)
	return &result, err
}
func (s ZpkMarketService) ChangeGoodsStatus(p ChangeGoodsStatusReq) error {
	return postGoods[any](s, "/zpk-market/goods/publish-shelf", p, nil)
}
func postGoods[T any](s ZpkMarketService, path string, p any, result *T) error {
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	var params map[string]interface{}
	if err := json.Unmarshal(payload, &params); err != nil {
		return err
	}
	return postSigned(s, path, params, result)
}

type GoodsBatchListReq struct {
	GoodsIds []int `json:"goods_ids"`
}
type GoodsListItem struct {
	Id           int    `json:"id"`
	ConsoleUid   int64  `json:"user_id"`
	OnShelf      int    `json:"on_shelf"`
	AuditStatus  int    `json:"audit_status"`
	AuditMessage string `json:"audit_message"`
}

func (s ZpkMarketService) GoodsBatchList(p GoodsBatchListReq) ([]GoodsListItem, error) {
	result := make([]GoodsListItem, 0)
	err := postGoods(s, "/zpk-market/goods/publish-batch", p, &result)
	return result, err
}
