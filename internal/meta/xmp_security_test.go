package meta

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestXmpSecurity_OversizeFileRejected covers the size-cap branch of
// Load: a 1 MiB + 1 byte file must error with ErrXmpFileTooLarge
// before any parsing happens.
func TestXmpSecurity_OversizeFileRejected(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "oversize.xmp")
	payload := strings.Repeat("A", xmpMaxFileSize+1)
	if err := writeFile(t, tmp, payload); err != nil {
		t.Fatal(err)
	}
	var doc XmpDocument
	err := doc.Load(tmp)
	assert.Error(t, err)
	assert.True(t, errors.Is(err, ErrXmpFileTooLarge), "got %v, want ErrXmpFileTooLarge", err)
}

// TestXmpSecurity_DepthBombRejected covers the depth limit: nesting one level
// deeper than xmpMaxDepth errors with ErrXmpTooDeep, while documents exactly
// at the limit are still accepted.
func TestXmpSecurity_DepthBombRejected(t *testing.T) {
	t.Run("ExceedsLimit", func(t *testing.T) {
		nesting := xmpMaxDepth + 1
		body := strings.Repeat("<a>", nesting) + strings.Repeat("</a>", nesting)
		tmp := filepath.Join(t.TempDir(), "deep.xmp")
		if err := writeFile(t, tmp, `<?xml version="1.0"?>`+body); err != nil {
			t.Fatal(err)
		}
		var doc XmpDocument
		err := doc.Load(tmp)
		assert.Error(t, err)
		assert.True(t, errors.Is(err, ErrXmpTooDeep), "got %v, want ErrXmpTooDeep", err)
	})
	t.Run("AtLimitAllowed", func(t *testing.T) {
		nesting := xmpMaxDepth
		body := strings.Repeat("<a>", nesting) + strings.Repeat("</a>", nesting)
		tmp := filepath.Join(t.TempDir(), "at-limit.xmp")
		if err := writeFile(t, tmp, `<?xml version="1.0"?>`+body); err != nil {
			t.Fatal(err)
		}
		var doc XmpDocument
		err := doc.Load(tmp)
		assert.NoError(t, err)
	})
}

// TestXmpSecurity_NodeLimits covers the node limits of Load: documents above
// them are not parsed, documents at them are read in full, and real-world
// prolog content does not count against them.
func TestXmpSecurity_NodeLimits(t *testing.T) {
	sample, err := os.ReadFile("testdata/photoshop.xmp")
	if err != nil {
		t.Fatal(err)
	}

	// withNodes returns the sample with nodes in place of the whitespace before the title element.
	withNodes := func(nodes string) string {
		return strings.Replace(string(sample), "</dc:format>\n         <dc:title>", "</dc:format>"+nodes+"<dc:title>", 1)
	}
	// load writes body to a temporary file and loads it.
	load := func(t *testing.T, body string) (*XmpDocument, error) {
		tmp := filepath.Join(t.TempDir(), "nodes.xmp")
		if err := writeFile(t, tmp, body); err != nil {
			t.Fatal(err)
		}
		var doc XmpDocument
		return &doc, doc.Load(tmp)
	}

	expected, err := XMP("testdata/photoshop.xmp")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("RunExceedsLimit", func(t *testing.T) {
		_, err := load(t, withNodes(strings.Repeat("<!-- c -->", xmpMaxNodeRun+1)))
		assert.ErrorIs(t, err, ErrXmpTooManyNodes)
	})
	t.Run("RunAtLimit", func(t *testing.T) {
		doc, err := load(t, withNodes(strings.Repeat("<!-- c -->", xmpMaxNodeRun)))
		if assert.NoError(t, err) {
			assert.Equal(t, expected.Title, doc.Title())
			assert.Equal(t, expected.Subject, doc.Subject())
		}
	})
	t.Run("ProcInstExceedsLimit", func(t *testing.T) {
		_, err := load(t, "<?p "+strings.Repeat("a=1 ", xmpMaxProcInstAttrs+1)+"?>"+string(sample))
		assert.ErrorIs(t, err, ErrXmpTooManyNodes)
	})
	t.Run("ProcInstAtLimit", func(t *testing.T) {
		doc, err := load(t, "<?p "+strings.Repeat("a=1 ", xmpMaxProcInstAttrs)+"?>"+string(sample))
		if assert.NoError(t, err) {
			assert.Equal(t, expected.Title, doc.Title())
		}
	})
	t.Run("DirectiveRunExceedsLimit", func(t *testing.T) {
		_, err := load(t, withNodes(strings.Repeat("<!x>", xmpMaxNodeRun+1)))
		assert.ErrorIs(t, err, ErrXmpTooManyNodes)
	})
	t.Run("RefusedEncoding", func(t *testing.T) {
		_, err := load(t, `<?xml version="1.0" encoding="ISO-8859-1"?>`+string(sample))
		assert.ErrorIs(t, err, ErrXmpDeclaration)
	})
	t.Run("AcceptedDeclarationAfterStart", func(t *testing.T) {
		for _, prolog := range []string{
			`<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>` + "\n" + `<?xml version="1.0" encoding="UTF-8"?>`,
			`<?xml version="1.0" encoding="UTF-8"?><?xml version="1.0" encoding="UTF-8"?>`,
			`<?xml version="1.0" encoding="ascii"?>`,
		} {
			doc, err := load(t, prolog+withNodes(`<?xml version="1.0" encoding="ascii"?>`))
			if assert.NoError(t, err, prolog) {
				assert.Equal(t, expected.Title, doc.Title(), prolog)
			}
		}
	})
	t.Run("DeclarationsExceedLimit", func(t *testing.T) {
		decl := `<?xml encoding="ascii"?>`
		_, err := load(t, strings.Repeat(decl, (xmpMaxFileSize-len(sample))/len(decl))+string(sample))
		assert.ErrorIs(t, err, ErrXmpTooManyNodes)
	})
	t.Run("RefusedDeclarationAfterStart", func(t *testing.T) {
		_, err := load(t, `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>`+"\n"+`<?xml version="1.0" encoding="ISO-8859-1"?>`+string(sample))
		assert.ErrorIs(t, err, ErrXmpDeclaration)
		_, err = load(t, withNodes(`<?xml version="1.0" encoding="latin1"?>`))
		assert.ErrorIs(t, err, ErrXmpDeclaration)
	})
	t.Run("AcceptedEncodings", func(t *testing.T) {
		body := strings.Replace(string(sample), "Night Shift / Berlin / 2020", "Caf\u00e9 / K\u00f6ln", 1)
		for _, label := range []string{"UTF-8", "utf8", "US-ASCII", "ascii"} {
			doc, err := load(t, `<?xml version="1.0" encoding="`+label+`"?>`+body)
			if assert.NoError(t, err, label) {
				assert.Equal(t, "Caf\u00e9 / K\u00f6ln", doc.Title(), label)
			}
		}
	})
	t.Run("NamespaceExceedsLimit", func(t *testing.T) {
		ns := `xmlns:dc="http://purl.org/dc/elements/1.1/"`
		_, err := load(t, strings.Replace(string(sample), ns, `xmlns:dc="`+strings.Repeat("a", xmpMaxNamespaceLen+1)+`"`, 1))
		assert.ErrorIs(t, err, ErrXmpTooManyNodes)
	})
	t.Run("RealWorldProlog", func(t *testing.T) {
		prolog := "<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"no\"?>\n<!-- Created by an editor -->\n<!DOCTYPE x:xmpmeta>\n"
		body := prolog + withNodes("<!-- title -->\n         <!-- follows -->\n         ") + strings.Repeat(" ", 2048) + "\n<?xpacket end=\"w\"?>"
		tmp := filepath.Join(t.TempDir(), "prolog.xmp")
		if err := writeFile(t, tmp, body); err != nil {
			t.Fatal(err)
		}
		data, err := XMP(tmp)
		if assert.NoError(t, err) {
			assert.Equal(t, expected, data)
		}
	})
}

// TestXmpSecurity_XXENotResolved guards against a future loader change
// that switches to a less-defensive parser. encoding/xml does not
// resolve external entities by default; this asserts &xxe; is never
// expanded to the contents of /etc/hostname or any other file.
func TestXmpSecurity_XXENotResolved(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "xxe.xmp")
	body := `<?xml version="1.0"?>
<!DOCTYPE foo [ <!ENTITY xxe SYSTEM "file:///etc/hostname"> ]>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:dc="http://purl.org/dc/elements/1.1/">
   <dc:title>&xxe;</dc:title>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>`
	if err := writeFile(t, tmp, body); err != nil {
		t.Fatal(err)
	}
	var doc XmpDocument
	if err := doc.Load(tmp); err != nil {
		// encoding/xml errors on unresolved entity references in strict
		// mode — acceptable, proves the entity was not fetched.
		t.Logf("Load rejected XXE document with %v", err)
		return
	}
	// If Load succeeded, the title must be empty or the literal "&xxe;";
	// anything resembling a hostname or path is a regression.
	title := doc.Title()
	assert.NotContains(t, title, "/etc/")
	if title != "" && title != "&xxe;" {
		t.Errorf("unexpected Title %q after XXE attempt — entity may have resolved", title)
	}
}
