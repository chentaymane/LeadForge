package main

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"strings"
	"time"
)

type VerifyResult struct {
	MXValid  bool
	MXRecord []string
	Gravatar *bool
	Verified bool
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
