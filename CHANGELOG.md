## 2026-12-30 制品资源声明

- 移除资源启动参数编辑、自动推导、Helm 分配和下载时的资源模板转换。制品中保存的普通容器和初始化容器资源不随生成型 Workload 生效。应用组统一配额由面板调度器处理。

## 2026-12-15 制品资源兼容

- 新生成的 Chart 和动态下载副本保留旧版分组标签、Workload 分组注解与 MicroApp 类型注解。新旧值冲突时以 `w7panel.com/` 为准。

## 2026-12-15 任务来源兼容

- 脚本任务、构建任务、镜像仓库定时任务和动态包保留 w7.cc/job-source 系列键。

## 2026-12-15 制品元数据与 Pod 亲和性

- 旧主子 Chart 复用动态打包机制。过渡期工作负载 Pod 同时提供新旧调度标签和 CA 注入开关。

## 2026-12-15 应用资源分组与排序

- 制品生成器和旧主子包的动态转换同步处理资源标签、菜单排序、网关能力和亲和条件。四个 Go 包的专项测试通过。

## 2026-12-15 制品应用元数据整理

- 旧制品通过安装响应和动态 Helm 包转换应用属性及生成模板中的旧注解，保留自定义注解与原包。

## 2026-12-08 资源售卖菜单指定命名空间

- 安装 info 动态生成的资源售卖菜单改为 `app:w7panel-seller?namespace=default#/artifact-config?...`，明确查询 default 下的 Seller，来源制品地址和标题继续作为页面参数编码。
- 菜单变化参与动态包缓存键；已有基础包无需重新发布，已安装实例需升级安装才能更新入口，面板前端须支持 namespace 参数格式。
- 验证：Seller 菜单、动态打包及 MicroApp 子 Chart 共 9 项专项回归（含实际 Helm 渲染）、主模块 `go build ./...` 和 `go vet ./...` 通过；未部署或发布。

## 2026-12-02 公开制品配置读取

- 现有 info 接口增加 `configuration_only=true`，开放所有制品的基础信息和主子应用启动参数声明，收费制品接入无需先购买授权；不返回源码/Helm/Web 包地址、完整 manifest 或安装 ticket。
- 配置读取与安装复用主子应用必选状态、参数引用、PVC 自动参数及域名分组；安装授权和响应字段保持原流程，公开模式不受 full_manifest/runtime_context 扩展。
- 补充收费/免费/私有制品公开读取、下载凭据隔离、安装授权保留及共用声明回归，更新接口与架构文档。
- 验证：控制器专项回归、Go 静态检查通过；主模块完整回归未通过，失败位于本次未修改的迁移、旧商品 SDK、发布、Helm 和用户测试。

## 子应用导入候选修复

- 支持导入非单次安装应用，保留来源 once；安装依赖选择仍限制单次安装。导入与更新检查显式请求全部候选，远程仓库需同步升级。

## 2026-10-30

- 修复子应用 MicroApp 的 frontend_props.url 指向父应用的问题，统一复用 metadata.name 的生成规则，父应用分组保持不变。增加父子 Chart 实际渲染回归；更新打包说明与测试指引。

- 验证：LOCAL_MOCK=true 下父子应用实际打包/Helm 渲染回归及 MicroApp 子 Chart/展示元数据相关测试通过，git diff --check 通过；未发布、未部署。

## 2026-10-30（网关域名启动参数同步）

- 修复原生应用删除网关规则后 DOMAIN_URL 残留、手动删除保存后重新出现的问题；按有效规则同步自动参数，清理历史残留，保留自定义普通值和仅编辑来源启动参数的行为。更新操作与测试说明。

- 验证：LOCAL_MOCK=true npm run test:unit 共 17 项通过（新增 9 项）；两个修改模块 ESLint 检查和 git diff --check 通过。开发前同步因 GitHub 连接超时失败，基于当前代码修复；未发布、未部署。

- 导入现成 Helm Chart 时，ZPK 在根制品开启注册站点时，为每个主/子 Chart 统一设置 podAnnotations["w7.cc/inject-root-ca"]="true"，保留其他 Pod 注解；Chart 需通过 w7panel.podAnnotations helper 渲染 Pod 注解。子应用继承根制品注册站点开关；CA 注入不依赖 sidecar 名称或资源共享方式。

### 2026-11-10 install_formulas 返回各应用端口

- 安装 info 新增 `install_formulas[].ports`，从各应用自身 `container-v2` 聚合普通容器端口，供面板正确解析子应用 `%PORT%`，不新增请求。
- 新增主子端口差异、初始化容器、多容器和空列表回归用例；验证结果在完成测试后追加。

- 2026-11-10 验证补充：`go test ./app/respo/http/controller -run TestInstallFormulaPorts -count=1` 通过；未部署或发布。

## 2026-11-11

- 制品开发启动参数以“高级设置”替代“编辑描述”，支持文本、多行文本、单选、多选、独立选项、展示单位与说明。默认值只保存实际值，多选使用英文逗号拼接，候选值禁止包含英文逗号。
- 参数模型新增 options/unit，编辑保存与导入子应用局部保存保留高级配置；旧 `|` 候选值临时转换为默认选中首项的单选器，兼容分支标注下个版本移除。
- 同步制品打包文档；w7panel-ui/server 配套支持表单展示、字段透传与 Helm 转义，不增加按表单类型处理的后端分支。
- 验证：ZPK UI lint、临时目录构建、40 项前端单测通过；common/logic、formula 包测试及新增参数兼容 / Chart env 渲染专项测试通过。Helm 包现有覆盖项校验和 Sidecar helper 测试失败，使用修改前源码覆盖对照可复现。

- 2026-11-11 补齐系统镜像、传统应用自动生成的 IMAGE_VERSION 参数：用独立 options 保存版本列表，默认值取首个版本，不再生成竖线拼接值。新增两种类型的零 / 单 / 多版本及保存回显测试；自定义参数保持原值。
- 验证补充：上述两个 manifest 模块 lint 通过，UI 46 项单测全部通过（含新增 6 项内置版本参数回归测试）。

- 2026-11-11 启动参数高级设置：选项配置复用外层 manifest-config-table 的整行添加及文字删除样式，增加字段和选项行间距；新增默认值草稿与编辑控件，确认时定位当前参数行，避免表单重新初始化后写入旧对象。覆盖普通 / 导入子应用的四种输入类型 YAML 保存回显，以及父页面 manifest/file 保存请求中的默认值、单位、类型和选项。
- 验证：受影响 Vue / JS 文件 lint 通过，UI 57 项单测通过，临时目录生产构建通过（存在资源体积提示）；未执行真实服务浏览器联调。

- 2026-11-11：制品脚本 Job 在 metadata.annotations["w7.cc/title"] 中保留脚本标题，覆盖生命周期、系统包任务及手动任务；空标题回退到生成的任务名称。新打包的制品生效。

## 2026-11-13 启动参数分类展示

- 启动参数按域名配置、存储配置、基础配置、自定义参数分表展示，空系统分类隐藏，自定义参数保留添加入口。仅调整展示，沿用原有编辑限制、默认值控件、批量修改与序列化规则，不改变 manifest 协议或原始参数顺序。
- 分类表删除按参数对象定位原数组，避免分类行号导致误删。28 项参数相关测试、受影响文件 lint、临时目录生产构建通过；构建仅有资源体积提示。

## 2026-11-13 应用存储设置

- 原生应用、传统应用、系统镜像新增存储设置：设备模式为应用新建独立 PVC，分区模式选择已有 PVC 并补齐空子路径；保留固定 PVC、已有站点/系统层目录和未配置模式的旧行为。
- 设备模式复用面板存储类、容量和读写模式控件，使用每个 Chart 独立的 storage values；安装信息新增可选 storageMode，需配套面板后端。独立 PVC 在生命周期任务前创建、默认保留；已有 PVC 不重建，禁止静默切换运行中应用的 PVC。
- 验证：前端 83 项测试、受影响文件 lint 和临时目录生产构建通过（资源体积提示）；common/logic、安装 info 及 Helm 存储专项回归通过，覆盖三类应用、固定 PVC、已有目录、根目录和升级切换保护；面板后端 LOCAL_MOCK 存储专项通过。未部署、未执行真实集群安装。

- 2026-11-13：移除后端 StorageStartParams 及重复生成逻辑。新存储模式的启动参数只由编辑前端生成并保存，安装 info 与 Helm 打包保留已保存参数；未声明新模式的旧制品继续补齐 PVC_NAME。保留模式校验、PVC 生成和挂载逻辑。存储模式、保存参数保留、Helm 渲染、升级保护、旧随机目录及安装端口专项通过（common/logic 编译通过，无匹配测试）。

- 2026-11-13：按最新要求移除 prepareStoragePlatform / validateStoragePlatform 与自动补子路径逻辑；空路径、显式路径、subPathExpr 和用户原有随机目录标记保持原规则。前端仅整理存储参数和 PVC 引用，打包后端不再转换挂载。Storage 类型并入 manifest.go，storageValues 并入 helm_pack.go，删除临时新增的两个 storage 实现文件。前端 84 项测试、lint、临时目录构建通过（体积提示），Helm 存储渲染、旧随机目录与安装端口专项通过。

- 2026-11-13：存储模板仅在 device 模式生成，partition、未配置及未知模式不生成 PVC 模板；移除安装信息的 storageMode，通过既有设备启动参数识别。挂载解析改为沿用已有同名 volume 的 PVC，不因安装配置改变而中止升级，且避免创建闲置 PVC。三类应用模板边界、Helm 渲染、升级保留绑定、随机目录及安装端口专项通过；配套面板后端 LOCAL_MOCK 存储专项通过。未执行真实集群安装。

- 2026-11-13：存储模式提取为 common/logic/manifest.go 的 StorageDevice、StoragePartition 常量，统一安装 info 判断、Helm 模板生成判断及默认 values；协议值与运行行为保持不变。Helm 存储专项和安装端口专项测试通过。

- 2026-11-16：同步存储职责说明，独立 PVC 命名和资源生成由 ZPK Chart 负责；面板移除重复命名、隐藏参数补写及按模式强制覆盖，继续使用通用启动参数与独立域名安装参数通道。

- 2026-11-16：启动参数增加可选 lock 字段；安装响应将引用其他应用的 PVC_NAME 锁定，保留 hidden 和取值规则，实际引用赋值继续由面板处理；编辑器保存保留 lock。
- 验证：应用引用参数 Go 专项测试通过；前端参数测试 16 项、相关文件 lint 和临时目录生产构建通过（构建仅提示资源体积超限）。
- 2026-11-16：核对面板安装页面后，将安装参数自动 lock 扩大到所有普通模块引用，覆盖地址、端口、密码及 PVC；带点号后缀的数据库创建配置保留可编辑行为，面板引用赋值逻辑保持不变。
- 验证：Go 应用引用参数专项测试通过，面板参数展示与引用赋值测试共 7 项通过，git diff --check 通过。
- 2026-11-16：恢复引用参数原有编辑行为，取消 ZPK 按 module_name 自动设置 lock，仅保留显式配置；面板原有赋值与锁定逻辑继续保留，兼容旧制品库未返回 lock 的情况。
- 验证：取消自动锁定后，Go 参数引用专项测试通过；面板既有参数展示与引用赋值测试 7 项通过，git diff --check 通过。本次未改动面板的原有赋值及锁定代码。
- 2026-11-16：ZPK 保留安装参数 lock 判断，并与面板原行为对齐：只自动锁定引用同批其他应用的参数；外部引用、自引用和带后缀的依赖配置保留显式 lock。面板既有赋值、锁定与旧制品库兼容代码继续保留。
- 验证：Go 应用引用及安装控制器专项测试通过，覆盖同批引用锁定、外部引用可编辑、显式锁定、自引用与依赖配置；面板现有 7 项相关测试通过，git diff --check 通过。
- 2026-11-16：明确启动参数 lock 的迁移顺序：面板先兼容新旧返回、制品库随后更新，兼容期后再删除面板中重复的同批引用锁定判断；保留面板实际赋值、依赖校验及升级配置处理。仅文档变更，git diff --check 验证通过。
- 2026-11-16：说明面板 normalizeInstallFormulaStartParams 在兼容期内原样保留，包括其历史 PVC 转换、隐藏及锁定行为，后续统一清理。
- 2026-11-16：记录面板将旧单域名适配为内部 default 安装组的兼容边界；域名、SSL、DNS 配置按组独立保存，不新增 Helm default 变量或安装后绑定规则。后端专项、前端 13 项测试及组件编译通过，面板生产构建受原有 @openuidev/vue-lang 缺失阻塞。
- 2026-11-16：补充面板 Ingress 注解职责：旧 Ingress 与安装时额外启用 SSL 共用默认注解函数，DNS grant 统一合并，DomainGroupValues 仅作值转换；后端三个相关包的专项测试通过。
- 2026-11-16：移除制品 Chart 自动添加的 cert-manager.io/cluster-issuer、cert-manager.io/renew-before；由面板为所有自动 SSL 域名统一补齐。保留 TLS 引用、必填、强制 HTTPS 及跳转策略；先更新面板再更新制品库，直接 Helm 安装需自行配置证书。
- 验证：ZPK Ingress、多域名及运行期后端 Chart 渲染专项通过；面板 SSL/DNS、域名及原启动参数兼容专项通过，git diff --check 通过。
- 2026-11-16：记录旧主子应用各自 default 组的初始化复制及统一分组处理规则；不覆盖显式配置或新命名分组，不增加安装协议字段。后端专项、前端 15 项测试及组件编译通过。


## 2026-11-16 安装证书职责说明

- 更新 APPLICATION_HELM_PACKAGING.md：ZPK Chart 负责路由、TLS 引用及 HTTPS 策略，面板在 Helm 后置渲染中统一补充自动证书注解和按真实资源名签发的 DNS 授权，不再复刻 ZPK Ingress 命名规则。
- 验证：go test ./app/respo/logic/helm -run 'TestGeneratedIngress|TestDomainGroups|TestIngressRuntime' -count=1 通过；未部署或发布。


## 2026-11-16 占位域名使用多级域名格式

- 将未填写域名组的占位域名调整为 <24位哈希>.private.cluster.invalid；沿用原哈希输入及已有 Ingress 域名保留规则，继续按 .invalid 后缀跳过 TLS 和自动证书。
- 同步打包文档与已有渲染测试的完整域名格式断言。
- 验证：go test ./app/respo/logic/helm -run 'TestDomainGroups|TestGeneratedIngress|TestIngressRuntime' -count=1 通过；gofmt 与 git diff --check 通过。

## 2026-11-16 容器环境变量支持 Helm 模板

- 生成型 Chart 的普通容器、初始化容器和生命周期 Job 共用 env 渲染 helper，仅对包含 {{ 的 value 执行 tpl；空值、普通字符串、变量名及 valueFrom 保持原行为，不修改启动参数取值规则。
- 更新打包文档，新增实际 Chart 渲染测试，覆盖面板地址、根上下文、引号和换行、空值、Secret 引用及启动参数兼容。
- 验证：隔离选取包源码及相关测试运行 TestContainerEnvTemplates、TestStartParamsOptions、TestBuildShellJob 通过，git diff --check 通过。整包测试因已有测试引用缺失的 AutoSSL、MetricsPluginApp、Storage 等字段而无法编译；未修改这些无关测试。需重新打包制品后生效，未部署或发布。

## 2026-11-16 存储设置展示优化

- 移除存储设置上方的分割线与额外间距；弹框按两种存储方式分卡片展示，突出容量独享/共享并分行说明配置和注意事项，存储逻辑不变。
- 验证：files-manifest.vue 定向 lint、Vue 模板编译和 git diff --check 通过。

- 完整页核对：一并移除域名设置区底边，避免它在存储设置上方留下分割线；定向 lint 与 diff 检查通过。

## 2026-11-16 子应用独立域名分组安装

- ZPK 在 install_formulas 各应用项中返回 ingress，无路由返回 []；面板按子应用自身 ingress 构造安装配置，不再复制主应用分组。旧接口未返回该字段时仍按子应用启动参数生成 legacy default；normalizeInstallFormulaStartParams 保持原样。新增协议序列化和 HTTP 加载回归，验证结果待检查。

- 验证：ZPK controller 的 TestInstallFormulaPorts、TestInstallFormulaIngressMetadata 通过；面板 make test 定向运行 TestInstallFormula、TestNormalizeInstallFormulaStartParams、TestDomainGroups、TestLegacyDefaultDomain、TestLegacyInstallDefaultBinding，types/logic 均通过。新增加载→安装页配置→预检的子应用域名回归通过；两仓库 git diff --check 通过。未提交、部署或发布。

## 2026-11-16 过滤路由空匹配条件

- 修复制品 Header/Query 占位行的空 key 被拼成非法 Ingress 注解名：表单序列化和 Helm 打包均过滤空白 key，保留有效条件的空值、方法和重写；补充前端及真实 Chart 渲染回归。

- 验证：16 项前端域名参数测试与定向 lint 通过；3 项真实 Helm 渲染回归通过，覆盖空匹配键、合法 Header/Query、方法、重写及 HTTPS；git diff --check 通过。

## 2026-11-16 首个域名组固定必填

- 后端包域名编辑页第一组必填勾选框禁用，加载、编辑和保存统一保证 required=true；删除首组时下一组自动成为必填，其他组保留独立设置。补充初始化、保存归一化及删除首组回归。

## 2026-11-16 缩短并标识占位域名

- ZPK 新生成占位域名的哈希前缀由 24 位缩短为 12 位，保留后缀和现有域名保留逻辑；面板域名管理为 .invalid 保留域名标注占位域名并说明不可访问，相关域名和路径不提供访问链接，兼容旧长度。

- 首组固定必填：18 项域名参数回归通过；初次 lint 发现新加的一处直接 prop 赋值及原组件已有问题，新增代码已调整为既有局部对象更新方式，后续复核。

- 验证：18 项域名编辑回归、2 项真实 Helm 分组/升级渲染回归通过，ZPK UI 生产构建通过（仅体积提示），git diff --check 通过。form-ingress.vue 定向 lint 仍有 4 处已有 prop 修改告警，新增代码未增加告警。

### 2026-11-16 域名启动参数标识编辑

原生应用域名启动参数的标识支持手动编辑，同步更新对应 ingress.domainParam；校验环境变量标识格式及重复名称。首组默认 DOMAIN_URL，后续新组英文名称默认生成 DOMAIN_URL_<大写名称>（连字符转下划线，重名追加数字）；中文名称沿用数字默认值，不转拼音。已保存或手动编辑的标识不随分组名称改变。面板协议及参数取值规则保持不变。

首组域名启动参数标识保持只读，默认 DOMAIN_URL 不向用户开放改名；后续分组可编辑标识，保留已有首组标识的兼容行为。

### 2026-11-16 核心服务属性名称

制品基础信息弹框和版本信息中的“官方应用”统一显示为“核心服务”。保留 w7.cc/official-app 注解及读写逻辑，兼容已有制品与面板应用组注解同步。

### 2026-11-17 核心服务独立注解

制品基础信息与版本信息的核心服务属性改为读写 w7.cc/core-service，并统一内部字段为 coreService。旧 w7.cc/official-app 不再作为核心服务属性读取；已有数据不批量迁移，面板代码保持不变。验证：两处 Vue 组件定向 lint、模板编译与 git diff --check。

2026-11-17：按最终命名统一使用 w7.cc/core-app，表单字段同步为 coreApp，页面仍显示“核心服务”；替代本次调整中的 core-service 命名。

### 2026-11-17 简化存储设置提示

删除存储设置中安装时、创建后、目录容量和子路径的四段辅助提示，保留存储方式选择及原有功能。

### 2026-11-17 统一监控插件与 K8sYaml 配置

监控插件显示同款 Helm 启用开关及 YAML 配置区，允许仅 YAML；两种类型关闭 Helm 时仅保存 YAML，防止隐藏的旧 Chart 继续参与打包，重新启用时保留本次编辑中的 Chart 输入。更新纯 YAML 打包回归和配置文档，同时移除存储提示删除后的空列表容器。

## 2026-11-26

- 启动参数新增独立资源配置和容器 limits 默认值派生，生成 Chart 消费显式资源输入，默认不限制。
- 验证：资源参数渲染测试、前端资源状态测试、相关文件 lint 和 UI 临时目录构建通过。
- 2026-11-27：资源启动参数的 GPU 数量单位统一为“个”，与应用配置一致；重新保存资源配置时同步规范单位。

## 2026-11-30 原生应用容器限制同步资源默认值

- 确认应用配置后，按普通容器 CPU、内存、GPU limits 合计自动生成缺失的资源启动参数，填写默认值即开启对应类型；初始化容器不参与合计。已有默认值跟随原合计时同步更新，手工设置的不同默认值保留；普通保存不重新开启已清空类型，同名普通参数冲突时提示并保留。修复首次创建容器时旧容器列表缺省的同步。协议字段与安装默认不限制资源行为保持不变。
- 验证：资源同步 6 项专项测试、相关 JS lint、临时目录生产构建与差异检查通过（构建有资源体积警告）；全量 UI 单测运行时 108/116 通过，8 项失败用修改前资源模块对照可复现，位于已有内置版本选项和文档草稿测试；追加第 6 项资源专项后专项全部通过。未部署、未发布、未执行浏览器联调。

## 2026-12-01 应用资源售卖菜单

- 安装 info 与制品市场菜单一样，通过动态 Helm 子 Chart 注入 founder 资源售卖入口，复用面板 app: 跨应用菜单与 Seller 制品配置页；主子应用原有菜单不变，子应用不重复增加。
- 菜单固定根制品来源，不包含安装订单或凭据；Seller 自身不增加入口。基础包不变，菜单及来源进入动态包缓存键。

## 2026-12-02 资源启动参数不限制行为修复

- 通用 Workload 渲染时，已声明的 CPU、内存、GPU 资源启动参数先清除容器 values 中对应的 limits/requests；空值不再回退到原有限制，非空值应用新限制。保留未声明类型、其他资源字段及初始化容器配置；GPU requests 更新时保留其他请求项。不修改安装协议或新包省略 manifest 容器资源的既有规则，已发布包需重新打包后包含此修复。
- 验证：6 个资源配置真实 Chart 渲染场景及 Deployment/StatefulSet/DaemonSet、初始化容器和无端口 Chart 回归通过，git diff --check 通过。Helm 包全量测试仍有配置路径校验（4 个子用例）和服务 Chart Sidecar helper 缺失两组失败，使用修改前模板在临时源码副本中复现。未部署、未发布、未操作真实集群。

## 2026-12-02 文档默认首页预览样式

- 将 Markdown 基础样式从文档独立启动入口移入 Markdown 预览组件，使主前端嵌入文档时也能加载标题、表格、列表及引用样式；已有正文与生成规则不变，无需重新生成文档。
- 验证：组件及独立入口定向 lint、文档 UI 的 5 项测试、默认首页生成相关 Go 测试、主前端临时目录生产构建通过（构建提示资源体积与 Browserslist 数据过期）；用真实首页生成函数输出的测试内容挂载只读组件，在隔离浏览器中确认排版。未发布、未部署。

## 2026-12-02 公开制品 Info 匿名权限校验

- `checkFormulaPullPermission` 对无本地用户、无 Registry Bearer token 的请求，以 `user_id=0` 调用现有权限 Check，公开制品及公开 namespace 继承按权限服务判断直接放行；拒绝后仍由 Registry 提供真实认证挑战，权限服务故障返回 503。保留本地用户授权、管理员及外部 Bearer 校验流程；市场分流与响应协议不变。同步更新制品模块授权文档。
- 验证：先以回归测试复现匿名公开制品被拒绝，再修复；控制器、Registry 仓库权限、Registry 客户端测试全部通过，权限 SDK 包编译通过，控制器 `go vet` 和 `git diff --check` 通过。新增覆盖匿名公开/私有、匿名权限服务故障，保留 Registry challenge 与本地用户/Bearer 用例。未发布、未部署。

- 2026-12-15 制品编辑器保存应用属性时统一写入 w7panel.com/app-attribute。生成 Helm 工作负载和 Job 时过滤应用级属性。155 项 UI 测试、变更文件 lint 及 6 组 Helm 相关测试通过。旧制品和 AppGroup 由新版面板兼容。

- 2026-12-15 旧制品安装和升级响应将三个功能开关拆为独立键，面板按 addon-type 和功能标签筛选，生成型主、子 Chart 通过统一动态 Helm 变换清理 Pod 中的应用属性。保留原包与完整导入 manifest。16 项专项通过，controller、formula、zpkmarket 包通过。Helm 包的配置覆盖校验和项目 Chart Sidecar 两项失败在未修改的 HEAD 上复现。

- 2026-12-15 AppGroup 应用类型统一从 addon-type 标签读取，旧 manifest-type 键和仅有 spec.addon.type 的对象在升级时通过 Shell 脚本迁移。

- 2026-12-15 同步面板升级时自动迁移 AppGroup 的说明，其他资源及 Helm Release 继续独立迁移。面板升级脚本的离线回归通过。

- 2026-12-15：生成型集群特权应用改用命名空间 Role、RoleBinding 和受限运行账号，主子应用、Sidecar、文档首页与 Helm 渲染回归通过。Helm 整包的四个无效参数路径用例在修改前后均失败。

- 2026-12-17 生成型 Helm 工作负载和自定义业务 Job 通过 w7panel.com/group-name 注解归入根 Release 对应的 AppGroup。生命周期 Hook 和镜像构建 Job 不占用应用组配额。同步动态模板转换和缓存版本。LOCAL_MOCK 下 Helm 渲染专项、6 项资源参数界面测试和 Helm 包构建通过，未部署。

- 2026-12-18 补充安装源码构建 Job 的离线 Helm 渲染回归。原始包和动态下载副本均保留归属标签，不写分组调度注解。分组相关用例通过。Helm 参数校验的 4 个失败子用例在原提交 bcc5823 上复现。

- 2026-12-18 生成型工作负载使用 Kubernetes 1.34 Pod 级 CPU、内存限制，随初始副本数均分 CPU、内存和带宽。DaemonSet 按节点申请，业务脚本 Job 保留执行容器配置。安装任务和 Pod 由模板标记跳过组调度，下载副本同步更新。LOCAL_MOCK 下 Helm 包构建及除 TestHelmConfigOverridesRejectInvalidInputWithoutWriting 外的 Helm 包测试通过，原提交也有该测试的 4 个失败子用例。未部署。

- 2026-12-18 修正制品打包文档中 custom 脚本任务的准入时机。暂停的任务可以随制品安装，执行时再检查组限制的 CPU、内存和带宽。LOCAL_MOCK 下 Helm 包的 TestInstallResource 系列测试通过，未部署。

- 2026-12-23 生成型 Chart 的工作负载和脚本 Job 在非默认空间使用完整 AppGroup 名，同步 Pod 标签、脚本与共享存储的亲和条件。手动脚本参加组调度，生命周期 Hook 继续跳过调度。LOCAL_MOCK 下 Go 构建和 25 项定向测试通过。使用新旧模板对照验证了 default 和 team 的打包、动态下载与 Helm 渲染。Helm 全包仍有 TestHelmConfigOverridesRejectInvalidInputWithoutWriting 的 4 个原有子用例失败。未部署。

- 2026-12-23 ZPK 生成的 Service、负载均衡 Service、Ingress、构建 Job 及 Pod、MicroApp、WasmPlugin 和 Site 统一使用根发布的完整 AppGroup 名。同步微应用前端参数和站点引用。独立微应用子 Chart 自带分组模板并更新动态包缓存版本。保留原发布名、资源名、选择器和存储路径。LOCAL_MOCK 下 Go 构建与 80 项定向回归通过，Helm 全包 128 项通过，TestHelmConfigOverridesRejectInvalidInputWithoutWriting 仍有 4 个原有子用例失败。未部署。

- 2026-12-23 编辑器、安装响应、生成型 Chart 和历史包下载副本区分 addon.w7panel.com/ 扩展与 app.w7panel.com/ 运行配置。保留 Helm 恢复需要的应用属性，防止 Pod 模板通过覆盖值或 Sidecar 引入应用属性和分组控制。LOCAL_MOCK 下两端构建、前端 lint、3 项编辑器测试和 Helm 渲染回归通过。排除原版本也失败的 TestHelmConfigOverridesRejectInvalidInputWithoutWriting 后，3 个 Go 包通过。控制器测试曾出现异步读取 OCI 图标时数据库为空，单包重跑和最后一轮均通过。未部署。

- 2026-12-23 从改名前的原始键直接转换到最终键。转换集中在读取 manifest 和已有 Helm 包动态下载，安装响应只格式化独立开关。新模板和编辑器使用最终键，保留原有分组、Pod 标识和 MicroApp 类型双写。生成 Chart.yaml 时不复制应用扩展。LOCAL_MOCK 下两端构建、编辑器 lint 与 3 项测试、9 个原始模板的重复转换检查通过。排除基线失败的 TestHelmConfigOverridesRejectInvalidInputWithoutWriting 后，3 个 Go 包通过。未部署。

- 2026-12-24 读取 manifest 时，版本与制品级基础信息的注解各转换一次。GetBaseInfo 和 ApplyBaseInfo 复用转换结果，保留制品级设置优先级，归档不改写原设置。LOCAL_MOCK 下 Go 构建、Formula 和 Controller 全包测试及 Helm 注解与打包专项通过。市场商品可见性测试 TestPublishedGoodsVisibilityFollowsPrice 仍失败，原版也可复现。未部署。

- 2026-12-24 同步 README 的面板迁移说明，网关插件随升级自动处理，业务 Pod 模板保持原样。已对照面板脚本帮助和离线回归核对迁移选项，未修改制品代码。

- 2026-12-24 README 说明节点驱逐页面兼容旧 Pod 删除保护，删除已取消的存量标签和 PVC 批量迁移指引。已核对面板迁移脚本和前端回归，未改制品代码。

- 2026-12-25 整理带字段说明的 AppGroup 安装快照。安装响应过滤制品自填的安装票据、面板地址和通知状态，完整导入保留原始声明。订单与静态资源处理日志移除明文票据。LOCAL_MOCK 下主程序构建、控制器全包、制品与 Helm 专项、编辑器注解回归和 AppGroup CRD 校验通过。未部署。

- 2026-12-25 制品基础信息、安装响应和编辑器统一使用 `w7panel.com/core-app` 与 `w7panel.com/deny-delete`。加载时兼容原有开关，保留显式关闭。生成模板和历史下载副本过滤传入 Pod 的两个应用开关。LOCAL_MOCK 下 Go 专项、166 项前端测试、前端 lint、前后端构建和 AppGroup 示例校验通过。未部署。

- 2026-12-25 精简 ZPK 安装响应，制品声明的同名回调字段按通用注解规则返回，面板负责保护实际票据和回执。更新 AppGroup 依赖标签示例和工作负载删除保护说明。LOCAL_MOCK 下控制器全包、制品与 Helm 专项通过。示例与面板生成结果一致并通过 CRD 校验。未部署。

- 2026-12-25 删除动态下载时针对 Sidecar 和镜像构建 Job 两处旧模板的应用开关字符串替换。主子 Chart 继续清理 values.yaml，新模板保留 Pod 注解过滤。更新动态包缓存版本。LOCAL_MOCK 下 31 项 Helm 专项测试通过，未部署。
