package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// dirWritable reports whether files can actually be created in dir. Creating a
// probe file avoids the "everything looks fine until the final write" failure
// that happens when the process is launched from a read-only directory such as
// C:\Program Files\Git (Git Bash's / mapping) or another protected folder.
func dirWritable(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".leadforge-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// resolveOutputDir picks the folder used for output files. Explicit --out-dir
// wins; then the current folder; then Desktop\leadforge-leads, ~/leadforge-leads
// and finally the system temp folder. The returned note explains a fallback.
func resolveOutputDir(cwd, explicit string) (string, string) {
	if strings.TrimSpace(explicit) != "" {
		dir := explicit
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(cwd, explicit)
		}
		if dirWritable(dir) {
			return dir, ""
		}
		fallback := fallbackOutputDir()
		return fallback, fmt.Sprintf("Output folder %q is not writable; writing to %s instead.", dir, fallback)
	}
	if dirWritable(cwd) {
		return cwd, ""
	}
	fallback := fallbackOutputDir()
	return fallback, fmt.Sprintf("Current folder %q is not writable; writing to %s instead.", cwd, fallback)
}

func fallbackOutputDir() string {
	home, _ := os.UserHomeDir()
	var candidates []string
	if home != "" {
		if desktop := filepath.Join(home, "Desktop"); dirWritable(desktop) {
			candidates = append(candidates, filepath.Join(desktop, "leadforge-leads"))
		}
		candidates = append(candidates, filepath.Join(home, "leadforge-leads"))
	}
	candidates = append(candidates, filepath.Join(os.TempDir(), "leadforge-leads"))
	for _, c := range candidates {
		if dirWritable(c) {
			return c
		}
	}
	return os.TempDir()
}

var allFormats = []string{"csv", "xlsx", "json", "jsonl", "html", "md", "txt", "tsv"}
var supportedFormats = map[string]bool{
	"csv": true, "xlsx": true, "json": true, "jsonl": true, "html": true, "md": true, "txt": true, "tsv": true,
}

var presetColumns = map[string]map[string][]string{
	"lead": {
		"full": {
			"business_name", "business_site", "email", "category", "score", "person_name", "person_role",
			"phone", "address", "city", "country", "socials", "description", "verified", "mx_valid",
			"smtp", "gravatar", "verification_status", "verification_reason", "disposable",
			"pattern_guess", "ai_verdict", "ai_confidence", "ai_reason", "ai_extracted",
			"outreach_subject", "outreach_body", "sources",
		},
		"emails":   {"business_name", "email", "person_name", "person_role"},
		"crm":      {"business_name", "website", "email", "person_name", "person_role", "phone", "address", "city", "country", "socials", "score", "verified"},
		"outreach": {"business_name", "business_site", "email", "person_name", "person_role", "outreach_subject", "outreach_body"},
	},
	"business": {
		"full": {
			"business_name", "business_site", "website", "description", "category", "primary_email", "emails",
			"contact_names", "email_count", "score", "verified", "phone", "address", "city", "country",
			"socials", "outreach_subject", "outreach_body",
		},
		"emails":   {"business_name", "primary_email", "emails", "contact_names"},
		"crm":      {"business_name", "website", "primary_email", "contact_names", "phone", "address", "city", "country", "socials", "score", "verified"},
		"outreach": {"business_name", "business_site", "primary_email", "contact_names", "outreach_subject", "outreach_body"},
	},
}

func formatSocials(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for _, k := range []string{"linkedin", "facebook", "instagram", "x", "youtube"} {
		if m[k] != "" {
			keys = append(keys, k)
		}
	}
	for k := range m {
		found := false
		for _, x := range keys {
			if x == k {
				found = true
				break
			}
		}
		if !found && m[k] != "" {
			keys = append(keys, k)
		}
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+m[k])
	}
	return strings.Join(parts, " | ")
}

func boolPtrVal(p *bool) any {
	if p == nil {
		return nil
	}
	return *p
}

func leadRecords(leads []*Lead, bizList []*Business) []map[string]any {
	bizBySite := map[string]*Business{}
	for _, b := range bizList {
		bizBySite[b.Site] = b
	}
	out := make([]map[string]any, 0, len(leads))
	for _, l := range leads {
		b := bizBySite[l.Site]
		rec := map[string]any{
			"business_name":       nil,
			"business_site":       nil,
			"website":             nil,
			"email":               l.Email,
			"category":            nil,
			"score":               l.Score,
			"person_name":         nil,
			"person_role":         nil,
			"phone":               nil,
			"address":             nil,
			"city":                nil,
			"country":             nil,
			"socials":             "",
			"description":         nil,
			"verified":            boolPtrVal(l.Verified),
			"mx_valid":            boolPtrVal(l.MXValid),
			"smtp":                nil,
			"gravatar":            boolPtrVal(l.Gravatar),
			"verification_status": nil,
			"verification_reason": nil,
			"disposable":          l.Disposable,
			"pattern_guess":       l.PatternGuess,
			"ai_verdict":          nil,
			"ai_confidence":       nil,
			"ai_reason":           nil,
			"ai_extracted":        l.AIExtracted,
			"outreach_subject":    nil,
			"outreach_body":       nil,
			"sources":             l.Sources,
			"context":             l.Context,
		}
		if l.Site != "" {
			rec["business_site"] = l.Site
			rec["website"] = "https://" + l.Site
		}
		if b != nil {
			if b.Name != "" {
				rec["business_name"] = b.Name
			}
			rec["phone"] = nilIfEmpty(b.Phone)
			rec["address"] = nilIfEmpty(b.Address)
			rec["city"] = nilIfEmpty(b.City)
			rec["country"] = nilIfEmpty(b.Country)
			rec["socials"] = formatSocials(b.Socials)
			rec["description"] = nilIfEmpty(b.Description)
			if b.Category != "" {
				rec["category"] = b.Category
			}
			if b.Outreach != nil {
				rec["outreach_subject"] = b.Outreach.Subject
				rec["outreach_body"] = b.Outreach.Body
			}
		}
		if l.PersonName != "" {
			rec["person_name"] = l.PersonName
		}
		if l.PersonRole != "" {
			rec["person_role"] = l.PersonRole
		}
		if l.AIVerdict != "" {
			rec["ai_verdict"] = l.AIVerdict
		}
		if l.AIConfidence != nil {
			rec["ai_confidence"] = *l.AIConfidence
		}
		if l.AIReason != "" {
			rec["ai_reason"] = l.AIReason
		}
		if l.SMTP != "" {
			rec["smtp"] = l.SMTP
		}
		if l.VerificationStatus != "" {
			rec["verification_status"] = l.VerificationStatus
		}
		if l.VerificationReason != "" {
			rec["verification_reason"] = l.VerificationReason
		}
		out = append(out, rec)
	}
	return out
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func businessRecords(bizList []*Business) []map[string]any {
	out := make([]map[string]any, 0, len(bizList))
	for _, b := range bizList {
		emails := make([]string, 0, len(b.Leads))
		var names []string
		for _, l := range b.Leads {
			emails = append(emails, l.Email)
			if l.PersonName != "" {
				names = append(names, l.PersonName)
			}
		}
		name := b.Name
		if name == "" {
			name = b.Site
		}
		rec := map[string]any{
			"business_name":    name,
			"business_site":    b.Site,
			"website":          "https://" + b.Site,
			"description":      nilIfEmpty(b.Description),
			"category":         nilIfEmpty(b.Category),
			"primary_email":    nilIfEmpty(b.Email),
			"emails":           emails,
			"contact_names":    names,
			"email_count":      len(b.Leads),
			"score":            b.Score,
			"verified":         b.Verified,
			"phone":            nilIfEmpty(b.Phone),
			"address":          nilIfEmpty(b.Address),
			"city":             nilIfEmpty(b.City),
			"country":          nilIfEmpty(b.Country),
			"socials":          formatSocials(b.Socials),
			"outreach_subject": nil,
			"outreach_body":    nil,
		}
		if b.Outreach != nil {
			rec["outreach_subject"] = b.Outreach.Subject
			rec["outreach_body"] = b.Outreach.Body
		}
		out = append(out, rec)
	}
	return out
}

func scalarize(v any) any {
	switch t := v.(type) {
	case []string:
		return strings.Join(t, " | ")
	case []any:
		parts := make([]string, 0, len(t))
		for _, x := range t {
			parts = append(parts, fmt.Sprint(x))
		}
		return strings.Join(parts, " | ")
	default:
		return v
	}
}

func toTabular(records []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(records))
	for _, r := range records {
		o := make(map[string]any, len(r))
		for k, v := range r {
			o[k] = scalarize(v)
		}
		out = append(out, o)
	}
	return out
}

func cellString(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%v", t)
	default:
		return fmt.Sprint(t)
	}
}

func resolveColumns(layout, preset string, fields []string, sample map[string]any) []string {
	layoutCols := presetColumns[layout]
	if layoutCols == nil {
		layoutCols = presetColumns["lead"]
	}
	if len(fields) > 0 {
		var out []string
		seen := map[string]bool{}
		for _, f := range fields {
			f = strings.TrimSpace(f)
			if f == "" || seen[f] {
				continue
			}
			if sample != nil {
				if _, ok := sample[f]; !ok {
					continue
				}
			}
			seen[f] = true
			out = append(out, f)
		}
		return out
	}
	if cols, ok := layoutCols[preset]; ok {
		return cols
	}
	return layoutCols["full"]
}

func toCSV(rows []map[string]any, cols []string) string {
	var sb strings.Builder
	for i, c := range cols {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(csvEscape(c))
	}
	sb.WriteString("\n")
	for _, r := range rows {
		for i, c := range cols {
			if i > 0 {
				sb.WriteString(",")
			}
			sb.WriteString(csvEscape(cellString(r[c])))
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

func toTSV(rows []map[string]any, cols []string) string {
	clean := func(s string) string {
		s = strings.ReplaceAll(s, "\t", " ")
		s = strings.ReplaceAll(s, "\r", " ")
		s = strings.ReplaceAll(s, "\n", " ")
		return s
	}
	var sb strings.Builder
	for i, c := range cols {
		if i > 0 {
			sb.WriteString("\t")
		}
		sb.WriteString(clean(c))
	}
	sb.WriteString("\n")
	for _, r := range rows {
		for i, c := range cols {
			if i > 0 {
				sb.WriteString("\t")
			}
			sb.WriteString(clean(cellString(r[c])))
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

func toJSONL(records []map[string]any) string {
	var sb strings.Builder
	for _, r := range records {
		b, err := json.Marshal(r)
		if err != nil {
			continue
		}
		sb.Write(b)
		sb.WriteString("\n")
	}
	return sb.String()
}

func toEmailsTXT(bizList []*Business) string {
	seen := map[string]bool{}
	var out []string
	for _, b := range bizList {
		for _, l := range b.Leads {
			e := strings.ToLower(l.Email)
			if !seen[e] {
				seen[e] = true
				out = append(out, l.Email)
			}
		}
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

func colLetter(n int) string {
	s := ""
	for n >= 0 {
		s = string(rune('A'+(n%26))) + s
		n = n/26 - 1
	}
	return s
}

func sheetXML(rows []map[string]any, cols []string) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	writeRow := func(rIdx int, vals []any) {
		sb.WriteString(fmt.Sprintf(`<row r="%d">`, rIdx+1))
		for cIdx, v := range vals {
			ref := colLetter(cIdx) + fmt.Sprintf("%d", rIdx+1)
			switch t := v.(type) {
			case nil:
				continue
			case float64:
				sb.WriteString(fmt.Sprintf(`<c r="%s"><v>%v</v></c>`, ref, t))
			case int:
				sb.WriteString(fmt.Sprintf(`<c r="%s"><v>%d</v></c>`, ref, t))
			case bool:
				if t {
					sb.WriteString(fmt.Sprintf(`<c r="%s" t="b"><v>1</v></c>`, ref))
				} else {
					sb.WriteString(fmt.Sprintf(`<c r="%s" t="b"><v>0</v></c>`, ref))
				}
			default:
				s := cellString(v)
				if s == "" {
					continue
				}
				sb.WriteString(fmt.Sprintf(`<c r="%s" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, xmlEscape(s)))
			}
		}
		sb.WriteString(`</row>`)
	}
	header := make([]any, len(cols))
	for i, c := range cols {
		header[i] = c
	}
	writeRow(0, header)
	for i, r := range rows {
		vals := make([]any, len(cols))
		for ci, c := range cols {
			vals[ci] = r[c]
		}
		writeRow(i+1, vals)
	}
	sb.WriteString(`</sheetData></worksheet>`)
	return sb.String()
}

func buildXLSX(rows []map[string]any, cols []string, sheetName string) ([]byte, error) {
	files := map[string]string{
		"[Content_Types].xml":        `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`,
		"_rels/.rels":                `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="` + xmlEscape(sheetName) + `" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
	}
	order := []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels"}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range order {
		w, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(files[name])); err != nil {
			return nil, err
		}
	}
	w, err := zw.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	if _, err := w.Write([]byte(sheetXML(rows, cols))); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func renderHTMLReport(bizList []*Business, leadsCount int, title, generatedAt string) string {
	var sb strings.Builder
	sb.WriteString(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Leads — ` + htmlEscape(firstNonEmpty(title, "leadgen")) + `</title>
<style>
:root{--bg:#0f1115;--panel:#161a22;--line:#262c38;--text:#e6e9ef;--dim:#8b93a7;--green:#3ddc97;--yellow:#ffcb6b;--blue:#6cb6ff}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--text);font:14px/1.55 system-ui,Segoe UI,Roboto,sans-serif}
header{padding:28px 32px;border-bottom:1px solid var(--line);background:var(--panel)}
h1{margin:0 0 6px;font-size:22px}.sub{color:var(--dim);font-size:13px}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(340px,1fr));gap:16px;padding:24px 32px 48px}
.card{background:var(--panel);border:1px solid var(--line);border-radius:12px;padding:18px}
.head{display:flex;justify-content:space-between;align-items:flex-start;gap:10px}
h2{margin:0;font-size:16px}
.badge{background:rgba(61,220,151,.15);color:var(--green);font-weight:700;font-size:12px;padding:2px 8px;border-radius:999px}
.site a{color:var(--blue);font-size:12px;text-decoration:none}
.desc{color:var(--dim);font-size:13px;margin:10px 0}
.line{font-size:13px;margin:3px 0}.line b{color:var(--dim);font-weight:500}
.emails{margin-top:10px;padding-top:10px;border-top:1px solid var(--line);font-family:ui-monospace,Consolas,monospace;font-size:13px;line-height:1.8}
.email{color:var(--blue);text-decoration:none}.email:hover{text-decoration:underline}
.ok{color:var(--green)}
.socials{margin-top:10px;font-size:12px}.socials a{color:var(--dim);text-decoration:none;margin-right:8px}.socials a:hover{color:var(--text)}
.dim{color:var(--dim);font-size:12px}
.outreach{margin-top:12px;padding-top:10px;border-top:1px dashed var(--line)}
.olabel{font-size:10px;text-transform:uppercase;letter-spacing:.08em;color:var(--dim);margin-bottom:4px}
.osubject{font-weight:600;font-size:13px;margin-bottom:6px}
.outreach pre{white-space:pre-wrap;font:12.5px/1.55 ui-monospace,Consolas,monospace;color:var(--text);margin:0;background:#12161d;border:1px solid var(--line);border-radius:8px;padding:10px}
footer{padding:18px 32px;color:var(--dim);font-size:12px;border-top:1px solid var(--line)}
</style></head><body>
<header><h1>Business Leads</h1><div class="sub">` + htmlEscape(title) + ` · ` + fmt.Sprintf("%d business(es) · %d email(s) · %s", len(bizList), leadsCount, generatedAt) + `</div></header>
<div class="grid">`)
	if len(bizList) == 0 {
		sb.WriteString(`<p style="color:#8b93a7">No leads found.</p>`)
	}
	for _, b := range bizList {
		name := firstNonEmpty(b.Name, b.Site)
		sb.WriteString(`<article class="card"><div class="head"><h2>` + htmlEscape(name) + `</h2><span class="badge">` + fmt.Sprintf("%d", b.Score) + `</span></div>`)
		sb.WriteString(`<div class="site"><a href="https://` + htmlEscape(b.Site) + `" target="_blank" rel="noreferrer">` + htmlEscape(b.Site) + `</a></div>`)
		if b.Description != "" {
			sb.WriteString(`<p class="desc">` + htmlEscape(b.Description) + `</p>`)
		}
		if b.Phone != "" {
			sb.WriteString(`<div class="line"><b>Tel:</b> ` + htmlEscape(b.Phone) + `</div>`)
		}
		if b.Address != "" {
			sb.WriteString(`<div class="line"><b>Address:</b> ` + htmlEscape(b.Address) + `</div>`)
		}
		sb.WriteString(`<div class="emails">`)
		for i, l := range b.Leads {
			if i > 0 {
				sb.WriteString("<br>")
			}
			sb.WriteString(`<a class="email" href="mailto:` + htmlEscape(l.Email) + `">` + htmlEscape(l.Email) + `</a>`)
			if l.PersonName != "" {
				sb.WriteString(` <span class="dim">` + htmlEscape(l.PersonName))
				if l.PersonRole != "" {
					sb.WriteString(` · ` + htmlEscape(l.PersonRole))
				}
				sb.WriteString(`</span>`)
			}
			if l.Verified != nil && *l.Verified {
				sb.WriteString(` <span class="ok">✓</span>`)
			}
		}
		sb.WriteString(`</div>`)
		if len(b.Socials) > 0 {
			sb.WriteString(`<div class="socials">`)
			for _, k := range []string{"linkedin", "facebook", "instagram", "x", "youtube"} {
				if u := b.Socials[k]; u != "" {
					sb.WriteString(`<a href="` + htmlEscape(u) + `" target="_blank" rel="noreferrer">` + htmlEscape(k) + `</a>`)
				}
			}
			sb.WriteString(`</div>`)
		}
		if b.Outreach != nil {
			sb.WriteString(`<div class="outreach"><div class="olabel">Outreach draft</div><div class="osubject">` + htmlEscape(b.Outreach.Subject) + `</div><pre>` + htmlEscape(b.Outreach.Body) + `</pre></div>`)
		}
		sb.WriteString(`</article>`)
	}
	sb.WriteString(`</div><footer>Generated by ` + appName + ` v` + version + `</footer></body></html>`)
	return sb.String()
}

func renderMarkdownReport(bizList []*Business, leadsCount int, title, generatedAt string) string {
	var sb strings.Builder
	sb.WriteString("# Business Leads — " + firstNonEmpty(title, "lead list") + "\n\n")
	sb.WriteString(fmt.Sprintf("_%d business(es), %d email(s) · %s_\n\n", len(bizList), leadsCount, generatedAt))
	for i, b := range bizList {
		sb.WriteString(fmt.Sprintf("## %d. %s\n\n", i+1, firstNonEmpty(b.Name, b.Site)))
		sb.WriteString("- **Website:** https://" + b.Site + "\n")
		if b.Description != "" {
			sb.WriteString("- **About:** " + b.Description + "\n")
		}
		if b.Category != "" {
			sb.WriteString("- **Category:** " + b.Category + "\n")
		}
		if b.Phone != "" {
			sb.WriteString("- **Phone:** " + b.Phone + "\n")
		}
		if b.Address != "" {
			sb.WriteString("- **Address:** " + b.Address + "\n")
		}
		if len(b.Socials) > 0 {
			var parts []string
			for _, k := range []string{"linkedin", "facebook", "instagram", "x", "youtube"} {
				if u := b.Socials[k]; u != "" {
					parts = append(parts, fmt.Sprintf("[%s](%s)", k, u))
				}
			}
			if len(parts) > 0 {
				sb.WriteString("- **Socials:** " + strings.Join(parts, " · ") + "\n")
			}
		}
		sb.WriteString("\n**Emails:**\n")
		for _, l := range b.Leads {
			extra := ""
			if l.PersonName != "" {
				extra = " — " + l.PersonName
				if l.PersonRole != "" {
					extra += ", " + l.PersonRole
				}
			}
			check := ""
			if l.Verified != nil && *l.Verified {
				check = " ✓"
			}
			sb.WriteString(fmt.Sprintf("- `%s`%s%s\n", l.Email, extra, check))
		}
		if b.Outreach != nil {
			sb.WriteString("\n**Outreach draft — " + b.Outreach.Subject + "**\n\n```\n" + b.Outreach.Body + "\n```\n")
		}
		sb.WriteString("\n---\n\n")
	}
	sb.WriteString("_Generated by " + appName + " v" + version + "_")
	return sb.String()
}

type WriteOpts struct {
	OutBase string
	Formats []string
	Layout  string
	Preset  string
	Fields  []string
	Leads   []*Lead
	BizList []*Business
	Payload map[string]any
	Title   string
	GenAt   string
}

func writeOutputs(w WriteOpts) ([]string, []string, error) {
	leadRecs := leadRecords(w.Leads, w.BizList)
	bizRecs := businessRecords(w.BizList)
	richRows := leadRecs
	if w.Layout == "business" {
		richRows = bizRecs
	}
	rows := toTabular(richRows)
	var sample map[string]any
	if len(rows) > 0 {
		sample = rows[0]
	} else {
		sample = map[string]any{
			"business_name": nil, "email": nil, "phone": nil, "website": nil, "business_site": nil,
			"person_name": nil, "person_role": nil, "score": nil, "verified": nil, "category": nil,
			"address": nil, "city": nil, "country": nil, "socials": nil, "description": nil,
			"primary_email": nil, "emails": nil, "contact_names": nil, "email_count": nil,
			"outreach_subject": nil, "outreach_body": nil, "sources": nil, "context": nil,
			"mx_valid": nil, "smtp": nil, "gravatar": nil, "pattern_guess": nil, "ai_verdict": nil,
			"verification_status": nil, "verification_reason": nil, "disposable": nil,
			"ai_confidence": nil, "ai_reason": nil, "ai_extracted": nil,
		}
	}
	cols := resolveColumns(w.Layout, w.Preset, w.Fields, sample)
	var written []string
	var buildErrs []error
	write := func(path string, data []byte) {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				buildErrs = append(buildErrs, fmt.Errorf("%s: %w", path, err))
				return
			}
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			buildErrs = append(buildErrs, fmt.Errorf("%s: %w", path, err))
			return
		}
		written = append(written, path)
	}
	for _, fmtName := range w.Formats {
		var path string
		switch fmtName {
		case "csv":
			path = w.OutBase + ".csv"
			write(path, []byte(toCSV(rows, cols)))
		case "tsv":
			path = w.OutBase + ".tsv"
			write(path, []byte(toTSV(rows, cols)))
		case "json":
			path = w.OutBase + ".json"
			b, err := json.MarshalIndent(w.Payload, "", "  ")
			if err != nil {
				buildErrs = append(buildErrs, fmt.Errorf("%s: %w", path, err))
				continue
			}
			write(path, append(b, '\n'))
		case "jsonl":
			path = w.OutBase + ".jsonl"
			write(path, []byte(toJSONL(richRows)))
		case "html":
			path = w.OutBase + ".html"
			write(path, []byte(renderHTMLReport(w.BizList, len(w.Leads), w.Title, w.GenAt)))
		case "md":
			path = w.OutBase + ".md"
			write(path, []byte(renderMarkdownReport(w.BizList, len(w.Leads), w.Title, w.GenAt)))
		case "txt":
			path = w.OutBase + ".txt"
			write(path, []byte(toEmailsTXT(w.BizList)))
		case "xlsx":
			path = w.OutBase + ".xlsx"
			sheetName := "Leads"
			if w.Layout == "business" {
				sheetName = "Businesses"
			}
			b, err := buildXLSX(rows, cols, sheetName)
			if err != nil {
				buildErrs = append(buildErrs, fmt.Errorf("%s: %w", path, err))
				continue
			}
			write(path, b)
		default:
			continue
		}
	}
	return written, cols, errors.Join(buildErrs...)
}
