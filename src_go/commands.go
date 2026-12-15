package main

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// biz 统计里每行最多展示几个线程名（--biz-max 或环境变量 BIZMAX 可调）
var bizMax = 3

// ---------- 概览 ----------
func (a *app) summary(ts []*thread, lines []string) {
	fmt.Printf("%s== 概览: %s%s\n", cB, a.cur, c0)
	for _, l := range lines {
		if strings.HasPrefix(l, "Full thread dump") || reDateLine.MatchString(l) {
			fmt.Println("  " + l)
		}
		if strings.HasPrefix(l, "Full thread dump") {
			break
		}
	}
	nSnap := 0
	for _, l := range lines {
		if strings.HasPrefix(l, "Full thread dump") {
			nSnap++
		}
	}
	var nDaemon, nBusy int
	states := map[string]int{}
	for _, t := range ts {
		if t.daemon {
			nDaemon++
		}
		if !t.idle() {
			nBusy++
		}
		states[t.jstate]++
	}
	var wl, pw, lk int
	for _, l := range lines {
		s := strings.TrimSpace(l)
		if strings.Contains(s, "waiting to lock") {
			wl++
		}
		if strings.Contains(s, "parking to wait for") || strings.HasPrefix(s, "- waiting on") {
			pw++
		}
		if strings.HasPrefix(s, "- locked") && !strings.Contains(s, "locked ownable") {
			lk++
		}
	}
	fmt.Printf("  快照份数 : %d\n", nSnap)
	fmt.Printf("  线程总数 : %d   daemon=%d   非空闲(栈顶非 park/sleep)=%d\n", len(ts), nDaemon, nBusy)

	keys := make([]string, 0, len(states))
	for k := range states {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return states[keys[i]] > states[keys[j]] })
	var sb strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&sb, "%s=%d ", k, states[k])
	}
	fmt.Printf("  状态明细 : %s\n", strings.TrimSpace(sb.String()))
	fmt.Printf("  锁等待   : waiting to lock=%d  parking/waiting on=%d  locked 持有=%d\n", wl, pw, lk)
	if hasDeadlock(lines) {
		fmt.Printf("  %s死锁     : 检测到（用 deadlock 查看）%s\n", cR, c0)
	} else {
		fmt.Println("  死锁     : 无")
	}
}

var reDateLine = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} `)

func hasDeadlock(lines []string) bool {
	for _, l := range lines {
		lo := strings.ToLower(l)
		if strings.Contains(lo, "found one java-level deadlock") || reDeadCount.MatchString(lo) {
			return true
		}
	}
	return false
}

var reDeadCount = regexp.MustCompile(`found \d+ deadlock`)

// ---------- 类型分组 ----------
func (a *app) types(ts []*thread) {
	fmt.Printf("%s== 线程类型（按归一化线程名分组）%s\n", cB, c0)
	type agg struct{ total, run int }
	m := map[string]*agg{}
	for _, t := range ts {
		k := normTypeName(t.name)
		if m[k] == nil {
			m[k] = &agg{}
		}
		m[k].total++
		if strings.HasPrefix(t.jstate, "RUNNABLE") {
			m[k].run++
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]].total != m[keys[j]].total {
			return m[keys[i]].total > m[keys[j]].total
		}
		return keys[i] < keys[j]
	})
	fmt.Printf("  %6s %9s  %s\n", "数量", "RUNNABLE", "类型名")
	for _, k := range keys {
		fmt.Printf("  %6d %9d  %s\n", m[k].total, m[k].run, k)
	}
}

// ---------- 状态分布 ----------
func (a *app) states(ts []*thread) {
	fmt.Printf("%s== 线程状态分布%s\n", cB, c0)
	printCount(countBy(ts, func(t *thread) string { return t.jstate }))
	fmt.Printf("%s  -- JVM 头行状态词 --%s\n", cD, c0)
	printCount(countBy(ts, func(t *thread) string { return t.jvmstate }))
}

func countBy(ts []*thread, f func(*thread) string) map[string]int {
	m := map[string]int{}
	for _, t := range ts {
		if v := f(t); v != "" {
			m[v]++
		}
	}
	return m
}

func printCount(m map[string]int) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		fmt.Printf("      %6d  %s\n", m[k], k)
	}
}

// ---------- 列表 ----------
func (a *app) list(ts []*thread, pat string) {
	re, err := compile(pat)
	if err != nil {
		fmt.Println(err)
		return
	}
	suffix := ""
	if pat != "" {
		suffix = "（过滤: " + pat + "）"
	}
	fmt.Printf("%s== 全部线程%s%s\n", cB, suffix, c0)
	fmt.Printf("  %4s %-36.36s %-24.24s %9s %8s %5s  %s\n", "ID", "线程名", "状态", "CPU(ms)", "存活s", "帧", "栈顶")
	for _, t := range ts {
		if re != nil && !re.MatchString(t.name) {
			continue
		}
		fmt.Printf("  %4d %-36.36s %-24.24s %9.2f %8.2f %5d  %s\n",
			t.idx, t.name, t.jstate, t.cpuMs, t.elapsedS, len(t.frames), t.topFrame())
	}
}

// ---------- 慢线程 ----------
func (a *app) slow(ts []*thread, ns, key, pat string) {
	n, _ := strconv.Atoi(ns)
	if n <= 0 {
		n = 10
	}
	re, err := compile(pat)
	if err != nil {
		fmt.Println(err)
		return
	}
	var list []*thread
	for _, t := range ts {
		if re != nil && !re.MatchString(t.name) {
			continue
		}
		list = append(list, t)
	}
	byElapsed := key == "elapsed"
	sort.SliceStable(list, func(i, j int) bool {
		if byElapsed {
			return list[i].elapsedS > list[j].elapsedS
		}
		return list[i].cpuMs > list[j].cpuMs
	})
	if n > len(list) {
		n = len(list)
	}
	fmt.Printf("%s== 慢线程 Top %d（按 %s 降序）%s%s\n", cB, n, key,
		map[bool]string{true: "过滤: " + pat, false: ""}[pat != ""], c0)
	fmt.Printf("  %3s %-34.34s %-22.22s %10s %8s  %s\n", "#", "线程名", "状态", "CPU(ms)", "存活s", "栈顶")
	for i, t := range list[:n] {
		fmt.Printf("  %3d %-34.34s %-22.22s %10.2f %8.2f  %s\n",
			i+1, t.name, t.jstate, t.cpuMs, t.elapsedS, t.topFrame())
	}
}

// ---------- 忙线程 ----------
func (a *app) busy(ts []*thread, pat string) {
	re, err := compile(pat)
	if err != nil {
		fmt.Println(err)
		return
	}
	suffix := ""
	if pat != "" {
		suffix = " 过滤: " + pat
	}
	fmt.Printf("%s== 正在执行（栈顶非 park/sleep）%s%s\n", cB, suffix, c0)
	for _, t := range ts {
		if re != nil && !re.MatchString(t.name) {
			continue
		}
		if t.idle() {
			continue
		}
		fmt.Printf("  %-34.34s %-20.20s %9.2fms  %s\n", t.name, t.jstate, t.cpuMs, t.topFrame())
	}
}

// ---------- 栈签名合并 ----------
func (a *app) stacks(ts []*thread, pat, ns, nd string) {
	n, _ := strconv.Atoi(ns)
	if n <= 0 {
		n = 20
	}
	depth, _ := strconv.Atoi(nd)
	if depth <= 0 {
		depth = 6
	}
	re, err := compile(pat)
	if err != nil {
		fmt.Println(err)
		return
	}
	type sig struct {
		cnt int
		ex  string
		fr  []string
	}
	m := map[string]*sig{}
	for _, t := range ts {
		if re != nil && !re.MatchString(t.name) {
			continue
		}
		k := min(depth, len(t.frames))
		key := strings.Join(t.frames[:k], "\x1e")
		if m[key] == nil {
			m[key] = &sig{ex: t.name, fr: t.frames[:k]}
		}
		m[key].cnt++
	}
	list := make([]*sig, 0, len(m))
	for _, s := range m {
		list = append(list, s)
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].cnt > list[j].cnt })
	if n > len(list) {
		n = len(list)
	}
	suffix := ""
	if pat != "" {
		suffix = " 过滤: " + pat
	}
	fmt.Printf("%s== 调用栈签名合并计数（相同栈只算一次）%s%s\n", cB, suffix, c0)
	for _, s := range list[:n] {
		fmt.Printf("\n  --- x%d  示例线程: %s\n", s.cnt, s.ex)
		for _, f := range s.fr {
			fmt.Printf("        %s\n", f)
		}
	}
}

// ---------- 锁 ----------
func (a *app) locks(ts []*thread, lines []string) {
	fmt.Printf("%s== 锁与等待关系%s\n", cB, c0)
	fmt.Printf("%s  -- 持有监视器的线程（- locked）--%s\n", cD, c0)
	n := 0
	for _, t := range ts {
		for _, l := range t.locked {
			fmt.Printf("  %-34.34s %s\n", t.name, l)
			n++
			if n >= 60 {
				break
			}
		}
		if n >= 60 {
			break
		}
	}
	if n == 0 {
		fmt.Println("    (无)")
	}
	fmt.Printf("%s  -- 等待中的对象（parking to wait for / waiting on）--%s\n", cD, c0)
	n = 0
	for _, t := range ts {
		for _, l := range t.waiting {
			fmt.Printf("  %-34.34s %s\n", t.name, l)
			n++
			if n >= 60 {
				break
			}
		}
		if n >= 60 {
			break
		}
	}
	if n == 0 {
		fmt.Println("    (无)")
	}
	fmt.Printf("%s  -- 等待锁的对象（waiting to lock）--%s\n", cD, c0)
	c := 0
	for i, l := range lines {
		if strings.Contains(l, "waiting to lock") {
			fmt.Printf("  %d:%s\n", i+1, l)
			c++
			if c >= 30 {
				break
			}
		}
	}
	if c == 0 {
		fmt.Println("    (无)")
	}
}

// ---------- 死锁 ----------
func (a *app) deadlock(lines []string) {
	if !hasDeadlock(lines) {
		fmt.Printf("%s== jstack 未报告死锁段落 ==%s\n", cG, c0)
		return
	}
	fmt.Printf("%s== 死锁段落原文 ==%s\n", cR, c0)
	p := false
	shown := 0
	for _, l := range lines {
		if strings.Contains(strings.ToLower(l), "deadlock") {
			p = true
		}
		if p {
			fmt.Println("  " + l)
			shown++
			if shown >= 80 {
				break
			}
		}
	}
}

// ---------- 业务帧 ----------
func (a *app) biz(ts []*thread, pat string) {
	re, err := compile(a.bizPkg)
	if err != nil {
		fmt.Println(err)
		return
	}
	fre, err := compile(pat)
	if err != nil {
		fmt.Println(err)
		return
	}
	suffix := ""
	if pat != "" {
		suffix = " 线程过滤: " + pat
	}
	fmt.Printf("%s== 业务代码帧命中统计（包前缀: %s）%s%s\n", cB, a.bizPkg, suffix, c0)

	type hit struct {
		cnt   int
		names []string // 出现过该帧的线程名（去重）
	}
	m := map[string]*hit{}
	for _, t := range ts {
		if fre != nil && !fre.MatchString(t.name) {
			continue
		}
		for _, f := range t.frames {
			if !re.MatchString(f) {
				continue
			}
			if m[f] == nil {
				m[f] = &hit{}
			}
			m[f].cnt++
			m[f].names = append(m[f].names, t.name)
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		if m[keys[i]].cnt != m[keys[j]].cnt {
			return m[keys[i]].cnt > m[keys[j]].cnt
		}
		return keys[i] < keys[j]
	})
	for i, k := range keys {
		if i >= 40 {
			break
		}
		fmt.Printf("  %6d  %-70.70s  %s\n", m[k].cnt, k, joinNames(m[k].names, bizMax))
	}
}

// joinNames 拼接线程名，超出 max 个时折叠为 "...(共N个线程)"。
func joinNames(ns []string, max int) string {
	if len(ns) == 0 {
		return "-"
	}
	if max < 1 {
		max = 1
	}
	n := len(ns)
	if n <= max {
		return strings.Join(ns, ", ")
	}
	return strings.Join(ns[:max], ", ") + fmt.Sprintf(" ...(共%d个线程)", n)
}

// ---------- 详情 ----------
func (a *app) detail(ts []*thread, sel string) {
	if sel == "" {
		fmt.Println("用法: detail <线程ID 或 名字正则>")
		return
	}
	id, isID := strconv.Atoi(sel)
	re, err := compile(sel)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("%s== 线程详情: %s%s\n", cB, sel, c0)
	hit := 0
	for _, t := range ts {
		ok := (isID == nil && t.idx == id) || (re != nil && re.MatchString(t.name))
		if !ok {
			continue
		}
		hit++
		fmt.Printf("\n%s[%d] %s%s\n", cB, t.idx, t.name, c0)
		fmt.Printf("     状态=%s  CPU=%.2fms  存活=%.2fs  daemon=%v prio=%d\n",
			t.jstate, t.cpuMs, t.elapsedS, t.daemon, t.prio)
		fmt.Printf("     tid=%s nid=%s  nid十进制=%s\n", t.tid, t.nid, hexTen(t.nid))
		for _, l := range t.locked {
			fmt.Printf("     [持有] %s\n", l)
		}
		for _, l := range t.waiting {
			fmt.Printf("     [等待] %s\n", l)
		}
		for i, f := range t.frames {
			fmt.Printf("       %3d) %s\n", i+1, f)
		}
	}
	if hit == 0 {
		fmt.Println("  (没有匹配的线程)")
	}
}

// ---------- 搜索 ----------
func (a *app) search(lines []string, pat string) {
	if pat == "" {
		fmt.Println("用法: search <正则>")
		return
	}
	re, err := compile(pat)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("%s== 全文搜索: %s%s\n", cB, pat, c0)
	n := 0
	for i, l := range lines {
		if re.MatchString(l) {
			fmt.Printf("  %d:%s\n", i+1, l)
			n++
			if n >= 40 {
				break
			}
		}
	}
	if n == 0 {
		fmt.Println("  (无匹配)")
	}
}

// ---------- 菜单 ----------
func (a *app) menu() {
	in := bufio.NewScanner(os.Stdin)
	for {
		a.showMenu()
		fmt.Print("命令> ")
		if !in.Scan() {
			return
		}
		fs := strings.Fields(in.Text())
		if len(fs) == 0 {
			continue
		}
		c := fs[0]
		rest := fs[1:]
		switch c {
		case "0", "q", "quit", "exit":
			return
		case "1":
			a.run("summary", rest)
		case "2":
			a.run("types", rest)
		case "3":
			a.run("states", rest)
		case "4":
			a.run("list", rest)
		case "5":
			n := ask(in, "Top N [10]: ", "10")
			k := ask(in, "排序键 cpu|elapsed [cpu]: ", "cpu")
			a.run("slow", []string{n, k})
		case "6":
			a.run("busy", def(rest, "http-nio"))
		case "7":
			a.run("stacks", rest)
		case "8":
			a.run("locks", nil)
		case "9":
			a.run("deadlock", nil)
		case "10":
			sel := argAt(rest, 0, "")
			if sel == "" {
				sel = ask(in, "线程 ID 或名字正则: ", "")
			}
			a.run("detail", []string{sel})
		case "11":
			p := argAt(rest, 0, "")
			if p == "" {
				p = ask(in, "正则: ", "")
			}
			a.run("search", []string{p})
		case "16":
			op := ask(in, "对象地址过滤（如 e5d54250，留空=全部）: ", "")
			a.run("objmap", []string{op})
		case "12":
			bp := ask(in, "线程名过滤（留空=全部）: ", "")
			a.run("biz", []string{bp})
		case "13":
			a.pickFile(in)
		case "14":
			a.less()
		case "15":
			np := ask(in, fmt.Sprintf("新的业务包前缀正则 [%s]: ", a.bizPkg), "")
			if np != "" {
				a.bizPkg = np
			}
		default:
			a.run(c, rest)
		}
	}
}

func (a *app) run(c string, args []string) { a.dispatch(c, args) }

func (a *app) pickFile(in *bufio.Scanner) {
	fmt.Println("可选文件:")
	for i, f := range a.files {
		fmt.Printf("  %d) %s\n", i+1, f)
	}
	s := ask(in, "选择序号 [1]: ", "1")
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > len(a.files) {
		fmt.Printf("%s无效序号%s\n", cR, c0)
		return
	}
	a.cur = a.files[n-1]
}

func ask(in *bufio.Scanner, prompt, def string) string {
	fmt.Print(prompt)
	if !in.Scan() {
		return def
	}
	s := strings.TrimSpace(in.Text())
	if s == "" {
		return def
	}
	return s
}

func (a *app) less() {
	fmt.Println("(用分页器打开，按 q 退出)")
	runPager(a.cur)
}

func (a *app) showMenu() {
	fmt.Printf("%s────────────────────────────────────────────────────────────%s\n", cB, c0)
	fmt.Printf(" %sjstack 分析工具%s   当前文件: %s%s%s\n", cB, c0, cG, a.cur, c0)
	fmt.Printf("%s────────────────────────────────────────────────────────────%s\n", cB, c0)
	fmt.Print(`  1) 概览 summary        总数 / 状态明细 / 锁计数 / 死锁有无
  2) 类型 types          线程类型分组统计（含 RUNNABLE 数）
  3) 状态 states         状态分布 + JVM 头行状态词
  4) 列表 list           全部线程一览（可按名字正则过滤）
  5) 慢线程 slow         Top N，按 cpu 或 elapsed 排序
  6) 忙线程 busy         栈顶非 park/sleep 的线程
  7) 栈签名 stacks       相同调用栈合并计数（找共性瓶颈）
  8) 锁 locks            持有 / 等待的监视器对象
  9) 死锁 deadlock       死锁段落原文
 10) 详情 detail         按线程 ID 或名字正则看完整栈
 11) 搜索 search         全文正则搜索（带行号）
 12) 业务帧 biz          业务代码帧命中统计（附线程名）
 13) 选文件 file         切换要分析的 dump 文件
 14) 原始 less           less 打开原文件
 15) 改业务包前缀 pkg    当前: ` + a.bizPkg + `
  0) 退出
`)
	fmt.Printf("%s────────────────────────────────────────────────────────────%s\n", cB, c0)
}

func compile(pat string) (*regexp.Regexp, error) {
	if pat == "" {
		return nil, nil
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return nil, fmt.Errorf("无效正则 %q: %v", pat, err)
	}
	return re, nil
}

func def(a []string, d string) []string {
	if len(a) == 0 {
		return []string{d}
	}
	return a
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
