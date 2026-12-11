package backup

// SqlBackupFileNamePattern matches YYYY-MM-DD.sql database backup filenames, as written by earlier versions.
const SqlBackupFileNamePattern = "[2-9][0-9][0-9][0-9]-[0-1][0-9]-[0-3][0-9].sql"

// SqlBackupFileTimePattern matches YYYY-MM-DD_HHMMSS.sql database backup filenames.
const SqlBackupFileTimePattern = "[2-9][0-9][0-9][0-9]-[0-1][0-9]-[0-3][0-9]_[0-2][0-9][0-5][0-9][0-5][0-9].sql"

// SqlBackupFileTimeLayout is the time layout of database backup filenames.
const SqlBackupFileTimeLayout = "2006-01-02_150405"
