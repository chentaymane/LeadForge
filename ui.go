package main

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var logoLines = []string{
	"  ██╗     ███████╗ █████╗ ██████╗ ███████╗ ██████╗ ██████╗  ██████╗ ███████╗",
	"  ██║     ██╔════╝██╔══██╗██╔══██╗██╔════╝██╔═══██╗██╔══██╗██╔════╝ ██╔════╝",
	"  ██║     █████╗  ███████║██║  ██║█████╗  ██║   ██║██████╔╝██║  ███╗█████╗  ",
	"  ██║     ██╔══╝  ██╔══██║██║  ██║██╔══╝  ██║   ██║██╔══██╗██║   ██║██╔══╝  ",
	"  ███████╗███████╗██║  ██║██████╔╝██║     ╚██████╔╝██║  ██║╚██████╔╝███████╗",
	"  ╚══════╝╚══════╝╚═╝  ╚═╝╚═════╝ ╚═╝      ╚═════╝ ╚═╝  ╚═╝ ╚═════╝ ╚══════╝",
}

func supportsTrueColor() bool {
	ct := strings.ToLower(os.Getenv("COLORTERM"))
	if strings.Contains(ct, "truecolor") || strings.Contains(ct, "24bit") {
		return true
	}
	term := strings.ToLower(os.Getenv("TERM"))
	for _, marker := range []string{"truecolor", "24bit", "direct", "kitty", "alacritty", "wezterm", "ghostty", "iterm"} {
		if strings.Contains(term, marker) {
			return true
		}
	}
	return false
}

func hsvToRGB(h, s, v float64) (int, int, int) {
	h = math.Mod(h, 1)
	if h < 0 {
		h++
	}
	i := int(h * 6)
	f := h*6 - float64(i)
	p := v * (1 - s)
	q := v * (1 - f*s)
	t := v * (1 - (1-f)*s)
	var r, g, b float64
	switch i % 6 {
	case 0:
		r, g, b = v, t, p
	case 1:
		r, g, b = q, v, p
	case 2:
		r, g, b = p, v, t
	case 3:
		r, g, b = p, q, v
	case 4:
		r, g, b = t, p, v
	default:
		r, g, b = v, p, q
	}
	return int(r*255 + 0.5), int(g*255 + 0.5), int(b*255 + 0.5)
}

func ansiForeground(r, g, b int, trueColor bool) string {
	if trueColor {
		return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", r, g, b)
	}
	ri := int(math.Round(float64(r) / 255 * 5))
	gi := int(math.Round(float64(g) / 255 * 5))
	bi := int(math.Round(float64(b) / 255 * 5))
	return fmt.Sprintf("\x1b[38;5;%dm", 16+36*ri+6*gi+bi)
}

// gradientLine renders one logo row with a moving hue wave. frame/totalFrames
// drive the real-time motion; the same function produces a static frame when
// colors are disabled or the output is not a terminal.
func gradientLine(line string, frame, row, totalFrames int) string {
	if !colorEnabled {
		return line
	}
	trueColor := supportsTrueColor()
	t := 0.0
	if totalFrames > 1 {
		t = float64(frame) / float64(totalFrames)
	}
	phase := t * math.Pi * 6
	var sb strings.Builder
	col := 0
	for _, ch := range line {
		if ch == ' ' || ch == '\t' {
			sb.WriteRune(ch)
			col++
			continue
		}
		wave := float64(col)*0.12 + float64(row)*0.42 + phase
		hue := 0.60 + 0.17*math.Sin(wave)
		shimmer := 0.78 + 0.22*math.Pow(math.Max(0, math.Sin(wave*0.5+phase*0.5)), 2)
		r, g, b := hsvToRGB(hue, 0.68, shimmer)
		sb.WriteString(ansiForeground(r, g, b, trueColor))
		sb.WriteRune(ch)
		sb.WriteString("\x1b[0m")
		col++
	}
	return sb.String()
}

func bannerAnimates() bool {
	if !colorEnabled || !isTerminal(os.Stdout) {
		return false
	}
	if os.Getenv("CI") != "" || os.Getenv("LEADFORGE_NO_ANIMATION") != "" {
		return false
	}
	switch strings.ToLower(os.Getenv("NO_COLOR")) {
	case "1", "true", "yes":
		return false
	}
	return true
}

func printBanner(subtitle string) {
	fmt.Println()
	if bannerAnimates() {
		const frames = 20
		fmt.Print("\x1b[?25l")
		defer fmt.Print("\x1b[?25h")
		for f := 0; f < frames; f++ {
			if f > 0 {
				fmt.Printf("\x1b[%dA", len(logoLines))
			}
			for row, line := range logoLines {
				fmt.Println(gradientLine(line, f, row, frames))
			}
			time.Sleep(42 * time.Millisecond)
		}
	} else {
		for row, line := range logoLines {
			fmt.Println(gradientLine(line, 0, row, 1))
		}
	}
	sub := dim(appName + " v" + version + " — open-source AI lead discovery")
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
	fmt.Println()
	label := bold(title)
	pad := 56 - len([]rune(title))
	if pad < 4 {
		pad = 4
	}
	fmt.Println(dim("╭─ ") + label + dim(" "+strings.Repeat("─", pad)+"╮"))
	for i, o := range options {
		fmt.Printf("%s %s  %s\n", dim("│"), bold(cyan(fmt.Sprintf("%2d", i+1))), o)
	}
	fmt.Println(dim("╰" + strings.Repeat("─", 60) + "╯"))
	for {
		fmt.Printf("\n%s %s ", cyan("›"), dim(fmt.Sprintf("choose 1-%d · q to go back", len(options))))
		ans := strings.ToLower(p.readLine())
		if ans == "q" || ans == "quit" || ans == "exit" || ans == "b" || ans == "back" || ans == "0" {
			return -1
		}
		n, err := strconv.Atoi(ans)
		if err == nil && n >= 1 && n <= len(options) {
			return n - 1
		}
		if p.closed {
			return -1
		}
		fmt.Println(red("  Invalid choice — enter a number between 1 and " + strconv.Itoa(len(options)) + "."))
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
	if sender, err := resolveSenderConfig(); err == nil && sender.Host != "" {
		fmt.Printf("  %s %s:%d (%s)\n", dim("SMTP server :"), terminalText(sender.Host), sender.Port, sender.TLS)
		fmt.Printf("  %s %s\n", dim("SMTP from   :"), terminalText(sender.From))
		fmt.Printf("  %s %s\n", dim("SMTP secret :"), onOff(os.Getenv("LEADFORGE_SMTP_PASSWORD") != ""))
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

func onOff(v bool) string {
	if v {
		return green("on")
	}
	return dim("off")
}
