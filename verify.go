package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

type VerifyResult struct {
	MXValid  bool
	MXRecord []string
	Gravatar *bool
	Verified bool
}

type SMTPResult struct {
	Status string // valid | invalid | unknown | catchall | error
	Code   int
	Detail string
}

func lookupMX(domain string, timeout time.Duration) (bool, []string) {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	mxs, err := net.DefaultResolver.LookupMX(ctx, domain)
	cancel()
	if err == nil && len(mxs) > 0 {
		records := make([]string, 0, len(mxs))
		for _, m := range mxs {
			records = append(records, m.Host)
		}
		return true, records
	}
	// DNS-over-HTTPS fallback (useful when the local resolver blocks/refuses queries)
	for _, base := range []string{"https://dns.google/resolve", "https://cloudflare-dns.com/dns-query"} {
		reqURL := base + "?name=" + url.QueryEscape(domain) + "&type=MX"
		_, _, body, ferr := fetchText(reqURL, timeout, map[string]string{"Accept": "application/dns-json"})
		if ferr != nil || body == "" {
			continue
		}
		var parsed struct {
			Answer []struct {
				Data string `json:"data"`
			} `json:"Answer"`
		}
		if json.Unmarshal([]byte(body), &parsed) == nil && len(parsed.Answer) > 0 {
			records := make([]string, 0, len(parsed.Answer))
			for _, a := range parsed.Answer {
				records = append(records, strings.TrimSpace(a.Data))
			}
			return true, records
		}
	}
	return false, nil
}

func checkGravatar(email string, timeout time.Duration) *bool {
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	hash := md5Hex(strings.ToLower(strings.TrimSpace(email)))
	status, _, _, err := fetchText("https://www.gravatar.com/avatar/"+hash+"?d=404", timeout, nil)
	if err == nil && status == 200 {
		t := true
		return &t
	}
	if err != nil && strings.Contains(err.Error(), "HTTP 404") {
		f := false
		return &f
	}
	return nil
}

func verifyEmail(email string, timeout time.Duration) VerifyResult {
	var res VerifyResult
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return res
	}
	domain := strings.ToLower(email[at+1:])
	mxValid, records := lookupMX(domain, timeout)
	res.MXValid = mxValid
	res.MXRecord = records
	res.Verified = mxValid
	res.Gravatar = checkGravatar(email, timeout)
	return res
}

// ---------------------------------------------------------------------------
// SMTP RCPT verification: proves a guessed mailbox actually exists without
// sending any message. Used only for name-pattern candidates.
// ---------------------------------------------------------------------------

type smtpDomainState struct {
	mu       sync.Mutex
	host     string
	catchAll int8 // 0 unknown, 1 yes, 2 no
	blocked  bool
}

var smtpDomains sync.Map

func smtpState(domain string) *smtpDomainState {
	if v, ok := smtpDomains.Load(domain); ok {
		return v.(*smtpDomainState)
	}
	s := &smtpDomainState{}
	actual, _ := smtpDomains.LoadOrStore(domain, s)
	return actual.(*smtpDomainState)
}

func primaryMXHosts(domain string, timeout time.Duration) []string {
	_, records := lookupMX(domain, timeout)
	var hosts []string
	for _, r := range records {
		h := strings.TrimSpace(r)
		if fields := strings.Fields(h); len(fields) > 0 {
			h = fields[len(fields)-1]
		}
		h = strings.TrimSuffix(strings.TrimSpace(h), ".")
		if h != "" && !containsString(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

func (s *smtpDomainState) resolveHost(domain string, timeout time.Duration) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host != "" {
		return s.host
	}
	for _, h := range primaryMXHosts(domain, timeout) {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(h, "25"), timeout)
		if err == nil {
			_ = conn.Close()
			s.host = h
			break
		}
	}
	return s.host
}

func (s *smtpDomainState) acceptsAny(domain, host string, timeout time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.catchAll != 0 {
		return s.catchAll == 1
	}
	randLocal := fmt.Sprintf("leadforge-check-%d", time.Now().UnixNano()%1_000_000_000)
	code, _, err := smtpRCPT(host, randLocal+"@"+domain, timeout)
	if err != nil {
		return false
	}
	s.catchAll = 2
	if code == 250 || code == 251 {
		s.catchAll = 1
	}
	return s.catchAll == 1
}

// smtpRCPT performs the minimal session needed to ask a mail server whether a
// mailbox exists. It never sends DATA, so no email is delivered.
func smtpRCPT(host, rcpt string, timeout time.Duration) (int, string, error) {
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, "25"), timeout)
	if err != nil {
		return 0, "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	r := bufio.NewReader(conn)
	readReply := func() (int, string, error) {
		var sb strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return 0, sb.String(), err
			}
			sb.WriteString(line)
			if len(line) >= 4 && (line[3] == ' ' || line[3] == '\r') {
				break
			}
			if len(line) < 4 {
				break
			}
		}
		s := sb.String()
		code := 0
		fmt.Sscanf(s, "%d", &code)
		return code, s, nil
	}
	send := func(cmd string) (int, string, error) {
		if _, err := fmt.Fprintf(conn, "%s\r\n", cmd); err != nil {
			return 0, "", err
		}
		return readReply()
	}
	if code, _, err := readReply(); err != nil || code != 220 {
		if err != nil {
			return 0, "", err
		}
		return code, "", fmt.Errorf("unexpected greeting %d", code)
	}
	if code, _, err := send("EHLO leadforge.local"); err != nil || code != 250 {
		if _, _, err := send("HELO leadforge.local"); err != nil {
			return 0, "", err
		}
	}
	if code, _, err := send("MAIL FROM:<>"); err != nil {
		return 0, "", err
	} else if code >= 400 {
		if code, _, err := send("MAIL FROM:<postmaster@localhost>"); err != nil || code >= 400 {
			return code, "", fmt.Errorf("MAIL FROM rejected (%d)", code)
		}
	}
	code, detail, err := send("RCPT TO:<" + rcpt + ">")
	_, _, _ = send("QUIT")
	if err != nil {
		return code, detail, err
	}
	return code, detail, nil
}

func verifySMTP(email string, timeout time.Duration) SMTPResult {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return SMTPResult{Status: "error", Detail: "invalid address"}
	}
	domain := strings.ToLower(email[at+1:])
	state := smtpState(domain)
	state.mu.Lock()
	blocked := state.blocked
	state.mu.Unlock()
	if blocked {
		return SMTPResult{Status: "blocked", Detail: "mail server rejects this client host (no reverse DNS)"}
	}
	host := state.resolveHost(domain, timeout)
	if host == "" {
		return SMTPResult{Status: "error", Detail: "no reachable MX on port 25"}
	}
	code, detail, err := smtpRCPT(host, email, timeout)
	if err != nil {
		return SMTPResult{Status: "error", Code: code, Detail: err.Error()}
	}
	lower := strings.ToLower(detail)
	if strings.Contains(lower, "cannot find your hostname") || strings.Contains(lower, "client host rejected") {
		state.mu.Lock()
		state.blocked = true
		state.mu.Unlock()
		return SMTPResult{Status: "blocked", Code: code, Detail: "mail server rejects this client host (no reverse DNS)"}
	}
	switch {
	case code == 250 || code == 251:
		if state.acceptsAny(domain, host, timeout) {
			return SMTPResult{Status: "catchall", Code: code, Detail: "domain accepts every address"}
		}
		return SMTPResult{Status: "valid", Code: code, Detail: "mailbox accepted"}
	case code >= 500:
		return SMTPResult{Status: "invalid", Code: code, Detail: "mailbox rejected"}
	default:
		return SMTPResult{Status: "unknown", Code: code, Detail: "server did not confirm"}
	}
}
