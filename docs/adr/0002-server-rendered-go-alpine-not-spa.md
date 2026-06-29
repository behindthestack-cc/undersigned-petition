# Server-rendered Go + Alpine.js, not a SPA

The public petition page lives or dies by sharing and discovery, so it must return real HTML with correct title/meta/OpenGraph tags to crawlers and link-unfurlers that don't run JS — which a client-rendered SPA cannot do without SSR gymnastics. We render server-side with Go `html/template`, ship a single static binary, and use Alpine.js only for the sprinkle of client interactivity (sign-form UX, live counter, admin toggles).

## Considered Options

- **T3 / Next.js (rejected):** commonly deployed serverless, which is fundamentally incompatible with our SQLite-on-local-disk + Litestream + local image storage (those need one long-lived process with a persistent filesystem).
- **Vue/Nuxt SPA or SSR (rejected):** a pure Vue SPA breaks SEO/social previews; Nuxt SSR fixes that but adds a second runtime (Node alongside Go) and a second deploy unit, cutting against the single-VPS simplicity goal.

## Consequences

- One language, one binary, one process — clean fit with the SQLite + Litestream + single-VPS architecture (see ADR-0001).
- Serverless/edge features are off the table by design.
