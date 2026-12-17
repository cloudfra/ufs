# UFS URI-Parameter Registrar — Design Spec

Status: design only, no implementation. Written against `main` at `bc2740c`
("polyfills: answer an absolute host path for a root opened relatively (#835)"),
and answers [issue #694](https://github.com/cloudfra/ufs/issues/694).

## Goal

A driver says which `ufs.`-prefixed URI query parameters are its own, and
construction takes every registered parameter out of the name before a driver
sees it, so that a driver is never handed a parameter it cannot interpret and a
parameter nobody owns is refused where it is written rather than at the last
layer.

## The gap on main

A query parameter addressed to ufs or to one of its drivers carries the `ufs.`
prefix (`construct.go:42-47`); one written without it names a file system
mounted inside the base at a path equal to that parameter's name
(`construct.go:227-234`). So the prefix is the whole difference between a
setting and a mount point, and every layer that reads a name has to know which
prefixed names exist.

Nothing on main knows that set. `newDecoratedFS` (`construct.go:562-592`) takes
out the two parameters the base package happens to own — `ufs.options` through
`splitURIOptions` (`construct.go:568`, `uri.go:33-43`) and `ufs.ro` through
`uri.RemoveParameter` (`construct.go:579`, `drivers/uri/uri.go:51-70`) — and
hands the name straight to the driver (`construct.go:583`). Every other prefixed
pair travels all the way to the driver, which deals with it as best it can. The
three names ufs owns today are declared in three packages: `uri.OptionsParam`
(`drivers/uri/uri.go:167-173`), `roQueryParam` (`construct.go:49-54`,
unexported), and `ufs.URLQueryParamChecksum` (`const.go:20-27`, from
`internal/httputil/httputil.go:40-44`).

Each layer re-implements the claim, three different ways:

- localFS keeps its names in `localFSParams`
  (`drivers/core/localfs_options.go:78-85`), claims them with
  `uri.RemoveParameter` (`:97-101`) and rejects any query left over
  (`:120-122`).
- boltFS claims with `httputil.ParseURI` (`drivers/boltfs/boltfs.go:129-145`,
  `internal/httputil/httputil.go:409-416`), which takes out *every* prefixed
  pair, and then rejects each pair it has not heard of (`:155-156`).
- The download helper calls that same `ParseURI`
  (`internal/httputil/httputil.go:220`) and ignores every prefixed pair it has
  no use for, so a checksum written under a name one character off travels to
  name resolution unread and the download goes unverified.

The names themselves follow two conventions in one namespace: localFS owns
`ufs.localfs.trash` and `ufs.localfs.trashUnavailable`
(`drivers/core/localfs_options.go:32,37`), boltFS owns the owner-less
`ufs.nosync`, `ufs.nofreelistsync`, `ufs.nostatistics`, `ufs.readonly` and
`ufs.timeout` (`drivers/boltfs/constants.go:28-42`), and gcsFS owns the
owner-less `ufs.subscription` (`drivers/gcsfs/gcsfs.go:60`), so two of these
names read as siblings of the `ufs.ro` the base package owns. The set therefore
cannot grow in one place, and a name addressed to one file system is answered by
another as its own parse error. Run against `bc2740c`:

```text
bolt://db.bolt?ufs.checksum=sha256-0000
  now   unknown parameter "ufs.checksum", invalid argument
file:///srv?ufs.nosync=true
  now   unknown parameters "ufs.nosync=true", only ufs. parameters are accepted
memory:?ufs.foo=1
  now   no error
```

The first two names are sold — `ufs.checksum` to the download path
(`const.go:20-27`), `ufs.nosync` to boltFS (`drivers/boltfs/constants.go:28`) —
and each reaches a driver that has never heard of it, because `newDecoratedFS`
knows only `ufs.ro` and `ufs.options`. The third is a name no one owns, so no
one rejects it either.

## What main already provides

This design uses these as they stand and does not redesign them.

- `uri.Params` is the decoded parameter map, a `map[string]string` keyed by the
  full name, where a pair written without a value carries `"true"`
  (`drivers/uri/uri.go:44-49`). The extraction that fills it takes a repeated
  pair by its first value and keeps the order and escaping of the rest
  (`internal/httputil/httputil.go:409-416`).
- `uri.RemoveParameter` and `uri.AddParameter` take one pair out of a name and
  put one back without sorting or re-encoding the rest, which is what a URI
  signed over its exact query string needs (`drivers/uri/uri.go:51-70,107-128`).
- `uri.OptionsParam` carries a file system's decorator list, written and read by
  `uri.AppendOption` and `uri.RemoveOptions`
  (`drivers/uri/uri.go:167-173,224-237,274`), applied by `ufs.RegisterDecorator`
  and `DecodeOptions` (`register.go:40-52,98-136`). A decorator configures
  itself through that list, not through a parameter.
- `httputil.ParseURI` already walks a query pair by pair and separates the
  prefixed names from the rest (`internal/httputil/httputil.go:409-416`); its
  two callers today are boltFS (`drivers/boltfs/boltfs.go:139`) and the download
  helper (`internal/httputil/httputil.go:220`).
- `FuzzParameterRoundTrip` and `FuzzOptionsRoundTrip`
  (`drivers/uri/uri_fuzz_test.go:27,63`) already check that adding a parameter
  and taking it back leaves a name byte for byte as it was.

## The registrar

The file-system surface does not move. `CreateFunc` keeps the type it has on
main (`register.go:60`, returning `types.WriteFS`), callers keep writing
`ufs.FS` (`ufs.go:58`, which embeds `drivers/types/fs.go:22`), and no step here
touches either. Only the parameter argument changes.

One table, in the root package beside the driver map that fills it
(`register.go:178-197`): parameter name to owner, unexported. The one addition
to the API is the field a driver sets where it declares everything else:

```go
// Params are the URI query parameters this driver owns, each spelled with the
// "ufs." prefix and an owner segment inside it, such as "ufs.localfs.trash".
// A parameter no URI can set is not listed here.
Params []string
```

`NewDriver` (`register.go:83-92`) takes the names as trailing variadic
arguments, so the fourteen registrations that own no parameter
(`drivers/core/memfs.go:55` and its siblings) are unchanged, and the five that
do pass them out of the nineteen `ufs.Register` calls in the tree
(`drivers/core/localfs.go:47`, `drivers/core/archivefs.go:50`,
`drivers/boltfs/boltfs.go:187`, `drivers/boltfs/boltfs_wasm.go:37`,
`drivers/gcsfs/gcsfs.go:69`). `registerDriver` (`register.go:178-197`, which
already rejects an empty name and a duplicate driver) validates each name as it
registers it:

- a name carries the `ufs.` prefix, so it cannot be mistaken for a mount point;
- a name has an owner segment after the prefix — `ufs.localfs.trash`, not
  `ufs.nosync` — and all of one driver's parameters share it, which is what ends
  the naming split at the next rename;
- that segment is not another driver's scheme name and not a segment another
  driver has claimed, and a name claimed twice is an error naming both owners,
  the way a duplicate driver name is (`register.go:193`).

Two names predate the table because the base reads them itself: `ufs.options`
and `ufs.ro`, which the base declares and which are the only names excused from
the owner-segment rule, being the names the prefix was written for. The third
pre-existing name, `ufs.checksum` (`const.go:20-27`), the base never reads: its
value is used by the download helper, which only the `http-archive` driver
reaches (`drivers/core/archivefs.go:143`), so that registration declares it and
its value arrives in that driver's map like any other driver's parameter.

Registration runs from the driver package's `init()`, so the table is complete
before the first `New` call, exactly as the driver map is.

The table holds names and owners, not values and not types. What a value means
stays with the owner — localFS reads its choice parameter as a name out of a map
(`drivers/core/localfs_options.go:111-118`), boltFS its timeout as a duration
(`drivers/boltfs/boltfs.go:158-162`) — because a table of value types would be a
second schema to keep in step with the option types that already decide those
shapes.

## Consuming every parameter

The taking is already written. `httputil.ParseURI`, in the list above, returns
the values of every `ufs.` pair keyed by full name, a repeated pair taken by its
first value, with the name reduced and the rest of the query untouched
(`internal/httputil/httputil.go:416-452`). The two helpers on main disagree
about a pair written without a value: `httputil.ParseURI` hands back an empty
one (`internal/httputil/uriparams.go:95-98`), while `uri.RemoveParameter` turns
it into `"true"` (`drivers/uri/uri.go:89-91`). The claim follows the second, so
`?ufs.localfs.trash` means the same as `?ufs.localfs.trash=true`.

One unexported function in the root package does the same and adds what is
missing:

```go
// claimParams returns name without every query pair whose parameter the table
// registers, with the values of the pairs registered to owner. A pair the base
// owns is taken whatever the matched driver is, since the base reads it itself.
// A pair another driver owns, or that no one owns, is an error naming the
// parameter and its owner: a parameter addressed to one file system says nothing
// to the file system being opened. Pairs written without the prefix, which name
// mount points, are left alone.
func claimParams(name, owner string) (reduced string, params uri.Params, err error)
```

It walks the query once with `httputil.SplitQueryParts` and writes the reduced
name back with `httputil.JoinQuery`, the two helpers `uri.RemoveParameter` is
built from (`drivers/uri/uri.go:70-105`), so the byte-for-byte rule that the
`ufs.ro` removal already honors (`construct.go:579`) is not a new promise.

The call goes in `newBaseFS` (`construct.go:415-421`), where the matched driver
and its owner name are already in hand, and it replaces the hardcoded `ufs.ro`
removal of `newDecoratedFS` (`construct.go:579`). That single call is the whole
guarantee, and these are the three assertions its tests hold:

1. a name handed to `CreateFunc` holds no `ufs.`-prefixed pair;
2. `params` holds an entry for every name the matched driver declared and no
   entry for any other name;
3. a prefixed pair that belongs to another driver or to no one fails
   construction with an error naming its owner, before any file system is
   opened, while a pair the base owns is taken without a word.

`ufs.options` is still read where it is read today (`construct.go:568`), because
its value is the decorator list the base applies itself (`construct.go:587`) and
no driver has a use for it. The name that reaches `CreateFromFileFunc`
(`construct.go:431-439`) is built inside `nestFS` and carries no query
(`nestfs.go:486`), so it needs no claim. What a driver declared reaches it
through the constructor:

```go
// CreateFunc is invoked when creating an instance of the file system driver.
// params holds the driver's own URI query parameters, keyed by their full name,
// as taken out of name: CreateFunc never sees a ufs. parameter and never has to
// reject one.
CreateFunc func(context.Context, string, uri.Params) (types.WriteFS, error)
```

That is the one breaking signature in this design: the type at `register.go:60`,
the fourteen registrations in the tree (twelve built by `NewDriver`, one of them
built at `drivers/core/archivefs.go:45` and registered at `:49`, and two written
as a struct literal at `drivers/boltfs/boltfs.go:187` and
`drivers/boltfs/boltfs_wasm.go:37`), and each driver's `New`. It is mechanical:
a driver that owns no parameter ignores the argument.

localFS and boltFS get smaller. localFS drops `localFSParams`, the
`uri.RemoveParameter` call and the "only ufs. parameters are accepted" check
(`drivers/core/localfs_options.go:83-85,97-101,120-122`) and keeps the decoding
loop (`:102-119`), reading `params` instead of `claimed`. boltFS drops
`httputil.ParseURI` and its two rejections
(`drivers/boltfs/boltfs.go:139-145,155-156`) and keeps its decoding loop
(`:146-163`). gcsFS drops the `u.Query().Get` that reads its one name
(`drivers/gcsfs/gcsfs.go:430`). The "parameter is not a bool" and "is not one of
these choices" errors, which only the owner can write, keep their wording.
http-archive does not shrink: it takes the checksum out of `params` and puts the
pair back with `uri.AddParameter` before handing the name to
`httputil.DownloadFile` (`drivers/core/archivefs.go:143`), so the download
helper is untouched.

What is left in the name after the claim is a query the driver still explains
for itself: an un-prefixed pair that `New` did not turn into a mount point
travels on in the name it retries (`construct.go:252-273,277`), so localFS's and
boltFS's leftover checks stay.

The error for a parameter nobody owns moves from the driver's parse wrapper
(`drivers/boltfs/boltfs.go:605`, `drivers/core/localfs.go:93`) into the
construction wrapper that already sits there (`construct.go:421-423`), and says
who owns it:

```text
bolt://db.bolt?ufs.localfs.trash=true
  now   unknown parameter "ufs.localfs.trash", invalid argument
  then  parameter "ufs.localfs.trash" belongs to the local file system
```

The way back out does not change: a driver reports its options by writing the
parameters that differ from its defaults, as `localFSOptions.query` already does
for `localFS.URI` (`drivers/core/localfs_options.go:126-136`,
`drivers/core/localfs_urigetfs.go:28`), and the read-only decorator already
tacks `ufs.ro` back onto the name it reports
(`drivers/decorators/readonlyfs/readonlyfs_urigetfs.go:36`). The table holds no
defaults, so the round trip of step 5 is what keeps the two directions meeting.

## URL parameter order

The claim is a removal and nothing else, so it cannot reorder a query: every
pair it does not take keeps its position and its escaping byte for byte, the way
`uri.RemoveParameter` already keeps a query a URI may be signed over
(`drivers/uri/uri.go:61-64`), and pairs are taken left to right, the first value
of a repeated pair winning (`internal/httputil/httputil.go:412-413`). Nothing in
this design writes a parameter that was not already in the name, except a driver
reporting its own options and the checksum re-tack above; a re-tack takes the
place of the pair it replaces rather than moving to the end
(`drivers/uri/uri.go:123-125`). No step sorts a query or re-encodes one, and no
step changes which parameters a decorator writes into `ufs.options`. The one
re-encode on main stays where it is: the base's first attempt to open a name
with mounts rebuilds the base query through `url.Values`
(`construct.go:252-259`), and that path is untouched here.

## Breaking changes

Breaking changes are allowed for this work, so no step keeps a compatibility
window: no alias, no old spelling readable for one release. What breaks:

- `CreateFunc` gains the `uri.Params` argument, so every driver, including one
  registered outside this repository, changes with it.
- A prefixed pair the matched driver does not own becomes a construction error.
  localFS and boltFS refuse such a pair today, so only their wording changes
  there; `memory:?ufs.foo=1` and `null://x?ufs.foo=1` open today and stop
  opening, which is the point, and the download path's unread pairs
  (`internal/httputil/httputil.go:220`) stop being silent.
- A boltFS parameter written without a value, `bolt://db.bolt?ufs.nosync`, is
  refused today and reads as switched on after step 4, the way localFS already
  reads one.
- Step 6 renames the six driver names that break the owner-segment rule, the
  five of boltFS into `ufs.boltfs.*` and gcsFS's `ufs.subscription` into
  `ufs.gcs.subscription`, so a URI that opens today stops opening. The
  `readOnly` decorator is the other candidate rename and is left alone: it is
  configured inside `ufs.options`, not through a parameter
  (`drivers/uri/uri.go:167-173`), so it is not in the namespace this table
  governs, and renaming it would break every name written as
  `?ufs.options=[{readOnly: true}]` for nothing gained here.

## Steps

Each step is one pull request. Steps 1 to 3 merge against `main` with no
consumer affected and no behavior change; step 4 is the one that changes
behavior.

1. **The table.** Files: `register.go`, `register_test.go`. The map from
   parameter name to owner and its lookup, both unexported; nothing calls them
   yet. Contract: none. URL parameters: none. Tests: a name registers once, a
   name claimed twice errors naming both owners, a name without the prefix is
   refused, a name without an owner segment is refused for a driver and allowed
   for the base's two names.
2. **Drivers declare their names.** Files: `register.go`,
   `drivers/core/localfs_options.go`, `drivers/core/archivefs.go`,
   `drivers/boltfs/constants.go`, `drivers/boltfs/boltfs.go`,
   `drivers/boltfs/boltfs_wasm.go` and `drivers/gcsfs/gcsfs.go`.
   `Driver.Params`, the variadic `NewDriver` argument, and the three checks in
   `registerDriver`. Contract: one new field, no signature change. URL
   parameters: unchanged, since each driver still claims its own. Tests: the
   checks fire on a bad `Params`, and every existing driver test passes
   untouched.
3. **The claim.** Files: a new root `params.go`, `params_test.go`.
   `claimParams`, walking with `httputil.SplitQueryParts` and rebuilding with
   `httputil.JoinQuery`. Contract: one unexported function. URL parameters:
   none, nothing calls it yet. Tests: the reduced name is the input minus the
   claimed pair byte for byte, the property `FuzzParameterRoundTrip` holds
   (`drivers/uri/uri_fuzz_test.go:27-32`); a value-less pair reads as `"true"`;
   a repeated pair is taken by its first value; both error shapes name the
   owner.
4. **The call and the new argument.** Files: `construct.go`, `register.go`,
   every driver. `newBaseFS` calls `claimParams` (`construct.go:415-421`) and
   `newDecoratedFS` stops removing `ufs.ro` by hand (`construct.go:579`);
   `CreateFunc` (`register.go:60`), `NewDriver`'s function type
   (`register.go:83`) and every driver's `New` take the map; localFS, boltFS and
   http-archive change as described above. Contract: the breaking signature. URL
   parameters: construction now takes every prefixed pair, and `ufs.ro` keeps
   its meaning. Behavior: the three assertions of "Consuming every parameter".
   Tests: a table over `bolt://`, `file://`, `https://` and `memory://` names
   covering a parameter of the right owner, one of another owner, one of nobody,
   and one that opens today and must be refused; `TestNewKeepsUFSParameters`
   (`construct_test.go:146`), which pins copy-not-consume, rewritten to assert
   the reduced name the driver is asked to open.
5. **The round trip.** Files: a new root `params_fuzz_test.go`. The property
   `FuzzParameterRoundTrip` already models
   (`drivers/uri/uri_fuzz_test.go:27-32`), one layer up: add a registered
   parameter to a name, claim it, and check that the map holds the value that
   was written and that the reduced name is the input minus that pair, byte for
   byte. Contract: none. Behavior: none.
6. **The renames.** Files: `drivers/boltfs/constants.go`, that package's comment
   (`drivers/boltfs/boltfs.go:34-49`) and tests, `drivers/gcsfs/gcsfs.go` and
   its tests, and the driver table in `CLAUDE.md:72`. URL parameters: boltFS's
   five names move to `ufs.boltfs.*` and gcsFS's to `ufs.gcs.subscription`.
   Behavior: URIs written with the old names stop opening. This step is
   separable, and dropping it leaves a weaker naming rule and the `ufs.readonly`
   neighbor of `ufs.ro`.

## Out of scope

- A decorator owning a URI parameter. Construction reads the name before any
  decorator is applied (`construct.go:583-587`), so a decorator's parameter
  could not be read; decorator configuration travels in `ufs.options`, and no
  decorator on main owns a parameter.
- Parameters of `host` mount URIs, and any change to the rule that an
  un-prefixed parameter names a nested mount.
- A suite case in `drivers/testing`. Parameters belong to construction, not to a
  file operation, so a driver's conformance test cannot see them; steps 4 and 5
  cover them at the URI layer.
- Decoding values into option structs, and giving a mount spec's `Options`
  sections the same unknown-name rule as a URI.
