# 新增制品类型（Manifest 编辑器注册）

前端类型的唯一注册入口是 `ui/src/components/manifest/manifest-types.js`，注册器实现在 `manifest-type-registry.js`。新增前端类型时，新增一个类型模块，导入并加入入口中的注册列表即可。编辑器、基础信息弹框和版本信息页从注册表读取类型名称、分类、安装次数及能力，不再增加类型分发表。

本机制只负责本仓库的 manifest 编辑。新增后端运行协议、Chart 打包方式或面板入口时，仍须分别实现并核对兼容性；注册不会自动赋予后端新能力。

## 制品开发菜单

在 ZPK 前端包的菜单配置中，将下表各项放在“制品开发”下。菜单的 `do` 填写完整 Hash 路由。面板加载前端包后，直接访问和 Wujie 的 `routeChange` 都会打开对应列表。应用类型由二级菜单选择，列表页不再显示类型导航。首页和旧地址 `#/zpk` 默认进入云原生应用列表。

| 二级菜单 | 菜单 `do` | 新建时的 `application.type` |
| --- | --- | --- |
| 云原生应用 | `#/zpk/docker` | `docker` |
| 建站应用 | `#/zpk/tradition` | `tradition` |
| 建站插件 | `#/zpk/app-plugin` | `app-plugin` |
| 轻虚拟机 | `#/zpk/system-image` | `system-image` |
| 轻云桌面 | `#/zpk/cloud-desktop` | `cloud-desktop` |
| 网关插件 | `#/zpk/gateway-plugin` | `gateway-plugin` |
| 监控插件 | `#/zpk/metrics-plugin` | `metrics-plugin` |

进入对应列表后点击创建，填写标识并选择“创建并配置”，直接配置初始版本 `1.0.0`。主应用类型固定。云原生应用默认使用可视化配置，切换到 K8sYaml 时沿用 `helm` 的 YAML 与 Chart 表单。切换前会提示清理原配置，取消则保留当前编辑状态。监控插件独立使用 Helm/YAML 表单。自建子应用可以选择自身类型，导入子应用保留原有编辑限制。

列表按最新版本根 manifest 分组。`helm`、`front` 和历史空类型归入云原生应用，`environment` 归入建站应用。市场查询和发布沿用“传统应用”“应用插件”“系统镜像”等已有分类。无需重写历史制品或改动安装和打包协议。

请先更新 ZPK 服务端，再更新前端包和菜单配置。`GET /zpk/respo/list` 和 `POST /zpk/respo/add` 支持可选的 `formula_type`，值为表中第三列。省略时保留原列表和创建入口的行为。按类型创建时，后端写入初始 manifest。

## 接入步骤

以下路径均相对于 `ui/`：

1. 新增 `src/components/manifest/example-manifest.js`，导出类型描述项。
2. 在 `src/components/manifest/manifest-types.js` 中导入描述项，并加入注册列表。
3. 按下方验证要求补充用例，无须修改已有类型模块或编辑器的类型分发逻辑。

## 最小模块

下面使用现有容器字段演示，不新增 manifest 协议字段：

```js
export const exampleManifestType = {
    type: 'example', label: '示例应用', category: '示例分类', once: false,
    formDefaults: () => ({ exampleImage: '' }),
    capabilities: { source: false },
    configuration: {
        title: '镜像配置',
        fields: [{ key: 'exampleImage', label: '镜像地址', required: true }],
    },
    hooks: {
        init(c, manifest) {
            c.form.exampleImage = manifest.platform?.['container-v2']?.[0]?.image || '';
        },
        apply(c) {
            c.json.platform['container-v2'] = [{ name: 'main', image: c.form.exampleImage }];
        },
        validate: c => c.form.exampleImage.trim() ? '' : '请填写镜像地址',
        cleanup(c, previous) {
            if (previous === 'example') delete c.json.platform['container-v2'];
        },
    },
};
```

在 `manifest-types.js` 导入 `exampleManifestType`，将它加入 `createManifestTypeRegistry([...])`。注册必须在编辑器组件加载前完成。

## 描述项

| 配置 | 用途 |
| --- | --- |
| `type`、`label` | 协议类型与界面名称，必填；重复 type 会报错 |
| `category`、`fixedCategory` | 默认分类；fixedCategory 沿用固定分类同步方式 |
| `once` | 固定安装次数语义；省略时保留用户选择 |
| `modeOf`、`modeLabel` | 指向所属应用类型并指定配置方式的名称，配置方式不单独生成菜单 |
| `hidden` | 支持读取历史类型，但不显示类型选项 |
| `formDefaults`、`state` | 每个编辑器实例的表单默认值、组件状态工厂；数组和对象须重新创建 |
| `rules` | 接收编辑器实例并返回 Arco 表单规则；仅校验本类型的字段 |
| `methods`、`computed`、`watch` | 既有 Vue Options API 扩展；命名使用类型前缀，watch 内自行判断当前类型 |
| `runtimeKey` | 当前版本在 `platform` 下的配置键。切换类型时清理该段。`runtimeConfig(c)` 可返回待合并字段，已有的 `apply` 也可直接写入配置 |
| `configuration` | 通用表单声明：title、noticeTitle、notice、fields |
| `configurationComponent` | 复杂表单组件，接收 `editor`，通过 `change` 事件同步 manifest |
| `hooks` | 本类型生命周期，所有钩子首参均为编辑器实例 |

通用字段支持 `key`、`label`、`required`、`placeholder`、`description`，以及 `kind: input/tags/select/switch/textarea`。select 的选项使用 `options`。字段变动先更新 form，再调用 configure；没有 configure 时调用通用 changeForm。

各类型 methods/computed/watch 同名且实现不同会拒绝注册。formDefaults 同名字段默认拒绝；确需共享时，两方都声明 `sharedFormFields`。共享同一个默认值工厂的别名类型也可复用字段。不要用共享字段承载本应独立的镜像与版本状态。

## 能力开关

默认启用 `source`、`frontend`、`domain`、`codePackage`、`applicationConfig`、`startParams`、`resources`、`shells`、`builtinServices`、`registerSite`；`storage` 默认关闭。

类型可声明额外能力：`helmInput` 显示 Helm 输入、`commandEditor` 显示命令编辑、`settings` 加载制品设置、`sysbox` 声明 Sysbox 依赖、`systemLayer` 保留系统层运行配置、`resetRuntimeOnExit` 离开时清理卷与域名状态、`resetAttachments` 切换时清理源码和前端附件缓存。应按类型实际需要选择；Sysbox 运行资源仍由类型自己的 apply/configure 钩子生成。

## 生命周期

1. 加载：解析 YAML → 公共元数据 → 当前类型 `init(c, manifest)` → 附件、容器、脚本、参数及依赖初始化。参数初始化调用 `initStartParams`，内置参数同步调用 `startParams`。组件初次创建或 data 重新加载后调用 `ready`，按能力加载设置。旧注解由 ZPK 后端加载 manifest 时统一转换，编辑器只从 platform 初始化类型配置，BaseInfo 不再回填运行参数。
2. 编辑：当前类型 `configure`（如有）负责界面联动；`changeForm` 调用当前类型 `apply`，再同步公共参数、依赖与脚本。声明 `runtimeKey` 的类型在 apply 和 submit 后将运行配置写入 `platform`。类型模块不读取、生成或过滤 `application.annotation`，通用属性与自定义注解由基础信息编辑器维护。主容器镜像保存在 container-v2 的首个非初始化容器，`sourceChanged` 处理源码附件变化，`containerConfigured` 处理容器配置回填。
3. 切换：用户确认后，清理旧类型的 `platform[runtimeKey]` → 旧类型 `dispose` → 旧类型与新类型各自 `cleanup(c, previous, next)` → 重置双方表单默认值 → 清理声明的运行状态及附件 → 新类型 `enter`、`configure` → 公共同步。cleanup 只能清理自身拥有的配置，不能枚举其他类型。
4. 提交：表单规则 → `validate` → 依赖同步、设置及分类保存 → `changeForm` → `submit` → 合并类型配置 → 参数序列化 → complete 事件。validate 返回错误字符串，成功返回空字符串。validate/apply/configure/submit 等序列化钩子同步执行；ready/enter 可发起异步加载，必须防止过期响应写回。
5. 卸载：调用注册类型的 `dispose`，释放该模块持有的定时器或请求状态，dispose 应可重复调用。

其他钩子包括 `isBuiltInParam(c, name)`、`requiresSysbox(c)`、`validateContainer(c)`。未知类型沿用通用能力，不调用某个已注册类型的专属钩子。`startParamsOnly` 始终克隆原 manifest，仅替换参数；`pureManifest` 不保存制品级设置。

现有建站应用、建站插件、网关和 Helm 的复杂模板暂保留在编辑器内；新增类型使用上述声明或自定义组件，无须扩展这些模板分支。manifest 字段与后端打包优先级保持原契约。

## 验证

`tests/manifest-type-registry.test.cjs` 通过真实编辑器模块验证新增类型只注册一次即可加载、编辑、同步参数、切换和清理，并覆盖内置类型保存重开及注册冲突。新增类型应补充本类型保存重开、切换清理、异步响应和局部参数编辑的相关用例。

在 `ui/` 目录执行：

```sh
node --test tests/development-types.test.cjs tests/manifest-type-registry.test.cjs tests/cloud-desktop.test.cjs
```
