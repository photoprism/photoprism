package config

import (
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/time/tz"
)

// DefaultLocale returns the default user interface language locale name, with a language alias such as "ku"
// replaced by the code it stands for.
func (c *Config) DefaultLocale() string {
	if c.options.DefaultLocale == "" {
		return i18n.Default.Locale()
	}

	return clean.LocaleAlias(c.options.DefaultLocale)
}

// DefaultTimezone returns the default time zone, e.g. for scheduling backups
func (c *Config) DefaultTimezone() *time.Location {
	if c.options.DefaultTimezone == "" {
		return tz.TimeLocal
	}

	// Returns time zone if a valid identifier name was provided and UTC otherwise.
	if timeZone, err := time.LoadLocation(c.options.DefaultTimezone); err != nil || timeZone == nil {
		return tz.TimeLocal
	} else {
		return timeZone
	}
}

// DefaultTheme returns the default user interface theme name.
func (c *Config) DefaultTheme() string {
	if c.options.DefaultTheme == "" {
		return "default"
	}

	return c.options.DefaultTheme
}

// ThemeUrl returns the URL for downloading and installing a theme if none is installed.
func (c *Config) ThemeUrl() string {
	return sanitizeThemeURL(c.options.ThemeUrl)
}

// ThemeUrlRedacted returns the sanitized theme URL with sensitive user info masked.
func (c *Config) ThemeUrlRedacted() string {
	return clean.UriRedacted(c.ThemeUrl())
}

// SetThemeUrl sets the URL for downloading and installing a theme if none is installed.
func (c *Config) SetThemeUrl(u string) *Config {
	c.options.ThemeUrl = sanitizeThemeURL(u)

	return c
}

// sanitizeThemeURL normalizes a theme archive URL and rejects invalid or insecure values.
func sanitizeThemeURL(raw string) string {
	raw = strings.TrimSpace(raw)

	if raw == "" {
		return ""
	}

	u, err := url.Parse(raw)

	if err != nil || u == nil || !u.IsAbs() || u.Host == "" {
		return ""
	}

	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		// Keep supported scheme.
	default:
		return ""
	}

	// Enforce zip archives so callers cannot point to arbitrary file types.
	if !strings.HasSuffix(strings.ToLower(u.Path), fs.ExtZip) {
		return ""
	}

	return u.String()
}

// WallpaperUri returns the login screen background image URI.
func (c *Config) WallpaperUri() string {
	if cacheData, ok := Cache.Get(CacheKeyWallpaperUri); ok {
		// Return cached wallpaper URI.
		log.Tracef("config: cache hit for %s", CacheKeyWallpaperUri)

		return cacheData.(string)
	} else if strings.Contains(c.options.WallpaperUri, "/") {
		return c.options.WallpaperUri
	}

	wallpaperUri := c.options.WallpaperUri
	wallpaperPath := "img/wallpaper"

	// Default to "welcome.jpg" if value is empty and file exists.
	if wallpaperUri == "" {
		if !fs.PathExists(filepath.Join(c.StaticPath(), wallpaperPath)) {
			return ""
		}

		wallpaperUri = "welcome.jpg"
	} else if !strings.Contains(wallpaperUri, ".") {
		wallpaperUri += fs.ExtJpeg
	}

	// Complete URI as needed if file path is valid.
	if fileName := clean.Path(wallpaperUri); fileName == "" {
		return ""
	} else {
		switch {
		case fs.FileExists(path.Join(c.StaticPath(), wallpaperPath, fileName)):
			wallpaperUri = c.StaticAssetUri(path.Join(wallpaperPath, fileName))
		case fs.FileExists(c.CustomStaticFile(path.Join(wallpaperPath, fileName))):
			wallpaperUri = c.CustomStaticAssetUri(path.Join(wallpaperPath, fileName))
		default:
			return ""
		}
	}

	// Cache wallpaper URI if not empty.
	if wallpaperUri != "" {
		Cache.SetDefault(CacheKeyWallpaperUri, wallpaperUri)
	}

	return wallpaperUri
}

// SetWallpaperUri changes the login screen background image URI.
func (c *Config) SetWallpaperUri(uri string) *Config {
	c.options.WallpaperUri = uri
	FlushCache()
	return c
}
