package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

type VerifyResult struct {
	Status     string   `json:"status"`
	MXValid    bool     `json:"mx_valid"`
	MXRecord   []string `json:"mx_records,omitempty"`
	Gravatar   *bool    `json:"gravatar,omitempty"`
	Verified   bool     `json:"verified"`
	SMTP       string   `json:"smtp,omitempty"`
	Role       bool     `json:"role"`
	Disposable bool     `json:"disposable"`
	Reason     string   `json:"reason,omitempty"`
}

type SMTPResult struct {
	Status string // valid | invalid | unknown | catchall | blocked | error
	Code   int
	Detail string
}

type mailDNSResult struct {
	Status  string // mx | implicit_mx | null_mx | no_mail | unknown
	Records []string
	Detail  string
}

type mailDNSCacheEntry struct {
	mu      sync.Mutex
	result  mailDNSResult
	expires time.Time
}

var mailDNSCache sync.Map

var disposableEmailDomains = map[string]bool{
	"10minutemail.com": true, "10minutemail.net": true, "20minutemail.com": true,
	"33mail.com": true, "anonbox.net": true, "burnermail.io": true, "discard.email": true,
	"dispostable.com": true, "emailondeck.com": true, "fakeinbox.com": true,
	"getairmail.com": true, "getnada.com": true, "grr.la": true, "guerrillamail.com": true,
	"guerrillamail.info": true, "guerrillamail.net": true, "guerrillamail.org": true,
	"guerrillamailblock.com": true, "harakirimail.com": true, "inboxbear.com": true,
	"mailcatch.com": true, "maildrop.cc": true, "mailinator.com": true, "mailinator.net": true,
	"mailnesia.com": true, "mintemail.com": true, "mohmal.com": true, "mytemp.email": true,
	"sharklasers.com": true, "spamgourmet.com": true, "spam4.me": true, "temp-mail.org": true,
	"temp-mail.io": true, "tempail.com": true, "tempmail.com": true, "tempmail.net": true,
	"tempmailo.com": true, "temp-mailbox.com": true, "throwawaymail.com": true,
	"trashmail.com": true, "trashmail.net": true, "trashmail.org": true, "yopmail.com": true,
	"yopmail.fr": true, "yopmail.net": true,
}

func isDisposableEmail(email string) bool {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return false
	}
	domain := strings.ToLower(strings.TrimSpace(email[at+1:]))
	for domain != "" {
		if disposableEmailDomains[domain] {
			return true
		}
		idx := strings.Index(domain, ".")
		if idx < 0 {
			break
		}
		domain = domain[idx+1:]
	}
	return false
}

var (
	mailboxLocalRe  = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+/=?^_{|}~-]+(?:\.[A-Za-z0-9!#$%&'*+/=?^_{|}~-]+)*$`)
	mailboxDomainRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
)

// validMailboxSyntax validates a bare mailbox strictly enough to be safe to
// pass to SMTP RCPT (no display names, whitespace, CR/LF or invalid labels).
func validMailboxSyntax(email string) bool {
	if email == "" || len(email) > 254 || strings.Count(email, "@") != 1 {
		return false
	}
	for _, r := range email {
		if r <= 32 || r >= 127 || unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	parts := strings.SplitN(email, "@", 2)
	local, domain := parts[0], parts[1]
	if local == "" || len(local) > 64 || domain == "" || len(domain) > 253 {
		return false
	}
	if strings.Contains(local, "..") || !mailboxLocalRe.MatchString(local) {
		return false
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || !mailboxDomainRe.MatchString(label) {
			return false
		}
	}
	tld := labels[len(labels)-1]
	if len(tld) < 2 {
		return false
	}
	for _, r := range tld {
		if r < 'a' || r > 'z' {
			if r < 'A' || r > 'Z' {
				return false
			}
		}
	}
	return true
}

// mailboxRejected reports whether an SMTP reply is a definitive mailbox-level
// rejection. Policy, access, reputation and temporary failures are never
// treated as proof that a mailbox does not exist.
func mailboxRejected(code int, detail string) bool {
	if code < 500 || code > 599 {
		return false
	}
	lower := strings.ToLower(detail)
	for _, policy := range []string{
		"policy", "access denied", "not permitted", "spam", "blocked", "blacklist",
		"reputation", "relay", "authenticat", "rate limit", "too many", "5.7.",
		"service unavailable", "try again", "temporar",
	} {
		if strings.Contains(lower, policy) {
			return false
		}
	}
	for _, missing := range []string{
		"5.1.1", "5.1.3", "5.1.6", "no such user", "user unknown", "unknown user", "mailbox does not exist",
		"no mailbox", "invalid recipient",
		"unknown recipient", "account not found", "unrouteable address", "no such recipient",
		"recipient not found",
	} {
		if strings.Contains(lower, missing) {
			return true
		}
	}
	return false
}

func controlProbeState(code int, detail string, err error) int8 {
	if err != nil {
		return 0
	}
	if code == 250 || code == 251 {
		return 1
	}
	if mailboxRejected(code, detail) {
		return 2
	}
	return 0
}

func lookupMailDNS(domain string, timeout time.Duration) mailDNSResult {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" {
		return mailDNSResult{Status: "no_mail", Detail: "empty domain"}
	}
	value, _ := mailDNSCache.LoadOrStore(domain, &mailDNSCacheEntry{})
	entry := value.(*mailDNSCacheEntry)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if time.Now().Before(entry.expires) {
		return entry.result
	}
	entry.result = queryMailDNS(domain, timeout)
	ttl := 10 * time.Minute
	if entry.result.Status != "mx" && entry.result.Status != "implicit_mx" {
		ttl = time.Minute
	}
	entry.expires = time.Now().Add(ttl)
	return entry.result
}

func queryMailDNS(domain string, timeout time.Duration) mailDNSResult {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	ctx, cancel := context.WithTimeout(runContext, timeout)
	mxs, err := net.DefaultResolver.LookupMX(ctx, domain)
	if err == nil {
		cancel()
		records := make([]string, 0, len(mxs))
		for _, m := range mxs {
			host := strings.TrimSuffix(strings.TrimSpace(m.Host), ".")
			if host == "" || host == "." {
				return mailDNSResult{Status: "null_mx", Detail: "domain publishes a null MX (does not accept mail)"}
			}
			records = append(records, host)
		}
		if len(records) > 0 {
			return mailDNSResult{Status: "mx", Records: records}
		}
		return lookupImplicitMX(domain, timeout)
	}
	cancel()
	if derr, ok := err.(*net.DNSError); ok && derr.IsNotFound {
		return lookupImplicitMX(domain, timeout)
	}
	if res, ok := lookupMailDNSOverHTTPS(domain, timeout); ok {
		return res
	}
	return mailDNSResult{Status: "unknown", Detail: "DNS lookup inconclusive"}
}

func lookupImplicitMX(domain string, timeout time.Duration) mailDNSResult {
	ctx, cancel := context.WithTimeout(runContext, timeout)
	defer cancel()
	hosts, err := net.DefaultResolver.LookupHost(ctx, domain)
	if err == nil && len(hosts) > 0 {
		return mailDNSResult{Status: "implicit_mx", Records: []string{domain}}
	}
	if derr, ok := err.(*net.DNSError); ok && derr.IsNotFound {
		return mailDNSResult{Status: "no_mail", Detail: "domain has no MX or address record"}
	}
	return mailDNSResult{Status: "unknown", Detail: "DNS lookup inconclusive"}
}

func dohJSON(domain, typ string, timeout time.Duration) (status int, data []string, ok bool) {
	for _, base := range []string{"https://dns.google/resolve", "https://cloudflare-dns.com/dns-query"} {
		reqURL := base + "?name=" + url.QueryEscape(domain) + "&type=" + typ
		_, _, body, err := fetchText(reqURL, timeout, map[string]string{"Accept": "application/dns-json"})
		if err != nil || body == "" {
			continue
		}
		status, answers, valid := parseMailDNSJSON(body, typ)
		if valid {
			return status, answers, true
		}
	}
	return 0, nil, false
}

func parseMailDNSJSON(body, typ string) (int, []string, bool) {
	var parsed struct {
		Status *int
		Answer []struct {
			Type int
			Data string
		}
	}
	if json.Unmarshal([]byte(body), &parsed) != nil || parsed.Status == nil {
		return 0, nil, false
	}
	wanted := map[string]int{"A": 1, "MX": 15, "AAAA": 28}[typ]
	var answers []string
	for _, a := range parsed.Answer {
		if wanted != 0 && a.Type == wanted && strings.TrimSpace(a.Data) != "" {
			answers = append(answers, strings.TrimSpace(a.Data))
		}
	}
	return *parsed.Status, answers, true
}

func lookupMailDNSOverHTTPS(domain string, timeout time.Duration) (mailDNSResult, bool) {
	status, answers, ok := dohJSON(domain, "MX", timeout)
	if !ok {
		return mailDNSResult{}, false
	}
	if status == 3 {
		return mailDNSResult{Status: "no_mail", Detail: "domain not found"}, true
	}
	if status != 0 {
		return mailDNSResult{Status: "unknown", Detail: "DNS lookup inconclusive"}, true
	}
	if len(answers) > 0 {
		records := make([]string, 0, len(answers))
		for _, a := range answers {
			fields := strings.Fields(a)
			host := a
			if len(fields) > 0 {
				host = fields[len(fields)-1]
			}
			host = strings.TrimSuffix(strings.TrimSpace(host), ".")
			if host == "" || host == "." {
				return mailDNSResult{Status: "null_mx", Detail: "domain publishes a null MX (does not accept mail)"}, true
			}
			records = append(records, host)
		}
		if len(records) > 0 {
			return mailDNSResult{Status: "mx", Records: records}, true
		}
	}
	allDefinitive := true
	for _, typ := range []string{"A", "AAAA"} {
		addressStatus, addresses, addressOK := dohJSON(domain, typ, timeout)
		if addressOK && addressStatus == 0 && len(addresses) > 0 {
			return mailDNSResult{Status: "implicit_mx", Records: []string{domain}}, true
		}
		if !addressOK || (addressStatus != 0 && addressStatus != 3) {
			allDefinitive = false
		}
	}
	if allDefinitive {
		return mailDNSResult{Status: "no_mail", Detail: "domain has no mail route"}, true
	}
	return mailDNSResult{Status: "unknown", Detail: "DNS address lookup inconclusive"}, true
}

// lookupMX keeps the historical bool/records signature used by the SMTP and
// legacy verification helpers.
func lookupMX(domain string, timeout time.Duration) (bool, []string) {
	res := lookupMailDNS(domain, timeout)
	if res.Status == "mx" || res.Status == "implicit_mx" {
		return true, res.Records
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
	return verifyAddress(email, timeout, false)
}

// verifyAddress performs the complete verification used by the standalone
// verify command and the main pipeline: syntax -> disposable -> DNS routing ->
// optional SMTP mailbox acceptance (never sends DATA).
func verifyAddress(email string, timeout time.Duration, checkSMTP bool) VerifyResult {
	email = strings.ToLower(strings.TrimSpace(email))
	res := VerifyResult{}
	if !validMailboxSyntax(email) {
		res.Status = "invalid"
		res.Reason = "invalid email syntax"
		return res
	}
	res.Role = classifyEmail(email).IsRole
	res.Disposable = isDisposableEmail(email)

	at := strings.LastIndex(email, "@")
	domain := email[at+1:]
	dns := lookupMailDNS(domain, timeout)
	switch dns.Status {
	case "mx", "implicit_mx":
		res.MXValid = true
		res.MXRecord = dns.Records
		res.Status = "domain_valid"
		res.Reason = "mail route exists; mailbox not confirmed"
	case "null_mx":
		res.Status = "invalid"
		res.Reason = firstNonEmpty(dns.Detail, "domain publishes a null MX")
		return res
	case "no_mail":
		res.Status = "invalid"
		res.Reason = firstNonEmpty(dns.Detail, "domain has no mail route")
		return res
	default:
		res.Status = "unknown"
		res.Reason = firstNonEmpty(dns.Detail, "DNS lookup inconclusive")
		return res
	}
	if !checkSMTP {
		return res
	}
	sr := verifySMTP(email, timeout)
	res.SMTP = sr.Status
	switch sr.Status {
	case "valid":
		res.Status = "valid"
		res.Verified = true
		res.Reason = "SMTP mailbox accepted"
	case "catchall":
		res.Status = "catchall"
		res.Reason = "domain accepts every address (catch-all)"
	case "invalid":
		res.Status = "invalid"
		res.Reason = firstNonEmpty(sr.Detail, "SMTP mailbox rejected")
		// return with MXValid intact: the domain is routed, the mailbox is not.
		res.MXValid = true
	case "blocked":
		res.Status = "unknown"
		res.Reason = firstNonEmpty(sr.Detail, "SMTP probe blocked by mail server")
	default:
		res.Status = "unknown"
		res.Reason = firstNonEmpty(sr.Detail, "SMTP check inconclusive")
	}
	return res
}

// applyVerification copies a verification result onto a Lead without turning
// an inconclusive DNS outage into a negative MX verdict.
func applyVerification(l *Lead, res VerifyResult) {
	if l == nil {
		return
	}
	l.VerificationStatus = res.Status
	l.VerificationReason = res.Reason
	l.Disposable = res.Disposable
	if res.SMTP != "" {
		l.SMTP = res.SMTP
	}
	if !(res.Status == "unknown" && !res.MXValid && len(res.MXRecord) == 0) {
		mx := res.MXValid
		l.MXValid = &mx
	}
	ver := res.Verified
	l.Verified = &ver
	if res.Gravatar != nil {
		l.Gravatar = res.Gravatar
	}
}

// ---------------------------------------------------------------------------
// SMTP RCPT verification: asks whether a mailbox exists without sending mail.
// ---------------------------------------------------------------------------

type smtpDomainState struct {
	mu         sync.Mutex
	host       string
	catchAll   int8 // 0 unknown, 1 yes, 2 no
	blocked    bool
	retryAfter time.Time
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
	if time.Now().Before(s.retryAfter) {
		return ""
	}
	s.retryAfter = time.Now().Add(5 * time.Minute)
	for i, h := range primaryMXHosts(domain, timeout) {
		if i >= 3 {
			break
		}
		dialer := net.Dialer{Timeout: timeout}
		conn, err := dialer.DialContext(runContext, "tcp", net.JoinHostPort(h, "25"))
		if err == nil {
			_ = conn.Close()
			s.host = h
			break
		}
	}
	return s.host
}

func (s *smtpDomainState) probeCatchAll(domain, host string, timeout time.Duration) int8 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.catchAll != 0 {
		return s.catchAll
	}
	randomLocal := fmt.Sprintf("leadforge-check-%d", time.Now().UnixNano())
	code, detail, err := smtpRCPT(host, randomLocal+"@"+domain, timeout)
	s.catchAll = controlProbeState(code, detail, err)
	return s.catchAll
}

// smtpRCPTSession runs the minimal SMTP exchange over an already-open
// connection. It stops after RCPT TO (plus QUIT): no DATA is ever sent.
func smtpRCPTSession(conn net.Conn, rcpt string, timeout time.Duration) (int, string, error) {
	if !validMailboxSyntax(rcpt) {
		return 0, "", fmt.Errorf("invalid recipient")
	}
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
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
		if code, detail, err := send("HELO leadforge.local"); err != nil || code != 250 {
			if err != nil {
				return code, detail, err
			}
			return code, detail, fmt.Errorf("HELO rejected (%d)", code)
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

func smtpRCPT(host, rcpt string, timeout time.Duration) (int, string, error) {
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	if !validMailboxSyntax(rcpt) {
		return 0, "", fmt.Errorf("invalid recipient")
	}
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(runContext, "tcp", net.JoinHostPort(host, "25"))
	if err != nil {
		return 0, "", err
	}
	defer conn.Close()
	stop := context.AfterFunc(runContext, func() { _ = conn.Close() })
	defer stop()
	return smtpRCPTSession(conn, rcpt, timeout)
}

func verifySMTP(email string, timeout time.Duration) SMTPResult {
	at := strings.LastIndex(email, "@")
	if !validMailboxSyntax(email) {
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
		probe := state.probeCatchAll(domain, host, timeout)
		switch probe {
		case 1:
			return SMTPResult{Status: "catchall", Code: code, Detail: "domain accepts every address"}
		case 2:
			return SMTPResult{Status: "valid", Code: code, Detail: "mailbox accepted"}
		default:
			return SMTPResult{Status: "unknown", Code: code, Detail: "control probe inconclusive"}
		}
	case mailboxRejected(code, detail):
		return SMTPResult{Status: "invalid", Code: code, Detail: "mailbox rejected"}
	default:
		return SMTPResult{Status: "unknown", Code: code, Detail: "server did not confirm"}
	}
}
