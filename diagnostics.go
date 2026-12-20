package main

import (
	"fmt"
	"os"
	"runtime"
)

func runDoctor() {
	fmt.Printf("%s v%s · %s\nSettings file: %s\n", appName, version, runtime.Version(), configPath())
	if _, err := os.Stat(configDir()); err != nil {
		fmt.Println("Storage:", err)
	} else {
		fmt.Println("Storage available")
	}
	ai := resolveAIConfig(defaultOptions())
	if !ai.Available || ai.Provider == nil {
		fmt.Println("Choose an AI provider in Settings to test the connection.")
		return
	}
	fmt.Println("AI provider:", describeAI(ai))
	if response, err := testAI(ai); err != nil {
		fmt.Println("Connection failed:", err)
	} else {
		fmt.Println("Connected:", response)
	}
}
