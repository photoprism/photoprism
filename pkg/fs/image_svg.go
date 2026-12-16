package fs

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// svgHeadBytes is how much of an SVG file is read to find the attributes of its root element.
const svgHeadBytes = 64 * KB

var (
	// svgNumber matches a CSS number, which is what rsvg-convert accepts in lengths and the viewBox.
	svgNumber = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d+)?|\.\d+)(?:[eE][+-]?\d+)?$`)
	// svgUnits maps length units to CSS pixels at 96 dpi, as rsvg-convert renders them by default.
	svgUnits = map[string]float64{"": 1, "px": 1, "pt": 96.0 / 72, "pc": 16, "mm": 96 / 25.4, "cm": 96 / 2.54, "in": 96}
)

// SvgSize returns the size in pixels at which an SVG file is rendered by default, from the width and height
// of its root element, or its viewBox for a size that is missing or relative, and false if it cannot be read
// for certain, e.g. if the file is compressed, declares entities, or uses other units.
func SvgSize(reader io.Reader) (width, height float64, ok bool) {
	head, err := io.ReadAll(io.LimitReader(reader, svgHeadBytes))

	// Compressed files are decompressed by the renderer.
	if err != nil && len(head) == 0 || bytes.HasPrefix(head, []byte{0x1F, 0x8B}) {
		return 0, 0, false
	}

	decoder := xml.NewDecoder(bytes.NewReader(head))
	decoder.Strict = true

	var root xml.StartElement

	for {
		token, tokenErr := decoder.Token()

		if tokenErr != nil {
			return 0, 0, false
		}

		switch t := token.(type) {
		case xml.Directive:
			// Entities could change the attribute values that are read here.
			if bytes.Contains(t, []byte("[")) {
				return 0, 0, false
			}

			continue
		case xml.StartElement:
			root = t
		default:
			continue
		}

		break
	}

	if root.Name.Local != "svg" {
		return 0, 0, false
	}

	attrs := make(map[string]string)

	for _, a := range root.Attr {
		if a.Name.Space != "" {
			continue
		} else if _, found := attrs[a.Name.Local]; found {
			return 0, 0, false
		}

		attrs[a.Name.Local] = a.Value
	}

	width, widthOk := svgLength(attrs["width"])
	height, heightOk := svgLength(attrs["height"])

	if widthOk && heightOk {
		return width, height, true
	}

	// A missing or relative size is taken from the viewBox.
	box := strings.FieldsFunc(attrs["viewBox"], func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r' })

	if len(box) != 4 || !svgRelative(attrs["width"]) || !svgRelative(attrs["height"]) {
		return 0, 0, false
	}

	boxWidth, widthOk := svgFloat(box[2])
	boxHeight, heightOk := svgFloat(box[3])

	if !widthOk || !heightOk || boxWidth <= 0 || boxHeight <= 0 {
		return 0, 0, false
	}

	return boxWidth, boxHeight, true
}

// svgRelative reports whether an SVG length is missing or a percentage, so that the viewBox sets the size.
func svgRelative(s string) bool {
	s = strings.TrimSpace(s)

	if s == "" {
		return true
	} else if v, ok := svgFloat(strings.TrimSuffix(s, "%")); ok && v > 0 && strings.HasSuffix(s, "%") {
		return true
	}

	return false
}

// svgFloat parses a CSS number.
func svgFloat(s string) (float64, bool) {
	if !svgNumber.MatchString(s) {
		return 0, false
	}

	v, err := strconv.ParseFloat(s, 64)

	return v, err == nil
}

// svgLength returns an absolute SVG length in pixels, and false if it is missing, relative or invalid.
func svgLength(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	end := len(s)

	for end > 0 && (s[end-1] >= 'a' && s[end-1] <= 'z' || s[end-1] >= 'A' && s[end-1] <= 'Z') {
		end--
	}

	factor, known := svgUnits[strings.ToLower(s[end:])]

	if !known || end == 0 {
		return 0, false
	}

	v, ok := svgFloat(s[:end])

	if !ok || v <= 0 {
		return 0, false
	}

	return v * factor, true
}
