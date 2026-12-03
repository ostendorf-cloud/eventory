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
- One Go service will answer three audiences: marketing visitors, tenant users and shop visitors.
  A request for the wrong audience on a host must not be served by whatever handler is nearest.
- The shop already resolves its tenant from the request host. Nothing yet says what happens for a
  host that is not a tenant's.

## Goals

- The apex serves prerendered pages in German and English under `/de` and `/en`.
- Every page of the landing and of the application carries a footer with the legal links.
- The imprint and the privacy policy exist on the landing in both languages, light and dark.
- `/imprint`, `/impressum`, `/privacy`, `/datenschutz`, `/terms` and `/agb` on the app host answer
  a 3xx to the landing.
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
- A host that matches nothing is refused. No default handler and no default tenant answers it.
- The domain appears in no code, text or test. A check fails on a literal domain.

## Non goals

- A signup flow. The app has no self registration, so the page never promises one.
- A price, a price table or a checkout.
- Terms of use for the app. The page carries none until Eventory sells something.
- Sending the launch notice or product news. This concept covers collecting and confirming.
- A newsletter tool, HTML mail, mail tracking or a cookie banner.
- A wildcard or subdomain scheme for tenants. A shop host is an exact entry.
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
- Inputs: `APEX_HOST`, `APP_HOST` and a table of shop hosts. `APP_HOST` defaults to `app.` plus
  `APEX_HOST`.
- Apex and app host are configuration. Shop hosts are data, so a tenant domain needs no release.
- Table `tenant_hosts` holds a unique `host` and a `tenant_id`. It is read through a repository.
- The function is pure over those inputs: `Resolve(host)` returns a kind and, for a shop, a tenant.
- Kinds: `marketing`, `app`, `shop` with a tenant, and `none`.
- The host is normalised first: lower case, no port, no trailing dot. An empty host is `none`.
- Matching is exact. No suffix match, no wildcard, no `www` handling in code.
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
| a registered shop host | `shop` with its tenant |
| a second registered shop host | `shop` with its own tenant |
| an unregistered host | `none` |
| apex with a port, upper case or trailing dot | `marketing` |
| a subdomain of the apex that is not `app` | `none` |
| a shop host equal to the apex or the app host | refused on write |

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
- Wildcard tenant subdomains: needs wildcard DNS and certificates, and the first tenant has none.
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
- 2026-12-03: the app host redirects `/imprint`, `/impressum`, `/privacy`, `/datenschutz`,
  `/terms` and `/agb` with a 3xx.
- 2026-12-03: every page, the application included, carries a footer with the legal links.
- 2026-12-03: light and dark mode. Nothing govue provides is built in the site.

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
- Terms: the owner rule lists `/terms` and `/agb`, but the page does not sell anything yet.
  Owner: owner.
  Recommendation: serve no terms page and no redirect until Eventory sells. Add both with the
  first price.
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
  Recommendation: redirect to the apex in ingress and DNS, never in the resolver.
- The govue issues for `optin` and the waitlist form exist for the solobill site. Owner:
  maintainer. Next: link them and check the prerender covers a multi route site.
