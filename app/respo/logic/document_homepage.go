package logic

import (
	"fmt"
	"html"
	"strings"

	"github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
)

// buildDocumentHomepage describes declared configuration, without parameter values or executable content.
func buildDocumentHomepage(item *formula.Formula) string {
	var output strings.Builder
	title := item.Title
	if title == "" {
		title = item.Manifest.Application.Name
	}
	if title == "" {
		title = item.Name
	}
	fmt.Fprintf(&output, "# %s\n\n", documentHomepageText(title))
	output.WriteString("> 本页随应用版本发布自动更新。实际访问地址和运行状态请以安装后的应用页面为准。\n\n")
	kind := documentApplicationType(item.Manifest)
	rows := [][]string{{"制品标识", item.Name}}
	if kind != "" {
		rows = append(rows, []string{"应用类型", kind})
	}
	if item.Version != "" {
		rows = append(rows, []string{"文档对应版本", item.Version})
	}
	if item.Manifest.Application.Author != "" {
		rows = append(rows, []string{"作者", item.Manifest.Application.Author})
	}
	output.WriteString("## 概览\n\n")
	writeDocumentTable(&output, "", []string{"项目", "说明"}, rows)
	if item.Readme != nil && strings.TrimSpace(*item.Readme) != "" {
		output.WriteString("## 应用介绍\n\n")
		output.WriteString(html.EscapeString(strings.TrimSpace(*item.Readme)))
		output.WriteString("\n\n")
	}
	writeDocumentUsage(&output, item.Manifest)
	writeDocumentApplication(&output, item.Manifest, "应用说明")
	for _, child := range item.AllManifest {
		if child == nil || child == item.Manifest || child.Application.Identifie == item.Manifest.Application.Identifie {
			continue
		}
		name := child.Application.Name
		if name == "" {
			name = child.Application.Identifie
		}
		writeDocumentApplication(&output, child, "子应用："+name)
	}
	output.WriteString("## 更多说明\n\n本页的参数和部署信息对应上方所列版本，实际取值以安装时填写的内容为准。具体业务操作请结合应用介绍和文档库内的其他文档阅读。\n")
	return output.String()
}

func writeDocumentApplication(output *strings.Builder, manifest *commonlogic.Manifest, title string) {
	fmt.Fprintf(output, "## %s\n\n", documentHomepageText(title))
	application, platform := manifest.Application, manifest.Platform
	kind := documentApplicationType(manifest)
	if title != "应用说明" && kind != "" {
		fmt.Fprintf(output, "应用类型：%s\n\n", kind)
	}
	if application.Description != "" {
		fmt.Fprintf(output, "%s\n\n", documentHomepageText(application.Description))
	}
	if application.Identifie != "" {
		fmt.Fprintf(output, "应用标识：%s\n\n", documentHomepageText(application.Identifie))
	}
	var features []string
	if application.InstallOnlyOnce {
		features = append(features, "单次安装")
	}
	if application.RegisterSite {
		features = append(features, "注册面板站点")
	}
	if application.ClusterPrivileged {
		features = append(features, "启用应用运行账号（生成型制品限安装命名空间）")
	}
	if manifest.Web.Url != "" {
		features = append(features, "包含前端包")
	}
	if manifest.Source.Url != "" {
		features = append(features, "包含后端源码包")
	}
	if platform.RuntimeClassName != "" {
		features = append(features, "运行时："+platform.RuntimeClassName)
	}
	if platform.Workload.Type != "" {
		features = append(features, "工作负载："+platform.Workload.Type)
	}
	if application.Type == commonlogic.GatewayPluginApp {
		if platform.GatewayPlugin.Supports.Global {
			features = append(features, "支持网关全局配置")
		}
		if platform.GatewayPlugin.Supports.Rule {
			features = append(features, "支持网关规则配置")
		}
	}
	if len(features) > 0 {
		output.WriteString("### 已配置功能\n\n")
		for _, feature := range features {
			fmt.Fprintf(output, "- %s\n", documentHomepageText(feature))
		}
		output.WriteString("\n")
	}
	var rows [][]string
	for _, param := range platform.StartParams {
		if param.Hidden {
			continue
		}
		required := "否"
		if param.Required {
			required = "是"
		}
		kind := param.Type
		if kind == "" {
			kind = "text"
		}
		rows = append(rows, []string{param.Name, param.Title, kind, required, param.Description})
	}
	writeDocumentTable(output, "启动参数", []string{"参数标识", "名称", "类型", "必填", "说明"}, rows)
	rows = nil
	for _, ingress := range platform.Ingress {
		for _, route := range ingress.Routes {
			rows = append(rows, []string{ingress.Name, ingress.DomainParam, route.Path, route.Backend.Name, fmt.Sprint(route.Backend.Port)})
		}
	}
	writeDocumentTable(output, "访问入口", []string{"入口", "域名参数", "路径", "后端", "端口"}, rows)
	rows = nil
	for _, binding := range manifest.Bindings {
		for _, menu := range binding.Menu {
			rows = append(rows, []string{binding.Title, menu.Title, menu.Do})
		}
	}
	writeDocumentTable(output, "面板菜单", []string{"角色", "菜单", "路由"}, rows)
	rows = nil
	for _, container := range platform.ContainerV2s {
		var ports []string
		for _, port := range container.Ports {
			protocol := string(port.Protocol)
			if protocol == "" {
				protocol = "TCP"
			}
			ports = append(ports, fmt.Sprintf("%d/%s", port.ContainerPort, protocol))
		}
		role := "运行容器"
		if container.IsInitContainer {
			role = "初始化容器"
		}
		rows = append(rows, []string{container.Name, role, container.Image, strings.Join(ports, "、")})
	}
	writeDocumentTable(output, "容器与端口", []string{"容器", "用途", "镜像", "容器端口"}, rows)
	rows = nil
	for _, container := range platform.ContainerV2s {
		for _, mount := range container.VolumeMounts {
			mode := "读写"
			if mount.ReadOnly {
				mode = "只读"
			}
			rows = append(rows, []string{container.Name, mount.Name, mount.MountPath, documentVolumeType(manifest, mount.Name), mode})
		}
	}
	writeDocumentTable(output, "数据挂载", []string{"容器", "卷", "挂载目录", "存储类型", "模式"}, rows)
	rows = nil
	for _, dependency := range platform.Depends {
		required := "否"
		if dependency.Required {
			required = "是"
		}
		relation := "内嵌子应用"
		if dependency.Type == "out" {
			relation = "外部依赖"
		}
		rows = append(rows, []string{dependency.Name, dependency.Identifie, dependency.Version, relation, required})
	}
	writeDocumentTable(output, "应用依赖", []string{"名称", "标识", "版本", "关系", "必需"}, rows)
}

// Usage is based only on declared entry points and installation requirements.
func writeDocumentUsage(output *strings.Builder, manifest *commonlogic.Manifest) {
	output.WriteString("## 安装与使用\n\n")
	var steps []string
	switch manifest.Application.Type {
	case commonlogic.PluginApp:
		steps = append(steps, "在面板中选择要安装此插件的建站应用，并确认该应用满足插件要求。")
	case commonlogic.GatewayPluginApp:
		steps = append(steps, "在面板中安装网关插件，按下方声明的作用范围选择全局配置或规则配置。")
	default:
		steps = append(steps, "在面板中选择此制品及所需版本，进入安装配置。")
	}
	for _, param := range manifest.Platform.StartParams {
		if !param.Hidden {
			steps = append(steps, "按下方“启动参数”填写安装配置，优先确认必填项；密码类参数请使用自己的凭据。")
			break
		}
	}
	if len(manifest.Platform.Depends) > 0 {
		steps = append(steps, "核对“应用依赖”中的必需项，并按安装页面完成依赖配置。")
	}
	if len(manifest.Platform.ContainerV2s) > 0 {
		steps = append(steps, "核对数据挂载与存储设置，提交安装后等待应用就绪。")
	} else {
		steps = append(steps, "确认安装配置后提交，等待部署完成。")
	}
	hasMenu := false
	for _, binding := range manifest.Bindings {
		hasMenu = hasMenu || len(binding.Menu) > 0
	}
	if hasMenu {
		steps = append(steps, "按当前账号可见的面板菜单进入应用，菜单及路由见“面板菜单”。")
	}
	if len(manifest.Platform.Ingress) > 0 {
		steps = append(steps, "按安装时填写的域名和“访问入口”中的路径访问；请使用安装时设置的实际域名。")
	}
	if !hasMenu && len(manifest.Platform.Ingress) == 0 {
		steps = append(steps, "安装完成后，可在面板查看应用的实际访问方式，或参阅应用介绍中的使用说明。")
	}
	for i, step := range steps {
		fmt.Fprintf(output, "%d. %s\n", i+1, step)
	}
	output.WriteString("\n")
}

func documentVolumeType(manifest *commonlogic.Manifest, name string) string {
	for _, claim := range manifest.Platform.VolumeClaimTemplates {
		if claim.Name == name {
			return "持久卷（PVC 模板）"
		}
	}
	for _, volume := range manifest.Platform.Volumes {
		if volume.Name != name {
			continue
		}
		switch {
		case volume.PersistentVolumeClaim != nil:
			return "持久卷（PVC）"
		case volume.EmptyDir != nil:
			return "临时目录（随 Pod 删除）"
		case volume.HostPath != nil:
			return "节点目录（hostPath）"
		case volume.ConfigMap != nil:
			return "配置（ConfigMap）"
		case volume.Secret != nil:
			return "凭据（Secret）"
		default:
			return "其他卷类型"
		}
	}
	return "由部署配置决定"
}

func documentApplicationType(manifest *commonlogic.Manifest) string {
	switch manifest.Application.Type {
	case commonlogic.PluginApp:
		return "建站插件"
	case commonlogic.TraditionApp, "environment":
		return "建站应用"
	case commonlogic.SystemImageApp:
		return "轻虚拟机"
	case commonlogic.CloudDesktopApp:
		return "轻云桌面"
	case commonlogic.GatewayPluginApp:
		return "网关插件"
	case commonlogic.MetricsPluginApp:
		return "监控插件"
	}
	helm := manifest.Platform.Helm
	if manifest.Application.Type == commonlogic.HelmApp || helm.ChartName != "" || helm.Repository != "" || len(helm.DependYamls) > 0 {
		return "云原生应用（K8sYaml）"
	}
	if manifest.Application.Type == commonlogic.Docker_App || manifest.Application.Type == "front" {
		return "云原生应用"
	}
	return ""
}

func writeDocumentTable(output *strings.Builder, title string, headers []string, rows [][]string) {
	if len(rows) == 0 {
		return
	}
	if title != "" {
		fmt.Fprintf(output, "### %s\n\n", title)
	}
	writeRow := func(cells []string) {
		output.WriteString("| ")
		for _, cell := range cells {
			if strings.TrimSpace(cell) == "" {
				cell = "—"
			}
			output.WriteString(documentHomepageText(cell))
			output.WriteString(" | ")
		}
		output.WriteString("\n")
	}
	writeRow(headers)
	separators := make([]string, len(headers))
	for index := range separators {
		separators[index] = "---"
	}
	writeRow(separators)
	for _, row := range rows {
		writeRow(row)
	}
	output.WriteString("\n")
}

func documentHomepageText(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	return strings.NewReplacer("\\", "\\\\", "&", "&amp;", "<", "&lt;", ">", "&gt;", "|", "\\|", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "`", "\\`", "#", "\\#").Replace(value)
}
