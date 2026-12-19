package main

import "time"

type SiteFailure struct {
	Seed  string `json:"seed"`
	Error string `json:"error"`
}

type Lead struct {
	Email              string
	Local              string
	Domain             string
	Kind               string // "personal" or "role"
	IsRole             bool
	IsPersonal         bool
	IsFreeMail         bool
	Confidence         float64
	Site               string
	Sources            []string
	Context            []string
	PersonName         string
	PersonRole         string
	Verified           *bool
	MXValid            *bool
	Gravatar           *bool
	SMTP               string
	VerificationStatus string
	VerificationReason string
	Disposable         bool
	AIVerdict          string
	AIReason           string
	AIConfidence       *float64
	AIExtracted        bool
	PatternGuess       bool
	Score              int
}

type Outreach struct {
	Subject string
	Body    string
}

type Business struct {
	Site        string
	Name        string
	Description string
	Category    string
	Phone       string
	Address     string
	City        string
	Country     string
	Socials     map[string]string
	Email       string
	Score       int
	Verified    bool
	Leads       []*Lead
	Outreach    *Outreach
}

type Options struct {
	Urls               []string
	Files              []string
	Niche              string
	Buyers             bool
	Location           string
	Names              []string
	NameFiles          []string
	Domain             string
	Target             int
	Duration           time.Duration
	ArgumentErrors     []string
	Limit              int
	MaxPages           int
	Probe              bool
	Sitemap            bool
	JS                 bool
	RespectRobots      bool
	DelayMs            int
	TimeoutSec         float64
	Out                string
	OutDir             string
	Layout             string
	Preset             string
	Fields             []string
	Format             string
	Concurrency        int
	Verify             bool
	Strict             bool
	KeepOffDomain      bool
	IncludeRole        bool
	MinScore           int
	Quiet              bool
	PrintJSON          bool
	IncludeDirectories bool
	Reader             bool
	Guess              bool
	GuessUnverified    bool
	EmailSearch        bool
	SMTP               bool
	AI                 bool
	NoAI               bool
	AIKey              string
	AIProvider         string
	AIModel            string
	AIBase             string
	AIQueries          bool
	AIExtract          bool
	AIQa               bool
	Pitch              string
	Agent              bool
	AgentSteps         int
	Menu               bool
	Help               bool
	Version            bool
}

func defaultOptions() *Options {
	return &Options{
		Limit:       12,
		MaxPages:    14,
		Probe:       true,
		Sitemap:     true,
		JS:          true,
		DelayMs:     150,
		TimeoutSec:  15,
		Out:         "leads",
		Layout:      "lead",
		Preset:      "full",
		Format:      "all",
		Concurrency: 6,
		Reader:      true,
		Guess:       true,
		EmailSearch: true,
		SMTP:        true,
		AIQueries:   true,
		AIExtract:   true,
		AIQa:        true,
		AgentSteps:  14,
	}
}

type Page struct {
	URL     string
	HTML    string
	IsAsset bool
}

type SearchResult struct {
	URL     string
	Title   string
	Snippet string
}
