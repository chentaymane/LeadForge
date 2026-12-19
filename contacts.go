package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

const maxContactFileBytes = 10 << 20
const maxContactCount = 10000

type Contact struct {
	Email  string
	Fields map[string]string
}

func contactFieldName(s string) string {
	s = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(s, "\ufeff")))
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			return r
		}
		return '_'
	}, s)
	return strings.Trim(s, "_")
}

func emailColumn(s string) bool {
	switch contactFieldName(s) {
	case "email", "email_address", "e_mail", "primary_email":
		return true
	}
	return false
}

func readContactFile(path string) ([]Contact, error) {
	var reader io.Reader
	var f *os.File
	if path == "-" {
		reader = os.Stdin
	} else {
		var err error
		f, err = os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		reader = f
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxContactFileBytes+1))
	if err != nil {
		return nil, err
	}
	return readContacts(data)
}

// Preserve personalization columns through verification and sending. The
// importer accepts the same address lists as verify, plus business exports,
// BOM-prefixed JSON, tab-separated files and semicolon-separated CSV.
func readContacts(data []byte) ([]Contact, error) {
	if len(data) > maxContactFileBytes {
		return nil, fmt.Errorf("contact file exceeds 10 MiB")
	}
	text := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	var contacts []Contact
	add := func(email string, fields map[string]string) {
		copyFields := map[string]string{}
		for k, v := range fields {
			copyFields[contactFieldName(k)] = v
		}
		email = strings.TrimSpace(email)
		if address, err := mail.ParseAddress(email); err == nil {
			email = address.Address
			if address.Name != "" && copyFields["person_name"] == "" {
				copyFields["person_name"] = address.Name
			}
		}
		email = strings.ToLower(email)
		if email == "" {
			return
		}
		copyFields["email"] = email
		contacts = append(contacts, Contact{Email: email, Fields: copyFields})
	}
	if strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[") {
		decoder := json.NewDecoder(strings.NewReader(text))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		var trailing any
		if err := decoder.Decode(&trailing); err != io.EOF {
			return nil, fmt.Errorf("JSON must contain a single contact list")
		}
		var collect func(any)
		collect = func(v any) {
			switch x := v.(type) {
			case string:
				add(x, nil)
			case []any:
				for _, item := range x {
					collect(item)
				}
			case map[string]any:
				fields := map[string]string{}
				for k, val := range x {
					switch scalar := val.(type) {
					case string:
						fields[contactFieldName(k)] = scalar
					case bool:
						fields[contactFieldName(k)] = strconv.FormatBool(scalar)
					case json.Number:
						fields[contactFieldName(k)] = scalar.String()
					}
				}
				email := firstNonEmpty(fields["email"], fields["email_address"], fields["e_mail"], fields["primary_email"])
				if email != "" {
					add(email, fields)
					return
				}
				for _, key := range []string{"leads", "emails", "contacts", "businesses"} {
					if nested, ok := x[key]; ok {
						collect(nested)
						return
					}
				}
			}
		}
		collect(value)
	} else {
		// Delimiter detection is confined to the header. Quoted commas inside CSV
		// values never affect the selected delimiter.
		delimiter := ','
		first := strings.SplitN(text, "\n", 2)[0]
		for _, candidate := range []rune{',', '\t', ';'} {
			r := csv.NewReader(strings.NewReader(first))
			r.Comma = candidate
			row, err := r.Read()
			if err != nil {
				continue
			}
			found := false
			for _, cell := range row {
				if emailColumn(cell) {
					found = true
					break
				}
			}
			if found {
				delimiter = candidate
				break
			}
		}
		reader := csv.NewReader(strings.NewReader(text))
		reader.Comma = delimiter
		reader.FieldsPerRecord = -1
		rows, err := reader.ReadAll()
		if err != nil {
			return nil, fmt.Errorf("invalid CSV/text: %w", err)
		}
		column := -1
		var headers []string
		if len(rows) > 0 {
			for i, h := range rows[0] {
				if emailColumn(h) {
					column = i
					break
				}
			}
			if column >= 0 {
				headers = make([]string, len(rows[0]))
				seenHeaders := map[string]bool{}
				for i, h := range rows[0] {
					headers[i] = contactFieldName(h)
					if headers[i] != "" && seenHeaders[headers[i]] {
						return nil, fmt.Errorf("duplicate CSV column %q", h)
					}
					seenHeaders[headers[i]] = true
				}
				rows = rows[1:]
			}
		}
		for rowIndex, row := range rows {
			if column >= 0 {
				if len(row) != len(headers) {
					return nil, fmt.Errorf("CSV row %d has %d fields; expected %d", rowIndex+2, len(row), len(headers))
				}
				fields := map[string]string{}
				for i, value := range row {
					if headers[i] != "" {
						fields[headers[i]] = strings.TrimSpace(value)
					}
				}
				add(row[column], fields)
			} else {
				for _, cell := range row {
					for _, email := range strings.Split(cell, ";") {
						add(email, nil)
					}
				}
			}
		}
	}
	// Merge useful fields from duplicates without multiplying recipients.
	var unique []Contact
	seen := map[string]int{}
	for _, contact := range contacts {
		if index, exists := seen[contact.Email]; exists {
			existing := unique[index].Fields
			for k, v := range contact.Fields {
				if existing[k] == "" {
					existing[k] = v
				}
			}
			// Never let a conflicting duplicate hide a prior negative result.
			for _, k := range []string{"status", "verification_status"} {
				if strings.EqualFold(contact.Fields[k], "invalid") {
					existing[k] = "invalid"
				}
			}
			for _, k := range []string{"unsubscribed", "suppressed", "disposable"} {
				if strings.EqualFold(contact.Fields[k], "true") {
					existing[k] = "true"
				}
			}
			continue
		}
		seen[contact.Email] = len(unique)
		unique = append(unique, contact)
	}
	if len(unique) == 0 {
		return nil, fmt.Errorf("no email addresses found; use TXT, CSV with an email column, or LeadForge JSON")
	}
	if len(unique) > maxContactCount {
		return nil, fmt.Errorf("maximum 10,000 addresses per batch")
	}
	return unique, nil
}

func readEmailList(data []byte) ([]string, error) {
	contacts, err := readContacts(data)
	if err != nil {
		return nil, err
	}
	emails := make([]string, len(contacts))
	for i, c := range contacts {
		emails[i] = c.Email
	}
	return emails, nil
}

func writePrivateFile(path string, data []byte) error {
	if err := ensureOutputParent(path); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".leadforge-write-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func contactCSV(records []map[string]string, columns []string) ([]byte, error) {
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.Write(columns); err != nil {
		return nil, err
	}
	for _, record := range records {
		row := make([]string, len(columns))
		for i, key := range columns {
			row[i] = verificationCSVCell(record[key])
		}
		if err := writer.Write(row); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	return buffer.Bytes(), writer.Error()
}

func ensureOutputParent(path string) error { return os.MkdirAll(filepath.Dir(path), 0700) }
