package clean

import "strings"

// Country returns the country code in lower case and without control characters.
func Country(code string) string {
	return strings.ToLower(StripControl(code))
}
