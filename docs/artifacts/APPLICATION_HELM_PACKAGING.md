# ZPK 五类应用及 Helm Sidecar 的打包、依赖与存储说明

## 轻云桌面（2026-12-01）

前端类型生命周期通过统一注册表接入，扩展方式见 [Manifest 类型注册](../../ui/MANIFEST_TYPE_REGISTRY.md)。此注册机制不改变后端打包协议和分流优先级。

新增 `cloud-desktop` 通用类型，复用系统镜像打包分支及其版本替换、Sysbox 系统层持久化和运行配置保留。镜像、环境、端口、卷、认证、域名和菜单由界面配置并保存，通用加载 / 打包链路不补写默认配置，不改写 Binding，也不增加专属 Helm/YAML 输入限制。编辑、打包、存储和面板配套边界见 [轻云桌面](CLOUD_DESKTOP.md)。

## 资源启动参数（2026-12-17）

普通安装只使用各应用启用的资源参数。Seller 交付的组总额由 `Install.spec.appGroupResources` 传入根 AppGroup。生成型 Deployment、StatefulSet、DaemonSet 和手动执行的 custom Job 在 `metadata.annotations["w7panel.com/group-name"]` 写入根应用的完整 AppGroup 名。默认空间使用发布名，其他空间使用 `<namespace>.<release>`。标签继续用于收集和亲和性。面板对未显式归组的工作负载和业务任务使用 `meta.helm.sh/release-name` 匹配同空间的组。安装与升级等生命周期 Hook、安装时的源码构建 Job 保留归属标签，在 Job 和 Pod 模板注解上写入 `w7panel.com/skip-appgroup-scheduling: "true"`，并移除显式分组注解，避免安装任务占用业务额度。动态下载时为旧版生成型模板补齐标记。自带 Chart 需自行标记要排除的任务。

启动参数的独立“资源配置”使用现有 `platform.startParams`，以 `type` 区分 `resource-cpu`、`resource-memory`、`resource-gpu`、`resource-bandwidth`，单位分别为核、MiB、个、Mbps。GPU 对应应用配置中的物理卡数量；算力百分比与显存 MB 为应用配置中的其他字段。资源配置中填写正数即生成对应参数，GPU 必须为正整数；留空不生成参数，也不在安装界面显示。原生应用确认“应用配置”时，按普通容器 limits 合计自动开启 CPU、内存、GPU 对应资源类型并填充默认值；初始化容器不计入，带宽不从容器推导。已有参数与修改前普通容器 limits 合计相同时同步更新，已手工修改为不同值的默认值保留。单独在资源配置中清空类型后，普通保存和重新加载不会自动开启；再次确认含有限制的应用配置时会重新开启。自动开启遇到同名普通启动参数时提示冲突并保留原参数，不创建重名参数。

安装表单统一“不限制资源”开关首次开启，即使存在默认值也不应用限制。默认值保留用于展示和关闭开关后的填写；开启时传空字符串，单项空字符串同样表示不限制。资源参数沿用现有启动参数传递链路，不新增 panel-server 接口或资源字段。

对于声明了资源启动参数的 CPU、内存或 GPU，Workload 渲染先清除普通容器 values 中该类型原有的 limits/requests，再应用显式输入；空值不会回退到原有限制。初始化容器只清除已在 Pod 上设置的 CPU 或内存的 requests 与 limits，保留其他资源配置。新生成 Chart 仍沿用不直接写入 manifest 容器资源的既有规则；上述清理也适用于安装覆盖 values 中已有容器资源的情况。

生成 Chart 的资源参数默认值为空，不注入普通环境变量。目标集群需要 Kubernetes 1.34 及以上版本并启用 `PodLevelResources`。每个应用按自身 Helm values 中的 `replicas` 均分 CPU、内存和带宽。CPU 按毫核、内存按字节、带宽按 bit/s 向下取整，无法分配正数时渲染失败。零副本保留单份模板，DaemonSet 每个节点一份。扩缩容不重算模板，重新安装或 Helm 升级时按当次参数计算。

CPU 和内存写入 `spec.template.spec.resources.limits`，由整个 Pod 共享。带宽写入 Pod 的 ingress/egress-bandwidth 注解，实际限速依赖网络插件。每个副本的 GPU 数量保持整数，按普通容器原权重分配，余数归首个参与容器，未配置权重时给首个普通容器。自定义 Helm 模板仍由应用自行消费启动参数。

脚本 `type: custom` 的任务使用所选执行容器自己的 `resources`，缺省取第一个普通容器。子应用的安装额度不覆盖任务配置。暂停的业务 Job 可以先随制品安装。执行时必须声明组限制的 CPU、内存和带宽。已有 Job 模板不可修改时，需要使用补齐声明的模板新建任务。安装脚本和源码构建任务按跳过标记放行。

> 本文基于仓库当前工作树实现整理，覆盖原生应用、应用插件、传统应用、Helm/K8sYaml 应用和系统镜像。文中“当前实现”指当前 Go/Vue 文件表达的运行路径，不把 `DEPENDENCY_EXPORTS_DESIGN.md` 中尚未落地的建议当成现有能力。
>
> 最后核对日期：2026-10-12。

## 1. 结论摘要

五类应用最终都由 `PackManifestToHelm` 生成一个 Helm Chart，但内部有四种主要打包路径：

| 应用类型 | manifest 值 | 打包路径 | 主要运行资源 | 运行时存储 |
| --- | --- | --- | --- | --- |
| 原生应用 | `docker` | 通用工作负载生成器 | Deployment/StatefulSet/DaemonSet、Service、Ingress、Job | 外部 PVC、StatefulSet claim template、emptyDir 或 hostPath |
| 应用插件 | `app-plugin` | 应用插件专用 Job 打包器 | Helm hook Job，可选 MicroApp/Site；没有自己的常驻 Workload | 复用所选传统应用的 `site-storage` PVC |
| 传统应用 | `tradition` | 通用工作负载生成器 + 传统应用增强 | Workload、Service、Ingress、代码/NGINX Job、可选 NGINX 子 Chart | 安装方传入的 `PVC_NAME`，主要挂载为 `site-storage` |
| Helm/K8sYaml 应用 | `helm` | `helm_helmapp.go`：解包并改写用户 Chart，或把 YAML 写入 templates | 完全由用户 Chart/YAML 决定，ZPK 可追加子 Chart、MicroApp、Site、sidecar | 完全由用户 Chart/YAML 决定 |
| 监控插件 | `metrics-plugin` | 复用 Helm/K8sYaml 打包，支持仅 YAML、Chart 或 Chart 加附加 YAML | 由用户 Chart 决定，不生成 Higress WasmPlugin | 由用户 Chart 决定 |
| 系统镜像 | `system-image` | `helm_systemimageapp.go`，复用通用工作负载生成器 | Sysbox Deployment、Service、Job | 安装方传入的 `PVC_NAME`，仅供 Sysbox 持久化系统层 |

最重要的边界：

- `platform.depends` 描述安装依赖关系，但真正被内嵌进 `charts/` 的普通子应用来自同一制品下保存的 `*/manifest.yaml`，不是仅凭一条 `depends` 记录即时下载。
- `type: out` 是单独安装的外部依赖；`type: in` 是随当前包保存/打包的子应用关系。
- 原生应用、传统应用和系统镜像都可以声明 PVC volume，但未启用独立存储模式时，通用打包器不会为 Deployment 自动创建 PVC。空 `claimName` 在渲染时取 `.Values.PVC_NAME`。
- 未启用独立存储模式时，只有 StatefulSet 的 `platform.volumeClaimTemplates` 会随 Workload 生成 PVC；应用插件不拥有 PVC；Helm 应用是否创建 PVC 取决于用户 Chart。
- 前端 zip 不会塞进最终 Helm tgz。Helm 里生成的是 `MicroApp` CR，前端文件仍由 ZPK 的附件下载接口提供。
- manifest 的 `application.order` 用于声明同组 MicroApp 顺序，生成时原样写入 `metadata.labels["w7panel.com/order"]`。主应用为 `0`，子应用在新建、导入或删除后按当前列表重新编号为 `1...n`，ZPK Market 动态 MicroApp 固定为 `9999`；打包过程不使用 `platform.depends` 重新推导顺序。

## 2. 总体数据与打包流程

```mermaid
flowchart TD
    UI[制品编辑器] -->|保存 manifest.yaml 和子应用 manifest| Depot[本地 Depot]
    UI -->|上传 zip/tgz| Storage[/Storage/YYYYMM/hash.ext]
    Depot --> DB[(SQLite/MySQL\nFormula/Version/Setting)]
    Depot --> OCI[(OCI Registry\nmanifest、图标、源码、前端、原始 Helm 附件)]
    Depot --> Load[GetFormula 加载并兼容旧 manifest]
    OCI -->|本地缺失时恢复| Load
    Storage --> Load
    Load --> Pack[PackManifestToHelm]
    Pack --> Native[通用 Workload\n原生/系统镜像]
    Pack --> Plugin[应用插件 Job]
    Pack --> Tradition[传统应用增强 Workload]
    Pack --> UserHelm[用户 Helm/YAML 解包改写]
    Native --> TGZ[最终聚合 Helm tgz]
    Plugin --> TGZ
    Tradition --> TGZ
    UserHelm --> TGZ
    TGZ -->|一次性 token URL| Installer[面板安装端]
```

### 2.1 编辑和保存

1. 根应用保存在 `manifest.yaml`。
2. 子应用保存在 `<child-identifie>/manifest.yaml`。
3. 上传的后端 zip、前端 zip、Helm tgz 统一写到逻辑路径 `/Storage/YYYYMM/<md5>.<ext>`，manifest 中记录成 `file:///Storage/...`。
4. `Formula`、版本、状态、商品信息、公式级基础信息等结构化元数据存入 SQLite 或 MySQL；完整 manifest 内容仍以文件/OCI layer 为主。
5. 公式级 `Setting.BaseInfo` 会在读取、发布和返回时覆盖版本 manifest 的名称、描述、注解、单次安装、集群权限和站点注册字段。

### 2.2 发布到 OCI Registry

发布时 `Depot.packToOci` 将以下内容作为 OCI artifact layers 推送到内置 Registry：

| 内容 | OCI media type |
| --- | --- |
| 图标 | `application/vnd.w7.formula.icon+png` |
| manifest 文件集合 JSON | `application/vnd.w7.formula.files.json+json` |
| 后端源码 zip | `application/vnd.w7.formula.code.zip+zip` |
| 各应用前端 zip | `application/vnd.w7.formula.code.web.zip+zip<identify>` |
| 各应用原始 Helm tgz | `application/vnd.w7.formula.helm.zip+zip<identify>` |

OCI repository 名为：

```text
<DEPOT_OCI_NAMESPACE>/<formula-identifie 中的 - 替换为 _>
```

CLI 的 `app push/pull` 复用本节的 OCI 格式，不增加应用包外壳或专有索引层。本地根 `manifest.yaml` 与子应用 `apps/<identifie>/manifest.yaml` 转换为现有 `files.json` 路径；主子应用附件统一放在 `apps/<identifie>/assets/`，主应用在根 manifest 中使用 `./apps/<主应用标识>/assets/...` 引用，不重复保存主应用 manifest；完整目录规范和命令见 [CLI 发布工具](../../cli/README.md)。本地附件路径可通过标准 OCI descriptor title annotation 还原，未声明 annotation 时按附件类型使用默认目录名。CLI pull 将附件安全解压为可编辑目录，push 将后端、前端目录稳定打包为 ZIP，将 Helm 目录打包为 TGZ；附件内部文件不单独生成 OCI 层。CLI 只有 pull 解包；app update 从目录导入完整附件、替换目录内文件或覆盖 / patch manifest，不接受压缩包；只有 push 打包，服务端协议保持不变。

CLI 沿用一个后端 ZIP、多个前端包的原有约定：主应用后端源码使用原无路径后缀的 media type，多个前端包按原有媒体类型路径后缀区分，不扩展多后端包协议。`latest` 是 OCI 版本别名，推送事件不将其创建为业务版本；CLI 的上传成功不代表 Helm 构建或市场发布完成。

CLI 在本地生成完整 manifest，并按内容摘要复用仓库已有 blob；服务端推送回调识别应用包、同步版本及失效缓存，不参与增量合并或重新打包。CLI 指定 `--publish` 时携带 OCI manifest annotation `w7.cc/auto_publish: "true"`；回调校验应用拥有者 / 管理员后，直接调用上层 `FormulaPublish.PublishFormula`，复用 OCI 上传之后的市场同步与 Helm 发布队列，沿用制品已有云端账号绑定和自动同步市场设置。未指定时只同步版本；最终状态以服务端队列结果为准，旧服务端忽略该 annotation。附件继续在后续 `GetFormula` 读取时按原逻辑恢复；管理端 `packToOci` 也保持原有打包逻辑。

本地缓存缺文件时，`GetFormula` 会根据 OCI layer 把 manifest、源码、前端包、Helm 包恢复到 Depot。

### 2.3 生成最终 Helm 包

`PackFormulaToHelmAndPack` 的落点为：

```text
<DEPOT_LOCAL_BASE_DIR>/Helm/Formula/<application-identifie>/  # 临时 Chart 目录
<DEPOT_LOCAL_BASE_DIR>/Helm/<identify_with_underscores>-<versionId>.tgz
```

打包完成后临时 `Helm/Formula` 目录会删除，tgz 保留并复用。需要按订单或角色替换 MicroApp bindings 时，会在同目录生成带 SHA-256 缓存键的动态 tgz。

`/zpk/respo/info/...` 返回最终 `helm_url`；下载地址是 `/zpk/zip/download/<token>`。普通动态 Helm token 使用内存映射且下载后删除映射，后端代码包还支持由应用、版本、路径签名的稳定 token。

## 3. manifest 中保存了什么

核心模型在 `common/logic/manifest.go`。

### 3.1 顶层字段

| 字段 | 内容 | 谁使用 |
| --- | --- | --- |
| `application` | 名称、标识、作者、类型、版本、注解、是否只装一次、是否需要集群权限、是否注册站点 | UI、打包分流、Chart 标签、Site/sidecar、商品逻辑 |
| `platform` | 容器、Workload、存储、网络、启动参数、依赖、Shell、Helm/应用插件专属配置 | Helm 打包器和安装端 |
| `bindings` | 菜单、角色、加载方式、后端路由、请求代理、前端 props | `MicroApp` CR 和动态市场菜单 |
| `source` | 后端源码或应用插件/传统应用代码包，通常是 zip | Kaniko 构建 Job 或代码安装 Job |
| `web` | 前端构建产物 zip | 是否生成 MicroApp，以及 info 接口的 `webzip_url` |
| `v` / `version` | manifest 协议版本 | 对外 info 返回时设置为 3 |

### 3.2 `application`

关键字段如下：

- `name`、`identifie`、`description`、`author`、`version`。
- `type`：五类应用的分流字段。
- `once`：是否只允许安装一次。传统应用和系统镜像的 UI 强制为 `false`。
- `clusterPrivileges`：生成型根 Chart 的 ServiceAccount 使用 `w7panel.com/restrict-resources: "true"` 标签，去掉 founder 注解。根 Chart 同时生成命名空间级 Role、RoleBinding 和 service-account-token Secret，子应用默认沿用根账号及权限；未开启时沿用 `default`，sidecar 仅追加所需读取权限。用户 Helm Chart 自己管理账号和权限。
- `registerSite`：根 Chart 追加 `Site` CR，同时自动引入 `w7panel-cloudnoauth` sidecar Chart。
- `annotation`：保存通用属性和自定义注解。类型配置随版本保存在 `platform`，应用组专属属性不进入 Pod。
- `w7panel.com/` 用于面板标准字段。AppGroup 的 `addon-type` 来自 `application.type`。制品通过 `application.annotation` 声明 `w7panel.com/core-app`（系统应用）和 `w7panel.com/deny-delete`（面板卸载保护），面板将启用的开关写到 AppGroup 的同名标签。两项独立生效。分组、标识、标题、菜单顺序、版本和调度控制保留面板前缀。Job 及其 Pod 使用 `w7panel.com/job-source`，来源名称和标题分别使用 `job-source-name` 和 `job-source-title`。
- `addon.w7panel.com/` 用于制品扩展。`parent` 声明父应用，面板解析后写入 `w7panel.com/parent` 标签。ZPK 原样传递 `app-attribute` 数组和其他扩展。生成 Chart.yaml 时不复制应用扩展。
- `app.w7panel.com/` 用于传入 Pod 模板的运行注解。ZPK 为 `inject-root-ca` 和 `tradition-tool-restart-revision` 转换历史 Pod 键。为兼容面板 Webhook，历史 `root-ca-bundle-image`、`lxcfs`、`create-pod` 也保留转换。显式声明的其他 `app.w7panel.com/` 注解仍按前缀传入 Pod。原生 `sysbox/rootfs-rw-layer`、`kubernetes.io/ingress-bandwidth` 和 `kubernetes.io/egress-bandwidth` 保持原名。其他第三方应用注解只留在 AppGroup。自带 Chart 可直接声明自己的 Pod 注解。

| 资源 | 使用 `addon.w7panel.com/` 的属性 |
| --- | --- |
| AppGroup | 面板保留 `ticket`、`panel-install-url` 和 `notify-installed` 注解。它们分别记录安装票据、面板地址和安装通知成功状态 |
| 工作负载、脚本 Job | `tradition-runtime-config`、`custom-hook` 注解 |
| Ingress | `deny-delete`、`require-https`、`ssl-redirect`、`tls-route` 和 `ingress-backends` 注解 |
| MicroApp | `presentation-key` 标签，`presentation-mode` 和 `manifest-type` 注解 |
| WasmPlugin | `plugin-support-global` 和 `plugin-support-rule` 注解 |

参见 [AppGroup 安装快照与字段注释](appgroup.yaml)，对照制品声明、面板生成的查询标签、Helm 发布归属和安装状态。面板按 `spec.dependencies` 生成 `w7panel.com/depends.appgroup.<目标组名>` 标签，并同步到所属 MicroApp。标签直接使用完整目标组名，包含空间前缀时总长也不能超过 46 个字符。

旧键只在以下两个入口转换。UI 和新模板直接使用最终键。

1. 读取 manifest 时，`loadManifest` 对版本注解和根制品已有的 `Setting.BaseInfo` 注解各调用一次 `NormalizeArtifactAnnotations`，转换 ZPK 管理的历史 `w7.cc/` 字段。两个应用开关按 `w7panel.com/`、`addon.w7panel.com/`、`w7.cc/` 的顺序取第一个存在的键。每份数据中已有的最终键优先，包括显式关闭值。`GetBaseInfo` 和 `ApplyBaseInfo` 复用加载结果，只过滤内部字段并同步注册站点的证书注入开关。传统应用、系统镜像、轻云桌面和插件的类型配置继续按 `platform` 处理。版本文件保持原样。安装响应的 `InstallAnnotations` 只判断 `core-app` 和 `deny-delete` 是否启用。面板用 `map[string]string` 读取注解，因此普通安装响应将布尔值转为字符串，完整导入保留原始类型。
2. 下载已有 Helm 包时，`WithResourceMetadataMigration` 在临时副本中更新生成型主、子 Chart 的模板、lookup、values 和亲和条件。历史 Ingress 的 `w7panel.com/tls-route` 直接转成 `addon.w7panel.com/tls-route`。自带 Chart 只处理平台生成的 MicroApp 和注册站点相关配置。转换复用动态下载缓存，保留原 tgz 和版本号。

普通安装响应按通用规则保留 `application.annotation` 中的声明并将布尔值转成字符串，完整导入保留原始类型。面板生成 AppGroup 时忽略制品声明的回调键，仅从安装响应的顶层 `ticket` 获取票据。安装和卸载回调、静态资源回源继续使用原有参数。面板升级时整组迁移旧注解，运行时只读取 `addon.w7panel.com/` 下的回调信息。`w7panel.com/addon-record` 继续关联安装记录，`spec.addon` 不变。

原有分组字段继续同时写 `w7panel.com/group-name` 和 `w7.cc/group-name`。工作负载 Pod 保留 `identifie` 的双标签，MicroApp 类型同时写 `addon.w7panel.com/manifest-type` 和 `w7.cc/manifest-type`。新生成的 MicroApp 通过 `spec.bindings` 和 `spec.config-v2.props.roleConfig` 声明菜单和角色配置，不再生成 `role.w7.cc/<角色>` 标签。已有 Helm 包中的旧标签可保留。

打包时根制品的注册站点设置决定主子 Chart 的证书注入开关。新生成的模板合并 Helm 覆盖值和 Sidecar 注解时会过滤应用开关、制品扩展、分组与调度控制键。动态下载旧包时，ZPK 从生成型主子 Chart 的 `values.yaml` 中清理两个应用开关，保留原模板对安装时覆盖值和 Sidecar 输出的过滤规则。工作负载的 `w7panel.com/deny-delete`、Ingress 的 `addon.w7panel.com/deny-delete` 和 Pod 的 `app.w7panel.com/deny-delete` 分别是各自的删除保护注解。以下示例中，卸载保护和维护团队保存在 AppGroup 中，开启注册站点后，ZPK 在 Pod 模板中设置 `app.w7panel.com/inject-root-ca: "true"`。

```yaml
application:
  registerSite: true
  annotation:
    w7panel.com/deny-delete: "true"
    addon.w7panel.com/team: "ops"
```

### 3.3 `platform`

| 字段 | 说明 |
| --- | --- |
| `baseInfo` | 兼容旧编辑器的应用名称/标识/描述 |
| `container-v2` | 主容器和 init container；镜像、命令、参数、端口、环境变量、probe、生命周期、挂载、安全上下文等 |
| `volumes` | Kubernetes Pod volumes；支持 PVC、emptyDir、hostPath 等标准结构 |
| `volumeClaimTemplates` | 仅 StatefulSet 会渲染 |
| `workload` | `Deployment`、`StatefulSet`、`DaemonSet` 及 updateStrategy |
| `ingress` | Ingress 路由、后端、Header/Query/Method 匹配和重写 |
| `startParams` | 安装参数定义，同时会映射成容器和 Job 环境变量 |
| `depends` | 内嵌/外部依赖、版本、来源、是否必须、是否多实例、绑定 releaseName、依赖启动参数 |
| `shells` | install/upgrade/uninstall/custom 等生命周期 Shell |
| `runtimeClassName` / `hostUsers` | Sysbox、GPU 等运行时设置 |
| `helm` | Helm/K8sYaml 应用的 Chart 来源、版本、values 覆盖和附加 YAML |
| `plugin` | 应用插件选择的传统应用、版本、语言和镜像模板 |
| `gatewayPlugin` | 网关插件分类、supports、defaultEnabled、defaultConfig、configSchema 和 runtime |
| `tradition` | imageLanguage、imageVersions、nginxGateway、nginxVhostTemplate、rootfs 和原有 plugins |
| `systemImage` | category、imageVersions 和 rootfs |
| `cloudDesktop` | imageVersions 和 rootfs |

传统应用、系统镜像和轻云桌面共用主容器的 `platform.container-v2[].image`，取第一个非初始化容器。镜像版本 `imageVersions` 使用字符串数组。编辑器同步生成 `IMAGE_VERSION` 启动参数。各类型的 `rootfs` 为对象数组，字段包括 `name`、`volumeName`、`path` 和 `persistentSpecialMounts`。生成的 Chart 将数组保存在 `values.yaml` 的 `workload.rootfs`，通用 `annotations` 不包含该字段。Workload 模板按运行时镜像版本和 Release 名解析占位符，再将数组序列化为 Pod 的 `sysbox/rootfs-rw-layer` 注解，Job 不继承该配置。

后端只在 `app/respo/logic/formula/type_config.go` 的 `loadManifest` 转换旧注解。主应用、子应用、远程导入和 OCI 归档副本共用此入口。归档时只有根 manifest 合并制品级 BaseInfo，子应用沿用各自的配置和原始菜单序号。已有类型配置按版本生效，旧注解不覆盖新字段。仅含 `plugins` 的旧 `tradition` 保留插件顺序并转换旧配置。旧版优先读取制品级 BaseInfo 缓存的类型字段，缺失时使用版本文件中的值，主容器已有镜像优先。旧 Sysbox 配置无法解析时返回错误。编辑器、Helm 打包与市场发布直接读取新格式，表单提交后新格式随版本保存。应先更新 ZPK 后端再使用新编辑器，旧后端重新序列化时可能丢弃新增字段。市场仍接收原来的 `support_version`、`env_language` 和 `image`。

网关插件沿用 `platform.gatewayPlugin.runtime.config.url`。WasmPlugin 的支持范围注解来自 `supports.global` 和 `supports.rule`，启用状态来自 `defaultEnabled`。应用插件没有独立的常驻主容器，脚本 Job 使用 `platform.plugin.traditionImageTemplate` 和 `traditionVersion` 解析宿主镜像。两类插件均不从资源输出注解反推配置。

旧 `platform.container` 会由 `GetManifestV2` 转成 `container-v2`、`volumes`、`startParams` 和默认 Deployment；应用插件与 Helm 应用不会执行这个容器转换。

## 4. 公共 Helm 打包器

### 4.1 分流优先级

`HelmPack.PackToHelm` 的实际顺序是：

1. `gateway-plugin` 专用分支。
2. 只要 `platform.helm.chartName`、`repository` 或 `depend_yamls` 任一个非空，就走用户 Helm 包分支。
3. `app-plugin` 走应用插件分支。
4. `tradition` 走传统应用分支。
5. `system-image` 和 `cloud-desktop` 走系统镜像分支，复用通用 Workload 生成器。
6. 其余类型，包括 `docker`，走通用 Workload 分支。

读取旧 manifest 时，`environment` 会迁移为 `tradition`。

`metrics-plugin` 与 `helm` 共用配置界面，均显示“启用 Helm 配置”开关和 YAML 配置区。关闭开关只保存 `platform.helm.depend_yamls`，忽略未清空的 Chart/仓库/安装配置输入；开启时保存 Chart 与安装配置，并保留附加 YAML。已有 Chart 的配置重新加载时默认开启开关，仅 YAML 时关闭。监控插件启用 Helm 时校验 Chart 来源；仅 YAML 时直接复用 YAML 打包分支，不生成原生容器或 Higress WasmPlugin。类型切换和已有 manifest 字段不变。

监控插件在主应用编辑器保存时默认归入“监控插件”分类，不依赖市场分类列表是否包含该名称；子应用编辑不修改制品级分类。监控插件描述制品用途，指标采集目标、存储及展示由 Chart 本身配置；本次不新增面板指标接入协议。安装仍使用既有 Helm 包接口；外部客户端如需按新类型分类，需识别 `application.type: metrics-plugin`，本仓库不会自动更新外部客户端。

因此类型和数据应保持一致。例如非 Helm 类型意外残留 `platform.helm` 时，也会优先按用户 Helm 包处理。当前 UI 在切换类型时会清理这类残留字段。

### 4.2 生成型 Chart 的目录

通用分支通常生成：

```text
<identify>/
├── Chart.yaml
├── values.yaml
├── charts/
│   └── <child-identifie>/
├── files/
└── templates/
    ├── _helpers.tpl
    ├── _w7panel-sidecars.tpl
    ├── workload.yaml
    ├── service.yaml
    ├── node_service.yaml
    ├── shell-job.yaml
    ├── container-build-image.yaml
    ├── <hash>-ingress.yaml
    ├── microapp.yaml                 # 有前端包或菜单时
    ├── site-register-site.yaml       # 根应用 registerSite=true 时
    ├── serviceaccount.yaml           # clusterPrivileges=true 时
    ├── role.yaml
    ├── rolebinding.yaml
    ├── secret.yaml
    └── w7panel-sidecar-resources.yaml
```

不是每个文件都会产生 Kubernetes 对象；很多模板会根据 values 中是否有端口、容器、Job 等条件输出为空。

通用 Workload 生成器的普通 Service 和对外 LoadBalancer Service 均使用命名 `targetPort`，与容器端口统一由 `GetPortName` 生成（如 `port-9000`）；Service 的访问端口仍按原规则设置。工具保持端口名称不变、仅修改容器端口号时，无需修改已使用该名称的 Service targetPort。此规则适用于重新生成的 Chart，已安装的旧数字 targetPort 不会自动迁移；运行配置保留机制仍按现有 Service 的实际映射处理。

### 4.3 公共 values

生成的 `values.yaml` 至少包含：

- `PVC_NAME`、`DOMAIN_URL`。
- `app.title`、`app.identify`、`annotations`。
- `global.name`、`global.namespace`、`global.clusterDomain`、`global.cluster.storageClassName/storageSize/accessModes`。
- `workload`、`replicas`、`containers`、`volumes`、`volumeClaimTemplates`。
- `service`、`node_service`、`ingress`。
- `startParams`、`runtimeClass`、`hostUsers`。
- `jobs`、`affinity`、`job.affinity`、`job.preferredAffinity`。
- `w7panelSidecars`。

当前实现有几个需要知道的固定行为：

- `replicas` 固定默认为 1。
- 工作负载容器的 `resources` 在打包时主动清空，由安装/调度侧统一设置；Shell Job 的容器资源会保留。
- 容器镜像未填写时，默认构建目标是 `registry.local.w7.cc/default/<identify>:<version>`。
- 容器端口生成 ClusterIP Service；声明了 `hostPort` 的端口另生成 LoadBalancer Service，但 Pod 自身的 `hostPort` 会在生成 values 时清零。
- 生成型 Chart 的普通容器、初始化容器和生命周期 Job 中，直接配置的 `env[].value` 支持 Helm 模板，例如 `value: "{{ .Values.global.panel.panelUrl }}"`（`Values` 首字母大写）；在安装/升级渲染时求值。普通字符串及 `valueFrom` 保持原行为，变量名称不参与模板求值。启动参数的取值方式不变，不递归解析参数值内的模板。此能力需重新打包制品后生效，外部 Chart 仍由其自身模板决定。
- 启动参数最终作为同名环境变量注入所有容器和 Job。包含点号的参数不会另建顶层 values key，而是引用已有嵌套 values；但当前模板仍会把这个带点名称输出成容器 env `name`，需注意 Kubernetes env 名合法性问题。
- `writeYAMLFile` 会移除序列化结果中的所有 `%`，因此 `%DOMAIN_URL%` 等占位符进入 Chart 默认值后会变成不带 `%` 的字符串；安装端需要用最终值覆盖它们。

### 4.4 Workload、服务和 Ingress

- Workload 类型严格按 `Deployment`、`StatefulSet`、`DaemonSet` 判断。
- 过渡期在生成的 Workload Pod 上同时提供同值的 `w7.cc/group-name`、`w7.cc/identifie`，新亲和条件只用新键。Job Pod 仅补已有的分组键。所有生成型 Workload Pod 都带 `w7panel.com/identifie` 和 `w7panel.com/group-name`，后者与所属应用的完整 AppGroup 名相同。
- Service 聚合所有 `container-v2` 端口。
- `_w7panel-appgroup.tpl` 提供统一的 `w7panel.appGroupName`。普通 Service、后缀为 `-lb` 的 Service、Ingress、脚本和构建 Job 及其 Pod 均与工作负载使用相同的 `w7panel.com/group-name` 和 `w7.cc/group-name`。原有的 `group` 标签同步该值。分组标签只写入元数据，Service 选择器与 Helm 发布身份保持原值。
- 只要启动参数中存在域名占位符就会启用域名逻辑；没有显式 ingress 时，默认路由到第一个容器的第一个端口。
- Ingress class 固定为 `higress`，支持 Higress Header、Query、Method 匹配和 host/path rewrite 注解。
- 域名组支持 `sslPassthrough: true`（默认关闭）。编辑器勾选“SSL透传”后取消并禁用自动 SSL，取消透传不会自动恢复勾选。打包时开启透传输出 `addon.w7panel.com/tls-route: passthrough`，关闭透传（含未设置该字段）显式输出 `addon.w7panel.com/tls-route: termination`，由面板 Webhook 据此切换模式。开启透传时清除证书签发、DNS 授权及 SSL 跳转注解，并禁止生成 `spec.tls`，即使安装 values 开启自动 SSL 也不生成证书引用。面板按实际 Ingress 后端同步 TLSRoute，需集群具有 Gateway API TLSRoute 和 `higress-system/gateway` 的 TLS Passthrough Listener；后端服务自行提供 TLS。透传按域名匹配，HTTP 路径匹配、重写等策略不作用于透传流量。同域名应指向同一个后端；旧面板不支持此注解时不能实现透传，需先更新面板。旧 manifest 未设置该字段时按非透传模式输出 `termination`，其余行为保持不变，无需新增面板协议字段。
- Ingress 后端指向子应用时，通过子 Chart 对应 values 的 `fullnameOverride` 获取服务名。
- 安装后切换 Ingress 转发仅在 `preserveRuntimeConfig=true` 时允许沿用运行配置，未开启时不 lookup Ingress，后端按新版 Chart 正常升级。开启后还需通用注解 `addon.w7panel.com/ingress-backends` 明确标记需要保留的 Service 转发，不依赖应用类型或 `gatewayEnabled`。JSON 按发布配置解析出的来源 Service 名称匹配，例如 `{"app-service":{"name":"proxy-service","port":{"number":80}}}`；也支持 `port: {"name":"http"}`。同一个 Ingress 中所有指向该来源 Service 的路由使用指定目标；未匹配的后端继续使用新版 Chart。
- `common.runtimeIngressBackends` 只负责开关、读取注解及必要的 JSON/结构检查：映射为对象，目标包含非空名称，端口对象仅含 `number` 或 `name` 之一。Service 名称格式、端口类型和合法范围由 tradition-tool 等写入方在保存时校验，模板不重复实现；旧版 Ingress API 的兼容选择保留。
- 模板 lookup 同名 Ingress 并保留上述注解，仅应用 Service 名称/端口覆盖；域名、路径、TLS、其他注解和未匹配后端仍由新版 Chart 生成。未开启保留或未设置运行标记时，按发布配置正常渲染；仅在 values 中配置同名注解不会自动启用保留，空对象表示无保留规则。修改工具须将转发目标与注解在同一次带资源版本校验的 Patch 中写入，单独修改 spec 不会自动记录保留意图。该记录随 Ingress 卸载删除，无额外资源；离线 `helm template` 无法读取运行中的注解，使用升级时的集群 lookup 生效。

### 4.5 Shell 生命周期

`platform.shells` 只生成 `batch/v1 Job`。CronJob 的 `spec.concurrencyPolicy` 对这些任务无效，手动触发的不同 Job 之间也没有自动互斥保证。

主、子应用的脚本使用相同的根发布身份。例如安装到 `team` 空间、发布名为 `shop` 时，工作负载、脚本 Job 和对应的 Pod 模板都标记为 `team.shop`。手动脚本使用同名分组注解参加调度。安装、升级和卸载 Hook 保留分组标签并跳过业务配额。建站插件的脚本归属插件自身，使用共享存储时的亲和性目标仍为所选建站应用，挂载目录沿用原始发布名。分组规则由新生成的模板提供，旧包需重新打包。

生成的脚本 Job 使用 `metadata.annotations["w7panel.com/title"]` 保存脚本标题（`platform.shells[].title`），未填写标题时使用生成的任务名称；标题支持中文，通过 YAML 字符串转义保存。该规则同时适用于系统生成的包任务和手动触发脚本。

`platform.shells[].type` 到 Helm hook 的映射：

| manifest type | Helm hook | weight |
| --- | --- | --- |
| `pre-install` | `pre-install` | -7 |
| `pre-install,pre-upgrade`（系统包任务） | `pre-install,pre-upgrade` | -6 |
| `post-install` | `post-install` | -3 |
| `pre-upgrade` | `pre-upgrade` | -7 |
| `post-upgrade` | `post-upgrade` | -3 |
| `pre-delete` | `pre-delete` | -7 |
| `post-delete` | `post-delete` | -1 |
| `internal-final-post-delete`（应用插件文件恢复） | `post-delete` | 0 |
| `custom` | 非 Helm hook，Job 初始 `suspend: true` | 0 |

Job 默认 `backoffLimit: 2`、完成 60 秒后清理。安装前/删除后的 Job 使用 preferred affinity，其他阶段使用 required affinity，避免首次安装时目标 Workload 尚不存在导致无法调度。
编辑器使用 Helm 标准事件名。安装前和升级前的自定义脚本会先于系统生成的 `pre-install,pre-upgrade` 包任务执行，安装后和升级后脚本在对应的 post hook 阶段执行；卸载前使用 `pre-delete`，卸载后使用 `post-delete`。
编辑器读取历史数据时会将 `requireinstall/install/upgrade/uninstall` 分别转换为 `pre-install/post-install/post-upgrade/post-delete`，保存后只保留标准事件名；打包器不再处理旧名称。
传统应用系统生成的代码和配置卸载任务使用内部事件 `internal-post-delete`；打包时映射为 `post-delete`、权重 `-2`，因此会在用户的 `pre-delete` 之后、用户的 `post-delete`（权重 `-1`）之前执行。应用插件文件恢复任务使用 `internal-final-post-delete`，映射为 `post-delete`、权重 `0`，在用户的卸载后脚本之后执行。

### 4.6 子 Chart 与共享存储亲和性

- `GetFormula` 会加载同一公式下所有 `*/manifest.yaml` 到 `AllManifest`。
- `NewHelmPack` 按应用标识建立子 manifest map；`generateSubCharts` 递归为每个子应用生成 `charts/<identify>/`。
- 根 `Chart.yaml` 扫描 `charts/` 下每个目录的 `Chart.yaml`，登记成 `file://./charts/<dir>` dependency，并合并用户原有 dependencies。
- 普通生成型应用和用户 Helm 包均按声明的 PVC 共享关系决定是否追加 required 同节点约束，不再因主子关系或双方各有 PVC 自动添加。仅通过 Service 通信、使用独立 PVC 时不添加。
- 普通应用只检查容器实际挂载的 PVC volume：应用之间相同的固定 `claimName`，或经启动参数引用另一个应用的 `PVC_NAME`，才视为共享。空 claim 默认使用各应用自己的 PVC_NAME；相同的可编辑默认值、两个空值、未挂载的 volume、StatefulSet 独立 claim template 均不视为共享。
- 参数通过 `module_name` 引用包内应用且 `values_text: "%PVC_NAME%"` 时，亲和性指向实际来源，不再固定指向主应用；支持主子、兄弟子应用及多目标引用。支持实际应用标识和 `app[0]` / `app[1]`，直接复用已排序的 `AllManifest` 解析，不重建索引或重复排序，不回写 manifest。普通应用需挂载该参数对应的 volume；Helm 包可通过 PVC_NAME 或重命名的启动参数（如 `persistence.existingClaim`）声明引用。
- 多目标分别生成 required term，要求与每个来源位于同节点，不使用一个含多个 identifie 值的 OR 选择器。自引用忽略，包外引用不推断；显式循环依赖在写入 Chart 或发起下载前报错。固定同名 PVC 按已有列表顺序选择跟随方向；若已有反向依赖路径，则不再补相反约束，避免相互等待。无需新增共享分组或锚点协议。
- 整包检测仅在根 `NewHelmPack` 初始化时执行一次，保存目标列表及检测错误；子应用直接复用各自目标，`PackToHelm` 不重复检测，检测失败时在任何打包副作用前返回。
- 用户 Helm 包的自动规则仅追加到顶层 `affinity.podAffinity.requiredDuringSchedulingIgnoredDuringExecution`，不覆盖作者原有 required / preferred、nodeAffinity 或 podAntiAffinity。冲突规则仍可能阻止调度，ZPK 不删除作者的约束。
- 只希望同节点时，通过现有 `platform.helm.kv` 显式设置 preferred；确认共享 PVC 后自动规则使用 required，不能通过添加 preferred 消除该存储约束。打包不查询真实 PVC accessModes，对声明的共享关系按需要同节点保守处理；RWX 仍会受该约束，RWOP 不允许多个 Pod 同时挂载，不能靠亲和性解决。
- required 规则的目标 Pod 必须实际存在，并在 `spec.template.metadata.labels` 上输出匹配的分组与应用标识（如 `w7panel.com/group-name` 和 `w7panel.com/identifie`）；仅给 Deployment 或 MicroApp 加标签无效。不要将 release 名称直接当作制品标识，也不要只匹配整个 release 导致选中错误的子应用。
- Helm 包必须通过 `tpl` 消费顶层 affinity 才能使自动规则生效；使用组件专属 affinity 路径的 Chart 需作者接入或自行配置。ZPK 不扫描重写任意 Helm 模板来识别真实挂载，不自动补齐 Pod 标签；仅有启动参数声明也不能证明 Chart 最终消费了 PVC。Helm YAML 输入同样支持现有 values 覆盖入口。
- 传统应用插件和生命周期 Job 的专用亲和性保持不变；本次调整针对主子应用 Workload 的自动存储亲和性。
- 变更需重新生成制品 Helm 包并升级安装；已有 tgz 和已安装资源不会自动改变。
- StatefulSet 的 `volumeClaimTemplates` 不会挂进 Shell Job；Job 只保留能在 `.Values.volumes` 找到的 mount。

例如，子 Chart 支持顶层 `affinity` 且用 `tpl` 渲染时，可在子 manifest 中显式设置同节点偏好（`parent-artifact` 替换为主制品标识）：

```yaml
platform:
  helm:
    kv:
      - name: affinity.podAffinity
        value: |
          requiredDuringSchedulingIgnoredDuringExecution: null
          preferredDuringSchedulingIgnoredDuringExecution:
            - weight: 100
              podAffinityTerm:
                topologyKey: kubernetes.io/hostname
                labelSelector:
                  matchLabels:
                    w7panel.com/group-name: "{{ .Release.Name }}"
                    w7panel.com/identifie: parent-artifact
```

对自动检测范围外、必须共享同一个 RWO PVC 的场景，可将 preferred 设为 `null`，再用 required 配置 term 列表（直接填写 `topologyKey` 与 `labelSelector`，不含 `weight` / `podAffinityTerm` 包装）。这里沿用现有 values 深度合并规则；切换作者配置时显式清空另一策略。已检测到的主子共享会在 values 覆盖后追加 required。`nodeAffinity`、`podAntiAffinity` 等其他规则仍保留并参与调度。

### 4.7 MicroApp、前端包和 Site

生成的 `MicroApp`、`Site` 及 Site 的 `AppGroup` 目标引用统一使用 `w7panel.w7.com/v1alpha1`；服务 Chart 的 AppGroup 读取权限也使用 `w7panel.w7.com` API 组。目标集群须提供该 API 组，已使用 `w7panel.com` API 组的制品包需重新打包后才会恢复原 API 组。

`Formula.Info` 中预留的 `WithPanelAPIGroupMigration()` 调用当前已注释。新版面板发布后，取消该行注释并保持它位于所有动态菜单之后。启用后，ZPK 仅在下载副本中将主子应用、市场和资源售卖的 MicroApp、根 Site 及其 `spec.target.apiVersion` 切换到 `w7panel.com/v1alpha1`。该选项使用独立的动态包缓存键，保留基础包、用户自带模板和服务 Chart 的权限配置。

存在以下任一条件时生成 `MicroApp`：

- `web.url` 非空；
- 任一 binding 包含菜单。

`MicroApp` 中保存：

- 应用名称、标识、版本、manifest 类型和根应用的完整 AppGroup 分组标签。
- `/ui/microapp/<identify>/<version>/index.html` 前端地址；
- 菜单、角色、加载方式；
- internal/external/iframe 后端地址、端口；
- proxy headers/query 和 frontend props。

`${VALUE_NAME}` 会在打包时转为 `{{ .Values.VALUE_NAME }}`；`${system.xxx}` 保持原样。子应用的 MicroApp 名称使用子 Chart fullname，根应用使用 release name。角色的 `frontend_props.url` 使用同一个 MicroApp 资源名生成 `/panel-api/v1/microapp/<metadata.name>/proxy`；`frontend_props.group` 使用根发布对应的完整 AppGroup 名。子应用不会借用父应用的后端代理。修改后须重新生成制品包并升级安装，已有包不会自动改变。

例如将 `contract` 发布到 `team` 空间，微应用的分组标签、角色参数 `frontend_props.group` 和 Site 的 `spec.target.name` 都是 `team.contract`。Site 的目标空间是 `team`。网关插件的 WasmPlugin 部署在 `higress-system`，使用安装空间计算组名，与配置微应用保持一致。独立生成的动态 MicroApp 子 Chart 自带分组模板。用户自带的资源沿用原始模板，ZPK 附加的微应用和站点使用上述规则。

动态 MicroApp 子 Chart 可以声明展示协议：`metadata.labels["addon.w7panel.com/presentation-key"]` 表示能力类型，`metadata.annotations["addon.w7panel.com/presentation-mode"]` 表示同一能力按 `singleton` 只展示一个或按 `multiple` 展示多个。ZPK Market 动态 MicroApp 使用 `presentation-key=zpk-market`、`presentation-mode=singleton`；应用插件也生成该 MicroApp，由面板沿用 AppGroup 依赖关系聚合，并按现有 MicroApp 显示顺序只展示第一个市场入口。

安装 info 动态附加的“资源售卖”MicroApp 使用 `presentation-key=zpk-resource-seller`、`presentation-mode=multiple`，仅 founder 可见，菜单为 `app:w7panel-seller?namespace=default#/artifact-config?artifactURL=...&title=...`。面板通过 `#` 前的 namespace 查询 default 下的 Seller，页面参数分别 URL 编码后放在 `#` 后；来源应用可以安装在其他 namespace。菜单内容参与动态包缓存键，更新 ZPK 后下一次安装 info 会生成对应动态包；已有实例仍需升级安装才能更新菜单，基础包无需重新发布。详情见 [README](../../README.md#应用资源售卖菜单)。

`registerSite=true` 时根 Chart 还会生成 `Site` CR，绑定当前 `AppGroup`，并自动下载 `w7panel-cloudnoauth` Chart 作为 sidecar/local dependency。用户提供的 Helm Chart 若要真正装载 sidecar 容器，自己的 workload 模板必须调用 `_w7panel-sidecars.tpl` 规定的 include 插槽；ZPK 不会重写用户 workload。

## 5. 原生应用（`docker`）

### 5.1 必要和可选信息

典型必要信息：

- `application.identifie/type/version`。
- 至少一个 `platform.container-v2`，或者可转换的旧 `platform.container`。
- 每个容器的 `name`；运行镜像可直接给 `image`，也可通过源码包构建。
- `platform.workload.type`，缺省兼容为 Deployment。

可选信息包括：端口、命令、args、env、probe、lifecycle、securityContext、init container、volumes、StatefulSet claim templates、Ingress、Shell、启动参数、依赖、前端包和 bindings。

### 5.2 镜像来源和打包方式

有两种模式：

1. **直接镜像**：`container-v2[].image` 非空，Chart 直接引用该 repository/tag。
2. **源码构建**：根应用 `source.url` 指向 zip，`GetManifestV2` 把它标记到第一个容器的内部 `CodeAttachUrl`；如果该容器没有 image，则生成 Kaniko 构建 Job，下载 zip，按 `build.context/Dockerfile` 构建并推送到 `registry.local.w7.cc/default/<identify>:<version>`。

构建 Job 当前使用固定 Kaniko 镜像和固定的本地 Registry 凭据结构，并挂载宿主 `/` 到 `/host`。这是集群权限和安全审查时需要重点关注的模板。

### 5.3 依赖

- 内嵌子应用：保存子 manifest 后递归成为本地 subchart。
- 外部依赖：`type: out`，由安装端先解析/安装或绑定，不会自动成为 subchart。
- MySQL、Redis、MongoDB 等常用依赖通过 `startParams.module_name` 和 `%HOST%`、`%PORT%`、`%PASSWORD%` 等协议值注入。
- 每个外部依赖在 info/打包阶段追加隐藏的 `<DEPENDENCY>_RELEASE_NAME` 参数，用于绑定具体实例。

### 5.4 存储

- `platform.volumes[].persistentVolumeClaim.claimName` 非空：直接使用指定 PVC。
- claimName 为空：渲染时使用 `.Values.PVC_NAME`，未启用独立存储模式时，Chart 本身不创建 PVC。
- `emptyDir` 和 `hostPath` 按 Kubernetes volume 原样生成。
- StatefulSet 的 `volumeClaimTemplates` 会创建逐 Pod PVC，accessModes、storageClassName、storage size 被替换为全局安装 values。
- `subPath` 为 `%RANDOM_DIR%` 或 `RANDOM_DIR` 时，转换成基于 release/chart/container/volume/mountPath 的稳定 12 位哈希；升级时通过 Helm `lookup` 优先保留现有 Workload 的 subPath。

## 6. 应用插件（`app-plugin`）

### 6.1 本质

应用插件不是一个独立运行容器。最终 Chart 不生成自己的 Deployment、Service 或 Ingress，主要生成 Helm hook Job，把代码和生命周期 Shell 放到选定传统应用所使用的 PVC 路径中执行。

### 6.2 必需信息

打包器会强校验：

- `platform.plugin.traditionName`：传统应用制品标识；
- `platform.plugin.traditionVersion`：选定传统应用版本；
- `source.url`：应用插件代码 zip。

另外常用字段：

- `traditionImageTemplate`：传统应用镜像模板，例如 `php:{version}-fpm`，用于执行用户自定义 Shell；
- `platform.shells`：应用自定义安装、升级、卸载和 custom Shell；
- bindings：如果 manifest 直接带前端或菜单，仍可生成 MicroApp。

应用插件不再区分旧的“整站”和“插件”设置，也不再保存 `installType` 或 `formula_is_plugin`；应用类型 `app-plugin` 本身就是唯一判断依据。

### 6.3 传统应用依赖协议

编辑器会为选定传统应用建立：

```yaml
platform:
  depends:
    - identifie: <tradition-app>
      type: out
      required: true
      multipleInstances: true
      startParams:
        IMAGE_VERSION: <selected-version>
  startParams:
    - name: DOMAIN_URL
      values_text: "%DOMAIN_URL%"
      module_name: <tradition-app>
      hidden: true
    - name: PVC_NAME
      values_text: "%PVC_NAME%"
      module_name: <tradition-app>
      hidden: true
    - name: TRADITION_PLUGIN_POLICY
      values_text: "%TRADITION_PLUGIN_POLICY%"
      module_name: <tradition-app>
      hidden: true
```

info 接口会再解析/生成 `<TRADITION_APP>_RELEASE_NAME`。已有订单绑定优先使用真实 app identify；未绑定的多实例传统应用生成 `<identify>-<12位随机串>`。应用插件 Job 的 affinity 使用这个具体 release name，同时再匹配传统应用标识。

`TRADITION_PLUGIN_POLICY` 保存的是策略 JSON 的 UTF-8 Base64 编码，用于避免 JSON 中的 `{}` 和 `,` 被 Helm `--set` 语法解析。传统应用和插件的内置 Job 会在调用安装工具前将其解码为 `policy.json`。

### 6.4 安装和卸载

传统应用与应用插件的内置代码下载任务共用重试逻辑：使用可重复下载的签名附件链接，最多尝试 4 次，失败后依次等待 5、10、15 秒，优先使用 curl（连接超时 30 秒，连续 600 秒低于 1 字节/秒判为传输停滞，不设整个下载的总时限）；旧工具镜像没有 curl 时回退到 BusyBox `wget -T 600`（600 秒网络读取超时）。新版 tradition-plugin 镜像通过 Dockerfile 安装 curl，已发布的旧镜像不会自动包含它。每次从头下载到临时文件，并先在临时目录完整解压；下载或 ZIP 解压失败会清理本次临时内容并重试，全部失败则停止安装，不继续写入站点。失败日志保留 curl / wget / unzip 的具体错误、退出码和本次耗时，签名下载链接替换为隐藏标记。此行为在重新生成 Chart 后生效，已有 Chart 和 Job 不会自动更新；未改变一次性下载链接的语义，也不提供断点续传。

打包器自动追加：

- `pre-install,pre-upgrade`：使用 `zpk.w7.cc/public/tradition-plugin:v1.0.0` 下载并解压代码包。传统应用已设置该插件优先级时，通过安装工具写入站点；未设置时直接解压到 `/www/wwwroot`。
- `post-delete`：使用同一工具镜像卸载受管插件并恢复被覆盖的文件，权重为 `0`，在用户自定义“卸载后执行”脚本之后运行。

未设置文件优先级的插件仍需通过 `pre-delete` 或 `post-delete` 自定义脚本自行清理插件文件。可按下面方式获取与安装任务一致的站点目录并删除插件自己的子目录：

```sh
set -eu

# Job 的 workingDir 已经是 www/<release-name>/wwwroot subPath 的根目录
site_dir="$(pwd)"

# 改成插件自己拥有的相对目录
plugin_install_path="$site_dir/addons/your-plugin"

rm -rf -- "$plugin_install_path"
```

不能直接删除 `$site_dir`，否则会清空整个站点。如果插件文件散落在站点根目录，卸载脚本应逐项删除插件拥有的文件。

站点与插件状态的存储子目录由目标传统应用的 Release 名决定，要求为合法的 Kubernetes 名称；域名不参与目录拼接。

### 6.5 存储

- volume 名固定为 `site-storage`。
- PVC 名取传统应用依赖导出的 `.Values.PVC_NAME`。
- Job mountPath 和 workingDir 均为 `/www/wwwroot`。
- PVC subPath 为 `www/<release-name>/wwwroot`，与传统应用使用同一份站点代码目录。`plugin.traditionReleaseName` helper 只返回所选传统应用的 Release 名称，挂载配置负责拼接目录。
- 插件 OCI 状态挂载到 `/www/server/tradition-plugin`，对应 PVC 的 `www/<release-name>/server/tradition-plugin`。
- 应用插件不创建、不拥有也不删除该 PVC。
- 因为默认按 RWO 处理，Job 用传统应用 release 的 pod affinity 调度到传统应用所在节点。

## 7. 传统应用（`tradition`）

### 7.1 必要信息

- 应用语言：`platform.tradition.imageLanguage`。
- 镜像模板：仅保存在主容器的 `image`；必须包含 `{version}`。
- 支持版本：`platform.tradition.imageVersions`，同时生成必填 `IMAGE_VERSION` select 参数。
- 域名：必填 `DOMAIN_URL` 参数。
- 至少一个非 init container；UI 缺失时会补默认容器和 Deployment。
- 固定共享 volume `site-storage`，主容器只将 `www/<release-name>/wwwroot` 子目录挂载到 `/www/wwwroot`。

打包时所有传统应用容器 image 中的 `{version}` 都替换为 `{{ .Values.IMAGE_VERSION }}`。

传统应用开启 `preserveRuntimeConfig`：渲染时读取同名工作负载现有 `IMAGE_VERSION`，未找到时使用本次 values；系统镜像也统一使用 `preserveRuntimeConfig`，开关设置在 `helm_systemimageapp.go` 中。

额外运行配置使用工作负载 metadata annotation `addon.w7panel.com/tradition-runtime-config` 显式选择保留字段，例如 `{"containers":{"php":["command","args","ports","readinessProbe"]},"servicePorts":true}`。工具应在修改资源时同步写入标记。容器按名称匹配，仅支持 command、args、ports、livenessProbe、readinessProbe、startupProbe；被标记但已清空的字段保持清空。Service 端口按实际同名 Service 保留，不复制 nodePort 等集群分配字段。标记会随工作负载重新渲染保存，删除标记项即可恢复跟随制品。未标记字段、新容器、首次安装及离线渲染使用制品默认值。此机制不保留 init/Sidecar 容器、nginx 文件，也不自动推导端口关联；工具仍须协调 Service、探针和 nginx。升级需要读取工作负载及 Service 的权限；删除重建和 Helm 回滚不保证保留运行覆盖。现有工具未写标记时仅镜像版本保留生效。


#### tradition-tool 动态创建 Service 的契约

制品未定义端口时 Chart 不生成 Service。工具后续新增端口时，应创建与 `common.fullname` 相同名称、同 namespace 的 Service，并完成以下操作：

- 使用当前工作负载的实际 Release 归属设置 `app.kubernetes.io/managed-by: Helm` label、`meta.helm.sh/release-name` 和 `meta.helm.sh/release-namespace` annotations；不能把子 Chart 名当作 Release 名。
- 写入指向当前主 Deployment / StatefulSet / DaemonSet 的 `ownerReferences`，使用真实 apiVersion、kind、name、UID，省略 controller / blockOwnerDeletion。这样在 Service 尚未进入 Release manifest 前卸载应用，也能由 Kubernetes 回收；删除重建工作负载同样会触发回收。
- Service selector 使用实际工作负载的 Pod labels；同步修改容器端口以及必要的探针、nginx，再在工作负载 metadata annotation `addon.w7panel.com/tradition-runtime-config` 中设置 `servicePorts: true`。这些跨资源操作不是事务，工具需处理失败和重试，全部完成后才报告成功。

后续升级即使 Chart 默认端口为空，也会读取已标记 Service 的端口和类型、渲染 Service 并纳入 Release；ownerReferences 由工具创建 Service 时设置，ZPK 模板不读取或输出该字段。ZPK 模板只读取同名 Service，不额外校验其 Helm 归属，也不修改现有资源补归属；首次纳入 Release 时仍受 Helm 自身的接管校验约束，工具应在创建时完成归属设置。仅新增 Helm metadata 并不会使资源立即进入旧 Release 的 manifest，因此首次升级前的清理依赖 ownerReference。现有工具尚未实现此创建流程，本仓库仅提供模板支持及契约；需在 `~/Develop/go/w7panel-sitemanager` 配套实现。

### 7.2 代码包

`source.url` 可选。存在时自动追加：

- 安装/升级前 Job：使用 `zpk.w7.cc/public/tradition-plugin:v1.0.0` 下载 zip，先更新 `/www/wwwroot`，再执行 `w7-tradition-plugin app update` 刷新原应用文件并重新应用受管插件层；OCI 状态保存在 `www/<release-name>/server/tradition-plugin`；
- 卸载后 Job：清空当前 Release 的站点代码挂载目录，但保留挂载点和 PVC。

因此传统应用既可以只是一个语言/runtime 服务，也可以自带初始站点代码。

### 7.3 rootfs 持久化与 Sysbox

传统应用统一启用 rootfs 持久化，不提供系统重启还原开关，也不按语言区分：

- 编辑器自动使用 `runtimeClassName: sysbox-runc-lite`，不设置 `hostUsers`，写入 `platform.tradition.rootfs`。Helm 通过 `workload.rootfs` 在渲染 Pod 时生成 `sysbox/rootfs-rw-layer` 注解。
- 注解中的 `name` 与主容器名一致，复用 `site-storage` PVC，路径为 `www/${RELEASE_NAME}/server/system/${IMAGE_VERSION}`，并自动增加外部 `w7panel-sysbox` 必选依赖。
- 加载传统应用时清理 `w7.cc/system-reboot-restore` 和 `app.w7panel.com/system-reboot-restore`，不再将旧键迁移为 Pod 运行配置。

打包器继续使用 manifest 中已保存的运行时与存储配置。已发布 Chart 和运行中的应用不会自动变化，需重新保存并发布；安装方仍需提供 PVC 和 Sysbox 运行环境。

### 7.4 可选 NGINX 网关

传统应用保存时，无论是否开启 NGINX 网关，编辑器都会：

1. 从 `https://zpk.fan.b2.sz.w7.com` 请求 `w7-traditiontool` 的完整 info。
2. 下载该制品根/子应用的完整 manifest、后端 zip、前端 zip和每个需要的 Helm tgz到本地 `/Storage`。
3. 保存 `w7-traditiontool/manifest.yaml` 及其子应用 manifest。
4. 在根 manifest 中保存 `type: in`、`from: https://zpk.w7.cc` 依赖。
5. 把工具子应用的 `PVC_NAME.module_name` 指向当前传统应用；工具的 `DOMAIN_URL` 与传统应用保持一致。

切换为其他应用类型并保存时，编辑器会同步删除不再引用的工具 manifest 及其独占子应用 manifest，保留其他子应用仍引用的文件，避免残留文件被 Helm 打包。已存在残留文件的非传统应用再次保存时也会清理；删除失败时停止保存后续流程，并尽力恢复原 manifest 文件，保留当前未保存的编辑内容。该流程不清理附件存储，也不改变打包器加载全部本地子 manifest 的规则。

域名编辑器始终将传统应用工具列为可选关联应用，即使工具子 Chart 未在 manifest 声明容器端口。普通保存保留用户编辑的分组名、后端、端口及自动 SSL 设置；只有主动切换网关开关时才将路由后端切换到工具或主应用。传统应用仅提供默认域名组及默认关联后端；域名参数生成、分组名、`domainParam` 绑定、自动 SSL、必填设置和保存序列化与其他支持域名配置的应用共用逻辑。首组默认关联 `DOMAIN_URL`，新增组由通用逻辑分配参数标识；各组独立控制自动 SSL。NGINX 挂载与主应用共用安装 Release 的目录，域名仅用于访问路由。

开启 NGINX 网关时，编辑器给 `w7-traditiontool` 设置隐藏启动参数 `gatewayEnabled=true`，并把传统应用 Ingress 后端改为工具子应用及其实际端口。关闭网关时显式设置 `gatewayEnabled=false`，不删除工具依赖。

编辑器关闭网关时模板框显示为空并禁用编辑，原内容仅在当前编辑会话中临时备份，未保存前重新开启可恢复。手动保存关闭状态时，manifest 中的模板仍清空，再次打开无需恢复。切换开关只更新编辑状态，仍需手动保存。

tradition-tool 支持安装后切换网关：直接修改工具自身的镜像、启动命令和端口等容器配置，并在工具 Deployment 的 `addon.w7panel.com/tradition-runtime-config` 标记需要保留的 image、imagePullPolicy、command、args、ports、env，以及 `servicePorts: true`。不再在主应用上存储 `gatewayEnabled` 运行开关，也不通过 `w7.cc/tradition-runtime-workload` 关联主 Deployment。工具 Chart 默认开启自己的 `preserveRuntimeConfig`，升级时只读取同名工具 Deployment/Service 的标记与实际配置，保留已修改字段及 Service 类型/端口；空字段保持清空，不复制 nodePort 等集群分配字段，资源限制和挂载等未标记字段仍随新版 Chart。没有标记时按本次发布默认生成，工具的 `gatewayEnabled` values 只负责默认容器选择。页面依据工具实际容器配置显示状态。Ingress 转发在主应用已开启 `preserveRuntimeConfig` 的前提下使用 4.4 节的通用保留注解：工具将应用与工具两个来源 Service 映射到本次选定的目标，并与实际后端同时更新；关闭时使用应用当前 Service 端口。根 Chart 的通用 Ingress 模板只读取该映射，不识别网关开关或传统应用类型。

配套能力统一由 tradition-tool 自身的 Chart 声明：工具 Deployment 的 `w7.cc/tradition-gateway` 提供自身 Service 名称和实际保留的 HTTP 端口，`w7.cc/tradition-gateway-containers` 提供开启和关闭两份容器配置，供 UI 复用镜像、启动脚本和挂载。主应用通过现有 AppGroup 定位，直连端口查询实际 Service，仅 Service 返回 404 时视为不存在，其他查询错误阻止操作。ZPK 的通用 Workload 模板不输出工具能力注解，也不增加 `traditionGateway` values 或工具依赖判断。它们是工具 Chart 输出的 Kubernetes 注解，不增加 manifest 输入字段。UI 需要新版工具 Chart 才启用开关，旧版运行中的 nginx 仍可编辑配置；完整升级保留需要更新工具 Chart/UI，并使用已支持通用 Ingress 后端保留机制的应用 Chart。

后期开启时由工具先切为带 shell 的 nginx 准备容器，在现有 PVC 挂载中优先使用已有站点配置；文件不存在时由工具自行生成常用初始配置（有 Service 端口时，PHP 镜像使用 PHP-FPM 配置、其他应用使用 HTTP 反向代理；无端口时提供静态站点配置），允许用户在开启前调整。准备 shell 属于临时步骤，不标记为需要保留的容器配置；校验成功后保存正式 nginx 的运行字段，启动 nginx、等待就绪后再切换 Ingress；已有配置不覆盖。关闭先恢复直连应用的 Ingress，再切回 pause 并保存工具自身的运行字段，配置目录保留。操作使用资源版本校验，跨资源部分失败明确提示并支持重试。发布时未开启网关的配置 Job 挂载逻辑保持不变，后期开启不依赖该 Job 写入配置。最新模板始终从共享存储的 `template-configs/<主域名>.conf` 读取，文件缺失时不显示最新模板入口，工具生成的初始配置不充当应用最新模板。

打包时工具已经是普通本地子 Chart，并非每次仅根据 `depends.from` 临时下载。传统应用打包器还会：

- 生成的 `w7-traditiontool` 子 Chart 通过 `workload.traditionTool` 标记工具角色。Workload 模板在工具 Pod 上写 `app.w7panel.com/tradition-tool-restart-revision={{ .Release.Revision }}`，使传统应用升级时工具同步滚动，制品注解与 Job 不携带该标记；
- 若配置了 `platform.tradition.nginxVhostTemplate`，打包时写入 `values.tradition.site.nginxVhostTemplate` 并生成安装/升级 vhost 和卸载 vhost 的 Job。安装/升级先将当前生效配置与上次保存的模板比较，再保存本次模板：当前文件不存在时生成；内容与上次模板一致时自动更新；有实际修改（包括清空文件）、没有上次模板或生效路径为符号链接时保留当前文件，不自动合并。比较统一 CRLF/LF 换行并忽略引号外的空白行，其余空格、缩进、注释和引号内多行内容保留；规范化只用于比较，不直接改写用户配置。不需要额外基准文件或修改标记，使用已有模板文件作为上次内容。卸载仍删除当前域名的配置文件；
- 每次安装/升级同时将本次渲染出的完整配置保存到共享 nginx 目录的 `template-configs/<主域名>.conf`，只保留最近一次 Hook 生成的模板，通过临时文件写完后替换；比较或生效配置更新失败时不发布新模板。该目录位于 `conf.d` 外，不参与默认 nginx 加载；传统应用卸载时同步删除对应模板文件。tradition-tool 的 nginx 页面可读取它，按同样的比较规则判断与当前生效配置有差异时，提示用户查看、复制后手动合并。旧 Chart 没有该文件时仍可编辑现有配置；该文件是最近一次 Hook 生成的候选内容，升级后续步骤失败时不代表整个应用升级已成功；
- `platform.tradition.nginxGateway=true` 时，vhost 安装/升级及卸载 Job 将 `site-storage` PVC 的 `www/<release-name>/server/nginx` 挂载到 `/www/server/nginx`，与工具 Chart 一致；未启用时不追加该配置目录挂载；
- 支持 `{SERVER_NAME}`、`{LOG_DIR}`、`{ROOT_DIR}`、`{K8S_DOMAIN}`、`{UPSTREAM_APP_NAME}` 模板变量。其中 tradition-tool 将 PVC 的 `www/<release-name>/wwwroot` 子目录挂载到 `/www/wwwroot`，`{ROOT_DIR}` 固定为 `/www/wwwroot`；FastCGI 转发给应用容器的代码路径同样为 `/www/wwwroot`。

### 7.5 存储

- 传统应用主容器的 `site-storage` claimName 默认为空，渲染时取 `.Values.PVC_NAME`。
- 主容器把 PVC 的 `www/<release-name>/wwwroot` 子目录挂载到 `/www/wwwroot`，并以该目录作为 workingDir，可在容器及相关代码 Job 中通过 `pwd` 获取；每个新安装 Release 的代码存于 PVC 的 `www/<release-name>/wwwroot/`。
- NGINX 子 Chart、传统应用代码 Job 和 vhost Job 应通过安装端传值复用同一 PVC 与 `DOMAIN_URL`。工具和 vhost Job 的配置均在 `www/<release-name>/server/nginx` 内，NGINX 只加载该目录的 `conf.d/*.conf`。
- 新挂载规则需同步更新工具子 Chart、重新生成传统应用 Chart 并升级应用；不包含旧配置迁移脚本，不读取或复制旧共享目录的文件。
- 当前传统应用 Chart 不创建 PVC，安装方必须准备 PVC 并传 `PVC_NAME`。
- 未开启系统层还原时，还会通过注解把容器系统层映射到该持久卷中的 `www/<release-name>/server/system/<版本>` 逻辑路径。

## 8. Helm/K8sYaml 应用（`helm`）

该流程在 `helm_helmapp.go` 中维护，由 `packHelmApp` 顺序执行用户 Chart/YAML 处理和 Sidecar host 配置。来源下载、解包、values 路径解析及合并、附加 YAML、确认共享 PVC 后的亲和性追加均在该文件中；`helm_pack.go` 保留入口分流和公共收尾。是否进入此流程仍由 `platform.helm` 配置判断，保持现有优先级。

### 8.1 三种输入组合

1. **Helm 仓库**：`repository + chartName + version`。
2. **Helm tgz 地址/上传包**：`chartName` 保存 HTTP(S) URL 或 `file:///Storage/...tgz`，`repository` 为空。
3. **原始 YAML**：`depend_yamls[]` 保存文件名和完整 YAML 内容；可以单独使用，也可附加到前两种 Chart 的 `templates/`。

`kv[]` 保存安装配置覆盖，例如：

```yaml
platform:
  helm:
    kv:
      - name: image.tag
        value: "1.2.3"
      - name: ingress.hosts[0].host
        value: app.example.com
```

value 会先按 YAML 标量解析，所以 `true`、数字、数组、对象可保留类型；路径支持点号、数组下标和双引号包裹的 key。

### 8.2 打包过程

有 Chart 来源时：

1. 本地 `file://`/`/Storage` 包从 Depot 复制；仓库 Chart 用 Helm SDK 下载；HTTP(S) tgz 直接下载。
2. `UnzipHelmPackage` 去掉 tgz 的第一层目录，拒绝绝对/逃逸路径和 hardlink/symlink。
3. 把 `kv` 深度合并进解包后的 `values.yaml`。
4. 把 `depend_yamls` 写入 `templates/`。
5. 保留用户原 `Chart.yaml`，再合并 ZPK 生成的本地子 Chart dependencies。
6. 注入 sidecar helper/resource 模板；按条件追加 MicroApp 和 Site。
7. 重新打成 ZPK 最终聚合 tgz。

只有 YAML、没有 Chart 来源时，ZPK 创建最小的 `apiVersion: v2` application Chart，再把 YAML 写入 templates。

### 8.3 依赖和兼容要求

- 用户 Chart 自带的 dependencies 会保留。
- ZPK 子应用和自动 sidecar 作为 `charts/<name>/` 本地 dependency 合并进去。
- ZPK 不会执行 `helm dependency update`；用户原包需要已经包含其离线依赖，或者依赖在安装环境可解析。
- 用户原始模板和值语义不由 ZPK 验证，最终由 `helm template/install` 暴露问题。
- 用户 Helm Chart 若有 ZPK MicroApp bindings，`frontend_props.app_name` 会调用 MicroApp 模板自带的 `__cur__.fullname`，不依赖宿主 Chart 的 named template。
- 用户 Helm Chart 若使用 ZPK sidecar，需要在自己的 Pod/Job 模板显式调用 `w7panel.*` helper 插槽。账号仍由原 Chart 管理，通过 `w7panelArtifact.serviceAccountName` 声明已有账号；自定义账号时需同时配置生成型子应用的 `serviceAccount.name`。打包器不会重写用户 PodSpec。
- Chart 作者可参考 [Helm Chart 接入 Sidecar 示例](HELM_SIDECAR_INTEGRATION.md)，其中包含根 CA 注解、完整 Pod/Job 模板及 Helm 主子应用的账号对齐方式。当前单账号 Binding 不会自动授权其他宿主账号。

### 8.4 存储

ZPK 不推断或改写用户 Chart 的 PVC、StorageClass、StatefulSet 或对象存储配置。运行时存储完全取决于：

- 用户 Chart 原 `values.yaml` 和 templates；
- `platform.helm.kv` 的覆盖结果；
- 追加的原始 YAML；
- 被内嵌子 Chart 自己的存储协议。

上传的原始 tgz 本身则存于 ZPK `/Storage`，发布后也作为 OCI layer 保存；最终聚合 tgz 存于 Depot 的 `/Helm` 缓存。

## 9. 系统镜像（`system-image`）

### 9.1 必要信息

- 分类：`platform.systemImage.category`，默认 `operating-system`。
- 镜像模板：第一个非初始化容器的 image，必须包含 `{version}`。
- 版本列表：`platform.systemImage.imageVersions` 和必填 `IMAGE_VERSION` 参数。
- 可选 CMD：保存为第一个非初始化容器的 `command`。

UI 会强制：

- 删除 `source`、`web`、Ingress、旧 container 和 volumeClaimTemplates；
- Workload 为 Deployment；
- `runtimeClassName: sysbox-runc`；
- `hostUsers: false`；
- volume `system-rootfs`；
- 不默认将 rootfs PVC 挂载到主容器内，避免用户直接修改 upper 层文件；
- `sysbox/rootfs-rw-layer` 注解中的 `name` 与主容器名一致，path 为 `system-rootfs/<release-name>/<应用标识>-${IMAGE_VERSION}/system`；
- 增加外部必选依赖 `w7panel-sysbox`。

### 9.2 打包

系统镜像通过 `helm_systemimageapp.go` 的 `packSystemImageApp` 进入通用 Workload 生成器。独立文件负责类型专属 values（`preserveRuntimeConfig`），并通过 `withSystemImageAppImages` 克隆容器列表、把镜像中的 `{version}` 改为 `{{ .Values.IMAGE_VERSION }}`，供 Workload 和 Shell Job 共用，不修改原 manifest。其余 Workload、Service、Shell 和权限模板与原生应用一致。分流仍位于用户 Helm 包分支之后，保留既有优先级。

`runtimeClassName` 包含 `sysbox-runc` 时，Pod 还会设置 `enableServiceLinks: false`。

### 9.3 存储

- `system-rootfs` 是 PVC volume，但 claimName 为空，最终取 `.Values.PVC_NAME`。
- Chart 不生成 `kind: PersistentVolumeClaim`；安装方必须创建/选择 PVC。
- Pod 保留 PVC volume，由 `sysbox/rootfs-rw-layer` annotation 指定持久化系统层；主容器不默认挂载 `/system-rootfs`。旧 manifest 在编辑器重新保存后会移除原默认挂载；已发布版本和运行中的应用不会自动更新。
- 系统版本、存储大小、存储类、读写模式被暴露为安装参数；由于本 Chart 不创建 PVC，实际 PVC 规格最终由安装端创建/选择逻辑决定。

## 10. 依赖模型统一说明

### 10.1 `depends` 字段

| 字段 | 作用 |
| --- | --- |
| `identifie` / `name` | 依赖制品标识和显示名 |
| `version` | 导入或安装的目标版本 |
| `from` | 来源 ZPK 服务根 URL 或 info URL；主要供编辑器导入/更新使用 |
| `type` | `out` 为独立外部 release；其他值通常作为内嵌子应用 |
| `required` | 是否必须安装 |
| `subidentifie` | 依赖制品中的指定子应用 |
| `multipleInstances` | 是否允许同一依赖多实例 |
| `releaseName` / `releaseNameFixed` | 当前安装绑定的实际 Helm release |
| `startParams` | 安装依赖时给依赖传入的参数，例如环境 `IMAGE_VERSION` |

### 10.2 “声明依赖”和“Chart 中存在依赖”的区别

当前打包器不会遍历 `platform.depends` 并为每一项自动拉包。普通子 Chart 的事实来源是 `AllManifest`，也就是公式版本目录中真实存在的根/子 manifest 文件。

- 编辑器的“导入子应用”流程负责请求远程完整 info、下载附件、保存子 manifest，再更新根 `depends`。
- 仅添加 `type: in` + `from` 而没有保存对应子 manifest，不足以保证最终 `charts/` 中存在该应用。
- 仅有子 manifest、即使根 `depends` 记录不完整，当前 `generateSubCharts` 仍会尝试把它打为子 Chart。
- `type: out` 不进入子 Chart；安装端根据 info 返回的 manifest、`install_formulas`、订单绑定和 releaseName 协议处理。

### 10.3 远程导入

远程导入请求 `full_manifest=1`，服务返回：

- 根 `manifest`；
- `child_manifests`；
- 每个应用的 `helm_urls`、`zip_urls`；
- 每个应用的 `webzip_url`。

导入端按来源 URL、应用名、附件类型和版本计算本地存储 hash，防止不同仓库的同名同版本附件冲突。对于远程 Helm 应用，下载的是该应用完整的最终 Helm 包，并把本地 manifest 的 `platform.helm.chartName` 改成 `file:///Storage/...tgz`，避免再次访问原仓库。

### 10.4 Helm Sidecar 是另一套依赖

Helm sidecar 不属于普通 `platform.depends`。它是一套基于“本地子 Chart + `Chart.yaml` 注解 + named template”的组合协议：sidecar Chart 只负责导出片段，宿主 Chart 在渲染时读取并把片段合并进自己的 Pod、Job 或额外 Kubernetes 资源。

#### 10.4.1 当前触发来源

当前代码只有一个自动触发条件：

```text
application.registerSite=true
  -> https://zpk.w7.cc/zpk/respo/info/w7panel-cloudnoauth
  -> w7panel-cloudnoauth sidecar Chart
```

也就是说，manifest 目前没有一个可供用户任意填写的 sidecar 列表；`requiredSidecarInfoURLs` 根据应用能力返回代码内固定的 sidecar 来源。来源会按 `Chart` 名称去重。普通应用在 `registerSite=false` 时，`w7panelSidecars` 默认为空，也不会远程下载 sidecar。

原生、应用插件、传统应用、Helm 和系统镜像五类 Chart 都共用 sidecar 准备步骤，统一在进入具体打包分支前准备。是否真正进入某个 Pod，还取决于该分支模板有没有调用对应 helper。

`registerSite` 是制品级设置：主应用沿用上游 manifest 的开关和根 CA 注解，`generateSubCharts` 在现有循环中同步各子 manifest，子应用打包不再重复处理，子 manifest 的旧值不再独立触发 sidecar。根应用下载一次，子应用复制同一版本并分别注入代理；Site 和共享 Service/RBAC 只由根 Chart 输出。网关插件不注入。

#### 10.4.2 下载和打包流程

自动 sidecar 的实际流程如下：

```mermaid
flowchart LR
    Capability[registerSite=true] --> Info[请求 ZPK info URL]
    Info --> HelmURL[读取 data.helm_url]
    HelmURL --> TGZ[下载远程 Helm tgz]
    TGZ --> Unpack[临时目录解包]
    Unpack --> Local[复制到 charts/w7panel-cloudnoauth]
    Local --> Dependency[写入 Chart.yaml 本地 dependency]
    Local --> Values[写入 values.yaml w7panelSidecars]
    Dependency --> Render[Helm 通过 .Subcharts 读取契约]
    Values --> Render
```

具体行为：

1. 请求 sidecar 的制品 info 接口，读取 `data.helm_url`；请求上下文超时为 2 分钟。
2. 下载 tgz 到临时目录并解包；缺少 `helm_url`、下载或解包失败都会终止整个应用打包。
3. 将解包后的 Chart 复制到宿主的 `charts/<sidecar-chart>`；同名目标已存在时先替换为本次远程内容。
4. 打包末尾扫描 `charts/*/Chart.yaml`，读取真实 `name` 和 `version`，合并到宿主 `Chart.yaml.dependencies`，repository 写为 `file://./charts/<目录名>`。
5. 在宿主 `values.yaml` 登记 sidecar 引用。每一项现在只保存 `chart`，不再复制模板名：

```yaml
w7panelSidecars:
  - chart: w7panel-cloudnoauth
```

6. 向宿主 `templates/` 注入 `_w7panel-sidecars.tpl` 和 `w7panel-sidecar-resources.yaml`。后者始终调用资源聚合 helper，没有资源时输出为空。

对于用户提供的 Helm tgz，Sidecar 同样提前准备，解包时合并已有目录；用户 Chart 原有 dependency 保留，并按 dependency name 或 repository 与扫描到的本地 dependency 合并。

完成打包后 sidecar 已是最终 tgz 内的本地 dependency，安装阶段不再访问 sidecar 的 info URL 或下载地址。

#### 10.4.3 Sidecar Chart 契约

sidecar 按约定应使用 Helm v2 library Chart，并声明 sidecar manifest 类型：

```yaml
apiVersion: v2
name: example-sidecar
type: library
version: 0.1.0
annotations:
  w7.cc/manifest-type: sidecar
  w7panel.com/sidecar-container-template: example-sidecar.containers
```

`Chart.yaml` 支持以下注解：

| 注解 | named template 应输出的内容 | 宿主使用位置 |
| --- | --- | --- |
| `w7panel.com/sidecar-pod-annotations-template` | YAML map | Workload/Job 的 Pod annotations |
| `w7panel.com/sidecar-host-aliases-template` | `hostAliases` YAML 数组 | Workload；声明 Job 容器契约时也用于 Job |
| `w7panel.com/sidecar-init-template` | init container YAML 数组 | Workload initContainers；Job 模式下也会加入 Job initContainers |
| `w7panel.com/sidecar-container-template` | container YAML 数组 | Workload containers |
| `w7panel.com/sidecar-job-container-template` | container YAML 数组 | 实际被加入 Shell Job 的 initContainers，用于伴随 Job 主容器运行的原生 sidecar |
| `w7panel.com/sidecar-volumes-template` | volume YAML 数组 | Workload volumes；Job 模式下也用于 Job volumes |
| `w7panel.com/sidecar-resources-template` | 一份或多份 Kubernetes YAML | 宿主 Chart 顶层额外资源 |

named template 的执行上下文是对应的 `.Subcharts[chart]`，所以模板内的 `.Values` 是 sidecar 子 Chart 自己的 values：

```gotemplate
{{- define "example-sidecar.containers" -}}
- name: example-sidecar
  image: {{ .Values.image.repository }}:{{ .Values.image.tag }}
{{- end -}}
```

当前打包器只读取 sidecar 的基础 `name`、`version` 来生成 dependency，不会强制验证 `type: library`、`w7.cc/manifest-type: sidecar`、注解指向的 named template 是否存在，也不会验证其输出结构。这些问题通常到 `helm lint` 或 `helm template` 时才暴露。

sidecar 的制品标识、复制目录、`w7panelSidecars[].chart`、`Chart.yaml.name` 和最终 dependency key 必须保持一致。helper 通过 `index .Subcharts $sidecar.chart` 找子 Chart，名称不一致会导致渲染失败或取不到正确上下文。

#### 10.4.4 宿主 Helper 和合并规则

注入的宿主 helper 如下：

| 宿主 helper | 聚合内容 | 主要调用方 |
| --- | --- | --- |
| `w7panel.podAnnotations` | 宿主和 sidecar Pod annotations | Workload、Shell Job 的 annotation helper |
| `w7panel.sidecars.hostAliases` | 所有 sidecar 的 hostAliases | Workload |
| `w7panel.sidecars.initContainers` | 所有 sidecar 的普通 init containers | Workload |
| `w7panel.sidecars.containers` | 所有 sidecar containers | Workload |
| `w7panel.sidecars.volumes` | 所有 sidecar volumes | Workload |
| `w7panel.sidecars.jobHostAliases` | 声明了 Job container 契约的 sidecar hostAliases | Shell Job |
| `w7panel.sidecars.jobInitContainers` | Job 模式 sidecar 的 init template + job container template | Shell Job |
| `w7panel.sidecars.jobVolumes` | 声明了 Job container 契约的 sidecar volumes | Shell Job |
| `w7panel.sidecars.resources` | sidecar 独立 Kubernetes 资源 | `w7panel-sidecar-resources.yaml` |

合并规则不是 Kubernetes strategic merge，而是 helper 自己实现的简单聚合：

- Pod annotations 先合并宿主 `podAnnotations`，再合并宿主 `annotations`，最后合并 sidecar annotations；同名 key 后写覆盖前写。多个 sidecar 也按 `w7panelSidecars` 顺序处理，后面的覆盖前面的。
- hostAliases 按 IP 分组，hostname 去重，最终按 IP 字母序输出。条目没有 IP 会直接 `fail`；同一 hostname 被映射到不同 IP 时也会让 `helm template` 失败。
- volumes、init containers 和 containers 按 sidecar 顺序直接拼接数组，不检查 Kubernetes 对象名称是否重复，也不解决 volume/container 重名冲突。
- resources 会去除首尾空白后，用 `---` 分隔各 sidecar 的非空输出；sidecar 模板自己输出多份 YAML 时，也必须保证文档边界正确。
- 子宿主设置 `w7panelArtifact.sharedSidecarResources=true`，不重复输出共享资源。Sidecar 复用 `common.serviceAccountName` 的原有账号；生成型子应用通过已有 `global.name` 默认沿用根账号，账号和命名空间权限资源只由根 Chart 创建。未开启 `clusterPrivileges` 时仍用 `default`。资源 helper 将名称以 `.W7PanelArtifact.serviceAccountName` 交给 sidecar，两个 Binding 都只有一个 subject，详细规则见 `docs/artifacts/HELM_SIDECAR.md`。
- 缺少某个可选注解时，对应 helper 输出为空；旧版在 `w7panelSidecars` 中保存 `containerTemplate`、`volumesTemplate` 等字段的写法不再兼容。

#### 10.4.5 Workload、Job 和五类应用的接入差异

生成型 Workload 模板已经内置四类插槽：Pod annotations、hostAliases、containers/initContainers 和 volumes；sidecar 额外资源则由公共资源模板统一输出。

Shell Job 的处理需要特别注意：

- 只有声明 `w7panel.com/sidecar-job-container-template` 的 sidecar，其 hostAliases、init template、job container template 和 volumes 才进入 Job 专用 helper。
- 普通 init template 与 job container template 的结果都会放在 Job Pod 的 `initContainers`。其中 job container 通常应使用原生 sidecar init container 能力，例如 `restartPolicy: Always`；它不是追加到 Job 的普通 `containers` 数组。
- Job Pod annotations 仍会合并 sidecar 的 Pod annotation 契约，并统一移除 `sysbox/rootfs-rw-layer`，避免短生命周期 Job 继承应用 Workload 的 Sysbox rootfs 持久层。

各类型的接入情况：

| 应用类型 | Workload sidecar | Shell Job sidecar | 备注 |
| --- | --- | --- | --- |
| 原生应用 | 通用 Workload 已接入 | 公共 Shell Job 已接入 | Deployment/StatefulSet/DaemonSet 都走同一模板 |
| 应用插件 | 无常驻 Workload | 公共 Shell Job 已接入 | sidecar 只能作用于安装/升级/卸载等 Job；不能凭空产生常驻业务 Pod |
| 传统应用 | 传统应用 Workload 已接入 | 公共 Shell Job 已接入 | 代码/生命周期 Job 是否使用，取决于是否走公共 Shell Job 模板 |
| Helm/K8sYaml 应用 | 不自动改写用户 Workload | 不自动改写用户 Job | 只注入 helper 和资源模板；用户模板必须主动调用插槽 |
| 系统镜像 | 通用 Workload 已接入 | 公共 Shell Job 已接入 | Job annotation 会剔除系统镜像的 rootfs 持久化注解 |

纯 YAML 型 Helm 应用同样不会被重写。即使 `w7panelSidecars` 已登记，原始 Deployment/Job 没有 include helper 时也不会出现 sidecar 容器；不依赖宿主插槽的 `sidecar-resources-template` 仍可输出独立资源。

仓库自身的 ZPK 部署 Chart（`charts/`）也内置了同一套 helper，`charts/values.yaml` 默认 `w7panelSidecars: []`，其 Deployment 已调用 annotations、hostAliases、initContainers、containers 和 volumes 插槽。要给 ZPK 服务本身添加 sidecar，仍需把 sidecar 放入 `charts/` 子目录、登记本地 dependency，并在 values 中登记相同 chart 名称。

#### 10.4.6 Sidecar 的信息依赖和存储边界

| 阶段 | 依赖的信息/服务 | 失败影响 |
| --- | --- | --- |
| 打包 | `registerSite`、固定 info URL、info 返回的 `helm_url`、远程 tgz | 任一步失败则主应用打包失败 |
| 依赖登记 | sidecar `Chart.yaml.name/version`、本地目录名 | 无法生成正确 dependency 或 `.Subcharts` key |
| Helm 渲染 | `w7panelSidecars` 顺序、Chart annotations、named templates、子 Chart values | 模板缺失、输出格式错误或 hostAliases 冲突会导致错误/空输出 |
| Kubernetes 运行 | sidecar 镜像、Secret/ConfigMap/PVC、权限、宿主 Pod 插槽 | 由具体 sidecar 模板和集群环境决定 |

sidecar 框架本身不创建、分配或回收固定存储，也没有独立的 PVC 生命周期。存储完全由 sidecar 导出的内容决定：

- `sidecar-volumes-template` 可以输出 `emptyDir`、Secret、ConfigMap、PVC 等任意合法 Pod volume；对应 container template 需要自行输出匹配的 `volumeMounts`。
- 引用 PVC 时，PVC 必须由安装方、宿主 Chart 或 `sidecar-resources-template` 预先创建；框架不会像传统应用打包器那样自动解释 `PVC_NAME`。
- Job 只有在该 sidecar 声明了 job container template 时才会带上其 volumes，且 Job 中的挂载也必须由 init/job container 模板自行声明。
- `sidecar-resources-template` 可以输出 PVC、ConfigMap、Service、RBAC 等独立对象，但其命名、升级、删除和 hook 语义完全由 sidecar 自己负责。

因此验收 sidecar 不能只确认“Chart 下载成功”，还应至少执行 `helm lint` 和 `helm template`，检查主/sidecar 容器重名、volume 与 volumeMount 对应关系、PVC 是否存在、额外资源是否存在命名冲突，以及 Job 原生 sidecar 是否被目标 Kubernetes 版本支持。

更聚焦的示例和旧版差异另见根目录 `docs/artifacts/HELM_SIDECAR.md`。

## 11. 存储全景

### 11.1 应用运行时存储

| 类型 | 谁创建 PVC | 谁传 PVC 名 | 主要路径 | 删除语义 |
| --- | --- | --- | --- | --- |
| 原生 Deployment/DaemonSet PVC volume | 安装方/外部系统 | `PVC_NAME` 或 manifest 固定 claimName | manifest 自定义 | 应用 Chart 不创建时也不拥有 |
| 原生 StatefulSet claim template | StatefulSet Controller | Helm 全局 values | manifest 自定义 | 随 StatefulSet/PVC policy 处理 |
| 应用插件 | 传统应用/安装方 | 从传统应用依赖注入 `PVC_NAME` | 代码 `www/<release-name>/wwwroot`；状态 `www/<release-name>/server/tradition-plugin` | 只清目录，不删 PVC |
| 传统应用 | 安装方 | `PVC_NAME` | 代码 `www/<release-name>/wwwroot`；插件状态 `www/<release-name>/server/tradition-plugin` | 卸载代码 Job 只清空当前应用目录 |
| Helm 应用 | 用户 Chart | 用户 values | 用户定义 | 用户 Chart 定义 |
| 系统镜像 | 安装方 | `PVC_NAME` | 仅由 Sysbox 使用 `system-rootfs/<release-name>/<应用标识>-${IMAGE_VERSION}/system`，不默认挂载到容器内 | Chart 不创建 PVC |

### 11.2 ZPK 服务自身存储

| 数据 | 默认落点 | 持久化/恢复方式 |
| --- | --- | --- |
| Formula/Version/用户等元数据 | SQLite `zpk.db`，也支持切换 MySQL | ZPK Chart 将 `/home/zpk/db` 的 `sqlite_db` subPath 挂到 PVC |
| manifest 编辑文件 | `<depot>/Formula/<name>/<versionId>/files` | 发布后进入 OCI `files.json` layer；本地缺失时恢复 |
| 制品简介 | 制品表 `readme` 长文本字段 | 与制品基础信息一起保存，不进入 OCI；旧 `shared` 仅通过一次性命令迁移与清理 |
| 上传 zip/tgz | `<depot>/Storage/YYYYMM/hash.ext` | 发布后进入 OCI 对应附件 layer；本地缺失时恢复 |
| 最终 Helm tgz | `<depot>/Helm/*.tgz` | 本地缓存，可由 manifest+OCI 附件重新生成 |
| Helm repository index | `<depot>/helm_charts/<repo-md5>.yaml` | 2 小时后刷新，进程内缓存 |
| OCI artifacts / 容器镜像 | 内置 Distribution Registry | 默认 Registry PVC `/var/lib/registry`，可切换 S3 |

ZPK 部署 Chart 中：

- ZPK 服务 PVC 默认 claim 名来自 `global.zpk.storageClaimName`，默认容量 `1Gi`；
- 当前模板只把该 PVC 挂载到 `/home/zpk/db` 和 `/home/zpk-storage/Helm`；
- `DEPOT_LOCAL_BASE_DIR=/home/zpk-storage`，但 `/home/zpk-storage/Storage` 和 `/home/zpk-storage/Formula` 没有在当前 `charts/templates/deployment.yaml` 中单独挂载到该 PVC；
- 因而未发布的上传附件和 manifest 工作文件在 Pod 重建时存在丢失风险，已发布内容可从 OCI 恢复，最终 Helm 可重建；这是部署层需要优先确认的持久化缺口。

Registry 自己使用另一块 PVC，默认文件系统根为 `/var/lib/registry`。系统管理接口支持把 Registry storage 从 filesystem 切到 S3，会更新 ConfigMap 并滚动 Registry Deployment/CronJob；当前逻辑禁止从 S3 切回 filesystem。

## 12. 当前实现的约束和风险

1. **应用 PVC 大多是外部前置条件**：传统应用和系统镜像文案容易让人误以为 Chart 会创建 PVC，实际必须传 `PVC_NAME`。
2. **依赖记录不是打包输入的唯一事实来源**：普通子 Chart 依赖真实子 manifest 文件，需保证导入/删除操作同时维护文件和根 `depends`。
3. **资源限制不随生成型 Workload 下发**：`container-v2.resources` 在 Workload values 中被清空。
4. **用户 Helm Chart 的 helper 契约是隐式的**：MicroApp bindings 依赖 `common.fullname`，sidecar 依赖 `w7panel.*` include；打包器不做完整静态校验。
5. **不会自动补齐用户 Helm dependency**：没有执行 `helm dependency update`，离线安装前应确保依赖已 vendor 到 tgz 或能在安装环境解析。
6. **共享 PVC 亲和性依赖声明和 Chart 接入**：不查询实际 PVC accessModes；共享引用保守使用 required，用户 Helm 包须消费顶层 affinity 并提供目标应用 Pod 标签。
7. **存储参数命名存在历史差异**：生成型 Chart 使用 `global.cluster.accessModes`，编辑器部分固定参数使用 `global.cluster.storageRWmode`，ZPK 自身部署 Chart又使用 `storageRWMode`；新增逻辑不应把三者视为天然等价。
8. **点号启动参数会形成非法 env 名风险**：`global.cluster.*` 参数虽然用于嵌套 values，但当前 Workload/Job 模板仍会把原名写入 env；Kubernetes API 可能拒绝这些 env 名。
9. **readinessProbe 当前没有进入 Workload 模板**：模型能读取 `readinessProbe`，values 使用历史字段名 `readinessProb`，但当前 `workload.yaml.tpl` 只渲染 liveness/startup probe。
10. **Helm/YAML 内容的运行权限由内容决定**：原始 YAML 可创建任意资源；是否需要 RBAC、CRD、namespace 权限应在发布前用目标集群权限验证。
11. **Sidecar 契约主要在渲染阶段校验**：打包阶段不检查 library/manifest 类型、named template 和宿主插槽；容器、volume、额外资源的重名也不会提前拦截。
12. **当前工作树包含未纳入版本控制的测试/文档和索引态文件**：本文只描述实际工作树 Go/Vue 文件可见的执行路径；合并相关开发分支后应重新跑全量测试并更新本文。

## 13. 建议的打包验收矩阵

每类应用至少执行：

```bash
python3 tests/run.py go --module root -- ./app/respo/logic
helm lint <generated-chart-dir>
helm template <release> <generated-chart-dir> -f <install-values.yaml>
```

重点用例：

| 类型 | 必验内容 |
| --- | --- |
| 原生 | 直接镜像与源码构建、三种 Workload、Service/Ingress、外部 PVC、StatefulSet claim template、子应用共享 PVC |
| 应用插件 | 传统应用缺失时报错、具体传统应用 release affinity、域名路径校验、安装/升级覆盖、卸载不删 PVC |
| 传统应用 | `{version}` 替换、`PVC_NAME`、有/无代码包、Sysbox 两种模式、开启/关闭 NGINX、vhost 模板和子 Chart 端口 |
| Helm | repository、HTTP tgz、本地 tgz、纯 YAML、kv 深层数组覆盖、原 dependency 合并、带 MicroApp/sidecar 的宿主 helper |
| 系统镜像 | Sysbox/hostUsers、版本替换、rootfs annotation、外部 PVC、无 PVC 对象、无 Web/Ingress |

## 14. 主要代码索引

| 主题 | 文件 |
| --- | --- |
| manifest 模型与旧版兼容 | `common/logic/manifest.go` |
| 总打包入口和通用模板 values | `app/respo/logic/helm/helm_pack.go` |
| 应用插件打包 | `app/respo/logic/helm/helm_pluginapp.go` |
| 传统应用打包 | `app/respo/logic/helm/helm_traditionapp.go` |
| MicroApp 生成/动态替换 | `app/respo/logic/helm/helm_microapp.go`、`app/respo/logic/helm/helm_dynamic_pack.go` |
| sidecar 下载、契约与 Job 接入 | `app/respo/logic/helm/helm_sidecar.go`、`app/respo/logic/helm/helm_templates/_w7panel-sidecars.tpl`、`app/respo/logic/helm/helm_templates/shell-job.yaml.tpl`、`docs/artifacts/HELM_SIDECAR.md` |
| ZPK 自身部署 Chart 的 sidecar 接入 | `charts/templates/_w7panel-sidecars.tpl`、`charts/templates/w7panel-sidecar-resources.yaml`、`charts/templates/deployment.yaml` |
| Helm 仓库下载 | `app/respo/logic/helm/helm_repository.go` |
| tgz 安全解包/打包 | `common/function/helm.go` |
| 依赖订单查询与 releaseName | `app/respo/logic/zpkmarket/dependency_release.go`、`app/respo/logic/formula/formula_dependency_release_name.go`、`app/respo/logic/formula/formula_dependency_start_params.go` |
| 云端商品发布与 DevCenter NotApp 导入 | `app/respo/logic/zpkmarket/goods/publish.go`、`app/respo/logic/zpkmarket/cloudimport/notapp.go` |
| ZPK Market 订单授权 | `app/respo/logic/zpkmarket/order.go` |
| 制品安装票据 | `app/respo/logic/formula/ticket.go` |
| 远程子应用导入 | `app/respo/logic/formula/formula_child_app_import.go`、`ui/src/utils/child-app-import.js` |
| 应用插件/传统应用 manifest 整形 | `ui/src/utils/plugin-app.js`、`ui/src/utils/tradition-app.js` |
| 五类应用编辑器 | `ui/src/components/files-manifest.vue` |
| 制品本地/OCI 存储及附属资源 | `app/respo/logic/formula/depot.go`、`app/respo/logic/formula/depot_oci.go`、`app/respo/logic/formula/depot_assets.go`、`common/logic/oci_pack.go` |
| 附件存储、永久下载 Token 与 ZIP 缓存 | `app/respo/logic/attach/attach.go`、`app/respo/logic/attach/storage.go` |
| 上传/下载 | `app/respo/http/controller/attach.go` |
| info/helm_url/install_formulas | `app/respo/http/controller/formula.go` |
| ZPK 自身部署和 PVC | `charts/templates/deployment.yaml`、`charts/templates/pvc.yaml` |
| Registry 存储切换 | `app/system/logic/registry_storage.go`、`charts/charts/registry/` |

### 2026-10-30 原生应用网关域名启动参数

原生应用仅在域名配置中存在有效路径与后端端口的规则时自动维护 `DOMAIN_URL=%DOMAIN_URL%`。删除全部规则或全部配置页签后，自动参数会在保存和重新加载时移除；空页签不算网关规则。自定义的 `DOMAIN_URL` 普通值会保留；传统应用及应用插件的固定域名参数沿用各自规则。只编辑来源制品启动参数的模式不自动增删来源字段。

共享 Sidecar 子宿主（`w7panelArtifact.sharedSidecarResources=true`）未提供账号或 `serviceAccountName` 求值为空时，跳过资源模板求值，不输出任何 resources，避免与根 Chart 重复创建同名资源；提供有效账号时仅输出 RoleBinding / ClusterRoleBinding，并改写绑定名称及 subjects 为该账号。这些资源片段由根 Chart 的注入入口统一收集，按 Binding 的 kind、namespace、roleRef 和 subjects 去重，优先保留根绑定；共享子应用入口不再独立输出。此行为不关闭容器插槽，实际使用代理的子应用仍需保证账号权限。

实际使用 Sidecar 的用户 Helm 主、子应用均建议显式声明与 Pod / Job 一致的 `w7panelArtifact.serviceAccountName`；生成型 Chart 自动配置。四类主子组合的责任边界、示例和共享 Binding 去重规则见 [主子应用接入与账号特别说明](HELM_SIDECAR_INTEGRATION.md#主子应用接入与账号特别说明)。

### install_formulas 应用端口（2026-11-10）

`/zpk/respo/info/...` 的 `install_formulas[]` 新增 `ports` 数组，从该项自身 manifest 的 `platform.container-v2` 聚合普通容器端口，跳过初始化容器，保留容器及端口声明顺序。示例：`{"name":"demo-worker","ports":[{"name":"http","containerPort":9573,"protocol":"TCP"}]}`。无端口为 `[]`；旧客户端忽略此新增字段，新面板需配套接收端口以避免复制主应用端口。启动参数和加载流程不变。

### 2026-11-11 启动参数高级设置

`platform.startParams` 的 `type` 支持 `text`、`textarea`、`select`、`multiselect`。选择器通过独立的 `options: [a, b]` 配置候选值，`values_text` 只保存实际默认值：单选为 `a`，多选为 `a,b`，未选中为空字符串。多选候选值不得包含英文逗号；选项不为空且不重复。`unit` 为可选展示单位，`description` 为表单下方说明，均不拼进实际参数值。

安装表单内部及提交给 server 的多选值保持逗号拼接字符串，多行文本保留换行。Helm 默认 values 和最终容器 / Job env 使用该字符串；server 对经过 Helm strvals 的值统一转义逗号、反斜杠、花括号，并对命令行值使用 shell 安全引用，不按表单类型增加安装分支。

临时兼容：缺少 `options` 的旧参数若默认值为 `a|b|c`，按历史单选器显示、默认选中第一项；新参数显式使用 `options: []` 可保留文本中的字面 `|`。ZPK 读取/编辑与面板安装分支均标记 TODO，下个版本移除此兼容。旧版本 server 不会透传新增字段，须配套更新 server 与面板 UI；现有未使用新字段的参数仍可按旧方式安装。

系统镜像与传统应用自动维护的 `IMAGE_VERSION` 参数同样使用独立 `options` 保存全部可选版本，`values_text` 只保存列表首项（无版本时为空字符串）。新保存的内置版本参数不再生成 `|` 拼接值；单个版本也保留单项 `options`，供安装端单选器正常展示。

### 2026-11-13 应用存储模式

原生应用、传统应用、系统镜像可显式配置 `platform.storage.mode`，省略时沿用原有存储逻辑。Storage 类型定义在 common/logic/manifest.go，Chart 默认值 storageValues 在 helm_pack.go。仅 `device` 模式写入 PVC 模板；`partition` 只写入模式默认值，未配置或未知模式不启用新增存储逻辑。存储启动参数和 PVC 引用由制品编辑前端维护并保存到 manifest；安装 info 和 Helm 打包读取已保存参数，不重新生成或覆盖参数。非设备模式继续沿用安装 info 的 `PVC_NAME` 补齐逻辑。

- `device`：为应用未指定固定 PVC 的挂载创建一份独立 PVC。安装参数为 `storage.size`（`%STORAGE_SIZE%`）、`storage.className`（`%STORAGE_CLASS_NAME%`）、`storage.accessMode`（`%STORAGE_RW_MODE%`），复用面板的存储设备控件。各子 Chart 使用自己的 storage values，不使用共享 global 参数。独立 PVC 表示独立申请容量，不保证独占底层磁盘。
- `partition`：安装时通过 `PVC_NAME` 选择已有 PVC，不生成 PVC；挂载子路径沿用 manifest 中的配置，留空时保持为空，不自动补写隔离目录。用户明确配置的路径、subPathExpr、原有随机目录标记以及传统站点、系统层目录保持原规则。
- 已指定固定 claimName 的 volume 不受影响。配置页面仍阻止已有 StatefulSet `volumeClaimTemplates` 与应用存储模式同时配置；打包后端不增加专门的存储模式校验或挂载转换。
- 独立 PVC 的稳定名称由 ZPK Chart 根据 release 和应用标识生成，长名称带哈希避免主子应用冲突。面板通过三个存储设备启动参数占位符识别安装控件，安装信息不额外返回 `storageMode`；面板不重复计算 PVC 名称、不自动补写隐藏 `PVC_NAME`，也不按存储模式强制覆盖 Helm values。应用间的参数引用沿用显式启动参数配置。
- PVC 以权重 -100 的 pre-install/pre-upgrade hook 在挂载它的生命周期任务前创建；采用 `helm.sh/resource-policy: keep`，已有同名且归属当前 release 的 PVC 不重建，无 ownerReference 或应用分组标签。创建后由存储管理调整容量；应用自身卸载脚本的清理行为不变。
- 子路径保持配置原值，不为留空挂载生成随机目录；用户明确配置原有 `%RANDOM_DIR%` 标记时，沿用原有升级保留规则。设备、分区模式下，已有同名 Workload 的同名 volume 继续使用原 PVC，安装配置改变不替换其绑定，也不中止升级。首次安装或新增挂载才采用本次配置；全部受管挂载都沿用其他已有 PVC 时，不创建闲置的独立 PVC。未启用新模式的随机目录仍使用原有算法。
- 新模式要求配套支持存储设备启动参数的面板后端；旧制品继续兼容。Helm 包、监控插件由原 Chart 管理存储，应用插件跟随目标传统应用。

启用域名组 `autoSSL`（或旧版 `ingressForceHttps`）时，ZPK 生成当前域名的 TLS Secret 引用及跳转策略，不再自动写入 `cert-manager.io/cluster-issuer` 和 `cert-manager.io/renew-before`。证书默认签发器与续期时间由面板安装时统一注入，泛域名使用经验证的 DNS 授权签发器。`addon.w7panel.com/require-https`、`addon.w7panel.com/deny-delete` 与跳转策略仍由制品声明；显式填写的自定义策略注解继续保留。

### 2026-11-16 安装参数锁定

启动参数支持显式配置 `lock: true`，表示安装时显示但禁止用户修改，与 `hidden` 独立。ZPK 在安装响应中按面板原有规则补充锁定：`module_name` 匹配本次安装列表中的另一个应用时，返回 `lock: true`；外部应用引用、自引用和 `w7_mysql.DB_NAME` 等带后缀的依赖配置保留参数原有的 `lock`，未声明时仍可编辑。匹配沿用面板的大小写、首尾空白和下划线规范化方式。ZPK 不更改 `hidden` 和取值规则，不回写源 manifest。面板保留原有引用解析、赋值及锁定代码，兼容旧制品库没有返回 `lock` 的情况；升级时按已安装配置锁定的既有处理也保持不变。

发布分阶段进行：先更新面板，保留原有锁定判断并支持 ZPK 返回的 `lock`；再更新制品库，由 ZPK 声明同批应用引用参数的锁定状态；经过兼容期、确认使用中的制品库已更新后，再移除面板中这部分重复的锁定判断。引用解析、实际赋值和依赖校验仍由面板执行；升级时依赖已安装配置的锁定处理也不属于本次迁移范围。

兼容期内，面板后端的 `normalizeInstallFormulaStartParams` 整体保留原实现，包括 PVC 参数转换、隐藏和锁定行为，不在本次迁移中改写其内部逻辑；待后续统一清理。ZPK 的 lock 声明不能视为该旧方法已被移除。

### 2026-11-16 面板单域名兼容归一化

命名域名组未填写域名时，Ingress 使用 `<24位十六进制哈希>.private.cluster.invalid` 占位。哈希仍取命名空间、Release 名称、Chart 完整名称与域名组参数名拼接后的 SHA-256 前 24 位；已有 Ingress 优先沿用当前域名。占位域名继续通过 `.invalid` 后缀识别，不生成 TLS，也不申请自动证书。

面板安装入口将旧单域名适配成内部 `default` 组，复用多域名输入、校验及 DNS 证书授权；每组分别保留域名、SSL 与 DNS 配置。`default` 不作为新的环境变量或 `domainGroups.default` 写入 Helm，旧 Chart 继续使用原域名参数与单值配置。旧安装调用所需的主域名通过主组读取，不将首组数据写回请求的旧单值字段，也不覆盖其他组。该分组只用于安装，不新增安装后的快捷绑定协议。

面板仅向 ZPK Chart 传入域名组参数和旧 Chart 的兼容输入，不复刻路由哈希或 Ingress 名称，不逐条覆盖 `ingress.<哈希>`。Helm 渲染后，面板根据实际 Ingress 的 TLS 补充缺少的证书默认注解，保留 Chart 显式配置的签发器和续期时间。泛域名先在安装入口签发绑定命名空间、Release、域名及签发器的授权，再在渲染后校验并派生为绑定实际 Ingress 名称的 DNS 授权；授权不进入 Chart values。ZPK Chart 只负责路由、TLS 引用及 HTTPS/跳转约束。先更新面板再更新制品库；直接使用 Helm 安装时需自行提供证书签发器配置。

旧主子应用分别持有内部 `default` 安装组；旧子应用未声明命名组、也未提供绑定时，在入口复制主应用主组的域名、SSL、DNS 配置，之后统一走分组校验与传值。先整理主应用，再处理子应用，不依赖请求列表顺序。显式提交（含留空）及新命名分组不覆盖。面板表单同步尚未单独编辑的旧子组，继承标记仅保留在表单状态，不加入安装协议。

占位域名格式为 `<12位十六进制标识>.private.cluster.invalid`，标识按命名空间、Release、应用和分组确定。同一分组路由使用同一个占位域名；已有 Ingress 升级时仍保留当前域名。面板按保留后缀识别占位地址，兼容旧的 24 位标识，不将其展示为可访问链接。

### 2026-11-16 域名启动参数标识编辑

原生应用域名启动参数的标识支持手动编辑，同步更新对应 ingress.domainParam；校验环境变量标识格式及重复名称。首组默认 DOMAIN_URL，后续新组英文名称默认生成 DOMAIN_URL_<大写名称>（连字符转下划线，重名追加数字）；中文名称沿用数字默认值，不转拼音。已保存或手动编辑的标识不随分组名称改变。面板协议及参数取值规则保持不变。

首组域名启动参数标识保持只读，默认 DOMAIN_URL 不向用户开放改名；后续分组可编辑标识，保留已有首组标识的兼容行为。


### 2026-11-20 传统应用按 Release 隔离存储目录

新安装的传统应用、工具子 Chart 和代码/NGINX/插件状态 Job，分别使用 `www/<release-name>/wwwroot`、`www/<release-name>/server/nginx`、`www/<release-name>/server/tradition-plugin`。同一 PVC 上的不同 Release 不再因为域名相同而共用目录；`DOMAIN_URL` 仍用于域名和路由，不作为新站点的目录标识。外部存储继续由安装方选择。

编辑器保存代码挂载为 `www/{{ .Release.Name }}/wwwroot`；打包器只读取 manifest，不自动改写旧域名挂载。主、子 Chart 共用 Release 名称。工具 Chart 需同步更新、重新打包并重新导入传统应用，不能只更新主 Chart。

独立应用插件沿用 ZPK 已生成的隐藏 `<DEPENDENCY>_RELEASE_NAME`（`module_name` 指向目标依赖）作为代码目录和插件状态目录后缀，不使用插件自身 Release。缺少目标 Release 或名称不合法时拒绝渲染，不通过集群查询或域名推测目录。

按本次调整要求不兼容旧域名目录，不保留旧挂载、不自动搬迁数据。旧制品需要重新保存并打包；已有应用切换到新目录前须自行处理旧数据。面板无需新增参数协议。

传统应用代码安装/卸载脚本只操作容器中的固定挂载点 `/www/wwwroot` 和 `/www/server/tradition-plugin`，不再校验域名作为目录名。插件安装器同样复用固定挂载点。NGINX 配置脚本通过 `www/<release-name>/server/nginx` 挂载访问 `/www/server/nginx`，其中 `server_name` 仍按域名生成，vhost 文件名使用 `<release-name>.conf`，站点根目录及 FastCGI 路径保持 `/www/wwwroot`。


### 2026-11-20 域名编辑与默认 NGINX 站点

传统应用编辑器的默认 NGINX 示例使用 `listen 80 default_server;`，保留 `server_name {SERVER_NAME}` 以及既有 PHP/静态/代理处理。入口域名与证书由 Ingress 管理，未显式列出的新域名由该默认站点接收；用户已有自定义配置不自动改写监听方式。同一监听地址/端口只配置一个 default_server，其他命名 server 块可用于不同服务；在面板外部修改这些专用域名时仍需手工同步其 server_name。

NGINX 生效配置和最新模板统一使用 `<Release名称>.conf`，安装、升级、卸载 Hook 与 sitemanager 读取和网关切换使用相同文件名，不再从域名推导文件。该调整须配套更新工具 UI、重新保存并打包应用，不兼容旧域名文件名、不自动迁移配置。

sitemanager 开放主域名编辑，域名路由更新结果通过原有 pending/verify 流程确认。AppGroup 默认访问地址由面板维护，工具不写入该地址。工具从实际 Ingress 读取站点域名，并按 Release 匹配主应用挂载；不需要修改面板域名管理或增加集群监听器。

网关开启/重新开启时不再按 Ingress 自动补写 NGINX `server_name`，已有配置和用户确认内容保持原样；默认站点处理未匹配域名。

### 2026-11-23 传统应用存储层级与容器目录统一

同一个安装实例的持久化数据统一归集到 PVC 的 `www/<release-name>/` 下，按 `wwwroot`、`server/nginx`、`server/system/<镜像版本>`、`server/tradition-plugin` 分类。容器内挂载点保持固定，不包含 Release。

站点代码使用 PVC 的 `www/<release-name>/wwwroot`，容器内保持 `/www/wwwroot`；NGINX 配置使用 `www/<release-name>/server/nginx`，容器内保持 `/www/server/nginx`。系统盘使用 `www/<release-name>/server/system/<镜像版本>`，不再附加应用标识或 `system` 后缀。Release 继续隔离安装实例；插件 OCI 状态目录使用 `www/<release-name>/server/tradition-plugin`，容器内为 `/www/server/tradition-plugin`。版本切换只清理当前容器、当前 Release 的旧版本系统盘目录，不清理 Release 父目录。

主 manifest、插件 Chart、工具 Chart/UI 与面板文件管理必须使用同一布局，重新打包、导入后安装；不迁移已有目录，不增加旧目录自动查找。存量应用直接改挂载会使用新的空目录，数据迁移需另行安排。
