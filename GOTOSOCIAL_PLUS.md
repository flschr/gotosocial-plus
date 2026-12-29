# GoToSocial Plus feature guide

GoToSocial Plus is a focused compatibility layer maintained on top of
upstream [GoToSocial](https://codeberg.org/superseriousbusiness/gotosocial).
This guide describes behavior added by the fork. The
[official documentation](https://docs.gotosocial.org/) remains the source of
truth for general GoToSocial installation and operation.

## Settings

Plus features are collected in the **GoToSocial Plus** section of the settings
application. Bluesky settings belong to individual accounts; instance
features require an administrator.

These configuration keys can seed optional behavior when instance settings
are created:

- `accounts-use-account-domain-in-acct`
- `accounts-hide-local-roles`
- `accounts-hide-name-emojis`
- `statuses-preview-cards`
- `statuses-hide-quote-fallback`

After the Plus settings migration has run, values stored in
`instance_settings` are authoritative. Changes made in the settings
application take effect immediately and persist across restarts. Public-profile
controls are managed directly in the settings application.

## Native Bluesky integration

Each user can optionally connect an existing Bluesky account. GoToSocial Plus
can then publish eligible original public posts to Bluesky with text, links,
up to four images, and available alt text.

By default, automatic crossposting accepts eligible posts from all publishing
applications. Under **GoToSocial Plus → Bluesky**, users can instead enable
application filtering and select which publishers may crosspost. An enabled
filter with no selected applications prevents new automatic crossposts.
Changing the filter does not remove existing Bluesky posts or disable the
private reply channel. Existing mapped posts retain their normal edit and
delete lifecycle. The selection is checked again when queued posts are delivered.

Users can authenticate with OAuth or with a separate, revocable Bluesky app
password. App passwords are stored encrypted and let GoToSocial create a new
session automatically after the current access and refresh tokens expire.
The main Bluesky account password must never be entered.

Replies, mentions, boosts, polls, and non-public posts are not crossposted
automatically. Existing mapped posts keep their lifecycle when automatic
crossposting is later disabled. Deleting a mapped GoToSocial post also deletes
its Bluesky crosspost. Edits are sent to Bluesky, although Bluesky clients may
continue showing an earlier version.

Bluesky replies and mentions are imported into GoToSocial. They can be read
and answered from Mastodon-compatible clients while retaining the correct
Bluesky conversation context. Supported images, animated GIFs, and videos are
stored as local media attachments with available descriptions.

Imported replies use a private virtual API identity with:

- the Bluesky display name and handle;
- a locally cached avatar;
- a small Bluesky origin marker; and
- no large Bluesky link-preview card.

These identities are presentation objects for the owner of the private
interaction. They are not ActivityPub actors, are not federated, cannot be
discovered, and are marked as non-indexable.

The public GoToSocial profile can optionally show a separate Bluesky follow
action. Connection, automatic crossposting, and the public follow action are
managed under **GoToSocial Plus → Bluesky**.

## Complete remote conversations

When a user opens a status thread, GoToSocial Plus refreshes the available
ActivityPub conversation context. This can recover older ancestors and remote
replies that were not present in the local database when the original status
arrived.

Micro.blog-hosted replies may omit the ActivityPub `inReplyTo` property while
still publishing the parent relationship as `u-in-reply-to` on the public
status page. For status URLs on `micro.blog`, Plus uses that public
microformat as a compatibility fallback so available replies retain their
normal parent and thread relationship.

The refresh uses normal federation and visibility rules. It does not provide
access to private or otherwise unavailable posts, and a remote server can
still return an incomplete conversation.

## Remote profile history

Opening a remote profile in an authenticated Mastodon-compatible client (such
as Mona) attempts to import its latest public posts before returning the first
page. The ActivityPub outbox must be available; servers may restrict or omit
history, so a profile can still be incomplete.

Each refresh examines at most 40 entries across four outbox pages, with a
five-second deadline. Only public posts attributed to that profile are imported;
boosts, unlisted posts, follower-only posts and direct messages are excluded.
Normal API visibility and account filters still apply to the returned posts.
The import uses the instance identity rather than the viewing user's identity.

Successful refreshes are cached for ten minutes and failures for one minute in
a bounded 1,000-profile cache. Simultaneous views of the same profile share the
refresh, with at most four profiles refreshed concurrently. Existing history
remains available if a remote server fails. Pagination, pinned-only requests,
local profiles and unauthenticated requests do not initiate history imports.
No configuration change or database migration is required.

Remote profile refresh waiters honor their own request cancellation, including
while waiting for status storage locks. Existing canonical statuses discovered
through aliases are left unchanged; a concurrent Delete wins over older fetched
or pushed representations and cannot be undone by historical imports.

### Vendored concurrency compatibility

The local `go-mempool` patch uses an atomic pointer exchange for per-processor
pool slots. This makes buffer ownership handoff explicit for concurrent logging
and Go race-instrumented tests. Preserve this patch when refreshing vendor until
the dependency provides equivalent synchronization. No logging diagnostics need
to be disabled for the concurrent profile-refresh tests.

## Link preview cards

When enabled, GoToSocial Plus creates a Mastodon-compatible preview card for
the first ordinary HTTP(S) link in a non-sensitive post.

Preview handling:

- skips hashtags and structured mentions;
- also skips profile URLs that correspond to a status mention, even when the
  remote HTML omitted the usual `mention` class;
- uses GoToSocial's SSRF-protected outgoing HTTP client;
- limits a request to four seconds and HTML to 1 MiB;
- caches successful results for 24 hours and misses for one hour;
- warms previews for older and remote posts in the background; and
- uses validated YouTube metadata with a `youtube-nocookie.com` player.

Preview metadata respects the page's character encoding, including HTTP
headers, HTML declarations, and byte-order marks. Missing image and blurhash
values are exposed as `null` in the client API, avoiding empty-image loading
placeholders in clients such as Ivory.

Sensitive posts never trigger preview requests. External preview images are
referenced rather than copied into local storage, so the image host can still
observe a visitor requesting the image.

## Native quote posts

GoToSocial Plus implements Mastodon-compatible native quote posts across the
client API and ActivityPub federation. Compatible clients can create quotes,
render the quoted status and its state, show quote counts, and list accounts
that quoted a status.

Federated quotes use the FEP-044f interaction-policy handshake. Quotes that
require approval remain pending until the quoted-post author accepts them.
Rejections and later authorization revocations are retained and reflected in
the quote state. Quotes of followers-only or direct posts by another account
are rejected even if a received policy claims otherwise.

Administrators can resend one pending outbound quote request with
`POST /api/v1/admin/quote_requests/{id}/retry` and an `admin:write:instances`
token. Use the existing interaction request ID. A `202 Accepted` response
means GoToSocial queued the existing activity for delivery. The quote remains
pending until the remote authorization arrives. Repeated retries of the same
request within a minute return `409 Conflict`.

### Optional federation monitoring

On systems with systemd and Python 3.10 or later, the optional
`scripts/social-federation-health` helper reads the GoToSocial journal.
It reports sustained failures in signed requests by host and HTTP method,
omitting post URLs, signatures and keys from the summary. It defaults to
`gotosocial.service`; use `--unit` for another service or instance.

Run `scripts/social-federation-health --local` from any scheduler with
journal access. It prints a summary, exits with status 1 for sustained
failures or an evaluation error, and makes no network requests.
`--dry-run` prints the same assessment for manual inspection without
failing for incidents.

For optional Healthchecks.io reporting, install the script under
`/usr/local/sbin` and the example units under `/etc/systemd/system`.
Configure a separate Healthchecks.io check on a five-minute UTC schedule and
store its UUID ping URL in the root-only
`/etc/social-federation-monitoring.conf` (mode `0600`).
Use `--dry-run` to verify journal access before enabling the timer.
The GoToSocial service runs independently of this timer and provider.

Quote permissions for public and unlisted posts are controlled per account
under **User Settings → Posts → Default Interaction Policies → Quote**. The
pending interaction requests page can be filtered to include or exclude
quotes and shows the quoting status during review.

Mastodon adds a leading `RE:` link to native quotes as a compatibility
fallback. Plus recognizes structured and compatible fallback forms, exposes
the native quote when the target is available, and keeps ordinary links and
user-authored `RE:` text unchanged. The optional quote-fallback display
setting remains available for matching preview-card fallbacks.

The permission controls are standard interaction-policy settings rather than
a separate Plus configuration flag. The display-only
`statuses-hide-quote-fallback` option is independent of quote authorization.

An accepted, publicly visible quote is also rendered in the plain
server-rendered web view of a status (`/@user/statuses/:id`, profile pages),
not only through the Mastodon API. Anonymous, no-JS visitors see the same
quoted status, and no hint of a quote is shown for any state other than
accepted.

## Display-name emoji control

The optional display-name setting removes Unicode emoji sequences and known
custom-emoji shortcodes from account display names returned through the
Mastodon API.

It is a reversible presentation setting:

- account handles and usernames remain unchanged;
- posts, profile bios, profile fields, and ordinary text remain unchanged;
- stored and federated profile data remains unchanged; and
- custom-emoji metadata remains available for content outside the display
  name.

The system-owned Bluesky marker is preserved because it identifies the origin
of an imported reply rather than decorating a federated profile.

## Split-domain compatibility

GoToSocial supports serving its API from a host such as
`social.example.org` while publishing accounts as `@user@example.org`.
Administrators must still follow the official
[split-domain guide](https://docs.gotosocial.org/en/latest/advanced/host-account-domain/)
for WebFinger, redirects, and federation.

Some Mastodon clients reconstruct local handles from the API host. When the
Plus compatibility option is enabled, local account and mention `acct` values
include the configured account domain. ActivityPub actor IDs, WebFinger,
cryptographic keys, database identities, and federation data remain
unchanged.

This intentionally differs from the common Mastodon API convention that a
local `acct` contains only the username. It improves compatibility with
observed clients but cannot control every client's presentation.

## Local role privacy

When enabled, public and blocked-account API responses omit administrator and
moderator roles for local users. Authenticated users still receive their own
role and permission information where GoToSocial requires it. Moderation
powers and stored user data are unchanged.

## Public profiles and media

Instance and account settings provide:

- optional remote-follow actions for Mastodon-compatible visitors;
- configurable ordering of profile information;
- optional automatic loading of older posts with the normal **Show older**
  link retained as a fallback;
- optional Plus version and source information on profiles;
- proportional single-image presentation;
- sharper thumbnails for newly processed media; and
- a centered, accessible media viewer with image descriptions.

An existing explicit `media-thumb-max-pixels` value continues to take
precedence. Existing thumbnails are not regenerated automatically.

## Reliable publishing and feeds

GoToSocial Plus supports Mastodon-compatible idempotency keys for status
creation, allowing clients and publishers to retry without creating duplicate
posts or Bluesky crossposts.

It also includes a compatibility correction for public RSS feeds that could
remain empty despite containing public posts. This restores expected feed
behavior and is not an optional setting.

## Updating and building

Plus changes are maintained as focused commits on top of an unmodified
upstream release line. When updating upstream:

1. read the upstream release and migration notes;
2. create or update the unmodified upstream snapshot branch;
3. apply each still-required Plus change separately;
4. run backend, migration, and frontend tests;
5. build a complete release archive; and
6. back up the database, storage, configuration, binary, assets, and templates
   before deployment.

The frontend build must run `yarn ts-patch install` after installing packages
and before `yarn build`. Always deploy the binary, `web/assets`, and
`web/template` from the same archive.

## Local public post search

Authenticated text searches also search public posts already stored on the
instance, including posts from remote accounts that the searching user does not
follow. The author's `indexable` preference is deliberately not used to restrict
this local authenticated search. This is a local operator policy of this fork.

The existing search of the user's own posts and replies to them remains available,
including non-public posts that the requester is allowed to see. Other unrelated
unlisted, followers-only and direct posts are not added to the searchable set.
Account blocks and normal status visibility checks still apply to search results.
Boost wrappers remain excluded, and existing author filters and ID pagination
continue to apply.

This extends the existing database text matching, without a new search engine,
external index, background crawler or database migration. It does not provide a
global Fediverse search or anonymous search access, and it does not change what
other instances can index. Results depend on which posts are stored locally.

Search limits apply to visible results. Blocked, suspended, deleted and pending
candidates do not displace eligible matches; remaining visibility exclusions
are handled by fetching subsequent candidate batches within a five-second
search budget. Upward and downward pages retain descending result order.

## Upstream security baseline

The current GoToSocial Plus development line is based on upstream v0.22.6,
including the v0.22.2 two-factor authentication fix, stricter URI host
validation, and the ownership check for updates to known remote statuses. Build
with Go 1.26.10 or newer. The existing `plus/v0.22.1` branch remains the
integration branch; artifact versions use the actual `0.22.6` upstream baseline.
Updating from the previous v0.22.x Plus release requires no upstream schema
migration or configuration change.

Upstream v0.22.6 disables PKCE because its authorization handlers do not retain
the challenge across sign-in and consent. GoToSocial Plus already binds those
parameters to the complete authorization transaction, persists them with the
authorization code, and consumes each code once. It therefore keeps S256 PKCE
enabled while adopting upstream's compatibility fix for clients that do not send
a challenge.

## Optional local blog events

Set both `PUREBLOG_ACCOUNT_ID` (local account ID) and `PUREBLOG_EVENT_DIR`
(absolute, private directory writable by this service and its local consumer)
to enable status notifications. Leave the account unset to disable the hook.
Local creation, editing and deletion of that account's public statuses create
unique empty files named `<ULID>.<update|status.update|delete>.<digits>`.
A consumer should store notifications durably before unlinking, coalesce IDs
and check their public state with the API. No content or tokens are written.
File creation errors are logged and do not interrupt federation. After such an
error the consumer needs a manual reconciliation. This hook does not cover
moderator actions or database maintenance.

Under systemd the server also creates an empty registration file named
`.producer-<account ID>-<INVOCATION_ID>` for this start. It removes it on
graceful exit. Consumers verify the current invocation and disregard stale
markers from earlier processes. A failed registration is logged without
blocking GoToSocial startup.
