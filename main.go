package main

import (
	"fmt"
	"log"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	// 获取当前工作目录
	cwd, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}

	// 创建应用模型
	m := NewModel(cwd)

	// 启动Bubbletea应用
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Printf("启动应用时出错: %v", err)
		os.Exit(1)
	}
}