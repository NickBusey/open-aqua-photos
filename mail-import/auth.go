package main

import (
	"strings"
)

// authResult is one "method=result ptype.property=value ..." entry of an RFC 8601
// Authentication-Results header.
type authResult struct {
	method string
	result string
	props  map[string]string
}

// parseAuthResults returns the authserv-id and results of one Authentication-Results value.
func parseAuthResults(value string) (string, []authResult) {
	segments := strings.Split(stripComments(value), ";")
	fields := strings.Fields(segments[0])
	if len(fields) == 0 {
		return "", nil
	}
	servID := strings.ToLower(fields[0])
	var results []authResult
	for _, segment := range segments[1:] {
		tokens := strings.Fields(segment)
		if len(tokens) == 0 {
			continue
		}
		method, result, ok := strings.Cut(tokens[0], "=")
		if !ok {
			continue
		}
		method, _, _ = strings.Cut(method, "/")
		entry := authResult{method: strings.ToLower(method), result: strings.ToLower(result), props: map[string]string{}}
		for _, token := range tokens[1:] {
			key, value, ok := strings.Cut(token, "=")
			if ok && strings.Contains(key, ".") {
				entry.props[strings.ToLower(key)] = strings.Trim(value, `"`)
			}
		}
		results = append(results, entry)
	}
	return servID, results
}

// stripComments removes RFC 5322 comments, which may nest, and quoted semicolons' special meaning.
func stripComments(value string) string {
	var out strings.Builder
	depth, quoted, escaped := 0, false, false
	for _, r := range value {
		switch {
		case escaped:
			escaped = false
			if depth == 0 {
				out.WriteRune(r)
			}
			continue
		case r == '\\':
			escaped = true
			if depth == 0 {
				out.WriteRune(r)
			}
			continue
		case quoted:
			if r == '"' {
				quoted = false
			}
			if r == ';' {
				r = ' '
			}
			out.WriteRune(r)
			continue
		case r == '"' && depth == 0:
			quoted = true
		case r == '(':
			depth++
			continue
		case r == ')' && depth > 0:
			depth--
			if depth == 0 {
				out.WriteRune(' ')
			}
			continue
		}
		if depth == 0 {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// authServMatch reports whether an authserv-id matches a configured ID or a "*.example.com" pattern.
func authServMatch(pattern, servID string) bool {
	pattern = strings.ToLower(pattern)
	if suffix, ok := strings.CutPrefix(pattern, "*"); ok && strings.HasPrefix(suffix, ".") {
		return strings.HasSuffix(servID, suffix) && len(servID) > len(suffix)
	}
	return servID == pattern
}

// verifySender checks Authentication-Results headers written by the trusted receiving servers.
// A server prepends its header, so a copy forged inside the original message sits lower down.
// Only the topmost header matching each trusted ID or pattern counts. The From domain must pass
// DMARC or carry an aligned DKIM signature.
func verifySender(headers []string, trusted []string, fromAddress string) (bool, string) {
	_, fromDomain, ok := strings.Cut(strings.ToLower(fromAddress), "@")
	if !ok {
		return false, "the From address has no domain"
	}
	used := make([]bool, len(trusted))
	dmarc := "none"
	found := false
	for _, header := range headers {
		servID, results := parseAuthResults(header)
		match := -1
		for i, pattern := range trusted {
			if authServMatch(pattern, servID) {
				match = i
				break
			}
		}
		if match < 0 || used[match] {
			continue
		}
		used[match], found = true, true
		for _, result := range results {
			switch result.method {
			case "dmarc":
				headerFrom := strings.ToLower(result.props["header.from"])
				if headerFrom != "" && headerFrom != fromDomain {
					continue
				}
				if result.result == "pass" {
					return true, "DMARC pass"
				}
				dmarc = result.result
			case "dkim":
				signer := strings.ToLower(result.props["header.d"])
				if signer == "" {
					if _, identity, ok := strings.Cut(strings.ToLower(result.props["header.i"]), "@"); ok {
						signer = identity
					}
				}
				if result.result == "pass" && strings.Contains(signer, ".") && (signer == fromDomain || strings.HasSuffix(fromDomain, "."+signer)) {
					return true, "DKIM pass for " + signer
				}
			}
		}
	}
	if !found {
		return false, "no Authentication-Results header from " + strings.Join(trusted, ", ")
	}
	return false, "DMARC " + dmarc + " and no DKIM signature aligned with " + fromDomain
}
