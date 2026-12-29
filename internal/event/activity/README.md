## PhotoPrism — Activity Records

**Last Updated:** December 29, 2026

### Overview

`internal/event/activity` records who did what: uploads, downloads, changes, deletions, sign-ins, and account changes. Each action is one row in `audit_events`, with the affected items in `audit_events_targets`. The package does nothing until an edition calls `Configure`, so editions that do not record keep empty tables. The free-text security log (`event.Audit*`) is separate.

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

- `Record` never returns an error, never waits for the database in a server, and recovers from a panic. `NewEvent` converts all values before it returns, so the caller may change them afterwards.
- `Endpoint` is the method and route pattern, never the request URL. An entry must not contain passwords, tokens, session IDs, or service URLs. Mark a changed secret with `changes.Change{Secret: true}`, which stores only that it was changed.
- **Sign-ins and sign-outs** are recorded from their `event.SessionEvent`, once `Configure` has set the recorder. Its `Record` field names the existing account or client; without it, the event is only logged. The reason of a refusal is recorded only if it is a known text (`sessionReasons`), since an error can name another account or a host. The end of a session by someone else (`api.SessionEnded`) and the sign-in of a connected app are recorded directly.
- **Accounts** are compared before and after an action by the package `track`, which reads the database. Call `track.Account` before the first change and defer `Record`, so that what was saved is recorded even if the action returns an error. If something slow follows the save, also call `Record` right after it: each call records only what has changed since the last one. If the account cannot be read, one entry with the outcome `failed` tells that the changes are unknown. It writes one entry for each of `restore`, `delete`, `role`, `rename` or `update`, `password`, and `passcode`. `track.RecordNewAccount` records a new account. The compared fields are in `form.UserFields`, and a field that is missing there fails a test.
- **App passwords, connected apps, and clients** share the action `account`/`client`, with the operation as `op` in `Data`. `track.Client` and `track.Node` compare clients and cluster nodes like accounts, but record only the names of changed fields, except for the groups that have access to an instance. `track.NewAppPasswordEntry`, `track.NewSessionEndedEntry`, and `NewClientEntry` return the other entries.
- **Downloads** are recorded by `api.RecordDownload`, and archives by `api.recordArchiveDownload` and `api.recordAlbumDownload`, once the response has been sent, since only its status and size tell whether the file was received. `api.exportSession` finds the account of a preview token for the entry.
- **Uploads and imports** are recorded by `Import.RunRecorded`, which runs an import and collects the files it has added.
- **WebDAV requests** are recorded by the middleware `server.WebDAVActivity`, which is registered before the authentication, so that refused requests are recorded as well. `HandleWebDAV` looks up the affected files once all checks have passed. `api.RecordDownloadOnce` records downloads of clients that read files again and again.
- **Changes to pictures** are recorded by `photoprism.RecordPhotoChanges` only, with a list of the pictures that one action has changed. Call `photoprism.TrackPhotos` before the first change with the parts that the action can change, and defer `Record`, so that what was saved is recorded even if the action returns an error. If something slow follows the save, also call `Record` right after it. `PhotoTracker.Add` compares further pictures, e.g. the others with the same face, and `TrackFoundPhotos` those that a query finds, so that an error is not mistaken for no pictures. In the API, `recordPhotos` and `recordItems` add the status of the response. With `PhotoItems`, the albums, labels, and people that it creates, restores, or deletes are recorded as well.
- **Albums, labels, people, cameras, and lenses** are compared in the same way by `photoprism.TrackItems`, and `photoprism.RecordNewItem` records a new one. A face cluster is an item in the channel for people. The compared fields are in `form.PhotoFields`, `form.AlbumFields`, and so on, and a field that is missing there fails a test.
- **Changes to the configuration** are recorded by `recordConfig` in the API and `commands.RecordConfig`, with the names of the changed options, never the values. A command that does not open the index database otherwise calls `connectActivity` before it changes anything.
- **New routes and commands** must be classified in `routeActivity` or `commandActivity`, which tests in the packages `server` and `commands` compare with those that exist: either with the channels and actions they record, or with the reason why they record nothing. Editions have lists of their own, also for commands they replace. The tests do not see handlers behind `NoRoute`, hooks that an edition replaces, routes that depend on an option, and commands that an edition appends to a shared group, except for `cluster`.
- **Permanently deleted pictures** are recorded by `photoprism.DeletePhotoRecorded`, and single files by `photoprism.RecordDeletedFiles`, since their names cannot be looked up afterwards.
- In a handler, `api.ActivityActor` returns the actor of a request, and `api.NewActivity` an entry that also names the owner and the share links a visitor has used.
- `Data` is limited to 4,096 bytes. If it is longer, texts are shortened first, then the longest values are left out and counted as `omitted`, so record lists of items as targets.
- A changed value above 16 KB is cut in the middle and stored with its size and SHA-256 digest. If the entry uses more than 32 MB in total, only the names of the changed fields are stored, marked as `omitted`.

### Writing

`Start` starts the writer of a server. Without it, as in a command, `Record` writes the entry before it returns.

- **Queue:** up to 4,096 entries wait in memory. If they use more than 64 MB, the changed values of further large entries are left out, and above 256 MB, further entries of more than 64 KB are lost. The writer takes up to 100 of them per transaction and waits at most 250 ms for more.
- **Database unavailable:** after a lock, a lost connection, a full disk, or a similar error (`entity.IsUnavailableError`), the entries are kept and tried again with a delay of up to 10 seconds, without a limit on the number of attempts.
- **Entry refused:** the entries of the batch are written one by one. One that is refused is lost only if the database accepts a write without it.
- **Lost entries** are copied to the system log without changed values, counted in `Status.Failures`, and followed by a `gap` entry with their time span and number by action as soon as one can be written.
- **`Close`** writes what is queued and stops the writer. Entries that remain after the timeout, or are recorded later, are lost. They are saved in the head file, so that the next writer records the gap.

`CurrentStatus` reports whether the last write has worked. As there may be no entry for a long time, also because hardly any action succeeds without the database, `Probe` first writes nothing in a transaction if the last write was more than 10 seconds ago. The metrics call it, so the status is current when it is read, and an idle server that is not monitored does not wake up the database. This covers the connection, the head row, and the key, but not whether rows can be inserted, and it is skipped while entries are waiting. Recording fails with the first error, or if a write has not returned after 30 seconds, and recovers with the next successful write.

### Signed Chain

An edition provides a `Signer` with a secret key. Each entry stores an HMAC over its columns, its targets with their changes, and the hash of the entry before it (`canonicalBytes`), so that a changed, removed, added, or reordered entry is noticed.

- **Two heads:** the row in `audit_events_head` names the last entry and serializes writers. The signed file `audit.head` in the keys folder names it outside the database, and also holds lost entries (`Gaps`) and an announced restore or reset (`Marker`) that the next writer has to record.
- **A write** locks the key file with `flock`, then the head row, compares both heads with the last entry, and adds a `break`, `restore`, or `reset` entry first if they differ. After the commit, it replaces the head file. IDs continue above both heads, also after a reset, so none is used twice.
- **A process can end at any point.** An outdated head file is not a break as long as its entry exists, and the first one is written before the first commit. Gaps and markers have an ID, which the entry that records them names, so they are recorded once.
- **Lost connection during a commit:** the next write looks for the last entry of the attempt by ID and hash, whichever batch it writes, so nothing is stored twice.
- **Key:** only a server creates it, and only while nothing was signed. With a missing or another key, recording fails and entries wait, until the key is restored.
- **Head file:** only a missing or damaged file is a break. One that cannot be read for another reason is an error. If it cannot be written, recording is reported as failing, although the entries are stored, and the content is written later.
- **Queries** name the columns they read. Entries about the log itself count only if their signature is valid.

`Verify` checks all entries and changes nothing. Its result also has the number of unclean shutdowns, and that of the lost entries which the existing `gap` entries record, so both decrease with the retention. The command `audit verify` of Pro and the Portal prints it (`internal/commands/audit_verify.go`). An error means that they could not be checked. `Check` also records new breaks at once and updates the integrity status.

`Purge` is `Check` followed by the retention: it removes entries older than `Options.Retention` from the front, at most 7 days of them per call, and only if they still match the check. It first writes a `checkpoint` entry that names the last removed one, so the rest can still be checked, also after an interruption. An entry with a wrong time does not end the retention.

`Daily` is `Purge` unless entries were removed within the last 20 hours, for which the time of the last `checkpoint` entry counts. It can therefore run after each start as well, so that an instance that is never up at night also removes old entries, while a restart does not lift the limit. The job `audit` in `internal/workers` calls it at a random time between 1 and 5 o'clock, and again after an hour if it fails. If another check is running, it does nothing. If several servers share a database, each checks the entries, since each reports its own status, but only one selects those to remove: the `checkpoint` entry is not written if another one was added since the check. What an interrupted run has left behind is removed by whichever server finds it.

`RetentionPeriod` converts the number of days that an operator has configured: -1 keeps all entries, any other value below 1 results in the default of 183 days, and one above 36,500 in this maximum.

### Start, Stop, Restore & Reset

- **`Start`** is called by `photoprism start` once the database was migrated, in the process that keeps running. It opens or creates the key, records a `start` entry with the retention period, and runs `Daily` in the background. An error is reported by the status and does not stop the server. `Close` records a `stop` entry last, so a start that does not follow one marks an unclean shutdown. Commands record neither.
- **`Replace`** is called before the tables are replaced by a restore or removed by a reset. It adds a marker to the head file and holds the lock until it is told the outcome, so a server that is still running keeps its entries until then, and does not report breaks. The next writer records the range that is gone as `restore` or `reset` entry instead of a `break`. If nothing was replaced, the marker is removed. Breaks from before are recorded first. If the restore removes these entries as well, the system log still names them.
- **`commands.ResetActivity`** removes the events and other audit logs for `audit reset`, with `Replace` and `Flush` around it.
- **`Flush`** writes what the head file announces without waiting for another entry. The restore and reset commands call it at the end.
- **A reset without the key** removes the head file, so that the server starts with a new key and without an entry about the old one. The IDs start again at 1. A damaged key has to be removed first, and a server that is running has to be restarted. `entity.KeepTables` contains tables that a reset has to keep.
- **A backup without the tables** leaves them as they are on all databases, and one from another tool is a `break`.

### Limits

- If an entry is lost while another process holds the lock, e.g. because the database does not answer or during a restore, a command or a server that stops cannot save the gap. The entry is only in the system log then.
- A check that finds a new break confirms it by reading all entries again while it holds the lock. If this takes more than 10 seconds, writes of a server wait and are reported as failing, and commands lose their entries.
- If the lock is not free within 10 seconds, or the key cannot be read, a restore or reset is not announced, and the entries it removes are a break.
- A gap that was recorded by a commit whose connection was lost can be recorded a second time if other processes write before the next attempt.
- If the process ends between the commit and the update of a head file that was missing or damaged, that break is recorded twice.
- Errors of the database and a full queue share a rate limit, so only the first of them is logged above debug level within a minute.

### Testing

Tests of other packages call `activitytest.Start`, which switches recording on until the test ends and returns the entries written since. The remaining notes are about the tests of this package.

The tests need only the three tables, so `TestMain` creates these and no other fixtures. Replace `writeBatch` through `replaceWriteBatch` to simulate errors, or `transaction` for a lost connection. `startHelper` runs the test binary as a second process that writes entries. Like all database tests, they also run on MariaDB and PostgreSQL.
