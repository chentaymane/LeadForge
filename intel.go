package main

import (
	"sort"
	"strings"
	"unicode"
)

// defaultEmailPatternOrder lists the name/domain patterns we try in order of
// how common they are in the wild. Keeping the keys stable lets discovered
// addresses teach LeadForge which convention a company uses.
var defaultEmailPatternOrder = []string{
	"first.last", "firstlast", "first_last", "flast", "f.last", "f_last",
	"first-last", "firstl", "first.l", "last.first", "lastfirst",
	"last_first", "last.f", "lastf", "first", "last", "fl",
	"first.middle", "firstmiddle", "first.middle.last", "firstlast.middle",
	"middle.last", "f.middle.last", "fmlast",
}

// altNameTransliteration produces the common German-style expansion of
// diacritics (ü -> ue, ö -> oe, ä -> ae) so both "muller" and "mueller" are
// tried for the same person.
var altNameTransliteration = strings.NewReplacer(
	"ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "å", "aa", "ø", "oe", "æ", "ae", "œ", "oe",
)

func altTransliteratedName(fullName string) string {
	low := strings.ToLower(strings.TrimSpace(fullName))
	alt := altNameTransliteration.Replace(low)
	if alt == low {
		return ""
	}
	return alt
}

// emailPatternVariants returns every candidate address for a person at a
// domain, keyed by the naming pattern that produced it.
func emailPatternVariants(fullName, domain string) map[string]string {
	out := map[string]string{}
	domain = normalizeDomain(domain)
	np := splitName(fullName)
	if !np.Valid || np.First == "" || domain == "" {
		return out
	}
	first, last := np.First, np.Last
	if len(np.Parts) < 2 {
		last = ""
	}
	middle := ""
	if len(np.Parts) >= 3 {
		middle = np.Parts[1]
	}
	// Alternate spellings: expanded umlauts (mueller) and compound surnames
	// (van der berg -> vanderberg). They are tried after the primary forms.
	firstForms := []string{first}
	lastForms := []string{last}
	if last == "" {
		add := func(key, local string) {
			local = strings.ToLower(strings.Trim(local, ".-_"))
			if len(local) < 2 {
				return
			}
			e := local + "@" + domain
			if isValidEmail(e) {
				if _, exists := out[key]; !exists {
					out[key] = e
				}
			}
		}
		add("first", first)
		return out
	}
	if len(np.Parts) >= 3 {
		if compound := strings.Join(np.Parts[1:], ""); compound != last {
			lastForms = append(lastForms, compound)
		}
	}
	if alt := altTransliteratedName(fullName); alt != "" {
		if anp := splitName(alt); anp.Valid {
			if anp.First != "" && anp.First != first {
				firstForms = append(firstForms, anp.First)
			}
			if anp.Last != "" && anp.Last != last {
				lastForms = append(lastForms, anp.Last)
			}
		}
	}
	for fi, fname := range firstForms {
		for li, lname := range lastForms {
			if fname == "" || lname == "" {
				continue
			}
			f, l := fname[:1], lname[:1]
			suffix := ""
			if fi > 0 || li > 0 {
				suffix = ".alt"
			}
			add := func(key, local string) {
				local = strings.ToLower(strings.Trim(local, ".-_"))
				if len(local) < 2 {
					return
				}
				e := local + "@" + domain
				if isValidEmail(e) {
					if _, exists := out[key]; !exists {
						out[key] = e
					}
				}
			}
			add("first.last"+suffix, fname+"."+lname)
			add("firstlast"+suffix, fname+lname)
			add("first_last"+suffix, fname+"_"+lname)
			add("flast"+suffix, f+lname)
			add("f.last"+suffix, f+"."+lname)
			add("f_last"+suffix, f+"_"+lname)
			add("first-last"+suffix, fname+"-"+lname)
			add("firstl"+suffix, fname+l)
			add("first.l"+suffix, fname+"."+l)
			add("last.first"+suffix, lname+"."+fname)
			add("lastfirst"+suffix, lname+fname)
			add("last_first"+suffix, lname+"_"+fname)
			add("last.f"+suffix, lname+"."+f)
			add("lastf"+suffix, lname+fname[:1])
			add("first"+suffix, fname)
			add("last"+suffix, lname)
			add("fl"+suffix, f+l)
		}
	}
	if middle != "" {
		m := middle[:1]
		addM := func(key, local string) {
			local = strings.ToLower(strings.Trim(local, ".-_"))
			if len(local) < 2 {
				return
			}
			e := local + "@" + domain
			if isValidEmail(e) {
				if _, exists := out[key]; !exists {
					out[key] = e
				}
			}
		}
		addM("first.middle", first+"."+middle)
		addM("firstmiddle", first+middle)
		addM("first.middle.last", first+"."+middle+"."+last)
		addM("firstlast.middle", first+last+"."+middle)
		addM("middle.last", middle+"."+last)
		addM("f.middle.last", first[:1]+"."+middle+"."+last)
		addM("fmlast", first[:1]+m+last)
	}
	return out
}

func normalizeDomain(domain string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	d = strings.TrimPrefix(d, "www.")
	if i := strings.IndexAny(d, "/?#"); i >= 0 {
		d = d[:i]
	}
	return strings.TrimSuffix(d, ".")
}

// generateEmailPatternsPreferred orders candidates using patterns observed on
// the same domain, then falls back to the global default order. Alternate
// spellings (.alt keys: expanded diacritics, compound surnames, middle names)
// come last so the primary forms are always probed first.
func generateEmailPatternsPreferred(fullName, domain string, preferred []string) []string {
	variants := emailPatternVariants(fullName, domain)
	if len(variants) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	appendKey := func(key string) {
		if e, ok := variants[key]; ok && !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	for _, key := range preferred {
		appendKey(key)
	}
	for _, key := range defaultEmailPatternOrder {
		appendKey(key)
	}
	var altKeys []string
	for key := range variants {
		if strings.HasSuffix(key, ".alt") {
			altKeys = append(altKeys, key)
		}
	}
	sort.Strings(altKeys)
	for _, key := range altKeys {
		appendKey(key)
	}
	// Defensive: include any variant whose key was not in the known order.
	var rest []string
	for key := range variants {
		if !seen[variants[key]] {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	for _, key := range rest {
		appendKey(key)
	}
	return out
}

// patternHintsFromLeads learns "this company uses first.last@" from already
// discovered addresses that are linked to a person's name. Those patterns are
// tried first for other people at the same domain, which both finds addresses
// faster and avoids probes the domain is unlikely to use.
func patternHintsFromLeads(leads []*Lead) map[string][]string {
	type counter struct {
		key   string
		count int
	}
	byDomain := map[string]map[string]int{}
	for _, l := range leads {
		if l == nil || !l.IsPersonal || l.Domain == "" || l.PersonName == "" {
			continue
		}
		variants := emailPatternVariants(l.PersonName, l.Domain)
		for key, email := range variants {
			if email == l.Email {
				if byDomain[l.Domain] == nil {
					byDomain[l.Domain] = map[string]int{}
				}
				byDomain[l.Domain][key]++
			}
		}
	}
	hints := map[string][]string{}
	for domain, counts := range byDomain {
		var list []counter
		for key, count := range counts {
			list = append(list, counter{key: key, count: count})
		}
		rank := map[string]int{}
		for i, key := range defaultEmailPatternOrder {
			rank[key] = i
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].count != list[j].count {
				return list[i].count > list[j].count
			}
			return rank[list[i].key] < rank[list[j].key]
		})
		var keys []string
		for _, c := range list {
			keys = append(keys, c.key)
			if len(keys) >= 3 {
				break
			}
		}
		hints[domain] = keys
	}
	return hints
}

// personNameFromLocal derives a readable name from name-shaped personal
// addresses such as jane.doe@, john-smith@ or jean.martin@. Ambiguous single
// tokens or initials-only locals return "".
func personNameFromLocal(local string) string {
	local = strings.ToLower(strings.TrimSpace(local))
	if local == "" {
		return ""
	}
	if i := strings.IndexAny(local, "+"); i >= 0 {
		local = local[:i]
	}
	parts := strings.FieldsFunc(local, func(r rune) bool {
		return r == '.' || r == '_' || r == '-'
	})
	if len(parts) < 2 || len(parts) > 3 {
		return ""
	}
	for _, part := range parts {
		if len(part) < 2 || len(part) > 24 {
			return ""
		}
		if roleWords[part] {
			return ""
		}
		for _, r := range part {
			if r < 'a' || r > 'z' {
				return ""
			}
		}
	}
	// Require at least one part with more than two letters so "a.b@" or
	// "j.d@" are not turned into fake names.
	rich := false
	for _, part := range parts {
		if len(part) >= 3 {
			rich = true
			break
		}
	}
	if !rich {
		return ""
	}
	capPart := func(s string) string {
		r := []rune(s)
		if len(r) == 0 {
			return s
		}
		r[0] = unicode.ToUpper(r[0])
		return string(r)
	}
	words := make([]string, 0, len(parts))
	for i, p := range parts {
		// Preserve particles like "de", "van", "da" in the middle except the
		// first token.
		if i > 0 && (p == "de" || p == "van" || p == "von" || p == "da" || p == "di" || p == "la" || p == "le") {
			words = append(words, p)
			continue
		}
		words = append(words, capPart(p))
	}
	return strings.Join(words, " ")
}

// personNameFromEmail infers a person's name from the local part of a personal
// address.
func personNameFromEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return ""
	}
	return personNameFromLocal(email[:at])
}

func nameTokens(name string) []string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = nameTransliteration.Replace(name)
	var parts []string
	for _, f := range strings.FieldsFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if f != "" {
			parts = append(parts, f)
		}
	}
	return parts
}

func stripNonAlnum(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, strings.ToLower(s))
}

// localMatchesName reports whether an email local part plausibly encodes the
// given person's name (first.last, flast, firstl, first, last, ...).
func localMatchesName(local, name string) bool {
	local = stripNonAlnum(local)
	if local == "" {
		return false
	}
	// Trailing digits are usually disambiguators (jane.doe2, jdoe1).
	local = strings.TrimRight(local, "0123456789")
	if local == "" {
		return false
	}
	tokens := nameTokens(name)
	if len(tokens) == 0 {
		return false
	}
	matchTokens := func(ts []string) bool {
		first := ts[0]
		last := ts[len(ts)-1]
		try := func(s string) bool { return s != "" && local == s }
		if try(first) || try(last) {
			return true
		}
		if len(ts) < 2 {
			return false
		}
		f, l := first[:1], last[:1]
		cands := []string{
			first + last, last + first,
			f + last, last + f,
			first + l, l + first,
			f + l,
		}
		if len(ts) >= 3 {
			mid := ts[1]
			cands = append(cands,
				first+mid+last, first+last+mid,
				first+mid[:1]+last, first+mid[:1]+last,
				f+mid+last, first+"."+mid+last, f+"."+mid+"."+last,
				first+"."+last,
			)
		}
		for _, candidate := range cands {
			if try(stripNonAlnum(candidate)) {
				return true
			}
		}
		return false
	}
	if matchTokens(tokens) {
		return true
	}
	// Alternate transliteration (müller -> mueller, or accented characters not
	// covered by the base folder).
	if alt := altTransliteratedName(name); alt != "" {
		if altTokens := nameTokens(alt); len(altTokens) > 0 {
			if matchTokens(altTokens) {
				return true
			}
		}
	}
	return false
}

// attachPeopleToLeads links discovered team names to addresses already found
// on the same site (e.g. a team card for "Jane Doe" and jane.doe@company.com
// without a mailto label).
func attachPeopleToLeads(people []PersonCandidate, leads []*Lead) int {
	matched := 0
	for _, p := range people {
		if strings.TrimSpace(p.Name) == "" {
			continue
		}
		for _, l := range leads {
			if l == nil || !l.IsPersonal || l.PersonName != "" {
				continue
			}
			if localMatchesName(l.Local, p.Name) {
				l.PersonName = p.Name
				if l.PersonRole == "" && p.Role != "" {
					l.PersonRole = p.Role
				}
				matched++
			}
		}
	}
	return matched
}
