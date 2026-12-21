package logic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	documentsdk "github.com/w7panel/w7panel-zpk/common/service/w7/document"
	"gorm.io/gorm"
	corev1 "k8s.io/api/core/v1"
)

func homepageExample() *formula.Formula {
	main := &commonlogic.Manifest{
		Application: commonlogic.Application{Name: "工单服务", Identifie: "helpdesk", Type: commonlogic.Docker_App, Description: "提供工单提交、处理和进度查询。", InstallOnlyOnce: true, RegisterSite: true},
		Web:         commonlogic.Source{Url: "file://private-frontend.zip"},
		Platform: commonlogic.Platform{
			Workload: commonlogic.Workload{Type: "Deployment"},
			StartParams: []commonlogic.StartParams{
				{Name: "DOMAIN_URL", Title: "访问域名", Description: "配置服务的外部访问域名", Required: true, ValuesText: "https://sensitive-domain.example"},
				{Name: "DB_PASSWORD", Title: "数据库密码", Required: true, Type: "password", ValuesText: "do-not-export-password"},
				{Name: "INTERNAL_TOKEN", Hidden: true, ValuesText: "do-not-export-token"},
			},
			ContainerV2s: []commonlogic.ContainerV2{{Name: "app", Image: "example/helpdesk:1.2.0", Ports: []corev1.ContainerPort{{ContainerPort: 8080}}, Env: []corev1.EnvVar{{Name: "KEY", Value: "do-not-export-env"}}, VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/app/data"}}}},
			Ingress:      []commonlogic.Ingress{{Name: "web", DomainParam: "DOMAIN_URL", Routes: []commonlogic.IngressRoute{{Path: "/", Backend: commonlogic.IngressBackend{Name: "helpdesk", Port: 8080}}}}},
			Depends:      []commonlogic.Depend{{Name: "数据库", Identifie: "mysql", Version: "8.0", Required: true, Type: "in"}},
			Shells:       []commonlogic.Shell{{Shell: "echo do-not-export-script"}},
		},
	}
	child := &commonlogic.Manifest{Application: commonlogic.Application{Name: "数据库", Identifie: "mysql", Type: commonlogic.HelmApp}, Platform: commonlogic.Platform{Helm: commonlogic.Helm{ChartName: "file://private-chart.tgz"}}}
	return &formula.Formula{Name: "helpdesk", Title: "工单服务", Version: "1.2.0", Manifest: main, AllManifest: []*commonlogic.Manifest{main, child}}
}

func TestBuildDocumentHomepage(t *testing.T) {
	item := homepageExample()
	content := buildDocumentHomepage(item)
	for _, want := range []string{"# 工单服务", "| 文档对应版本 | 1.2.0 |", "| 应用类型 | 云原生应用 |", "工单提交", "包含前端包", "启动参数", "数据库密码", "8080/TCP", "访问入口", "/app/data", "子应用：数据库", "应用类型：云原生应用（K8sYaml）"} {
		if !strings.Contains(content, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, secret := range []string{"sensitive-domain", "do-not-export", "INTERNAL", "private-chart", "private-frontend", "### 面板菜单"} {
		if strings.Contains(content, secret) {
			t.Errorf("unexpected content %q", secret)
		}
	}
	if count := strings.Count(content, "## 子应用：数据库"); count != 1 {
		t.Fatalf("child count=%d", count)
	}
	item.Manifest.Application.Description = "<script>alert(1)</script>\n[link](javascript:alert(1)) | injected"
	escaped := buildDocumentHomepage(item)
	if strings.Contains(escaped, "<script>") || strings.Contains(escaped, "[link](") {
		t.Fatal("manifest text was not escaped")
	}
}

func TestDocumentHomepageApplicationTypes(t *testing.T) {
	for _, tc := range []struct{ kind, label string }{
		{commonlogic.Docker_App, "云原生应用"}, {commonlogic.HelmApp, "云原生应用（K8sYaml）"},
		{commonlogic.PluginApp, "建站插件"}, {commonlogic.TraditionApp, "建站应用"},
		{commonlogic.SystemImageApp, "轻虚拟机"}, {commonlogic.CloudDesktopApp, "轻云桌面"},
		{commonlogic.GatewayPluginApp, "网关插件"}, {commonlogic.MetricsPluginApp, "监控插件"},
		{"front", "云原生应用"}, {"environment", "建站应用"}, {"", ""},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			manifest := &commonlogic.Manifest{Application: commonlogic.Application{Type: tc.kind}}
			label := documentApplicationType(manifest)
			if label != tc.label {
				t.Fatalf("label=%s", label)
			}
		})
	}
	manifest := &commonlogic.Manifest{Application: commonlogic.Application{Type: commonlogic.Docker_App}, Platform: commonlogic.Platform{Helm: commonlogic.Helm{ChartName: "chart"}}}
	label := documentApplicationType(manifest)
	if label != "云原生应用（K8sYaml）" {
		t.Fatal("Helm input must take precedence over Docker type")
	}
	manifest.Application.Type = commonlogic.MetricsPluginApp
	if documentApplicationType(manifest) != "监控插件" {
		t.Fatal("metrics plugins must keep their type with Helm input")
	}
	manifest.Application.Type = commonlogic.GatewayPluginApp
	label = documentApplicationType(manifest)
	if label != "网关插件" {
		t.Fatal("gateway plugin must take precedence over Helm input")
	}
}

func TestDocumentHomepagePluginUsage(t *testing.T) {
	item := homepageExample()
	item.Manifest.Application.Type = commonlogic.PluginApp
	content := buildDocumentHomepage(item)
	if !strings.Contains(content, "| 应用类型 | 建站插件 |") || !strings.Contains(content, "选择要安装此插件的建站应用") || strings.Contains(content, "传统应用") {
		t.Fatal("missing or outdated site plugin instructions")
	}
	item.Manifest.Application.Type = commonlogic.GatewayPluginApp
	if !strings.Contains(buildDocumentHomepage(item), "选择全局配置或规则配置") {
		t.Fatal("missing gateway plugin instructions")
	}
}

func TestSyncDocumentHomepage(t *testing.T) {
	setupDocumentResourceTest(t)
	original := w7.DocumentSdk
	defer func() { w7.DocumentSdk = original }()
	item := homepageExample()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/doc/openapi/library/resource" {
			w.Write([]byte(`{"data":"success"}`))
			return
		}
		calls++
		if r.URL.Path != "/doc/openapi/file/save" {
			t.Errorf("path=%s", r.URL.Path)
		}
		var signed struct {
			Body string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&signed); err != nil {
			t.Error(err)
		}
		var body struct {
			Ref, Path, Content string
			UserID             int32 `json:"user_id"`
			Protected          int32
		}
		if err := json.Unmarshal([]byte(signed.Body), &body); err != nil {
			t.Error(err)
		}
		if body.UserID != 7 || r.Header.Get("X-W7Panel-Access-Token") != "" || body.Ref != "app/helpdesk" || body.Path != "index.md" || body.Protected != 1 || !strings.Contains(body.Content, "工单服务") {
			t.Error("homepage payload does not preserve readonly protection and reference")
		}
		if calls == 2 {
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"error":"unavailable"}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":"success"}`))
	}))
	defer server.Close()
	w7.DocumentSdk = documentsdk.New(server.URL, "test-app", "test-secret")
	item.UserId = 7
	item.Setting = &accessor.FormulaSettingOption{DocumentRef: "app/helpdesk"}
	if err := (FormulaDocument{}).SyncHomepage(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	if err := (FormulaDocument{}).SyncHomepage(context.Background(), item); err == nil {
		t.Fatal("sync failure must be returned")
	}
	if calls != 2 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestDocumentHomepageIntroduction(t *testing.T) {
	item := homepageExample()
	readme := "应用使用指南\n\n- 创建工单\n- 处理工单\n\n```sh\necho ready\n```\n\n<script>alert(1)</script>"
	item.Readme = &readme
	content := buildDocumentHomepage(item)
	if !strings.Contains(content, "- 创建工单\n- 处理工单") || !strings.Contains(content, "```sh\necho ready\n```") {
		t.Fatal("introduction Markdown was lost")
	}
	if strings.Contains(content, "<script>") || strings.Index(content, "## 应用介绍") > strings.Index(content, "## 应用说明") {
		t.Fatal("introduction must precede generated configuration and escape raw HTML")
	}
	readme = "  "
	if strings.Contains(buildDocumentHomepage(item), "## 应用介绍") {
		t.Fatal("empty introduction")
	}
}

func TestDocumentHomepageReadingGuide(t *testing.T) {
	item := homepageExample()
	item.Manifest.Platform.Volumes = []corev1.Volume{{Name: "data", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}}
	content := buildDocumentHomepage(item)
	for _, want := range []string{"## 概览", "## 安装与使用", "## 更多说明", "| 名称 | 类型 | 必填 |", "临时目录（随 Pod 删除）", "请使用安装时设置的实际域名", "实际访问地址和运行状态"} {
		if !strings.Contains(content, want) {
			t.Errorf("missing %q", want)
		}
	}
	item.Manifest.Platform.Volumes[0].VolumeSource = corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "data"}}
	if !strings.Contains(buildDocumentHomepage(item), "持久卷（PVC）") {
		t.Fatal("persistent storage misclassified")
	}
	item.Manifest.Platform.Ingress = nil
	if !strings.Contains(buildDocumentHomepage(item), "可在面板查看应用的实际访问方式") {
		t.Fatal("missing entry must not invent an address")
	}
}

func TestDocumentHomepageOmitsMaintainerPrompts(t *testing.T) {
	item := homepageExample()
	item.Manifest.Application.Type = ""
	item.AllManifest = nil
	content := buildDocumentHomepage(item)
	for _, unwanted := range []string{"尚未设置", "请先配置", "当前尚未配置", "类型：。", "| 应用类型 |"} {
		if strings.Contains(content, unwanted) {
			t.Errorf("unexpected maintainer prompt %q", unwanted)
		}
	}
}

func TestSyncHomepageZeroOwner(t *testing.T) {
	checkHomepageAdminFallback(t, 0)
}

func TestSyncHomepageMissingOwner(t *testing.T) {
	checkHomepageAdminFallback(t, 3)
}

func checkHomepageAdminFallback(t *testing.T, userID int32) {
	t.Helper()
	setupDocumentResourceTest(t)
	item := homepageExample()
	item.UserId = userID
	item.Setting = &accessor.FormulaSettingOption{DocumentRef: "app/helpdesk"}
	doc := FormulaDocument{}
	if err := doc.SyncHomepage(t.Context(), item); !errors.Is(err, gorm.ErrRecordNotFound) || !strings.Contains(err.Error(), "Registry 超级管理员") {
		t.Fatalf("missing Registry admin: %v", err)
	}
	for _, user := range []*entity.RegistryUser{
		{ID: 22, Username: "second", Type: commonlogic.UserTypeSuperAdminForRegistry},
		{ID: 13, Username: "first", Type: commonlogic.UserTypeSuperAdminForRegistry},
	} {
		if err := dao.Q.RegistryUser.Create(user); err != nil {
			t.Fatal(err)
		}
	}
	old := w7.DocumentSdk
	t.Cleanup(func() { w7.DocumentSdk = old })
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		var signed struct{ Body string }
		var body struct {
			UserID int32 `json:"user_id"`
			documentsdk.CreateLibrary
		}
		if json.NewDecoder(r.Body).Decode(&signed) != nil || json.Unmarshal([]byte(signed.Body), &body) != nil || body.UserID != 13 {
			t.Errorf("unexpected document user: %d", body.UserID)
		}
		switch len(calls) {
		case 1:
			w.WriteHeader(http.StatusNotFound)
		case 2:
			if body.OwnerID != 13 || body.OwnerName != "first" {
				t.Errorf("owner=%d %s", body.OwnerID, body.OwnerName)
			}
			w.WriteHeader(http.StatusConflict)
		}
		w.Write([]byte(`{}`))
	}))
	defer server.Close()
	w7.DocumentSdk = documentsdk.New(server.URL, "test", "secret")
	if err := doc.SyncHomepage(t.Context(), item); err != nil {
		t.Fatal(err)
	}
	if item.UserId != userID || strings.Join(calls, ",") != "/doc/openapi/file/save,/doc/openapi/library/create,/doc/openapi/file/save" {
		t.Fatalf("owner=%d calls=%v", item.UserId, calls)
	}
}
