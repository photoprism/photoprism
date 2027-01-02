package api

import (
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

const (
	// maxArchives and maxArchiveTargets limit the memory for the contents of archives that were not fetched yet.
	maxArchives       = 5000
	maxArchiveTargets = 500000
)

// recentDownloads remembers partial downloads and those over WebDAV, so that a file which is sent in parts is recorded once.
var recentDownloads = event.NewRecent(event.RepeatInterval, 10000)

// RecordDownload records that a file was sent, depending on the status of the response: a complete one always, and a
// partial one once per file and session, or else account or source and client address, within 24 hours. The key
// identifies the file and its format. Any other response, e.g. to a conditional request, is not a download.
func RecordDownload(c *gin.Context, e activity.Entry, key string) {
	if !activity.Enabled() {
		return
	}

	switch e.Status = c.Writer.Status(); e.Status {
	case http.StatusOK:
	case http.StatusPartialContent:
		if !firstPart(e, key) {
			return
		}
	default:
		return
	}

	setDownloadOutcome(c, &e)
	activity.Record(e)
}

// RecordDownloadOnce is RecordDownload for clients that read files again and again, often in parts: a file is recorded only
// once within 24 hours, and as succeeded if anything of it was sent, since the rest can follow in other requests. The size
// is that of the file, as the response can be compressed. The function adds values that are only needed if it is recorded.
// A response without any content is canceled, and does not count as the download of the file.
func RecordDownloadOnce(c *gin.Context, e activity.Entry, key string, size int64, addValues func(e *activity.Entry)) {
	if !activity.Enabled() {
		return
	} else if e.Status = c.Writer.Status(); e.Status != http.StatusOK && e.Status != http.StatusPartialContent {
		return
	}

	e.Outcome = status.Succeeded

	if size > 0 && nothingSent(c) {
		if e.Outcome = status.Canceled; recentDownloads.Seen(downloadKey(e, key)) {
			return
		}

		key += "|canceled"
	}

	if !firstPart(e, key) {
		return
	}

	if e.Data == nil {
		e.Data = make(map[string]any)
	}

	if e.Data["size"] = size; e.Outcome == status.Canceled {
		e.Data["sent"] = 0
	}

	addValues(&e)
	activity.Record(e)
}

// nothingSent reports whether the response has no content. A write that was stopped can report no bytes although a part was
// sent, and an encoder keeps small files back, so both count as sent.
func nothingSent(c *gin.Context) bool {
	return !c.Writer.Written() && c.Writer.Header().Get(header.ContentEncoding) == ""
}

// setDownloadOutcome sets the outcome of a file that was sent, which is canceled if the client has not received all of it.
func setDownloadOutcome(c *gin.Context, e *activity.Entry) {
	e.Outcome = status.Succeeded
	size, _ := downloadSize(c)
	sent := int64(max(c.Writer.Size(), 0))

	if e.Status != http.StatusOK || sent >= size {
		return
	}

	e.Outcome = status.Canceled

	if e.Data != nil {
		e.Data["sent"] = sent
	}
}

// firstPart reports whether no part of the file with the key was sent to the same client in the last 24 hours.
func firstPart(e activity.Entry, key string) bool {
	return recentDownloads.First(downloadKey(e, key))
}

// downloadKey identifies the file and who has downloaded it, by the session or else the account, source, and address.
func downloadKey(e activity.Entry, key string) string {
	if e.SessionRef != "" {
		return e.SessionRef + "|" + key
	}

	return strings.Join([]string{e.UserUID, e.Source, e.ClientIP, key}, "|")
}

// downloadSize returns the size of the file that the response contains completely or in part, and false if the response
// does not tell it, as for several ranges.
func downloadSize(c *gin.Context) (size int64, ok bool) {
	h, value := c.Writer.Header(), ""

	if c.Writer.Status() == http.StatusPartialContent {
		_, value, _ = strings.Cut(h.Get(header.ContentRange), "/")
	} else if value = h.Get(header.ContentLength); value == "" {
		return int64(max(c.Writer.Size(), 0)), true
	}

	size, err := strconv.ParseInt(value, 10, 64)

	return size, err == nil
}

// exportSession returns the session for the record of a file that was requested with a preview token, or nil while
// recording is off or if the token identifies nobody. It does not authorize the request.
func exportSession(c *gin.Context) *entity.Session {
	if !activity.Enabled() {
		return nil
	}

	return previewTokenSession(c)
}

// previewTokenSession returns the session that the preview token of the request belongs to, or nil if it identifies
// nobody, without checking what the session may do. If the request shows no session that owns the token, the result
// names only the account, which can have several.
func previewTokenSession(c *gin.Context) *entity.Session {
	if get.Config().Public() {
		return get.Session().Public()
	} else if sess := PreviewSession(c); sess != nil {
		return sess
	} else if sess, _ = c.Value(previewRequestSessionKey).(*entity.Session); sess != nil {
		return sess
	}

	_, token := previewTokens(c)

	if token == "" || previewOperatorToken(token) {
		return nil
	}

	ids := SessionCookieIDs(c)

	if authToken := AuthToken(c); rnd.IsAuthAny(authToken) {
		ids = append([]string{rnd.SessionID(authToken)}, ids...)
	}

	for _, id := range ids {
		// The token is compared first, since loading the account registers its preview token.
		if sess, err := entity.PeekSession(id); err == nil && previewTokenEqual(token, SessionPreviewToken(sess)) {
			sess.PeekUser()
			return sess
		}
	}

	keys := entity.PreviewToken.Keys(token)

	for _, id := range keys {
		if sess := peekActivitySession(id); sess == nil {
			continue
		} else if user := sess.GetUser(); user.IsRegistered() {
			return (&entity.Session{}).SetUser(user)
		} else if len(keys) == 1 {
			return sess
		}
	}

	return nil
}

// refusedSession returns the session of the auth token for the record of a request that Auth has refused, or nil while
// recording is off or if it is not known. It charges no limit.
func refusedSession(c *gin.Context) *entity.Session {
	if !activity.Enabled() {
		return nil
	}

	return peekActivitySession(rnd.SessionID(AuthToken(c)))
}

// refusedDownloadSession is refusedSession for the signed token of a download that is refused before AuthDownload.
func refusedDownloadSession(c *gin.Context) *entity.Session {
	if !activity.Enabled() {
		return nil
	} else if get.Config().Public() {
		return get.Session().Public()
	} else if id, ok := signedDownloadSession(c); ok {
		return peekActivitySession(id)
	}

	return nil
}

// peekActivitySession returns the session with its account, or nil if there is none.
func peekActivitySession(id string) *entity.Session {
	sess, err := entity.PeekSession(id)

	if err != nil || sess == nil {
		return nil
	}

	sess.PeekUser()

	return sess
}

// recordFileDownload records that the file of a picture was sent in the format, which is empty if it was not converted.
// A rendering in the sidecar folder is an export as well.
func recordFileDownload(c *gin.Context, sess *entity.Session, f *entity.File, format string) {
	if !activity.Enabled() || f == nil {
		return
	}

	action := activity.ActionOriginal

	if format != "" || f.FileRoot == entity.RootSidecar {
		action = activity.ActionExport
	}

	e := NewActivity(c, sess, activity.ChannelDownload, action)
	e.Path = f.FileName
	e.Data["root"] = f.FileRoot

	if size, ok := downloadSize(c); ok {
		e.Data["size"] = size
	}

	e.Targets = append(e.Targets, fileTargets(f)...)

	if format != "" {
		e.Data["format"] = format
	}

	RecordDownload(c, e, f.FileHash+"|"+format)
}

// recordDownloadDenied records that a session was refused a download. Requests without a session are not identified.
func recordDownloadDenied(c *gin.Context, sess *entity.Session, action activity.Action, data map[string]any) {
	if !activity.Enabled() || sess == nil {
		return
	}

	e := NewActivity(c, sess, activity.ChannelDownload, action)
	e.Outcome, e.Status, e.Severity = status.Denied, c.Writer.Status(), level.Warning

	for name, value := range data {
		e.Data[name] = value
	}

	activity.Record(e)
}

// fileTargets returns the picture and the file as targets.
func fileTargets(f *entity.File) []activity.Target {
	return []activity.Target{{UID: f.PhotoUID}, {UID: f.FileUID}}
}

// downloadFormat returns the format if a converted copy of the file is sent, or an empty string for the original.
func downloadFormat(f *entity.File, fileName, format string) string {
	if f != nil && fileName == photoprism.FileName(f.FileRoot, f.FileName) {
		return ""
	}

	return format
}

// archiveContent lists what was added to an archive, and who created it.
type archiveContent struct {
	creator activity.Actor // Without the request headers.
	targets []activity.Target
	files   activity.FileList
	count   int  // Number of files.
	omitted bool // Whether the targets were forgotten.
}

// newArchiveContent returns the content of a new archive. As it can be kept for long, it holds only the values of the
// creator that are recorded.
func newArchiveContent(creator activity.Actor) *archiveContent {
	return &archiveContent{creator: activity.Actor{
		UserUID: creator.UserUID, UserName: creator.UserName, ClientUID: creator.ClientUID,
		SessionRef: creator.SessionRef, Source: creator.Source,
	}}
}

// Add adds a file, and does nothing while recording is off.
func (a *archiveContent) Add(f *entity.File) {
	if !activity.Enabled() {
		return
	}

	a.count++
	a.targets = append(a.targets, fileTargets(f)...)
	a.files.Add(path.Join(f.FileRoot, f.FileName))
}

// record adds the content to an entry about the archive with the name and size, and records it.
func (a *archiveContent) record(e activity.Entry, name string, size int64) {
	e.Data["archive"], e.Data["size"] = name, size

	if a != nil {
		e.Data["count"] = a.count
		a.files.AddTo(e.Data)
		e.Targets = append(e.Targets, a.targets...)

		if a.omitted {
			e.Data["targetsOmitted"] = true
		}

		if creator := a.createdBy(e.Actor); creator != nil {
			e.Data["createdBy"] = creator
		}
	}

	activity.Record(e)
}

// createdBy returns who created the archive, or nil if it was the actor or is not known.
func (a *archiveContent) createdBy(actor activity.Actor) map[string]string {
	switch {
	case a.creator.Source == "":
		return nil
	case a.creator.UserUID != "" && a.creator.UserUID == actor.UserUID:
		return nil
	case a.creator.UserUID == "" && actor.UserUID == "" && a.creator.SessionRef == actor.SessionRef:
		return nil
	}

	return map[string]string{
		"user": a.creator.UserUID, "name": a.creator.UserName, "client": a.creator.ClientUID,
		"source": a.creator.Source, "session": a.creator.SessionRef,
	}
}

// archiveContents holds the content of archives until they are fetched. If there are too many, the targets of the oldest
// are forgotten first, so that the number and names of the files are still known.
type archiveContents struct {
	mu      sync.Mutex
	items   map[string]*archiveContent
	order   []string
	targets int
}

// archives holds the content of the archives in the temporary folder.
var archives = &archiveContents{items: make(map[string]*archiveContent)}

// Set remembers the content of a new archive.
func (a *archiveContents) Set(name string, content *archiveContent) {
	if !activity.Enabled() {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.items[name] = content
	a.order = append(a.order, name)
	a.targets += len(content.targets)

	for i := 0; i < len(a.order)-1 && a.targets > maxArchiveTargets; i++ {
		if oldest := a.items[a.order[i]]; len(oldest.targets) > 0 {
			a.targets -= len(oldest.targets)
			oldest.targets, oldest.omitted = nil, true
		}
	}

	for len(a.order) > maxArchives {
		a.remove(a.order[0])
	}
}

// Get returns a copy of the content of an archive, or nil if it is not known, e.g. after a restart.
func (a *archiveContents) Get(name string) *archiveContent {
	a.mu.Lock()
	defer a.mu.Unlock()

	content, found := a.items[name]

	if !found {
		return nil
	}

	result := *content

	return &result
}

// Remove forgets an archive that was deleted.
func (a *archiveContents) Remove(name string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.remove(name)
}

// remove is Remove without the lock.
func (a *archiveContents) remove(name string) {
	content, found := a.items[name]

	if !found {
		return
	}

	delete(a.items, name)
	a.targets -= len(content.targets)

	for i := range a.order {
		if a.order[i] == name {
			a.order = append(a.order[:i], a.order[i+1:]...)
			break
		}
	}
}

// recordArchiveDownload records that an archive with the content was sent. The error is that of sending it.
func recordArchiveDownload(c *gin.Context, sess *entity.Session, content *archiveContent, baseName string, size int64, err error) {
	if !activity.Enabled() {
		return
	}

	e := NewActivity(c, sess, activity.ChannelDownload, activity.ActionZip)

	switch e.Status = c.Writer.Status(); {
	case e.Status == http.StatusPartialContent && !firstPart(e, baseName):
		return
	case e.Status != http.StatusOK && e.Status != http.StatusPartialContent:
		return
	case err != nil:
		e.Outcome = status.Canceled
	default:
		e.Outcome = status.Succeeded
	}

	// The name contains the token that identifies the archive.
	content.record(e, clean.FileNameRedacted(filepath.Base(baseName)), size)
}

// recordAlbumDownload records that the pictures of an album were sent as an archive, up to the file for which it failed or
// was canceled. The status is sent before the first file, so it does not tell.
func recordAlbumDownload(c *gin.Context, sess *entity.Session, a entity.Album, content *archiveContent, failed bool) {
	if !activity.Enabled() {
		return
	}

	canceled := c.Request.Context().Err() != nil
	e := NewActivity(c, sess, activity.ChannelDownload, activity.ActionZip)
	e.Status, e.Outcome = c.Writer.Status(), status.Succeeded
	e.Data["title"] = a.AlbumTitle
	e.Targets = append(e.Targets, activity.Target{UID: a.AlbumUID})

	if canceled {
		e.Outcome = status.Canceled
	} else if failed {
		e.Outcome = status.Failed
	}

	content.record(e, a.ZipName(), int64(max(c.Writer.Size(), 0)))
}
