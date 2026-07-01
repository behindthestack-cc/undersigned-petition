# Handoff 5 — Stop the store schema leaking through the seam into web (Strong)

**Introduce service-owned view types so persistence structs stop reaching templates and web interfaces.**

## Problem (leaky seam)

The service layer re-exports `store.*` types instead of translating them, so the SQLite schema is coupled to HTTP
and `html/template`. Every one of `internal/web/{signatures,moderation,handler,updates}.go` does
`import "petition/internal/store"`.

- **Web builds a SQL-WHERE input from query params:** `store.SignatureFilter{Status, VerificationMethod, Search,
  PublishQueue}` is constructed directly in the handler (`internal/web/signatures.go:60-66`); the struct feeds
  `store.buildSignatureWhere`. Add a column → query-param parsing in `web` changes.
- **Templates render raw store row structs:** `publicPageData.Names []store.PublishedName`
  (`internal/web/handler.go:215`); `signaturesPageData.Stats store.SignatureStats` / `.Rows []…store.SignatureRow` /
  `.Filter store.SignatureFilter` (`internal/web/signatures.go:26-39`); `signatureDetailData.Detail
  *store.FullSignatureDetail` (`signatures.go:45`). `FullSignatureDetail.AuditHistory []AuditEntry` flows straight
  to a template.
- **The web interfaces are typed in store types:** `web.reviewService` / `web.moderationService`
  (`signatures.go:12-17`, `moderation.go:32-42`) name `store.SignatureFilter`, `SignatureRow`, `PublishedName`,
  `SignatureStats`, `FullSignatureDetail`. The seam names the concrete types it should hide — so it isn't a seam.

Also note the `(nil, nil)` "not found" convention (`FindSignatureByEmail` `store/signature.go:377`,
`GetSignatureDetail`, `LookupConfirmationToken`) leaks `sql.ErrNoRows` handling out as a caller obligation, and
`store.ErrNoConsent`/`ErrSigNotFound` are re-inspected via `errors.Is` in the **web** handler
(`web/moderation.go:196-201`).

Deletion test: there's no module to delete — the friction is the **absence** of one.

## Solution direction

A service-owned view type per view (signatures list row, signature detail, public name) and a filter parsed once in
`service`, not `web`. The store's shape stays behind the seam; web depends on view types. Decide how store sentinel
errors map to outcomes at the service boundary rather than in HTTP handlers.

Grilling questions:
- One view type per page, or a shared DTO? Where does the schema→view mapping live?
- Does the assembler from Handoff 2 consume these view types?
- Two adapters worth the seam? (prod SQLite store vs in-memory test store — the seam becomes real once web no
  longer names `store.*`.)

## Wins

Schema stops leaking across the seam · locality: schema→view mapping in one place · seam names view types, not store
rows · store & web become independently substitutable.
