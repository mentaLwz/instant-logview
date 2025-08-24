package main

import (
	"time"
)

// 日志文件列表消息
type LogFilesMsg struct {
	Files []string
}

// 文件内容消息
type FileContentMsg struct {
	Content []string
}

// 错误消息
type ErrorMsg struct {
	Err error
}

// 过滤内容消息
type FilterContentMsg struct {
	lines      []string
	keywords   []Keyword
	searchTerm string
}

// 防抖搜索消息
type DebounceSearchMsg struct {
	searchTerm string
	timestamp  time.Time
}