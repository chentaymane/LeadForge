package main

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

// Include redistribution notices in installed binaries as well as source.
//
//go:embed third_party
var thirdPartyNotices embed.FS

func printLicenses() {
	_ = fs.WalkDir(thirdPartyNotices, "third_party", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || strings.HasSuffix(path, "README.md") {
			return nil
		}
		data, err := thirdPartyNotices.ReadFile(path)
		if err != nil {
			return err
		}
		fmt.Printf("\n--- %s ---\n%s\n", path, data)
		return nil
	})
}
