## PhotoPrism — Activity Records

**Last Updated:** December 28, 2026

### Overview

`internal/auth/activity` records who did what: uploads, downloads, changes, deletions, sign-ins, and account changes. Each action is one row in `audit_events`, with the affected items in `audit_events_targets`. The package does nothing until an edition calls `Configure`, so editions that do not record keep empty tables. The free-text security log (`event.Audit*`) is separate.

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

- `Record` never returns an error, never waits for the database in a server, and recovers from a panic. All values are converted before it returns, so the caller may change them afterwards.
- `Endpoint` is the method and route pattern, never the request URL. An entry must not contain passwords, tokens, session IDs, or service URLs. Mark a changed secret with `changes.Change{Secret: true}`, which stores only that it was changed.
- `Data` is limited to 4,096 bytes. If it is longer, texts are shortened first, then the longest values are left out and counted as `omitted`, so record lists of items as targets.
- A changed value above 16 KB is cut in the middle and stored with its size and SHA-256 digest. If the entry uses more than 32 MB in total, only the names of the changed fields are stored, marked as `omitted`.

### Writing

`Start` starts the writer of a server. Without it, as in a command, `Record` writes the entry before it returns.

- **Queue:** up to 4,096 entries wait in memory. If they use more than 64 MB, the changed values of further large entries are left out, and above 256 MB, further entries of more than 64 KB are lost. The writer takes up to 100 of them per transaction and waits at most 250 ms for more.
- **Database unavailable:** after a lock, a lost connection, a full disk, or a similar error (`entity.IsUnavailableError`), the entries are kept and tried again with a delay of up to 10 seconds, without a limit on the number of attempts.
- **Entry refused:** the entries of the batch are written one by one. One that is refused is lost only if the database accepts a write without it.
- **Lost entries** are copied to the system log without changed values, counted in `Status.Failures`, and followed by a `gap` entry with their time span and number by action as soon as one can be written.
- **`Close`** writes what is queued. Entries that remain after the timeout, or are recorded later, are lost.

`CurrentStatus` reports whether recording works. It fails with the first error, or if a write has not returned after 30 seconds, and recovers with the next successful write.

### Testing

The tests need only the three tables, so `TestMain` creates these and no other fixtures. Replace `writeBatch` through `replaceWriteBatch` to simulate errors. Like all database tests, they also run on MariaDB and PostgreSQL.
