package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// 应用状态
type ViewMode int

const (
	ViewModeMain ViewMode = iota
	ViewModeKeywordManager
	ViewModeHelp
)

// 关键字信息
type Keyword struct {
	Pattern string
	Color   lipgloss.Color
	Enabled bool
	IsRegex bool
}

// 主模型
type Model struct {
	// 基本信息
	workDir   string
	logFiles  []string
	currentFile int
	
	// 显示相关
	viewMode    ViewMode
	width       int
	height      int
	scrollY     int
	
	// 搜索相关
	keywords     []Keyword
	searchInput  textinput.Model
	filtered     []string
	searchEngine *SearchEngine
	lastSearchTerm string
	searchDebounce time.Time
	
	// 关键字管理
	keywordManagerIndex int
	
	// 文件内容
	fileContent []string
	loading     bool
	err         error
}

// 按键绑定
type keyMap struct {
	Up    key.Binding
	Down  key.Binding
	Left  key.Binding
	Right key.Binding
	Enter key.Binding
	Esc   key.Binding
	Quit  key.Binding
	Search key.Binding
	KeywordManager key.Binding
	Help key.Binding
}

var keys = keyMap{
	Up: key.NewBinding(
		key.WithKeys("up", "k"),
		key.WithHelp("↑/k", "向上"),
	),
	Down: key.NewBinding(
		key.WithKeys("down", "j"),
		key.WithHelp("↓/j", "向下"),
	),
	Left: key.NewBinding(
		key.WithKeys("left", "h"),
		key.WithHelp("←/h", "上一个文件"),
	),
	Right: key.NewBinding(
		key.WithKeys("right", "l"),
		key.WithHelp("→/l", "下一个文件"),
	),
	Enter: key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "确认"),
	),
	Esc: key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "返回"),
	),
	Quit: key.NewBinding(
		key.WithKeys("q", "ctrl+c"),
		key.WithHelp("q", "退出"),
	),
	Search: key.NewBinding(
		key.WithKeys("/"),
		key.WithHelp("/", "搜索"),
	),
	KeywordManager: key.NewBinding(
		key.WithKeys("ctrl+k"),
		key.WithHelp("ctrl+k", "关键字管理"),
	),
	Help: key.NewBinding(
		key.WithKeys("ctrl+h"),
		key.WithHelp("ctrl+h", "帮助"),
	),
}

// 创建新模型
func NewModel(workDir string) Model {
	// 创建搜索输入框
	ti := textinput.New()
	ti.Placeholder = "输入搜索关键字..."
	ti.Focus()
	ti.CharLimit = 256
	ti.Width = 50

	m := Model{
		workDir:      workDir,
		viewMode:     ViewModeMain,
		searchInput:  ti,
		keywords:     []Keyword{},
		searchEngine: NewSearchEngine(),
		loading:      true,
	}

	return m
}

// 初始化
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		textinput.Blink,
		scanLogFiles(m.workDir),
	)
}

// 更新
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.KeyMsg:
		switch m.viewMode {
		case ViewModeMain:
			return m.updateMain(msg)
		case ViewModeKeywordManager:
			return m.updateKeywordManager(msg)
		case ViewModeHelp:
			return m.updateHelp(msg)
		}

	case LogFilesMsg:
		m.logFiles = msg.Files
		m.loading = false
		if len(m.logFiles) > 0 {
			return m, loadFileContent(m.logFiles[0])
		}
		return m, nil

	case FileContentMsg:
		m.fileContent = msg.Content
		m.filtered = msg.Content
		return m, nil

	case FilterContentMsg:
		// 执行内容过滤
		// 对于大文件使用并发搜索
		if len(m.fileContent) > 1000 {
			m.filtered = m.searchEngine.ConcurrentSearch(m.fileContent, m.keywords, m.searchInput.Value())
		} else {
			m.filtered = m.searchEngine.FilterContent(m.fileContent, m.keywords, m.searchInput.Value())
		}
		return m, nil

	case DebounceSearchMsg:
		// 检查是否是最新的搜索请求
		if msg.timestamp.After(m.searchDebounce.Add(-150*time.Millisecond)) {
			// 对于大文件使用并发搜索
			if len(m.fileContent) > 1000 {
				m.filtered = m.searchEngine.ConcurrentSearch(m.fileContent, m.keywords, msg.searchTerm)
			} else {
				m.filtered = m.searchEngine.FilterContent(m.fileContent, m.keywords, msg.searchTerm)
			}
		}
		return m, nil

	case ErrorMsg:
		m.err = msg.Err
		m.loading = false
		return m, nil
	}

	return m, nil
}

// 主界面更新
func (m Model) updateMain(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// 如果搜索输入框获得焦点，优先处理输入
	if m.searchInput.Focused() {
		switch {
		case key.Matches(msg, keys.Enter):
			// 添加新关键字
			if m.searchInput.Value() != "" {
				m.addKeyword(m.searchInput.Value())
				m.searchInput.SetValue("")
				return m, m.filterContent()
			}
			return m, nil
		case key.Matches(msg, keys.Esc):
			// 取消搜索输入焦点
			m.searchInput.Blur()
			return m, nil
		}
		
		// 更新搜索输入
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		
		// 处理搜索输入 - 添加防抖机制
		currentSearchTerm := m.searchInput.Value()
		if currentSearchTerm != m.lastSearchTerm {
			m.lastSearchTerm = currentSearchTerm
			m.searchDebounce = time.Now().Add(150 * time.Millisecond) // 150ms 防抖
			
			// 延迟搜索
			return m, tea.Batch(
				cmd,
				tea.Tick(150*time.Millisecond, func(t time.Time) tea.Msg {
					return DebounceSearchMsg{searchTerm: currentSearchTerm, timestamp: t}
				}),
			)
		}
		
		return m, cmd
	}
	
	// 非输入状态下处理快捷键
	switch {
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit

	case key.Matches(msg, keys.KeywordManager):
		m.viewMode = ViewModeKeywordManager
		return m, nil

	case key.Matches(msg, keys.Help):
		m.viewMode = ViewModeHelp
		return m, nil

	case key.Matches(msg, keys.Search):
		// 激活搜索输入框
		m.searchInput.Focus()
		return m, nil

	case key.Matches(msg, keys.Enter):
		// 按Enter键激活搜索输入框
		m.searchInput.Focus()
		return m, nil

	case key.Matches(msg, keys.Up):
		if m.scrollY > 0 {
			m.scrollY--
		}
		return m, nil

	case key.Matches(msg, keys.Down):
		if m.scrollY < len(m.filtered)-m.height+5 {
			m.scrollY++
		}
		return m, nil

	case key.Matches(msg, keys.Left):
		if m.currentFile > 0 {
			m.currentFile--
			return m, loadFileContent(m.logFiles[m.currentFile])
		}
		return m, nil

	case key.Matches(msg, keys.Right):
		if m.currentFile < len(m.logFiles)-1 {
			m.currentFile++
			return m, loadFileContent(m.logFiles[m.currentFile])
		}
		return m, nil
	}

	return m, nil
}

// 关键字管理界面更新
func (m Model) updateKeywordManager(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Esc):
		m.viewMode = ViewModeMain
		return m, nil

	case key.Matches(msg, keys.Quit):
		// 只有在非输入状态下才响应退出键
		return m, tea.Quit

	case key.Matches(msg, keys.Up):
		if m.keywordManagerIndex > 0 {
			m.keywordManagerIndex--
		}
		return m, nil

	case key.Matches(msg, keys.Down):
		if m.keywordManagerIndex < len(m.keywords)-1 {
			m.keywordManagerIndex++
		}
		return m, nil

	case key.Matches(msg, keys.Enter):
		// 切换关键字启用状态
		if len(m.keywords) > 0 && m.keywordManagerIndex < len(m.keywords) {
			m.keywords[m.keywordManagerIndex].Enabled = !m.keywords[m.keywordManagerIndex].Enabled
			return m, m.filterContent()
		}
		return m, nil

	case msg.String() == "d":
		// 删除关键字
		if len(m.keywords) > 0 && m.keywordManagerIndex < len(m.keywords) {
			// 从搜索引擎中移除模式
			m.searchEngine.RemovePattern(m.keywords[m.keywordManagerIndex].Pattern)
			// 从关键字列表中移除
			m.keywords = append(m.keywords[:m.keywordManagerIndex], m.keywords[m.keywordManagerIndex+1:]...)
			if m.keywordManagerIndex >= len(m.keywords) && len(m.keywords) > 0 {
				m.keywordManagerIndex = len(m.keywords) - 1
			}
			return m, m.filterContent()
		}
		return m, nil
	}

	return m, nil
}

// 帮助界面更新
func (m Model) updateHelp(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Esc), key.Matches(msg, keys.Quit):
		m.viewMode = ViewModeMain
		return m, nil
	}
	return m, nil
}

// 添加关键字
func (m *Model) addKeyword(pattern string) {
	// 预定义颜色
	colors := []lipgloss.Color{"#FF6B6B", "#4ECDC4", "#45B7D1", "#96CEB4", "#FFEAA7", "#DDA0DD", "#98D8C8", "#F7DC6F"}
	
	isRegex := strings.ContainsAny(pattern, ".*+?^${}()|[]\\")
	keyword := Keyword{
		Pattern: pattern,
		Color:   colors[len(m.keywords)%len(colors)],
		Enabled: true,
		IsRegex: isRegex,
	}
	
	// 编译搜索模式
	m.searchEngine.CompilePattern(pattern, isRegex)
	
	m.keywords = append(m.keywords, keyword)
}

// 过滤内容
func (m Model) filterContent() tea.Cmd {
	return func() tea.Msg {
		time.Sleep(50 * time.Millisecond) // 防抖
		return FilterContentMsg{}
	}
}

// 渲染
func (m Model) View() string {
	if m.loading {
		return "正在扫描日志文件..."
	}

	if m.err != nil {
		return fmt.Sprintf("错误: %v", m.err)
	}

	switch m.viewMode {
	case ViewModeMain:
		return m.viewMain()
	case ViewModeKeywordManager:
		return m.viewKeywordManager()
	case ViewModeHelp:
		return m.viewHelp()
	default:
		return "未知视图模式"
	}
}

// 主界面视图
func (m Model) viewMain() string {
	var b strings.Builder

	// 标题栏
	title := fmt.Sprintf("日志查看器 - %s", m.workDir)
	if len(m.logFiles) > 0 {
		title += fmt.Sprintf(" [%d/%d: %s]", m.currentFile+1, len(m.logFiles), m.logFiles[m.currentFile])
	}
	b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF00")).Render(title))
	b.WriteString("\n\n")

	// 搜索框
	b.WriteString("搜索: ")
	b.WriteString(m.searchInput.View())
	b.WriteString("\n")

	// 状态指示器
	var statusText string
	var statusColor lipgloss.Color
	if m.searchInput.Focused() {
		statusText = "🔍 搜索输入模式 - 输入关键字后按Enter添加，按Esc退出"
		statusColor = lipgloss.Color("#00FF00")
	} else {
		statusText = "⌨️  命令模式 - 按/或Enter进入搜索，Ctrl+H查看帮助"
		statusColor = lipgloss.Color("#FFFF00")
	}
	b.WriteString(lipgloss.NewStyle().
		Foreground(statusColor).
		Render(statusText))
	b.WriteString("\n")

	// 关键字显示
	if len(m.keywords) > 0 {
		b.WriteString("活跃关键字: ")
		for i, kw := range m.keywords {
			if kw.Enabled {
				if i > 0 {
					b.WriteString(" ")
				}
				style := lipgloss.NewStyle().Background(kw.Color).Foreground(lipgloss.Color("#000000")).Padding(0, 1)
				b.WriteString(style.Render(kw.Pattern))
			}
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")

	// 文件内容
	contentHeight := m.height - 8
	if contentHeight < 0 {
		contentHeight = 10
	}

	start := m.scrollY
	end := start + contentHeight
	if end > len(m.filtered) {
		end = len(m.filtered)
	}

	for i := start; i < end; i++ {
		line := m.filtered[i]
		// 应用所有启用的关键字高亮
		enabledKeywords := []Keyword{}
		for _, kw := range m.keywords {
			if kw.Enabled {
				enabledKeywords = append(enabledKeywords, kw)
			}
		}
		if len(enabledKeywords) > 0 {
			line = m.searchEngine.HighlightMatches(line, enabledKeywords)
		}
		b.WriteString(line)
		b.WriteString("\n")
	}

	// 帮助信息
	b.WriteString("\n")
	b.WriteString(lipgloss.NewStyle().Faint(true).Render(
		"↑/↓: 滚动 | ←/→: 切换文件 | Enter: 添加关键字 | K: 关键字管理 | q: 退出"))

	return b.String()
}

// 关键字管理视图
func (m Model) viewKeywordManager() string {
	var b strings.Builder

	b.WriteString(lipgloss.NewStyle().Bold(true).Render("关键字管理"))
	b.WriteString("\n\n")

	if len(m.keywords) == 0 {
		b.WriteString("暂无关键字")
	} else {
		for i, kw := range m.keywords {
			prefix := "  "
			if i == m.keywordManagerIndex {
				prefix = "> "
			}

			status := "✓"
			if !kw.Enabled {
				status = "✗"
			}

			regexInfo := ""
			if kw.IsRegex {
				regexInfo = " (正则)"
			}

			style := lipgloss.NewStyle().Background(kw.Color).Foreground(lipgloss.Color("#000000")).Padding(0, 1)
			line := fmt.Sprintf("%s[%s] %s%s", prefix, status, style.Render(kw.Pattern), regexInfo)
			b.WriteString(line)
			b.WriteString("\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(lipgloss.NewStyle().Faint(true).Render(
		"↑/↓: 选择 | Enter: 启用/禁用 | d: 删除 | Esc: 返回"))

	return b.String()
}

// 帮助界面视图
func (m Model) viewHelp() string {
	var b strings.Builder

	// 标题
	b.WriteString(lipgloss.NewStyle().
		Foreground(lipgloss.Color("#00FF00")).
		Bold(true).
		Render("📖 日志查看器使用帮助"))
	b.WriteString("\n\n")

	// 主要功能说明
	b.WriteString(lipgloss.NewStyle().
		Foreground(lipgloss.Color("#FFFF00")).
		Bold(true).
		Render("🔍 搜索功能:"))
	b.WriteString("\n")
	b.WriteString("  / 或 Enter  - 激活搜索输入框\n")
	b.WriteString("  输入关键字后按 Enter - 添加搜索关键字\n")
	b.WriteString("  Esc - 退出搜索输入状态\n")
	b.WriteString("  支持正则表达式搜索\n\n")

	b.WriteString(lipgloss.NewStyle().
		Foreground(lipgloss.Color("#FFFF00")).
		Bold(true).
		Render("📁 文件导航:"))
	b.WriteString("\n")
	b.WriteString("  ← / h - 切换到上一个日志文件\n")
	b.WriteString("  → / l - 切换到下一个日志文件\n")
	b.WriteString("  ↑ / k - 向上滚动\n")
	b.WriteString("  ↓ / j - 向下滚动\n\n")

	b.WriteString(lipgloss.NewStyle().
		Foreground(lipgloss.Color("#FFFF00")).
		Bold(true).
		Render("🔧 管理功能:"))
	b.WriteString("\n")
	b.WriteString("  Ctrl+K - 打开关键字管理界面\n")
	b.WriteString("  Ctrl+H - 显示此帮助信息\n")
	b.WriteString("  q 或 Ctrl+C - 退出程序\n\n")

	b.WriteString(lipgloss.NewStyle().
		Foreground(lipgloss.Color("#FFFF00")).
		Bold(true).
		Render("🎨 关键字管理:"))
	b.WriteString("\n")
	b.WriteString("  在关键字管理界面中:\n")
	b.WriteString("  ↑ / ↓ - 选择关键字\n")
	b.WriteString("  Enter - 启用/禁用关键字\n")
	b.WriteString("  d - 删除选中的关键字\n")
	b.WriteString("  Esc - 返回主界面\n\n")

	b.WriteString(lipgloss.NewStyle().
		Foreground(lipgloss.Color("#00FFFF")).
		Bold(true).
		Render("💡 使用技巧:"))
	b.WriteString("\n")
	b.WriteString("  • 支持多个关键字同时高亮显示\n")
	b.WriteString("  • 支持正则表达式模式匹配\n")
	b.WriteString("  • 大文件自动启用并发搜索优化\n")
	b.WriteString("  • 实时搜索带防抖机制，提升性能\n\n")

	// 底部提示
	b.WriteString(lipgloss.NewStyle().
		Foreground(lipgloss.Color("#888888")).
		Render("按 Esc 或 q 返回主界面"))

	return b.String()
}

// 高亮行（已废弃，现在直接在视图中使用searchEngine.HighlightMatches）
// func (m Model) highlightLine(line string, kw Keyword) string {
// 	return m.searchEngine.HighlightMatches(line, []Keyword{kw})
// }