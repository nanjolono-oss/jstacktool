package main

// app 持有一次会话的状态：候选文件列表、当前分析的文件、业务包前缀。
type app struct {
	files  []string
	cur    string
	bizPkg string
}
