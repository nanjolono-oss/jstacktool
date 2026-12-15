package main

import (
	"fmt"
	"os"
	"os/exec"
)

// 颜色：仅在标准输出是终端时启用。
var (
	cB, c0, cD, cG, cR string
)

func init() {
	if fi, err := os.Stdout.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		cB = "\033[1m"
		c0 = "\033[0m"
		cD = "\033[2m"
		cG = "\033[32m"
		cR = "\033[31m"
	}
}

// runPager 把分页器接到当前终端（Go 里必须显式继承 stdin/stdout）。
func runPager(file string) {
	cmd := exec.Command("less", file)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if _, ok := err.(*exec.Error); ok {
			fmt.Println("(找不到 less 分页器)")
		}
	}
}
