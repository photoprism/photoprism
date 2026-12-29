package api

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/internal/thumb/crop"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// GetThumb returns a thumbnail image matching the file hash, crop area, and type.
//
// Thumbnail URLs are capability URLs: the preview token authorizes the request and the file hash
// selects the image, so browsers and CDNs can cache responses without contacting the server. See
// https://docs.photoprism.app/developer-guide/api/tokens/#why-they-differ.
//
//	@Summary		returns a thumbnail image with the requested size
//	@Description	For more information see:
//	@Description	- https://docs.photoprism.app/developer-guide/api/thumbnails/#image-endpoint-uri
//	@Id				GetThumb
//	@Produce		image/jpeg, image/webp, image/svg+xml
//	@Tags			Images, Files
//	@Failure		400,403,404,500	{file}	image/svg+xml
//	@Success		200				{file}	image/svg+xml
//	@Success		200				{file}	image/jpg
//	@Success		200				{file}	image/webp
//	@Param			thumb			path	string	true	"SHA1 file hash, optionally with a crop area suffixed, e.g. '-016014058037'"
//	@Param			token			path	string	true	"user-specific security token provided with session or 'public' when running PhotoPrism in public mode"
//	@Param			size			path	string	true	"thumbnail size; sizes above the server limit are reduced; with a crop area, only tile_50, tile_100, tile_160, tile_224, tile_320 and tile_500 are valid (tile_160 and tile_320 only there), and a crop is rendered only if a stored thumbnail names it; cover is a WebP image cropped to 3:1, and its placeholders are a 3:1 SVG"	Enums(tile_50, tile_100, tile_160, left_224, right_224, tile_224, tile_320, tile_500, fit_720, tile_1080, fit_1280, fit_1600, fit_1920, fit_2048, fit_2560, fit_3840, fit_4096, fit_5120, fit_7680, fit_15360, cover)
//	@Param			download		query	string	false	"returns the thumbnail as an attachment named <stem>_<size> with the extension of the thumbnail, or after the crop size for a cropped thumbnail; placeholders then use 400, 404, or 500"
//	@Param			name			query	string	false	"attachment name type (file, share, original)"
//	@Router			/api/v1/t/{thumb}/{token}/{size} [get]
func GetThumb(router *gin.RouterGroup) {
	router.GET("/t/:thumb/:token/:size", func(c *gin.Context) {
		// The cover size gets a placeholder of its shape whenever no image can be returned.
		cover := thumb.Name(clean.Token(c.Param("size"))) == thumb.Cover
		icon := func(svg []byte) []byte {
			if cover {
				return coverIconSvg
			}

			return svg
		}

		if InvalidPreviewToken(c, acl.Resources{acl.ResourcePhotos, acl.ResourceFiles}) {
			c.Data(http.StatusForbidden, "image/svg+xml", icon(brokenIconSvg))
			return
		}

		logPrefix := "thumb"

		start := time.Now()
		conf := get.Config()
		attachment := c.Query("download") != ""
		fileHash, cropArea := crop.ParseThumb(clean.Token(c.Param("thumb")))

		// Sending the thumbnail as an attachment is a download, which requires the matching permission.
		if attachment {
			if sess := previewTokenSession(c); attachmentDenied(sess, acl.Resources{acl.ResourcePhotos, acl.ResourceFiles}) {
				AddPreviewRefusalHeader(c)
				c.Data(http.StatusForbidden, "image/svg+xml", icon(brokenIconSvg))
				recordDownloadDenied(c, sess, activity.ActionExport, map[string]any{"hash": fileHash})
				return
			}
		}

		// Is cropped thumbnail?
		if cropArea != "" {
			cropName := crop.Name(clean.Token(c.Param("size")))

			cropSize, ok := crop.Sizes[cropName]

			if !ok {
				event.WarnSometimes(log, invalidSizeWarning, "%s: invalid size", logPrefix)
				abortThumb(c, attachment, http.StatusBadRequest, icon(photoIconSvg))
				return
			}

			// Serve a cached crop as is; render one only if a thumb source holds its exact name.
			fileName, err := crop.FromCache(fileHash, cropArea, cropSize, conf.ThumbCachePath())

			if err != nil {
				if name := fileHash + "-" + cropArea; clean.ThumbCrop(name) != name || !query.CropThumbExists(name) {
					log.Debugf("%s: crop %s not found", logPrefix, clean.Log(name))
					abortThumb(c, attachment, http.StatusNotFound, icon(brokenIconSvg))
					return
				} else if conf.InsufficientStorage() {
					log.Debugf("%s: crop %s not rendered, insufficient storage", logPrefix, clean.Log(name))
					abortThumb(c, attachment, http.StatusNotFound, icon(brokenIconSvg))
					return
				}

				fileName, err = crop.FromRequest(fileHash, cropArea, cropSize, conf.ThumbCachePath())
			}

			if err != nil {
				log.Warnf("%s: %s in %s", logPrefix, clean.Error(err), thumbLogName(fileHash))
				abortThumb(c, attachment, http.StatusNotFound, icon(brokenIconSvg))
				return
			} else if fileName == "" {
				log.Errorf("%s: empty file name - you may have found a bug", logPrefix)
				abortThumb(c, attachment, http.StatusInternalServerError, icon(brokenIconSvg))
				return
			}

			// Add HTTP cache header.
			AddImmutableCacheHeader(c)

			if attachment {
				c.FileAttachment(fileName, cropName.Jpeg())

				// A crop is found without the index.
				if activity.Enabled() {
					if f, fileErr := query.FileByHash(fileHash); fileErr == nil {
						recordFileDownload(c, exportSession(c), f, string(cropName))
					}
				}
			} else {
				c.File(fileName)
			}

			return
		}

		sizeName := thumb.Name(clean.Token(c.Param("size")))

		size, ok := thumb.Sizes[sizeName]

		if !ok {
			event.WarnSometimes(log, invalidSizeWarning, "%s: invalid size", logPrefix)
			abortThumb(c, attachment, http.StatusBadRequest, icon(photoIconSvg))
			return
		}

		// The cover size depends on the picture and is bounded by thumb.CoverSize.
		if !cover && size.Uncached() && !conf.ThumbUncached() {
			sizeName, size = thumb.Find(conf.ThumbSizePrecached())

			if sizeName == "" {
				log.Errorf("%s: invalid size %d", logPrefix, conf.ThumbSizePrecached())
				abortThumb(c, attachment, http.StatusInternalServerError, icon(photoIconSvg))
				return
			}
		}

		// Reduce the size to the largest one that can be rendered, if needed.
		if !cover && size.ExceedsLimit() {
			size = size.Clamp()
			sizeName = size.Name
			log.Debugf("%s: using %s, requested size exceeds limit", logPrefix, sizeName)
		}

		cache := get.ThumbCache()

		// Keyed by the requested size, which the rendered size may be smaller than.
		// That mapping only depends on the file, so the entry stays valid.
		cacheKey := CacheKey("thumbs", fileHash, string(sizeName))

		// Downloads are named from the indexed file, so they skip the cache.
		if cacheData, ok := cache.Get(cacheKey); ok && !attachment {
			log.Tracef("api: cache hit for %s [%s]", cacheKey, time.Since(start))

			cached := cacheData.(ThumbCache)

			if !fs.FileExists(cached.FileName) {
				log.Errorf("%s: cached %s of %s is missing", logPrefix, sizeName, thumbLogName(fileHash))
				event.SystemWarn([]string{"thumb", "cached file %s is missing"}, clean.Log(cached.FileName))
				cache.Delete(cacheKey)
				c.Data(http.StatusOK, "image/svg+xml", icon(brokenIconSvg))
				return
			}

			// Add HTTP cache header.
			AddImmutableCacheHeader(c)
			c.File(cached.FileName)

			return
		}

		// Return existing thumbs straight away.
		if !attachment && !cover {
			if fileName, err := size.ResolvedName(fileHash, conf.ThumbCachePath()); err == nil {
				// Add HTTP cache header.
				AddImmutableCacheHeader(c)

				// Return requested content.
				c.File(fileName)
				return
			}
		}

		// Query index for file infos.
		f, err := query.FileByHash(fileHash)

		if err != nil {
			abortThumb(c, attachment, http.StatusNotFound, icon(photoIconSvg))
			return
		}

		// Find supported preview image if media file is not a JPEG or PNG.
		if f.NoJpeg() && f.NoPng() {
			if f, err = query.FileByPhotoUID(f.PhotoUID); err != nil {
				abortThumb(c, attachment, http.StatusNotFound, icon(fileIconSvg))
				return
			}
		}

		// Return SVG icon as placeholder if file has errors.
		if f.FileError != "" {
			abortThumb(c, attachment, http.StatusNotFound, icon(brokenIconSvg))
			return
		}

		fileName := photoprism.FileName(f.FileRoot, f.FileName)

		if fileName, err = fs.Resolve(fileName); err != nil {
			// Serve or render a cover from cached thumbnails instead, as other sizes are served from the cache above.
			if cover && !attachment {
				if thumbName, coverErr := coverWithoutOriginal(conf, photoprism.FileName(f.FileRoot, f.FileName), f); coverErr == nil {
					c.Header(header.CacheControl, header.CacheControlNoStore)
					c.File(thumbName)
					return
				} else if !errors.Is(coverErr, thumb.ErrNotCached) {
					log.Debugf("%s: %s in cover of %s", logPrefix, clean.Error(coverErr), clean.Log(f.FileName))
				}
			}

			log.Errorf("%s: file %s is missing", logPrefix, clean.Log(f.FileName))
			abortThumb(c, attachment, http.StatusNotFound, icon(brokenIconSvg))

			// Set missing flag so that the file doesn't show up in search results anymore.
			logErr(logPrefix, f.Update("FileMissing", true))

			if f.AllFilesMissing() {
				log.Infof("%s: deleting photo, all files missing for %s", logPrefix, clean.Log(f.FileName))

				if _, err := f.RelatedPhoto().Delete(false); err != nil {
					log.Errorf("%s: %s while deleting %s", logPrefix, err, clean.Log(f.FileName))
				}
			}

			return
		}

		// Choose the smallest fitting size if the original image is smaller.
		if size.Fit && f.Bounds().In(size.Bounds()) {
			// The smallest fitting size can resolve above the requested one, so this is clamped again.
			size = thumb.FitBounds(f.Bounds()).Clamp()
			log.Tracef("%s: smallest fitting size for %s is %s (width %d, height %d)", logPrefix, clean.Log(f.FileName), size.Name, size.Width, size.Height)
		}

		// thumbName is the thumbnail filename.
		var thumbName string

		// Try to find or create thumbnail image.
		if cover {
			thumbName, err = coverFile(conf, fileName, f)
		} else {
			thumbName, err = thumbFile(conf, conf.ThumbUncached() || size.Uncached(), fileName, f.FileHash, size, f.FileOrientation)
		}

		// Without storage for rendering a size on demand, use the largest pre-generated size instead.
		fallback := false

		if errors.Is(err, thumb.ErrNotCached) && !cover && size.Uncached() {
			if name, s := thumb.Find(conf.ThumbSizePrecached()); name != "" {
				sizeName, size, fallback = name, s, true
				thumbName, err = thumbFile(conf, false, fileName, f.FileHash, size, f.FileOrientation)
			}
		}

		// Failed?
		switch {
		case errors.Is(err, thumb.ErrNotCached):
			log.Debugf("%s: %s in %s", logPrefix, clean.Error(err), clean.Log(f.FileName))
			abortThumb(c, attachment, http.StatusNotFound, icon(brokenIconSvg))
			return
		case err != nil:
			log.Errorf("%s: %s in %s", logPrefix, clean.Error(err), clean.Log(f.FileName))
			abortThumb(c, attachment, http.StatusInternalServerError, icon(brokenIconSvg))
			return
		case thumbName == "":
			log.Errorf("%s: %s has empty thumb name - you may have found a bug", logPrefix, filepath.Base(fileName))
			abortThumb(c, attachment, http.StatusInternalServerError, icon(brokenIconSvg))
			return
		}

		// Cache thumbnail filename to reduce the number of index queries, unless it is a fallback for the requested size.
		if !fallback {
			cache.SetDefault(cacheKey, ThumbCache{FileName: thumbName})
			log.Debugf("cached %s [%s]", cacheKey, time.Since(start))
		}

		// Add HTTP cache header; a fallback must not be stored for the requested size.
		if fallback {
			c.Header(header.CacheControl, header.CacheControlNoStore)
		} else {
			AddImmutableCacheHeader(c)
		}

		// Return requested content.
		if attachment {
			c.FileAttachment(thumbName, thumbDownloadName(f, DownloadName(c), sizeName, thumbName))
			recordFileDownload(c, exportSession(c), f, string(sizeName))
		} else {
			c.File(thumbName)
		}
	})
}

// invalidSizeWarning limits the warnings about requests for unknown thumbnail and cover sizes to one per interval.
var invalidSizeWarning = &rate.Sometimes{Interval: event.RateLimitWarnInterval}

// abortThumb sends a placeholder icon, with the given status code only if the thumbnail was requested as a download.
func abortThumb(c *gin.Context, download bool, code int, icon []byte) {
	if !download {
		code = http.StatusOK
	}

	c.Data(code, "image/svg+xml", icon)
}

// thumbDownloadName returns the attachment name of a thumbnail: the selected download name of the original it
// belongs to without its last extension, followed by the size and the extension of the thumbnail file.
func thumbDownloadName(f *entity.File, n customize.DownloadName, size thumb.Name, thumbName string) string {
	return clean.AttachmentName(fs.StripExt(thumbOwner(f).DownloadName(n, 0)) + "_" + size.String() + filepath.Ext(thumbName))
}

// thumbOwner returns the original of the same picture that a preview outside the originals folder was made from,
// matched by its full name or, if unambiguous, by its stem, or the file itself otherwise.
func thumbOwner(f *entity.File) *entity.File {
	if f.FileRoot == entity.RootOriginals || f.PhotoID == 0 {
		return f
	}

	var originals entity.Files

	if err := entity.Db().Where("photo_id = ? AND file_root = ? AND file_sidecar = ?", f.PhotoID, entity.RootOriginals, false).
		Preload("Photo").Find(&originals).Error; err != nil {
		return f
	}

	stem := strings.TrimSuffix(f.FileName, filepath.Ext(f.FileName))
	var match *entity.File

	for i := range originals {
		if originals[i].FileName == stem {
			return &originals[i]
		}
	}

	for i := range originals {
		if name := originals[i].FileName; strings.TrimSuffix(name, filepath.Ext(name)) != stem {
			continue
		} else if match != nil {
			return f
		}

		match = &originals[i]
	}

	if match != nil {
		return match
	}

	return f
}

// thumbLogName returns the name of the original a thumbnail belongs to, for naming it in a log message
// instead of its file hash.
func thumbLogName(fileHash string) string {
	if f, err := query.FileByHash(fileHash); err == nil && f.FileName != "" {
		return clean.Log(f.FileName)
	}

	return "unknown file"
}

// thumbFile returns the cached thumbnail of the size for the original, and renders a missing one only if render is
// true and storage is sufficient for writing it to the cache; otherwise a missing one returns thumb.ErrNotCached.
func thumbFile(conf *config.Config, render bool, fileName, fileHash string, size thumb.Size, orientation int) (string, error) {
	thumbName, err := size.FromCache(fileName, fileHash, conf.ThumbCachePath())

	if !errors.Is(err, thumb.ErrNotCached) || !render || conf.InsufficientStorage() {
		return thumbName, err
	}

	return size.FromFile(fileName, fileHash, conf.ThumbCachePath(), orientation)
}

// coverFile returns the cover thumbnail of the file, and renders a missing one only if storage is sufficient. It is
// rendered from the original only if thumb-uncached is enabled, see thumb.CoverFromFile.
func coverFile(conf *config.Config, fileName string, f *entity.File) (string, error) {
	// Checks the cache first, so that storage is only checked on a miss.
	thumbName, err := thumb.CoverSize(f.FileWidth, f.FileHeight).FromCache(fileName, f.FileHash, conf.ThumbCachePath())

	if !errors.Is(err, thumb.ErrNotCached) {
		return thumbName, err
	}

	return thumb.CoverFromFile(fileName, f.FileHash, conf.ThumbCachePath(), f.FileWidth, f.FileHeight, f.FileOrientation,
		conf.ThumbUncached(), !conf.InsufficientStorage())
}

// coverWithoutOriginal returns the largest cached cover of the file, or else renders one from cached fit thumbnails
// if storage is sufficient, for use while the original is unavailable.
func coverWithoutOriginal(conf *config.Config, fileName string, f *entity.File) (string, error) {
	if thumbName, err := thumb.CachedCover(f.FileHash, conf.ThumbCachePath()); err == nil {
		return thumbName, nil
	}

	return thumb.CoverFromFile(fileName, f.FileHash, conf.ThumbCachePath(), f.FileWidth, f.FileHeight, f.FileOrientation,
		false, !conf.InsufficientStorage())
}
