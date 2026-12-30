package main

import (
	"fmt"
	"os"
	"runtime"
)

func runDoctor() error {
	fmt.Printf("%s v%s · %s\nSettings file: %s\n", appName, version, runtime.Version(), configPath())
	if err := os.MkdirAll(configDir(), 0700); err != nil {
		return fmt.Errorf("open settings folder: %w", err)
	}
	if !dirWritable(configDir()) {
		return fmt.Errorf("cannot write to the settings folder %s", configDir())
	}
	fmt.Println("Settings folder is writable.")
	ai := resolveAIConfig(defaultOptions())
	if !ai.Available || ai.Provider == nil {
		fmt.Println("Choose an AI provider in Settings to test the connection.")
		return nil
	}
	fmt.Println("AI provider:", describeAI(ai))
	response, err := testAI(ai)
	if err != nil {
		return fmt.Errorf("AI connection failed: %w", err)
	}
	fmt.Println("Connected:", response)
	return nil
}
