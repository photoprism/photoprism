package config

import (
	"fmt"
	"net/url"
	"time"

	"github.com/urfave/cli/v2"
	"gopkg.in/yaml.v2"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// Options hold the global configuration values without further validation or processing.
// Application code should retrieve option values via getter functions since they provide
// validation and return defaults if a value is empty.
type Options struct {
	Name                      string        `yaml:"-" json:"-"`
	About                     string        `yaml:"-" json:"-"`
	Edition                   string        `yaml:"-" json:"-"`
	Version                   string        `yaml:"-" json:"-"`
	Copyright                 string        `yaml:"-" json:"-"`
	PartnerID                 string        `yaml:"-" json:"-" flag:"partner-id"`
	AuthMode                  string        `yaml:"AuthMode" json:"-" flag:"auth-mode"`
	AuthSecret                string        `yaml:"-" json:"-" flag:"auth-secret"`
	Public                    bool          `yaml:"Public" json:"-" flag:"public"`
	NoHub                     bool          `yaml:"-" json:"-" flag:"no-hub"`
	AdminUser                 string        `yaml:"AdminUser" json:"-" flag:"admin-user"`
	AdminPassword             string        `yaml:"AdminPassword" json:"-" flag:"admin-password"`
	AdminScope                string        `yaml:"AdminScope" json:"-" flag:"admin-scope" tags:"portal,pro"`
	AdminOIDCSub              string        `yaml:"AdminOIDCSub" json:"-" flag:"admin-oidc-sub" tags:"portal,pro"`
	PasswordLength            int           `yaml:"PasswordLength" json:"-" flag:"password-length"`
	PasswordResetUri          string        `yaml:"PasswordResetUri" json:"-" flag:"password-reset-uri" tags:"plus,portal,pro"`
	RegisterUri               string        `yaml:"RegisterUri" json:"-" flag:"register-uri" tags:"portal,pro"`
	LoginUri                  string        `yaml:"-" json:"-" flag:"login-uri"`
	LoginInfo                 string        `yaml:"LoginInfo" json:"-" flag:"login-info" tags:"plus,portal,pro"`
	OIDCUri                   string        `yaml:"OIDCUri" json:"-" flag:"oidc-uri"`
	OIDCClient                string        `yaml:"OIDCClient" json:"-" flag:"oidc-client"`
	OIDCSecret                string        `yaml:"OIDCSecret" json:"-" flag:"oidc-secret"`
	OIDCScopes                string        `yaml:"OIDCScopes" json:"-" flag:"oidc-scopes"`
	OIDCPrompt                string        `yaml:"OIDCPrompt" json:"-" flag:"oidc-prompt"`
	OIDCProvider              string        `yaml:"OIDCProvider" json:"OIDCProvider" flag:"oidc-provider"`
	OIDCIcon                  string        `yaml:"OIDCIcon" json:"OIDCIcon" flag:"oidc-icon"`
	OIDCRedirect              bool          `yaml:"OIDCRedirect" json:"OIDCRedirect" flag:"oidc-redirect"`
	OIDCRegister              bool          `yaml:"OIDCRegister" json:"OIDCRegister" flag:"oidc-register"`
	OIDCLogout                bool          `yaml:"OIDCLogout" json:"OIDCLogout" flag:"oidc-logout"`
	OIDCUsername              string        `yaml:"OIDCUsername" json:"-" flag:"oidc-username"`
	OIDCGroupClaim            string        `yaml:"OIDCGroupClaim" json:"-" flag:"oidc-group-claim" tags:"portal,pro"`
	OIDCGroup                 []string      `yaml:"OIDCGroup" json:"-" flag:"oidc-group" tags:"portal,pro"`
	OIDCGroupRole             []string      `yaml:"OIDCGroupRole" json:"-" flag:"oidc-group-role" tags:"portal,pro"`
	OIDCDomain                string        `yaml:"-" json:"-" flag:"oidc-domain" tags:"portal,pro"`
	OIDCRole                  string        `yaml:"-" json:"-" flag:"oidc-role" tags:"portal,pro"`
	OIDCWebDAV                bool          `yaml:"OIDCWebDAV" json:"-" flag:"oidc-webdav"`
	DisableOIDC               bool          `yaml:"DisableOIDC" json:"DisableOIDC" flag:"disable-oidc"`
	OAuthApps                 string        `yaml:"OAuthApps" json:"-" flag:"oauth-apps"`
	SessionMaxAge             int64         `yaml:"SessionMaxAge" json:"-" flag:"session-maxage"`
	SessionTimeout            int64         `yaml:"SessionTimeout" json:"-" flag:"session-timeout"`
	SessionCache              int64         `yaml:"SessionCache" json:"-" flag:"session-cache"`
	SessionCookie             bool          `yaml:"SessionCookie" json:"-" flag:"session-cookie"`
	PreviewAccess             string        `yaml:"PreviewAccess" json:"-" flag:"preview-access"`
	DownloadToken             string        `yaml:"DownloadToken" json:"-" flag:"download-token"`
	DownloadTokenMaxAge       int64         `yaml:"DownloadTokenMaxAge" json:"-" flag:"download-token-maxage"`
	PreviewToken              string        `yaml:"PreviewToken" json:"-" flag:"preview-token"`
	LogLevel                  string        `yaml:"LogLevel" json:"-" flag:"log-level"`
	Prod                      bool          `yaml:"Prod" json:"Prod" flag:"prod"`
	Debug                     bool          `yaml:"Debug" json:"Debug" flag:"debug"`
	Trace                     bool          `yaml:"Trace" json:"Trace" flag:"trace"`
	Test                      bool          `yaml:"-" json:"Test,omitempty" flag:"test"`
	Unsafe                    bool          `yaml:"-" json:"-" flag:"unsafe"`
	Demo                      bool          `yaml:"-" json:"-" flag:"demo"`
	Sponsor                   bool          `yaml:"-" json:"-" flag:"sponsor"`
	StoragePath               string        `yaml:"StoragePath" json:"-" flag:"storage-path"`
	StorageCase               string        `yaml:"StorageCase" json:"-" flag:"storage-case"`
	StorageFree               float64       `yaml:"StorageFree" json:"-" flag:"storage-free"`
	ConfigPath                string        `yaml:"ConfigPath" json:"-" flag:"config-path"`
	OptionsYaml               string        `json:"-" yaml:"-" flag:"-"`
	DefaultsYaml              string        `json:"-" yaml:"-" flag:"defaults-yaml"`
	OriginalsPath             string        `yaml:"OriginalsPath" json:"-" flag:"originals-path"`
	OriginalsCase             string        `yaml:"OriginalsCase" json:"-" flag:"originals-case"`
	OriginalsLimit            int           `yaml:"OriginalsLimit" json:"OriginalsLimit" flag:"originals-limit"`
	ResolutionLimit           int           `yaml:"ResolutionLimit" json:"ResolutionLimit" flag:"resolution-limit"`
	UsersPath                 string        `yaml:"UsersPath" json:"-" flag:"users-path"`
	ImportPath                string        `yaml:"ImportPath" json:"-" flag:"import-path"`
	ImportDest                string        `yaml:"ImportDest" json:"-" flag:"import-dest"`
	ImportAllow               string        `yaml:"ImportAllow" json:"ImportAllow" flag:"import-allow"`
	UploadNSFW                bool          `yaml:"UploadNSFW" json:"-" flag:"upload-nsfw"`
	UploadAllow               string        `yaml:"UploadAllow" json:"-" flag:"upload-allow"`
	UploadArchives            bool          `yaml:"UploadArchives" json:"-" flag:"upload-archives"`
	UploadLimit               int           `yaml:"UploadLimit" json:"-" flag:"upload-limit"`
	UploadMaxAge              int64         `yaml:"UploadMaxAge" json:"-" flag:"upload-maxage"`
	UploadWorkers             int           `yaml:"UploadWorkers" json:"-" flag:"upload-workers"`
	CachePath                 string        `yaml:"CachePath" json:"-" flag:"cache-path"`
	TempPath                  string        `yaml:"TempPath" json:"-" flag:"temp-path"`
	AssetsPath                string        `yaml:"AssetsPath" json:"-" flag:"assets-path"`
	CustomAssetsPath          string        `yaml:"-" json:"-" flag:"custom-assets-path" tags:"plus,portal,pro"`
	CustomThemePath           string        `yaml:"-" json:"-" flag:"theme-path"`
	ModelsPath                string        `yaml:"ModelsPath" json:"-" flag:"models-path"`
	SidecarPath               string        `yaml:"SidecarPath" json:"-" flag:"sidecar-path"`
	SidecarYaml               bool          `yaml:"SidecarYaml" json:"SidecarYaml" flag:"sidecar-yaml" default:"true"`
	UsageInfo                 bool          `yaml:"UsageInfo" json:"UsageInfo" flag:"usage-info"`
	FilesQuota                uint64        `yaml:"FilesQuota" json:"-" flag:"files-quota"`
	UsersQuota                int           `yaml:"UsersQuota" json:"-" flag:"users-quota" tags:"portal,pro"`
	BackupPath                string        `yaml:"BackupPath" json:"-" flag:"backup-path"`
	BackupSchedule            string        `yaml:"BackupSchedule" json:"BackupSchedule" flag:"backup-schedule"`
	BackupRetain              int           `yaml:"BackupRetain" json:"BackupRetain" flag:"backup-retain"`
	BackupDatabase            bool          `yaml:"BackupDatabase" json:"BackupDatabase" flag:"backup-database" default:"true"`
	BackupAlbums              bool          `yaml:"BackupAlbums" json:"BackupAlbums" flag:"backup-albums" default:"true"`
	IndexWorkers              string        `yaml:"IndexWorkers" json:"IndexWorkers" flag:"index-workers"`
	IndexSchedule             string        `yaml:"IndexSchedule" json:"IndexSchedule" flag:"index-schedule"`
	WakeupInterval            time.Duration `yaml:"WakeupInterval" json:"WakeupInterval" flag:"wakeup-interval"`
	AutoIndex                 int           `yaml:"AutoIndex" json:"AutoIndex" flag:"auto-index"`
	AutoImport                int           `yaml:"AutoImport" json:"AutoImport" flag:"auto-import"`
	ReadOnly                  bool          `yaml:"ReadOnly" json:"ReadOnly" flag:"read-only"`
	Experimental              bool          `yaml:"Experimental" json:"Experimental" flag:"experimental"`
	DisableFrontend           bool          `yaml:"DisableFrontend" json:"-" flag:"disable-frontend"`
	DisableSettings           bool          `yaml:"DisableSettings" json:"-" flag:"disable-settings"`
	DisableBackups            bool          `yaml:"DisableBackups" json:"DisableBackups" flag:"disable-backups"`
	DisableRestart            bool          `yaml:"DisableRestart" json:"-" flag:"disable-restart"`
	DisableWebDAV             bool          `yaml:"DisableWebDAV" json:"DisableWebDAV" flag:"disable-webdav"`
	DisableMCP                bool          `yaml:"DisableMCP" json:"DisableMCP" flag:"disable-mcp"`
	DisablePlaces             bool          `yaml:"DisablePlaces" json:"DisablePlaces" flag:"disable-places"`
	DisableTensorFlow         bool          `yaml:"DisableTensorFlow" json:"DisableTensorFlow" flag:"disable-tensorflow"`
	DisableFaces              bool          `yaml:"DisableFaces" json:"DisableFaces" flag:"disable-faces"`
	DisableClassification     bool          `yaml:"DisableClassification" json:"DisableClassification" flag:"disable-classification"`
	DisableFFmpeg             bool          `yaml:"DisableFFmpeg" json:"DisableFFmpeg" flag:"disable-ffmpeg"`
	DisableExifTool           bool          `yaml:"DisableExifTool" json:"DisableExifTool" flag:"disable-exiftool"`
	DisableSips               bool          `yaml:"DisableSips" json:"DisableSips" flag:"disable-sips"`
	DisableDarktable          bool          `yaml:"DisableDarktable" json:"DisableDarktable" flag:"disable-darktable"`
	DisableRawTherapee        bool          `yaml:"DisableRawTherapee" json:"DisableRawTherapee" flag:"disable-rawtherapee"`
	DisableImageMagick        bool          `yaml:"DisableImageMagick" json:"DisableImageMagick" flag:"disable-imagemagick"`
	DisableHeifConvert        bool          `yaml:"DisableHeifConvert" json:"DisableHeifConvert" flag:"disable-heifconvert"`
	DisableVectors            bool          `yaml:"DisableVectors" json:"DisableVectors" flag:"disable-vectors"`
	DisableJpegXL             bool          `yaml:"DisableJpegXL" json:"DisableJpegXL" flag:"disable-jpegxl"`
	DisableRaw                bool          `yaml:"DisableRaw" json:"DisableRaw" flag:"disable-raw"`
	RawPresets                bool          `yaml:"RawPresets" json:"RawPresets" flag:"raw-presets"`
	ExifBruteForce            bool          `yaml:"ExifBruteForce" json:"ExifBruteForce" flag:"exif-bruteforce"`
	DefaultLocale             string        `yaml:"DefaultLocale" json:"DefaultLocale" flag:"default-locale"`
	DefaultTimezone           string        `yaml:"DefaultTimezone" json:"DefaultTimezone" flag:"default-timezone"`
	DefaultTheme              string        `yaml:"DefaultTheme" json:"DefaultTheme" flag:"default-theme"`
	ThemeUrl                  string        `yaml:"-" json:"-" flag:"theme-url" tags:"portal,pro"`
	PlacesLocale              string        `yaml:"PlacesLocale" json:"PlacesLocale" flag:"places-locale"`
	AppName                   string        `yaml:"AppName" json:"AppName" flag:"app-name"`
	AppMode                   string        `yaml:"AppMode" json:"AppMode" flag:"app-mode"`
	AppIcon                   string        `yaml:"AppIcon" json:"AppIcon" flag:"app-icon"`
	AppColor                  string        `yaml:"AppColor" json:"AppColor" flag:"app-color"`
	LegalInfo                 string        `yaml:"LegalInfo" json:"LegalInfo" flag:"legal-info"`
	LegalUrl                  string        `yaml:"LegalUrl" json:"LegalUrl" flag:"legal-url"`
	WallpaperUri              string        `yaml:"WallpaperUri" json:"WallpaperUri" flag:"wallpaper-uri"`
	SiteUrl                   string        `yaml:"SiteUrl" json:"SiteUrl" flag:"site-url"`
	SmtpEnabled               bool          `yaml:"SmtpEnabled" json:"SmtpEnabled" flag:"smtp-enabled"`
	SmtpHost                  string        `yaml:"SmtpHost" json:"SmtpHost" flag:"smtp-host"`
	SmtpPort                  int           `yaml:"SmtpPort" json:"SmtpPort" flag:"smtp-port"`
	SmtpUsername              string        `yaml:"SmtpUsername" json:"-" flag:"smtp-username"`
	SmtpPassword              string        `yaml:"SmtpPassword" json:"-" flag:"smtp-password"`
	SmtpFrom                  string        `yaml:"SmtpFrom" json:"SmtpFrom" flag:"smtp-from"`
	SmtpTLS                   bool          `yaml:"SmtpTLS" json:"SmtpTLS" flag:"smtp-tls"`
	FrontendUri               string        `yaml:"FrontendUri" json:"-" flag:"frontend-uri" tags:"portal,pro"`
	SiteAuthor                string        `yaml:"SiteAuthor" json:"SiteAuthor" flag:"site-author"`
	SiteName                  string        `yaml:"SiteName" json:"SiteName" flag:"site-name"`
	SiteTitle                 string        `yaml:"SiteTitle" json:"SiteTitle" flag:"site-title"`
	SiteCaption               string        `yaml:"SiteCaption" json:"SiteCaption" flag:"site-caption"`
	SiteDescription           string        `yaml:"SiteDescription" json:"SiteDescription" flag:"site-description"`
	SiteFavicon               string        `yaml:"SiteFavicon" json:"SiteFavicon" flag:"site-favicon"`
	SitePreview               string        `yaml:"SitePreview" json:"SitePreview" flag:"site-preview"`
	CdnUrl                    string        `yaml:"CdnUrl" json:"CdnUrl" flag:"cdn-url"`
	CdnVideo                  bool          `yaml:"CdnVideo" json:"CdnVideo" flag:"cdn-video"`
	CORSOrigin                string        `yaml:"CORSOrigin" json:"-" flag:"cors-origin"`
	CORSHeaders               string        `yaml:"CORSHeaders" json:"-" flag:"cors-headers"`
	CORSExpose                string        `yaml:"CORSExpose" json:"-" flag:"cors-expose"`
	CORSMethods               string        `yaml:"CORSMethods" json:"-" flag:"cors-methods"`
	ClusterDomain             string        `yaml:"ClusterDomain" json:"-" flag:"cluster-domain"`
	ClusterCIDR               string        `yaml:"ClusterCIDR" json:"-" flag:"cluster-cidr"`
	ClusterUUID               string        `yaml:"ClusterUUID" json:"-" flag:"cluster-uuid"`
	ClusterOIDC               bool          `yaml:"ClusterOIDC" json:"-" flag:"cluster-oidc"`
	ClusterOIDCIssuer         string        `yaml:"ClusterOIDCIssuer" json:"-" flag:"-"`
	ClusterAllowGroups        []string      `yaml:"ClusterAllowGroups" json:"-" flag:"cluster-allow-groups"`
	ClusterAllowGroupRoles    []string      `yaml:"ClusterAllowGroupRoles" json:"-" flag:"cluster-allow-group-roles"`
	ClusterGroupsFullView     bool          `yaml:"ClusterGroupsFullView" json:"-" flag:"cluster-groups-full-view"`
	PortalUrl                 string        `yaml:"PortalUrl" json:"-" flag:"portal-url"`
	PortalLoginUrl            string        `yaml:"PortalLoginUrl" json:"-" flag:"portal-login-url"`
	PortalProxy               bool          `yaml:"PortalProxy" json:"-" flag:"portal-proxy"`
	PortalProxyUri            string        `yaml:"PortalProxyUri" json:"-" flag:"portal-proxy-uri"`
	JoinToken                 string        `yaml:"JoinToken" json:"-" flag:"join-token"`
	NodeName                  string        `yaml:"NodeName" json:"-" flag:"node-name"`
	NodeUUID                  string        `yaml:"NodeUUID" json:"-" flag:"node-uuid"`
	NodeRole                  string        `yaml:"-" json:"-" flag:"node-role"`
	NodeClientID              string        `yaml:"NodeClientID" json:"-" flag:"node-client-id"`
	NodeClientSecret          string        `yaml:"NodeClientSecret" json:"-" flag:"node-client-secret"`
	JWKSUrl                   string        `yaml:"JWKSUrl" json:"-" flag:"jwks-url"`
	JWKSCacheTTL              int           `yaml:"JWKSCacheTTL" json:"-" flag:"jwks-cache-ttl"`
	JWTScope                  string        `yaml:"JWTScope" json:"-" flag:"jwt-scope"`
	JWTLeeway                 int           `yaml:"JWTLeeway" json:"-" flag:"jwt-leeway"`
	JWTRotateDays             int           `yaml:"JWTRotateDays" json:"-" flag:"jwt-rotate-days"`
	PortalOIDCIssuer          string        `yaml:"PortalOIDCIssuer" json:"-" flag:"portal-oidc-issuer"`
	PortalOIDCTTL             int           `yaml:"PortalOIDCTTL" json:"-" flag:"portal-oidc-ttl"`
	PortalOIDCCodeTTL         int           `yaml:"PortalOIDCCodeTTL" json:"-" flag:"portal-oidc-code-ttl"`
	PortalOIDCDefaultPolicy   string        `yaml:"PortalOIDCDefaultPolicy" json:"-" flag:"portal-oidc-default-policy"`
	AdvertiseUrl              string        `yaml:"AdvertiseUrl" json:"-" flag:"advertise-url"`
	HttpsProxy                string        `yaml:"HttpsProxy" json:"HttpsProxy" flag:"https-proxy"`
	HttpsProxyInsecure        bool          `yaml:"HttpsProxyInsecure" json:"HttpsProxyInsecure" flag:"https-proxy-insecure"`
	TrustedPlatform           string        `yaml:"TrustedPlatform" json:"-" flag:"trusted-platform"`
	TrustedProxies            []string      `yaml:"TrustedProxies" json:"-" flag:"trusted-proxy"`
	ProxyClientHeaders        []string      `yaml:"ProxyClientHeaders" json:"-" flag:"proxy-client-header"`
	ProxyProtoHeaders         []string      `yaml:"ProxyProtoHeaders" json:"-" flag:"proxy-proto-header"`
	ProxyProtoHttps           []string      `yaml:"ProxyProtoHttps" json:"-" flag:"proxy-proto-https"`
	ServicesCIDR              string        `yaml:"ServicesCIDR" json:"-" flag:"services-cidr"`
	DisableTLS                bool          `yaml:"DisableTLS" json:"DisableTLS" flag:"disable-tls"`
	DefaultTLS                bool          `yaml:"DefaultTLS" json:"DefaultTLS" flag:"default-tls"`
	TLSEmail                  string        `yaml:"TLSEmail" json:"TLSEmail" flag:"tls-email"`
	TLSCert                   string        `yaml:"TLSCert" json:"TLSCert" flag:"tls-cert"`
	TLSKey                    string        `yaml:"TLSKey" json:"TLSKey" flag:"tls-key"`
	HttpMode                  string        `yaml:"HttpMode" json:"-" flag:"http-mode"`
	HttpCompression           string        `yaml:"HttpCompression" json:"-" flag:"http-compression"`
	HttpHeaderTimeout         time.Duration `yaml:"HttpHeaderTimeout" json:"-" flag:"http-header-timeout"`
	HttpHeaderBytes           int           `yaml:"HttpHeaderBytes" json:"-" flag:"http-header-bytes"`
	HttpIdleTimeout           time.Duration `yaml:"HttpIdleTimeout" json:"-" flag:"http-idle-timeout"`
	HttpCachePublic           bool          `yaml:"HttpCachePublic" json:"HttpCachePublic" flag:"http-cache-public"`
	HttpCacheMaxAge           int           `yaml:"HttpCacheMaxAge" json:"HttpCacheMaxAge" flag:"http-cache-maxage"`
	HttpVideoMaxAge           int           `yaml:"HttpVideoMaxAge" json:"HttpVideoMaxAge" flag:"http-video-maxage"`
	HttpHost                  string        `yaml:"HttpHost" json:"-" flag:"http-host"`
	HttpPort                  int           `yaml:"HttpPort" json:"-" flag:"http-port"`
	HttpSocket                *url.URL      `yaml:"-" json:"-" flag:"-"`
	DatabaseDriver            string        `yaml:"DatabaseDriver" json:"-" flag:"database-driver"`
	DatabaseDSN               string        `yaml:"DatabaseDSN" json:"-" flag:"database-dsn"`
	DatabaseName              string        `yaml:"DatabaseName" json:"-" flag:"database-name"`
	DatabaseServer            string        `yaml:"DatabaseServer" json:"-" flag:"database-server"`
	DatabaseUser              string        `yaml:"DatabaseUser" json:"-" flag:"database-user"`
	DatabasePassword          string        `yaml:"DatabasePassword" json:"-" flag:"database-password"`
	DatabaseTimeout           int           `yaml:"DatabaseTimeout" json:"-" flag:"database-timeout"`
	DatabaseConns             int           `yaml:"DatabaseConns" json:"-" flag:"database-conns"`
	DatabaseConnsIdle         int           `yaml:"DatabaseConnsIdle" json:"-" flag:"database-conns-idle"`
	DatabaseProvisionDriver   string        `yaml:"DatabaseProvisionDriver" json:"-" flag:"database-provision-driver"`
	DatabaseProvisionPrefix   string        `yaml:"DatabaseProvisionPrefix" json:"-" flag:"database-provision-prefix"`
	DatabaseProvisionDSN      string        `yaml:"DatabaseProvisionDSN" json:"-" flag:"database-provision-dsn"`
	DatabaseProvisionProxyDSN string        `yaml:"DatabaseProvisionProxyDSN" json:"-" flag:"database-provision-proxy-dsn"`
	FFmpegBin                 string        `yaml:"FFmpegBin" json:"-" flag:"ffmpeg-bin"`
	FFmpegEncoder             string        `yaml:"FFmpegEncoder" json:"FFmpegEncoder" flag:"ffmpeg-encoder"`
	FFmpegSize                int           `yaml:"FFmpegSize" json:"FFmpegSize" flag:"ffmpeg-size"`
	FFmpegQuality             int           `yaml:"FFmpegQuality" json:"FFmpegQuality" flag:"ffmpeg-quality"`
	FFmpegBitrate             int           `yaml:"FFmpegBitrate" json:"FFmpegBitrate" flag:"ffmpeg-bitrate"`
	FFmpegFisheyeFov          int           `yaml:"FFmpegFisheyeFov" json:"FFmpegFisheyeFov" flag:"ffmpeg-fisheye-fov"`
	FFmpegPreset              string        `yaml:"FFmpegPreset" json:"FFmpegPreset" flag:"ffmpeg-preset"`
	FFmpegDevice              string        `yaml:"FFmpegDevice" json:"-" flag:"ffmpeg-device"`
	FFmpegMapVideo            string        `yaml:"FFmpegMapVideo" json:"FFmpegMapVideo" flag:"ffmpeg-map-video"`
	FFmpegMapAudio            string        `yaml:"FFmpegMapAudio" json:"FFmpegMapAudio" flag:"ffmpeg-map-audio"`
	FFmpegExclude             string        `yaml:"FFmpegExclude" json:"-" flag:"ffmpeg-exclude"`
	ConvertTimeout            int           `yaml:"ConvertTimeout" json:"-" flag:"convert-timeout"`
	TranscodeTimeout          int           `yaml:"TranscodeTimeout" json:"-" flag:"transcode-timeout"`
	ExifToolBin               string        `yaml:"ExifToolBin" json:"-" flag:"exiftool-bin"`
	SipsBin                   string        `yaml:"SipsBin" json:"-" flag:"sips-bin"`
	SipsExclude               string        `yaml:"SipsExclude" json:"-" flag:"sips-exclude"`
	DarktableBin              string        `yaml:"DarktableBin" json:"-" flag:"darktable-bin"`
	DarktableCachePath        string        `yaml:"DarktableCachePath" json:"-" flag:"darktable-cache-path"`
	DarktableConfigPath       string        `yaml:"DarktableConfigPath" json:"-" flag:"darktable-config-path"`
	DarktableExclude          string        `yaml:"DarktableExclude" json:"-" flag:"darktable-exclude"`
	RawTherapeeBin            string        `yaml:"RawTherapeeBin" json:"-" flag:"rawtherapee-bin"`
	RawTherapeeExclude        string        `yaml:"RawTherapeeExclude" json:"-" flag:"rawtherapee-exclude"`
	ImageMagickBin            string        `yaml:"ImageMagickBin" json:"-" flag:"imagemagick-bin"`
	ImageMagickExclude        string        `yaml:"ImageMagickExclude" json:"-" flag:"imagemagick-exclude"`
	HeifConvertBin            string        `yaml:"HeifConvertBin" json:"-" flag:"heifconvert-bin"`
	HeifConvertOrientation    string        `yaml:"HeifConvertOrientation" json:"-" flag:"heifconvert-orientation"`
	RsvgConvertBin            string        `yaml:"RsvgConvertBin" json:"-" flag:"rsvgconvert-bin"`
	ThumbLibrary              string        `yaml:"ThumbLibrary" json:"ThumbLibrary" flag:"thumb-library"`
	ThumbColor                string        `yaml:"ThumbColor" json:"ThumbColor" flag:"thumb-color"`
	ThumbSize                 int           `yaml:"ThumbSize" json:"ThumbSize" flag:"thumb-size"`
	ThumbSizeUncached         int           `yaml:"ThumbSizeUncached" json:"ThumbSizeUncached" flag:"thumb-size-uncached"`
	ThumbSizeFace             int           `yaml:"ThumbSizeFace" json:"ThumbSizeFace" flag:"thumb-size-face"`
	ThumbUncached             bool          `yaml:"ThumbUncached" json:"ThumbUncached" flag:"thumb-uncached"`
	JpegQuality               int           `yaml:"JpegQuality" json:"JpegQuality" flag:"jpeg-quality"`
	JpegSize                  int           `yaml:"JpegSize" json:"JpegSize" flag:"jpeg-size"`
	PngSize                   int           `yaml:"PngSize" json:"PngSize" flag:"png-size"`
	VisionYaml                string        `yaml:"VisionYaml" json:"-" flag:"vision-yaml"`
	VisionApi                 bool          `yaml:"VisionApi" json:"-" flag:"vision-api"`
	VisionUri                 string        `yaml:"VisionUri" json:"-" flag:"vision-uri"`
	VisionKey                 string        `yaml:"VisionKey" json:"-" flag:"vision-key"`
	VisionSchedule            string        `yaml:"VisionSchedule" json:"VisionSchedule" flag:"vision-schedule"`
	VisionFilter              string        `yaml:"VisionFilter" json:"VisionFilter" flag:"vision-filter"`
	OnnxProvider              string        `yaml:"OnnxProvider" json:"-" flag:"onnx-provider"`
	LabelsModel               string        `yaml:"LabelsModel" json:"-" flag:"labels-model"`
	NsfwModel                 string        `yaml:"NsfwModel" json:"-" flag:"nsfw-model"`
	DetectNSFW                bool          `yaml:"DetectNSFW" json:"DetectNSFW" flag:"detect-nsfw"`
	XMPFaces                  bool          `yaml:"XMPFaces" json:"XMPFaces" flag:"xmp-faces"`
	FaceRun                   string        `yaml:"FaceRun" json:"-" flag:"face-run"`
	FaceEngine                string        `yaml:"FaceEngine" json:"-" flag:"face-engine"`
	FaceEngineThreads         int           `yaml:"FaceEngineThreads" json:"-" flag:"face-engine-threads"`
	FaceDetector              string        `yaml:"FaceDetector" json:"-" flag:"face-detector"`
	FaceDetectorThreads       int           `yaml:"FaceDetectorThreads" json:"-" flag:"face-detector-threads"`
	FaceSize                  int           `yaml:"-" json:"-" flag:"face-size"`
	FaceSizeRetry             int           `yaml:"-" json:"-" flag:"face-size-retry"`
	FaceScore                 float64       `yaml:"-" json:"-" flag:"face-score"`
	FaceMigrateSize           int           `yaml:"-" json:"-" flag:"face-migrate-size"`
	FaceMigrateScore          float64       `yaml:"-" json:"-" flag:"face-migrate-score"`
	FaceOverlap               int           `yaml:"-" json:"-" flag:"face-overlap"`
	FaceModel                 string        `yaml:"FaceModel" json:"-" flag:"face-model"`
	FaceModelThreads          int           `yaml:"FaceModelThreads" json:"-" flag:"face-model-threads"`
	FaceClusterSize           int           `yaml:"-" json:"-" flag:"face-cluster-size"`
	FaceClusterScore          int           `yaml:"-" json:"-" flag:"face-cluster-score"`
	FaceClusterCore           int           `yaml:"-" json:"-" flag:"face-cluster-core"`
	FaceClusterCoreRetry      int           `yaml:"-" json:"-" flag:"face-cluster-core-retry"`
	FaceClusterSplitRounds    int           `yaml:"-" json:"-" flag:"face-cluster-split-rounds"`
	FaceClusterSplitShrink    float64       `yaml:"-" json:"-" flag:"face-cluster-split-shrink"`
	FaceClusterDist           float64       `yaml:"-" json:"-" flag:"face-cluster-dist"`
	FaceClusterRadius         float64       `yaml:"-" json:"-" flag:"face-cluster-radius"`
	FaceClusterPercentile     int           `yaml:"-" json:"-" flag:"face-cluster-percentile"`
	FaceMatchDist             float64       `yaml:"-" json:"-" flag:"face-match-dist"`
	FaceMatchMargin           float64       `yaml:"-" json:"-" flag:"face-match-margin"`
	FaceCollisionDist         float64       `yaml:"-" json:"-" flag:"face-collision-dist"`
	FaceEpsilonDist           float64       `yaml:"-" json:"-" flag:"face-epsilon-dist"`
	FaceRecomputeStats        bool          `yaml:"-" json:"-" flag:"face-recompute-stats"`
	PIDFilename               string        `yaml:"PIDFilename" json:"-" flag:"pid-filename"`
	LogFilename               string        `yaml:"LogFilename" json:"-" flag:"log-filename"`
	DetachServer              bool          `yaml:"DetachServer" json:"-" flag:"detach-server"`
	Deprecated                struct {
		DatabaseDsn string `yaml:"DatabaseDsn,omitempty" json:"-" flag:"-"`
	} `yaml:",inline,omitempty" json:"-" flag:"-"`
}

// NewOptions creates a new configuration entity by using two methods:
//
// 1. Load: This will initialize options from a yaml config file.
//
//  2. ApplyCliContext: Which comes after Load and overrides
//     any previous options giving an option two override file configs through the CLI.
func NewOptions(ctx *cli.Context) *Options {
	c := &Options{FaceEngine: face.EngineAuto}

	// Has context?
	if ctx == nil {
		return c
	}

	// Set app name from metadata if possible.
	if s, ok := ctx.App.Metadata["Name"]; ok {
		c.Name = fmt.Sprintf("%s", s)
	}

	// Set app about from metadata if possible.
	if s, ok := ctx.App.Metadata["About"]; ok {
		c.About = fmt.Sprintf("%s", s)
	}

	// Set app edition from metadata if possible.
	if s, ok := ctx.App.Metadata["Edition"]; ok {
		c.Edition = fmt.Sprintf("%s", s)
	}

	// Set copyright and version information.
	c.Copyright = ctx.App.Copyright
	c.Version = ctx.App.Version

	// Enable database backups and YAML exports by default.
	c.SidecarYaml = true
	c.BackupDatabase = true
	c.BackupAlbums = true

	// Initialize options with the values from the "defaults.yml" file, if it exists.
	if c.DefaultsYaml = defaultsYaml(ctx); !fs.FileExistsNotEmpty(c.DefaultsYaml) {
		log.Tracef("config: defaults file is empty or missing")
	} else if err := c.Load(c.DefaultsYaml); err != nil {
		event.SystemWarn([]string{"config", "defaults", "load %s", "%s"}, clean.Log(c.DefaultsYaml), clean.ErrorFull(err))
	}

	// Apply options specified with environment variables and command-line flags.
	if err := c.ApplyCliContext(ctx); err != nil {
		log.Errorf("config: %s", clean.Error(err))
	}

	return c
}

// expandFilenames converts path in config to absolute path
func (o *Options) expandFilenames() {
	o.ConfigPath = fs.Abs(o.ConfigPath)
	o.StoragePath = fs.Abs(o.StoragePath)
	o.UsersPath = fs.Abs(o.UsersPath)
	o.BackupPath = fs.Abs(o.BackupPath)
	o.AssetsPath = fs.Abs(o.AssetsPath)
	o.CachePath = fs.Abs(o.CachePath)
	o.OriginalsPath = fs.Abs(o.OriginalsPath)
	o.ImportPath = fs.Abs(o.ImportPath)
	o.TempPath = fs.Abs(o.TempPath)
	o.PIDFilename = fs.Abs(o.PIDFilename)
	o.LogFilename = fs.Abs(o.LogFilename)
}

// Load uses a yaml config file to initiate the configuration entity.
func (o *Options) Load(fileName string) error {
	if fileName == "" {
		return nil
	}

	if !fs.FileExists(fileName) {
		return fmt.Errorf("%s not found", fileName)
	}

	yamlConfig, err := readOptionsFile(fileName)

	if err != nil {
		return err
	}

	return yaml.Unmarshal(yamlConfig, o)
}

// ApplyCliContext uses options from the CLI to setup configuration overrides
// for the entity.
func (o *Options) ApplyCliContext(ctx *cli.Context) error {
	return ApplyCliContext(o, ctx)
}
