// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

// Package tenant decides, from the request host alone, which part of
// Eventory a request is for: the marketing landing, the basic app, or the
// shop of one tenant. Every handler asks this package and none reads the
// Host header itself. The rules are in docs/concepts/landing.md, section
// "Host resolution".
//
// The package is pure Go. It imports no storage package and does no I/O:
// the shop hosts reach it through a Lookup the caller supplies.
package tenant

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/google/uuid"
)

// Kind is what a host resolves to.
type Kind string

const (
	// KindNone is every host that is not served. The caller answers 404
	// with no body that names a tenant. It never falls through to a default.
	KindNone Kind = "none"
	// KindMarketing is the apex host, the landing.
	KindMarketing Kind = "marketing"
	// KindApp is the app host, the basic app. Its tenant comes from the
	// session, never from the host.
	KindApp Kind = "app"
	// KindShop is a registered shop host. Result.TenantID names its tenant.
	KindShop Kind = "shop"
)

// Result is the answer of Resolve. TenantID is set for KindShop only.
type Result struct {
	Kind     Kind
	TenantID uuid.UUID
}

// Lookup finds the tenant that owns an exact, already normalised shop
// host. It reports false for a host that is not registered.
type Lookup func(host string) (tenantID uuid.UUID, ok bool)

// Config holds the two hosts that are configuration. Shop hosts are data.
type Config struct {
	// ApexHost is the domain of the landing, for example "eventory.example".
	ApexHost string
	// AppHost is the host of the basic app. Empty means "app." plus ApexHost.
	AppHost string
}

// ErrInvalidShopHost is wrapped by every refusal of a shop host row.
var ErrInvalidShopHost = errors.New("invalid shop host")

const (
	maxLabelLength = 63
	maxHostLength  = 253
	punycodePrefix = "xn--"
	appLabel       = "app"
)

// Resolver resolves request hosts. It holds only configuration and the
// lookup, so it is safe for concurrent use as long as the lookup is.
type Resolver struct {
	apex   string
	app    string
	lookup Lookup
}

// NewResolver validates cfg and returns a Resolver. Both hosts are
// normalised the same way a request host is, so a configured upper case
// apex still matches.
func NewResolver(cfg Config, lookup Lookup) (*Resolver, error) {
	if lookup == nil {
		return nil, errors.New("tenant: lookup is nil")
	}

	apex, err := configHost("apex host", cfg.ApexHost)
	if err != nil {
		return nil, err
	}

	appRaw := cfg.AppHost
	if appRaw == "" {
		appRaw = appLabel + "." + apex
	}

	app, err := configHost("app host", appRaw)
	if err != nil {
		return nil, err
	}

	if app == apex {
		return nil, errors.New("tenant: app host equals the apex host")
	}

	return &Resolver{apex: apex, app: app, lookup: lookup}, nil
}

func configHost(name, raw string) (string, error) {
	host, ok := normalise(raw)
	if !ok || strings.Contains(raw, ":") || !validHostname(host) {
		return "", fmt.Errorf("tenant: %s %q is not a valid ASCII host name", name, raw)
	}

	return host, nil
}

// Resolve answers what host is for. It reads the host string only, never
// X-Forwarded-Host or Forwarded. Matching is exact: no suffix match, no
// pattern match, no special case for www.
func (r *Resolver) Resolve(host string) Result {
	h, ok := normalise(host)
	if !ok {
		return Result{Kind: KindNone}
	}

	switch h {
	case r.apex:
		return Result{Kind: KindMarketing}
	case r.app:
		return Result{Kind: KindApp}
	}

	tenantID, found := r.lookup(h)
	// A registered host without a tenant is a broken row. Fail closed.
	if !found || tenantID == uuid.Nil {
		return Result{Kind: KindNone}
	}

	return Result{Kind: KindShop, TenantID: tenantID}
}

// ValidateShopHost checks a shop host row before it is written. It
// returns an error wrapping ErrInvalidShopHost for a row that must be
// refused, and nil for a valid one.
//
// The host must already be in its stored form: ASCII, lower case, no port,
// no trailing dot, not an IP literal. An own domain is stored in punycode,
// so a Unicode form is refused. A host under the apex needs exactly one
// label in front of it, and that label must be a valid, unreserved slug.
func (r *Resolver) ValidateShopHost(host string) error {
	if host == "" {
		return refuse("host is empty")
	}

	if !isASCII(host) {
		return refuse("host is not ASCII, store the punycode form")
	}

	h, ok := normalise(host)
	if !ok || h != host {
		return refuse("host is not in stored form: lower case, no port, no trailing dot, no IP literal")
	}

	if h == r.apex || h == r.app {
		return refuse("host equals the apex host or the app host")
	}

	if !validHostname(h) {
		return refuse("host is not a valid host name")
	}

	label, underApex := strings.CutSuffix(h, "."+r.apex)
	if !underApex {
		// An own domain. Its labels passed validHostname, which allows
		// the xn-- punycode form.
		return nil
	}

	if strings.Contains(label, ".") {
		return refuse("host needs exactly one label in front of the apex")
	}

	if strings.HasPrefix(label, punycodePrefix) {
		return refuse("tenant slug starts with xn--")
	}

	if reservedLabel(label) {
		return refuse("tenant slug is a reserved label")
	}

	return nil
}

// ValidateShopHosts runs ValidateShopHost over every stored row. It is the
// startup check: a non nil result means startup must fail. All violating
// rows are named in the error.
func (r *Resolver) ValidateShopHosts(hosts []string) error {
	var errs []error

	for _, host := range hosts {
		if err := r.ValidateShopHost(host); err != nil {
			errs = append(errs, fmt.Errorf("shop host %q: %w", host, err))
		}
	}

	return errors.Join(errs...)
}

func refuse(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidShopHost, reason)
}

// normalise applies the normalisation order of the spec and reports false
// for a host that resolves to none: lower casing of ASCII only, port
// stripping, IP literal, one trailing dot, empty label, empty host. A byte
// outside ASCII stays as it is, so no row matches it.
func normalise(host string) (string, bool) {
	h := lowerASCII(host)

	// A bracketed host is an IPv6 literal, with or without a port.
	if strings.HasPrefix(h, "[") {
		return "", false
	}

	switch strings.Count(h, ":") {
	case 0:
	case 1:
		name, port, _ := strings.Cut(h, ":")
		if !allDigits(port) {
			return "", false
		}

		h = name
	default:
		// More than one colon without brackets is a bare IPv6 literal.
		return "", false
	}

	h = strings.TrimSuffix(h, ".")

	// Checked after the dot is removed, so "127.0.0.1." is an IP literal too.
	if _, err := netip.ParseAddr(h); err == nil {
		return "", false
	}

	if h == "" || strings.HasPrefix(h, ".") || strings.HasSuffix(h, ".") || strings.Contains(h, "..") {
		return "", false
	}

	return h, true
}

// lowerASCII lower cases A to Z only. strings.ToLower would also fold
// non ASCII letters, which the spec forbids.
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}

	return string(b)
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}

	return true
}

func allDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}

	return true
}

// validHostname reports whether every label is a valid ASCII label and the
// whole name fits. An xn-- label is valid here: own domains use punycode.
func validHostname(host string) bool {
	if host == "" || len(host) > maxHostLength {
		return false
	}

	for label := range strings.SplitSeq(host, ".") {
		if !validLabel(label) {
			return false
		}
	}

	return true
}

// validLabel is the slug rule without the reserved list and the xn--
// prefix check: ASCII letters, digits and hyphen, no leading or trailing
// hyphen, 1 to 63 characters.
func validLabel(label string) bool {
	if label == "" || len(label) > maxLabelLength {
		return false
	}

	if label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}

	for i := range len(label) {
		c := label[i]

		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-':
		default:
			return false
		}
	}

	return true
}

// reservedLabel reports whether label can never be a tenant slug: "app"
// and the reserved labels of the spec. It is a switch over constants, not
// data, so a change needs a release.
func reservedLabel(label string) bool {
	switch label {
	case appLabel, "www", "api", "mail", "smtp", "admin", "auth", "login",
		"status", "docs", "static", "assets", "cdn", "ftp":
		return true
	default:
		return false
	}
}
