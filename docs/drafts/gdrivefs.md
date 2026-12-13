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

Scheme `gdrive:`, following the `gs:` pattern. The first path element is a
Drive item ID, because Drive paths are not addressable — only IDs are.

| URI                            | Root                                                       |
| ------------------------------ | ---------------------------------------------------------- |
| `gdrive://` or `gdrive://root` | the account's My Drive root                                |
| `gdrive://<folderId>`          | a folder in My Drive or a shared drive                     |
| `gdrive://<sharedDriveId>`     | a shared drive root (its ID doubles as the root folder ID) |

Driver settings use the `ufs.` query-parameter prefix, the same convention as
gcsfs's `ufs.subscription`:

| Parameter            | Purpose                                                                |
| -------------------- | ---------------------------------------------------------------------- |
| `ufs.credentialFile` | path to a service-account JSON or authorized-user (refresh-token) JSON |
| `ufs.apiKey`         | API key, for public / anyone-with-link content, read-only              |
| `ufs.readOnly`       | force read-only even when the credential allows writes                 |

## Authentication

Individual and business users reach Drive with different credential types, so
the driver resolves a client from a chain, first match wins:

1. `NewWithClient(ctx, svc *drive.Service, name)` — exported, mirrors
   `gcsfs.NewWithClient`; callers supply their own `*drive.Service`.
2. `ufs.credentialFile` / `ufs.apiKey` query parameters.
3. `UFS_GDRIVE_ACCESS_TOKEN` environment variable — a raw OAuth access
   token, for callers that already ran the OAuth flow.
4. Application Default Credentials (same chain as gcsfs:
   `GOOGLE_APPLICATION_CREDENTIALS` file, `gcloud auth application-default
   login` user credentials, GCE/GKE metadata).

`google.golang.org/api` is already a direct dependency (gcsfs), so
`google.golang.org/api/drive/v3` adds no new module; `golang.org/x/oauth2`
comes along as one.

Scopes requested when the driver obtains credentials itself:
`https://www.googleapis.com/auth/drive.readonly` now,
`https://www.googleapis.com/auth/drive` in the write phase.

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
| `ErrRootNotFound`       | 404 on the folder-ID probe                                           | "folder %q does not exist or is not visible to these credentials"                                                  |
| retryable               | 429/5xx, `userRateLimitExceeded`                                     | surfaced as-is; the client already backoffs                                                                        |

Two probes, kept cheap:

1. For raw access tokens, introspection at
   `https://oauth2.googleapis.com/tokeninfo?access_token=...` distinguishes
   malformed/expired/revoked from wrong-scope without a Drive round trip,
   and reports the granted scopes.
2. `about.get` with `fields=user,storageQuota` proves the Drive API is
   reachable, enabled and in scope, and returns the signed-in identity to
   echo in `String()`. A 404 `files.get` probe of the root ID proves the
   mount point exists.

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
  represent. Both stay reachable under disambiguated names: the first entry
  keeps its name, each later collision gets a suffix before the extension,
  `report.pdf`, `report (2).pdf`, `report (3).pdf` — the same convention
  Drive's own upload UI uses. Listing order is pinned with `orderBy: "id"`
  so the renaming is deterministic; `fs.Stat`/`Open` of a disambiguated
  name resolves through the parent's listing (cached) applying the same
  rule. Disambiguated names are stable only while Drive's ID order is;
  the caveat is documented.
- Drive's folder graph is a DAG (multi-parent, shortcuts). The driver
  presents it as a tree by the parent link used to reach it; document the
  caveat.
- Shortcuts (`application/vnd.google-apps.shortcut`) resolve to their
  target on `Open`/`Stat`; `ReadLinkFS` reports the target.
- Google-native files (Docs/Sheets/Slides) list like files, but they have
  no bytes. Phase 1 default: `Open`/`ReadFile` returns a helpful
  "Google-native file, not directly readable" error; an export mapping
  (`files.export`: Docs→txt, Sheets→csv, Slides→pdf) is a follow-up.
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

`types.DeviceInfoGetFS` maps `about.storageQuota`; `String()` returns
`gdrive://<rootId>`; `GetURI` round-trips.

## Testing

- Unit tests: URI parsing/matching, credential-chain selection, error table.
- No maintained fake exists for the Drive API (unlike fake-gcs-server for
  GCS), so the driver grows a minimal one: an `httptest.Server` implementing
  the four endpoints used — `about.get`, `files.get` (metadata and
  `alt=media`), `files.list` (parent query, pagination) — backed by a fixed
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
   `Stringer`, `URI`, `DeviceInfo`, `Comparable` + fake Drive server +
   registration + conformance suite + `drivers/all` + README.
3. **Credential-derived read-only**: capability detection wired into write
   refusal + `ufs.readOnly` + tests.
4. *(later)* **Write phase**: `CreateFile`, `MkdirAll`, `Remove`,
   `RemoveAll`, `Rename`, `readWrite: true`, native-format export.

## Decisions

1. Scheme: `gdrive://`.
2. Credentials: file paths (`ufs.credentialFile`) and `ufs.apiKey` may
   appear in the URI; raw access tokens are env-only
   (`UFS_GDRIVE_ACCESS_TOKEN`), since URIs end up in logs and mount
   tables.
3. Google-native files: phase 1 returns a clear "not directly readable"
   error from `Open`/`ReadFile`; the export mapping is a follow-up.
4. Duplicate names in a folder: disambiguate with Drive's own `(N)`
   convention so both entries stay reachable (see Path model).
