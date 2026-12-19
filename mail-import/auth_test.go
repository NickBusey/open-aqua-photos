package main

import "testing"

func TestParseAuthResults(t *testing.T) {
	servID, results := parseAuthResults(`mx.google.com (version 1);
       dkim=pass header.i=@example.com header.s=sel header.b="ab;cd";
       spf=pass (google.com: domain of a@example.com designates 192.0.2.1 as permitted sender) smtp.mailfrom=a@example.com;
       dmarc=pass (p=NONE sp=NONE dis=NONE) header.from=example.com`)
	if servID != "mx.google.com" {
		t.Fatalf("authserv-id = %q", servID)
	}
	if len(results) != 3 {
		t.Fatalf("results = %+v", results)
	}
	if results[0].method != "dkim" || results[0].props["header.i"] != "@example.com" {
		t.Errorf("dkim = %+v", results[0])
	}
	if results[2].method != "dmarc" || results[2].result != "pass" || results[2].props["header.from"] != "example.com" {
		t.Errorf("dmarc = %+v", results[2])
	}
}

func TestVerifySender(t *testing.T) {
	trusted := []string{"mx.example.net", "*.messagingengine.example", "dmarc.mail.example"}
	tests := []struct {
		name    string
		headers []string
		from    string
		want    bool
	}{
		{"dmarc pass", []string{"mx.example.net; spf=pass; dmarc=pass header.from=family.example"}, "gran@family.example", true},
		{"dmarc for another domain", []string{"mx.example.net; dmarc=pass header.from=other.example"}, "gran@family.example", false},
		{"aligned dkim", []string{"mx.example.net; dkim=pass header.d=family.example; dmarc=none"}, "gran@family.example", true},
		{"dkim from parent domain", []string{"mx.example.net; dkim=pass header.d=family.example"}, "gran@mail.family.example", true},
		{"unaligned dkim", []string{"mx.example.net; dkim=pass header.d=bulkmailer.example; dmarc=fail"}, "gran@family.example", false},
		{"spf only", []string{"mx.example.net; spf=pass smtp.mailfrom=family.example"}, "gran@family.example", false},
		{"other server", []string{"evil.example; dmarc=pass header.from=family.example"}, "gran@family.example", false},
		{"forged header below the real one", []string{
			"mx.example.net; dmarc=fail header.from=family.example",
			"mx.example.net; dmarc=pass header.from=family.example",
		}, "gran@family.example", false},
		{"no headers", nil, "gran@family.example", false},
		{"servid case", []string{"MX.Example.NET; dmarc=pass"}, "gran@family.example", true},
		{"pattern", []string{"mx6.messagingengine.example; dmarc=pass header.from=family.example"}, "gran@family.example", true},
		{"pattern needs a subdomain", []string{"messagingengine.example; dmarc=pass"}, "gran@family.example", false},
		{"forged pattern host below the real one", []string{
			"mx3.messagingengine.example; dmarc=fail header.from=family.example",
			"mx9.messagingengine.example; dmarc=pass header.from=family.example",
		}, "gran@family.example", false},
		{"separate headers per method", []string{
			"dkim-verifier.mail.example; dkim=fail header.d=family.example",
			"dmarc.mail.example; dmarc=pass header.from=family.example",
		}, "gran@family.example", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, reason := verifySender(test.headers, trusted, test.from)
			if got != test.want {
				t.Errorf("verifySender = %v (%s), want %v", got, reason, test.want)
			}
		})
	}
}
