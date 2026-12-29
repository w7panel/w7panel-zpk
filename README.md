应用发布工具的目录规范、`zpk app push/pull/update` 和 `zpk image push` 用法见 [CLI 发布工具](cli/README.md)。`app` 复用原有 respo OCI 格式；文档发布暂不支持。

文档入口：[项目文档索引](docs/README.md) · [开发指引](AGENTS.md) · [测试指引](tests/README.md)

新建制品通过 PermissionSdk 创建对应 OCI repository 资源，默认为公有读私有写，并给创建者授予 pull/push。基础信息中的公私设置作用于该 repository 的全部版本；普通 Info 访问验证源仓库 pull，携带市场订单或后台安装 token 时改走市场授权。完整流程见 [制品权限与安装详情](app/respo/README.md)，公共模型与继承规则见 [Registry 公共资源与权限](app/registry/README.md)。

# 测试证书
openssl genpkey -algorithm RSA -out registry-key.pem -pkeyopt rsa_keygen_bits:4096
openssl req -new -x509 -key registry-key.pem -out registry-cert.pem -days 365 -subj "/CN=registry.w7.com"

## 镜像自动部署凭据

第三方集群的 KUBECONFIG 在新建、编辑部署规则时使用系统现有 AES 方法加密后保存，密钥沿用 `MD5(setting.secret)`，密文以 `aes:` 标识。历史明文规则仍可读取和执行，再次保存后转为密文；空配置仍表示当前集群。此改动不批量改写已有数据。

列表和详情接口保持原有配置内容及编辑方式，按权限校验后解密返回。带标识的密文解密失败时明确报错，不回退为明文或当前集群。备份、恢复和多实例部署需保持相同的 `setting.secret`；修改该值后，已有密文需要使用原密钥恢复或重新填写配置。已有密文不支持直接回退到不识别该格式的旧版本服务。

## Helm Sidecar 接入

上传或导入 Helm 包时，Chart 作者需主动接入 sidecar 模板插槽并声明实际运行账号，参考 [Helm Chart 接入 Sidecar 示例](docs/artifacts/HELM_SIDECAR_INTEGRATION.md)。完整打包协议见 [Helm Sidecar 集成约定](docs/artifacts/HELM_SIDECAR.md)。

> **实际使用 Sidecar 的用户 Helm Chart，无论主应用还是子应用，均建议显式声明 `w7panelArtifact.serviceAccountName`，且与 Pod / Job 实际账号一致。** 此字段不创建账号、不修改 Pod 账号；生成型 Chart 自动配置。共享子应用未声明账号时跳过资源输出，但不会关闭代理容器。主子应用组合及当前多子应用 Binding 重名限制见 [接入与账号特别说明](docs/artifacts/HELM_SIDECAR_INTEGRATION.md#主子应用接入与账号特别说明)。

## 修改制品为环境应用分类和原生应用类型

在 ZPK 服务所在环境中执行（`server` 为服务端可执行文件，不是独立上传 CLI）：

```sh
./server respo:set-environment-category --identifie=w7-phptool
```

命令使用服务当前配置的数据库，按标识查找制品，将原分类替换为“环境应用”，同时将最新版本的根 `manifest.yaml` 中 `application.type` 改为 `docker`（原生应用）。历史版本、子应用和其他配置保持原样，重复执行不会重写已经是原生应用的 manifest。

分类须存在于当前配置的制品市场中；分类保存失败时会恢复原 manifest，恢复失败会明确报错，数据库迁移期间禁止修改。需要指定服务配置时可附加 `--config-file /path/to/config.yaml`。类型修改沿用配置编辑器的 manifest 保存方式，不会自动发布 OCI、重新打包 Helm 或同步修改市场商品；要让安装包使用新类型，需再按原流程打包发布。

## 生成型制品的 Pod 资源

CPU 和内存使用 Kubernetes 1.34 的 PodLevelResources。Deployment、StatefulSet 在安装或升级时按每个应用的副本数均分 CPU、内存和带宽，DaemonSet 每个节点一份。自定义脚本使用所选容器资源。带有旧资源参数模板的生成型 Chart 在下载副本中更新，原归档不变。部署顺序及分组约定见[制品打包](docs/artifacts/APPLICATION_HELM_PACKAGING.md)。

生成型 Chart 的主子应用使用同一个 AppGroup。默认空间使用发布名，其他空间使用 `<namespace>.<release>`。工作负载、脚本与构建 Job、Service、Ingress、MicroApp、WasmPlugin 和 Site 使用同一分组规则。微应用的前端参数和站点引用也使用完整组名。Helm 操作继续使用发布名。

脚本生成普通 Job。手动脚本按应用配额调度，生命周期脚本保留同组标签并跳过业务配额。CronJob 的并发策略不适用于这些脚本。旧包需重新打包并更新应用，详见[脚本任务](docs/artifacts/APPLICATION_HELM_PACKAGING.md#45-shell-生命周期)。

## 已发布制品的 AppGroup 属性

升级前备份历史 AppGroup，先更新面板及 Webhook，确认自动迁移成功后再更新 ZPK。已有版本无需为键名转换重新发布。制品通过 `application.annotation` 声明扩展和运行配置，详见[应用打包规范](docs/artifacts/APPLICATION_HELM_PACKAGING.md)。

| 前缀 | 用法 |
| --- | --- |
| `w7panel.com/` | 面板维护分组、标识、类型及调度控制。制品声明的 `core-app` 和 `deny-delete` 分别对应系统应用和卸载保护，由面板写入同名 AppGroup 标签。例如 `application.type` 对应 AppGroup 的 `w7panel.com/addon-type` 标签。 |
| `addon.w7panel.com/` | `parent` 由面板解析为父组标签。`app-attribute` 与其他扩展由 ZPK 原样传递。 |
| `app.w7panel.com/` | 需要传入 Pod 模板的运行配置，例如 `inject-root-ca`。 |

AppGroup 的 `addon.w7panel.com/ticket`、`addon.w7panel.com/panel-install-url` 和 `addon.w7panel.com/notify-installed` 由面板维护。ZPK 按通用注解规则返回制品声明，面板生成 AppGroup 时忽略制品声明中的同名回调字段。安装接口的顶层 `ticket` 和回调参数保持不变。`w7panel.com/addon-record` 仍指向安装记录。

仅在读取 manifest 和动态下载已有 Helm 包时，将 ZPK 管理的历史 `w7.cc/` 键转换为最终键。读取上述两个开关时优先使用 `w7panel.com/`，其次是 `addon.w7panel.com/` 和 `w7.cc/`。显式关闭时不回退。安装响应只保留已启用的开关。布尔类型的注解值按面板要求转为字符串，完整导入保留原值。UI 和新模板只读最终键。任务来源使用 `w7panel.com/job-source`，工作负载运行配置选择、脚本标记、Ingress、MicroApp 和 WasmPlugin 的业务属性使用 `addon.w7panel.com/`。详见[制品与 Helm 打包](docs/artifacts/APPLICATION_HELM_PACKAGING.md)。

主面板和子面板升级时通过 `migrate-appgroup-metadata.sh` 自动迁移 AppGroup、MicroApp 以及已安装的 Higress 网关插件。Helm Release 历史记录按需备份后用 `--helm-releases` 单独迁移，默认只预览。面板会迁移工作负载的 `w7panel.com/deny-delete` 注解，保留业务 Pod 和 Pod 模板。旧模板产生的 Pod 由面板后端读取运行注解，节点驱逐页读取删除保护，均以新键为准。

## 制品市场菜单

当商品 ID 大于 0 且订单号非空时，仓库 `info` 接口会在根 Chart 下追加独立的 `charts/zpk-market`，保留主应用原有菜单。根 `Chart.yaml` 声明 `type: library` 时，动态打包跳过市场和资源售卖菜单，避免宿主引入模板库时重复渲染同名 MicroApp。`type: application` 或省略 `type` 时沿用原有菜单规则。

资源售卖菜单、旧版主子 Chart 元数据转换和市场菜单共用动态打包流程。未注册动态选项时直接使用原包。注册选项后，即使内容未改变，首次也会生成动态包，后续相同基础包和配置复用缓存。动态包与 `PackFormulaToHelmAndPack` 产物位于同一目录，文件名格式为 `{原文件名去扩展名}-{hash}.tgz`，空闲 24 小时后清理。

过渡期工作负载 Pod 保留新旧分组和应用标识标签，新亲和条件只匹配新键。存量 Pod 标签和 PVC 归属不做批量迁移。详见[打包约定](docs/artifacts/APPLICATION_HELM_PACKAGING.md)。

manifest 使用 `application.order` 声明 MicroApp 顺序。生成的 MicroApp 会将该值原样写入 `metadata.labels["w7panel.com/order"]`：主应用为 `0`，子应用在新建、导入或删除后按当前列表顺序重新编号为 `1...n`。ZPK Market 动态 MicroApp 固定使用 `9999`。打包过程不再根据 `platform.depends` 推导或改写顺序。

`market` 菜单默认只对 `founder` 显示，使用现有 MicroApp 字段，不新增 `external_services`、`roles`、`icon` 或 `key` 协议字段。

非网关插件制品的默认前端注入表包含 `reverse_dependent_apps: ${system.reverse_dependent_apps}`，值由面板根据 MicroApp 的反向依赖标签注入；每项包含 `appgroup`、`identifie`、`type`、`title`、`version`。

市场域名只写入 `backend_config[role=zpk-market].backend_url`，菜单 `do` 仅写入 `#/user-orders?...` 路由；应用详情页通过 Binding 名称选择同名运行配置。

市场前端地址通过环境变量 `DEPOT_MARKET_FRONTEND_URL` 配置，默认值为 `https://zm.w7.com`。

### 制品配置读取

同一个 `respo/info` 接口支持 `configuration_only=true`。基础信息和启动参数声明公开读取，收费、免费及私有仓库制品均不要求接入管理员先购买授权或取得 pull 权限；Seller 仅在解析、保存制品接入配置时使用。主子应用参数、必选状态、包内引用与域名分组和安装流程共用构造逻辑。

配置模式仅返回精简 `manifest`（应用标识、名称、once）、`goods_id`、`install_service_fee` 与 `install_formulas` 的配置声明，不返回源码、Helm、Web 包地址、卷、端口、完整 manifest 或安装 ticket。即使同时传入 `full_manifest`、`runtime_context` 或订单参数，也只返回配置声明。不带此参数的安装请求保留现有仓库/市场授权及下载边界。

### 安装授权 HTML 提示

制品 `respo/info` 通过查询参数 `notice_format=html` 协商 HTML 提示。只有主动声明支持的请求，其试用到期、未找到有效已购订单、VIP 未开通/等级不足/过期及退款处理中限制才返回 HTTP 403、`code: ZPK_HTML_NOTICE`。`error` 保留纯文本提示，`data` 提供 `title`、`html`、`reason`、`goods_id`、`order_sn`、`trial_expire_at`、`restriction` 和 `market_url`。

未携带该参数或参数值不是 `html` 时，试用到期仍返回原 HTTP 403 / `ZPK_TRIAL_EXPIRED` 及原消息、元数据，其他授权限制返回原 HTTP 500 / 数字错误码的纯文本错误（VIP 保留具体原因），不返回 HTML。绑定冲突始终保持原 HTTP 409。新面板后端在请求 ZPK 时添加能力参数；旧 ZPK 忽略未知参数，新面板继续处理原有响应。因此可先升级 ZPK 或先升级面板，不要求同步部署；前后端分开部署面板时应先更新支持 HTML 的前端，再更新声明能力的后端。

HTML 由 ZPK 生成并转义动态文案，按市场的 Hash 路由生成购买/续费入口 `/#/site-detail/{goods_id}`、VIP 入口 `/#/vip` 和退款订单入口 `/#/user-center/orders`，保留市场前端部署路径前缀；仅接受 HTTP(S) 且不含用户名密码的市场地址，无有效地址时不生成链接。面板使用已实现的白名单过滤及 Shadow DOM 内容弹框展示，无需为每种业务新增弹框。

市场返回独立授权错误码，SDK 仅在安装及升级校验的市场业务响应中按码识别，不匹配文案；网络、签名、解析及数据库异常不会被转成购买提示。正常返回的 `service_expire` 及可用历史版本规则保持不变，不因展示调整额外禁止安装。域名和应用标识绑定冲突继续返回 HTTP 409 及原结构化字段。

示例响应：

```json
{
  "code": "ZPK_HTML_NOTICE",
  "error": "该应用需要 VIP2，请先开通 VIP",
  "data": {
    "title": "需要开通 VIP",
    "reason": "vip_required",
    "html": "<p>该应用需要 VIP2，请先开通 VIP</p><a href=\"https://zm.w7.com/#/vip\">去购买 VIP</a>",
    "market_url": "https://zm.w7.com/#/vip"
  }
}
```

面板在安装阶段调用制品 `info` 时传入应用域名和规范化应用标识，ZPK 将二者写入加密 ticket。安装完成通知不再单独传递应用标识，ZPK 解票后再把 ticket 中的 `domain` 和 `app_identify` 传给制品市场订单核销接口。

订单安装或升级预检会返回已绑定的 `panel_url`、`panel_device_sn` 和 `app_identify`；校验失败时通过 `conflict_reason` 区分 `domain_mismatch`（域名不一致）和 `app_identify_exists`（已有应用标识绑定）。

绑定冲突使用 HTTP 409 返回结构化 `data`，其中包含 `conflict_reason`、原绑定 `domain`、`panel_url`、`panel_device_sn` 和 `app_identify`，供面板安装接口生成可操作的错误提示，并支持跳转原面板定位原应用。用户确认强制覆盖后可通过 `reinstall=true` 重新安装；该标记只允许非升级安装跳过旧绑定，升级仍严格校验应用标识。

网关插件 WasmPlugin 与配置 MicroApp 按 `metadata.labels["w7panel.com/group-name"]` 归组。生成型 Chart 和动态下载副本保留原有 `w7.cc/group-name`，MicroApp 类型同时写 `addon.w7panel.com/manifest-type` 和 `w7.cc/manifest-type`。

子应用导入会按选择的制品版本读取完整 manifest，并将附件来源纳入本地存储键，避免不同仓库中的同名同版本附件相互覆盖。子文件全部保存成功后才更新主 manifest；导入失败会恢复导入前的主 manifest。带 `from` 的子应用会通过原制品列表接口检查新版本，并支持在编辑页重新导入更新。

制品 `info` 接口会按市场分类设置汇总并返回 `support_cluster=all|main|sub|none`。分类查询的签名与市场请求共用 10 秒超时；超时时返回空值，由旧版面板兼容为不限制安装，其他接口或数据错误仍正常返回。


### 自定义弹框与安装冲突操作


按钮格式为 {"label":"按钮文案","type":"link","url":"完整 HTTP(S) 地址"} 或 {"label":"强制清除并安装","type":"reinstall"}。域名冲突仅展示绑定域名；应用绑定冲突提供原面板卸载链接，非升级时才下发重装动作。面板只执行预先支持的动作，重装必须有本地安装重试上下文、非采集模式且经过固定二次确认；不能用远程 HTML 执行脚本或任意请求。原面板链接复用 /app/apps?uninstallApp=应用标识，应用标识经 URL 编码，所有动态 HTML 内容转义。


退款处理中提示的“查看订单”链接携带 Hash 路由参数 `order_sn`，例如 `https://zm.w7.com/#/user-center/orders?order_sn=ORDER-123`，市场订单页据此筛选相关订单。订单号为空时保留订单列表入口。

提示操作全部包含在 data.html 中，不再使用 actions 字段。绑定冲突显示应用、订单及原绑定信息；域名冲突额外显示当前安装域名，空字段显示“未提供”。退款提示正文显示订单号，并通过“查看此订单”携带订单号跳转。面板过滤后为空的 HTML 统一使用纯文本提示兜底，不再保留旧试用到期或绑定冲突弹框。

市场安装/升级授权拒绝按数字业务码识别：40301 未找到有效订单，40302 未开通 VIP，40303 VIP 等级不足，40304 VIP 过期。不再匹配错误文案；未知码和旧市场纯文字错误保留原错误处理。应先升级市场再升级 ZPK，以维持完整 HTML 提示体验。

提示 HTML 可通过 `<div data-notice-footer>…</div>` 标记底部操作区；面板净化后将该区内容与统一“关闭”按钮并排展示，操作仍由 ZPK HTML 定义。不支持该标记的旧面板继续在正文显示，不改变链接和动作含义。

购买、开通/升级/续费 VIP、查看订单及前往原面板卸载的跳转入口统一使用蓝底白字按钮外观、文字居中且无下划线；链接保留原有新窗口跳转行为。

安装冲突底栏：“前往原面板卸载”使用蓝底白字按钮，“强制清除并安装”使用红底白字危险按钮，按钮之间保持 16px 间距，空间不足时换行。

## 仓库与 tag 批量删除

仓库列表支持多选删除，页面等待全部请求完成。删除仓库时，先删除远程全部 tag 对应的 manifest，全部成功后再删除本地仓库、tag 和仓库权限记录；远程部分成功不会回滚，失败保留仓库供重试。

版本列表通过 `POST /zpk/v2/api/repository/tags/batch-del` 一次提交 `{"id": 12, "tags": ["v1", "latest"]}`，沿用登录校验及仓库所有者 / 管理员权限。`tags` 必须为非空数组，最多 1000 项；返回 `data.deleted_tags` 和 `data.failed_tags`（每项包含 `tag`、`error`），部分失败也返回逐项结果，不能只凭 HTTP 成功认定全部删除成功。旧的单 tag 删除接口保留，删除失败现在会返回错误。

远程解析与删除各最多并发 4 个请求，删除前按 manifest digest 去重。保持 Registry 的 manifest 删除语义：同一 digest 的其他 tag 也可能同时消失；删除 manifest 不代表 blob 已完成垃圾回收。内部 `deleteRepositoryTags` 的 `tags=nil` 表示全删，显式空数组不删除，批量接口不会把空列表当作全删。

## 清空镜像

服务端命令 `registry:clear-images` 直接访问指定 Registry，删除指定 namespace
路径下所有可见镜像的全部 tag，包含子路径；`team` 不会匹配 `team-other`。
账号需具有 catalog、读取和删除权限，Registry 需开启删除支持。

```sh
# 密码也可以通过 --password 指定；环境变量可避免进入命令行参数。
export REGISTRY_USERNAME='admin'
read -rs 'REGISTRY_PASSWORD?Registry password: '
export REGISTRY_PASSWORD
./server registry:clear-images --registry 192.168.1.10:5000 --http --namespace team --dry-run
# 确认预览范围后，去掉 --dry-run 执行删除。
./server registry:clear-images --registry 192.168.1.10:5000 --http --namespace team
unset REGISTRY_PASSWORD
```

HTTPS 默认验证证书，自签名证书可用 `--ca /path/to/ca.pem`；
账号可用 `--username` 指定。`--timeout` 默认为 `1m`，用于单次请求（含分页枚举）。
沿用镜像版本列表的删除语义：tag 先解析为 digest，再删除 manifest，
同一 manifest 的多个 tag 会一起删除。远程删除全部成功后，在数据库事务中删除指定 namespace（含子路径）的 namespace、镜像记录及关联 tag、部署规则、部署日志和权限；仍被文档等其他资源类型使用的 namespace 及其授权会保留；namespace 和镜像沿用现有软删除约定，默认 namespace 禁止删除。不主动清理 blob，
磁盘空间回收仍由 Registry GC 负责。列出 tag、解析 tag 或删除 manifest 时明确返回不存在（404），会记录并跳过，不影响其他删除或后续数据库清理；权限、网络及其他错误仍按失败处理。其他枚举或解析失败时不开始删除，
删除阶段失败会继续处理其他项并返回错误，已成功删除的内容不会回滚。
`--dry-run` 同时列出数据库清理范围，不写入数据库。远程删除失败时不清理数据库；数据库事务失败时回滚数据库修改，但无法恢复已删除的远程 tag，可重试命令。
数据库为当前启动配置连接的 ZPK 数据库，必须与指定内网 Registry 对应。仅能处理账号可见的 tag，执行期间应停止对目标 namespace 的推送。
该命令仍经过服务端正常启动初始化流程，请使用合适的本地配置，避免误操作本地数据库。

共享 sidecar 资源时，w7panelArtifact.serviceAccountName 指定当前 Pod 账号；子应用只生成独立 RoleBinding/ClusterRoleBinding，引用父应用共享角色，不重复创建 Service 或角色。父子应用须使用相同的共享角色名称。

子应用导入支持 `once=true` 与 `once=false`，保留来源 manifest 的安装次数设置。候选接口 `/respo/selectable/list` 默认只返回单次安装应用（外部安装依赖规则不变）；子应用导入与更新检查通过 `install_only_once=false` 查询全部候选。远程仓库也需升级此接口，旧版仓库仍会过滤非单次安装应用。

### 2026-11-10 安装摘要端口

普通安装 info 的 `install_formulas[].ports` 返回各应用 `container-v2` 中普通容器的端口列表，字段结构为 Kubernetes ContainerPort，跳过初始化容器，按声明顺序排列；无端口返回空数组。面板可据此解析对应子应用的 `%PORT%`，不需要新增 manifest 请求。

## 镜像自动任务

镜像仓库支持按上传事件执行多阶段部署与镜像重构任务。工作流业务统一位于 `app/workflow`，执行时使用数据库快照和嵌入式模板生成内存 Helm Chart，复用既有规则表、规则日志表；entity 和 DAO 仍由 `common` 统一维护。配置、部署权限、数据库字段升级及验证方法见 [镜像自动任务模块说明](app/workflow/README.md)。

## 数据库结构自动补齐

非 debug 环境启动时，respo、registry 和 workflow Provider 对 SQLite、MySQL 均执行各自的结构补齐，不再跳过 MySQL。数据库切换禁写期间跳过自动结构变更；结构处理失败会阻止正常启动。此行为沿用各模块已有迁移方式，不需要额外执行迁移命令。


## 登录 JWT

ZPK 与独立文档服务均不保存服务端 Session。OIDC 登录返回的 `data.token` 为 JWT，分别通过 `X-Zpk-Token`、`X-Document-Token` 发送，沿用原接口与响应头，不使用 Cookie 或会话表。ZPK 仍根据 token 的用户 ID 查询现有用户表，未变更镜像 Registry 的 token 协议。

两边配置 `auth.token_ttl_seconds`，环境变量分别为 `ZPK_TOKEN_TTL_SECONDS`、`DOCUMENT_TOKEN_TTL_SECONDS`，默认 86400 秒。ZPK 在有效期后半段通过响应头续发 token；文档到期后使用宿主面板凭据重新登录。签名密钥从现有 AppSecret 按各自用途派生，同时校验 HS256、issuer、AppID audience 和时间字段，两个服务的登录 token 不能互换。

JWT 不包含面板 access token。制品前端对自有 ZPK origin/path 额外携带宿主 `X-W7Panel-Access-Token`，供后端代调文档；第三方和跳过认证的请求不携带这些凭据。调用制品创建、文档接口的其他客户端也需提供该面板凭据。

切换后旧 Session token 失效，需重新登录；不自动删除已有数据库中的历史会话表。无状态 token 在到期前无法单独撤销，轮换 AppSecret 会使旧 token 失效。文档 token 中的身份与角色在重新登录时更新。

## 旧制品文档与简介迁移

制品简介保存在制品表 `readme` 字段，文档由独立文档服务维护，不再读写 `shared` OCI。旧数据使用 `respo:migrate-documents` 一次性迁移，确认后使用 `respo:clean-shared-tags --dry-run` 预检查，再手动清理旧 tag。两个命令均支持 `--identifie` 限定制品；清理命令不删除本地源文件，也不执行 blob 垃圾回收。

运行条件、失败处理与命令示例见 [文档系统迁移说明](modules/document/README.md#一次性旧文档迁移)。

### 公共资源与权限

模块结构、鉴权原理与 SDK 使用见 [Registry 公共资源与权限说明](app/registry/README.md)。

镜像和文档库共用现有 `ims_registry_repository` 表，新增 `resource_type` 区分 `repository`、`document_library` 及其他业务类型；历史行默认属于 `repository`。所有者仍用 `user_id`，公开状态仍用 `visible_type`，不新增资源表或重复存储公开 actions、继承开关。同一 namespace/name 下的不同资源类型相互独立。用户的明确授权仍存于 `ims_registry_user_permission`。

| visible_type | 常量 | 含义 |
| --- | --- | --- |
| 1 | `VisibleTypePrivate` | 私有，公开 actions 为空 |
| 2 | `VisibleTypePublicWrite` | 公开读写，允许 `pull/push` |
| 3 | `VisibleTypeFollowNamespace` | 使用 namespace 的公开状态（namespace 本身不用此值） |
| 4 | `VisibleTypePublicRead` | 公开只读，允许 `pull` |

常量集中在 `app/registry/logic/common/visible_type.go`。公开状态与用户 actions 授权分开管理；切换公私不替换用户授权。用户精确授权、push 阻止 namespace 兜底、pull 继续允许 namespace 授权等规则沿用原实现。

`app/registry/http/controller/common` 与 `logic/common` 维护资源、命名空间及通用认证；镜像 webhook、OCI 复制、tag 与远程删除位于对应的 `repository` 目录，删除实现合入 `image_repository.go`。清理、迁移镜像的命令及其专属辅助逻辑集中在 `app/registry/command`。

开放接口均要求 App 签名：`/zpk/v2/openapi/resource/get,set,check,delete` 管理资源状态及验证；`/openapi/permission/add,delete,clear` 管理用户授权。资源 set 使用 `resource/type/value`、`user_id` 和 `visible_type`；已有资源不因改公私而更换所有者。旧通用授权 get/set 接口移除。`/zpk/v2/registry/auth` 保留 Docker Registry token 协议，按每个 scope 的实际资源类型验证，不再忽略非 repository 的 scope。

镜像页面通过 `/zpk/v2/api/resource/list`、`/resource/info`、`/resource/create` 查询或创建资源，必须传 `resource_type: repository`。镜像编辑里的远程 OCI 复制和 tag/删除操作仍使用专属接口。需要配套更新 ZPK 前端、后端及文档服务；本次不改外部面板仓库。

### 制品仓库公私权限与安装

制品统一通过 Permission SDK 查询、设置和校验对应 OCI 资源，并维护用户授权。基础信息弹窗分别调用 `/respo/permission/get` 和 `/respo/permission/set`。新制品默认公有读，保留所有者 `pull/push` 授权，OCI 命名空间默认 `app`。资源状态、命名空间与用户授权统一使用 `setting.permission.server_url`（`PERMISSION_SERVER_URL`），默认请求本机 ZPK。远程权限与制品元数据不共享数据库事务，失败可重试。

普通仓库安装的 `info` 保留源站管理员豁免。没有 Bearer token 或其值为空时，ZPK 按源站用户或匿名身份检查 `pull` 权限。携带非空 Bearer token 时，ZPK 先检查匿名 `pull` 权限。公开制品直接放行，兼容旧面板附带的控制台凭据。未确认公开时，由 Registry 校验该 token，不使用源站用户的私有授权。收到 `401` 和 `WWW-Authenticate: Bearer` 后，客户端可向 `/zpk/v2/registry/auth` 申请 token 并重试。面板安装页可选择匹配仓库地址和命名空间的镜像仓库 Secret，或输入源仓库账号密码。

市场后台审核 / 测试安装使用带临时 token 的链接，由市场校验应用标识和有效期；普通购买用户携带订单号，由市场校验安装 / 升级资格及绑定。两者均走既有市场验证，订单号本身不授予权限；发布市场商品不再按价格覆盖本地仓库公私状态。权限统一在 `info` 校验，下载接口沿用原有地址和 token 流程，不另加下载签名或有效期；取得下载地址后可以直接下载。

旧实例升级时，在备份后执行 `respo:migrate-namespace`（可用 `--identifie` 限定制品）：命令直接操作数据库，先按数据库版本 ID 倒序复制每个制品的全部 OCI 版本，最后统一迁移旧 `zpk_oci` 仓库的公私状态、逐仓库用户授权并补齐所有者的 `pull/push` 权限。没有 OCI 数据的版本跳过。已有 `app` 版本和权限设置不覆盖，源版本、源授权保留，不复制旧 namespace 的全量用户授权。

新建、发布、读取与鉴权统一使用 `app`。运行时不再从 `zpk_oci` 读取或补齐版本，历史数据全部通过迁移命令复制。复制不会触发重新发布或清理编辑文件。迁移命令应在切换流量前执行；OCI 与数据库不共享事务，失败可重试，不删除源仓库。

制品 namespace 迁移复用 GetDefaultRemoteOci 和配置的仓库账号密码，按 Registry challenge 走标准 token 认证。单个 OCI 版本迁移失败时记录错误并继续处理其他项，最后汇总失败数并返回非零退出码；权限按每批最多 100 个制品独立事务提交，某批失败时仅回滚该批并返回错误，已提交批次保留；可重试，已存在的目标版本不覆盖。资源列表沿用 setting.registry.list_ignore_namespaces 配置过滤，默认排除项包含 app、zpk_oci、app_doc 及配置的制品 namespace，不影响这些资源的实际鉴权和使用。

命令先复制所有制品的全部 OCI 版本，再集中迁移资源及权限，按每批最多 100 个制品整理资源及授权，批内按每次最多 100 条批量写入，每批独立提交，网络复制期间不持有权限事务。开始复制前记录目标资源是否已存在：已有目标保留公私和所有者；复制回调新建的目标在最后按旧资源恢复公私及制品所有者。复制期间 Registry 回调仍可能写入自身的仓库和 tag 记录。

权限迁移遇到 SQLite `SQLITE_BUSY` / `SQLITE_LOCKED` 时，会回滚并重试当前批次事务，最多尝试 5 次，间隔依次为 200、400、600、800 毫秒；等待可随命令取消而结束。其他错误不重试，持续锁定时仅回滚当前批次并停止命令，前面已提交的批次保留；可重复执行命令，已有版本和授权不重复创建，已有目标公私及所有者保留。该策略仅用于迁移命令，不修改全局数据库配置。

### 应用资源售卖菜单

ZPK 在安装 info 请求中通过动态 Helm 配置附加仅 founder 可见的“资源售卖”菜单，使用 `app:w7panel-seller?namespace=default#/artifact-config` 借用 default 命名空间下 Seller 的页面，需配套支持该参数格式的面板前端。`#` 前的 namespace 指定目标 MicroApp，`#` 后的 artifactURL、title 仍为 Seller 页面参数。来源使用当前仓库的制品 info 地址，不携带安装订单、token 或运行参数。主应用原有菜单保持，子应用不重复添加；主应用标识严格匹配 `w7panel-seller` 时不附加该入口。仅本地 manifest 打包而无仓库制品来源时不附加。基础 Helm 包保持不变，菜单及来源参与动态包缓存键；更新 ZPK 后再次请求安装 info 会生成新菜单对应的动态包，已有实例需升级安装才能更新菜单。default 下 Seller 未安装或无权访问时由面板借用菜单错误页提示，不回退到来源应用命名空间。

### 生成型制品的集群特权

开启 `clusterPrivileges` 后，主子应用共用安装命名空间中的受限 ServiceAccount。生成的 Role 允许读取、更新和补丁修改 apps 工作负载与 Pod，禁止创建和删除它们，也不授予 Namespace 管理权。根 Chart 随账号创建独立的 ValidatingAdmissionPolicy 和 Binding，按命名空间与账号名生成资源名。Kubernetes 1.30+ 的原生准入插件对带 `w7panel.com/restrict-resources=true` 的账号保护 CPU、内存、GPU 和带宽。安装身份需能管理这两种集群级资源，运行时不依赖面板 Webhook。自带 Helm Chart 继续自行管理授权。
