# firebase_hosting_edge

Firebase Hosting site as the API edge (CDN and TLS, no load balancer): rewrites to Cloud Run services and Cache-Control headers per path glob, both inputs. Route only public services; `admin-api` is never listed. The custom domain is optional (`null` runs on the provider domain); one per site, so an environment has three sites: `<domain>`, `api.<domain>`, `account.<domain>` (M2-16).

Limits that matter for `write-api` (M2-16): Hosting forwards only the `__session` cookie to Cloud Run; rewrites time out after 60 s; a response is cached only when its `Cache-Control` allows it (the `account.<domain>` site sets `private, no-store` on every path); Hosting gives no reader address a caller cannot forge, so per-reader limits stay out of M2.

Uses the `google-beta` provider. Inputs: see `variables.tf`. Outputs: `site_id`, `default_url`.
