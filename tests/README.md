# 测试入口与目录约定

## AppGroup 与 Pod 注解回归

在项目根目录运行以下命令，检查安装响应、旧包下载副本、生成型主子 Chart、注册站点和编辑器。安装 Helm 3 后运行模板用例。检查 `addon.w7panel.com/` 扩展不进入 Pod，`app.w7panel.com/` 运行配置能进入模板，新键显式关闭优先于旧值。验证读取 manifest 与动态下载已有 Chart 时从历史键直接转换，编辑器只读最终键，`app-attribute` 不参与开关判断。

普通安装响应按面板的 YAML 转 JSON 流程验证布尔注解可读。检查 `core-app`、`deny-delete` 在版本与制品基础信息中以 `w7panel.com/` 为准，旧 `addon.w7panel.com/` 优先于 `w7.cc/`。验证显式关闭、编辑保存和主子 Chart 的 Pod 注解过滤。检查普通安装响应保留制品声明的同名回调字段并统一格式化布尔值，完整导入保留原始值和类型。面板侧通过 `TestAppGroupAnnotationOwnership` 验证制品声明不能覆盖实际安装票据、面板地址和回执。渲染生成型 Chart 时检查回调注解未进入工作负载。主子 MicroApp 渲染检查两种角色的菜单绑定、代理地址和分组，不依赖旧角色标签。基础信息用例验证制品级设置优先于版本注解，读取和再次应用基础信息时复用已转换的键，OCI 归档不改写原制品设置。

```sh
LOCAL_MOCK=true python3 tests/run.py go --module root -- ./app/respo/logic/formula ./app/respo/logic/helm ./app/respo/http/controller -run 'BaseInfo|PlatformRuntime|Annotation|Attributes|DynamicPackage|RegisteredSite|Sidecar|Reboot|TraditionSite|ShellJob|BuildImage|MicroApp|Microapp|PackManifestToHelm' -count=1
(cd ui && LOCAL_MOCK=true node --test tests/app-attributes.test.cjs)
```

所有命令从仓库根目录执行，要求 Python 3、Go 1.25 和 Node.js 20 或更新版本。涉及模板渲染时安装 Helm 3；缺少 Helm 会使部分用例跳过。

## 目录归属

| 范围 | 用例目录 |
| --- | --- |
| 主 Go 模块及 CLI | `tests/go/_packages/`，其下镜像原始仓库路径，如 `app/...`、`common/...`、`cli/...` |
| `modules/document` Go 与 Chart 回归 | `modules/document/tests/go/_packages/`，其下相对于文档模块根目录 |
| `modules/tradition-plugin` Go | `modules/tradition-plugin/tests/go/_packages/`，其下相对于插件模块根目录 |
| ZPK UI | `ui/tests/`，公共夹具放 `ui/tests/helpers/` |
| 文档 UI | `modules/document/ui/tests/` |
| 服务 Chart 的 Helm 测试 Hook | `tests/helm/`，其下镜像 Chart 路径 |

`_packages` 的下划线使 Go 的常规 `./...` 扫描忽略集中保存的同包测试。不要在业务目录保留 `_test.go`、测试副本或链接，也不要为了迁移测试而导出业务私有函数。后续 `modules/` 新项目的 Go 用例放自身 `tests/go/_packages/`，并在根入口注册；每个 UI 的用例始终放该 UI 的 `tests/`。

## 运行方式

```sh
# 三个 Go module，包含主模块内的 modules/document
make test
python3 tests/run.py go

# 指定模块 / 包，-- 后原样传给 go test
python3 tests/run.py go --module root -- ./app/respo/logic/formula -count=1
python3 tests/run.py go --module root -- ./modules/document/... -count=1
python3 tests/run.py go --module cli -- ./... -count=1
python3 tests/run.py go --module tradition-plugin -- ./... -count=1
python3 tests/run.py go --module root -- -race ./app/respo/logic/helm -run TestDynamicPackage -count=1

# 两个 UI，分别从各自 node_modules 加载依赖
python3 tests/run.py ui
python3 tests/run.py ui --suite ui
python3 tests/run.py ui --suite document-ui

# 依次运行 Go 与 UI；任何一组失败，入口都会返回非零状态
python3 tests/run.py all
```

也可以在 `ui/` 执行 `npm run test:unit`，在 `modules/document/ui/` 执行 `npm test`。单个 UI 文件可在对应 UI 目录运行 `node --test tests/文件名.test.cjs`。运行前安装该 UI 的现有依赖；遵循仓库 npm 约定，不因测试迁移更新依赖锁文件。

Go 入口根据 Git 的已跟踪文件与未忽略的未跟踪文件建立临时源码副本，再把集中保存的用例恢复到副本的原业务包目录。这样保留包内私有符号、相对路径、`go:embed` 和 `runtime.Caller` 的语义。副本使用普通复制，不使用硬链接；不会把用例写回业务目录。构建产物、数据库、证书、运行数据和依赖目录不复制。依赖 Git 文件清单，因此应在 Git checkout 中运行；新增源码不要放在被 Git 忽略的位置。

`go test ./...` 直接在业务目录运行不会加载集中保存的 Go 用例，不能作为回归测试通过的证明。`go build ./...` 与生产代码静态检查仍按各 module 原方式运行。覆盖率、profile 等输出应使用绝对路径（例如 `/tmp/zpk-helm.cover`），临时源码副本会在运行结束后删除。

Helm 测试 Hook 不再包含在正式服务 Chart 的模板目录中；Go 测试副本会恢复这些 Hook。若要通过真实集群运行 `helm test`，需另行组装测试 Chart 并获得集群操作授权。本任务不执行集群安装。

## 隔离与结果

用例使用临时目录、隔离数据库和本地 HTTP fixture，不启动真实服务，不连接真实市场或集群。保存失败用例及其断言，不能以删除、跳过或放宽断言获得通过。

历史覆盖范围与旧验证记录保存在 [覆盖历史](COVERAGE_HISTORY.md)，其中的通过记录仅适用于记录时的版本。本次整理的验证结果见 [迁移验证](MIGRATION_VALIDATION.md)；每次交付仍应报告实际运行命令及失败点。

生成型制品权限回归使用 `LOCAL_MOCK=true python3 tests/run.py go --module root -- ./app/respo/logic/helm -run 'TestRuntime|TestArtifact|TestDynamicPackageLegacyAppAttributes' -count=1`，需安装 Helm。覆盖共享账号、受限角色、普通制品及自带 Chart。TestRuntimePolicyBinding 核对根 Chart 的原生策略、账号绑定及未开启特权时不生成策略。

应用分组回归使用 `LOCAL_MOCK=true python3 tests/run.py go --module root -- ./app/respo/logic/helm -run 'TestDynamicPackage|TestInstallResource|TestGeneratedWorkloadKindsAndStorageContract' -count=1`。检查主子应用的归组注解、制品保留容器资源配置、生成型 Workload 不下发该配置、未配置时无默认限制、动态下载归组转换，以及手动 Job 和安装 Hook 的区别。

制品分组回归使用 `LOCAL_MOCK=true python3 tests/run.py go --module root -- ./app/respo/logic/helm -run 'TestInstallBuildJobStaysOutsideScheduling|TestInstallResourceJobMembership|TestDynamicPackageGeneratedTemplateAnnotations|TestShellJobsShareApplicationGroup|TestSiblingAffinityRendersAllTargets|TestPluginMicroAppRendersTraditionModuleValues|TestGeneratedApplicationResourceGroups|TestWithMicroAppSubchartAddsIndependentChart|TestPackGatewayPluginToHelm' -count=1`。本地 Helm 渲染检查新包、旧版生成模板下载转换和重复转换。安装构建 Job 和 Hook 在任务与 Pod 模板上都有跳过调度的标记，清除继承的分组注解。手动业务 Job 按根应用的完整 AppGroup 名归组。验证默认和非默认空间、主子应用、建站插件与宿主亲和性，确保普通 Job 不含 CronJob 的并发策略字段。检查普通服务和负载均衡服务、Ingress、微应用及前端参数、网关插件和站点目标共用完整组名，保留原始发布名和服务选择器。

用 `LOCAL_MOCK=true python3 tests/run.py go --module root -- ./app/respo/logic/helm -run 'TestInstallResource' -count=1` 运行 Kubernetes 1.34 模板回归。检查 Deployment（含零副本）、StatefulSet 和 DaemonSet 的普通容器和初始化容器均不携带制品中的 CPU、内存或 GPU 声明，Pod 不附加默认限额或带宽注解。业务 Job 保留执行容器资源，下载副本的 Job 归组转换可重复执行。
