# jstacktool

读取与分析 `jstack`（Full thread dump）文件的命令行工具。仅用 Go 标准库，可静态编译成单个 Linux 二进制；既能一次性跑子命令，也能进入交互菜单反复切换文件、逐项分析。

## 构建

```bash
cd src_go
go build -o ../jstacktool .
```

仓库根目录已带一份预编译好的 `jstacktool`（Linux x86-64）。

Go 版本要求见 `src_go/go.mod`：`go 1.24`。

## 用法

```bash
jstacktool [文件...] [-c 命令] [参数...]
```

不带文件参数时，自动把当前目录下的 `.log` / `.txt` / `.out` 当作候选 dump。
不带 `-c` 时进入交互菜单；带 `-c` 时执行单条命令后退出（适合脚本化）。

### 选项

| 选项 | 说明 |
| --- | --- |
| `--biz-pkg 正则` | 业务包前缀，默认 `com\.` |
| `--biz-max N` | `biz` 每行最多列几个线程名，默认 3（也可用环境变量 `BIZMAX`） |
| `-h`, `--help` | 帮助 |

### 子命令（`-c`）

| 命令 | 说明 |
| --- | --- |
| `summary` | 概览：快照份数 / 线程总数 / 状态明细 / 锁计数 / 死锁有无 |
| `types` | 线程类型分组统计（去掉尾部编号归一化，含 RUNNABLE 数） |
| `states` | 线程状态分布 + JVM 头行状态词 |
| `list [名字正则]` | 列出全部线程 |
| `slow [N] [cpu\|elapsed] [正则]` | 慢线程 Top N，默认按 cpu |
| `busy [名字正则]` | 栈顶非 park/sleep 的线程（默认过滤 `http-nio`） |
| `stacks [名字正则] [N] [深度]` | 调用栈签名合并计数，找共性瓶颈 |
| `locks` | 锁持有 / 等待关系 |
| `deadlock` | 死锁段落原文 |
| `objmap [地址正则]` | 对象地址 → 持有者 / 等待者 + 业务调用点 |
| `biz [名字正则]` | 业务代码帧命中统计（每行附出现该帧的线程名） |
| `detail <ID\|名字正则>` | 完整栈（含锁、nid 十进制，便于对照 `top -H`） |
| `search <正则>` | 全文搜索（带行号） |

示例：

```bash
jstacktool jstack.log -c summary
jstacktool jstack.log -c slow 20 cpu 'http-nio'
jstacktool a.log b.log -c objmap e5d54250
BIZMAX=8 jstacktool jstack.log -c biz
```

### 交互菜单

直接 `jstacktool jstack.log` 进入。数字对应命令：

```
1) summary   2) types     3) states    4) list      5) slow      6) busy     7) stacks
8) locks     9) deadlock  10) detail   11) search   12) biz      16) objmap
13) 选文件   14) less 原文件   15) 改业务包前缀   0) 退出
```

也可以直接在 `命令>` 提示符后敲子命令名和参数。

## 代码结构（`src_go/`）

| 文件 | 内容 |
| --- | --- |
| `main.go` | 参数解析、`autoDetect`、`load`、`dispatch`、`usage` |
| `parse.go` | jstack 文本 → `thread` 结构（头行字段、栈帧、锁行）、时间单位换算、线程名归一化 |
| `commands.go` | 各子命令实现 + 交互菜单 |
| `objmap.go` | 按对象地址聚合锁关系，识别 JDK/第三方包以提取业务调用点 |
| `app.go` | 会话状态：候选文件列表、当前文件、业务包前缀 |
| `tty.go` | 颜色（仅 stdout 为终端时启用）、`less` 分页器接管 |

## 解析约定

- 线程块以 `"名字"` 开头的行界定，遇空行或下一个线程头结束。
- 状态优先取 `java.lang.Thread.State:`，缺失时退回头行的 JVM 状态词（`runnable` / `blocked` / `waiting on condition` 等）。
- `cpu=` 支持 ns/us/ms/s，统一换算为毫秒；`elapsed=` 按秒。
- 锁：`- locked` 计入持有（排除 `- locked ownable`）；`waiting to lock` 计入监视器竞争；`parking to wait for` / `- waiting on` 计入条件队列——后者没有持有者，只说明"都在等同一个条件队列"。
