# providers

Pure Go library (no DB, no Goravel) for app provisioning in Happy People: real HTTP adapters, a deterministic simulator, webhook verification, a registry and the joiner/mover/leaver planner. The integrations module owns persistence, encryption of secrets and job scheduling; this package only talks to vendors and plans actions.

```
Provider            interface: Test, Create/Update/Suspend/Activate/DeleteUser, AddToGroup, RemoveFromGroup, ListGroups
Result              {ExternalID, Status, ManualTask?}
Errors              ErrAuth ErrRateLimited(RetryAfter) ErrNotFound ErrConflict ErrTransient ErrUnsupported (+ ErrInvalid, ErrBlocked)
Registry            NewRegistry(Config).Get(name)
Plan(Event)         []Action  (pure; Execute(ctx, provider, action) runs one, turning gaps into manual tasks)
VerifySlack / VerifyGitHub / VerifyHMAC   webhook signature checks
```

Use `errors.Is(err, providers.ErrRateLimited)`, `providers.RetryAfter(err)`, `providers.IsRetryable(err)`. Error text is redacted (tokens, keys, JWTs); nothing in this package logs.

## Semantics

All mutations are idempotent: create twice returns `StatusExists` with the same `ExternalID`; add/remove group, suspend, activate and delete converge and treat "already done" and "already gone" as success. New accounts are created **suspended/inactive** where the vendor allows it; `ActivateUser` turns them on (the planner calls it on the start date). `UserSpec.ExternalID`, when known, skips lookups. `UserSpec.Items` are the access-pack entries for that provider (`Kind` is `group`, `license`, `role`, `team`, `channel`).

## Transport guarantees (every real adapter)

- https only, per-provider host allowlist (`*.suffix` supported), no userinfo in URLs.
- SSRF: the dialer resolves once, rejects loopback, private, link-local (169.254.169.254, fd00:ec2::254), CGNAT, multicast, reserved, IPv4-mapped/NAT64/6to4 forms, and numeric host spellings (decimal, octal, hex), then dials the vetted IP literal (no re-resolution, so DNS rebinding cannot swap the address). A `net.Dialer.Control` hook re-checks the connected peer.
- Redirects only to the same host over https (max 3). Ambient proxy env vars are ignored.
- Per-attempt timeout (15s), retries with full jitter on network errors, 5xx and short `Retry-After` 429s (3 retries), `Retry-After` longer than 5s is returned to the caller as `ErrRateLimited{RetryAfter}`, circuit breaker (5 consecutive failures, 30s cooldown, half-open probe), response bodies capped at 1 MiB, context cancellation honoured.
- `Options.BaseURL` overrides the API origin (self-managed GitLab). The host must be in the provider allowlist or in `Options.ExtraAllowedHosts`, which only the platform operator may set, never a tenant. Private IPs stay blocked either way.

## Providers, config and least privilege

Registry names, `Settings` (non-secret) and `Secrets` keys (store encrypted):

| name | Settings | Secrets | Required scopes / permissions |
|---|---|---|---|
| `google` | `admin_email`, `domain`, `org_unit_path` | `service_account_json` | Service account with domain-wide delegation granted only `admin.directory.user` and `admin.directory.group`; impersonate a dedicated admin whose role is limited to user and group management (no super admin). Directory API: users insert/patch/delete, groups.members insert/delete. |
| `slack` | `team_id`, `mode` (`scim` or `admin`) | `token` | User token for a dedicated admin with the `admin` scope (SCIM v1 needs Business+ or Grid); add `users:read.email` (email lookup) and `channels:manage`/`groups:write` only if channel access is used. Mode `admin` (Grid) uses `admin.users:write` (`admin.users.invite`, `admin.users.remove`). |
| `jira` | `org_id`, `directory_id` | `scim_token`, `admin_token` (optional) | SCIM token from the Atlassian Guard identity provider setup (directory scoped). Optional org API key limited to user management enables suspend-access, restore-access and delete via the admin API; without it, suspend maps to SCIM `active=false`. |
| `github` | `org` | `token` | Fine-grained PAT or GitHub App installation token on the single org: Organization permissions `Members: read and write` (invitations, memberships, teams). Nothing repo-level. Suspend removes org membership (GitHub has no suspend outside EMU); activate re-invites. Team ops and removal of active members need `UserSpec.Username`; otherwise `ErrUnsupported` (becomes a manual task). |
| `gitlab` | (BaseURL for self-managed) | `token` | Admin personal access token with `api` scope (user create/block/unblock/delete needs admin). Use a service account admin, rotate regularly. |
| `zoho` | `client_id`, `organization_id`, `data_center` (com, eu, in, com.au, jp, ca, sa) | `client_secret`, `refresh_token` | OAuth self-client scopes `ZohoBooks.settings.CREATE`, `ZohoBooks.settings.READ`, `ZohoBooks.settings.UPDATE`, `ZohoBooks.settings.DELETE` (users API). Zoho Books has roles, not groups: group operations return `ErrUnsupported`; pass the role as an `AccessItem{Kind:"role"}`. |
| `microsoft` | `tenant_id`, `client_id`, `usage_location` | `client_secret` | App registration (application permissions, admin consented): `User.ReadWrite.All`, `Group.ReadWrite.All` (or `GroupMember.ReadWrite.All` if you only manage membership), `Organization.Read.All` is not needed. License assignment needs `User.ReadWrite.All` and `LicenseAssignment.ReadWrite.All` where available. Licence `AccessItem.Ref` is the SKU GUID. |
| `notion`, `figma`, `zoom`, `aws_iam` | none | none | `ManualTaskProvider`: every mutation returns `StatusManual` with a `ManualTask` (title, instructions, email) for the integrations module to put on the manual-task queue. |

In dev and E2E the registry returns `SimulatedProvider` for every name unless `ProviderConfig.Live` is true and `Config.ForceSimulated` is false.

## Simulator

`NewSimulated(SimConfig{Provider: "slack", RateLimitEvery: 5, FlakyEvery: 7, AuthFail: false})`. Deterministic provider-shaped IDs (Google 21 digits, Slack `U...`, Atlassian 24-hex, GitHub/GitLab numeric, Zoho 19 digits, Microsoft GUID), in-memory users and memberships, `FailNext(n, err)`, `SetAuthFail`, `Users()`, `Calls()`.

## Planner

`Plan(Event{Kind, EmployeeID, User, Timezone (IANA), Date, OldPack, NewPack, Now, Caps})` returns ordered actions with UTC `RunAt`, a deterministic idempotency `Key`, `DependsOn`, and `Manual` when the provider lacks the capability.

| event | rule |
|---|---|
| joiner | create (suspended) and add pack items at 08:00 local, 3 days before start; activate at 08:00 local on the start date |
| mover | add new pack items (create and activate new apps) at 08:00 local on the effective date; remove old items 14 days later at 08:00 local; apps dropped from the pack are suspended at that time |
| leaver | suspend at 17:00 local on the last day; delete at 17:00 local 90 days later |

Times are wall-clock in the employee zone, so they follow DST. Actions that would fall before `Now` run at `Now`. Run `Execute` for each action when it is due; persist `Key` as the idempotency key.

## Webhooks

`VerifySlack(secret, ts, sig, body, now, tol)`, `VerifyGitHub(secret, header, body)`, `VerifyHMAC(secret, body, ts, sig, now, tol)` (signature is hex HMAC-SHA256 over `ts + "." + body`, accepts `sha256=`/`v1=` prefixes and several candidates for rotation). All comparisons are constant time; timestamps outside the tolerance (default 5 min) are rejected. Pass the raw request body.

## Adding a provider

1. Create `<name>.go` with a `Config` struct embedding `Options`, a `New<Name>(cfg)` constructor that calls `newClient("<name>", []string{"api.vendor.com"}, cfg.Options, secrets...)`, resolves the origin with `c.origin(default)`, and sets `c.auth` (or `c.useTokens` for OAuth refresh). Never build URLs from tenant input outside the allowlisted origin; escape path parts with `esc()`.
2. Implement the `Provider` interface using `c.call` / `c.callReq`; they handle retries, breaker, size limit and classify 4xx into the taxonomy. Map vendor-specific "already exists/does not exist" to idempotent success. Return `ErrUnsupported` for gaps.
3. Add it to `factories` in `registry.go` (or call `RegisterFactory` from another package), and to `DefaultCapabilities` in `planner.go`.
4. Add a fake vendor handler test (see `google_test.go`): lifecycle, idempotency, and entries in `harnesses()` in `testutil_test.go` so the contract matrix (401, 403, 404, 409, 429, 5xx retry, timeout, oversize, redirect, breaker, secret redaction) runs against it.
5. Document scopes in the table above.

## Testing

```
cd backend
go vet ./app/lib/providers/...
go test -race -cover ./app/lib/providers/...
go test -run '^$' -fuzz FuzzValidateURL -fuzztime=30s ./app/lib/providers/
```

Tests use TLS `httptest` servers; only an unexported test hook relaxes the private-IP filter so loopback servers can be reached. Hostname allowlist, https, redirect rules and everything else stay enforced.
