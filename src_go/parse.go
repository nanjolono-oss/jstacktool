package main

import (
	"regexp"
	"strconv"
	"strings"
)

// thread 表示一个线程块（线程头 + 栈帧 + 锁信息）。
type thread struct {
	idx      int
	name     string
	daemon   bool
	prio     int
	jstate   string // java.lang.Thread.State，缺失时用 JVM 状态词
	jvmstate string // 头行里的 runnable / waiting on condition ...
	cpuMs    float64
	elapsedS float64
	tid      string
	nid      string
	frames   []string // 栈顶在前
	locked   []string
	waiting  []string
}

var (
	reHeadName = regexp.MustCompile(`^"([^"]*)"`)
	reJVMState = regexp.MustCompile(`(runnable|waiting on condition|in Object\.wait\(\)|blocked|suspended|waiting for monitor entry|waiting for server connection|pinned)`)
	rePrio     = regexp.MustCompile(`prio=(\d+)`)
)

// parseDump 把 jstack 文本切成线程块。
func parseDump(lines []string) []*thread {
	var out []*thread
	for i := 0; i < len(lines); i++ {
		h := lines[i]
		if !strings.HasPrefix(h, `"`) {
			continue
		}
		m := reHeadName.FindStringSubmatch(h)
		if m == nil {
			continue
		}
		t := &thread{idx: len(out) + 1, name: m[1]}
		t.daemon = strings.Contains(h, "daemon")
		if pm := rePrio.FindStringSubmatch(h); pm != nil {
			t.prio, _ = strconv.Atoi(pm[1])
		}
		if sm := reJVMState.FindStringSubmatch(h); sm != nil {
			t.jvmstate = sm[1]
		}
		t.cpuMs = durToMs(fieldValue(h, "cpu"))
		t.elapsedS = durToSec(fieldValue(h, "elapsed"))
		t.tid = fieldValue(h, "tid")
		t.nid = fieldValue(h, "nid")

		for j := i + 1; j < len(lines); j++ {
			b := lines[j]
			if strings.HasPrefix(b, `"`) || strings.TrimSpace(b) == "" {
				break
			}
			s := strings.TrimSpace(b)
			switch {
			case strings.HasPrefix(s, "java.lang.Thread.State:"):
				t.jstate = strings.TrimSpace(strings.SplitN(s, ":", 2)[1])
			case strings.HasPrefix(s, "- "):
				if strings.HasPrefix(s, "- locked") && !strings.Contains(s, "locked ownable") {
					t.locked = append(t.locked, s[2:])
				} else if strings.Contains(s, "waiting to lock") ||
					strings.Contains(s, "parking to wait for") ||
					strings.HasPrefix(s, "- waiting on") {
					t.waiting = append(t.waiting, s[2:])
				}
			case strings.HasPrefix(s, "at ") || strings.HasPrefix(s, "— "):
				fr := strings.TrimPrefix(s, "at ")
				if k := strings.IndexByte(fr, '('); k >= 0 {
					fr = fr[:k]
				}
				t.frames = append(t.frames, fr)
			}
		}
		if t.jstate == "" {
			t.jstate = t.jvmstate
		}
		if t.jstate == "" {
			t.jstate = "?"
		}
		out = append(out, t)
	}
	return out
}

// fieldValue 取头行里 " key=value" 的值。
func fieldValue(line, key string) string {
	k := " " + key + "="
	p := strings.Index(line, k)
	if p < 0 {
		return ""
	}
	v := line[p+len(k):]
	if q := strings.IndexByte(v, ' '); q >= 0 {
		v = v[:q]
	}
	return v
}

// durToMs 把 cpu= 字段（ns/us/ms/s）统一换算成毫秒。
func durToMs(v string) float64 { return durBase(v) * msFactor(v) }

// durToSec 把 elapsed= 字段（固定以秒为单位）换算成秒。
func durToSec(v string) float64 { return durBase(strings.TrimRight(v, "abcdefghijklmnopqrstuvwxyz")) }

// durBase 返回去掉单位后的数值。
func durBase(v string) float64 {
	if v == "" {
		return 0
	}
	num := strings.TrimRight(v, "abcdefghijklmnopqrstuvwxyz")
	f, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0
	}
	return f
}

// msFactor 单位到毫秒的乘数。
func msFactor(v string) float64 {
	switch {
	case strings.HasSuffix(v, "ns"):
		return 1e-6
	case strings.HasSuffix(v, "us"):
		return 1e-3
	case strings.HasSuffix(v, "ms"):
		return 1
	default: // s 或无单位
		return 1000.0
	}
}

// topFrame 返回栈顶帧（无栈时返回 "(无栈)"）。
func (t *thread) topFrame() string {
	if len(t.frames) == 0 {
		return "(无栈)"
	}
	return t.frames[0]
}

// idle 判断该线程是否处于等待任务/睡眠状态（栈顶是 park 或 sleep）。
func (t *thread) idle() bool {
	if len(t.frames) == 0 {
		return true
	}
	f := t.frames[0]
	return strings.HasPrefix(f, "jdk.internal.misc.Unsafe.park") ||
		strings.HasPrefix(f, "java.lang.Thread.sleep")
}

// hexTen 把 0x… 转成十进制字符串（供 top -H 对照）。
func hexTen(h string) string {
	if !strings.HasPrefix(h, "0x") && !strings.HasPrefix(h, "0X") {
		return h
	}
	n, err := strconv.ParseUint(h[2:], 16, 64)
	if err != nil {
		return h
	}
	return strconv.FormatUint(n, 10)
}

// normTypeName 归一化线程名：去掉尾部编号，用于类型分组统计。
func normTypeName(n string) string {
	i := len(n)
	for i > 0 && (n[i-1] >= '0' && n[i-1] <= '9') {
		i--
	}
	for i > 0 && (n[i-1] == '-' || n[i-1] == '_') {
		i--
	}
	if i == 0 {
		return n
	}
	return n[:i]
}
