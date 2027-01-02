## PhotoPrism — Audit Events

**Last Updated:** January 2, 2027

### Overview

`internal/auth/audit` stores the actions that [`internal/event/activity`](../../event/activity/README.md) reports. Each action is one row in `audit_events`, with the affected items in `audit_events_targets`. The package does nothing until an edition calls `Configure`, which registers it with `activity.SetRecorder`, so editions that do not record keep empty tables. `Enabled` reports whether actions are stored. With `Options.Disabled`, they are not, and `activity.Enabled` is false as well, but `Verify`, `CheckEntries`, `Replace`, and the retention still work for existing entries. `Configured` is true in both cases. There is only one recorder, so nothing else may call `activity.SetRecorder` while the package is configured.

The free-text security log, which `event.Audit*` writes, is separate. Pro and the Portal store it with packages that are named `audit` as well, so files that need both import this one as `baseaudit`.

### Writing

`Start` starts the writer of a server. Without it, as in a command, `activity.Record` returns once the entry was written.

- **Queue:** up to 4,096 entries wait in memory. If they use more than 64 MB, the changed values of further large entries are left out, and above 256 MB, further entries of more than 64 KB are lost. The writer takes up to 100 of them per transaction and waits at most 250 ms for more.
- **Database unavailable:** after a lock, a lost connection, a full disk, or a similar error (`entity.IsUnavailableError`), the entries are kept and tried again with a delay of up to 10 seconds, without a limit on the number of attempts.
- **Entry refused:** the entries of the batch are written one by one. One that is refused is lost only if the database accepts a write without it.
- **Lost entries** are copied to the system log without changed values, counted in `Status.Failures`, and followed by a `gap` entry with their time span and number by action as soon as one can be written.
- **`Close`** writes what is queued and stops the writer. Entries that remain after the timeout, or are recorded later, are lost. They are saved in the head file, so that the next writer records the gap.

`CurrentStatus` reports whether the last write has worked. As there may be no entry for a long time, also because hardly any action succeeds without the database, `Probe` first writes nothing in a transaction if the last write was more than 10 seconds ago. The metrics and the status API of Pro call it, and a WebSocket sign-in in the background, so the status is current when it is read. No timer calls it while recording works, so an idle server does not wake up the database. This covers the connection, the head row, and the key, but not whether rows can be inserted, and it is skipped while entries are waiting. Recording fails with the first error, or if a write has not returned after 30 seconds, and recovers with the next successful write.

A change of the status is published as `StatusEvent` (`recording.status`) with `recording` as its only value: when a write fails or does not return within 30 seconds, and when recording works again. As a slow subscriber can miss a message, a failure is repeated every 10 seconds, and its end once. While recording fails, the writer tries again at least every 10 seconds, also if no entry is waiting. An edition forwards the event to browsers by adding it to `api.WebsocketTopics` and granting the channel `acl.ChannelRecording` to the roles that may view audit events; a connection also receives the current status when it signs in.

A failure is noticed without an entry as well: when any statement of the server cannot reach the database, `entity.SetUnavailableHandler` lets the writer find out at once whether it still can. An idle server that sends no statement at all notices nothing, since there is no query that only serves this purpose.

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

`CheckEntries` compares only the entries it gets with their signatures, e.g. for a page of search results from `query.AuditEvents`, so it does not notice missing ones. Without a key, they are `unchecked`, and it does not create one.

`Purge` is `Check` followed by the retention: it removes entries older than `Options.Retention` from the front, at most 7 days of them per call, and only if they still match the check. It first writes a `checkpoint` entry that names the last removed one, so the rest can still be checked, also after an interruption. An entry with a wrong time does not end the retention.

`Daily` is `Purge` unless entries were removed within the last 20 hours, for which the time of the last `checkpoint` entry counts. It can therefore run after each start as well, so that an instance that is never up at night also removes old entries, while a restart does not lift the limit. The job `audit` in `internal/workers` calls it at a random time between 1 and 5 o'clock, and again after an hour if it fails. If another check is running, it does nothing. While recording is disabled, it checks and writes only if an entry about something other than the log itself has expired, and the job also runs it at the start of the server. If several servers share a database, each checks the entries, since each reports its own status, but only one selects those to remove: the `checkpoint` entry is not written if another one was added since the check. What an interrupted run has left behind is removed by whichever server finds it.

`RetentionPeriod` converts the number of days that an operator has configured: -1 keeps all entries, any other value below 1 results in the default of 183 days, and one above 36,500 in this maximum.

### Start, Stop, Restore & Reset

- **`Start`** is called by `photoprism start` once the database was migrated, in the process that keeps running. It opens or creates the key, records a `start` entry with the retention period, and runs `Daily` in the background. An error is reported by the status and does not stop the server. `Close` records a `stop` entry last, so a start that does not follow one marks an unclean shutdown. Commands record neither.
- **`Replace`** is called before the tables are replaced by a restore or removed by a reset. It adds a marker to the head file and holds the lock until it is told the outcome, so a server that is still running keeps its entries until then, and does not report breaks. The next writer records the range that is gone as `restore` or `reset` entry instead of a `break`. If nothing was replaced, the marker is removed. Breaks from before are recorded first. If the restore removes these entries as well, the system log still names them.
- **`commands.ResetActivity`** removes the events and other audit logs for `audit reset`, with `Replace` and `Flush` around it.
- **`Flush`** writes what the head file announces without waiting for another entry. The restore and reset commands call it at the end.
- **The keys folder and the database belong together,** so back up and restore both. After a reset, restart a server that is still running. `entity.KeepTables` contains tables that a reset has to keep.
- **A backup without the tables** leaves them as they are on all databases, and one from another tool is a `break`.

### Limits

- If an entry is lost while another process holds the lock, e.g. because the database does not answer or during a restore, a command or a server that stops cannot save the gap. The entry is only in the system log then.
- A check that finds a new break confirms it by reading all entries again while it holds the lock. If this takes more than 10 seconds, writes of a server wait and are reported as failing, and commands lose their entries.
- If the lock is not free within 10 seconds, or the key cannot be read, a restore or reset is not announced, and the entries it removes are a break.
- A gap that was recorded by a commit whose connection was lost can be recorded a second time if other processes write before the next attempt.
- If the process ends between the commit and the update of a head file that was missing or damaged, that break is recorded twice.
- Errors of the database and a full queue share a rate limit, so only the first of them is logged above debug level within a minute.

### Testing

The tests need only the three tables, so `TestMain` creates these and no other fixtures. Replace `writeBatch` through `replaceWriteBatch` to simulate errors, or `transaction` for a lost connection. `startHelper` runs the test binary as a second process that writes entries. Like all database tests, they also run on MariaDB and PostgreSQL.
