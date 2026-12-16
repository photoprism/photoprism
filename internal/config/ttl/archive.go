package ttl

// DownloadArchiveAge is how long a download archive that is being built or fetched is kept in the temp
// directory (in seconds).
const DownloadArchiveAge Duration = 3600 // 1 hour

// DownloadArchiveUnfetchedAge is how long a download archive that nobody is fetching is kept (in seconds).
const DownloadArchiveUnfetchedAge Duration = 300 // 5 minutes
