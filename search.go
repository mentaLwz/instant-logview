package main

import (
	"regexp"
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"
)

// 搜索引擎
type SearchEngine struct {
	mu       sync.RWMutex
	patterns map[string]*regexp.Regexp
}

// 创建新的搜索引擎
func NewSearchEngine() *SearchEngine {
	return &SearchEngine{
		patterns: make(map[string]*regexp.Regexp),
	}
}

// 编译正则表达式模式
func (se *SearchEngine) CompilePattern(pattern string, isRegex bool) error {
	se.mu.Lock()
	defer se.mu.Unlock()
	
	if isRegex {
		// 验证正则表达式语法
		regex, err := regexp.Compile(pattern)
		if err != nil {
			// 如果正则表达式无效，尝试作为普通字符串处理
			escaped := regexp.QuoteMeta(pattern)
			regex, err = regexp.Compile("(?i)" + escaped)
			if err != nil {
				return err
			}
		}
		se.patterns[pattern] = regex
	} else {
		// 对于非正则表达式，转义特殊字符
		escaped := regexp.QuoteMeta(pattern)
		regex, err := regexp.Compile("(?i)" + escaped) // 不区分大小写
		if err != nil {
			return err
		}
		se.patterns[pattern] = regex
	}
	
	return nil
}

// 移除模式
func (se *SearchEngine) RemovePattern(pattern string) {
	se.mu.Lock()
	defer se.mu.Unlock()
	delete(se.patterns, pattern)
}

// 搜索单行
func (se *SearchEngine) SearchLine(line string, pattern string) bool {
	se.mu.RLock()
	defer se.mu.RUnlock()
	
	if regex, exists := se.patterns[pattern]; exists {
		return regex.MatchString(line)
	}
	
	// 如果没有编译的正则表达式，使用简单的字符串匹配
	return strings.Contains(strings.ToLower(line), strings.ToLower(pattern))
}

// 高亮匹配的文本
func (se *SearchEngine) HighlightMatches(line string, keywords []Keyword) string {
	se.mu.RLock()
	defer se.mu.RUnlock()
	
	result := line
	
	for _, kw := range keywords {
		if !kw.Enabled {
			continue
		}
		
		if regex, exists := se.patterns[kw.Pattern]; exists {
			// 使用正则表达式进行匹配和替换
			result = regex.ReplaceAllStringFunc(result, func(match string) string {
				return applyHighlight(match, kw.Color)
			})
		} else {
			// 简单字符串替换
			if strings.Contains(strings.ToLower(result), strings.ToLower(kw.Pattern)) {
				// 保持原始大小写进行替换
				result = replaceIgnoreCase(result, kw.Pattern, applyHighlight(kw.Pattern, kw.Color))
			}
		}
	}
	
	return result
}

// 过滤内容
func (se *SearchEngine) FilterContent(lines []string, keywords []Keyword, searchTerm string) []string {
	if len(keywords) == 0 && searchTerm == "" {
		return lines
	}
	
	var filtered []string
	
	// 编译搜索词的正则表达式（如果需要）
	var searchRegex *regexp.Regexp
	if searchTerm != "" {
		// 检查搜索词是否包含正则表达式特殊字符
		isSearchRegex := strings.ContainsAny(searchTerm, ".*+?^${}()|[]\\")
		if isSearchRegex {
			var err error
			searchRegex, err = regexp.Compile(searchTerm)
			if err != nil {
				// 如果正则表达式无效，作为普通字符串处理
				escaped := regexp.QuoteMeta(searchTerm)
				searchRegex, _ = regexp.Compile("(?i)" + escaped)
			}
		} else {
			// 普通字符串搜索，不区分大小写
			escaped := regexp.QuoteMeta(searchTerm)
			searchRegex, _ = regexp.Compile("(?i)" + escaped)
		}
	}
	
	for _, line := range lines {
		match := false
		
		// 检查搜索词
		if searchRegex != nil {
			if searchRegex.MatchString(line) {
				match = true
			}
		}
		
		// 检查关键字
		for _, kw := range keywords {
			if kw.Enabled && se.SearchLine(line, kw.Pattern) {
				match = true
				break
			}
		}
		
		// 如果没有搜索条件，显示所有行
		if len(keywords) == 0 && searchTerm == "" {
			match = true
		}
		
		if match {
			filtered = append(filtered, line)
		}
	}
	
	return filtered
}

// 应用高亮样式
func applyHighlight(text string, color lipgloss.Color) string {
	style := lipgloss.NewStyle().Background(color).Foreground(lipgloss.Color("#000000"))
	return style.Render(text)
}

// 忽略大小写的字符串替换
func replaceIgnoreCase(s, old, new string) string {
	lowerS := strings.ToLower(s)
	lowerOld := strings.ToLower(old)
	
	result := s
	start := 0
	
	for {
		index := strings.Index(lowerS[start:], lowerOld)
		if index == -1 {
			break
		}
		
		actualIndex := start + index
		original := s[actualIndex : actualIndex+len(old)]
		result = result[:actualIndex] + strings.Replace(result[actualIndex:], original, new, 1)
		
		start = actualIndex + len(new)
		lowerS = strings.ToLower(result)
	}
	
	return result
}

// 并发搜索优化（用于大文件）
func (se *SearchEngine) ConcurrentSearch(lines []string, keywords []Keyword, searchTerm string) []string {
	if len(lines) < 1000 {
		// 小文件直接使用普通搜索
		return se.FilterContent(lines, keywords, searchTerm)
	}
	
	// 大文件使用并发搜索
	numWorkers := 4
	if len(lines) < 4000 {
		numWorkers = 2
	}
	
	type searchResult struct {
		index int
		lines []string
	}
	
	var wg sync.WaitGroup
	resultChan := make(chan searchResult, numWorkers)
	chunkSize := len(lines) / numWorkers
	
	for i := 0; i < numWorkers; i++ {
		start := i * chunkSize
		end := start + chunkSize
		if i == numWorkers-1 {
			end = len(lines)
		}
		
		wg.Add(1)
		go func(chunk []string, index int) {
			defer wg.Done()
			result := se.FilterContent(chunk, keywords, searchTerm)
			resultChan <- searchResult{index: index, lines: result}
		}(lines[start:end], i)
	}
	
	go func() {
		wg.Wait()
		close(resultChan)
	}()
	
	// 按顺序收集结果
	results := make([][]string, numWorkers)
	for result := range resultChan {
		results[result.index] = result.lines
	}
	
	var filtered []string
	for _, chunk := range results {
		filtered = append(filtered, chunk...)
	}
	
	return filtered
}