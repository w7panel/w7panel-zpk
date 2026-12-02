# 传统应用插件测试

本项目当前没有 Go 测试用例。新增用例放在 `go/_packages/`，其下目录相对于本项目根目录，不在业务目录添加 `_test.go`。

从仓库根目录运行：

```sh
python3 tests/run.py go --module tradition-plugin -- ./... -count=1
```

也可在本项目执行 `make test`。完整约定见 [根测试指引](../../../tests/README.md)。
