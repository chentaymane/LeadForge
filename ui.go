package main

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
)

var logoLines = []string{
	"  __  __       _ _    ____                           ",
	" |  \\/  | __ _(_) |  / ___|  ___ _ __ __ _ _ __   ___ _ __ ",
	" | |\\/| |/ _` | | |  \\___ \\ / __| '__/ _` | '_ \\ / _ \\ '__|",
	" | |  | | (_| | | |   ___) | (__| | | (_| | |_) |  __/ |   ",
	" |_|  |_|\\__,_|_|_|  |____/ \\___|_|  \\__,_| .__/ \\___|_|   ",
	"                                          |_|              ",
}

func printBanner(subtitle string) {
	fmt.Println()
	for _, line := range logoLines {
		fmt.Println(cyan(line))
	}
	sub := dim(appName + " — open-source AI lead discovery")
	if subtitle != "" {
		sub += "  " + bold(subtitle)
	}
	fmt.Println("  " + sub)
	fmt.Println()
}

func hr(label string) {
	const width = 64
	if label == "" {
		fmt.Println(dim(strings.Repeat("─", width)))
		return
	}
	pad := width - len([]rune(label)) - 4
	if pad < 0 {
		pad = 0
	}
	fmt.Println(dim("── ") + bold(label) + dim(" "+strings.Repeat("─", pad)))
}

type Prompter struct {
	r      *bufio.Reader
	closed bool
}

func newPrompter() *Prompter {
	return &Prompter{r: bufio.NewReader(os.Stdin)}
}

func (p *Prompter) readLine() string {
	if p.closed {
		return ""
	}
	line, err := p.r.ReadString('\n')
	if err != nil {
		p.closed = true
	}
	return strings.TrimSpace(line)
}

func (p *Prompter) ask(q, def string) string {
	suffix := ""
	if def != "" {
		suffix = dim(" (" + def + ")")
	}
	fmt.Printf("%s %s%s %s ", cyan("?"), q, suffix, dim("›"))
	ans := p.readLine()
	if ans == "" {
		return def
	}
	return ans
}

func (p *Prompter) confirm(q string, def bool) bool {
	hint := "y/N"
	if def {
		hint = "Y/n"
	}
	fmt.Printf("%s %s %s %s ", cyan("?"), q, dim("("+hint+")"), dim("›"))
	ans := strings.ToLower(p.readLine())
	if ans == "" {
		return def
	}
	return ans == "y" || ans == "yes" || ans == "o" || ans == "oui"
}

func (p *Prompter) selectOption(title string, options []string) int {
	fmt.Println("\n" + bold(title))
	for i, o := range options {
		fmt.Printf("  %s. %s\n", cyan(fmt.Sprintf("%2d", i+1)), o)
	}
	for {
		fmt.Printf("\n%s %s ", cyan("›"), dim(fmt.Sprintf("choose 1-%d", len(options))))
		ans := p.readLine()
		if ans == "q" || ans == "quit" || ans == "exit" {
			return -1
		}
		n, err := strconv.Atoi(ans)
		if err == nil && n >= 1 && n <= len(options) {
			return n - 1
		}
		if p.closed {
			return -1
		}
		fmt.Println(yellow("  Invalid choice."))
	}
}

func printConfigStatus(cfg Config, ai AIConfig) {
	hr("Configuration")
	fmt.Printf("  %s %s\n", dim("Config file :"), configPath())
	if ai.Available && ai.Provider != nil {
		fmt.Printf("  %s %s\n", dim("AI provider :"), green(ai.Provider.Label))
		fmt.Printf("  %s %s\n", dim("AI model    :"), ai.Model)
		fmt.Printf("  %s %s\n", dim("AI base URL :"), ai.BaseURL)
		if ai.Provider.Auth != "none" {
			fmt.Printf("  %s %s\n", dim("AI key      :"), maskKey(ai.Key))
		}
		envs := "none needed (local)"
		if len(ai.Provider.Env) > 0 {
			envs = strings.Join(ai.Provider.Env, ", ")
		}
		fmt.Printf("  %s %s\n", dim("AI env vars :"), envs)
	} else {
		fmt.Printf("  %s %s\n", dim("AI provider :"), yellow("not configured"))
	}
	fmt.Println()
}

func printProviders(ai AIConfig) {
	hr("AI providers — add a key with \"" + appCommand + " setup\" or an env var")
	for _, p := range providerList {
		active := ai.Available && ai.Provider != nil && ai.Provider.Key == p.Key
		dot := dim("○")
		if active {
			dot = green("●")
		}
		model := firstNonEmpty(p.Model, "model: set during setup")
		fmt.Printf("  %s %-12s %-28s %s\n", dot, bold(p.Key), p.Label, dim(model))
		keyInfo := "no key needed (local)"
		if len(p.Env) > 0 {
			keyInfo = strings.Join(p.Env, " | ")
		}
		fmt.Printf("      %s %s\n", dim("key:"), keyInfo)
	}
	fmt.Println()
	fmt.Println(dim("  TokenRouter, FreeLLMAPI, OmniRouter and 9Router are preconfigured — just add their key/base in setup."))
	fmt.Println(dim("  Any OpenAI-compatible endpoint also works: " + appCommand + " setup --ai-provider custom --ai-base <url> --ai-key <key> --ai-model <model>"))
	fmt.Println()
}

func runDoctor() {
	printBanner("Doctor")
	fmt.Printf("  %s %s v%s\n", dim("Product:"), appName, version)
	fmt.Printf("  %s %s\n", dim("Runtime:"), runtime.Version())
	fmt.Printf("  %s %s\n", dim("Config :"), configPath())
	if _, err := os.Stat(configDir()); err == nil {
		fmt.Printf("  %s %s\n", dim("Storage:"), green("available"))
	} else if os.IsNotExist(err) {
		fmt.Printf("  %s %s\n", dim("Storage:"), yellow("not created yet (will be created on setup)"))
	} else {
		fmt.Printf("  %s %s\n", dim("Storage:"), red(err.Error()))
	}
	ai := resolveAIConfig(defaultOptions())
	if !ai.Available || ai.Provider == nil {
		fmt.Printf("  %s %s\n", dim("AI      :"), yellow("not configured"))
		fmt.Println(dim("\n  Run `leadforge setup` or use a local Ollama/LM Studio provider."))
		return
	}
	fmt.Printf("  %s %s\n", dim("AI      :"), describeAI(ai))
	fmt.Printf("  %s ", dim("Connection:"))
	if response, err := testAI(ai); err != nil {
		fmt.Printf("%s %s\n", red("failed"), err.Error())
	} else {
		fmt.Printf("%s %s\n", green("healthy"), dim(response))
	}
}

func setupWizard(flags *Options) error {
	cfg := loadConfig()
	current := cfg.AI
	prompt := newPrompter()

	providerKey := ""
	if flags != nil && flags.AIProvider != "" && getProvider(flags.AIProvider) != nil {
		providerKey = getProvider(flags.AIProvider).Key
	} else if flags != nil && flags.AIKey != "" {
		providerKey = detectProvider(flags.AIKey, flags.AIBase)
	}
	if providerKey == "" {
		fmt.Println("\n" + bold("AI provider setup"))
		fmt.Println(dim("  Store an API key locally — used for query expansion, AI email extraction,"))
		fmt.Println(dim("  personal-email review and outreach drafts. Saved in your home folder."))
		var options []string
		for _, p := range providerList {
			env := "no key needed"
			if len(p.Env) > 0 {
				env = "env: " + strings.Join(p.Env, " / ")
			}
			options = append(options, fmt.Sprintf("%s — %s %s %s", p.Label, firstNonEmpty(p.Model, "set model"), dim("·"), dim(env)))
		}
		idx := prompt.selectOption("Select a provider:", options)
		if idx < 0 {
			return nil
		}
		providerKey = providerList[idx].Key
	}
	p := getProvider(providerKey)
	if p == nil {
		return fmt.Errorf("unknown provider")
	}
	needsKey := p.Auth != "none"
	needsBase := p.Base == "" || providerKey == "custom" || providerKey == "azure"

	baseURL := ""
	model := ""
	apiKey := ""
	if flags != nil {
		baseURL = flags.AIBase
		model = flags.AIModel
		apiKey = flags.AIKey
	}
	interactive := flags == nil || (flags.AIKey == "" && flags.AIModel == "" && flags.AIBase == "" && flags.AIProvider == "")
	if current != nil && current.Provider == providerKey {
		if baseURL == "" {
			baseURL = current.Base
		}
		if model == "" {
			model = current.Model
		}
		if apiKey == "" {
			apiKey = current.Key
		}
	}
	if baseURL == "" {
		baseURL = p.Base
	}
	if model == "" {
		model = p.Model
	}

	if needsBase && (flags == nil || flags.AIBase == "") {
		hint := "API base URL (OpenAI-compatible, e.g. https://host/v1)"
		if providerKey == "azure" {
			hint = "Azure OpenAI base URL (https://<resource>.openai.azure.com/openai/v1)"
		}
		def := baseURL
		if def == "" && providerKey == "custom" {
			def = "https://api.example.com/v1"
		}
		baseURL = prompt.ask(hint, def)
	}
	if interactive || model == "" {
		label := "Model name"
		if providerKey == "azure" {
			label = "Deployment / model name"
		}
		model = prompt.ask(label, model)
	}
	if needsKey {
		if apiKey != "" {
			if interactive {
				if !prompt.confirm("Use saved key "+maskKey(apiKey)+"?", true) {
					apiKey = prompt.ask("Paste your API key", "")
				}
			}
		} else {
			envHint := ""
			if len(p.Env) > 0 {
				envHint = dim(" (or set " + p.Env[0] + ")")
			}
			fmt.Printf("%s %s%s %s ", cyan("?"), "Paste your API key", envHint, dim("›"))
			apiKey = prompt.readLine()
		}
	}
	if needsKey && apiKey == "" {
		fmt.Println(red("No API key provided — nothing saved."))
		return nil
	}

	candidate := AIConfig{Provider: p, Key: apiKey, BaseURL: baseURL, Model: model}
	fmt.Printf("\n%s to %s (%s) ...\n", cyan("Testing connection"), p.Label, model)
	if out, err := testAI(candidate); err != nil {
		fmt.Printf("  %s %s\n", red("✗"), err.Error())
		fmt.Println(yellow("  Saving anyway — you can re-run \"" + appCommand + " setup\" to fix it."))
	} else {
		fmt.Printf("  %s AI responded: %s\n", green("✓"), dim(out))
	}

	cfg.AI = &AISaved{Provider: providerKey, Key: apiKey, Base: baseURL, Model: model}
	if err := saveConfig(cfg); err != nil {
		return err
	}
	fmt.Printf("\n%s AI config → %s\n", green("Saved"), configPath())
	fmt.Println(dim(fmt.Sprintf("  Provider: %s · Model: %s", p.Label, model)))
	return nil
}

func interactiveMenu() {
	printBanner("")
	ai := resolveAIConfig(defaultOptions())
	if ai.Available {
		fmt.Printf("  %s %s\n", dim("AI:"), green(describeAI(ai)))
	} else {
		fmt.Printf("  %s %s %s\n", dim("AI:"), yellow("not configured"), dim("— run setup (option 5) to add an AI key"))
	}
	fmt.Println()

	prompt := newPrompter()
	for {
		options := []string{
			"Find leads by niche      " + dim("(search the web for businesses, scrape everything)"),
			"Find buyers for a product" + dim("  (e.g. coloring books → bookstores, gift shops...)"),
			"Scrape website(s)        " + dim("(one or more URLs)"),
			"AI AGENT deep search     " + dim("(AI hunts personal emails step-by-step)"),
			"Setup AI provider        " + dim("(add / change your API key)"),
			"Show configuration",
			"Show AI providers & key env vars",
			"Run diagnostics         " + dim("(configuration, storage, AI connectivity)"),
			"Exit",
		}
		choice := prompt.selectOption("Main menu", options)
		if choice < 0 || choice == len(options)-1 {
			fmt.Println(dim("\nBye.\n"))
			return
		}
		runMenuChoice(prompt, choice, &ai)
	}
}

func runMenuChoice(prompt *Prompter, choice int, ai *AIConfig) {
	switch choice {
	case 0, 1, 2, 3:
		o := defaultOptions()
		isAgent := choice == 3
		if isAgent {
			o.Agent = true
			fmt.Println(dim("\n  Agent mode: the AI decides each step (search, deep-crawl contact/team pages,"))
			fmt.Println(dim("  person lookups, pattern generation + verification) until it finds personal emails.\n"))
		}
		menuIdx := choice
		if isAgent {
			menuIdx = prompt.selectOption("What should the agent hunt?", []string{
				"Businesses in a niche      (search the web + scrape)",
				"Buyers for a product      (e.g. coloring books → bookstores, gift shops)",
				"Specific website(s)       (crawl these URLs deeply)",
			})
			if menuIdx < 0 {
				return
			}
		}
		kind := menuIdx
		if kind == 0 {
			o.Niche = prompt.ask("Niche or search query", "")
			if o.Niche == "" {
				fmt.Println(yellow("  A niche query is required."))
				return
			}
		} else if kind == 1 {
			o.Buyers = true
			o.Niche = prompt.ask("Your product / niche (e.g. coloring books)", "")
			if o.Niche == "" {
				fmt.Println(yellow("  A product is required."))
				return
			}
			o.Location = prompt.ask("Location (city / country, optional)", "")
		} else {
			urls := prompt.ask("Website URL(s), comma-separated", "")
			if urls == "" {
				fmt.Println(yellow("  At least one URL is required."))
				return
			}
			for _, u := range strings.Split(urls, ",") {
				u = strings.TrimSpace(u)
				if u != "" {
					o.Urls = append(o.Urls, u)
				}
			}
		}
		if o.Niche != "" {
			if n, err := strconv.Atoi(prompt.ask("Max business results", "12")); err == nil && n > 0 {
				o.Limit = n
			}
		}
		if n, err := strconv.Atoi(prompt.ask("Max pages per business", "14")); err == nil && n > 0 {
			o.MaxPages = n
		}
		o.Verify = prompt.confirm("Verify emails (MX + Gravatar, and SMTP-check guessed addresses)?", false)
		if o.Verify {
			o.GuessUnverified = prompt.confirm("If a mail server refuses verification, keep the single best guess per person?", false)
		}
		useAI := false
		if ai.Available {
			useAI = prompt.confirm("Use AI assistance (queries, extraction, personal-email QA)?", true)
		}
		if isAgent || useAI {
			if prompt.confirm("Generate personalized outreach drafts?", false) {
				o.Pitch = prompt.ask("What are you selling? (one line)", "")
			}
		}
		if isAgent {
			if n, err := strconv.Atoi(prompt.ask("Max agent steps", strconv.Itoa(o.AgentSteps))); err == nil && n > 0 {
				if n > 40 {
					n = 40
				}
				o.AgentSteps = n
			}
			useAI = true
		}
		layoutIdx := prompt.selectOption("Output rows:", []string{
			"One row per email (lead)",
			"One row per business (business)",
		})
		if layoutIdx == 1 {
			o.Layout = "business"
		}
		presetIdx := prompt.selectOption("What do you want in the output?", []string{
			"Full details",
			"CRM essentials (name, email, phone, website, socials, score)",
			"Emails only (business, email, contact)",
			"Outreach drafts (contact email + subject + message)",
		})
		presets := []string{"full", "crm", "emails", "outreach"}
		if presetIdx >= 0 && presetIdx < len(presets) {
			o.Preset = presets[presetIdx]
		}
		o.Format = prompt.ask("Output formats (all = csv,xlsx,json,jsonl,html,md,txt,tsv, or list e.g. csv,xlsx)", "all")
		o.Out = prompt.ask("Output file basename", "leads")
		o.OutDir = prompt.ask("Output folder (blank = current folder; falls back if read-only)", "")
		o.AI = useAI
		o.NoAI = !useAI
		o.AIQa = useAI
		o.AIExtract = useAI
		o.AIQueries = useAI
		fmt.Println()
		runOptions(o)
		fmt.Println()
	case 4:
		_ = setupWizard(nil)
		*ai = resolveAIConfig(defaultOptions())
	case 5:
		cfg := loadConfig()
		printConfigStatus(cfg, resolveAIConfig(defaultOptions()))
	case 6:
		printProviders(resolveAIConfig(defaultOptions()))
	case 7:
		runDoctor()
	}
}
