package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestClassicMenuAliases(t *testing.T) {
	for _, alias := range []string{"menu", "ui", "workspace", "ws", "tui"} {
		t.Run(alias, func(t *testing.T) {
			cmd := exec.Command(testBin, alias)
			cmd.Env = append(os.Environ(), "NO_COLOR=1", "LEADFORGE_NO_ANIMATION=1")
			cmd.Stdin = strings.NewReader("q\n")
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("menu: %v %s", err, output)
			}
			text := string(output)
			if !strings.Contains(text, "Main menu") || !strings.Contains(text, "Verify an existing email list") || !strings.Contains(text, "Bye.") {
				t.Fatalf("classic menu missing: %s", text)
			}
			if strings.Contains(text, "\x1b[?1049h") {
				t.Fatal("entered fullscreen mode")
			}
		})
	}
}
