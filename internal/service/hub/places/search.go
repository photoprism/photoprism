//nolint:gocritic // explicit branching retained for clarity
package places

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/sirupsen/logrus"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
	httpclient "github.com/photoprism/photoprism/pkg/http/client"
)

// SearchErrorThrottle limits the error lines about failed search requests to one per interval.
var SearchErrorThrottle = &rate.Sometimes{Interval: event.RateLimitWarnInterval}

// Search finds and returns matching locations based on the specified query string, in the specified locale
// or the default places locale.
func Search(q, locale string, count int) (results SearchResults, err error) {
	q = clean.SearchString(q)

	if q == "" {
		return results, ErrMissingQuery
	}

	if count <= 0 {
		count = 10
	} else if count > 50 {
		count = 50
	}

	// Remember start time.
	start := time.Now()

	// Generate query parameter string.
	values := url.Values{"q": {q}, "count": {strconv.Itoa(count)}}
	params := values.Encode()

	// Get request locale.
	locale = Locale(locale)

	// Create cache key based on query parameters.
	cacheKey := fmt.Sprintf("search:%s:%s", params, locale)

	// Are location results cached?
	if hit, ok := searchCache.Get(cacheKey); ok {
		log.Tracef("places: cache hit for %s [%s]", cacheKey, time.Since(start))
		cached := hit.(SearchResults)
		return cached, nil
	}

	var r *http.Response
	var reqUrl string

	// Query the specified places service URLs.
	for _, serviceUrl := range SearchServiceUrls {
		reqUrl = fmt.Sprintf("%s?%s", serviceUrl, params)
		if r, err = GetRequest(reqUrl, locale); err == nil {
			break
		}
	}

	// Failed?
	if err != nil {
		logSearchError("places: search request to %s failed (%s)", serviceHost(reqUrl), safeError(err))
		return results, err
	} else if r == nil {
		err = fmt.Errorf("search request could not be performed")
		return results, err
	}

	defer httpclient.DrainAndClose(r)

	// The service answers a query without matches with 404 Not Found and an empty list.
	if r.StatusCode >= 300 && r.StatusCode != http.StatusNotFound {
		logSearchError("places: search request to %s failed with code %d", serviceHost(reqUrl), r.StatusCode)
		err = fmt.Errorf("search request failed with code %d", r.StatusCode)
		return results, err
	}

	// Decode JSON response body.
	err = json.NewDecoder(r.Body).Decode(&results)

	if err != nil {
		logSearchError("places: %s (decode search results)", err.Error())
		return results, err
	}

	if results == nil {
		results = SearchResults{}
	}

	searchCache.SetDefault(cacheKey, results)
	log.Tracef("places: cached %s [%s]", clean.Log(cacheKey), time.Since(start))

	return results, nil
}

// logSearchError logs a failed search request as an error at most once per interval and at debug level otherwise.
func logSearchError(format string, args ...any) {
	log.Logf(event.SometimesLevel(SearchErrorThrottle, logrus.ErrorLevel), format, args...)
}
