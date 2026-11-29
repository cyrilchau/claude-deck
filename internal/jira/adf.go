package jira

import (
	"encoding/json"
	"fmt"
	"strings"
)

type adfNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Content []adfNode      `json:"content"`
	Marks   []struct {
		Type  string         `json:"type"`
		Attrs map[string]any `json:"attrs"`
	} `json:"marks"`
}

var inlineTypes = map[string]bool{
	"text": true, "hardBreak": true, "mention": true, "inlineCard": true,
	"emoji": true, "date": true, "status": true, "inlineExtension": true,
}

// ADFToText renders an Atlassian Document Format value as Markdown-ish plain text.
func ADFToText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var root adfNode
	if err := json.Unmarshal(raw, &root); err != nil {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
		return ""
	}
	return strings.TrimSpace(render(root))
}

func attr(n adfNode, k string) string {
	if v, ok := n.Attrs[k]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

func renderInline(nodes []adfNode) string {
	var b strings.Builder
	for _, n := range nodes {
		b.WriteString(render(n))
	}
	return b.String()
}

func renderBlocks(nodes []adfNode, sep string) string {
	parts := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if s := render(n); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, sep)
}

func renderChildren(n adfNode) string {
	for _, c := range n.Content {
		if !inlineTypes[c.Type] {
			return renderBlocks(n.Content, "\n\n")
		}
	}
	return renderInline(n.Content)
}

func render(n adfNode) string {
	switch n.Type {
	case "doc":
		return renderBlocks(n.Content, "\n\n")
	case "paragraph":
		return renderInline(n.Content)
	case "heading":
		level := 1
		if v, ok := n.Attrs["level"].(float64); ok && v >= 1 && v <= 6 {
			level = int(v)
		}
		return strings.Repeat("#", level) + " " + renderInline(n.Content)
	case "text":
		return renderText(n)
	case "hardBreak":
		return "\n"
	case "mention":
		t := attr(n, "text")
		if t == "" {
			t = attr(n, "id")
		}
		if !strings.HasPrefix(t, "@") {
			t = "@" + t
		}
		return t
	case "inlineCard":
		return attr(n, "url")
	case "emoji":
		if t := attr(n, "text"); t != "" {
			return t
		}
		return attr(n, "shortName")
	case "rule":
		return "---"
	case "codeBlock":
		return "```" + attr(n, "language") + "\n" + renderInline(n.Content) + "\n```"
	case "blockquote":
		inner := renderBlocks(n.Content, "\n\n")
		lines := strings.Split(inner, "\n")
		for i, l := range lines {
			lines[i] = strings.TrimRight("> "+l, " ")
		}
		return strings.Join(lines, "\n")
	case "bulletList", "orderedList":
		start := 1
		if v, ok := n.Attrs["order"].(float64); ok && v >= 0 {
			start = int(v)
		}
		items := make([]string, 0, len(n.Content))
		for i, item := range n.Content {
			prefix := "- "
			if n.Type == "orderedList" {
				prefix = fmt.Sprintf("%d. ", start+i)
			}
			items = append(items, indentItem(prefix, render(item)))
		}
		return strings.Join(items, "\n")
	case "listItem":
		return renderBlocks(n.Content, "\n")
	default:
		return renderChildren(n)
	}
}

func indentItem(prefix, body string) string {
	pad := strings.Repeat(" ", len(prefix))
	lines := strings.Split(body, "\n")
	for i := range lines {
		if i == 0 {
			lines[i] = prefix + lines[i]
		} else if lines[i] != "" {
			lines[i] = pad + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func renderText(n adfNode) string {
	t := n.Text
	for _, m := range n.Marks {
		switch m.Type {
		case "code":
			t = "`" + t + "`"
		case "strong":
			t = "**" + t + "**"
		case "em":
			t = "_" + t + "_"
		}
	}
	for _, m := range n.Marks {
		if m.Type == "link" {
			if href, ok := m.Attrs["href"].(string); ok && href != "" && href != n.Text {
				t = "[" + t + "](" + href + ")"
			}
		}
	}
	return t
}
