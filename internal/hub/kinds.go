package hub

import "strings"

// kindLabels are the app's names for herdr's agent kinds, where the kind
// alone isn't the product's name.
var kindLabels = map[string]string{
	"claude":   "Claude Code",
	"codex":    "Codex",
	"agy":      "Antigravity",
	"grok":     "Grok",
	"gemini":   "Gemini CLI",
	"copilot":  "Copilot CLI",
	"opencode": "OpenCode",
	"qwen":     "Qwen Code",
	"cursor":   "Cursor",
}

// kindTags are the short tags tab labels and push titles start with, so a
// glance tells which agent it is.
var kindTags = map[string]string{"claude": "[cc]", "codex": "[cdx]", "agy": "[agy]", "grok": "[grk]"}

// KindTag is the kind's tag, such as "[cdx]", or "" for a kind without one.
func KindTag(kind string) string { return kindTags[kind] }

// KindLabel is the app's name for an agent kind: its label, else the kind
// capitalised (kimi is Kimi), else "Terminal" for a pane with no agent.
func KindLabel(kind string) string {
	if l := kindLabels[kind]; l != "" {
		return l
	}
	if kind == "" {
		return "Terminal"
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}
