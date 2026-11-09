package devcenter

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/w7panel/w7panel-zpk/common/service/w7/base"
)

const W7ZpkGoodsCategoryId = 13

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

type Label struct {
	Id         int    `json:"id"`
	Title      string `json:"title"`
	GoodsCount int    `json:"goods_count"`
	CreatedAt  string `json:"created_at"`
}

type GoodsService struct {
	base.Base
}

func (s GoodsService) PublishGoodsInfo(publishGoodsInfoReq PublishGoodsInfoReq) (*PublishGoodsInfo, error) {
	convertSign, err := s.ConvertRequestSign(map[string]string{}, s.BaseUrl)
	if err != nil {
		return nil, err
	}

	client := &http.Client{
		Timeout: 30 * time.Second,
	}

	req, err := http.NewRequest("POST", s.BaseUrl+"/v2/api/publish-goods/detail/"+strconv.Itoa(publishGoodsInfoReq.Id), bytes.NewReader(convertSign))
	if err != nil {
		return nil, err
	}
	if base.DefaultUserAgent != "" {
		req.Header.Set("User-Agent", base.DefaultUserAgent)
	}
	req.Header.Set("x-requested-with", "XMLHttpRequest")
	req.Header.Set("uid", strconv.Itoa(int(publishGoodsInfoReq.ConsoleUid)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	statusCode := resp.StatusCode
	if statusCode != 200 {
		var apiError base.ApiError
		err = json.Unmarshal(respBody, &apiError)
		if err != nil {
			return nil, err
		}
		return nil, apiError
	}

	var publishResp *PublishGoodsInfo
	err = json.Unmarshal(respBody, &publishResp)
	if err != nil {
		return nil, err
	}
	if publishResp.Products != nil {
		publishResp.ProductsInfo = make([]GoodsProduct, 0)
		for _, item := range publishResp.Products {
			price, exists := item["unit_price"]
			if !exists {
				continue
			}
			id, exists := item["id"]
			if !exists {
				continue
			}

			publishResp.ProductsInfo = append(publishResp.ProductsInfo, GoodsProduct{
				Price: price.(float64),
				Id:    int(id.(float64)),
			})
		}
	}

	return publishResp, nil
}
