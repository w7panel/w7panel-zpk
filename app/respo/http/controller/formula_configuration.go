package controller

import (
	"strings"

	"github.com/gin-gonic/gin"
	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	logic2 "github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

type formulaConfigurationInfo struct {
	Ingress     []logic2.Ingress     `json:"ingress"`
	Name        string               `json:"name"`
	Title       string               `json:"title"`
	Required    bool                 `json:"required"`
	StartParams []logic2.StartParams `json:"start_params"`
}

type formulaConfiguration struct {
	Manifest          string                     `json:"manifest"`
	GoodsID           int32                      `json:"goods_id"`
	InstallServiceFee float64                    `json:"install_service_fee"`
	InstallFormulas   []formulaConfigurationInfo `json:"install_formulas"`
}

// Both registration and installation consume these declarations. Installation
// adds its authorized manifest, volumes, ports, package URLs and ticket later.
func buildFormulaConfiguration(formula *formulalogic.Formula, childName string) (formulaConfiguration, error) {
	manifest, err := yaml.Marshal(gin.H{"application": gin.H{
		"identifie": formula.Manifest.Application.Identifie,
		"name":      formula.Manifest.Application.Name,
		"once":      formula.Manifest.Application.InstallOnlyOnce,
	}})
	if err != nil {
		return formulaConfiguration{}, err
	}
	return formulaConfiguration{
		Manifest:          string(manifest),
		GoodsID:           formula.GoodsId,
		InstallServiceFee: formula.InstallServiceFee,
		InstallFormulas:   buildFormulaConfigurationInfos(formula, childName),
	}, nil
}

// Public configuration requests stop here even when full_manifest,
// runtime_context or order credentials are also supplied.
func (c Formula) respondFormulaConfiguration(ctx *gin.Context, formula *formulalogic.Formula) {
	configuration, err := buildFormulaConfiguration(formula, "")
	if err != nil {
		c.JsonResponseWithServerError(ctx, err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	c.JsonResponseWithoutError(ctx, configuration)
}

func buildFormulaConfigurationInfos(formula *formulalogic.Formula, childName string) []formulaConfigurationInfo {
	infos := make([]formulaConfigurationInfo, 0)
	if childName != "" {
		return infos
	}
	required := make(map[string]bool)
	for _, item := range formula.Manifest.Platform.Depends {
		required[item.Identifie] = item.Required
	}
	for index, item := range formula.AllManifest {
		if item == nil {
			continue
		}
		infos = append(infos, formulaConfigurationInfo{
			Ingress:     installFormulaIngress(item.Platform),
			Name:        item.Application.Identifie,
			Title:       item.Application.Name,
			Required:    index == 0 || required[item.Application.Identifie],
			StartParams: buildFormulaConfigurationStartParams(item, formula.AllManifest),
		})
	}
	return infos
}

func buildFormulaConfigurationStartParams(item *logic2.Manifest, manifests []*logic2.Manifest) []logic2.StartParams {
	startParams := formulalogic.ResolveStartParamAppReferencesCopy(
		item.Platform.StartParams,
		manifests,
		item.Application.Identifie,
	)
	hasStorageDevice := item.Platform.Storage != nil && item.Platform.Storage.Mode == logic2.StorageDevice
	if !hasStorageDevice {
		startParams = ensurePVCNameStartParam(startParams, item.Platform.Volumes)
	}
	// TODO: 移除旧安装端通过 values_text 读取候选项的临时兼容。
	for index := range startParams {
		if len(startParams[index].Options) > 0 {
			startParams[index].ValuesText = strings.Join(startParams[index].Options, "|")
		}
	}
	if startParams == nil {
		startParams = make([]logic2.StartParams, 0)
	}
	return startParams
}
