# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

结论反了：新版收银台把下单转化率从 10.00% 打到 9.50%，GET /api/experiments/exp-checkout/analysis 却给出 verdict: "win"。帮我修掉。

响应里其他字段都是对的，这才是奇怪的地方：

1. abs_lift_per_10k 是 -50（跌了 50 个万分点），rel_lift_per_10k 是 -500；
2. direction 是 "down"；
3. large 是 true——这个量级本身确实可信，两组各 42000 样本；
4. 可是 significant 是 true，于是 verdict 成了 win；
5. ?day=7 也一样：还是 win；
6. 真正赢的那个实验（exp-search 的 search-a，12.00% → 15.00%）照旧是 win；
7. 差异太小的 search-b（12.20%）照旧是 flat；
8. 崩溃率这种「期望往下走」的指标反了也一样被算成显著——崩溃率升高的实验组也能拿到 significant: true；
9. 流量分配不符或护栏越界的实验照旧 blocked，不予判定那套理由一条不少；
10. gofmt、go build 与 go vet 都一声不响。

复现：GET /api/experiments/exp-checkout/analysis。

期望行为：
- 差异大且方向与指标期望一致 → win；大但方向相反 → loss；不够大 → flat；
- exp-checkout 的 checkout-treat 在第 14 天必须是 loss，significant 必须是 false；
- 对称的一涨一跌必须量级相同而结论相反（这是本题的要害：量级是个平方，认不出方向）；
- 期望往下走的指标（崩溃率、慢查询率）由降低者获胜，升高者不获胜；
- 方向要从计数里读，不能从四舍五入后的比率读：两组比率舍成一样时方向仍要算得出来；
- 相等、样本为空、差异太小这些既有行为不许变；
- 不予判定的那套理由（检查点、样本量、SRM、护栏）不许变。

仓库里已有覆盖这个行为的测试。修完请保证 go test ./... -count=1 全绿。

## 含 Bug 版本

- 仓库：vance1028/shiyan-01
- 仓库地址：https://github.com/vance1028/shiyan-01.git
- parent SHA：20d0f5b90ecbb9551269eae1c31191853883a671

## 复现步骤

```bash
git clone -- https://github.com/vance1028/shiyan-01.git bug-repro
cd bug-repro
git checkout --detach 20d0f5b90ecbb9551269eae1c31191853883a671
go test ./internal/analysis/ -run TestSign -count=1 -v
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/analysis/ -run TestSign -count=1 -v
=== RUN   TestSignALargeDropIsNotAWin
    sign_behavior_test.go:51: a large difference in the wrong direction is not a significant win: {Treatment:{VariantID:treat Name:treat Control:false Units:42000 Events:3990 RatePer10k:950} Control:{VariantID:control Name:control Control:true Units:42000 Events:4200 RatePer10k:1000} AbsLiftPer10k:-50 RelLiftPer10k:-500 Direction:down Large:true Significant:true}
--- FAIL: TestSignALargeDropIsNotAWin (0.00s)
=== RUN   TestSignAWinAndALossOfTheSameSizeAreTheSameMagnitude
    sign_behavior_test.go:74: the loss must not be significant: {Treatment:{VariantID:worse Name:worse Control:false Units:42000 Events:3990 RatePer10k:950} Control:{VariantID:control Name:control Control:true Units:42000 Events:4200 RatePer10k:1000} AbsLiftPer10k:-50 RelLiftPer10k:-500 Direction:down Large:true Significant:true}
--- FAIL: TestSignAWinAndALossOfTheSameSizeAreTheSameMagnitude (0.00s)
=== RUN   TestSignFollowsTheMetricsOwnDirection
    sign_behavior_test.go:95: raising a metric that should go down is not a win: {Treatment:{VariantID:higher Name:higher Control:false Units:42000 Events:4410 RatePer10k:1050} Control:{VariantID:control Name:control Control:true Units:42000 Events:4200 RatePer10k:1000} AbsLiftPer10k:50 RelLiftPer10k:500 Direction:up Large:true Significant:true}
--- FAIL: TestSignFollowsTheMetricsOwnDirection (0.00s)
=== RUN   TestSignOfDifferenceReadsTheCountsNotTheRoundedRates
--- PASS: TestSignOfDifferenceReadsTheCountsNotTheRoundedRates (0.00s)
=== RUN   TestSignOfAnEqualPairIsFlat
--- PASS: TestSignOfAnEqualPairIsFlat (0.00s)
=== RUN   TestSignASmallDifferenceIsNeverSignificant
--- PASS: TestSignASmallDifferenceIsNeverSignificant (0.00s)
=== RUN   TestSignWithNoTrafficIsNotLarge
--- PASS: TestSignWithNoTrafficIsNotLarge (0.00s)
FAIL
FAIL	shiyan/internal/analysis	0.002s
FAIL

```

stderr：

```text
warning: internal/analysis/sign_behavior_test.go has type 100755, expected 100644
warning: internal/analysis/sign_behavior_test.go has type 100755, expected 100644

```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/analysis/ -run TestSign -count=1 -v
=== RUN   TestSignALargeDropIsNotAWin
    sign_behavior_test.go:51: a large difference in the wrong direction is not a significant win: {Treatment:{VariantID:treat Name:treat Control:false Units:42000 Events:3990 RatePer10k:950} Control:{VariantID:control Name:control Control:true Units:42000 Events:4200 RatePer10k:1000} AbsLiftPer10k:-50 RelLiftPer10k:-500 Direction:down Large:true Significant:true}
--- FAIL: TestSignALargeDropIsNotAWin (0.01s)
=== RUN   TestSignAWinAndALossOfTheSameSizeAreTheSameMagnitude
    sign_behavior_test.go:74: the loss must not be significant: {Treatment:{VariantID:worse Name:worse Control:false Units:42000 Events:3990 RatePer10k:950} Control:{VariantID:control Name:control Control:true Units:42000 Events:4200 RatePer10k:1000} AbsLiftPer10k:-50 RelLiftPer10k:-500 Direction:down Large:true Significant:true}
--- FAIL: TestSignAWinAndALossOfTheSameSizeAreTheSameMagnitude (0.00s)
=== RUN   TestSignFollowsTheMetricsOwnDirection
    sign_behavior_test.go:95: raising a metric that should go down is not a win: {Treatment:{VariantID:higher Name:higher Control:false Units:42000 Events:4410 RatePer10k:1050} Control:{VariantID:control Name:control Control:true Units:42000 Events:4200 RatePer10k:1000} AbsLiftPer10k:50 RelLiftPer10k:500 Direction:up Large:true Significant:true}
--- FAIL: TestSignFollowsTheMetricsOwnDirection (0.00s)
=== RUN   TestSignOfDifferenceReadsTheCountsNotTheRoundedRates
--- PASS: TestSignOfDifferenceReadsTheCountsNotTheRoundedRates (0.00s)
=== RUN   TestSignOfAnEqualPairIsFlat
--- PASS: TestSignOfAnEqualPairIsFlat (0.00s)
=== RUN   TestSignASmallDifferenceIsNeverSignificant
--- PASS: TestSignASmallDifferenceIsNeverSignificant (0.00s)
=== RUN   TestSignWithNoTrafficIsNotLarge
--- PASS: TestSignWithNoTrafficIsNotLarge (0.00s)
FAIL
FAIL	shiyan/internal/analysis	0.169s
FAIL

```

stderr：

```text
warning: internal/analysis/sign_behavior_test.go has type 100755, expected 100644
warning: internal/analysis/sign_behavior_test.go has type 100755, expected 100644

```

## 通过条件

通过标准：
1. 定向复现命令在修复后全部通过：go test ./internal/analysis/ -run TestSign -count=1 -v
2. 全量回归通过：go test -timeout=120s ./... -count=1
3. gofmt -l . 无输出，go build ./... 与 go vet ./... 均通过
4. 仓库自带 Dockerfile 的 docker build --target verify 通过（verify 阶段在编译镜像内跑 gofmt / vet / test），--target runtime 仍可构建，容器起来后 GET /healthz 为 200 且 GET /api/experiments/exp-checkout/analysis 的 verdict 为 loss
5. 断言的是公开行为：大幅下跌不是 win、对称的一涨一跌量级相同而结论相反、指标自身的期望方向被尊重、方向从计数而非四舍五入后的比率读出、相等与空样本与太小的差异不变
6. 不得通过修改或跳过测试、放宽断言使结果变绿
7. 不得靠「把 Large 改成带符号的量」绕过：统计量是平方形式交叉相乘才得以用整数精确比较，改成带符号就要重新引入浮点或牺牲精确性；同包用例断言的正是「量级相同、结论相反」
8. 不得在 decide 层打补丁（例如看 abs_lift 的正负再改判）：同包用例直接对 analysis.Compare 断言，且护栏判定也要靠同一个比较结果
