package builtins

// rg_json.go：rg --json 的结构化输出（ripgrep JSON message 流的子集）。
//
// 存在的理由：平台 fs 工具需要带行号/上下文标记的结构化结果，文本输出
// 还要再解析一遍。输出对齐原生 rg 的 message 形态（begin/match/context/
// end，path/lines 均为 {"text": ...}），但只是子集：
//   - 不含 absolute_offset / submatches 明细 / end 的统计字段；
//   - 无命中文件不产生任何 message（原生同样如此）；
//   - 不支持 --count / --only-matching / --files-with-matches /
//     --files-without-match / --quiet（解析期显式报错，不静默降级）。
// 消费方（fs 工具适配层）按行 json.Unmarshal 即可。

import (
	"bytes"
	"encoding/json"
)

type rgJSONText struct {
	Text string `json:"text"`
}

type rgJSONData struct {
	Path       *rgJSONText `json:"path,omitempty"`
	Lines      *rgJSONText `json:"lines,omitempty"`
	LineNumber *int        `json:"line_number,omitempty"`
	Reason     string      `json:"reason,omitempty"`
	// Submatches 恒为空数组：保留字段形态，明细不实现。
	Submatches []any `json:"submatches,omitempty"`
}

type rgJSONMessage struct {
	Type string     `json:"type"`
	Data rgJSONData `json:"data"`
}

func rgJSONWrite(buf *bytes.Buffer, typ string, data rgJSONData) {
	encoded, err := json.Marshal(rgJSONMessage{Type: typ, Data: data})
	if err != nil {
		return
	}
	buf.Write(encoded)
	buf.WriteByte('\n')
}

// rgJSONPathMessage 是 --files --json 的文件路径 message（原生 rg 不支持
// --files --json；这是本实现的扩展，供 fs 工具统一用 JSON 消费两种模式）。
func rgJSONPathMessage(name string) string {
	var buf bytes.Buffer
	rgJSONWrite(&buf, "path", rgJSONData{Path: &rgJSONText{Text: name}})
	return buf.String()
}

// rgJSONSkipMessage 是嗅探跳过的扩展 message（原生 rg 无此类型，消费方可
// 忽略）。二进制跳过不产生 message（与文本模式一致，保持安静）；minified
// 与超大小上限各发一条，供 fs 工具聚合成 note。
func rgJSONSkipMessage(name, reason string) string {
	var buf bytes.Buffer
	rgJSONWrite(&buf, "skip", rgJSONData{Path: &rgJSONText{Text: name}, Reason: reason})
	return buf.String()
}

// rgJSONSearch 扫描单文件并产出 JSON message 流，返回输出与是否有选中行。
// 选中语义与 grepSearchContent 一致：invert 反选、maxCount 截断、
// before/after context 以选中行为中心展开（上下文区相邻即连续输出）。
func rgJSONSearch(data []byte, name string, matcher grepMatcher, opts *grepOptions) (string, bool) {
	lines := textLines(data)
	selected := make([]bool, len(lines))
	selectedCount := 0
	matched := false
	for i, line := range lines {
		if opts.maxCountSet && selectedCount >= opts.maxCount {
			break
		}
		matches := matcher.FindAllStringIndex(line, -1)
		if (len(matches) > 0) != opts.invert {
			selected[i] = true
			selectedCount++
			matched = true
		}
	}
	if !matched {
		return "", false
	}

	contextLine := make([]bool, len(lines))
	if opts.beforeContext > 0 || opts.afterContext > 0 {
		for i, sel := range selected {
			if !sel {
				continue
			}
			lo := i - opts.beforeContext
			if lo < 0 {
				lo = 0
			}
			hi := i + opts.afterContext
			if hi >= len(lines) {
				hi = len(lines) - 1
			}
			for j := lo; j <= hi; j++ {
				if !selected[j] {
					contextLine[j] = true
				}
			}
		}
	}

	path := &rgJSONText{Text: name}
	var buf bytes.Buffer
	rgJSONWrite(&buf, "begin", rgJSONData{Path: path})
	for i, line := range lines {
		typ := ""
		switch {
		case selected[i]:
			typ = "match"
		case contextLine[i]:
			typ = "context"
		default:
			continue
		}
		lineNumber := i + 1
		rgJSONWrite(&buf, typ, rgJSONData{
			Path:       path,
			Lines:      &rgJSONText{Text: line + "\n"},
			LineNumber: &lineNumber,
			Submatches: []any{},
		})
	}
	rgJSONWrite(&buf, "end", rgJSONData{Path: path})
	return buf.String(), true
}
