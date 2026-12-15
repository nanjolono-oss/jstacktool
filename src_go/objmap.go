package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// 按对象地址聚合锁关系：谁持有、谁等它。
// jstack 里只有监视器锁（- locked / waiting to lock）会成对出现；
// ConditionObject 的 "parking to wait for" 不会有持有者，只能说明"都在等同一个条件队列"。

var reAddr = regexp.MustCompile(`<0x[0-9a-fA-F]+>.*`)

type objInfo struct {
	addr    string
	kind    string // 括号里的类型描述
	holders []string
	waiters []string // waiting to lock（监视器竞争）
	parking []string // parking to wait for / waiting on（条件队列）
	sites   map[string]int
}

func (a *app) objmap(ts []*thread, pat string) {
	re, err := compile(pat)
	if err != nil {
		fmt.Println(err)
		return
	}
	m := map[string]*objInfo{}
	get := func(addr string) *objInfo {
		if m[addr] == nil {
			m[addr] = &objInfo{addr: addr, sites: map[string]int{}}
		}
		return m[addr]
	}
	for _, t := range ts {
		for _, l := range t.locked {
			addr, kind := splitObj(l)
			if addr == "" {
				continue
			}
			o := get(addr)
			if o.kind == "" {
				o.kind = kind
			}
			o.holders = append(o.holders, t.name)
		}
		for _, l := range t.waiting {
			addr, kind := splitObj(l)
			if addr == "" {
				continue
			}
			o := get(addr)
			if o.kind == "" {
				o.kind = kind
			}
			switch {
			case strings.Contains(l, "waiting to lock"):
				o.waiters = append(o.waiters, t.name)
			default:
				o.parking = append(o.parking, t.name)
			}
			for _, f := range t.frames { // 记录触发等待的调用点（取栈里前 3 个非 JDK 帧）
				if isAppFrame(f) {
					o.sites[f]++
				}
			}
		}
	}

	addrs := make([]string, 0, len(m))
	for k := range m {
		if re != nil && !re.MatchString(k) {
			continue
		}
		addrs = append(addrs, k)
	}
	sort.SliceStable(addrs, func(i, j int) bool {
		a, b := m[addrs[i]], m[addrs[j]]
		return (len(a.holders) + len(a.waiters) + len(a.parking)) >
			(len(b.holders) + len(b.waiters) + len(b.parking))
	})

	suffix := ""
	if pat != "" {
		suffix = " 过滤: " + pat
	}
	fmt.Printf("%s== 对象地址 → 持有者 / 等待者（按涉及线程数降序）%s%s\n", cB, suffix, c0)
	for _, addr := range addrs {
		o := m[addr]
		fmt.Printf("\n  %s%s%s  %s\n", cG, o.addr, c0, o.kind)
		fmt.Printf("    持有(locked)   : %d  %s\n", len(o.holders), joinNames(o.holders, bizMax))
		if len(o.waiters) > 0 {
			fmt.Printf("    %s等待锁(w2l)%s   : %d  %s\n", cR, c0, len(o.waiters), joinNames(o.waiters, bizMax))
		}
		if len(o.parking) > 0 {
			fmt.Printf("    条件等待(park) : %d  %s\n", len(o.parking), joinNames(o.parking, bizMax))
		}
		if s := topSites(o.sites, 3); s != "" {
			fmt.Printf("    业务调用点     : %s\n", s)
		}
	}
	if len(addrs) == 0 {
		fmt.Println("  (没有匹配的锁对象)")
	}
}

// splitObj 从 "- locked <0x…> (a java.lang.X)" 里取地址与类型。
func splitObj(s string) (string, string) {
	i := strings.IndexByte(s, '<')
	j := strings.IndexByte(s, '>')
	if i < 0 || j < 0 || j <= i {
		return "", ""
	}
	addr := s[i+1 : j]
	kind := ""
	if k := strings.Index(s[j:], "("); k >= 0 {
		kind = strings.TrimSuffix(strings.TrimSpace(s[j+k:]), ")")
	}
	return addr, kind
}

var reJDKPkg = regexp.MustCompile(`^(java\.|javax\.|jdk\.|sun\.|org\.springframework|org\.apache|com\.alibaba|io\.netty|redis|org\.redisson)`)

func isAppFrame(f string) bool { return !reJDKPkg.MatchString(f) }

func topSites(m map[string]int, n int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.SliceStable(keys, func(i, j int) bool { return m[keys[i]] > m[keys[j]] })
	var out []string
	for i, k := range keys {
		if i >= n {
			break
		}
		out = append(out, fmt.Sprintf("%s x%d", k, m[k]))
	}
	return strings.Join(out, " | ")
}
