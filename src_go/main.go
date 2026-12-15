// jstacktool — 读取与分析 jstack（Full thread dump）文件的 CLI + 交互菜单工具。
// 仅用 Go 标准库，可静态编译为单个 Linux 二进制。
package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func main() {
	var files []string
	var cmd string
	var args []string
	bizPkg := `com\.` // 业务包前缀（用于 biz / 业务帧统计）

	raw := os.Args[1:]
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case "-h", "--help":
			usage()
			return
		case "--biz-pkg":
			if i+1 < len(raw) {
				bizPkg = raw[i+1]
				i++
			}
		case "--biz-max":
			if i+1 < len(raw) {
				if n, err := strconv.Atoi(raw[i+1]); err == nil && n > 0 {
					bizMax = n
				}
				i++
			}
		case "-c":
			if i+1 < len(raw) {
				cmd = raw[i+1]
				args = raw[i+2:]
				i = len(raw) // 结束解析：-c 之后的都算子命令参数
			}
		default:
			files = append(files, raw[i])
		}
	}

	if len(files) == 0 {
		files = autoDetect(".")
	}
	var valid []string
	for _, f := range files {
		if _, err := os.Stat(f); err != nil {
			fmt.Fprintf(os.Stderr, "文件不存在: %s\n", f)
			os.Exit(1)
		}
		valid = append(valid, f)
	}
	if len(valid) == 0 {
		fmt.Fprintln(os.Stderr, "未指定 dump 文件")
		usage()
		os.Exit(1)
	}

	if v := os.Getenv("BIZMAX"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			bizMax = n
		}
	}
	app := &app{bizPkg: bizPkg, files: valid, cur: valid[0]}
	if cmd != "" {
		os.Exit(app.dispatch(cmd, args))
	}
	app.menu()
}

func usage() {
	fmt.Print(`jstacktool — jstack 线程转储分析工具

用法: jstacktool [文件...] [-c 命令] [参数...]

命令(-c):
  summary                       概览：总数/状态明细/锁计数/死锁
  types                         线程类型分组统计（含 RUNNABLE 数）
  states                        线程状态分布 + JVM 头行状态词
  list [名字正则]                列出全部线程
  slow [N] [cpu|elapsed] [正则]  慢线程 Top N，默认按 cpu
  busy [名字正则]                栈顶非 park/sleep 的线程（默认 http-nio）
  stacks [名字正则] [N] [深度]    调用栈签名合并计数
  locks                         锁持有 / 等待关系
  deadlock                      死锁段落原文
  objmap [地址正则]             对象地址 -> 持有者/等待者 + 业务调用点
  biz [名字正则]                业务代码帧命中统计（每行附出现该帧的线程名）
  detail <ID|名字正则>           完整栈（含锁、nid 十进制）
  search <正则>                  全文搜索（带行号）

选项:
  --biz-pkg 正则     业务包前缀，默认 'com\.'
  --biz-max N        biz 每行最多列几个线程名，默认 3（也可用环境变量 BIZMAX）
  -h, --help         本帮助
`)
}

// autoDetect 在当前目录找 .log/.txt/.out 当作候选 dump。
func autoDetect(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".log", ".txt", ".out":
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// load 读取并解析当前文件。
func (a *app) load() ([]*thread, []string, error) {
	f, err := os.Open(a.cur)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 8*1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		return nil, nil, err
	}
	return parseDump(lines), lines, nil
}

func (a *app) dispatch(c string, args []string) int {
	ts, lines, err := a.load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	switch c {
	case "summary":
		a.summary(ts, lines)
	case "types", "type":
		a.types(ts)
	case "states", "state":
		a.states(ts)
	case "list":
		a.list(ts, argAt(args, 0, ""))
	case "slow":
		a.slow(ts, argAt(args, 0, "10"), argAt(args, 1, "cpu"), argAt(args, 2, ""))
	case "busy":
		a.busy(ts, argAt(args, 0, "http-nio"))
	case "stacks", "sig":
		a.stacks(ts, argAt(args, 0, ""), argAt(args, 1, "20"), argAt(args, 2, "6"))
	case "locks":
		a.locks(ts, lines)
	case "deadlock":
		a.deadlock(lines)
	case "biz":
		a.biz(ts, argAt(args, 0, ""))
	case "detail":
		a.detail(ts, argAt(args, 0, ""))
	case "objmap", "objs":
		a.objmap(ts, argAt(args, 0, ""))
	case "search":
		a.search(lines, argAt(args, 0, ""))
	default:
		fmt.Printf("未知命令: %s（-h 看帮助）\n", c)
		return 1
	}
	return 0
}

// argAt 取参数列表第 i 个，缺失或空则用 def。
func argAt(a []string, i int, def string) string {
	if i < len(a) && a[i] != "" {
		return a[i]
	}
	return def
}
