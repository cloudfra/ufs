# Google Drive driver (gdrivefs) design

Status: draft. Adds `drivers/gdrivefs`, a ufs driver for Google Drive.
Phase 1 is read-only: directory listing, stat and file reads. Writes are a
later phase, but the interface layout leaves room for them.

## Goals

- Read-only access to Google Drive through `ufs.New` with a `gdrive://` URI.
- Work for both individual accounts (Gmail) and business accounts
  (Google Workspace: shared drives, service accounts, domain-wide delegation).
- Fail at mount time, not at first read, when the credentials are unusable,
  with error messages that name the actual problem: a malformed or expired
  token, an account without Drive, scopes that do not cover Drive, a folder
  that does not exist.
- Enforce read-only two ways: the existing `readOnly` decorator, and the
  capabilities of the credential itself.
- Cover Drive's core model (folders, files, shortcuts, shared drives). No
  advanced features (revisions, comments, permissions, search syntax).

## Non-goals for phase 1

- Writes (`Create`, `MkdirAll`, `Remove`, `Rename`): the interfaces are
  `types.CreateFileFS`, `types.MkdirAllFS`, `types.RemoveFS`,
  `types.RemoveAllFS`, `types.RenameFS`; implemented in a write phase.
- `types.Watcher` (Drive's `changes.list` polling): later.
- Revisions, permissions, labels, full Drive search-query passthrough.

## URI

Scheme `gdrive:`, following the `gs:` pattern. Paths are built from folder
names, because that is what a caller has; the driver resolves them by
walking from the root, the same resolution `Stat` already does.

| URI                        | Root                                               |
| -------------------------- | -------------------------------------------------- |
| `gdrive://`                | the account's My Drive root                        |
| `gdrive://Reports/2026`    | a folder by name, in My Drive or in a shared drive |
| `gdrive://SharedDrive/...` | shared drives matched through `drives.list`        |

The first element matches a top-level My Drive folder first; a shared
drive name counts only when no folder matches, and two shared drives
sharing a name demand the `.<id>` form below.

`net/url` puts the element after `gdrive://` into `Host`, and host
semantics do not fit Drive names: hosts are case-insensitive and reject
URI-hostile characters, Drive names are neither. The parser therefore
treats host and path alike, as path, and preserves case. A name takes
percent-encoded form in the URI — `gdrive://My%20Reports` for a folder
named `My Reports` — and `GetURI` round-trips the identical encoding,
which the tests assert.

A name that collides with a sibling is addressed the way the listing
renders it (see Path model): each colliding `Reports` folder carries its
own ID, `gdrive://Reports.1AbCdEfGh...`. Any element may carry that
`.<fileId>` suffix: when the last dot-separated segment is a full Drive
ID — 28 to 33 characters of `[A-Za-z0-9_-]` — the element resolves to
that file directly, one `files.get`, skipping the name walk. Durable
mounts (fstab) should use the pinned form — a bare name follows
renames — and since that is exactly what the listing prints for a
collision, copying a name out of `ls` is already durable.

Driver settings use the `ufs.` query-parameter prefix, the same convention as
gcsfs's `ufs.subscription`:

| Parameter                | Purpose                                                                |
| ------------------------ | ---------------------------------------------------------------------- |
| `ufs.credential`         | path to a service-account JSON or authorized-user (refresh-token) JSON |
| `ufs.apiKey`             | API key, for public / anyone-with-link content, read-only              |
| `ufs.readOnly`           | force read-only even when the credential allows writes                 |
| `ufs.gdrive.expandTypes` | give Google-native files one virtual file per export format            |

## Authentication

Individual and business users reach Drive with different credential types, so
the driver resolves a client from a chain, first match wins:

1. `NewWithClient(ctx, svc *drive.Service, name)` — exported, mirrors
   `gcsfs.NewWithClient`; callers supply their own `*drive.Service`.
2. `ufs.credential` / `ufs.apiKey` query parameters.
3. `UFS_GDRIVE_ACCESS_TOKEN` environment variable — a raw OAuth access
   token, for callers that already ran the OAuth flow.
4. Application Default Credentials (same chain as gcsfs:
   `GOOGLE_APPLICATION_CREDENTIALS` file, `gcloud auth application-default
   login` user credentials, GCE/GKE metadata).

`google.golang.org/api` is already a direct dependency (gcsfs), so
`google.golang.org/api/drive/v3` adds no new module; `golang.org/x/oauth2`
comes along as one.

Scopes requested when the driver obtains credentials itself follow the
mount mode: a read-only mount (the phase 1 default, and any mount with
`ufs.readOnly=true`) asks only for
`https://www.googleapis.com/auth/drive.readonly`, so the token it mints
cannot write even if the driver later grows write methods. Only a
writable mount in the write phase requests
`https://www.googleapis.com/auth/drive`. This is a promise the
credential types can keep to different degrees: a service account picks
its scopes at token mint and can request only the narrow one, while an
authorized-user refresh token carries the scopes granted at consent and
refresh cannot narrow them — only re-authorization can. Where the
granted scopes are already broader than the mount needs, the driver
detects that and applies the credential-derived read-only handling
described under Read-only enforcement.

A service account has no Drive storage of its own; it sees shared drives it
is a member of, or impersonates a Workspace user with domain-wide delegation
(`ufs.subject` parameter, later). This is documented in the package comment
rather than papered over.

## Credential validation and error taxonomy

Validation runs at `New`, so a bad mount fails immediately with a usable
message. All errors are `*fs.PathError` via `ufserrors.NewPathError` with
`OpInit`, and wrap a sentinel so callers can branch with `errors.Is`:

| Sentinel                | Detected by                                                          | Typical message                                                                                                    |
| ----------------------- | -------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| `ErrCredentialInvalid`  | 401 `authError`/`invalid_grant`; token introspection `invalid_token` | "the access token is malformed, expired or revoked; obtain a new one"                                              |
| `ErrCredentialScope`    | token introspection `scope` list; 403 `insufficientPermissions`      | "the token was granted %s, which does not include Drive access; authorize with ...drive.readonly"                  |
| `ErrDriveAPINotEnabled` | 403 `accessNotConfigured`                                            | "the Google Drive API is not enabled for this project; enable it at %s" (includes the console link Google returns) |
| `ErrAccountNoDrive`     | 403 with the Workspace "user is not permitted" reason                | "Google Drive is disabled for this account"                                                                        |
| `ErrRootNotFound`       | 404 or empty listing while walking the mount path segments           | "folder %q does not exist or is not visible to these credentials"                                                  |
| retryable               | 429/5xx, `userRateLimitExceeded`                                     | surfaced as-is; the client already backoffs                                                                        |

Two probes, kept cheap:

1. For raw access tokens, introspection at
   `https://oauth2.googleapis.com/tokeninfo?access_token=...` distinguishes
   malformed/expired/revoked from wrong-scope without a Drive round trip,
   and reports the granted scopes. That endpoint is documented for ID
   tokens, so access-token introspection there is not a stable API: only
   an explicit `invalid_token` or scope answer counts as evidence, and a
   transport error or unexpected reply is inconclusive, leaving the
   decision to the Drive probes below.
2. `about.get` with `fields=user,storageQuota` proves the Drive API is
   reachable, enabled and in scope, and returns the signed-in identity to
   echo in `String()`. A `files.get`/`files.list` probe of the root — by
   ID for a `.id`-pinned mount, by name walk otherwise — proves the mount
   point exists.

The mapping from `googleapi.Error` (code + `Details.Errors[].Reason`) to
sentinel + message lives in `gdrivefs_errors.go` as a table, unit-tested
from canned error JSON. Reason strings must be confirmed against live
responses during implementation.

## Read-only enforcement

1. Explicit: the existing `readOnly` decorator (`drivers/decorators/
   readonlyfs`), mount option or fstab `ro`. Works with zero new code.
2. Credential-derived: after validation, the driver knows the granted
   scopes. If the credential cannot write (`drive.readonly`, an API key),
   the file system is marked read-only and write methods return
   `fs.ErrPermission` naming the credential, with no network round trip.
3. `ufs.readOnly=true` forces mode 1 behavior on a writable credential.

Registered with `readWrite: false` in phase 1; flipped when writes land. The
conformance suite runs with `Args{ReadOnly: true}`, which asserts the
read-only errors instead of exercising writes.

## Path model

- `files.list` with `q: '<id>' in parents and trashed=false`,
  `supportsAllDrives=true`, `includeItemsFromAllDrives=true`,
  `pageSize=1000`, following `nextPageToken`.
- `application/vnd.google-apps.folder` is a directory; everything else is a
  file. Names sort per directory, matching gcsfs.
- ID↔name resolution walks from the root per path segment, like gcsfs's
  virtual-directory listing; a small in-memory cache (name→ID per parent,
  populated by `ReadDir`) keeps repeated stats cheap. Cache lives as long as
  the file system.
- Drive permits duplicate names in one folder, which `fs.FS` cannot
  represent. Every member of a colliding set is listed with its own ID
  embedded in the name: `.<fileId>` goes before the extension —
  `report.1AbCdEfGh....pdf` and `report.2BcDeFgI....pdf` — and an
  extensionless name takes the suffix at the end. No member keeps the
  bare name, so each entry's name is a pure function of its file's own
  ID — Drive's only stable identity — and sibling renames, deletions
  and future uploads never renumber or rename anyone. `fs.Stat`/`Open`
  resolve against the parent's listing (cached) by rendering each
  entry's name forms and comparing, never by lexically guessing which
  part of a name is an ID. If one entry's rendered name collides with
  another entry's literal name — the pathological case of a real name
  ending in a segment that looks exactly like a sibling's ID — the
  same rule applies: the whole set lists suffixed. The corner is
  documented, not engineered around. (Prior art: rclone hides one
  duplicate and tells users to `rclone dedupe`; google-drive-ocamlfuse
  and Drive's own upload UI renumber with `(N)`, which sibling renames
  reshuffle.)
- Drive's folder graph is a DAG (multi-parent, shortcuts). The driver
  presents it as a tree by the parent link used to reach it; document the
  caveat.
- Shortcuts (`application/vnd.google-apps.shortcut`) resolve to their
  target on `Open`/`Stat`. `fs.ReadLinkFS` returns the target as a path
  when it resolves under the mount root; a target that is not reachable
  from the root, a Doc in another shared drive, reports an error
  wrapping `fs.ErrNotExist` rather than a path lookup cannot follow.
- Google-native files (Docs/Sheets/Slides) list like files, but they have
  no stored bytes: each becomes a virtual file whose name carries the
  export format's extension. A Doc `Notes` lists as `Notes.docx`, a
  Sheet `Budget` as `Budget.xlsx`; when a folder holds a real
  `Budget.xlsx` as well, the real file keeps the plain name and the
  virtual export takes the ID-suffix form,
  `Budget.1AbCdEfGh....xlsx`. `Open`/`ReadFile` fetches the
  bytes through `files.export` (Docs→docx, Sheets→xlsx, Slides→pptx).
  Export has no ranged fetch — no `MediaDownloader`, no `Range` — so
  `Seek`/`ReadAt` read against the whole export buffered in memory, and
  `Stat` reports size 0 until an export has run. `files.export` stops at
  10MB of output: larger files fail with a named error instead of a
  truncated read. `ufs.gdrive.expandTypes` lists every format the file
  exports to, so `Budget` appears as `Budget.xlsx`, `Budget.xls` and
  `Budget.csv`; the real Drive item is hidden and only its virtual
  exports show.
- Reads use `files.get?alt=media`; a `MediaDownloader` gives ranged reads
  so `Seek`/`ReadAt` work without refetching whole files.

## Package layout

Mirror gcsfs: one file per implemented interface.

| File                                                                                                                                                   | Contents                                                                                                              |
| ------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------- |
| `gdrivefs.go`                                                                                                                                          | package doc, `gdriveFS`/`gdriveFile` types, `Open`, `Close`, `New`, `NewWithClient`, registration, URI matcher/parser |
| `gdrivefs_credentials.go`                                                                                                                              | credential chain, scope/capability detection                                                                          |
| `gdrivefs_errors.go`                                                                                                                                   | googleapi.Error → sentinel/message table                                                                              |
| `gdrivefs_readdirfs.go`, `_readfilefs.go`, `_statfs.go`, `_readlinkfs.go`, `_stringerfs.go`, `_urigetfs.go`, `_deviceinfogetfs.go`, `_comparablefs.go` | one interface per file                                                                                                |
| `gdrivefs_driver_test.go`                                                                                                                              | `drivers/testing.FS(t, Args{ReadOnly: true}, ...)` against the fake                                                   |
| `gdrivefs_fakeserver_test.go`                                                                                                                          | in-process fake (below)                                                                                               |

`types.DeviceInfoGetFS` maps `about.storageQuota`; `String()` returns the
mount URI (`gdrive://Reports/2026`); `GetURI` round-trips.

## Testing

- Unit tests: URI parsing/matching, credential-chain selection, error table.
- No maintained fake exists for the Drive API (unlike fake-gcs-server for
  GCS), so the driver grows a minimal one: an `httptest.Server` implementing
  the endpoints used — `about.get`, `files.get` (metadata and
  `alt=media`), `files.list` (parent query, pagination), `files.export`,
  `drives.list` — backed by a fixed
  in-memory tree mirroring the gcsfs fake (`a`, `b`, `dir/c`, `dir/sub/e`,
  ...). Tests construct the client with `option.WithEndpoint(server.URL)`
  plus a static token source.
- Conformance: `ufsdriversTesting.FS(t, Args{ReadOnly: true}, ...)` in
  `gdrivefs_driver_test.go`.
- Optional live tests against a real Drive folder, gated on an env var
  (`UFS_GDRIVE_TEST_URI`) and skipped in CI.
- Gates: `make presubmit`.

## Repository touch points

- `drivers/gdrivefs/` (new package).
- `drivers/all/all.go`: blank import + package-comment bullet.
- `README.md`: backend table row (`gdrive://` | read-only | `drivers/gdrivefs`)
  and the example import list.
- `go.mod`: `google.golang.org/api/drive/v3` rides the existing module;
  expected new direct requires: none or `golang.org/x/oauth2`.

## Pull-request stack

Per AGENTS.md, stacked in reviewable pieces:

1. **Driver skeleton**: package, URI matcher/parser, credential chain,
   client construction, validation + error taxonomy, unit tests. Driver not
   yet registered, so no behavior change outside the new package.
2. **Read path**: `Open`, `ReadDir`, `ReadFile`, `Stat`, `ReadLink`,
   `Stringer`, `URI`, `DeviceInfo`, `Comparable`, Google-native virtual
   exports (`ufs.gdrive.expandTypes`) + fake Drive server +
   registration + conformance suite + `drivers/all` + README.
3. **Credential-derived read-only**: capability detection wired into write
   refusal + `ufs.readOnly` + tests.
4. *(later)* **Write phase**: `CreateFile`, `MkdirAll`, `Remove`,
   `RemoveAll`, `Rename`, `readWrite: true`.

## Decisions

1. Scheme: `gdrive://`.
2. Credentials: file paths (`ufs.credential`) and `ufs.apiKey` may
   appear in the URI; raw access tokens are env-only
   (`UFS_GDRIVE_ACCESS_TOKEN`), since URIs end up in logs and mount
   tables.
3. Google-native files: exposed as virtual files with the export
   extension (`Budget.xlsx` for a Sheet); `ufs.gdrive.expandTypes`
   expands them to one virtual file per supported export format.
4. Duplicate names in a folder: every member of the colliding set lists
   with its own ID embedded before the extension
   (`report.1AbCdEfGh....pdf`), so both entries stay reachable and each
   name is a function of its file's stable ID alone — never of
   sibling ordering, timing or renames (see Path model).
5. Durable mounts: fstab-style URIs pin the root with the `.<id>`
   suffix; that is also how collisions list, so names copied from a
   listing are already durable and `GetURI` round-trips them.
