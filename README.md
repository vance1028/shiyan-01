# shiyan

在线实验分析服务(A/B 实验的读多写少后端)。

`shiyan` 把实验的每日计数读进来,算出每个实验组相对对照组的转化率、提升幅度、置信判定、
流量分配是否与配置一致(SRM)、护栏指标有没有变坏,最后给出"赢 / 输 / 无差异 / 不予判定"
的结论。没有前端、没有子命令:进程起来就是一个 HTTP 服务。

## 口径:整数与精确有理数,不用浮点

这是全项目最要紧的一条约定。

- **比率一律是"万分之几"的整数**。1234 表示 12.34%,`num.Text` 负责印成两位小数。
- **除法一律四舍五入(远离零)**,由 `num.Div` 独家承担。截断会让每个比率都朝零偏一点,
  而这么小的偏差恰恰能通过评审,然后决定一个实验的成败。
- **分母可能为零是常事**(没人落进去的分层),所以每个除法都写明了分母为零时给什么:0,
  不是失败。
- **检验统计量从不求值成浮点数**。"这个差异大不大"由平方形式交叉相乘、用整数比出来:
  记实验组事件数 a、样本数 n1,对照组 b、n2,N=n1+n2,S=a+b,则

      z² = (a·n2 − b·n1)² · N / (n1 · n2 · S · (N − S))

  与阈值 1.96²=3.8416 的比较就是一次整数交叉相乘。乘积很快超出机器字长,所以用
  `math/big` 做,既精确又不溢出。**因此同一份数字在任何机器、任何架构上给出同一个结论。**
- **平方会把方向丢掉**:(−3)² 和 3² 是同一个数,所以"差异够大"和"实验组赢了"是两个问题。
  方向必须另外从计数里读(`analysis.SignOfDifference` 用交叉积比 a·n2 与 b·n1),
  而且必须在把结果叫做"赢"之前读。

## 结构

```
cmd/shiyan/main.go     入口:载入数据集、预热派生表、监听 :55317
internal/errs/         失败与它的类别(类别决定 HTTP 状态)
internal/num/          全部算术:万分比、四舍五入、滚动均值
internal/model/        实体:实验、实验组、指标、每日计数、分层
internal/store/        内存存储,读出去的都是副本
internal/analysis/     每组汇总、提升幅度、置信判定、SRM
internal/decide/       结论与不予判定的理由(检查点、样本量、SRM、护栏)
internal/agg/          派生表:每日序列、分层切片,以及后台重建
internal/httpapi/      HTTP 处理器与状态映射
internal/seed/         内置数据集
```

依赖方向是 `errs/num <- model <- store <- analysis/decide <- agg <- httpapi <- cmd`。
零第三方依赖,只用标准库。

## 运行

```bash
go run ./cmd/shiyan          # 默认 :55317
PORT=8080 go run ./cmd/shiyan
curl http://localhost:55317/healthz
```

## 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 存活探针 |
| GET | `/api/codes` | 失败类别与 HTTP 状态的对应表 |
| GET | `/api/metrics` | 指标清单 |
| GET | `/api/overview` | 每个实验一行的概览 |
| GET | `/api/experiments` | 实验清单 |
| GET | `/api/experiments/{id}` | 单个实验 |
| GET | `/api/experiments/{id}/daily` | 每日序列(`?metric=` `?variant=`) |
| GET | `/api/experiments/{id}/segments` | 分层切片,以及切片是否与总量对得上 |
| GET | `/api/experiments/{id}/analysis` | 某一天的结论(`?day=`,默认最后一天) |
| GET | `/api/experiments/{id}/srm` | 流量分配是否与配置一致 |
| GET | `/api/experiments/{id}/table` | 缓存里的派生表(带 generation 与已完成重建次数) |
| POST | `/api/experiments/{id}/days` | 补录一天的计数,并请求重建派生表 |
| POST | `/api/experiments/{id}/stop` | 停止实验 |

失败按类别映射状态:`NOT_FOUND` 404、`BAD_REQUEST` 400、`CONFLICT` 409、
`UNPROCESSABLE` 422、其余 500。

## 判定规则

- **只在登记过的检查点上读**。在别的日子读就是 peeking,而 peeking 会让"看起来显著"
  失去意义,所以那样的请求照样作答,但结论是"不予判定"并写明理由。
- **样本量不足**、**流量分配与配置不符**、**护栏指标变坏**都会让结论变成"不予判定",
  理由逐条列出。
- 差异够大且方向与指标期望一致 → 赢;够大但方向相反 → 输;不够大 → 无差异。
- 护栏指标只看有没有朝坏的方向走过容差,不看它涨了多少有没有"显著"。

## 派生表与后台重建

每日序列与分层切片是派生数据,重建有一定开销,所以不在请求里做:写入接口记下数据后
把重建交给后台。重建还有一小段 `agg.Debounce`(40ms)的合并等待,让连续几次写入只触发一
次重建。**重建的生命周期属于服务而不属于那个请求**——请求的 context 只用来传递它携带的
东西,取消信号先被 `context.WithoutCancel` 摘掉再加上重建自己的超时。否则合并等待还没走
完,响应一写出去重建就被取消,而它本该刷新的表会继续用写入之前的数字作答,并且没有任何
地方报错(被取消的构建不是出错的构建)。

因此写完之后要读派生表,先等重建落地:`/api/experiments/{id}/table` 里的
`rebuilds_completed` 会加一,`generation` 会跟上 `store_generation`。

## 内置数据集

三个实验,起始日与每日计数都写死,所以每块板子在任何机器上印出同样的数字:

| 实验 | 说明 | 结论 |
| --- | --- | --- |
| `exp-checkout` | 新版收银台,两组各 42000 样本 | 转化率 10.00% → 9.50%,差异大到可信,**方向朝下 → 输** |
| `exp-search` | 搜索排序 v3,三组各 28000 样本 | `search-a` 12.00% → 15.00% **赢**;`search-b` 12.20% 差异太小 → 无差异 |
| `exp-price` | 定价文案,流量 14000 : 18200 | 与配置的对半分严重不符,且崩溃率 1.00% → 1.50% 越过容差 → **两条理由不予判定** |

`exp-checkout` 是整个数据集的重点:它是"差异够大"与"实验组赢了"分道扬镳的那一例。
每日计数逐日不同,所以七日滚动均值是有内容可看的。

## 本地检查

```bash
gofmt -l .
go vet ./...
go test ./... -count=1
```

## 容器

```bash
docker build --target verify -t shiyan-verify .   # 在编译镜像内跑 gofmt、vet 与 test
docker build --target runtime -t shiyan .
docker run --rm -p 55317:55317 shiyan
```

运行阶段是 `scratch`,只装一个静态二进制,以 `65532:65532` 运行,`EXPOSE 55317`。
