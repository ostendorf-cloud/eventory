// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package tenant

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const testApex = "eventory.test"

var (
	acmeID  = uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	rentID  = uuid.MustParse("00000000-0000-0000-0000-00000000000b")
	otherID = uuid.MustParse("00000000-0000-0000-0000-00000000000c")
)

// testRows are the registered shop hosts of the tests. Rows are stored in
// ASCII, so a Unicode host matches none of them. The row with the nil
// tenant is broken on purpose: it proves the resolver fails closed.
func testRows() map[string]uuid.UUID {
	return map[string]uuid.UUID{
		"acme." + testApex:         acmeID,
		"shop.acme-rental.example": acmeID,
		"tickets.rent.example":     rentID,
		"xn--bcher-kva.example":    otherID,
		"nil.other.example":        uuid.Nil,
	}
}

func newTestResolver(t *testing.T, cfg Config) *Resolver {
	t.Helper()

	rows := testRows()

	r, err := NewResolver(cfg, func(host string) (uuid.UUID, bool) {
		id, ok := rows[host]

		return id, ok
	})
	if err != nil {
		t.Fatalf("NewResolver: %v", err)
	}

	return r
}

func TestResolve(t *testing.T) {
	t.Parallel()

	r := newTestResolver(t, Config{ApexHost: testApex})

	tests := []struct {
		name string
		host string
		want Result
	}{
		// Rows of the spec table.
		{name: "apex", host: testApex, want: Result{Kind: KindMarketing}},
		{name: "app host", host: "app." + testApex, want: Result{Kind: KindApp}},
		{name: "registered own domain", host: "shop.acme-rental.example", want: Result{Kind: KindShop, TenantID: acmeID}},
		{name: "second registered own domain", host: "tickets.rent.example", want: Result{Kind: KindShop, TenantID: rentID}},
		{name: "registered tenant subdomain", host: "acme." + testApex, want: Result{Kind: KindShop, TenantID: acmeID}},
		{name: "unregistered host", host: "unknown.example", want: Result{Kind: KindNone}},
		{name: "unregistered subdomain of the apex", host: "nobody." + testApex, want: Result{Kind: KindNone}},
		{name: "reserved label under the apex", host: "www." + testApex, want: Result{Kind: KindNone}},
		{name: "subdomain of a subdomain", host: "x.acme." + testApex, want: Result{Kind: KindNone}},
		{name: "apex in upper case", host: "EVENTORY.Test", want: Result{Kind: KindMarketing}},
		{name: "apex with a port", host: testApex + ":8443", want: Result{Kind: KindMarketing}},
		{name: "apex with one trailing dot", host: testApex + ".", want: Result{Kind: KindMarketing}},
		{name: "apex with two trailing dots", host: testApex + "..", want: Result{Kind: KindNone}},
		{name: "IPv6 literal with a port", host: "[::1]:8443", want: Result{Kind: KindNone}},
		{name: "host with a non ASCII character", host: "bücher.example", want: Result{Kind: KindNone}},
		{name: "empty host", host: "", want: Result{Kind: KindNone}},

		// One row per normalisation rule not already covered above.
		{name: "lower casing applies to a shop host", host: "Acme." + strings.ToUpper(testApex), want: Result{Kind: KindShop, TenantID: acmeID}},
		{name: "punycode form of a registered own domain", host: "XN--BCHER-KVA.example", want: Result{Kind: KindShop, TenantID: otherID}},
		{name: "port on a shop host", host: "shop.acme-rental.example:443", want: Result{Kind: KindShop, TenantID: acmeID}},
		{name: "empty port is stripped", host: testApex + ":", want: Result{Kind: KindMarketing}},
		{name: "port that is not digits", host: testApex + ":https", want: Result{Kind: KindNone}},
		{name: "host that is only a port", host: ":8443", want: Result{Kind: KindNone}},
		{name: "IPv6 literal without a port", host: "[::1]", want: Result{Kind: KindNone}},
		{name: "bare IPv6 literal", host: "::1", want: Result{Kind: KindNone}},
		{name: "IPv4 literal", host: "127.0.0.1", want: Result{Kind: KindNone}},
		{name: "IPv4 literal with a port", host: "127.0.0.1:8080", want: Result{Kind: KindNone}},
		{name: "IPv4 literal with a trailing dot", host: "127.0.0.1.", want: Result{Kind: KindNone}},
		{name: "a lone dot", host: ".", want: Result{Kind: KindNone}},
		{name: "empty label in the middle", host: "acme..eventory.test", want: Result{Kind: KindNone}},
		{name: "leading dot", host: "." + testApex, want: Result{Kind: KindNone}},
		{name: "trailing dot and port", host: testApex + ".:8443", want: Result{Kind: KindMarketing}},
		{name: "shop host with one trailing dot", host: "acme." + testApex + ".", want: Result{Kind: KindShop, TenantID: acmeID}},

		// Exact matching.
		{name: "suffix of a registered host", host: "acme-rental.example", want: Result{Kind: KindNone}},
		{name: "registered host as a subdomain of another", host: "x.shop.acme-rental.example", want: Result{Kind: KindNone}},
		{name: "apex as a subdomain of a foreign host", host: testApex + ".evil.example", want: Result{Kind: KindNone}},
		{name: "apex with a prefix that is no label boundary", host: "xeventory.test", want: Result{Kind: KindNone}},
		{name: "registered row without a tenant fails closed", host: "nil.other.example", want: Result{Kind: KindNone}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := r.Resolve(tt.host); got != tt.want {
				t.Fatalf("Resolve(%q) = %+v, want %+v", tt.host, got, tt.want)
			}
		})
	}
}

func TestLowerASCII(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, in, want string
	}{
		{name: "ASCII letters", in: "AbC.Example", want: "abc.example"},
		{name: "non ASCII letters stay", in: "ÄB.Ü", want: "Äb.Ü"},
		{name: "digits and hyphen stay", in: "A-1", want: "a-1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := lowerASCII(tt.in); got != tt.want {
				t.Fatalf("lowerASCII(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestResolveHonoursAnExplicitAppHost(t *testing.T) {
	t.Parallel()

	r := newTestResolver(t, Config{ApexHost: "Eventory.Test", AppHost: "Console.Eventory.Test"})

	if got := r.Resolve("console.eventory.test").Kind; got != KindApp {
		t.Errorf("explicit app host resolves to %q, want %q", got, KindApp)
	}

	if got := r.Resolve("app.eventory.test").Kind; got != KindNone {
		t.Errorf("default app host resolves to %q when another is configured, want %q", got, KindNone)
	}

	if got := r.Resolve("EVENTORY.test").Kind; got != KindMarketing {
		t.Errorf("configured upper case apex resolves to %q, want %q", got, KindMarketing)
	}
}

func TestNewResolverRefusesBadInput(t *testing.T) {
	t.Parallel()

	lookup := func(string) (uuid.UUID, bool) { return uuid.Nil, false }

	tests := []struct {
		name   string
		cfg    Config
		lookup Lookup
	}{
		{name: "empty apex", cfg: Config{}, lookup: lookup},
		{name: "apex with a port", cfg: Config{ApexHost: "eventory.test:8443"}, lookup: lookup},
		{name: "apex in Unicode", cfg: Config{ApexHost: "evéntory.test"}, lookup: lookup},
		{name: "apex is an IP literal", cfg: Config{ApexHost: "127.0.0.1"}, lookup: lookup},
		{name: "app host equals apex", cfg: Config{ApexHost: testApex, AppHost: "EVENTORY.test."}, lookup: lookup},
		{name: "invalid app host", cfg: Config{ApexHost: testApex, AppHost: "app..eventory.test"}, lookup: lookup},
		{name: "nil lookup", cfg: Config{ApexHost: testApex}, lookup: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := NewResolver(tt.cfg, tt.lookup); err == nil {
				t.Fatalf("NewResolver(%+v) succeeded, want an error", tt.cfg)
			}
		})
	}
}

func TestValidateShopHost(t *testing.T) {
	t.Parallel()

	r := newTestResolver(t, Config{ApexHost: testApex})
	custom := newTestResolver(t, Config{ApexHost: testApex, AppHost: "console.other.example"})

	tests := []struct {
		name     string
		resolver *Resolver
		host     string
		refused  bool
	}{
		// Rows of the spec table.
		{name: "tenant slug with an xn-- prefix", resolver: r, host: "xn--acme." + testApex, refused: true},
		{name: "own domain in Unicode form", resolver: r, host: "bücher.example", refused: true},
		{name: "host equal to the apex", resolver: r, host: testApex, refused: true},
		{name: "host equal to the default app host", resolver: r, host: "app." + testApex, refused: true},
		{name: "host equal to a configured app host", resolver: custom, host: "console.other.example", refused: true},
		{name: "reserved label under the apex", resolver: r, host: "www." + testApex, refused: true},
		{name: "two label row under the apex", resolver: r, host: "x.acme." + testApex, refused: true},

		// Valid rows.
		{name: "tenant subdomain", resolver: r, host: "acme." + testApex},
		{name: "slug with digits and inner hyphens", resolver: r, host: "acme-2-rent." + testApex},
		{name: "own domain", resolver: r, host: "shop.acme-rental.example"},
		{name: "own domain in punycode", resolver: r, host: "xn--bcher-kva.example"},
		{name: "own domain that only ends like the apex", resolver: r, host: "xeventory.test"},
		{name: "app label under another apex is a plain own domain", resolver: r, host: "app.other.example"},

		// The slug rule.
		{name: "app label as a slug on a custom app host", resolver: custom, host: "app." + testApex, refused: true},
		{name: "slug with a leading hyphen", resolver: r, host: "-acme." + testApex, refused: true},
		{name: "slug with a trailing hyphen", resolver: r, host: "acme-." + testApex, refused: true},
		{name: "slug with an underscore", resolver: r, host: "ac_me." + testApex, refused: true},
		{name: "slug of 63 characters", resolver: r, host: strings.Repeat("a", 63) + "." + testApex},
		{name: "slug of 64 characters", resolver: r, host: strings.Repeat("a", 64) + "." + testApex, refused: true},

		// The stored form.
		{name: "empty host", resolver: r, host: "", refused: true},
		{name: "upper case host", resolver: r, host: "Acme." + testApex, refused: true},
		{name: "host with a port", resolver: r, host: "acme." + testApex + ":8443", refused: true},
		{name: "host with a trailing dot", resolver: r, host: "acme." + testApex + ".", refused: true},
		{name: "host with an empty label", resolver: r, host: "acme..example", refused: true},
		{name: "IPv4 literal", resolver: r, host: "127.0.0.1", refused: true},
		{name: "IPv6 literal", resolver: r, host: "[::1]", refused: true},
		{name: "own domain label with a leading hyphen", resolver: r, host: "-shop.acme-rental.example", refused: true},
		{name: "own domain longer than 253 characters", resolver: r, host: strings.Repeat(strings.Repeat("a", 60)+".", 5) + "example", refused: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.resolver.ValidateShopHost(tt.host)

			if tt.refused {
				if !errors.Is(err, ErrInvalidShopHost) {
					t.Fatalf("ValidateShopHost(%q) = %v, want an error wrapping ErrInvalidShopHost", tt.host, err)
				}

				return
			}

			if err != nil {
				t.Fatalf("ValidateShopHost(%q) = %v, want nil", tt.host, err)
			}
		})
	}
}

func TestValidateShopHostRefusesEveryReservedLabel(t *testing.T) {
	t.Parallel()

	r := newTestResolver(t, Config{ApexHost: testApex})

	for _, label := range []string{
		"app", "www", "api", "mail", "smtp", "admin", "auth", "login",
		"status", "docs", "static", "assets", "cdn", "ftp",
	} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()

			if err := r.ValidateShopHost(label + "." + testApex); !errors.Is(err, ErrInvalidShopHost) {
				t.Fatalf("ValidateShopHost(%q) = %v, want ErrInvalidShopHost", label, err)
			}
		})
	}
}

func TestValidateShopHosts(t *testing.T) {
	t.Parallel()

	r := newTestResolver(t, Config{ApexHost: testApex})

	tests := []struct {
		name  string
		hosts []string
		bad   []string
	}{
		{name: "no rows", hosts: nil},
		{name: "valid rows", hosts: []string{"acme." + testApex, "shop.acme-rental.example"}},
		{name: "a row equal to the apex", hosts: []string{"acme." + testApex, testApex}, bad: []string{testApex}},
		{name: "a row equal to the app host", hosts: []string{"app." + testApex}, bad: []string{"app." + testApex}},
		{name: "a reserved row", hosts: []string{"www." + testApex}, bad: []string{"www." + testApex}},
		{name: "a two label row", hosts: []string{"x.acme." + testApex}, bad: []string{"x.acme." + testApex}},
		{name: "every violating row is named", hosts: []string{"www." + testApex, "acme." + testApex, "x.y." + testApex}, bad: []string{"www." + testApex, "x.y." + testApex}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := r.ValidateShopHosts(tt.hosts)

			if len(tt.bad) == 0 {
				if err != nil {
					t.Fatalf("ValidateShopHosts = %v, want nil", err)
				}

				return
			}

			if !errors.Is(err, ErrInvalidShopHost) {
				t.Fatalf("ValidateShopHosts = %v, want an error wrapping ErrInvalidShopHost", err)
			}

			for _, host := range tt.bad {
				if !strings.Contains(err.Error(), host) {
					t.Errorf("error %q does not name the violating row %q", err, host)
				}
			}
		})
	}
}
