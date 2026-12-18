package mcpserver

import (
	"fmt"
	"strings"
)

// FormatFallbackText produces a deterministic plain-text summary from a
// ResolvedIllustration for the LLM context window and terminal harnesses.
func FormatFallbackText(resolved *ResolvedIllustration) string {
	if resolved == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s, %d blocks)\n", resolved.Title, resolved.Mode, len(resolved.Blocks))
	for _, block := range resolved.Blocks {
		label := block.Title
		if label == "" {
			label = string(block.Kind)
		}
		fmt.Fprintf(&b, "- [%s] %s: %s", block.ID, label, block.Summary)
		if block.Status != StatusOK && block.Notice != "" {
			fmt.Fprintf(&b, " (%s: %s)", block.Status, block.Notice)
		}
		b.WriteByte('\n')
		if block.Note != "" {
			fmt.Fprintf(&b, "  Note: %s\n", block.Note)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
