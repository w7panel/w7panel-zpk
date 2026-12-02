# 测试目录迁移验证（2026-12-02）

迁移保留全部 142 个 Go 测试文件：根 `tests/go/_packages/` 137 个，`modules/document/tests/go/_packages/` 5 个；另保留主 UI 20 个测试文件、文档 UI 1 个测试文件及 2 个 Helm 测试 Hook。

验证命令与结果：

- `python3 tests/run.py ui`：主 UI 145 项、文档 UI 5 项全部通过。修正两处旧夹具：补充启动参数测试的 `form.ingress`，以及文档组件测试的 `$emit` mock；保留原业务断言。
- `python3 tests/run.py go --module root -- ./common/function -count=1`：通过，证实包内私有函数测试在迁移后实际执行。
- `python3 tests/run.py go --module root -- ./modules/document/... -count=1`：通过。
- `python3 tests/run.py go`：未全部通过。root 多数包通过，现有代码和测试有以下不匹配；tradition-plugin 完成但当前无测试文件。

全量 Go 检查的失败点：

- registry command：测试仍按旧签名向 `migrationRetry` 传回调，无法编译。
- zpk-market SDK：测试引用当前已不存在的 `PublishGoods`、`PublishGoodsInfo`、`GoodsLabels` 等接口，无法编译。
- respo logic：发布测试缺少文档 SDK 初始化，触发空指针。
- Helm：无效 values 路径未拒绝；服务 Chart 缺少 `w7panel.podAnnotations` helper，渲染失败。
- goods：免费商品仓库可见性预期与实现不一致。
- OIDC：同名用户 ID 复用预期与实现不一致。
- CLI：依赖的 checksum 缺失，测试初始化失败；没有为目录迁移修改依赖或业务代码。

这些失败对应的 Go 用例保留原内容与断言，未通过删除或跳过制造通过。源码副本保留原包布局和相对路径。此次不运行真实服务、不操作真实数据库、不安装集群应用、不部署或发布。
