# 测试覆盖历史

> 本文归档整理前的覆盖范围和验证记录，不代表当前版本通过；其中旧目录和旧命令仅用于追溯。当前入口与目录约定见 [测试指引](README.md)。


测试应使用临时目录、隔离数据库和本地 HTTP fixture，不连接真实市场、仓库或 Kubernetes 集群。三个 Go module 必须分别运行；根目录 `make test` 目前只包含主模块和 CLI。新增的 GitHub Actions `Tests` 工作流覆盖三个模块与 UI 请求单测，不执行发布。

## 常用命令

主模块（仓库根目录）：

```sh
go test . ./app/... ./common/... -count=1
go test ./app/respo/logic/helm -count=1 -coverprofile=/tmp/zpk-helm.cover
go tool cover -func=/tmp/zpk-helm.cover
go test -race ./app/respo/logic/helm -run 'TestDynamicPackage' -count=1
go vet ./...
go build ./...
helm lint ./charts --set global.DOMAIN=example.test
```

分别进入 `cli/`、`modules/tradition-plugin/`：

```sh
go test ./... -count=1
go vet ./...
go build ./...
```

进入 `ui/`，使用 Node.js 20 或更新版本：

```sh
npm run test:unit
npm run lint -- --no-fix tests/request.test.cjs
```

UI 请求单测只使用 Node 内置模块，无需新增依赖或安装测试框架。它们直接加载原始 ES module，验证 URL 前缀与身份请求边界；不等同于浏览器组件测试。

Helm 测试需安装 Helm 3。缺少 Helm 时部分渲染测试会跳过，因此不能把只有 Go 测试通过视为完成渲染验证；CI 显式安装 Helm。使用 `httptest` 的测试需要监听本地临时端口，受限沙箱需允许该能力。所有 Chart 渲染均为离线 `helm template`，不安装资源。

## 本次补充

| 文件 | 验证的业务契约 |
| --- | --- |
| `tests/go/app/respo/logic/helm/helm_pack_contract_test.go` | Deployment / StatefulSet / DaemonSet 策略、PVC 模板和已有卷、init container、字符串参数、无端口时不生成 Service |
| `tests/go/app/respo/logic/helm/helm_chart_overrides_test.go` | values 类型解析、稀疏数组和嵌套合并、带点键名、无效路径不写文件、用户 Chart 下载 / 覆盖 / 渲染和下载失败 |
| `tests/go/app/respo/logic/helm/helm_ingress_generation_test.go` | manifest → Chart → Ingress 的两条路由、子应用后端、Header / Query / Method 匹配、重写和策略注解 |
| `tests/go/app/respo/logic/helm/helm_repository_download_test.go` | 本地仓库索引、相对包 URL、指定版本、缺失版本 / Chart / 索引的失败传播 |
| `tests/go/app/respo/logic/helm/helm_formula_archive_test.go` | 最终 tgz 渲染、缓存命中、强制重打包、生成失败保留已有包并清理临时目录 |
| `tests/go/app/respo/logic/helm/helm_dynamic_failure_test.go` | 动态包失败不发布缓存、可重试、原包不变、并发请求只构建一次、无效输入 |
| `cli/app/application/logic/*_test.go` | OCI 引用 / tag / digest 边界、密码加解密及篡改拒绝、附件类型 |
| `tests/ui/request.test.cjs` | 嵌入面板的代理前缀、官方 origin 精确匹配、敏感请求头移除 |

同时修正两处过时测试夹具：分类 mock 复用当前分类常量；插件安装模板测试使用入口规范化后的标识。未通过放宽业务断言跳过失败。

测试暴露并修复两处实现问题：

- 无效 Helm values 路径曾被静默忽略，现在明确返回错误；负数数组索引被拒绝。有效路径的合并规则保持兼容。
- 服务部署 Chart 已引用 Sidecar helpers，却缺少模板文件；现补齐与制品生成器一致的 helper 和资源入口。修改这两份 helper 时需同步核对两种 Chart 的渲染测试。

## 实测结果与剩余范围

本轮 Helm Go 包语句覆盖率由基线 **59.3%** 提升至 **78.4%**。基线有失败用例，因此该数字用于定位覆盖增量，不代表基线质量合格。Go 语句覆盖率不计 Helm 模板执行情况；新用例实际生成 Chart、执行 Helm 并解析 Kubernetes 对象验证结果。

本轮本地验证：三个 Go module 的全量测试和 `go build ./...` 均通过；动态打包 `-race` 检测、UI 两项请求单测及其 lint、带示例域名的 `helm lint`、`git diff --check` 均通过。工作流 YAML 已解析检查，未在 GitHub 执行。主模块 `go vet ./...` 当前存在与本轮无关的问题：

- `formula_dependency_release_name.go:56` 自赋值；
- `depot.go:620` 值接收器复制含锁的 Depot；
- `app/respo/command/pack.go:29` 不可达代码。

这些问题未混入测试补充中修改。CLI 与 tradition-plugin 的静态检查已通过。

仍需后续扩展：`app/system` 的用户 / OIDC / 数据库切换入口、真实 MySQL 兼容性、CLI 命令交互、UI 组件及浏览器端完整操作流程、Helm 仓库索引缓存过期与部分磁盘故障，以及真实集群安装 / 升级 / 卸载。这些范围不能由本轮离线单测宣称已经覆盖。

本地 Go 工具链曾在对含无测试包的整个模块统一采集覆盖率时报告缺少 `covdata`；本轮以正常全量测试验证项目，并单独对 Helm 包采集覆盖率，不把工具链错误当作业务测试失败。

## 2026-10-30 MicroApp 子应用代理回归

`LOCAL_MOCK=true go test ./app/respo/logic/helm -run TestPackManifestToHelmPackagesMicroAppTemplateForChild -count=1 -v` 使用临时 Chart 和本机 Helm 渲染父子应用，验证 founder 的代理 URL 分别匹配各自 MicroApp 资源名，而 group 均保留父 release。无需集群。

## 2026-10-30 网关启动参数回归

`cd ui && LOCAL_MOCK=true npm run test:unit` 包含 `tests/ingress-start-params.test.cjs`，使用真实 manifest 方法及 Vue watcher 调度验证规则增删、空页签、保存重开、历史自动参数清理、自定义域名值保留和仅编辑启动参数模式。

### 2026-11-10 安装摘要端口

`go test ./app/respo/http/controller -run TestInstallFormulaPorts` 验证主子应用端口不同、初始化容器排除、多容器声明顺序、空列表及不修改原始 manifest。

## 原生应用资源默认值同步

在 `ui/` 执行 `node --test tests/resource-manifest.test.cjs`，覆盖确认容器限制后自动生成资源参数、多容器单位换算与合计、初始化容器排除、已有默认值同步及手工值保留、清空类型后的普通序列化、不适用模式和同名参数冲突。测试使用隔离的编辑器上下文，不请求面板或集群。
