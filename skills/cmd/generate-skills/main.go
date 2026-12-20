package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/CtrlSpice/otel-desktop-viewer/skills"
)

func main() {
	for _, file := range skills.RenderSkills() {
		dir := filepath.Dir(file.Path)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "mkdir %s: %v\n", dir, err)
			os.Exit(1)
		}
		if err := os.WriteFile(file.Path, []byte(file.Content), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write %s: %v\n", file.Path, err)
			os.Exit(1)
		}
		fmt.Printf("wrote %s\n", file.Path)
	}
}
