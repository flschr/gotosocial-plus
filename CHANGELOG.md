# GoToSocial Plus changelog

This changelog summarizes user-visible product features. Individual fixes,
visual refinements, and internal implementation changes remain available in
the Git history without becoming separate changelog entries.

## v0.22.6-plus.12 — 2026-12-20

GoToSocial Plus 12 updates the upstream baseline to GoToSocial 0.22.6 and
includes its security fix for federated status updates.

### Security and compatibility

- Updated the upstream baseline to GoToSocial 0.22.6. Incoming updates for an
  already-known remote status are now rejected unless the delivering account
  owns that status.
- Updated the OAuth library so `code_challenge_method` is validated only when
  a PKCE challenge is present. GoToSocial Plus continues to support S256 PKCE
  across sign-in and consent; clients without PKCE remain supported.
- Container builds install Yarn explicitly for compatibility with current Node
  images.

### Operations

- Release archives contain the canonical `web/assets` and `web/template`
  directories expected by the default configuration. Byte-identical top-level
  `assets` and `template` copies remain available for compatibility with older
  Plus deployment scripts.
- Public archives exclude the deployment-specific Social Stack monitor.
  Existing operators should maintain that check with their host configuration.
- The optional federation monitor can report locally by exit status and read
  a custom systemd unit. Healthchecks.io remains an opt-in reporting mode.

### Upgrade notes

- The GoToSocial 0.22.6 update has no new database migrations or configuration
  changes compared with the previous 0.22.x Plus release.
- Deploy the binary, web assets, and templates from the same release archive.

## v0.22.3-plus.11 — 2026-12-06

GoToSocial Plus 11 improves Web Push compatibility and makes federation
delivery failures easier to identify and recover from.

### Federation and operations

- Failed inbox deliveries no longer count as successful. Failed signed
  requests log the connection's IP family and the remote request ID when available.
- Administrators can resend a pending outbound quote request without restarting
  GoToSocial or recreating the post. Quotes still require remote authorization.
- An optional systemd monitor reports sustained federation failures to a
  separate Healthchecks.io check.

### Web Push

- New subscriptions accept Mastodon's legacy Web Push format by default and
  can explicitly request standardized encryption. Existing subscriptions retain
  their encryption format.
- The subscription API returns numeric IDs and accepts Mastodon-compatible
  form fields for favourite and pending-boost notifications.
- Replacing a subscription is atomic. A delayed response from a push endpoint
  cannot remove a newer subscription that replaced it.

### Upgrade notes

- The release remains based on GoToSocial 0.22.3. Back up your database before
  upgrading. An additive migration records the encryption format of existing
  Web Push subscriptions.
- Deploy the binary, web assets, and templates from the same release archive.

## v0.22.3-plus.10 — 2026-12-02

GoToSocial Plus 10 improves federation reliability, OAuth sign-in, and Bluesky crossposting. It also fixes missing Home timeline posts, public profile settings, and link preview retries.

### Security and privacy

- **OAuth sign-in** validates PKCE throughout authorization and allows authorization codes to be redeemed only once.
- **Bluesky crossposting** respects the visibility of non-public replies, including replies already queued for delivery.

### Federation and timelines

- **Home timeline** picks up new posts when the timeline cache held just one entry.
- **Incoming follows** handle repeated activities and their `Undo` consistently, including while a follow request is pending.
- **Inbox deliveries** receive HTTP `503` with `Retry-After` during an active federation handshake so sending servers can retry.
- **Remote key rotation** recovers after validating the new signing key for the same actor.
- **Reused remote handles** resolve to the new actor after WebFinger confirms the change. The previous actor retains its history and relationships.

### Crossposting, link previews, and profiles

- **Bluesky publishing-app filters** apply to replies and are checked again before queued replies are delivered.
- **Queued Bluesky deliveries** handle interrupted writes and superseded jobs more reliably.
- **Link previews** honor `Retry-After` for temporarily unavailable pages.
- **Public profiles** save the bio-first setting even when it is the only changed field.

### Operations

- The optional stack monitor can check GoToSocial readiness on a private listener, avoiding the public API rate limit. [#49](https://github.com/flschr/gotosocial-plus/pull/49)

### Upgrade notes

- This release is based on GoToSocial 0.22.3. Back up your database before upgrading. Migrations update Follow activity IDs, remote handles, queued Bluesky deliveries, and pending OAuth authorization codes.
- Sign-ins already in progress may need to be restarted. Existing access and refresh tokens are retained.
- Deploy the binary, web assets, and templates from the same release archive.

Thanks to @eugene-vereshchagin for the federation and timeline reports and contributions.

## v0.22.3-plus.9 — 2026-11-14

GoToSocial Plus 9 brings upstream security fixes, better remote profile browsing, broader search, and more control over Bluesky crossposting.

### What's new

- **Updated to GoToSocial 0.22.3**, including upstream security fixes.
- **More posts on remote profiles:** opening a remote profile from an authenticated client can now load older public posts, where the originating server permits access. Imports are bounded to 40 posts per refresh.
- **Search public posts already stored on your instance**, including posts from other accounts, through authenticated Mastodon-compatible clients.
- **Choose which applications crosspost to Bluesky.** Crosspost eligible public posts from all applications or restrict crossposting to selected publishers.
- **Improved profile layout:** the Follow button stays aligned correctly when no Bluesky follow link is shown.

### Fixes

- Avoid endless preview-image loading indicators in clients such as Ivory when a linked page has no image. Missing image and blurhash fields are now returned as null.
- Respect webpage character encodings in preview titles and descriptions, fixing broken umlauts and other non-ASCII characters.
- Thanks to Jürgen (@jyrgi66) for reporting and contributing both preview-card fixes (#30, #31).

### Upgrade notes

- This release includes additive database migrations for the Bluesky application filter.
- Application filtering is disabled by default, preserving existing crossposting behavior.
- Remote profile history depends on the originating server and may be incomplete. Existing history remains available when a remote server cannot be reached.
- Deploy the binary, web assets, and templates from the same release archive.

## v0.22.1-plus.8 — 2026-10-03

### RSS feed updates reliably after new posts

- Record the time of an account's latest post whenever a new post is stored,
  instead of only during the periodic statistics refresh. Accounts whose
  statistics were created before their first post previously kept an empty
  "last post" time, so the profile RSS feed stayed cached and stopped showing
  new posts until the statistics were regenerated
  ([upstream #4664](https://codeberg.org/superseriousbusiness/gotosocial/issues/4664)).

### Upgrade notes

- This release remains based on GoToSocial 0.22.1.
- No database migration. An already empty "last post" time is filled in by
  the next new post or the next statistics refresh.
- Deploy the binary, web assets, and templates from the same release archive.

## v0.22.1-plus.7 — 2026-09-08

### Durable Bluesky app-password connection

- Add a second Bluesky authentication option using a dedicated, revocable app
  password while retaining the existing OAuth flow.
- Store the app password and session tokens encrypted, never return them from
  the API, and remove them when the account is disconnected, forgotten, or
  deleted.
- Refresh normal sessions automatically and create a new session with the
  saved app password when both tokens have expired. A revoked app password is
  reported as an actionable connection error.
- Extend the sync health check and settings page to understand both
  authentication methods.
- Reorganize the Bluesky settings page into clear publishing, sync,
  app-password, and disconnect sections with responsive mobile controls.

### Upgrade notes

- This release remains based on GoToSocial 0.22.1.
- A database migration adds encrypted app-password credential storage and runs
  automatically on startup.
- Existing Bluesky OAuth connections continue to work. Users can switch to a
  dedicated app password from the Bluesky settings page.
- Keep the existing `bluesky-oauth-encryption-key` configured; it protects both
  OAuth credentials and saved app passwords.
- Create app passwords in Bluesky with direct-message access disabled. The main
  Bluesky account password is rejected and must not be entered.
- Deploy the binary, web assets, and templates from the same release archive.

## v0.22.1-plus.6 — 2026-08-29

### Bluesky sync monitoring

- Add an active health check for the Bluesky connection: expired or missing
  OAuth sessions, stuck outgoing deliveries, dead incoming or outgoing jobs,
  and a stalled interaction scheduler are all detected instead of only
  process-level liveness.
- Classify terminal OAuth refresh failures as authentication errors so the
  settings application correctly asks for reconnection instead of reporting a
  healthy, syncing connection.
- Alert through the existing Healthchecks.io integration with secret-free
  diagnostics that name the failing condition; the check reports healthy
  again once the condition clears.

### Quote federation fix

- Declare the FEP-044f, Fedibird, and Misskey quote terms in outgoing
  ActivityPub JSON-LD so Mastodon-compatible servers no longer merge
  `content` and `contentMap` into visible technical text on federated quote
  posts.
- Exclude quote posts from automatic Bluesky crossposting.
- Clean up stale Bluesky quote and boost delivery state left over before this
  fix.

### Quote posts in the web view

- Render an accepted, publicly visible quote inside the plain server-rendered
  web view (`/@user/statuses/:id`, profile pages) for anonymous, no-JS
  visitors, matching what Mastodon-compatible API clients already show
  through the `quote` API field.
- The quoted post appears with its own avatar, display name, content, media,
  and content warning, nested in a bordered card, at the same one-level depth
  limit as the API.
- No hint of a quote is shown to anonymous visitors for pending, rejected,
  revoked, deleted, or otherwise unauthorized quote states.

### Upgrade notes

- This release remains based on GoToSocial 0.22.1.
- A database migration adds tracking for a one-time Bluesky quote and boost
  delivery cleanup; it runs automatically on startup.
- No new configuration key is required.
- Deploy the binary, web assets, and templates from the same release archive.

## v0.22.1-plus.5 — 2026-07-30

### Native quote posts

- Create and display Mastodon-compatible native quotes, including the quoted
  status, quote state, quote count, and the accounts that quoted a status.
- Advertise quote support through the Mastodon API so compatible clients can
  offer their native quote composer.
- Recognize Mastodon quote fallbacks and preserve ordinary links and
  user-authored `RE:` paragraphs.

### Quote authorization and privacy

- Enforce FEP-044f quote interaction policies across local and federated
  quotes.
- Keep approval-required quotes pending until accepted, handle typed
  rejections, and retain durable authorization revocations.
- Prevent another account from quoting followers-only or direct posts,
  including when a malformed received policy claims broader permission.
- Preserve pending and authorization state across retries, cache eviction,
  and restarts.

### Quote controls and review

- Add **Quote** controls to the default interaction policies for public and
  unlisted posts.
- Include pending quotes in interaction requests with filtering, list
  summaries, and the complete quoting status in the review view.
- Keep `can_quote` optional on API input for compatibility with older clients
  while always returning the effective quote policy in API responses.

### Client compatibility

- Add the Mastodon-compatible grouped notifications endpoint at
  `/api/v2/notifications`.
- Expand Plus CI coverage for quote policy, interaction request, federation,
  retry, visibility, and revocation paths.

### Upgrade notes

- This release remains based on GoToSocial 0.22.1.
- A database migration adds native quote relationships and authorization
  metadata; it runs automatically on startup.
- No new configuration key is required.
- Existing quote-fallback display settings remain independent of quote
  permissions.
- Deploy the binary, web assets, and templates from the same release archive.

## v0.22.1-plus.4 — 2026-07-25

### Reliable Bluesky author avatars

- Keep locally cached avatars for private Bluesky interaction authors reachable
  during regular media cleanup.
- Detect and replace stale local avatar references during reconciliation.
- Preserve the native-looking Bluesky reply presentation introduced in Plus 3
  without leaving broken images after cleanup.

### Better Micro.blog reply threading

- Recover missing reply relationships for Micro.blog-hosted replies from the
  public `u-in-reply-to` microformat when ActivityPub omits `inReplyTo`.
- Reuse an existing local parent status immediately so Mastodon-compatible
  clients receive normal parent, account, and thread identifiers.
- Keep the compatibility fallback restricted to `micro.blog`; retrieval or
  parsing failures remain non-fatal.

### Clear development version labels

- Identify development builds as `plus.4-dev` so public version information
  continues to show the Plus release line they are testing.
- Extend the release build checks to cover the Bluesky, media-cleaner,
  database, and federation packages touched by these fixes.

### Upgrade notes

- This release remains based on GoToSocial 0.22.1.
- No database migration or new configuration is required.
- Deploy the binary, web assets, and templates from the same release archive.

## v0.22.1-plus.3 — 2026-07-24

### More complete remote conversations

- Refresh the available ActivityPub context when opening a thread so missing
  ancestors and remote replies are recovered more reliably.
- Preserve normal federation, visibility, and authorization rules while
  loading additional context.

### Native-looking Bluesky replies

- Present imported Bluesky replies with the author's display name, handle,
  locally cached avatar, and a compact Bluesky origin marker.
- Use private virtual API identities that are not federated, discoverable, or
  indexable.
- Remove the repeated author byline and large Bluesky preview card while
  retaining the normal **View reply on Bluesky** link.
- Refresh connected clients when an imported Bluesky author's handle, name, or
  avatar changes.

### Cleaner identity and link presentation

- Add an optional instance setting that removes Unicode and custom emojis from
  account display names returned through the Mastodon API.
- Keep handles, posts, bios, profile fields, emoji metadata, and stored or
  federated profile data unchanged.
- Preserve the system-owned Bluesky marker when display-name emojis are
  hidden.
- Suppress preview cards for profile links that exist only because of a
  structured mention, including affected micro.blog replies.

### Cleaner Mastodon quote posts

- Add an optional setting that removes Mastodon's redundant leading `RE:` link
  when it exactly matches the visible quote preview card.
- Preserve ordinary links, user-authored `RE:` text, unmatched targets, and
  quote fallbacks without a card.
- Persist the setting across restarts and expose it consistently through the
  settings application and instance API.

### Upgrade notes

- This release remains based on GoToSocial 0.22.1.
- Database migrations run automatically on startup.
- The new display-name and quote-fallback options default to disabled.
- Deploy the binary, web assets, and templates from the same release archive.
- No breaking configuration or federation changes are expected.

## v0.22.1-plus.2 — 2026-07-20

### GoToSocial 0.22.1 bugfixes

- Restore outgoing HTTP proxy configuration that was accidentally removed.
- Fix voting availability for expired remote polls and the closed-poll
  detection heuristic.
- Prevent old statuses from producing new-status notifications when they are
  added to timelines.
- Fix media cleanup for attachments detached from deleted local statuses.
- Improve undeliverable-instance handling for PostgreSQL installations.
- Hide the public directory link when the directory is disabled.
- Update bundled dependencies, including SQLite.

### Public profile follow actions

- Always open the remote-follow dialog from the Mastodon follow button so a
  previously saved server remains visible and can be changed.
- Keep Mastodon and Bluesky follow actions visually consistent on desktop and
  mobile.

## v0.22.0-plus.1 — 2026-07-19

### Native Bluesky integration

- Connect an existing Bluesky account per GoToSocial user.
- Crosspost eligible public posts with text, links, images, and alt text.
- Receive Bluesky replies and mentions in Mastodon-compatible clients and
  reply from those clients as the connected Bluesky account.
- Keep mapped Bluesky posts synchronized through their deletion lifecycle;
  edits are sent to Bluesky but may not appear in Bluesky clients.
- Optionally show a Bluesky follow action on the public profile.

### Improved public profiles and media

- Choose whether the profile bio or profile links appear first.
- Optionally load older posts automatically while preserving the normal
  **Show older** fallback link.
- Optionally send profile visitors back to their own Mastodon-compatible
  Fediverse server to confirm a follow.
- Present single images proportionally without forced cropping.
- Use sharper thumbnails for newly processed media by default.
- Open media in a centered, accessible lightbox with the image description
  directly below the image.
- Keep public follow actions clear and consistent across desktop and mobile.

### GoToSocial Plus settings center

- Collect Plus features in a dedicated settings section with separate pages
  for the feature overview, Bluesky, personal profile options, and
  administrator-only instance controls.
- Show the running Plus version and a concise catalog of included features.

### Reliable publishing

- Support Mastodon-compatible idempotency keys when creating posts so clients
  and publishers can safely retry without creating duplicate posts or
  crossposts.

### Compatibility, privacy, and feeds

- Improve split-domain handle display in Mastodon clients.
- Keep local administrator and moderator roles private on public profiles.
- Add Mastodon-compatible link previews and supported privacy-friendly video
  embeds.
- Restore reliable public RSS feeds.
- Optionally show the running Plus version and source on public profiles.

Detailed release artifacts and checksums remain available on the
[GitHub Releases page](https://github.com/flschr/gotosocial-plus/releases).
