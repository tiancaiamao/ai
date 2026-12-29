# TA 覆盖率

在仓库根目录运行 `make -C 6 coverage-ta`。该命令使用 lock 钉住的 TinyActor，串行编译并运行 `tests/*_test.ta`（包括 `scenarios_test.ta`），编译器 actor 堆设为 1 GiB。需要 Python 3 和 `timeout` / `gtimeout`。可用 `TESTS=tests/config_test.ta` 只运行指定测试。

每次运行新建 `6/build/coverage-ta.<随机后缀>/`，其中 `report.txt` 是所有所选镜像合并结果；存在场景测试时，`scenarios.txt` 和 `unit.txt` 分别给出场景与其余测试的结果。`raw/` 保留每个镜像独立的 map 和 dump；测试、编译或 dump 缺失会失败，不作为零覆盖处理。

报告仅统计已插桩镜像中 `6/src/` 与 `6/modules/` 的函数入口和语句/匹配分支计数点，按源码位置及函数名合并；`src/main.ta` 作为入口与导入模块时的编译器前缀会归一化。不含测试和 TinyActor 依赖。函数入口无源代码行号（标为 0）；语句计数点不是源码行数，分母是进入这些镜像的点，不是全仓库源码。未进入任何镜像的文件单独列出，不能当作已测或计入分母。类型定义通常不会生成运行时代码。

这是 TA 测试及假 LLM 场景的覆盖率，不包括独立 `bin/ai` 进程、task worker 子进程、离线 smoke、ACP shell 测试或真实模型 E2E；非正常退出的进程也不能可靠生成 dump。各报告分母随各自导入图变化，百分比不能直接互相比较；报告中的 `MISS` 可定位未执行的计数点。
