package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Local references should work in a clean checkout without network access.
func TestProjectGuideLinks(t *testing.T) {
	links := regexp.MustCompile(`\]\(([^)]+)\)|(?:src|href)="([^"]+)"`)
	for _, file := range []string{"README.md", "CONTRIBUTING.md", "docs/setup.md", "docs/share.md"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range links.FindAllStringSubmatch(string(data), -1) {
			target := match[1] + match[2]
			if strings.Contains(target, "://") {
				continue
			}
			path, anchor, _ := strings.Cut(target, "#")
			if path == "" {
				path = file
			} else {
				path = filepath.Join(filepath.Dir(file), path)
			}
			if _, err := os.Stat(path); err != nil {
				t.Errorf("%s: %s: %v", file, target, err)
				continue
			}
			if anchor != "" {
				body, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				heading := "## " + strings.ReplaceAll(anchor, "-", " ") + "\n"
				if !strings.Contains(strings.ToLower(strings.ReplaceAll(string(body), "\r\n", "\n")), heading) {
					t.Errorf("%s: missing heading %s", file, target)
				}
			}
		}
	}
}
