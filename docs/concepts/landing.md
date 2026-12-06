# Landing page and host resolution

The marketing page on the apex domain, the application on `app.<domain>` and the host resolution
that keeps both and the rental shop apart. Issue #3. The product is described in
[eventory.md](eventory.md).

`<domain>` stands for the apex domain, `eventory.cloud`. It is configuration and never appears in
code.

## Problem

- Eventory has no public page. A visitor who hears the name finds nothing about the product.
- Interest is recorded nowhere, so nobody can be told when the product opens.
- A waitlist collects personal data and sends advertising mail, which needs proven consent.
- The application sits behind a login and cannot carry public pages or legal texts.
- Three audiences share one domain: marketing visitors, tenant users and shop visitors. Two
  binaries serve them. A request on the wrong host must not be served by the nearest handler.
- The shop already resolves its tenant from the request host. Nothing yet says what happens for a
  host that is not a tenant's.

## Goals

- The apex serves prerendered pages in German and English under `/de` and `/en`.
- Every page of the landing and of the application carries a footer with the legal links.
- The imprint and the privacy policy exist on the landing in both languages, light and dark.
- `/imprint`, `/impressum`, `/privacy`, `/datenschutz` and `/datenschutzerklaerung` on the app host
  answer a 3xx to the landing. `/terms` and `/agb` exist on neither host until there is a price.
- A visitor joins the waitlist with double opt-in. A test proves that no mail but the
  confirmation mail reaches an unconfirmed address.
- The page says Eventory is in development. Every capability is worded as planned, never as
  available. A test fails on a present tense capability claim.
- The page gives no price and no figure. It says use is free during development and pricing
  follows.
- Every mockup on the page is labelled as a preview.
- Spam protection sets no cookie and calls no third party.
- Landing and application deploy, scale and fail independently. The landing never reads tenant
  data.
- Host resolution returns exactly one of apex, app, shop with one tenant, or none. A test covers
  each result.
- A tenant has a shop at `<tenant>.<domain>` or at its own domain, both from one table.
- A host that matches nothing is refused. No default handler and no default tenant answers it.
- `app` and reserved labels can never be a tenant slug.
- The domain appears in no code, text or test. A check fails on a literal domain.

## Non goals

- A signup flow. The app has no self registration, so the page never promises one.
- A price, a price table or a checkout.
- Terms of use for the app, the `/terms` and `/agb` routes and their redirects. All wait for the
  first price.
- Sending the launch notice or product news. This concept covers collecting and confirming.
- A newsletter tool, HTML mail, mail tracking or a cookie banner.
- Pattern matching of hosts. A shop host is an exact entry, never a rule that covers unknown hosts.
- Self service slug choice. Who picks and approves a slug is an open question.
- Anything govue provides or should provide. A missing piece is a govue issue first.
- Registering the domain or setting its DNS. That belongs to the infrastructure repository.

## Approach

### Deployments

- Same repository, separate deployments. The layout follows the solobill site.
- `landing/` is its own Vue project with its own lock file and prerender. It shares no code with
  `web/` except a copy of the theme, and a test fails when the copy drifts.
- `cmd/site-frontend` serves the prerendered build through govue `frontend`.
- `cmd/site-api` serves the waitlist on govue `optin`, with its own database and role.
- The role holds no grant on application data. The application holds none on the waitlist.
- Chart `eventory-site` is separate from the application chart. It deploys on its own.
- One release tag covers all images and both charts. Both charts deploy on their own.
- Images build for `linux/amd64` and `linux/arm64`, digest pinned, non root.
- This changes "one Helm chart" in [eventory.md](eventory.md) to two. That line needs an edit
  when this concept is accepted.
- Both hosts route `/api` to their own API. The browser sees one origin per host.

### Host resolution

- One package owns the decision. Every handler asks it. No handler reads `Host` itself.
- Hosts of the domain: the apex is the landing, `app.<domain>` is the basic app and
  `<tenant>.<domain>` is a shop. A tenant may also bring its own domain.
- Inputs: `APEX_HOST`, `APP_HOST` and a table of shop hosts. `APP_HOST` defaults to `app.` plus
  `APEX_HOST`.
- Apex and app host are configuration. Shop hosts are data, so a tenant host needs no release.
- Table `tenant_hosts` holds a unique `host` and a `tenant_id`. It is read through a repository.
- A tenant subdomain and an own domain are the same kind of row. The resolver does not tell them
  apart.
- A host under the apex is a valid row only with exactly one label in front of the apex. That
  label is ASCII letters, digits and hyphen, with no `xn--` prefix, and is not reserved.
- An own domain row stores the ASCII form, the punycode form. A row in Unicode form is refused.
- `app` and the reserved labels can never be a tenant slug.
- Reserved labels, proposed: `www`, `api`, `mail`, `smtp`, `admin`, `auth`, `login`, `status`,
  `docs`, `static`, `assets`, `cdn`, `ftp`. The list is a constant, not a domain.
- Rows under the apex are checked on write and again at startup. A violation fails startup.
- The function is pure over those inputs: `Resolve(host)` returns a kind and, for a shop, a tenant.
- Kinds: `marketing`, `app`, `shop` with a tenant, and `none`.
- The resolver reads the `Host` header only. It never reads `X-Forwarded-Host` or `Forwarded`.
- Assumption to verify when the chart is built: ingress drops or overwrites `X-Forwarded-Host`.
- The host is normalised first, in this order:
  - ASCII lower casing only. A byte outside ASCII stays as it is, so no row matches it.
  - Port stripping: a port after the last colon of a name, or after the closing bracket of an IPv6
    literal such as `[::1]:8443`.
  - An IP literal, with or without a port, is `none`.
  - One trailing dot is removed. A host that still ends in a dot, or has an empty label, is `none`.
  - An empty host is `none`.
- Matching is exact. No suffix match, no pattern match, no `www` handling in code.
- A subdomain of the apex is a shop only when its exact host is in the table. Any other answers
  `none`, so an unregistered slug is a 404 and not a default shop.
- A shop host equal to `APEX_HOST` or `APP_HOST` is refused on write and at startup.
- `none` answers `404` with no body that names a tenant. It never falls through to a default.
- The application binary serves `app` and `shop` only. A `marketing` host on it is refused.
- The site frontend serves `marketing` only. Every other host is refused there.
- Ingress routes by host as well. The resolver is the second check, so a wrong route fails closed.
- On `shop`, the resolved tenant is set on the transaction for row level security. The request
  carries no tenant choice.
- On `app`, the tenant comes from the session, never from the host.
- Tests, one per row of the table below, plus one for each normalisation rule:

| Host | Expected result |
| --- | --- |
| apex | `marketing` |
| `app.<apex>` | `app` |
| a registered own domain of a tenant | `shop` with its tenant |
| a second registered own domain | `shop` with its own tenant |
| a registered tenant subdomain | `shop` with its tenant |
| an unregistered host | `none` |
| an unregistered subdomain of the apex | `none` |
| a reserved label under the apex, such as `www` | `none` |
| a subdomain of a subdomain, such as `x.acme.<apex>` | `none` |
| apex in upper case | `marketing` |
| apex with a port | `marketing` |
| apex with one trailing dot | `marketing` |
| apex with two trailing dots | `none` |
| an IPv6 literal with a port, such as `[::1]:8443` | `none` |
| a host with a non ASCII character | `none` |
| a tenant slug with an `xn--` prefix, on write | refused |
| an own domain in Unicode form, on write | refused |
| `X-Forwarded-Host` naming a shop, `Host` naming the apex | `marketing` |
| an empty host | `none` |
| a shop host equal to the apex or the app host | refused on write |
| a shop host equal to the apex or the app host, found at startup | startup fails |
| a reserved or two label row under the apex, on write | refused |
| a reserved or two label row under the apex, found at startup | startup fails |

Consequences for DNS, certificates and cookies:

- Tenant subdomains need a wildcard record and a wildcard certificate for `*.<domain>`.
- The infrastructure repository owns both. A follow up issue there is an open question below.
- A wildcard certificate needs a DNS based challenge. Not verified for the issuer in use.
- The wildcard answers for unregistered slugs too. The resolver then returns 404 for them.
- Cookies carry no `Domain` attribute, so a shop host never receives an app session. Not verified
  for Eventory.

### Legal pages and footer

- Imprint and privacy are govue legal routes on the landing. Routes, aliases and locale redirects
  come from govue, not from this repository.
- The app host redirects the legal paths to the landing. The landing URL is configuration.
- The app footer links the landing pages. The landing footer links the same pages.
- The imprint carries over from `ostendorf.tech`, written fresh for this domain. It has no
  dispute resolution section.
- The privacy policy is written for this domain. It names the facts of the waitlist, the mail
  sender, the server logs and the hosting. The owner reviews every text. The texts are not legal
  advice.
- The domain in a text comes from configuration. The build does not bake it in.

### Domain as configuration

- The landing reads its environment from a runtime `/config.json`, as the solobill site does.
- Login URL, app URL and landing URL are values of the site chart.
- Sitemap, canonical links and legal texts need the domain too. The prerender cannot hold it.
- Recommendation: the site frontend fills the domain at request time. Not verified against govue.
- If govue cannot, a govue issue comes first. The site does not keep a private copy.

### Waitlist

- States: `unconfirmed`, `confirmed`, deleted. An unsubscribe deletes the row at once.
- A request creates an `unconfirmed` row and sends one confirmation mail with no advertising.
- Nothing else is ever sent to an unconfirmed address. A test proves it.
- Proof of consent is request time, confirmation time and consent text version. No IP address.
- Tokens are random and single purpose. Only a hash is stored. A mail link opens a landing page
  that sends a `POST`. A `GET` never changes state.
- A request for a known address answers like a new one. A per address limit caps mails.
- A purge job deletes unconfirmed rows past their expiry.
- Spam protection is govue `optin`: proof of work and a per client limit. No cookie, no third
  party, no captcha service.
- `site-api` runs one replica with strategy `Recreate` while limiter state is per process.
- Retention and the expiry value are open questions below.

### Frontend

- Sections and wording are open questions below. The frame is fixed: in development, planned.
- A login button at the top right leads to the app host. A register button stays out.
- Mockups come from the real application with fake data and carry a "preview" label.
- Light and dark mode use the shared theme and the theme switch.
- A test fails on a key missing in one language and on a capability sentence without a planned
  word, as in the solobill site.

## Alternatives

- Landing inside the application SPA: one build and one release for two audiences, and public
  pages need prerender.
- Waitlist inside the application API: couples releases and puts addresses next to tenant data.
- One chart for both: one rollout, against the owner's wish for independent deployment.
- A separate repository for the landing: duplicates tooling, and a copied theme drifts unseen.
- Resolve the host in ingress only: a misrouted request would reach the wrong handler unchecked.
- Fall back to a default tenant for an unknown host: leaks one tenant's catalogue to any host.
- Tenant subdomains only, no own domains: the first shop is `shop.ostendorf.tech`.
- Shops under a path such as `/shop/<tenant>`: the shop already resolves its tenant from the host.
- Matching a pattern such as `*.<domain>` to a tenant slug: an unknown slug must answer 404, and
  only an exact lookup guarantees it.
- Own domains only, no subdomains: every tenant would need its own DNS and certificate first.
- A hosted newsletter service: a third party processor with its own consent flow.
- A captcha service: a third party and often a cookie. Both are ruled out.
- A static host for the landing: no waitlist API and no govue `frontend` headers.

## Decisions

Decided on 2026-12-03:

- 2026-12-03: the domain is `eventory.cloud`. The apex is the landing, `app.eventory.cloud` is
  the app.
- 2026-12-03: the domain stays configuration. It is never hardcoded in code, texts or tests.
- 2026-12-03: the landing is built like the solobill site: a `landing/` folder, its own Vite
  project with prerender, its own chart, independent deployment.
- 2026-12-03: the app host redirects `/imprint`, `/impressum`, `/privacy`, `/datenschutz` and
  `/datenschutzerklaerung` with a 3xx.
- 2026-12-03: no terms page and no `/terms` or `/agb` redirect until there is a price.
- 2026-12-03: every page, the application included, carries a footer with the legal links.
- 2026-12-03: light and dark mode. Nothing govue provides is built in the site.

Decided on 2026-12-04:

- 2026-12-04: `<tenant>.eventory.cloud` is a shop domain. `app.eventory.cloud` is the basic app.
- 2026-12-04: a subdomain is a shop only when its exact host is registered for a tenant.
- 2026-12-04: an unregistered subdomain answers 404. No pattern matching of unknown hosts.
- 2026-12-04: `app` and reserved labels can never be a tenant slug.
- 2026-12-04: own domains per tenant stay possible through the same table.
- 2026-12-04: tenant subdomains need a wildcard record and certificate for `*.eventory.cloud`.

Decided in issue 3, date not recorded here:

- Landing and application are separate deployments of one repository.
- A second binary, a second chart, one release tag, independent deployment.
- The page is a full marketing page, framed as in development.
- Every capability is called planned, never available (UWG section 5).
- Use is free during development and pricing follows. No figure is named.
- Mockups are labelled as previews.
- The waitlist uses double opt-in. Unconfirmed entries get only the confirmation mail
  (UWG section 7).
- The landing carries the imprint and the privacy policy, in German and English.
- The business is the one behind `ostendorf.tech`, so its imprint data carries over.
- The privacy policy is written for this domain.
- Spam protection uses no third party and no cookie.
- Host resolution tells apex, app host and shop host apart, with a test for each.
- A host that matches none is refused. No fall through to a default.

A decision here that is expensive to reverse becomes an ADR, as ADR 0002 does for the solobill
site. Own deployment and host resolution qualify.

## Open questions

- Trademark: is the name Eventory free to use? Owner: owner.
  Recommendation: check before the page goes live.
- Wildcard DNS and certificate for `*.eventory.cloud`. Owner: owner.
  Recommendation: file an issue in the infrastructure repository before the first tenant
  subdomain goes live, with a DNS challenge for the certificate.
- Reserved labels and slug rules: who picks and approves a slug? Owner: owner.
  Recommendation: the proposed list above, an operator approved slug, 3 to 30 characters.
- Operator: the imprint carries over, but who contracts with tenants and processes their data?
  Owner: owner.
  Recommendation: the business behind `ostendorf.tech`, with an AVV on the landing before a
  tenant signs up.
- Mail sender: which address and which relay? Owner: owner.
  Recommendation: `noreply@<domain>` through the SMTP service of `ostendorf.tech`, with SPF, DKIM
  and DMARC for the domain set in the infrastructure repository. Not verified: govue `mail` does
  no DKIM signing, so the relay must sign.
- Imprint address: Recommendation: `info@<domain>`, created before the page goes live.
- Wording: German form and tone. Owner: owner.
  Recommendation: formal Sie, English second, copy checked line by line against the code.
- Sections: Owner: owner.
  Recommendation: hero, planned capabilities, previews, status and pricing note, waitlist.
- Waitlist retention: Owner: owner.
  Recommendation: unconfirmed rows deleted after 48 hours, confirmed rows 12 months after the
  launch mail, as in the solobill site.
- Legal basis of the waitlist: consent, Art. 6(1)(a) GDPR. Owner: owner.
  Recommendation: confirm, and say in the consent text that it covers launch and product news.
- Shop host to app host: should `shop.ostendorf.tech` link to the apex? Owner: owner.
  Recommendation: no link. The shop is the tenant's page, not Eventory's.
- `www.<domain>`: Owner: owner.
  Recommendation: redirect to the apex in ingress, never in the resolver. The label is reserved.
- The govue issues for `optin` and the waitlist form exist for the solobill site. Owner:
  maintainer. Next: link them and check the prerender covers a multi route site.
