package goods

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	attachlogic "github.com/w7panel/w7panel-zpk/app/respo/logic/attach"
	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	zpk_market "github.com/w7panel/w7panel-zpk/common/service/w7/zpk-market"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"gorm.io/gen/field"
)

const FormulaVersionElse = 9999
const servicePackageEnable = 2

type goodsDependency struct {
	Identifie string `json:"identifie"`
	GoodsID   int    `json:"goods_id"`
	Required  bool   `json:"required"`
}

func uploadFormulaImage(formula *formulalogic.Formula) (string, error) {
	imgFile, err := attachlogic.GetLocalClient().GetFile(formula.GetIconRelativePath())
	if err != nil {
		imgFile, err = os.Open(facade.GetConfig().GetString("setting.depot.default_icon_path"))
		if err != nil {
			return "", err
		}
	}
	defer imgFile.Close()
	host := "console.w7.cc"
	ticket, err1 := w7.W7CloudAttach.GetJsTicketByHost(host)
	if err1 != nil && err1.IsError() {
		return "", err1
	}

	img, err := w7.W7CloudAttach.UploadImg(ticket, imgFile, imgFile.Name())
	if err != nil {
		return "", err
	}

	if img == nil || strings.TrimSpace(img.Attach.Path) == "" {
		return "", errors.New("上传商品图标未返回有效路径")
	}
	return img.Attach.Path, nil
}

func PublishGoods(formula *formulalogic.Formula, publishGoodsReq zpk_market.PublishGoodsReq) error {
	iconPath, err := uploadFormulaImage(formula)
	if err != nil {
		return err
	}
	publishGoodsReq.Logo = iconPath
	publishGoodsReq.WindowLogo = iconPath
	publishGoodsReq.GoodsImgs = []map[string]string{
		map[string]string{
			"url": iconPath,
		},
	}

	tags, err := dao.Q.TagFormula.Preload(dao.Q.TagFormula.Tag).Where(dao.Q.TagFormula.FormulaID.Eq(formula.ID)).Find()
	if err != nil {
		return err
	}
	if len(tags) == 0 {
		return errors.New("请先设置制品分类")
	}
	if len(tags) > 1 {
		tags = tags[:1]
	}
	goodsTags, err := w7.ZpkMarketSdk.GoodsLabels(zpk_market.GoodsLabelsReq{
		Page:     1,
		PageSize: 10000,
	})
	if err != nil {
		return err
	}
	goodsTagNameIdMap := make(map[string]int)
	for _, item := range goodsTags.List {
		goodsTagNameIdMap[item.Title] = item.Id
	}
	for _, item := range tags {
		tagName := strings.Trim(item.Tag.Name, " ")
		if _, exists := goodsTagNameIdMap[tagName]; !exists {
			return fmt.Errorf("市场未配置分类 %q，请先在市场创建该分类", tagName)
		}
		publishGoodsReq.LabelIds = append(publishGoodsReq.LabelIds, goodsTagNameIdMap[tagName])
	}

	publishGoodsReq.Title = formula.Manifest.Application.Name
	publishGoodsReq.Summary = formula.Manifest.Application.Description
	if publishGoodsReq.Summary == "" {
		publishGoodsReq.Summary = publishGoodsReq.Title
	}
	publishGoodsReq.Description = publishGoodsReq.Summary

	enableServicePackageFee := formula.Setting != nil && formula.Setting.EnableServicePackageFee
	servicePackages := make([]accessor.ServicePackage, 0)
	if enableServicePackageFee && formula.ServicePackages != nil && formula.ServicePackages.List != nil {
		for _, item := range formula.ServicePackages.List {
			if item.IsEnable == servicePackageEnable {
				servicePackages = append(servicePackages, item)
			}
		}
	}
	servicePackagesContent, err := json.Marshal(servicePackages)
	if err != nil {
		return err
	}
	versionPrices := make([]accessor.VersionPriceInfo, 0)
	if formula.VersionPrices != nil && formula.VersionPrices.List != nil {
		versionPrices = formula.VersionPrices.List
	}
	versionPricesContent, err := json.Marshal(versionPrices)
	if err != nil {
		return err
	}

	var crossUpgradeFormulaContent []byte
	supportCrossUpgrade := 0
	if formula.Setting != nil && formula.Setting.SupportCrossUpgrade {
		supportCrossUpgrade = 1
		crossUpgradeFormulas := make([]accessor.CrossUpgradeFormula, 0)
		if formula.CrossUpgradeFormulas != nil && formula.CrossUpgradeFormulas.List != nil {
			crossUpgradeFormulas = formula.CrossUpgradeFormulas.List
		}
		crossUpgradeFormulaContent, err = json.Marshal(crossUpgradeFormulas)
		if err != nil {
			return err
		}
	}

	productTitle := publishGoodsReq.Title
	var boundID int
	if formula.GoodsId > 0 {
		info, err := w7.ZpkMarketSdk.PublishGoodsInfo(zpk_market.PublishGoodsInfoReq{
			ConsoleUid: publishGoodsReq.ConsoleUid,
			Id:         int(formula.GoodsId),
		})
		if err != nil {
			return err
		}
		publishGoodsReq.Id = int(formula.GoodsId)
		if len(info.Products) != 1 {
			return errors.New("市场商品必须有且仅有一个支付规格")
		}
		product := info.Products[0]
		boundID = product.Id
		if formula.GoodsProductId > 0 && int(formula.GoodsProductId) != boundID {
			return errors.New("制品与市场支付规格不一致，请核对商品绑定")
		}
		if strings.TrimSpace(product.Title) != "" {
			productTitle = product.Title
		}
	}
	// 规格 ID 由市场按本地商品绑定补齐。
	publishGoodsReq.Products = []zpk_market.GoodsProduct{{Title: productTitle, Price: formula.InstallServiceFee}}
	publishGoodsExtra := map[string]interface{}{
		"respo_identify":         formula.Name,
		"respo_latest_version":   formula.Version,
		"service_packages":       string(servicePackagesContent),
		"version_prices":         string(versionPricesContent),
		"support_cross_upgrade":  supportCrossUpgrade,
		"cross_upgrade_formulas": string(crossUpgradeFormulaContent),
	}
	if formula.Setting != nil {
		publishGoodsExtra["trial_enabled"] = formula.Setting.TrialEnabled
		publishGoodsExtra["trial_days"] = formula.Setting.TrialDays
	}
	for key, value := range buildApplicationTypeExtra(*formula.Manifest) {
		publishGoodsExtra[key] = value
	}
	publishGoodsReq.Ext = map[string]any{
		"respo_url": fmt.Sprintf("https://%s/zpk/respo/info/%s", facade.GetConfig().GetString("setting.depot.external_domain"), formula.Name),
		"extra":     publishGoodsExtra,
	}

	goods, err := w7.ZpkMarketSdk.PublishGoods(publishGoodsReq)
	if err != nil {
		return err
	}

	if boundID > 0 && goods.Products[0].Id != boundID {
		return errors.New("市场返回的支付规格与原绑定不一致")
	}
	return savePublishedGoods(formula, entity.Formula{
		GoodsID:        int32(goods.Id),
		GoodsProductID: int32(goods.Products[0].Id),
		RemoteUID:      int32(publishGoodsReq.ConsoleUid),
	})
}

func savePublishedGoods(formula *formulalogic.Formula, metadata entity.Formula) error {
	q := dao.Q.Formula
	result, err := q.Where(q.ID.Eq(formula.ID),
		field.Or(q.GoodsID.IsNull(), q.GoodsID.Eq(0), q.GoodsID.Eq(metadata.GoodsID)),
		field.Or(q.GoodsProductID.IsNull(), q.GoodsProductID.Eq(0), q.GoodsProductID.Eq(metadata.GoodsProductID)),
		field.Or(q.RemoteUID.IsNull(), q.RemoteUID.Eq(0), q.RemoteUID.Eq(metadata.RemoteUID))).Updates(metadata)
	if err != nil {
		return err
	}
	if result.RowsAffected == 0 {
		// MySQL 对值未变化的更新也可能返回 0。
		row, err := q.Where(q.ID.Eq(formula.ID)).First()
		if err != nil {
			return err
		}
		if row.GoodsID != metadata.GoodsID || row.GoodsProductID != metadata.GoodsProductID || row.RemoteUID != metadata.RemoteUID {
			return errors.New("制品的市场绑定已变化，请刷新后核对")
		}
	}
	return nil
}

func buildApplicationTypeExtra(manifest commonlogic.Manifest) map[string]interface{} {
	extra := map[string]interface{}{
		"application_type": manifest.Application.Type,
	}
	dependencies := buildGoodsDependencies(manifest)
	if len(dependencies) > 0 {
		extra["dependencies"] = dependencies
	}
	if manifest.Application.Type == commonlogic.GatewayPluginApp {
		extra["plugin_type"] = manifest.Platform.GatewayPlugin.Category
	}
	if manifest.Application.Type == commonlogic.TraditionApp {
		platform := manifest.Platform
		config := platform.Tradition
		if config == nil {
			config = &commonlogic.Tradition{}
		}
		image := ""
		for _, c := range platform.ContainerV2s {
			if !c.IsInitContainer {
				image = strings.TrimSpace(c.Image)
				break
			}
		}
		extra["support_version"] = strings.Join(config.ImageVersions, ",")
		extra["env_language"] = config.ImageLanguage
		extra["image"] = image
	}
	return extra
}

func buildGoodsDependencies(manifest commonlogic.Manifest) []goodsDependency {
	dependencies := make([]goodsDependency, 0, len(manifest.Platform.Depends))
	seen := make(map[string]struct{}, len(manifest.Platform.Depends))
	for _, dependency := range manifest.Platform.Depends {
		if dependency.Type != "out" {
			continue
		}
		identify := dependency.Identifie
		goodsID := dependency.GoodsID
		if identify == "" || goodsID <= 0 {
			continue
		}
		if _, exists := seen[identify]; exists {
			continue
		}
		seen[identify] = struct{}{}
		dependencies = append(dependencies, goodsDependency{
			Identifie: identify,
			GoodsID:   goodsID,
			Required:  dependency.Required,
		})
	}
	return dependencies
}
