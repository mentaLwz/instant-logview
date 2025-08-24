package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// 扫描日志文件
func scanLogFiles(dir string) tea.Cmd {
	return func() tea.Msg {
		var logFiles []string
		
		err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			
			// 只处理.log文件
			if !info.IsDir() && strings.HasSuffix(strings.ToLower(info.Name()), ".log") {
				logFiles = append(logFiles, path)
			}
			
			return nil
		})
		
		if err != nil {
			return ErrorMsg{Err: err}
		}
		
		return LogFilesMsg{Files: logFiles}
	}
}

// 加载文件内容（优化版本，支持大文件）
func loadFileContent(filename string) tea.Cmd {
	return func() tea.Msg {
		// 检查文件大小
		fileInfo, err := os.Stat(filename)
		if err != nil {
			return ErrorMsg{Err: err}
		}
		
		// 如果文件很大（>10MB），使用流式加载
		if fileInfo.Size() > 10*1024*1024 {
			return loadFileContentStream(filename, 10000) // 限制加载前10000行
		}
		
		file, err := os.Open(filename)
		if err != nil {
			return ErrorMsg{Err: err}
		}
		defer file.Close()
		
		var lines []string
		scanner := bufio.NewScanner(file)
		
		// 设置更大的缓冲区来处理大文件
		buf := make([]byte, 0, 64*1024)
		scanner.Buffer(buf, 1024*1024) // 1MB缓冲区
		
		for scanner.Scan() {
			lines = append(lines, scanner.Text())
		}
		
		if err := scanner.Err(); err != nil {
			return ErrorMsg{Err: err}
		}
		
		return FileContentMsg{Content: lines}
	}
}

// 流式读取大文件（用于优化大文件处理）
func loadFileContentStream(filename string, maxLines int) tea.Msg {
	file, err := os.Open(filename)
	if err != nil {
		return ErrorMsg{Err: err}
	}
	defer file.Close()
	
	var lines []string
	scanner := bufio.NewScanner(file)
	
	// 设置更大的缓冲区
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 1024*1024)
	
	lineCount := 0
	for scanner.Scan() && lineCount < maxLines {
		lines = append(lines, scanner.Text())
		lineCount++
	}
	
	if err := scanner.Err(); err != nil {
		return ErrorMsg{Err: err}
	}
	
	return FileContentMsg{Content: lines}
}