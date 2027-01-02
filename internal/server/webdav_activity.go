package server

import (
	"context"
	"io"
	gofs "io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/api"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// webDAVActivityKey carries the webDAVActivity of a request.
type webDAVActivityKey struct{}

// webDAVActions maps the recorded methods to their actions. LOCK creates an empty file if the name does not exist.
var webDAVActions = map[string]activity.Action{
	header.MethodPut:       activity.ActionUpload,
	header.MethodLock:      activity.ActionUpload,
	header.MethodDelete:    activity.ActionDelete,
	header.MethodMkcol:     activity.ActionMkcol,
	header.MethodMove:      activity.ActionMove,
	header.MethodCopy:      activity.ActionCopy,
	header.MethodProppatch: activity.ActionProppatch,
	header.MethodGet:       activity.ActionDownload,
	header.MethodPost:      activity.ActionDownload,
}

// webDAVActivity holds what is known about a request until its status is known.
type webDAVActivity struct {
	user      *entity.User
	sess      *entity.Session
	root      string // Name of the shared folder.
	originals bool   // The shared folder is indexed.
	name      string // Path relative to the shared folder.
	dest      string // Destination of a move or copy, relative to the same folder.
	favorite  bool   // The file was flagged as favorite.

	// Set by inspect, once all checks have passed.
	fs                 *webDAVFileSystem
	before, destBefore os.FileInfo
	source, replaced   webDAVFiles
	linked             bool // A file of macOS is a link to another one.
	received           *receivedBody
}

// receivedBody counts the bytes that were read from the body of a request, as its length can be unknown.
type receivedBody struct {
	io.ReadCloser
	size int64
}

// Read reads from the body.
func (b *receivedBody) Read(p []byte) (n int, err error) {
	n, err = b.ReadCloser.Read(p)
	b.size += int64(n)

	return n, err
}

// webDAVFiles describes the files at a path before a request.
type webDAVFiles struct {
	folder  bool
	indexed bool // Whether any of them is indexed, or this could not be determined.
	count   int
	targets []activity.Target
	names   []string // Names of the indexed files in a folder.
}

// WebDAVActivity records requests with their result, including those that are refused before they reach the handler. It
// is registered before WebDAVAuth, which provides the account.
func WebDAVActivity(conf *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, ok := webDAVActions[c.Request.Method]; !ok || !activity.Enabled() {
			return
		}

		w := &webDAVActivity{}
		w.setPaths(c, conf)
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), webDAVActivityKey{}, w))

		// A panic is answered with this status once it has been recovered.
		code := http.StatusInternalServerError
		defer func() { w.record(c, code, conf.ReadOnly()) }()

		c.Next()
		code = c.Writer.Status()
	}
}

// webDAVActivityOf returns the webDAVActivity of a request, or nil if it is not recorded.
func webDAVActivityOf(r *http.Request) *webDAVActivity {
	w, _ := r.Context().Value(webDAVActivityKey{}).(*webDAVActivity)

	return w
}

// setWebDAVAccount sets the account and session of a request, also if it is refused afterwards.
func setWebDAVAccount(c *gin.Context, user *entity.User, sess *entity.Session) {
	if w := webDAVActivityOf(c.Request); w != nil {
		w.user, w.sess = user, sess
	}
}

// setPaths sets the folder, name, and destination of the request.
func (w *webDAVActivity) setPaths(c *gin.Context, conf *config.Config) {
	base := conf.BaseUri(WebDAVOriginals)

	if imp := conf.BaseUri(WebDAVImport); hasCollectionPath(c.Request.URL.Path, imp) {
		base, w.root = imp, strings.Trim(WebDAVImport, "/")
	} else {
		w.originals, w.root = true, strings.Trim(WebDAVOriginals, "/")
	}

	w.name = webDAVRelName(c.Request.URL.Path, base)

	// The header is a URL, of which only a path in the same shared folder is used.
	if dest, err := url.Parse(c.Request.Header.Get("Destination")); err == nil && hasCollectionPath(dest.Path, base) {
		w.dest = webDAVRelName(dest.Path, base)
	}
}

// webDAVRelName returns the cleaned path relative to the base path.
func webDAVRelName(name, base string) string {
	return strings.TrimPrefix(path.Clean("/"+strings.TrimPrefix(name, base)), "/")
}

// inspect determines what a request is about to change. HandleWebDAV calls it after all checks.
func (w *webDAVActivity) inspect(r *http.Request, fileSystem *webDAVFileSystem) {
	w.fs = fileSystem
	w.before = w.stat(w.name)

	for _, name := range []string{w.name, w.dest} {
		w.linked = w.linked || isMacFile(name) && fs.IsSymlink(fileSystem.abs(name))
	}

	switch r.Method {
	case header.MethodPut:
		w.received = &receivedBody{ReadCloser: r.Body}
		r.Body = w.received

		// A folder cannot be replaced by a file.
		if w.before != nil && !w.before.IsDir() {
			w.source = w.files(w.name, w.before)
		}
	case header.MethodDelete:
		w.source = w.files(w.name, w.before)
	case header.MethodMove, header.MethodCopy:
		w.destBefore = w.stat(w.dest)
		w.replaced = w.files(w.dest, w.destBefore)

		// Only the folder itself is copied if the depth is zero.
		if r.Method == header.MethodCopy && r.Header.Get("Depth") == "0" && w.before != nil && w.before.IsDir() {
			w.source.folder = true
		} else {
			w.source = w.files(w.name, w.before)
		}
	}
}

// stat returns the file or folder with the name, or nil if there is none. Links are followed, as the WebDAV handler does,
// unless their target is missing.
func (w *webDAVActivity) stat(name string) os.FileInfo {
	if w.fs == nil || name == "" {
		return nil
	}

	fileName := w.fs.abs(name)

	if info, err := os.Stat(fileName); err == nil { //nolint:gosec // Joined below the shared folder.
		return info
	} else if info, err = os.Lstat(fileName); err == nil { //nolint:gosec // As above.
		return info
	}

	return nil
}

// files finds the files at a path and their pictures. Files in the import folder are not indexed.
func (w *webDAVActivity) files(name string, info os.FileInfo) (result webDAVFiles) {
	if info == nil {
		return result
	}

	var found []query.FileName
	var err error

	if result.folder = info.IsDir(); result.folder {
		result.count = countFiles(w.fs.abs(name), webDAVMutationEntries)
	} else {
		result.count = 1
	}

	switch {
	case !w.originals:
		return result
	case result.folder:
		found, err = query.FileUIDsBelow(entity.RootOriginals, name, webDAVMutationEntries)
	default:
		found, err = query.FileUIDsByName(entity.RootOriginals, name)
	}

	if err != nil {
		event.SystemError([]string{"audit", "find files of %s", status.Error(err)}, clean.Log(name))
	}

	result.targets, result.indexed = webDAVTargets(found), err != nil || len(found) > 0

	// The path of a single file is known.
	if result.folder {
		for _, f := range found {
			result.names = append(result.names, path.Join(f.FileRoot, f.FileName))
		}
	}

	return result
}

// webDAVTargets returns the pictures and files as targets.
func webDAVTargets(files []query.FileName) (targets []activity.Target) {
	for _, f := range files {
		targets = append(targets, activity.Target{UID: f.PhotoUID}, activity.Target{UID: f.FileUID})
	}

	return targets
}

// sameFile reports whether a file or folder is the same as before, or there was and is none.
func sameFile(before, after os.FileInfo) bool {
	if before == nil || after == nil {
		return before == nil && after == nil
	}

	return os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime().Equal(after.ModTime())
}

// isMacFile reports whether a file holds attributes or view settings that macOS stores for others, and reads and writes
// again and again.
func isMacFile(name string) bool {
	base := path.Base(name)

	return strings.HasPrefix(base, "._") || base == ".DS_Store"
}

// isEmptyFile reports whether there is a file without content.
func isEmptyFile(info os.FileInfo) bool {
	return info != nil && info.Mode().IsRegular() && info.Size() == 0
}

// leftOut reports whether a successful request is not recorded, since it only concerns files of macOS, or empty ones that
// apps create before they upload the content. Folders are always recorded, and so are empty files that are indexed.
func (w *webDAVActivity) leftOut(method string, after os.FileInfo) bool {
	if w.favorite || w.linked || w.before != nil && w.before.IsDir() || w.destBefore != nil && w.destBefore.IsDir() {
		return false
	}

	switch method {
	case header.MethodGet, header.MethodPost:
		return isMacFile(w.name)
	case header.MethodPut, header.MethodLock:
		// Another request can have changed the file since.
		created := (w.before == nil || isEmptyFile(w.before) && !w.source.indexed) && isEmptyFile(after)

		return isMacFile(w.name) || created && (w.received == nil || w.received.size == 0)
	case header.MethodDelete:
		return w.before != nil && isMacFile(w.name) || isEmptyFile(w.before) && !w.source.indexed
	case header.MethodMove, header.MethodCopy:
		// Both names must be of this kind.
		return w.before != nil && isMacFile(w.name) && isMacFile(w.dest)
	default:
		return false
	}
}

// countFiles returns the number of files in a folder and its subfolders, up to the limit.
func countFiles(dir string, limit int) (count int) {
	// A linked folder is only walked with a separator at the end.
	_ = filepath.WalkDir(dir+string(filepath.Separator), func(_ string, d gofs.DirEntry, err error) error { //nolint:gosec // Joined below the shared folder.
		if err != nil {
			return nil //nolint:nilerr // A folder that cannot be read is not counted.
		} else if !d.IsDir() {
			count++
		}

		if count >= limit {
			return filepath.SkipAll
		}

		return nil
	})

	return count
}

// actor returns who sent the request. A request with the account password has no session.
func (w *webDAVActivity) actor(c *gin.Context) activity.Actor {
	sess := w.sess

	if sess == nil {
		sess = (&entity.Session{AuthProvider: w.user.AuthProvider}).SetUser(w.user)
	}

	a := api.ActivityActor(c, sess)
	a.Source = activity.SourceWebDAV

	return a
}

// outcome returns the outcome of the request, and false if it is not recorded.
func (w *webDAVActivity) outcome(method string, code int, readOnly bool) (string, bool) {
	switch {
	case w.user == nil && w.sess == nil:
		// Not signed in.
		return "", false
	case code == http.StatusUnauthorized, code == http.StatusForbidden, code == http.StatusMethodNotAllowed && readOnly && WebDAVWriteMethod(method):
		return status.Denied, true
	case method == header.MethodLock && code < http.StatusInternalServerError:
		return status.Succeeded, code == http.StatusCreated
	case method == header.MethodProppatch && code < http.StatusBadRequest:
		// The server stores no properties, so nothing was changed.
		return "", false
	case method == header.MethodMkcol && code == http.StatusMethodNotAllowed && (w.name == "" || w.before != nil && w.before.IsDir()):
		// Sync apps create folders without checking whether they exist.
		return "", false
	case (method == header.MethodGet || method == header.MethodPost) && code < http.StatusInternalServerError:
		return status.Succeeded, code == http.StatusOK || code == http.StatusPartialContent
	case code >= http.StatusBadRequest:
		return status.Failed, true
	default:
		return status.Succeeded, true
	}
}

// record records the request with its status.
func (w *webDAVActivity) record(c *gin.Context, code int, readOnly bool) {
	method := c.Request.Method
	outcome, ok := w.outcome(method, code, readOnly)

	if !ok {
		return
	}

	download := outcome == status.Succeeded && (method == header.MethodGet || method == header.MethodPost)

	e := activity.Entry{
		Actor:   w.actor(c),
		Channel: activity.ChannelWebDAV,
		Action:  webDAVActions[method],
		Outcome: outcome,
		Status:  code,
		Path:    w.name,
		Data:    map[string]any{"root": w.root},
	}

	e.OwnerUID = e.UserUID

	if w.dest != "" && (method == header.MethodMove || method == header.MethodCopy) {
		e.Data["destination"] = w.dest
	}

	// The status does not tell whether a request that failed has already changed something.
	after, destAfter := w.stat(w.name), w.stat(w.dest)
	changed, destChanged := !sameFile(w.before, after), !sameFile(w.destBefore, destAfter)

	if outcome != status.Succeeded {
		e.Severity = level.Warning

		// What a refused request was about is not named, since the account may not see it.
		if outcome == status.Denied && (w.fs == nil || !changed && !destChanged) {
			activity.Record(e)
			return
		}

		e.Outcome = status.Failed
	}

	succeeded := outcome == status.Succeeded

	if succeeded && w.leftOut(method, after) {
		return
	}

	var names activity.FileList

	if download {
		w.recordDownload(c, e)
		return
	}

	switch method {
	case header.MethodPut, header.MethodLock:
		if succeeded || changed {
			w.addUpload(&e, after)
		}
	case header.MethodDelete:
		// This status means that not all files of a folder could be deleted.
		if succeeded || changed || code == http.StatusMethodNotAllowed {
			w.source.addTo(&e, &names, "count")
		}
	case header.MethodMove, header.MethodCopy:
		if succeeded || changed || destChanged {
			w.source.addTo(&e, &names, "count")
			e.Data["replaced"] = w.destBefore != nil
		}

		if w.destBefore != nil && (succeeded || destChanged) {
			w.replaced.addTo(&e, &names, "replacedFiles")
		}
	}

	names.AddTo(e.Data)

	if w.favorite && !w.recordFavorite(e.Actor) {
		e.Data["favorite"] = true
	}

	activity.Record(e)
}

// addUpload adds the size of the uploaded file, and which one it has replaced. An empty one had no content to replace.
func (w *webDAVActivity) addUpload(e *activity.Entry, after os.FileInfo) {
	if after != nil {
		e.Data["size"] = after.Size()
	}

	if e.Data["replaced"] = w.before != nil && !isEmptyFile(w.before); w.before != nil {
		e.Targets = append(e.Targets, w.source.targets...)
	}
}

// addTo adds the files to the entry, with their number under the key, and the names of those in a folder to the list.
func (f webDAVFiles) addTo(e *activity.Entry, names *activity.FileList, key string) {
	e.Targets = append(e.Targets, f.targets...)

	if e.Data[key] = f.count; f.folder && key == "count" {
		e.Data["folder"] = true
	}

	for _, name := range f.names {
		names.Add(name)
	}
}

// recordDownload records that a file was sent, once per session and file within 24 hours, since apps read files again and
// again, or stop the response and continue with the rest.
func (w *webDAVActivity) recordDownload(c *gin.Context, e activity.Entry) {
	key, size := w.root+"/"+w.name, int64(0)
	file := w.before

	// It can have been created after the request was received.
	if file == nil {
		file = w.stat(w.name)
	}

	// A file that has changed since then is another one.
	if file != nil {
		size = file.Size()
		key += "|" + strconv.FormatInt(file.ModTime().UnixNano(), 36) + "|" + strconv.FormatInt(size, 36)
	}

	api.RecordDownloadOnce(c, e, key, size, func(e *activity.Entry) {
		e.Targets = append(e.Targets, w.files(w.name, file).targets...)
	})
}

// recordFavorite records that a picture was flagged as favorite with the upload, and returns false if the file is not
// indexed yet.
func (w *webDAVActivity) recordFavorite(actor activity.Actor) bool {
	if !w.originals {
		return false
	}

	files, err := query.FileUIDsByName(entity.RootOriginals, w.name)

	if err != nil || len(files) == 0 {
		return false
	} else if photo := entity.FindPhoto(entity.Photo{PhotoUID: files[0].PhotoUID}); photo == nil {
		return false
	} else if photo.PhotoFavorite {
		return true
	}

	photoprism.RecordPhotoChanges(actor, activity.ActionPhoto, 0, []photoprism.PhotoChange{{
		PhotoUID: files[0].PhotoUID, Changes: changes.Changes{"Favorite": {Old: false, New: true}},
	}})

	return true
}
