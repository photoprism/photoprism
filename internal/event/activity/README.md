## PhotoPrism — Activity Records

**Last Updated:** January 2, 2027

### Overview

`internal/event/activity` reports who did what: uploads, downloads, changes, deletions, sign-ins, and account changes. Handlers and commands report each action once with `Record`, which passes it on to the function set with `SetRecorder`. So far, this is `internal/auth/audit`, which stores the actions in Pro and the Portal. Without it, `Record` does nothing.

- The package does not use the message hub of `internal/event`, which drops messages if a subscriber is slow and does not wait for subscribers when a command ends. The free-text security log (`event.Audit*`) is separate as well.
- It does not depend on `internal/entity`. What has to be read from the database is in the package `track`.

### Usage

A handler builds one `Entry` per action and calls `Record` after the change was made and outside of any transaction:

```go
activity.Record(activity.Entry{
    Actor:   actor,
    Channel: activity.ChannelDelete,
    Action:  activity.ActionArchive,
    Outcome: status.Succeeded,
    Data:    map[string]any{"count": len(uids)},
    Targets: targets,
})
```

- `Record` never returns an error, and recovers from a panic. In a server, it does not wait for the database. `NewEvent` converts all values before `Record` returns, so the caller may change them afterwards.
- `Enabled` reports whether actions are received. Check it before reading anything that is only needed for an entry. Whether they are stored is told by `audit.Enabled`, e.g. for the metrics.
- `Endpoint` is the method and route pattern, never the request URL. An entry must not contain passwords, tokens, session IDs, or service URLs. Mark a changed secret with `changes.Change{Secret: true}`, which stores only that it was changed.
- **Sign-ins and sign-outs** are recorded from their `event.SessionEvent`, once `SetRecorder` was called. Its `Record` field names the existing account or client; without it, the event is only logged. The reason of a refusal is recorded only if it is a known text (`sessionReasons`), since an error can name another account or a host. The end of a session by someone else (`api.SessionEnded`) and the sign-in of a connected app are recorded directly.
- **Accounts** are compared before and after an action by the package `track`, which reads the database. Call `track.Account` before the first change and defer `Record`, so that what was saved is recorded even if the action returns an error. If something slow follows the save, also call `Record` right after it: each call records only what has changed since the last one. If the account cannot be read, one entry with the outcome `failed` tells that the changes are unknown. It writes one entry for each of `restore`, `delete`, `role`, `rename` or `update`, `password`, and `passcode`. `track.RecordNewAccount` records a new account. The compared fields are in `form.UserFields`, and a field that is missing there fails a test.
- **App passwords, connected apps, and clients** share the action `account`/`client`, with the operation as `op` in `Data`. `track.Client` and `track.Node` compare clients and cluster nodes like accounts, but record only the names of changed fields, except for the groups that have access to an instance. `track.NewAppPasswordEntry`, `track.NewSessionEndedEntry`, and `NewClientEntry` return the other entries.
- **Downloads** are recorded by `api.RecordDownload`, and archives by `api.recordArchiveDownload` and `api.recordAlbumDownload`, once the response has been sent, since only its status and size tell whether the file was received. `api.exportSession` finds the account of a preview token for the entry.
- **Uploads and imports** are recorded by `Import.RunRecorded`, which runs an import and collects the files it has added, with their original names.
- **File names:** `photoprism.AddFileNames` adds the names of the files to an entry about pictures: the changed file, or else the file that stands for each picture (`query.PhotoFileNames`): the primary one or, if this is a preview in the sidecar folder, the original from which it was created, or else another original of the picture. A single one is the `Path`, unless the entry is about an album or link, and several are the list `files` in `Data`. `FileList` collects as many as fit in 3,000 bytes, and counts the others as `filesOmitted`. Use it for every new entry that has pictures as targets.
- **WebDAV requests** are recorded by the middleware `server.WebDAVActivity`, which is registered before the authentication, so that refused requests are recorded as well. `HandleWebDAV` looks up the affected files once all checks have passed. `api.RecordDownloadOnce` records the download of a file once per session within 24 hours, also if it is read in parts, with the size of the file. Successful requests that only concern files of macOS (`._*`, `.DS_Store`) or new empty files are not recorded (`leftOut`).
- **Changes to pictures** are recorded by `photoprism.RecordPhotoChanges`, except for merged pictures, with a list of the pictures that one action has changed. Call `photoprism.TrackPhotos` before the first change with the parts that the action can change, and defer `Record`, so that what was saved is recorded even if the action returns an error. If something slow follows the save, also call `Record` right after it. `PhotoTracker.Add` compares further pictures, e.g. the others with the same face, and `TrackFoundPhotos` those that a query finds, so that an error is not mistaken for no pictures. In the API, `recordPhotos` and `recordItems` add the status of the response. With `PhotoItems`, the albums, labels, and people that it creates, restores, or deletes are recorded as well.
- **Merged pictures** are recorded by the hook that `photoprism.RecordPhotoMerge` returns, which `Photo.Merge` and `reconcileInsta360Photos` call only if there is something to merge. It needs the actor and the start of the run (`IndexOptions.Started`, set by `NewIndexOptions`), so that pictures which the run itself has created are told apart from existing ones. One that was edited or optimized since, or that an entry already names, is recorded as well. The metadata worker has none, so it records every merge. Set `IndexOptions.Actor` for each new index run.
- **Names of items:** a change that refers to other items by ID can have their names in `changes.Change.Names`, so that it stays readable after they were renamed or deleted. `photoprism.AddItemNames` adds the current ones, and `PhotoTracker` reads them before and after the action, once per item, for the fields in `photoRefs`, which also sets the name under which a field is recorded, e.g. `Camera` for `CameraID`. A field without a table, such as the map cell, is only renamed. A name that cannot be read is missing, while the ID is still recorded.
- **Albums, labels, people, cameras, and lenses** are compared in the same way by `photoprism.TrackItems`, and `photoprism.RecordNewItem` records a new one. A face cluster is an item in the channel for people. The compared fields are in `form.PhotoFields`, `form.AlbumFields`, and so on, and a field that is missing there fails a test.
- **Changes to the configuration** are recorded by `recordConfig` in the API and `commands.RecordConfig`, with the names of the changed options, never the values. A command that does not open the index database otherwise calls `connectActivity` before it changes anything.
- **New routes and commands** must be classified in `routeActivity` or `commandActivity`, which tests in the packages `server` and `commands` compare with those that exist: either with the channels and actions they record, or with the reason why they record nothing. Editions have lists of their own, also for commands they replace. The tests do not see handlers behind `NoRoute`, hooks that an edition replaces, routes that depend on an option, and commands that an edition appends to a shared group, except for `cluster`.
- **Permanently deleted pictures** are recorded by `photoprism.DeletePhotoRecorded`, with the albums they were in unless they were archived before, and single files by `photoprism.RecordDeletedFiles`, since neither can be looked up afterwards.
- **Archived and restored pictures** are compared by `trackArchived` in the API. Use `trackArchiving` for an action that archives, which also records the albums that the pictures leave. Call them before the change, and defer `record`.
- In a handler, `api.ActivityActor` returns the actor of a request, and `api.NewActivity` an entry that also names the owner and the share links a visitor has used.
- `Data` is limited to 4,096 bytes. If it is longer, texts are shortened first, then the longest values are left out and counted as `omitted`, so record lists of items as targets.
- A changed value above 16 KB is cut in the middle and stored with its size and SHA-256 digest. The names of a changed field are limited to the same size in total; those that no longer fit are left out. If the entry uses more than 32 MB in total, only the names of the changed fields are stored, marked as `omitted`.

### Receiving Actions

The recorder gets an `Event`, which is the entry in a form that no longer refers to any value of the caller: texts are sanitized and limited in size, and `Data` and the changes are JSON.

- There is one recorder. It is called by the goroutine that reports the action, so it has to return quickly in a server. Before a command ends, it must be done with the action.
- `SetRecorder` also installs the recorder of session events, so sign-ins are received exactly once.
- `Time` has fractions of a second. `Targets` may be shared, so it must not be changed.
- The entries that the audit log writes about itself (`start`, `stop`, `gap`, `break`, `checkpoint`, `restore`, and `reset`) are built with `NewEvent`, but not reported.

### Testing

Tests of other packages call `activitytest.Start`, which stores the actions until the test ends and returns the entries written since. `activitytest.OpenDb` opens a database for a package that needs no fixtures. The tests of this package set a recorder and need no database.
