package meta

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antchfx/xmlquery"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/fs"
)

// parseXMPString parses an in-memory XMP string and returns the root
// xmlquery node. Test helper that keeps focused unit tests free of
// temp-file plumbing.
func parseXMPString(t *testing.T, xmp string) *xmlquery.Node {
	t.Helper()
	n, err := xmlquery.Parse(strings.NewReader(xmp))
	if err != nil {
		t.Fatalf("parseXMPString: %v", err)
	}
	return n
}

// loadXmp loads an XMP fixture from path and returns the populated
// XmpDocument; t.Fatal on error. Used by accessor tests that exercise
// the full Load → parse → DOM pipeline.
func loadXmp(t *testing.T, path string) *XmpDocument {
	t.Helper()
	var doc XmpDocument
	if err := doc.Load(path); err != nil {
		t.Fatalf("load %s: %v", path, err)
	}
	return &doc
}

// loadXmpString writes body to a temp file in t.TempDir(), loads it
// through Load, and returns the populated XmpDocument. Avoids
// inline-fixture boilerplate in tests that synthesize XMP on the fly.
func loadXmpString(t *testing.T, body string) *XmpDocument {
	t.Helper()
	tmp := filepath.Join(t.TempDir(), "synthetic.xmp")
	if err := os.WriteFile(tmp, []byte(body), fs.ModeFile); err != nil {
		t.Fatalf("write temp xmp: %v", err)
	}
	return loadXmp(t, tmp)
}

func TestCheckXmpNodes(t *testing.T) {
	// nested returns n nested elements.
	nested := func(n int) string {
		return strings.Repeat("<a>", n) + strings.Repeat("</a>", n)
	}
	// run returns a root with a child element followed by the given nodes.
	run := func(nodes string) string {
		return `<?xml version="1.0"?><a><b/>` + nodes + `</a>`
	}
	// procInst returns a processing instruction with n attributes.
	procInst := func(n int) string {
		return "<?p " + strings.Repeat(`k="v" `, n) + "?>"
	}

	t.Run("FlatRoot", func(t *testing.T) {
		assert.NoError(t, checkXmpNodes([]byte(`<?xml version="1.0"?><a/>`)))
	})
	t.Run("DepthAtLimit", func(t *testing.T) {
		assert.NoError(t, checkXmpNodes([]byte(nested(xmpMaxDepth))))
	})
	t.Run("DepthExceedsLimit", func(t *testing.T) {
		assert.ErrorIs(t, checkXmpNodes([]byte(nested(xmpMaxDepth+1))), ErrXmpTooDeep)
	})
	t.Run("DepthIgnoresSiblingsTextAndComments", func(t *testing.T) {
		body := "<a>" + strings.Repeat("<b/>text<!-- c -->", 3) + nested(xmpMaxDepth-1) + "</a>"
		assert.NoError(t, checkXmpNodes([]byte(body)))
	})
	t.Run("RunAtLimit", func(t *testing.T) {
		assert.NoError(t, checkXmpNodes([]byte(run(strings.Repeat("<!---->", xmpMaxNodeRun)))))
	})
	t.Run("CommentsExceedLimit", func(t *testing.T) {
		assert.ErrorIs(t, checkXmpNodes([]byte(run(strings.Repeat("<!---->", xmpMaxNodeRun+1)))), ErrXmpTooManyNodes)
	})
	t.Run("DirectivesExceedLimit", func(t *testing.T) {
		assert.ErrorIs(t, checkXmpNodes([]byte(run(strings.Repeat("<!x>", xmpMaxNodeRun+1)))), ErrXmpTooManyNodes)
	})
	t.Run("TextAndCDataExceedLimit", func(t *testing.T) {
		nodes := strings.Repeat("a<![CDATA[b]]>", xmpMaxNodeRun/2) + "a"
		assert.ErrorIs(t, checkXmpNodes([]byte(run(nodes))), ErrXmpTooManyNodes)
	})
	t.Run("DocumentLevelExceedsLimit", func(t *testing.T) {
		body := strings.Repeat("<!---->", xmpMaxNodeRun+1) + "<a/>"
		assert.ErrorIs(t, checkXmpNodes([]byte(body)), ErrXmpTooManyNodes)
	})
	t.Run("ElementStartsNewRun", func(t *testing.T) {
		nodes := strings.Repeat("<!---->", xmpMaxNodeRun) + "<c/>" + strings.Repeat("<!---->", xmpMaxNodeRun)
		assert.NoError(t, checkXmpNodes([]byte(run(nodes))))
	})
	t.Run("ProcInstStartsNewRun", func(t *testing.T) {
		nodes := strings.Repeat("<!---->", xmpMaxNodeRun) + "<?p?>" + strings.Repeat("<!---->", xmpMaxNodeRun)
		assert.NoError(t, checkXmpNodes([]byte(run(nodes))))
	})
	t.Run("ChildRunCountsSeparately", func(t *testing.T) {
		half := strings.Repeat("<!---->", xmpMaxNodeRun/2)
		nodes := half + "<c>" + strings.Repeat("<!---->", xmpMaxNodeRun) + "</c>" + half + half
		assert.NoError(t, checkXmpNodes([]byte(run(nodes))))
	})
	t.Run("ProcInstAtLimit", func(t *testing.T) {
		assert.NoError(t, checkXmpNodes([]byte(procInst(xmpMaxProcInstAttrs)+"<a/>")))
	})
	t.Run("ProcInstExceedsLimit", func(t *testing.T) {
		assert.ErrorIs(t, checkXmpNodes([]byte(procInst(xmpMaxProcInstAttrs+1)+"<a/>")), ErrXmpTooManyNodes)
	})
	t.Run("NamespaceAtLimit", func(t *testing.T) {
		ns := strings.Repeat("a", xmpMaxNamespaceLen)
		assert.NoError(t, checkXmpNodes([]byte(`<a xmlns="`+ns+`"><b xmlns:n="`+ns+`"/></a>`)))
	})
	t.Run("DefaultNamespaceExceedsLimit", func(t *testing.T) {
		ns := strings.Repeat("a", xmpMaxNamespaceLen+1)
		assert.ErrorIs(t, checkXmpNodes([]byte(`<a xmlns="`+ns+`"/>`)), ErrXmpTooManyNodes)
	})
	t.Run("PrefixedNamespaceExceedsLimit", func(t *testing.T) {
		ns := strings.Repeat("a", xmpMaxNamespaceLen+1)
		assert.ErrorIs(t, checkXmpNodes([]byte(`<a><b xmlns:n="`+ns+`"/></a>`)), ErrXmpTooManyNodes)
	})
	t.Run("PrefixAtLimit", func(t *testing.T) {
		assert.NoError(t, checkXmpNodes([]byte(`<a xmlns:`+strings.Repeat("p", xmpMaxPrefixLen)+`="u"/>`)))
	})
	t.Run("PrefixExceedsLimit", func(t *testing.T) {
		body := `<a xmlns="u" xmlns:` + strings.Repeat("p", xmpMaxPrefixLen+1) + `="u"><a/></a>`
		assert.ErrorIs(t, checkXmpNodes([]byte(body)), ErrXmpTooManyNodes)
	})
	t.Run("NamespaceBoundToXmlns", func(t *testing.T) {
		assert.ErrorIs(t, checkXmpNodes([]byte(`<a xmlns="u" xmlns:q="xmlns" q:p="u"><a/></a>`)), ErrXmpTooManyNodes)
		assert.ErrorIs(t, checkXmpNodes([]byte(`<a xmlns="xmlns"/>`)), ErrXmpTooManyNodes)
		assert.ErrorIs(t, checkXmpNodes([]byte(`<a n:xmlns="xmlns"/>`)), ErrXmpTooManyNodes)
	})
	t.Run("PrefixedDefaultNamespaceExceedsLimit", func(t *testing.T) {
		ns := strings.Repeat("a", xmpMaxNamespaceLen+1)
		assert.ErrorIs(t, checkXmpNodes([]byte(`<a n:xmlns="`+ns+`"/>`)), ErrXmpTooManyNodes)
	})
	t.Run("LongAttributeName", func(t *testing.T) {
		assert.NoError(t, checkXmpNodes([]byte(`<a xmlns:n="u" n:`+strings.Repeat("p", 2*xmpMaxPrefixLen)+`="v"/>`)))
	})
	t.Run("LongAttributeValue", func(t *testing.T) {
		assert.NoError(t, checkXmpNodes([]byte(`<a n="`+strings.Repeat("a", 2*xmpMaxNamespaceLen)+`"/>`)))
	})
	t.Run("NoDeclaration", func(t *testing.T) {
		assert.NoError(t, checkXmpNodes([]byte("<a>Caf\u00e9</a>")))
	})
	t.Run("AcceptedEncodings", func(t *testing.T) {
		for _, label := range []string{"UTF-8", "utf-8", "utf8", "US-ASCII", "us-ascii", "ascii", "UTF-8 ", " ascii"} {
			body := `<?xml version="1.0" encoding="` + label + `"?><a>Caf` + "\u00e9" + `</a>`
			assert.NoError(t, checkXmpNodes([]byte(body)), label)
		}
	})
	t.Run("ByteOrderMarkAndWhitespace", func(t *testing.T) {
		assert.NoError(t, checkXmpNodes([]byte("\ufeff \n<?xml version=\"1.0\" encoding=\"UTF-8\"?><a/>")))
	})
	t.Run("RefusedEncodings", func(t *testing.T) {
		for _, label := range []string{"ISO-8859-1", "latin1", "windows-1252", "UTF-16", "Shift_JIS"} {
			body := `<?xml version="1.0" encoding="` + label + `"?><a>Caf` + "\xe9" + `</a>`
			assert.ErrorIs(t, checkXmpNodes([]byte(body)), ErrXmpDeclaration, label)
		}
	})
	t.Run("RefusedEncodingWithSpaces", func(t *testing.T) {
		for _, decl := range []string{`<?xml version="1.0" encoding = "latin1"?>`, `<?xml version='1.0' encoding= 'ISO-8859-1'?>`, `<?xml version="1.0" encoding=""?>`, `<?xml version="1.0" encoding=''?>`} {
			assert.ErrorIs(t, checkXmpNodes([]byte(decl+"<a/>")), ErrXmpDeclaration, decl)
		}
		assert.NoError(t, checkXmpNodes([]byte(`<?xml version="1.0" encoding = "UTF-8"?><a/>`)))
	})
	t.Run("DeclarationsAtLimit", func(t *testing.T) {
		decl := `<?xml version="1.0" encoding="ascii"?>`
		assert.NoError(t, checkXmpNodes([]byte(strings.Repeat(decl, xmpMaxDeclarations)+"<a/>")))
	})
	t.Run("DeclarationsExceedLimit", func(t *testing.T) {
		for _, decl := range []string{`<?xml version="1.0" encoding="ascii"?>`, `<?xml version="1.0" encoding="UTF-8"?>`, `<?XML version="1.0"?>`} {
			assert.ErrorIs(t, checkXmpNodes([]byte(strings.Repeat(decl, xmpMaxDeclarations+1)+"<a/>")), ErrXmpTooManyNodes, decl)
			assert.ErrorIs(t, checkXmpNodes([]byte("<a>"+strings.Repeat(decl, xmpMaxDeclarations+1)+"</a>")), ErrXmpTooManyNodes, decl)
		}
	})
	t.Run("AcceptedDeclarationAnywhere", func(t *testing.T) {
		for _, body := range []string{
			`<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>` + "\n" + `<?xml version="1.0" encoding="UTF-8"?><a/>`,
			`<a><?xml version="1.0" encoding="UTF-8"?></a>`,
			`<?xml version="1.0" encoding="UTF-8"?><?xml version="1.0" encoding="utf8"?><a/>`,
			`<!-- c --><?xml version="1.0"?><a/>`,
			`<a/><?XML version="1.0" encoding="ascii"?>`,
		} {
			assert.NoError(t, checkXmpNodes([]byte(body)), body)
		}
	})
	t.Run("RefusedDeclarationAnywhere", func(t *testing.T) {
		for body, label := range map[string]string{
			`<?xml version="1.0" encoding="UTF-8"?><a/><?xml version="1.0" encoding="ISO-8859-1"?>`: "ISO-8859-1",
			`<a><?xml version="1.0" encoding="latin1"?></a>`:                                        "latin1",
			`<?xpacket begin=""?><?xml version="1.0" encoding="windows-1252"?><a/>`:                 "windows-1252",
			`<?xml version="1.0" encoding="utf8"?><?xml version="1.0" encoding="Shift_JIS"?><a/>`:   "Shift_JIS",
		} {
			err := checkXmpNodes([]byte(body))
			assert.ErrorIs(t, err, ErrXmpDeclaration, body)
			var encErr *XmpEncodingError
			if assert.ErrorAs(t, err, &encErr, body) {
				assert.Equal(t, label, encErr.Label)
			}
		}
	})
	t.Run("StrayEndTag", func(t *testing.T) {
		assert.NotPanics(t, func() { assert.NoError(t, checkXmpNodes([]byte("</x><a/>"))) })
	})
	t.Run("SyntaxError", func(t *testing.T) {
		err := checkXmpNodes([]byte(`<a><b></a`))
		assert.Error(t, err)
		assert.NotErrorIs(t, err, ErrXmpTooManyNodes)
	})
}

func TestXmpEncodingAccepted(t *testing.T) {
	t.Run("Accepted", func(t *testing.T) {
		for _, label := range []string{"UTF-8", "utf8", "US-ASCII", "ascii", " UTF-8 "} {
			assert.True(t, xmpEncodingAccepted(label), label)
		}
	})
	t.Run("Refused", func(t *testing.T) {
		for _, label := range []string{"", "latin1", "ISO-8859-1", "UTF-16", "unicode-1-1-utf-8"} {
			assert.False(t, xmpEncodingAccepted(label), label)
		}
	})
}

func TestXmpCharsetReader(t *testing.T) {
	t.Run("Accepted", func(t *testing.T) {
		input := strings.NewReader("<a/>")
		reader, err := xmpCharsetReader("us-ascii", input)
		assert.NoError(t, err)
		assert.Same(t, input, reader)
	})
	t.Run("Refused", func(t *testing.T) {
		reader, err := xmpCharsetReader("latin1", strings.NewReader("<a/>"))
		assert.ErrorIs(t, err, ErrXmpDeclaration)
		assert.EqualError(t, err, "unsupported encoding latin1")
		assert.Nil(t, reader)
	})
}

func TestXmpEncodingError(t *testing.T) {
	t.Run("Error", func(t *testing.T) {
		assert.EqualError(t, &XmpEncodingError{Label: "ISO-8859-1"}, "unsupported encoding ISO-8859-1")
	})
	t.Run("Sanitized", func(t *testing.T) {
		err := &XmpEncodingError{Label: "latin1\x1b[31m"}
		assert.NotContains(t, err.Error(), "\x1b")
	})
	t.Run("Shortened", func(t *testing.T) {
		err := &XmpEncodingError{Label: strings.Repeat("x", 1000)}
		assert.LessOrEqual(t, len(err.Error()), len("unsupported encoding ")+64)
	})
	t.Run("Is", func(t *testing.T) {
		assert.ErrorIs(t, fmt.Errorf("wrapped: %w", &XmpEncodingError{Label: "latin1"}), ErrXmpDeclaration)
	})
}

func TestMustCompile(t *testing.T) {
	t.Run("ValidExpression", func(t *testing.T) {
		expr := mustCompile("//dc:title")
		assert.NotNil(t, expr)
	})
	t.Run("PanicsOnGarbage", func(t *testing.T) {
		assert.Panics(t, func() {
			mustCompile("not [[ valid")
		})
	})
	t.Run("PanicsOnUnknownPrefix", func(t *testing.T) {
		assert.Panics(t, func() {
			mustCompile("//bogus:Element")
		})
	})
}

func TestElemOrAttr(t *testing.T) {
	// parse returns a document with the given rdf:Description elements.
	parse := func(descriptions string) *xmlquery.Node {
		return parseXMPString(t, `<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"
   xmlns:aux="http://ns.adobe.com/exif/1.0/aux/" xmlns:tiff="http://ns.adobe.com/tiff/1.0/">`+descriptions+`</rdf:RDF>
</x:xmpmeta>`)
	}

	t.Run("Element", func(t *testing.T) {
		doc := parse(`<rdf:Description><tiff:Make>Element</tiff:Make></rdf:Description>`)
		assert.Equal(t, "Element", elemOrAttr("tiff:Make").firstNonEmpty(doc))
	})
	t.Run("Attribute", func(t *testing.T) {
		doc := parse(`<rdf:Description tiff:Make="Attribute"/>`)
		assert.Equal(t, "Attribute", elemOrAttr("tiff:Make").firstNonEmpty(doc))
	})
	t.Run("ElementWinsOverAttribute", func(t *testing.T) {
		doc := parse(`<rdf:Description tiff:Make="Attribute"><tiff:Make>Element</tiff:Make></rdf:Description>`)
		assert.Equal(t, "Element", elemOrAttr("tiff:Make").firstNonEmpty(doc))
	})
	t.Run("ElementWinsInLaterDescription", func(t *testing.T) {
		doc := parse(`<rdf:Description tiff:Make="Attribute"/><rdf:Description><tiff:Make>Element</tiff:Make></rdf:Description>`)
		assert.Equal(t, "Element", elemOrAttr("tiff:Make").firstNonEmpty(doc))
	})
	t.Run("EmptyAttribute", func(t *testing.T) {
		doc := parse(`<rdf:Description tiff:Make=""><tiff:Make>Element</tiff:Make></rdf:Description>`)
		assert.Equal(t, "Element", elemOrAttr("tiff:Make").firstNonEmpty(doc))
	})
	t.Run("EmptyElement", func(t *testing.T) {
		doc := parse(`<rdf:Description tiff:Make="Attribute"><tiff:Make/></rdf:Description>`)
		assert.Equal(t, "Attribute", elemOrAttr("tiff:Make").firstNonEmpty(doc))
	})
	t.Run("PropertyOrder", func(t *testing.T) {
		doc := parse(`<rdf:Description aux:Lens="First"><aux:LensID>Second</aux:LensID></rdf:Description>`)
		assert.Equal(t, "First", elemOrAttr("aux:Lens", "aux:LensID").firstNonEmpty(doc))
	})
	t.Run("NoMatch", func(t *testing.T) {
		assert.Equal(t, "", elemOrAttr("tiff:Model").firstNonEmpty(parse(`<rdf:Description tiff:Make="Attribute"/>`)))
	})
	t.Run("PanicsOnUnknownPrefix", func(t *testing.T) {
		assert.Panics(t, func() { elemOrAttr("bogus:Element") })
	})
}

func TestPlainText(t *testing.T) {
	// load returns a document with the given dc:title elements.
	load := func(titles string) *XmpDocument {
		return loadXmpString(t, `<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns:dc="http://purl.org/dc/elements/1.1/">`+
			`<rdf:Description>`+titles+`</rdf:Description></rdf:RDF>`)
	}

	t.Run("Success", func(t *testing.T) {
		doc := load(`<dc:title><rdf:Alt><rdf:li>Alt</rdf:li></rdf:Alt></dc:title><dc:title>Plain</dc:title>`)
		assert.Equal(t, []string{"Plain"}, queryAll(doc.doc, plainText("dc:title")))
	})
	t.Run("NoMatch", func(t *testing.T) {
		doc := load(`<dc:title><rdf:Alt><rdf:li>Alt</rdf:li></rdf:Alt></dc:title>`)
		assert.Empty(t, queryAll(doc.doc, plainText("dc:title")))
	})
	t.Run("DocumentOrder", func(t *testing.T) {
		doc := load(`<dc:subject><rdf:Bag><rdf:li><dc:title>Nested</dc:title></rdf:li></rdf:Bag></dc:subject><dc:title>Last</dc:title>`)
		assert.Equal(t, []string{"Nested", "Last"}, queryAll(doc.doc, plainText("dc:title")))
		assert.Equal(t, "Nested", doc.Title())
	})
	t.Run("StopsAtFirstMatch", func(t *testing.T) {
		expr := plainText("dc:title")
		allocs := func(n int) float64 {
			doc := load(strings.Repeat("<dc:title>Plain</dc:title>", n))
			return testing.AllocsPerRun(5, func() { xmlquery.QuerySelector(doc.doc, expr) })
		}
		assert.InDelta(t, allocs(1), allocs(50), 10)
	})
	t.Run("PanicsOnUnknownPrefix", func(t *testing.T) {
		assert.Panics(t, func() { plainText("bogus:Element") })
	})
}

func TestXmpPropertyOrder(t *testing.T) {
	chains := map[string]struct {
		chain  chainXPath
		qnames []string
	}{
		"Software":     {xmpSoftwareChain, []string{"xmp:CreatorTool", "tiff:Software"}},
		"DocumentID":   {xmpDocumentIDChain, []string{"xmpMM:OriginalDocumentID", "xmpMM:DocumentID", "dc:identifier"}},
		"LensModel":    {xmpLensModelChain, []string{"exifEX:LensModel", "aux:Lens", "aux:LensID"}},
		"TakenAt":      {xmpTakenAtChain, []string{"photoshop:DateCreated", "exif:DateTimeOriginal", "xmp:CreateDate"}},
		"TimeOffset":   {xmpTimeOffsetChain, []string{"exif:OffsetTimeOriginal", "exif:OffsetTime", "exif:OffsetTimeDigitized"}},
		"CreatedAt":    {xmpCreatedAtChain, []string{"xmp:CreateDate", "xmpDM:CreationDate"}},
		"CameraSerial": {xmpCameraSerialChain, []string{"exifEX:BodySerialNumber", "aux:SerialNumber"}},
		"FocalLength":  {xmpFocalLengthChain, []string{"exif:FocalLengthIn35mmFilm", "exif:FocalLength"}},
	}

	for name, tc := range chains {
		t.Run(name, func(t *testing.T) {
			// Properties are written in reverse, so document order never yields the expected value.
			for first := range tc.qnames {
				var ns, elements strings.Builder
				for prefix, uri := range xmpNamespaces {
					if prefix != "xml" {
						ns.WriteString(` xmlns:` + prefix + `="` + uri + `"`)
					}
				}
				for i := len(tc.qnames) - 1; i >= first; i-- {
					elements.WriteString("<" + tc.qnames[i] + ">" + tc.qnames[i] + "</" + tc.qnames[i] + ">")
				}
				doc := parseXMPString(t, `<rdf:RDF`+ns.String()+`><rdf:Description>`+elements.String()+`</rdf:Description></rdf:RDF>`)
				assert.Equal(t, tc.qnames[first], tc.chain.firstNonEmpty(doc))
			}
		})
	}
}

func TestXmpDocument_RegionDimensions(t *testing.T) {
	// load returns a document whose region canvas is declared in both namespaces.
	load := func(attrs, children string) *XmpDocument {
		return loadXmpString(t, `<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"
   xmlns:mwg-rs="http://www.metadataworkinggroup.com/schemas/regions/"
   xmlns:acdsee-rs="http://ns.acdsee.com/regions/"
   xmlns:d="http://ns.adobe.com/xap/1.0/sType/Dimensions#"><rdf:Description>
  <mwg-rs:AppliedToDimensions `+attrs+`>`+children+`</mwg-rs:AppliedToDimensions>
  <acdsee-rs:AppliedToDimensions `+attrs+`>`+children+`</acdsee-rs:AppliedToDimensions>
 </rdf:Description></rdf:RDF>
</x:xmpmeta>`)
	}

	// check asserts the canvas size of both region schemas.
	check := func(t *testing.T, doc *XmpDocument, width, height int) {
		t.Helper()
		w, h := doc.appliedDimensions()
		assert.Equal(t, []int{width, height}, []int{w, h})
		w, h = doc.acdAppliedDimensions()
		assert.Equal(t, []int{width, height}, []int{w, h})
	}

	t.Run("Attributes", func(t *testing.T) {
		check(t, load(`d:w="4000" d:h="3000"`, ""), 4000, 3000)
	})
	t.Run("Elements", func(t *testing.T) {
		check(t, load("", `<d:w>4000</d:w><d:h>3000</d:h>`), 4000, 3000)
	})
	t.Run("ElementsWinOverAttributes", func(t *testing.T) {
		check(t, load(`d:w="40" d:h="30"`, `<d:w>4000</d:w><d:h>3000</d:h>`), 4000, 3000)
	})
	t.Run("EmptyAttributes", func(t *testing.T) {
		check(t, load(`d:w="" d:h=""`, `<d:w>4000</d:w><d:h>3000</d:h>`), 4000, 3000)
	})
	t.Run("Invalid", func(t *testing.T) {
		check(t, load(`d:w="wide" d:h=""`, ""), 0, 0)
	})
	t.Run("NotLoaded", func(t *testing.T) {
		check(t, &XmpDocument{}, 0, 0)
	})
}

func TestChainXPath_FirstNonEmpty(t *testing.T) {
	doc := parseXMPString(t, `
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:dc="http://purl.org/dc/elements/1.1/"
    xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/">
   <dc:title>
    <rdf:Alt>
     <rdf:li xml:lang="x-default">From dc:title</rdf:li>
    </rdf:Alt>
   </dc:title>
   <photoshop:Headline>From Headline</photoshop:Headline>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)

	t.Run("FirstLinkWins", func(t *testing.T) {
		// First link in chain matches and returns its value.
		c := chainXPath{
			mustCompile("//dc:title/rdf:Alt/rdf:li[@xml:lang='x-default']"),
			mustCompile("//photoshop:Headline"),
		}
		assert.Equal(t, "From dc:title", c.firstNonEmpty(doc))
	})
	t.Run("FallsThroughOnNoMatch", func(t *testing.T) {
		// First link does not match, second link wins.
		c := chainXPath{
			mustCompile("//dc:nonexistent"),
			mustCompile("//photoshop:Headline"),
		}
		assert.Equal(t, "From Headline", c.firstNonEmpty(doc))
	})
	t.Run("ReturnsEmptyWhenNoLinkMatches", func(t *testing.T) {
		c := chainXPath{
			mustCompile("//dc:nonexistent"),
			mustCompile("//tiff:Make"),
		}
		assert.Equal(t, "", c.firstNonEmpty(doc))
	})
	t.Run("HandlesNilRoot", func(t *testing.T) {
		c := chainXPath{mustCompile("//dc:title")}
		assert.Equal(t, "", c.firstNonEmpty(nil))
	})
	t.Run("HandlesEmptyChain", func(t *testing.T) {
		c := chainXPath{}
		assert.Equal(t, "", c.firstNonEmpty(doc))
	})
}

func TestQueryAll(t *testing.T) {
	doc := parseXMPString(t, `
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:dc="http://purl.org/dc/elements/1.1/">
   <dc:subject>
    <rdf:Bag>
     <rdf:li>One</rdf:li>
     <rdf:li>Two</rdf:li>
     <rdf:li>  </rdf:li>
     <rdf:li>Three</rdf:li>
    </rdf:Bag>
   </dc:subject>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)

	t.Run("ReturnsAllMatches", func(t *testing.T) {
		got := queryAll(doc, mustCompile("//dc:subject/rdf:Bag/rdf:li"))
		assert.Equal(t, []string{"One", "Two", "Three"}, got)
	})
	t.Run("DropsEmptyTrimmedMatches", func(t *testing.T) {
		// The third <rdf:li> contains only whitespace and is dropped.
		got := queryAll(doc, mustCompile("//dc:subject/rdf:Bag/rdf:li"))
		assert.NotContains(t, got, "")
		assert.Len(t, got, 3)
	})
	t.Run("ReturnsNilForNilRoot", func(t *testing.T) {
		assert.Nil(t, queryAll(nil, mustCompile("//dc:subject")))
	})
	t.Run("ReturnsNilForNilExpression", func(t *testing.T) {
		assert.Nil(t, queryAll(doc, nil))
	})
	t.Run("EmptyMatchSetReturnsEmptySlice", func(t *testing.T) {
		got := queryAll(doc, mustCompile("//dc:nonexistent"))
		assert.Empty(t, got)
	})
}

func TestXmpDocument_Load(t *testing.T) {
	t.Run("MissingFile", func(t *testing.T) {
		var doc XmpDocument
		err := doc.Load("testdata/does-not-exist.xmp")
		assert.Error(t, err)
	})
	t.Run("MalformedXML", func(t *testing.T) {
		// Write a malformed XMP to a temp file and assert Load surfaces
		// the parse error rather than silently succeeding.
		tmp := filepath.Join(t.TempDir(), "broken.xmp")
		if err := writeFile(t, tmp, "<?xml version=\"1.0\"?><a><b></a>"); err != nil {
			t.Fatal(err)
		}
		var doc XmpDocument
		err := doc.Load(tmp)
		assert.Error(t, err)
	})
	t.Run("WellFormedSidecar", func(t *testing.T) {
		doc := loadXmp(t, "testdata/photoshop.xmp")
		assert.NotNil(t, doc.doc)
	})
}

// writeFile writes content to path with mode fs.ModeFile. Returns the
// underlying error so tests can assert on it.
func writeFile(t *testing.T, path, content string) error {
	t.Helper()
	return os.WriteFile(path, []byte(content), fs.ModeFile)
}

func TestXmpDocument_TitleAltLanguageFallback(t *testing.T) {
	t.Run("PrefersXDefault", func(t *testing.T) {
		doc := loadXmp(t, "testdata/photoshop.xmp")
		assert.Equal(t, "Night Shift / Berlin / 2020", doc.Title())
	})
	t.Run("FallsBackToFirstLiWhenNoXDefault", func(t *testing.T) {
		// alt-edge-cases.xmp has dc:title with only de + en (no x-default).
		// The chain must take the first li (de = "Sonnenuntergang").
		doc := loadXmp(t, "testdata/xmp/synthetic/alt-edge-cases.xmp")
		assert.Equal(t, "Sonnenuntergang", doc.Title())
	})
	t.Run("FallsBackToBareText", func(t *testing.T) {
		// apple-test-2.xmp has <dc:title>Botanischer Garten</dc:title>
		// without rdf:Alt; the chain falls through to the bare-text branch.
		doc := loadXmp(t, "testdata/apple-test-2.xmp")
		assert.Equal(t, "Botanischer Garten", doc.Title())
	})
	t.Run("FallsBackToPhotoshopHeadline", func(t *testing.T) {
		// Synthetic case: no dc:title, only photoshop:Headline. The
		// chain's last link must trigger.
		doc := loadXmpString(t, `<?xml version="1.0"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/">
   <photoshop:Headline>Headline-only Title</photoshop:Headline>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)
		assert.Equal(t, "Headline-only Title", doc.Title())
	})
}

func TestXmpDocument_SubjectBagAndSeq(t *testing.T) {
	t.Run("BagForm", func(t *testing.T) {
		// digikam fixture writes dc:subject as <rdf:Bag>, which the old
		// reader silently dropped. Subject() must now read it.
		doc := loadXmp(t, "testdata/xmp/digikam/aurora.jpg.xmp")
		got := doc.Subject()
		assert.Contains(t, got, "Nature")
		assert.Contains(t, got, "Iceland")
		assert.Contains(t, got, "Aurora")
	})
	t.Run("SeqForm", func(t *testing.T) {
		// Synthetic Seq fixture confirms the legacy form still works.
		doc := loadXmp(t, "testdata/xmp/synthetic/subject-seq.xmp")
		assert.Equal(t, "Sequenced, Keywords, Should, Also, Parse", doc.Subject())
	})
	t.Run("EmptyForMissingSubject", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.Equal(t, "", doc.Subject())
	})
}

func TestXmpDocument_Subject(t *testing.T) {
	t.Run("ReadsDcSubject", func(t *testing.T) {
		// dc:subject is the primary Subject source and present in most tagged
		// files. It feeds Details.Subject, not the keyword list.
		doc := loadXmp(t, "testdata/xmp/darktable/aurora.jpg.xmp")
		assert.Contains(t, doc.Subject(), "Aurora")
	})
	t.Run("PersonInImageFallback", func(t *testing.T) {
		// No dc:subject → Subject falls back to Iptc4xmpExt:PersonInImage.
		doc := loadXmpString(t, `<?xml version="1.0" encoding="UTF-8"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about="" xmlns:Iptc4xmpExt="http://iptc.org/std/Iptc4xmpExt/2008-02-29/">
   <Iptc4xmpExt:PersonInImage>
    <rdf:Bag>
     <rdf:li>Alice</rdf:li>
     <rdf:li>Bob</rdf:li>
    </rdf:Bag>
   </Iptc4xmpExt:PersonInImage>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)
		assert.Equal(t, "Alice, Bob", doc.Subject())
	})
	t.Run("HierarchicalSubjectFallback", func(t *testing.T) {
		// No dc:subject, no PersonInImage → lr:hierarchicalSubject.
		doc := loadXmpString(t, `<?xml version="1.0" encoding="UTF-8"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about="" xmlns:lr="http://ns.adobe.com/lightroom/1.0/">
   <lr:hierarchicalSubject>
    <rdf:Bag>
     <rdf:li>Nature|Animals</rdf:li>
     <rdf:li>Places</rdf:li>
    </rdf:Bag>
   </lr:hierarchicalSubject>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)
		assert.Equal(t, "Nature|Animals, Places", doc.Subject())
	})
	t.Run("EmptyWhenNoSource", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.Equal(t, "", doc.Subject())
	})
}

func TestXmpDocument_FavoriteAttribute(t *testing.T) {
	t.Run("True", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.True(t, doc.Favorite())
	})
	t.Run("FalseWhenAttributeAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/photoshop.xmp")
		assert.False(t, doc.Favorite())
	})
	t.Run("FalseWhenDocumentNotLoaded", func(t *testing.T) {
		var doc XmpDocument
		assert.False(t, doc.Favorite())
	})
}

func TestXmpDocument_MultiRdfDescription(t *testing.T) {
	// multi-rdf-description.xmp splits properties across four sibling
	// <rdf:Description> blocks. The XPath reader must walk them all.
	doc := loadXmp(t, "testdata/xmp/synthetic/multi-rdf-description.xmp")
	assert.Equal(t, "Multi-Description Fixture", doc.Title())
	assert.Equal(t, "PhotoPrism", doc.Artist())
	assert.Equal(t, "SyntheticCam", doc.CameraMake())
	assert.Equal(t, "SC-1 Mark II", doc.CameraModel())
	assert.Equal(t, "00000000-0000-0000-0000-000000000000", doc.DocumentID())
	assert.Equal(t, "xmp.iid:aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", doc.InstanceID())
}

func TestXmpDocument_License(t *testing.T) {
	t.Run("DigikamFixture", func(t *testing.T) {
		// digiKam writes xmpRights:UsageTerms as lang-alt with x-default.
		doc := loadXmp(t, "testdata/xmp/digikam/aurora.jpg.xmp")
		assert.Equal(t, "CC-BY-SA 4.0", doc.License())
	})
	t.Run("AdobeBridgeFixture", func(t *testing.T) {
		doc := loadXmp(t, "testdata/xmp/adobe/bridge-2.xmp")
		assert.NotEmpty(t, doc.License())
	})
	t.Run("EmptyWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/photoshop.xmp")
		assert.Equal(t, "", doc.License())
	})
}

func TestXmpDocument_Software(t *testing.T) {
	t.Run("SyntheticFixture", func(t *testing.T) {
		// software-only.xmp carries only xmp:CreatorTool.
		doc := loadXmp(t, "testdata/xmp/synthetic/software-only.xmp")
		assert.Equal(t, "PhotoPrism Synthetic Fixture 1.0.0", doc.Software())
	})
	t.Run("FallsBackToTiffSoftware", func(t *testing.T) {
		// tiff-fields.xmp carries only tiff:Software (no xmp:CreatorTool).
		doc := loadXmp(t, "testdata/xmp/synthetic/tiff-fields.xmp")
		assert.Equal(t, "TiffSoftware 1.0", doc.Software())
	})
	t.Run("EmptyWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.Equal(t, "", doc.Software())
	})
}

func TestXmpDocument_Description(t *testing.T) {
	t.Run("FallsBackToTiffImageDescription", func(t *testing.T) {
		// tiff-fields.xmp carries only tiff:ImageDescription (no dc:description).
		doc := loadXmp(t, "testdata/xmp/synthetic/tiff-fields.xmp")
		assert.Equal(t, "A tiff image description", doc.Description())
	})
	t.Run("EmptyWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/xmp/synthetic/software-only.xmp")
		assert.Equal(t, "", doc.Description())
	})
}

func TestXmpDocument_Copyright(t *testing.T) {
	t.Run("FallsBackToTiffCopyright", func(t *testing.T) {
		// tiff-fields.xmp carries only tiff:Copyright (no dc:rights).
		doc := loadXmp(t, "testdata/xmp/synthetic/tiff-fields.xmp")
		assert.Equal(t, "Copyright 2026 Example Org", doc.Copyright())
	})
	t.Run("EmptyWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/xmp/synthetic/software-only.xmp")
		assert.Equal(t, "", doc.Copyright())
	})
}

func TestXmpDocument_DocumentID(t *testing.T) {
	t.Run("DigikamPrefersOriginalDocumentID", func(t *testing.T) {
		// digiKam writes all three IDs; the chain must pick
		// xmpMM:OriginalDocumentID — the asset-stable identifier.
		doc := loadXmp(t, "testdata/xmp/digikam/aurora.jpg.xmp")
		assert.Equal(t, "254738CA43CD69C01101874D65B006B4", doc.DocumentID())
	})
	t.Run("EmptyWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.Equal(t, "", doc.DocumentID())
	})
}

func TestXmpDocument_InstanceID(t *testing.T) {
	t.Run("DigikamFixture", func(t *testing.T) {
		doc := loadXmp(t, "testdata/xmp/digikam/aurora.jpg.xmp")
		assert.Equal(t, "xmp.iid:de0fb44d-bdc8-4cc3-aa50-9aefe4992b34", doc.InstanceID())
	})
	t.Run("EmptyWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.Equal(t, "", doc.InstanceID())
	})
}

func TestXmpDocument_GPSCoordinates(t *testing.T) {
	t.Run("AdobeTwoComponentForm", func(t *testing.T) {
		// bridge-2 carries lat/lng/alt in 2-component form (Adobe XMP).
		doc := loadXmp(t, "testdata/xmp/adobe/bridge-2.xmp")
		assert.InEpsilon(t, 52.44308166666666, doc.Lat(), 1e-6)
		assert.InEpsilon(t, 13.576613333333333, doc.Lng(), 1e-6)
		// 1500000/100 = 15000 m above sea level.
		assert.InEpsilon(t, 15000.0, doc.Altitude(), 1e-6)
	})
	t.Run("SouthernHemisphereInValue", func(t *testing.T) {
		// bridge.xmp Lat is "27,20.4263S" — sign comes from cardinal in
		// the value string, not GPSLatitudeRef.
		doc := loadXmp(t, "testdata/xmp/adobe/bridge.xmp")
		assert.Less(t, doc.Lat(), 0.0)
		assert.InEpsilon(t, -27.340438333333333, doc.Lat(), 1e-6)
	})
	t.Run("DecimalWithSeparateRef", func(t *testing.T) {
		// Synthetic case: pure-decimal value with sign supplied by the
		// GPSLatitudeRef element. The accessor must apply the sign.
		doc := loadXmpString(t, `<?xml version="1.0"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:exif="http://ns.adobe.com/exif/1.0/">
   <exif:GPSLatitude>47.6754</exif:GPSLatitude>
   <exif:GPSLatitudeRef>S</exif:GPSLatitudeRef>
   <exif:GPSLongitude>122.3127</exif:GPSLongitude>
   <exif:GPSLongitudeRef>W</exif:GPSLongitudeRef>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)
		assert.Equal(t, -47.6754, doc.Lat())
		assert.Equal(t, -122.3127, doc.Lng())
	})
	t.Run("AltitudeBelowSeaLevel", func(t *testing.T) {
		// GPSAltitudeRef="1" inverts the sign.
		doc := loadXmpString(t, `<?xml version="1.0"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:exif="http://ns.adobe.com/exif/1.0/">
   <exif:GPSAltitude>10000/100</exif:GPSAltitude>
   <exif:GPSAltitudeRef>1</exif:GPSAltitudeRef>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)
		assert.Equal(t, -100.0, doc.Altitude())
	})
	t.Run("NotFiniteTreatedAsMissing", func(t *testing.T) {
		// read returns the metadata of a sidecar with the value in several rational fields.
		read := func(value string) Data {
			body := `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
				`<rdf:Description xmlns:exif="http://ns.adobe.com/exif/1.0/" exif:GPSAltitude="` + value + `" exif:FNumber="` + value + `" exif:FocalLength="` + value + `" exif:ExposureTime="` + value + `"/>` +
				`</rdf:RDF></x:xmpmeta>`
			tmp := filepath.Join(t.TempDir(), "rational.xmp")
			if err := writeFile(t, tmp, body); err != nil {
				t.Fatal(err)
			}
			data, err := XMP(tmp)
			assert.NoError(t, err, value)
			return data
		}

		valid := read("3450/100")
		assert.Equal(t, 34.5, valid.Altitude)
		assert.Equal(t, float32(34.5), valid.FNumber)
		assert.Equal(t, 35, valid.FocalLength)
		assert.Equal(t, "34.5", valid.Exposure)

		for _, alt := range []string{"NaN", "Inf", "-Inf", "1e308/1e-308"} {
			data := read(alt)
			assert.Equal(t, 0.0, data.Altitude, alt)
			assert.Equal(t, float32(0), data.FNumber, alt)
			assert.Equal(t, 0, data.FocalLength, alt)
			assert.Empty(t, data.Exposure, alt)
		}
	})
	t.Run("NotFiniteShutterSpeedTreatedAsMissing", func(t *testing.T) {
		// exposure returns the exposure of a sidecar with only a shutter speed value.
		exposure := func(value string) string {
			doc := loadXmpString(t, `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">`+
				`<rdf:Description xmlns:exif="http://ns.adobe.com/exif/1.0/" exif:ShutterSpeedValue="`+value+`"/></rdf:RDF></x:xmpmeta>`)
			return doc.Exposure()
		}
		assert.Equal(t, "1/256", exposure("8"))
		for _, value := range []string{"NaN", "Inf", "-Inf", "1/Inf"} {
			assert.Empty(t, exposure(value), value)
		}
	})
	t.Run("ZeroWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.Equal(t, 0.0, doc.Lat())
		assert.Equal(t, 0.0, doc.Lng())
		assert.Equal(t, 0.0, doc.Altitude())
	})
}

func TestXmpDocument_TakenGps(t *testing.T) {
	t.Run("CombinedISO8601Form", func(t *testing.T) {
		// Canonical XMP: GPSTimeStamp is the full ISO 8601 datetime.
		doc := loadXmp(t, "testdata/xmp/synthetic/gps-time-combined.xmp")
		got := doc.TakenGps()
		assert.False(t, got.IsZero())
		assert.Equal(t, 2026, got.Year())
		assert.Equal(t, 5, int(got.Month()))
		assert.Equal(t, 6, got.Day())
	})
	t.Run("LegacySplitForm", func(t *testing.T) {
		// Older writers split date and time across two elements.
		doc := loadXmp(t, "testdata/xmp/synthetic/gps-time-split.xmp")
		got := doc.TakenGps()
		assert.False(t, got.IsZero(), "split-form GPSTimeStamp should still parse")
		assert.Equal(t, 2026, got.Year())
		assert.Equal(t, 5, int(got.Month()))
		assert.Equal(t, 6, got.Day())
	})
	t.Run("ZeroWhenAbsent", func(t *testing.T) {
		// canon_eos_6d carries timestamps but no GPS time.
		doc := loadXmp(t, "testdata/canon_eos_6d.xmp")
		assert.True(t, doc.TakenGps().IsZero())
	})
}

func TestXmpDocument_CopyrightWebStatementFallback(t *testing.T) {
	// When dc:rights is absent but xmpRights:WebStatement is present,
	// the chain falls through to the URL.
	doc := loadXmpString(t, `<?xml version="1.0"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:xmpRights="http://ns.adobe.com/xap/1.0/rights/">
   <xmpRights:WebStatement>https://example.org/license</xmpRights:WebStatement>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)
	assert.Equal(t, "https://example.org/license", doc.Copyright())
}

func TestParseRational(t *testing.T) {
	t.Run("RationalWithDenominator", func(t *testing.T) {
		v, ok := parseRational("3450/100")
		assert.True(t, ok)
		assert.Equal(t, 34.5, v)
	})
	t.Run("PureFloat", func(t *testing.T) {
		v, ok := parseRational("47.6754")
		assert.True(t, ok)
		assert.Equal(t, 47.6754, v)
	})
	t.Run("ZeroNumerator", func(t *testing.T) {
		v, ok := parseRational("0/100")
		assert.True(t, ok)
		assert.Equal(t, 0.0, v)
	})
	t.Run("DivisionByZero", func(t *testing.T) {
		_, ok := parseRational("1/0")
		assert.False(t, ok)
	})
	t.Run("NotFinite", func(t *testing.T) {
		for _, s := range []string{"NaN", "nan", "Inf", "+Inf", "-Inf", "infinity", "NaN/1", "1/NaN", "Inf/2", "1/Inf", "-5/-Inf", "1e308/1e-308", "1e309"} {
			v, ok := parseRational(s)
			assert.False(t, ok, s)
			assert.Equal(t, 0.0, v, s)
		}
	})
	t.Run("LargeFinite", func(t *testing.T) {
		v, ok := parseRational("1e308/10")
		assert.True(t, ok)
		assert.Equal(t, 1e307, v)
	})
	t.Run("Empty", func(t *testing.T) {
		_, ok := parseRational("")
		assert.False(t, ok)
	})
	t.Run("Garbage", func(t *testing.T) {
		_, ok := parseRational("abc/def")
		assert.False(t, ok)
	})
	t.Run("Whitespace", func(t *testing.T) {
		v, ok := parseRational("  100/4  ")
		assert.True(t, ok)
		assert.Equal(t, 25.0, v)
	})
}

func TestIsNegativeRef(t *testing.T) {
	assert.True(t, isNegativeRef("S"))
	assert.True(t, isNegativeRef("s"))
	assert.True(t, isNegativeRef("W"))
	assert.True(t, isNegativeRef("w"))
	assert.True(t, isNegativeRef("South"), "prefix-based check accepts 'South'")
	assert.False(t, isNegativeRef("N"))
	assert.False(t, isNegativeRef("E"))
	assert.False(t, isNegativeRef(""))
	assert.False(t, isNegativeRef("  "))
}

func TestParseSubSec(t *testing.T) {
	t.Run("SixDigits", func(t *testing.T) {
		// "899614" represents 0.899614 s = 899,614,000 ns.
		assert.Equal(t, 899614000, parseSubSec("899614"))
	})
	t.Run("NineDigits", func(t *testing.T) {
		// Nanosecond-precision input is returned unchanged.
		assert.Equal(t, 729626112, parseSubSec("729626112"))
	})
	t.Run("ThreeDigits", func(t *testing.T) {
		// "123" represents 0.123 s = 123,000,000 ns.
		assert.Equal(t, 123000000, parseSubSec("123"))
	})
	t.Run("Whitespace", func(t *testing.T) {
		assert.Equal(t, 500000000, parseSubSec("  5  "))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, 0, parseSubSec(""))
	})
	t.Run("TooLongRejected", func(t *testing.T) {
		// >9 digits would overflow nanosecond precision.
		assert.Equal(t, 0, parseSubSec("1234567890"))
	})
	t.Run("NonNumericRejected", func(t *testing.T) {
		assert.Equal(t, 0, parseSubSec("abc"))
	})
}

func TestFormatExposure(t *testing.T) {
	t.Run("FractionalSeconds", func(t *testing.T) {
		assert.Equal(t, "1/250", formatExposure(0.004))
		assert.Equal(t, "1/50", formatExposure(0.02))
		assert.Equal(t, "1/4", formatExposure(0.25))
	})
	t.Run("AboveQuarterSecond", func(t *testing.T) {
		assert.Equal(t, "0.3", formatExposure(0.3))
		assert.Equal(t, "0.5", formatExposure(0.5))
		assert.Equal(t, "0.8", formatExposure(0.8))
		assert.Equal(t, "1", formatExposure(0.96))
	})
	t.Run("OneSecondAndAbove", func(t *testing.T) {
		assert.Equal(t, "1", formatExposure(1.0))
		assert.Equal(t, "2.5", formatExposure(2.5))
		assert.Equal(t, "1.3", formatExposure(4.0/3))
		assert.Equal(t, "30", formatExposure(30))
	})
	t.Run("ZeroOrNegative", func(t *testing.T) {
		assert.Equal(t, "", formatExposure(0))
		assert.Equal(t, "", formatExposure(-1))
	})
	t.Run("OutOfRange", func(t *testing.T) {
		assert.Equal(t, "", formatExposure(3e-10))
		assert.Equal(t, "", formatExposure(2e6))
		assert.Equal(t, "", formatExposure(math.Inf(1)))
		assert.Equal(t, "", formatExposure(math.NaN()))
	})
}

func TestApexToSeconds(t *testing.T) {
	// EXIF spec: Tv = 0 → 1 s, Tv = 5 → 1/32 s.
	assert.InDelta(t, 1.0, apexToSeconds(0), 1e-9)
	assert.InDelta(t, 0.5, apexToSeconds(1), 1e-9)
	assert.InDelta(t, 1.0/32.0, apexToSeconds(5), 1e-9)
	// Negative APEX = exposures longer than 1 second.
	assert.InDelta(t, 2.0, apexToSeconds(-1), 1e-9)
}

func TestXmpDocument_CameraSerial(t *testing.T) {
	t.Run("PrefersExifEXBodySerialNumber", func(t *testing.T) {
		// Synthetic exifEX fixture writes exifEX:BodySerialNumber and no
		// aux:SerialNumber. Modern property wins.
		doc := loadXmp(t, "testdata/xmp/synthetic/exifex-camera-lens.xmp")
		assert.Equal(t, "SC1-BODY-123456", doc.CameraSerial())
	})
	t.Run("ReadsRealExifToolBodySerialNumber", func(t *testing.T) {
		// canon_eos_6d.xmp is an ExifTool-written sidecar carrying the
		// standard exifEX:BodySerialNumber property.
		doc := loadXmp(t, "testdata/canon_eos_6d.xmp")
		assert.Equal(t, "033024001432", doc.CameraSerial())
	})
	t.Run("FallsBackToAuxSerialNumber", func(t *testing.T) {
		// aux-only.xmp has aux:SerialNumber but no exifEX:BodySerialNumber.
		doc := loadXmp(t, "testdata/xmp/synthetic/aux-only.xmp")
		assert.Equal(t, "BODY-SN-123456", doc.CameraSerial())
	})
	t.Run("EmptyWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.Equal(t, "", doc.CameraSerial())
	})
}

func TestXmpDocument_LensMake(t *testing.T) {
	t.Run("ExifEXFixture", func(t *testing.T) {
		doc := loadXmp(t, "testdata/xmp/synthetic/exifex-camera-lens.xmp")
		assert.Equal(t, "SyntheticLens Co.", doc.LensMake())
	})
	t.Run("IphoneSeven", func(t *testing.T) {
		// iphone_7 fixture writes <exifEX:LensMake>Apple</exifEX:LensMake>.
		doc := loadXmp(t, "testdata/iphone_7.xmp")
		assert.Equal(t, "Apple", doc.LensMake())
	})
}

func TestXmpDocument_CameraOwner(t *testing.T) {
	doc := loadXmp(t, "testdata/xmp/synthetic/aux-only.xmp")
	assert.Equal(t, "Synthetic Photographer", doc.CameraOwner())
}

func TestXmpDocument_Projection(t *testing.T) {
	t.Run("Equirectangular", func(t *testing.T) {
		doc := loadXmp(t, "testdata/xmp/synthetic/gpano-360.xmp")
		assert.Equal(t, "equirectangular", doc.Projection())
	})
	t.Run("EmptyWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/photoshop.xmp")
		assert.Equal(t, "", doc.Projection())
	})
}

func TestXmpDocument_ColorProfile(t *testing.T) {
	doc := loadXmp(t, "testdata/photoshop.xmp")
	assert.Equal(t, "sRGB IEC61966-2.1", doc.ColorProfile())
}

func TestXmpDocument_Aperture(t *testing.T) {
	t.Run("Photoshop", func(t *testing.T) {
		// photoshop.xmp has <exif:ApertureValue>1695994/1000000</exif:ApertureValue>.
		doc := loadXmp(t, "testdata/photoshop.xmp")
		// 1695994/1000000 ≈ 1.696
		assert.InDelta(t, 1.696, doc.Aperture(), 0.01)
	})
	t.Run("ZeroWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.Equal(t, float32(0), doc.Aperture())
	})
}

func TestXmpDocument_FNumber(t *testing.T) {
	// photoshop.xmp has <exif:FNumber>180/100</exif:FNumber> = 1.8.
	doc := loadXmp(t, "testdata/photoshop.xmp")
	assert.InDelta(t, float32(1.8), doc.FNumber(), 0.01)
}

func TestXmpDocument_FocalLength(t *testing.T) {
	t.Run("PrefersFocalLengthIn35mmFilm", func(t *testing.T) {
		// photoshop.xmp has <exif:FocalLength>5580/1000</exif:FocalLength> and <exif:FocalLengthIn35mmFilm>27</exif:FocalLengthIn35mmFilm>.
		doc := loadXmp(t, "testdata/photoshop.xmp")
		assert.Equal(t, 27, doc.FocalLength())
	})
	t.Run("FallsBackToFocalLength", func(t *testing.T) {
		// canon_eos_6d.xmp has only <exif:FocalLength>65/1</exif:FocalLength>.
		doc := loadXmp(t, "testdata/canon_eos_6d.xmp")
		assert.Equal(t, 65, doc.FocalLength())
	})
}

func TestXmpDocument_Iso(t *testing.T) {
	t.Run("FromISOSpeedRatingsSeq", func(t *testing.T) {
		// photoshop.xmp has <exif:ISOSpeedRatings><rdf:Seq><rdf:li>200</rdf:li>...
		doc := loadXmp(t, "testdata/photoshop.xmp")
		assert.Equal(t, 200, doc.Iso())
	})
	t.Run("FromExifEXPhotographicSensitivity", func(t *testing.T) {
		// Synthetic exifEX fixture exposes the modern element.
		doc := loadXmp(t, "testdata/xmp/synthetic/exifex-camera-lens.xmp")
		assert.Equal(t, 800, doc.Iso())
	})
}

func TestXmpDocument_Exposure(t *testing.T) {
	t.Run("ExposureTimeRational", func(t *testing.T) {
		// photoshop.xmp has 20000000/1000000000 = 1/50 s.
		doc := loadXmp(t, "testdata/photoshop.xmp")
		assert.Equal(t, "1/50", doc.Exposure())
	})
	t.Run("ShutterSpeedFallback", func(t *testing.T) {
		// Synthetic case: only ShutterSpeedValue present. APEX 5 → 1/32 s.
		doc := loadXmpString(t, `<?xml version="1.0"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:exif="http://ns.adobe.com/exif/1.0/">
   <exif:ShutterSpeedValue>5/1</exif:ShutterSpeedValue>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)
		assert.Equal(t, "1/32", doc.Exposure())
	})
}

func TestXmpDocument_Flash(t *testing.T) {
	t.Run("FalseFromStruct", func(t *testing.T) {
		// photoshop.xmp has <exif:Flash><exif:Fired>False</exif:Fired>...
		doc := loadXmp(t, "testdata/photoshop.xmp")
		assert.False(t, doc.Flash())
	})
	t.Run("TrueFromStruct", func(t *testing.T) {
		doc := loadXmpString(t, `<?xml version="1.0"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:exif="http://ns.adobe.com/exif/1.0/">
   <exif:Flash rdf:parseType="Resource">
    <exif:Fired>True</exif:Fired>
    <exif:Mode>1</exif:Mode>
   </exif:Flash>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)
		assert.True(t, doc.Flash())
	})
	t.Run("FalseWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.False(t, doc.Flash())
	})
}

func TestXmpDocument_Notes(t *testing.T) {
	t.Run("LangAlt", func(t *testing.T) {
		doc := loadXmp(t, "testdata/xmp/synthetic/notes-usercomment.xmp")
		assert.Contains(t, doc.Notes(), "Notes accessor")
	})
	t.Run("EmptyWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.Equal(t, "", doc.Notes())
	})
}

func TestXmpDocument_TakenNs(t *testing.T) {
	t.Run("FromSubSecTimeOriginal", func(t *testing.T) {
		// photoshop.xmp has <exif:SubSecTimeOriginal>899614</exif:SubSecTimeOriginal>.
		doc := loadXmp(t, "testdata/photoshop.xmp")
		assert.Equal(t, 899614000, doc.TakenNs())
	})
	t.Run("ZeroWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.Equal(t, 0, doc.TakenNs())
	})
}

func TestXmpDocument_TakenAtChainAndSubSecJoin(t *testing.T) {
	t.Run("PreservesFractionalFromDateString", func(t *testing.T) {
		// photoshop.xmp's photoshop:DateCreated already has fractional
		// seconds; the SubSec join must NOT override.
		doc := loadXmp(t, "testdata/photoshop.xmp")
		got := doc.TakenAt("")
		assert.Equal(t, 729626112, got.Nanosecond())
	})
	t.Run("JoinsSubSecWhenDateLacksFraction", func(t *testing.T) {
		// Synthetic case: DateCreated without fractional + SubSec.
		doc := loadXmpString(t, `<?xml version="1.0"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/"
    xmlns:exif="http://ns.adobe.com/exif/1.0/">
   <photoshop:DateCreated>2020-01-01T17:28:23</photoshop:DateCreated>
   <exif:SubSecTimeOriginal>123456</exif:SubSecTimeOriginal>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)
		got := doc.TakenAt("")
		assert.Equal(t, 123456000, got.Nanosecond())
	})
	t.Run("FallsBackToDateTimeOriginal", func(t *testing.T) {
		// No photoshop:DateCreated; the chain must move to
		// exif:DateTimeOriginal.
		doc := loadXmpString(t, `<?xml version="1.0"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:exif="http://ns.adobe.com/exif/1.0/">
   <exif:DateTimeOriginal>2019-08-15T10:00:00</exif:DateTimeOriginal>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`)
		got := doc.TakenAt("")
		assert.Equal(t, 2019, got.Year())
		assert.Equal(t, 8, int(got.Month()))
	})
}

func TestXmpDocument_CreatedAt(t *testing.T) {
	t.Run("FromXmpCreateDate", func(t *testing.T) {
		// photoshop.xmp has <xmp:CreateDate>2020-01-01T17:28:23</xmp:CreateDate>.
		doc := loadXmp(t, "testdata/photoshop.xmp")
		got := doc.CreatedAt("")
		assert.Equal(t, 2020, got.Year())
	})
	t.Run("FallsBackToXmpDMCreationDate", func(t *testing.T) {
		// xmpDM:CreationDate is only used for video/audio sidecars.
		doc := loadXmp(t, "testdata/xmp/synthetic/xmpdm-creationdate.xmp")
		got := doc.CreatedAt("")
		assert.Equal(t, 2026, got.Year())
		assert.Equal(t, 5, int(got.Month()))
		assert.Equal(t, 6, got.Day())
	})
}

func TestXmpDocument_TimeOffset(t *testing.T) {
	t.Run("OffsetTimeOriginal", func(t *testing.T) {
		doc := loadXmp(t, "testdata/xmp/synthetic/time-offsets-subsec.xmp")
		assert.Equal(t, "+02:00", doc.TimeOffset())
	})
	t.Run("EmptyWhenAbsent", func(t *testing.T) {
		doc := loadXmp(t, "testdata/fstop-favorite.xmp")
		assert.Equal(t, "", doc.TimeOffset())
	})
}

// TestXmpDocument_DarktableFixture covers the Darktable sidecar end to
// end — descriptive metadata, Bag-form keywords, and the 2-component
// Adobe GPS form that motivates the GpsToDecimal extension. The
// fixture also carries `<darktable:history>`, `lr:hierarchicalSubject`,
// and `xmp:Rating`, all of which are out of scope for the current
// reader; the test asserts they are silently ignored rather than
// surfacing as garbage on any in-scope field.
func TestXmpDocument_DarktableFixture(t *testing.T) {
	doc := loadXmp(t, "testdata/xmp/darktable/aurora.jpg.xmp")

	t.Run("DescriptiveMetadata", func(t *testing.T) {
		assert.Equal(t, "XMP Test - Aurora", doc.Title())
		assert.Equal(t, "Test fixture for darktable  XMP sidecar", doc.Description())
		assert.Equal(t, "PhotoPrism", doc.Artist())
		assert.Equal(t, "CC-BY-SA 4.0", doc.Copyright())
	})
	t.Run("BagFormSubject", func(t *testing.T) {
		// Darktable writes <dc:subject><rdf:Bag>. The old reader
		// dropped this entirely (it only handled <rdf:Seq>); the new
		// reader must produce a non-empty Subject list.
		got := doc.Subject()
		assert.Contains(t, got, "Aurora")
		assert.Contains(t, got, "Iceland")
		assert.Contains(t, got, "Nature")
	})
	t.Run("TwoComponentGPSForm", func(t *testing.T) {
		// The fixture carries lat="87,21.291962N" / lng="179,59.546814W" —
		// the canonical regression case for the GpsToDecimal extension.
		// 87° 21.291962'N → 87 + 21.291962/60 ≈ 87.3549.
		assert.InDelta(t, 87.3549, doc.Lat(), 0.001)
		// W cardinal inverts the sign for longitude.
		assert.Less(t, doc.Lng(), 0.0)
		assert.InDelta(t, -179.9924, doc.Lng(), 0.001)
	})
	t.Run("OutOfScopeTagsIgnored", func(t *testing.T) {
		// xmp:Rating is gap-analysis section 2 (rating/triage feature
		// epic). The reader has no accessor for it, so no assertion is
		// possible directly — we instead confirm that none of the
		// in-scope accessors leak the rating value into their output.
		assert.NotContains(t, doc.Title(), "1")
		assert.NotContains(t, doc.Description(), "1")
		// darktable:history blocks must not pollute Software either.
		assert.Equal(t, "", doc.Software())
	})
}
