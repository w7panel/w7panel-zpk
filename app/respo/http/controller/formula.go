package controller

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/w7panel/w7panel-zpk/app/respo/logic"
	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/app/respo/logic/helm"
	"github.com/w7panel/w7panel-zpk/app/respo/logic/zpkmarket"
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/w7panel/w7panel-zpk/common/function"
	logic2 "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	"github.com/w7panel/w7panel-zpk/common/service/w7/devcenter"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"github.com/we7coreteam/w7-rangine-go/v2/src/core/err_handler"
	"gorm.io/gen/field"
	v1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

type Formula struct {
	Abstract
}

func formulaRuntimeContextResponse(title string, dynamicValues map[string]interface{}) gin.H {
	return gin.H{
		"title":          title,
		"dynamic_values": dynamicValues,
	}
}

func (c Formula) Add(ctx *gin.Context) {
	type ParamsValidate struct {
		Identifie   string `form:"identifie" json:"identifie" binding:"required"`
		FormulaType string `form:"formula_type" json:"formula_type"`
	}
	params := ParamsValidate{}
	if !c.Validate(ctx, &params) {
		return
	}
	// Keep the historical underscore-to-dash conversion for API clients that
	// created artifacts before identifier validation was introduced. New UI
	// input is restricted before it reaches this endpoint.
	if err := formulalogic.ValidateIdentifie(strings.ReplaceAll(params.Identifie, "_", "-")); err != nil {
		c.JsonResponseWithError(ctx, err, http.StatusBadRequest)
		return
	}

	depotLogin := c.getDepot()
	err := depotLogin.AddFormulaWithType(params.Identifie, "1.0.0", logic2.User{}.GetUser(ctx), params.FormulaType)
	if errors.Is(err, formulalogic.ErrUnsupportedDevelopmentType) {
		c.JsonResponseWithError(ctx, err, http.StatusBadRequest)
		return
	}
	if errors.Is(err, formulalogic.ErrFormulaTypeConflict) {
		c.JsonResponseWithError(ctx, err, http.StatusConflict)
		return
	}
	if err != nil {
		c.JsonResponseWithError(ctx, err, 500)
		return
	}

	reference, err := (logic.FormulaDocument{}).Ensure(ctx.Request.Context(), params.Identifie, (logic2.User{}).GetUser(ctx))
	if err != nil {
		c.JsonResponseWithError(ctx, fmt.Errorf("制品已创建，默认文档初始化未完成，请重试：%w", err), 503)
		return
	}
	c.JsonResponseWithoutError(ctx, gin.H{"document_ref": reference})
}

func (c Formula) BaseInfo(ctx *gin.Context) {
	type ParamsValidate struct {
		Identifie string `form:"identifie" json:"identifie" binding:"required"`
	}
	params := ParamsValidate{}
	if !c.Validate(ctx, &params) {
		return
	}

	depotLogin := c.getDepot()
	formula, err := depotLogin.GetFormula(params.Identifie, "", nil)
	if err != nil {
		c.JsonResponseWithServerError(ctx, err)
		return
	}
	latestVersion, _ := dao.Q.Version.Where(dao.Q.Version.FormulaID.Eq(formula.ID)).Order(dao.Q.Version.ID.Desc()).First()
	if latestVersion != nil {
		formula.Version = latestVersion.Name
	}
	c.JsonResponseWithoutError(ctx, map[string]interface{}{"latest_version": formula.Version})
}

// ImportRemoteChildApplications downloads complete remote child application manifests for
// the editor. The editor owns the parent manifest and child-file writes, so
// this endpoint only returns the downloaded application manifests.
func (c Formula) ImportRemoteChildApplications(ctx *gin.Context) {
	type ParamsValidate struct {
		Dependency logic2.Depend `form:"dependency" json:"dependency" binding:"required"`
	}
	params := ParamsValidate{}
	if !c.Validate(ctx, &params) {
		return
	}
	if params.Dependency.Identifie == "" {
		c.JsonResponseWithError(ctx, errors.New("依赖制品标识不能为空"), http.StatusBadRequest)
		return
	}
	manifests, err := formulalogic.ImportRemoteChildApplicationsFromRemoteDepend(
		ctx.Request.Context(),
		params.Dependency,
	)
	if err != nil {
		c.JsonResponseWithError(ctx, err, http.StatusInternalServerError)
		return
	}

	result := make(map[string]string, len(manifests))
	for _, manifest := range manifests {
		if manifest == nil || manifest.Application.Identifie == "" {
			continue
		}
		content, marshalErr := yaml.Marshal(manifest)
		if marshalErr != nil {
			c.JsonResponseWithError(ctx, marshalErr, http.StatusInternalServerError)
			return
		}
		result[manifest.Application.Identifie] = string(content)
	}
	c.JsonResponseWithoutError(ctx, gin.H{"manifests": result})
}

func (c Formula) Info(ctx *gin.Context) {
	params := formulaInstallDetailParams{}
	if !c.Validate(ctx, &params) {
		return
	}
	depotLogin := c.getDepot()
	formula, err := depotLogin.GetFormula(params.Identifie, params.Version, nil)
	if err != nil {
		c.JsonResponseWithError(ctx, err, 500)
		return
	}

	if params.ConfigurationOnly {
		c.respondFormulaConfiguration(ctx, formula)
		return
	}

	consoleUid := logic2.User{}.GetConsoleUid(ctx)
	if consoleUid == 0 && ctx.GetString("appid") != "" {
		consoleUid = params.ConsoleUid
	}
	marketInfo, ok := c.authorizeFormulaInstallDetail(ctx, &params, formula, consoleUid)
	if !ok {
		return
	}

	if marketInfo.FormulaIdentify != "" && marketInfo.FormulaIdentify != formula.Name {
		slog.Info("switch formula by order binding",
			"requested_formula_identify", formula.Name,
			"target_formula_identify", marketInfo.FormulaIdentify,
			"order_sn", params.OrderSn,
		)
		formula, err = depotLogin.GetFormula(marketInfo.FormulaIdentify, params.Version, nil)
		if err != nil {
			c.JsonResponseWithError(ctx, err, 500)
			return
		}
		params.CurVersion = formula.Version
	}

	var version *entity.Version
	if params.CurVersion != "" {
		if params.IsUpgrade > 0 {
			version, _ = logic.Version{}.FindNextUpgrade(formula, params.CurVersion, marketInfo.Version)
		} else {
			version, _ = dao.Version.
				Where(dao.Version.FormulaID.Eq(formula.ID)).
				Where(dao.Q.Version.Name.Eq(params.CurVersion)).
				Where(dao.Q.Version.PublishStatus.In(formulalogic.FormulaPublishStatusSuccess, 0)).
				First()
		}
	}
	if version == nil && marketInfo.Version != "" {
		version, _ = dao.Version.Where(dao.Version.Name.Eq(marketInfo.Version)).First()
	}
	if version == nil {
		version, _ = dao.Version.Where(dao.Version.ID.Eq(formula.LatestVersionId)).First()
	}
	if params.CurVersion != "" && version != nil && version.ID != formula.VersionId {
		formula, err = depotLogin.GetFormula(formula.Name, version.Name, nil)
		if err != nil {
			c.JsonResponseWithError(ctx, err, 500)
			return
		}
	}
	supportCluster, supportErr := zpkmarket.GetFormulaClusterSupport(ctx.Request.Context(), *formula)
	if supportErr != nil {
		c.JsonResponseWithServerError(ctx, supportErr)
		return
	}
	schemaHttp := "https://"
	_ = depotLogin.GetFormulaBackendZipDownloadUrl(formula, false)
	zipUrl := depotLogin.GetFormulaBackendZipDownloadUrl(formula, true)
	domain := facade.GetConfig().GetString("setting.depot.external_domain")
	webzipUrl := map[string]string{}
	if len(formula.WebZipPaths) > 0 {
		for k, v := range formula.WebZipPaths {
			token := function.GetRandomString(20)
			dUrl := fmt.Sprintf("https://%s/zpk/zip/download/%s", domain, token)
			depotLogin.DownloadMapping.Store(token, v)
			webzipUrl[k] = dUrl
		}
	}
	responseManifestIndex := 0
	responseManifest := *formula.AllManifest[responseManifestIndex]
	if params.CName != "" {
		for index, item := range formula.AllManifest {
			if item.Application.Identifie == params.CName {
				responseManifestIndex = index
				responseManifest = *item
				break
			}
		}
	}
	if responseManifestIndex == 0 {
		dependencyOrderBindings, dependencyErr := zpkmarket.GetFormulaInfoDependencyOrderBindings(
			consoleUid,
			params.OrderSn,
			responseManifest,
			formula.AllManifest,
			false,
		)
		if dependencyErr != nil {
			c.JsonResponseWithError(ctx, dependencyErr, http.StatusInternalServerError)
			return
		}
		if err = formulalogic.ConfigureManifestExternalDependencies(&responseManifest, dependencyOrderBindings); err != nil {
			c.JsonResponseWithError(ctx, err, http.StatusInternalServerError)
			return
		}
	}
	formula.AllManifest[responseManifestIndex] = &responseManifest
	formula.Manifest = formula.AllManifest[0]

	configuration, err := buildFormulaConfiguration(formula, params.CName)
	if err != nil {
		c.JsonResponseWithServerError(ctx, err)
		return
	}
	installFormulas := buildFormulaInstallInfos(formula, configuration.InstallFormulas)

	servicePackages := make([]devcenter.NotAppServicePackage, 0)
	if formula.ServicePackages != nil && formula.ServicePackages.List != nil {
		servicePackages = formula.ServicePackages.List
	}
	versionPrices := make([]devcenter.NotAppBranchVersionPriceInfo, 0)
	if formula.VersionPrices != nil && formula.VersionPrices.List != nil {
		versionPrices = formula.VersionPrices.List
	}
	crossUpgradeFormulas := make([]accessor.CrossUpgradeFormula, 0)
	if formula.Setting != nil && formula.Setting.SupportCrossUpgrade && formula.CrossUpgradeFormulas != nil && formula.CrossUpgradeFormulas.List != nil {
		for _, item := range formula.CrossUpgradeFormulas.List {
			item.Icon = "/zpk/zip/icon/" + item.Identifie
			crossUpgradeFormulas = append(crossUpgradeFormulas, item)
		}
	}
	ticket, _ := formulalogic.CreateTicket(formulalogic.TicketInfo{
		FormulaId:      formula.ID,
		ConsoleUid:     consoleUid,
		FormulaVersion: version.Name,
		FormulaType:    formula.Manifest.Application.Type,
		OrderSn:        params.OrderSn,
		IsUpgrade:      params.IsUpgrade > 0,
		Reinstall:      params.Reinstall,
		Domain:         params.Domain,
		AppIdentify:    params.AppIdentify,
	})

	manifestContent := marshalFormulaInfoManifest(responseManifest, params.FullManifest)
	infoPath := replaceFormulaIdentifieInInfoPath(ctx.Request.URL.Path, params.Identifie, formula.Name)
	infoURL := fmt.Sprintf("%s%s%s", schemaHttp, domain, infoPath)
	query := url.Values{}
	if params.OrderSn != "" {
		query.Set("order_sn", params.OrderSn)
	}
	if len(query) > 0 {
		infoURL += "?" + query.Encode()
	}

	helmOptions := zpkmarket.BuildHelmOptions(
		formula.Manifest.Application,
		facade.GetConfig().GetString("setting.depot_market.frontend_url"),
		formula.GoodsId,
		params.OrderSn,
	)

	if migration := helm.WithResourceMetadataMigration(*formula.Manifest, formula.AllManifest); migration != nil {
		helmOptions = append(helmOptions, migration)
	}
	artifactURL := fmt.Sprintf("%s%s%s", schemaHttp, domain, infoPath)
	helmOptions = append(helmOptions, helm.BuildResourceSellerHelmOptions(formula.Manifest.Application, artifactURL)...)
	// TODO: 新版面板发布后取消下一行注释，确保在所有动态菜单追加完成后切换 API 组。
	// helmOptions = append(helmOptions, helm.WithPanelAPIGroupMigration())

	response := gin.H{
		"info_url":               infoURL,
		"zip_url":                zipUrl,
		"manifest":               manifestContent,
		"version":                version,
		"webzip_url":             webzipUrl,
		"icon_url":               fmt.Sprintf("%s%s%s", schemaHttp, domain, formula.Icon),
		"install_service_fee":    configuration.InstallServiceFee,
		"service_packages":       servicePackages,
		"version_prices":         versionPrices,
		"cross_upgrade_formulas": crossUpgradeFormulas,
		"ticket":                 ticket,
		"service_expire":         marketInfo.FormulaExpire,
		"goods_id":               configuration.GoodsID,
		"helm_url":               helm.GetFormulaDynamicHelmDownloadURL(depotLogin, formula, helmOptions...),
		"tags":                   formula.Tags,
		"install_formulas":       installFormulas,
		"formula_type":           formula.Manifest.Application.Type,
		"support_cluster":        supportCluster,
	}
	if params.FullManifest {
		// `helmURL` is the URL of the packaged root chart. It must not be
		// inserted into `helm_urls`, whose entries describe the individual
		// applications' own Helm attachments.
		childManifests, helmURLs, zipURLs := buildCompleteFormulaInfo(formula, depotLogin)
		response["child_manifests"] = childManifests
		response["helm_urls"] = helmURLs
		response["zip_urls"] = zipURLs
	}
	ctx.Header("Cache-Control", "no-store")
	c.JsonResponseWithoutError(ctx, response)
}

func (c Formula) Detail(ctx *gin.Context) {
	type ParamsValidate struct {
		Identifie string `uri:"id" binding:"required"`
		Version   string `uri:"version"`
	}
	params := ParamsValidate{}
	if !c.Validate(ctx, &params) {
		return
	}

	depotLogin := c.getDepot()
	formula, err := depotLogin.GetFormula(params.Identifie, params.Version, logic2.User{}.GetUser(ctx))
	if err_handler.Found(err) {
		c.JsonResponseWithError(ctx, err, 500)
		return
	}

	var versionList []map[string]interface{}
	err = dao.Version.
		Where(dao.Version.FormulaID.Eq(formula.ID)).
		Limit(10).Select(dao.Version.Name, dao.Version.ID, dao.Version.Description).
		Where(dao.Q.Version.PublishStatus.In(formulalogic.FormulaPublishStatusSuccess, 0)).
		Order(dao.Version.ID.Desc()).
		Scan(&versionList)
	if err != nil {
		c.JsonResponseWithError(ctx, err, 500)
		return
	}

	readme := ""
	if formula.Readme != nil {
		readme = *formula.Readme
	}
	c.JsonResponseWithoutError(ctx, gin.H{
		"title":        formula.Manifest.Application.Name,
		"description":  formula.Manifest.Application.Description,
		"icon":         formula.Icon,
		"mds":          gin.H{"readme.md": readme},
		"version_list": versionList,
	})
	return
}

func (c Formula) Delete(ctx *gin.Context) {
	type ParamsValidate struct {
		Identifie string `form:"identifie" binding:"required"`
	}
	params := ParamsValidate{}
	if !c.Validate(ctx, &params) {
		return
	}

	depotLogin := c.getDepot()
	formula, err := depotLogin.GetFormula(params.Identifie, "", logic2.User{}.GetUser(ctx))
	if err != nil {
		c.JsonResponseWithError(ctx, err, 500)
		return
	}

	err = depotLogin.DeleteFormula(formula)
	if err != nil {
		c.JsonResponseWithError(ctx, err, 500)
		return
	}

	c.JsonSuccessResponse(ctx)
}

// SelectableList defaults to install-once dependencies; child import can include all applications.
func (c Formula) SelectableList(ctx *gin.Context) {
	type paramsValidate struct {
		InstallOnlyOnce bool    `form:"install_only_once,default=true"`
		Limit           int     `form:"limit,default=8" binding:"omitempty"`
		Page            int     `form:"page,default=1" binding:"omitempty,gt=0"`
		Keyword         string  `form:"keyword" binding:"omitempty"`
		Status          []int32 `form:"status"`
	}
	params := paramsValidate{}
	if !c.Validate(ctx, &params) {
		return
	}
	if params.Page < 1 {
		params.Page = 1
	}
	if params.Limit < 1 {
		params.Limit = 8
	}
	if len(params.Status) == 0 {
		params.Status = []int32{formulalogic.FORMULA_DISPLAY, formulalogic.FORMULA_RECOMMEND}
	}

	query := dao.Q.Formula.Preload(dao.Formula.Version).
		Where(dao.Q.Formula.Status.In(params.Status...)).
		Order(dao.Q.Formula.ID.Desc())
	if params.Keyword != "" {
		pattern := "%" + params.Keyword + "%"
		query = query.Where(field.Or(
			dao.Q.Formula.Title.Like(pattern),
			dao.Q.Formula.Name.Like(pattern),
		))
	}
	formulaList, err := query.Find()
	if err != nil {
		c.JsonResponseWithError(ctx, err, http.StatusInternalServerError)
		return
	}

	depot := c.getDepot()
	items := make([]formulaSelectableListItem, 0, len(formulaList))
	for _, formula := range formulaList {
		installOnlyOnce, metadataErr := depot.FormulaInstallOnlyOnce(formula)
		if metadataErr != nil {
			slog.Warn("load selectable formula metadata failed", "formula", formula.Name, "err", metadataErr)
			continue
		}
		if params.InstallOnlyOnce && !installOnlyOnce {
			continue
		}
		items = append(items, formulaSelectableListItem{
			Name:            formula.Title,
			Identifie:       formula.Name,
			Version:         formula.Version,
			InstallOnlyOnce: installOnlyOnce,
			GoodsID:         formula.GoodsID,
		})
	}

	total := len(items)
	start, end := selectableListPageBounds(params.Page, params.Limit, total)
	c.JsonResponseWithoutError(ctx, gin.H{
		"total":  total,
		"limit":  params.Limit,
		"page":   params.Page,
		"list":   items[start:end],
		"webUrl": "https://" + facade.GetConfig().GetString("setting.depot.external_domain") + "/zpk",
	})
}

func (c Formula) List(ctx *gin.Context) {
	depotLogin := c.getDepot()
	type ParamsValidate struct {
		Limit       int     `form:"limit,default=30" binding:"omitempty"`
		Page        int     `form:"page,default=1" binding:"omitempty,gt=0"`
		Tag         string  `form:"tag" binding:"omitempty"`
		Keyword     string  `form:"keyword" binding:"omitempty"`
		Sort        string  `form:"sort,default=new" binding:"omitempty,oneof=hot new"`
		Status      []int32 `form:"status"`
		Owner       bool    `form:"owner"`
		FormulaType string  `form:"formula_type"`
	}
	params := ParamsValidate{}
	if !c.Validate(ctx, &params) {
		return
	}
	if params.FormulaType != "" && !formulalogic.IsDevelopmentType(params.FormulaType) {
		c.JsonResponseWithError(ctx, formulalogic.ErrUnsupportedDevelopmentType, http.StatusBadRequest)
		return
	}
	if params.Page < 1 {
		params.Page = 1
	}
	if len(params.Status) == 0 {
		params.Status = append(params.Status, formulalogic.FORMULA_DISPLAY)
		params.Status = append(params.Status, formulalogic.FORMULA_RECOMMEND)
	}

	type ResultNode struct {
		Name                 string                 `json:"name"`
		Description          string                 `json:"description"`
		Identifie            string                 `json:"identifie"`
		Icon                 string                 `json:"icon"`
		Tag                  []entity.Tag           `json:"tag"`
		InstallTotal         int32                  `json:"install_total"`
		Version              *entity.Version        `json:"version"`
		Status               int32                  `json:"status"`
		InstallOnlyOnce      bool                   `json:"install_only_once"`
		RemoteFormulaInfoURL string                 `json:"remote_formula_info_url"`
		AuditStatus          int32                  `json:"audit_status"`
		AuditRemark          string                 `json:"audit_remark"`
		Annotation           map[string]interface{} `yaml:"annotation" json:"annotation"`
		InstallUsersAvatar   []string               `json:"install_users_avatar"`
		GoodsId              int32                  `json:"goods_id"`
		InstallServiceFee    float64                `json:"install_service_fee"`
	}

	var user *entity.RegistryUser
	if params.Owner {
		user = logic2.User{}.GetUser(ctx)
		if user == nil {
			params.Owner = false
		}
	}

	var result []ResultNode
	query := dao.Q.Formula.WithContext(ctx.Request.Context())
	if params.Owner {
		query = query.Where(
			field.Or(
				dao.Q.Formula.RemoteFormulaInfoURL.Eq(""),
				dao.Q.Formula.RemoteFormulaInfoURL.IsNull(),
			),
		)
	}
	query = query.Where(dao.Q.Formula.Status.In(params.Status...))
	if params.Tag != "" {
		searchTag, _ := dao.Q.Tag.Where(dao.Q.Tag.Name.Eq(params.Tag)).First()
		if searchTag == nil {
			c.JsonResponseWithError(ctx, errors.New("分类不存在"), 500)
			return
		}
		tags := dao.Q.TagFormula
		query = query.Where(query.Columns(dao.Q.Formula.ID).In(
			tags.Select(tags.FormulaID).Where(tags.TagID.Eq(searchTag.ID)),
		))
	}
	if params.Keyword != "" {
		query = query.Where(dao.Q.Formula.Title.Like("%" + params.Keyword + "%"))
	}
	if params.Sort == "new" {
		query = query.Order(dao.Formula.ID.Desc())
	}
	if params.Sort == "hot" {
		query = query.Order(dao.Formula.Status.Desc(), dao.Formula.InstallTotal.Desc())
	}
	isAdminUser := false
	if user != nil {
		isAdminUser = logic2.User{}.IsAdminUser(user)
		if !isAdminUser {
			query = query.Where(dao.Q.Formula.UserID.Eq(user.ID))
		}
	}

	var formulaList []*entity.Formula
	var total int64
	var err error
	if params.FormulaType != "" {
		if params.Limit < 1 {
			params.Limit = 30
		}
		formulaList, total, err = depotLogin.ListByDevelopmentType(ctx.Request.Context(), query, params.FormulaType, params.Page, params.Limit)
	} else {
		formulaList, total, err = query.Preload(dao.Formula.Tag, dao.Formula.Version).FindByPage((params.Page-1)*params.Limit, params.Limit)
	}
	if err != nil {
		c.JsonResponseWithError(ctx, err, http.StatusInternalServerError)
		return
	}
	if formulaList != nil {
		for _, item := range formulaList {
			formula, err := depotLogin.GetFormula(item.Name, "", user)
			if err == nil {
				resultItem := ResultNode{
					Name:                 item.Title,
					Description:          formula.Manifest.Application.Description,
					Identifie:            item.Name,
					Icon:                 formula.Icon,
					Tag:                  item.Tag,
					Version:              item.Version,
					Status:               item.Status,
					InstallOnlyOnce:      formula.Manifest.Application.InstallOnlyOnce,
					AuditStatus:          0,
					AuditRemark:          "",
					RemoteFormulaInfoURL: "",
					Annotation:           formula.Manifest.Application.Annotation,
					GoodsId:              item.GoodsID,
					InstallServiceFee:    item.InstallServiceFee,
				}
				result = append(result, resultItem)
			}
		}
	}

	c.JsonResponseWithoutError(ctx, gin.H{
		"total":  total,
		"limit":  params.Limit,
		"page":   params.Page,
		"list":   result,
		"webUrl": "https://" + facade.GetConfig().GetString("setting.depot.external_domain") + "/zpk",
	})
	return
}

func (c Formula) Status(ctx *gin.Context) {
	type ParamsValidate struct {
		Identifie string `form:"identifie" binding:"required"`
		Status    int    `form:"status" binding:"required,oneof=1 2 99"`
	}

	params := ParamsValidate{}
	if !c.Validate(ctx, &params) {
		return
	}
	depotLogin := c.getDepot()
	formula, err := depotLogin.GetFormula(params.Identifie, "", logic2.User{}.GetUser(ctx))
	if err != nil {
		c.JsonResponseWithError(ctx, errors.New("请先添加仓库"), 500)
		return
	}

	if formula.GoodsId > 0 {
		status := params.Status
		if status > 2 {
			status = 2
		}
		err = w7.DevCenterGoodsSdk.ChangeGoodsStatus(devcenter.ChangeGoodsStatusReq{
			ConsoleUid: int(logic2.User{}.GetConsoleUid(ctx)),
			GoodsId:    int(formula.GoodsId),
			Status:     status,
		})
		if err != nil {
			c.JsonResponseWithError(ctx, err, 500)
			return
		}
	}

	_, err = dao.Formula.Where(dao.Formula.ID.Eq(formula.ID)).Update(dao.Formula.Status, params.Status)
	if err != nil {
		c.JsonResponseWithError(ctx, err, 500)
		return
	}
	c.JsonSuccessResponse(ctx)
}

func (c Formula) InstallComplete(ctx *gin.Context) {
	type ParamsValidate struct {
		Ticket        string `form:"ticket" binding:"required"`
		PanelDeviceSN string `form:"panel_device_sn" json:"panel_device_sn"`
		PanelURL      string `form:"panel_url" json:"panel_url"`
	}
	params := ParamsValidate{}
	if !c.Validate(ctx, &params) {
		return
	}

	ticketInfo, err := formulalogic.ParseTicket(params.Ticket)
	slog.Info("核销订单", "ticket", params.Ticket, "info", ticketInfo, "err", err)
	if err != nil {
		c.JsonResponseWithError(ctx, err, 500)
		return
	}
	err = zpkmarket.UseOrder(*ticketInfo, params.PanelDeviceSN, params.PanelURL)
	slog.Info("核销订单完成", "ticket", params.Ticket, "info", ticketInfo, "err", err)
	if err != nil {
		c.JsonResponseWithError(ctx, err, 500)
		return
	}
	c.JsonSuccessResponse(ctx)
}

func (c Formula) UnInstallComplete(ctx *gin.Context) {
	type ParamsValidate struct {
		Ticket string `form:"ticket" binding:"required"`
	}
	params := ParamsValidate{}
	if !c.Validate(ctx, &params) {
		return
	}

	ticketInfo, err := formulalogic.ParseTicket(params.Ticket)
	slog.Info("废弃订单", "ticket", params.Ticket, "info", ticketInfo, "err", err)
	if err != nil {
		c.JsonResponseWithError(ctx, err, 500)
		return
	}
	err = zpkmarket.DiscardUsedOrder(*ticketInfo)
	slog.Info("废弃订单完成", "ticket", params.Ticket, "info", ticketInfo, "err", err)
	if err != nil {
		c.JsonResponseWithError(ctx, err, 500)
		return
	}
	c.JsonSuccessResponse(ctx)
}

const pvcNameStartParamName = "PVC_NAME"

func ensurePVCNameStartParam(params []logic2.StartParams, volumes []v1.Volume) []logic2.StartParams {
	hasPVC := false
	for _, volume := range volumes {
		if volume.PersistentVolumeClaim != nil {
			hasPVC = true
			break
		}
	}
	if !hasPVC {
		return params
	}
	for _, param := range params {
		if strings.EqualFold(strings.TrimSpace(param.Name), pvcNameStartParamName) {
			return params
		}
	}
	return append(append([]logic2.StartParams(nil), params...), logic2.StartParams{
		Name:        pvcNameStartParamName,
		Title:       "存储",
		Required:    true,
		Type:        "text",
		ValuesText:  "%PVC_NAME%",
		Description: "安装时选择的 PVC 名称",
	})
}

func marshalFormulaInfoManifest(manifest logic2.Manifest, complete bool) string {
	if !complete {
		manifest.Application.Annotation = formulalogic.InstallAnnotations(manifest.Application.Annotation)
	}
	manifest.Version = 3
	manifest.VersionV2 = 3
	content, err := yaml.Marshal(manifest)
	if err != nil {
		return ""
	}
	if complete {
		return string(content)
	}
	manifestMap := map[string]interface{}{}
	if err := yaml.Unmarshal(content, &manifestMap); err != nil {
		return string(content)
	}
	if platform, ok := manifestMap["platform"].(map[string]interface{}); ok {
		delete(platform, "container")
	}
	content, err = yaml.Marshal(manifestMap)
	if err != nil {
		return ""
	}
	return string(content)
}

func buildCompleteFormulaInfo(
	formula *formulalogic.Formula,
	depot *formulalogic.Depot,
) (map[string]string, map[string]string, map[string]string) {
	childManifests := make(map[string]string)
	helmURLs := make(map[string]string)
	zipURLs := make(map[string]string)
	if formula == nil || formula.Manifest == nil {
		return childManifests, helmURLs, zipURLs
	}
	rootIdentify := formula.Manifest.Application.Identifie
	for _, manifest := range formula.AllManifest {
		if manifest == nil || manifest.Application.Identifie == "" {
			continue
		}
		identifie := manifest.Application.Identifie
		if identifie != rootIdentify {
			childManifests[identifie] = marshalFormulaInfoManifest(*manifest, true)
		}
		if path := formula.HelmPaths[identifie]; strings.TrimSpace(path) != "" {
			if helmURL, _ := depot.GetFormulaBackendZipDownloadUrlByApplication(manifest.Application, path, false); helmURL != "" {
				helmURLs[identifie] = helmURL
			}
		}
		if strings.HasPrefix(manifest.Source.Url, "file://") {
			path := strings.TrimPrefix(manifest.Source.Url, "file://")
			if zipURL, _ := depot.GetFormulaBackendZipDownloadUrlByApplication(manifest.Application, path, false); zipURL != "" {
				zipURLs[identifie] = zipURL
			}
		}
	}
	return childManifests, helmURLs, zipURLs
}

func replaceFormulaIdentifieInInfoPath(path, requestedIdentifie, currentIdentifie string) string {
	if requestedIdentifie == "" || currentIdentifie == "" || requestedIdentifie == currentIdentifie {
		return path
	}

	segments := strings.Split(path, "/")
	for index, segment := range segments {
		if segment == requestedIdentifie {
			segments[index] = currentIdentifie
			break
		}
	}
	return strings.Join(segments, "/")
}

type formulaSelectableListItem struct {
	Name            string          `json:"name"`
	Identifie       string          `json:"identifie"`
	Version         *entity.Version `json:"version"`
	InstallOnlyOnce bool            `json:"install_only_once"`
	GoodsID         int32           `json:"goods_id"`
}

func selectableListPageBounds(page, limit, total int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 8
	}
	start := (page - 1) * limit
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}
	return start, end
}

// installFormulaPorts keeps each application's service ports in manifest order.
func installFormulaPorts(platform logic2.Platform) []v1.ContainerPort {
	ports := make([]v1.ContainerPort, 0)
	for _, container := range platform.ContainerV2s {
		if container.IsInitContainer {
			continue
		}
		ports = append(ports, container.Ports...)
	}
	return ports
}

// installFormulaIngress returns each application's own routes. An empty array
// explicitly tells installation clients not to inherit the parent routes.
func installFormulaIngress(platform logic2.Platform) []logic2.Ingress {
	if platform.Ingress == nil {
		return []logic2.Ingress{}
	}
	return platform.Ingress
}
