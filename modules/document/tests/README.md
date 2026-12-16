# 文档模块测试

Go 用例集中在 `go/_packages/`，目录结构相对于 `modules/document/`；该模块属于仓库根 Go module。

从仓库根目录运行：

```sh
python3 tests/run.py go --module root -- ./modules/document/... -count=1
```

也可在文档模块执行 `make test`。前端用例放在 `../ui/tests/`，在 `../ui/` 执行 `npm test`。

完整目录与运行约定见 [根测试指引](../../../tests/README.md)。
