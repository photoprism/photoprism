package meta

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antchfx/xmlquery"
	"github.com/antchfx/xpath"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

func almost(a, b float32) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 0.001
}

func TestRotateRect(t *testing.T) {
	// Asymmetric rect near the top-left so every orientation lands distinctly.
	x, y, w, h := float32(0.1), float32(0.2), float32(0.3), float32(0.4)
	t.Run("Identity", func(t *testing.T) {
		gx, gy, gw, gh := rotateRect(x, y, w, h, 1)
		if !almost(gx, 0.1) || !almost(gy, 0.2) || !almost(gw, 0.3) || !almost(gh, 0.4) {
			t.Errorf("got %v %v %v %v", gx, gy, gw, gh)
		}
	})
	t.Run("Zero", func(t *testing.T) {
		gx, gy, gw, gh := rotateRect(x, y, w, h, 0)
		if !almost(gx, 0.1) || !almost(gy, 0.2) || !almost(gw, 0.3) || !almost(gh, 0.4) {
			t.Errorf("orientation 0 must be identity, got %v %v %v %v", gx, gy, gw, gh)
		}
	})
	t.Run("Rotate180", func(t *testing.T) {
		gx, gy, gw, gh := rotateRect(x, y, w, h, 3)
		if !almost(gx, 0.6) || !almost(gy, 0.4) || !almost(gw, 0.3) || !almost(gh, 0.4) {
			t.Errorf("got %v %v %v %v, want 0.6 0.4 0.3 0.4", gx, gy, gw, gh)
		}
	})
	t.Run("MirrorHorizontal", func(t *testing.T) {
		gx, gy, gw, gh := rotateRect(x, y, w, h, 2)
		if !almost(gx, 0.6) || !almost(gy, 0.2) || !almost(gw, 0.3) || !almost(gh, 0.4) {
			t.Errorf("got %v %v %v %v, want 0.6 0.2 0.3 0.4", gx, gy, gw, gh)
		}
	})
	t.Run("MirrorVertical", func(t *testing.T) {
		gx, gy, gw, gh := rotateRect(x, y, w, h, 4)
		if !almost(gx, 0.1) || !almost(gy, 0.4) || !almost(gw, 0.3) || !almost(gh, 0.4) {
			t.Errorf("got %v %v %v %v, want 0.1 0.4 0.3 0.4", gx, gy, gw, gh)
		}
	})
	t.Run("Transpose", func(t *testing.T) {
		gx, gy, gw, gh := rotateRect(x, y, w, h, 5)
		if !almost(gx, 0.2) || !almost(gy, 0.1) || !almost(gw, 0.4) || !almost(gh, 0.3) {
			t.Errorf("got %v %v %v %v, want 0.2 0.1 0.4 0.3", gx, gy, gw, gh)
		}
	})
	t.Run("Rotate90CW", func(t *testing.T) {
		// EXIF 6: x'=1-y-h, y'=x, w'=h, h'=w
		gx, gy, gw, gh := rotateRect(x, y, w, h, 6)
		if !almost(gx, 0.4) || !almost(gy, 0.1) || !almost(gw, 0.4) || !almost(gh, 0.3) {
			t.Errorf("got %v %v %v %v, want 0.4 0.1 0.4 0.3", gx, gy, gw, gh)
		}
	})
	t.Run("Rotate270CW", func(t *testing.T) {
		// EXIF 8: x'=y, y'=1-x-w, w'=h, h'=w
		gx, gy, gw, gh := rotateRect(x, y, w, h, 8)
		if !almost(gx, 0.2) || !almost(gy, 0.6) || !almost(gw, 0.4) || !almost(gh, 0.3) {
			t.Errorf("got %v %v %v %v, want 0.2 0.6 0.4 0.3", gx, gy, gw, gh)
		}
	})
	t.Run("Transverse", func(t *testing.T) {
		gx, gy, gw, gh := rotateRect(x, y, w, h, 7)
		if !almost(gx, 0.4) || !almost(gy, 0.6) || !almost(gw, 0.4) || !almost(gh, 0.3) {
			t.Errorf("got %v %v %v %v, want 0.4 0.6 0.4 0.3", gx, gy, gw, gh)
		}
	})
}

func TestNormalizeRegionMWG(t *testing.T) {
	t.Run("NormalizedCenterToTopLeft", func(t *testing.T) {
		// Center (0.5,0.5) size 0.2x0.3 -> top-left (0.4,0.35).
		f, ok := normalizeRegionMWG("Alice", 0.5, 0.5, 0.2, 0.3, 0, "normalized", 0, 0, 0, 1)
		if !ok {
			t.Fatal("expected valid region")
		}
		if f.Name != "Alice" || !almost(f.X, 0.4) || !almost(f.Y, 0.35) || !almost(f.W, 0.2) || !almost(f.H, 0.3) {
			t.Errorf("got %+v", f)
		}
	})
	t.Run("PixelWithAppliedDimensions", func(t *testing.T) {
		// Center at (2000,1500) size 400x600 against 4000x3000 -> center (0.5,0.5) size 0.1x0.2.
		f, ok := normalizeRegionMWG("Bob", 2000, 1500, 400, 600, 0, "pixel", 0, 4000, 3000, 1)
		if !ok {
			t.Fatal("expected valid region")
		}
		if !almost(f.X, 0.45) || !almost(f.Y, 0.4) || !almost(f.W, 0.1) || !almost(f.H, 0.2) {
			t.Errorf("got %+v", f)
		}
	})
	t.Run("PixelWithoutAppliedDimensionsRejected", func(t *testing.T) {
		if _, ok := normalizeRegionMWG("Bob", 2000, 1500, 400, 600, 0, "pixel", 0, 0, 0, 1); ok {
			t.Error("pixel unit without applied dimensions must be rejected")
		}
	})
	t.Run("NonPositiveRejected", func(t *testing.T) {
		if _, ok := normalizeRegionMWG("X", 0.5, 0.5, 0, 0.2, 0, "normalized", 0, 0, 0, 1); ok {
			t.Error("zero-width region must be rejected")
		}
	})
	t.Run("OrientationApplied", func(t *testing.T) {
		// Center (0.5,0.5) size 0.2x0.3 -> TL (0.4,0.35); rotate 90CW.
		f, ok := normalizeRegionMWG("Alice", 0.5, 0.5, 0.2, 0.3, 0, "normalized", 0, 0, 0, 6)
		if !ok {
			t.Fatal("expected valid region")
		}
		// rotateRect(0.4,0.35,0.2,0.3,6) = (1-0.35-0.3, 0.4, 0.3, 0.2) = (0.35,0.4,0.3,0.2)
		if !almost(f.X, 0.35) || !almost(f.Y, 0.4) || !almost(f.W, 0.3) || !almost(f.H, 0.2) {
			t.Errorf("got %+v", f)
		}
	})
	t.Run("ClipsLeftAndRightEdges", func(t *testing.T) {
		left, ok := normalizeRegionMWG("Left", 0.05, 0.5, 0.2, 0.2, 0, "normalized", 0, 0, 0, 1)
		if !ok || !almost(left.X, 0) || !almost(left.W, 0.15) {
			t.Errorf("left edge got %+v, valid %t", left, ok)
		}

		right, ok := normalizeRegionMWG("Right", 0.95, 0.5, 0.2, 0.2, 0, "normalized", 0, 0, 0, 1)
		if !ok || !almost(right.X, 0.85) || !almost(right.W, 0.15) {
			t.Errorf("right edge got %+v, valid %t", right, ok)
		}
	})
	t.Run("CenterOutsideRejected", func(t *testing.T) {
		if _, ok := normalizeRegionMWG("Outside", 1.1, 0.5, 0.2, 0.2, 0, "normalized", 0, 0, 0, 1); ok {
			t.Error("region with an out-of-range center must be rejected")
		}
	})
	t.Run("CircleUsesShortImageDimension", func(t *testing.T) {
		landscape, ok := normalizeRegionMWG("Circle", 0.5, 0.5, 0, 0, 0.2, "normalized", 0, 4000, 2000, 1)
		if !ok || !almost(landscape.X, 0.45) || !almost(landscape.Y, 0.4) || !almost(landscape.W, 0.1) || !almost(landscape.H, 0.2) {
			t.Errorf("landscape circle got %+v, valid %t", landscape, ok)
		}

		portrait, ok := normalizeRegionMWG("Circle", 0.5, 0.5, 0, 0, 0.2, "normalized", 0, 2000, 4000, 1)
		if !ok || !almost(portrait.X, 0.4) || !almost(portrait.Y, 0.45) || !almost(portrait.W, 0.2) || !almost(portrait.H, 0.1) {
			t.Errorf("portrait circle got %+v, valid %t", portrait, ok)
		}
	})
	t.Run("RotationUsesPixelAspectRatio", func(t *testing.T) {
		rotated, ok := normalizeRegionMWG("Rotated", 0.5, 0.5, 0.2, 0.2, 0, "normalized", 1.5707963, 4000, 2000, 1)
		if !ok || !almost(rotated.X, 0.45) || !almost(rotated.Y, 0.3) || !almost(rotated.W, 0.1) || !almost(rotated.H, 0.4) {
			t.Errorf("rotated region got %+v, valid %t", rotated, ok)
		}

		negative, ok := normalizeRegionMWG("Rotated", 0.5, 0.5, 0.2, 0.2, 0, "normalized", -1.5707963, 4000, 2000, 1)
		if !ok || !almost(negative.W, rotated.W) || !almost(negative.H, rotated.H) {
			t.Errorf("negative rotation got %+v, valid %t", negative, ok)
		}
	})
	t.Run("PixelCircle", func(t *testing.T) {
		// Circle diameter 400px, center (2000,1000) against 4000x2000 -> center
		// (0.5,0.5) size 0.1x0.2; top-left (0.45,0.4).
		f, ok := normalizeRegionMWG("Circle", 2000, 1000, 0, 0, 400, "pixel", 0, 4000, 2000, 1)
		if !ok || !almost(f.X, 0.45) || !almost(f.Y, 0.4) || !almost(f.W, 0.1) || !almost(f.H, 0.2) {
			t.Errorf("pixel circle got %+v, valid %t", f, ok)
		}
	})
}

func TestNormalizeRegionMP(t *testing.T) {
	t.Run("TopLeftPassthrough", func(t *testing.T) {
		f, ok := normalizeRegionMP("Cara", "0.3, 0.2, 0.1, 0.15", 1)
		if !ok {
			t.Fatal("expected valid region")
		}
		if f.Name != "Cara" || !almost(f.X, 0.3) || !almost(f.Y, 0.2) || !almost(f.W, 0.1) || !almost(f.H, 0.15) {
			t.Errorf("got %+v", f)
		}
	})
	t.Run("MalformedRejected", func(t *testing.T) {
		if _, ok := normalizeRegionMP("Cara", "0.3, 0.2, 0.1", 1); ok {
			t.Error("three-value rectangle must be rejected")
		}
		if _, ok := normalizeRegionMP("Cara", "a, b, c, d", 1); ok {
			t.Error("non-numeric rectangle must be rejected")
		}
		if _, ok := normalizeRegionMP("Cara", "0.3, 0.2, 0.1, NaN", 1); ok {
			t.Error("non-finite rectangle must be rejected")
		}
	})
	t.Run("UnnamedKept", func(t *testing.T) {
		f, ok := normalizeRegionMP("", "0.3, 0.2, 0.1, 0.15", 1)
		if !ok {
			t.Fatal("unnamed region with a valid rectangle must be kept")
		}
		if f.Name != "" {
			t.Errorf("want empty name, got %q", f.Name)
		}
	})
}

func TestDedupFaces(t *testing.T) {
	t.Run("ExactDuplicateSameNameMerged", func(t *testing.T) {
		in := []Face{
			{Name: "Alice", X: 0.4, Y: 0.35, W: 0.2, H: 0.3},
			{Name: "Alice", X: 0.4, Y: 0.35, W: 0.2, H: 0.3},
		}
		if out := DedupFaces(in); len(out) != 1 {
			t.Errorf("want 1, got %d", len(out))
		}
	})
	t.Run("DifferentPeopleKept", func(t *testing.T) {
		in := []Face{
			{Name: "Alice", X: 0.4, Y: 0.35, W: 0.2, H: 0.3},
			{Name: "Bob", X: 0.41, Y: 0.36, W: 0.2, H: 0.3},
		}
		if out := DedupFaces(in); len(out) != 2 {
			t.Errorf("overlapping different people must both be kept, got %d", len(out))
		}
	})
	t.Run("CaseInsensitiveName", func(t *testing.T) {
		in := []Face{
			{Name: "Alice", X: 0.4, Y: 0.35, W: 0.2, H: 0.3},
			{Name: "alice", X: 0.4, Y: 0.35, W: 0.2, H: 0.3},
		}
		if out := DedupFaces(in); len(out) != 1 {
			t.Errorf("same name differing only in case must merge, got %d", len(out))
		}
	})
}

const xmpFacesHeader = `<?xml version="1.0"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/" xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"
 xmlns:tiff="http://ns.adobe.com/tiff/1.0/"
 xmlns:mwg-rs="http://www.metadataworkinggroup.com/schemas/regions/"
 xmlns:rdfs="http://www.w3.org/2000/01/rdf-schema#"
 xmlns:stArea="http://ns.adobe.com/xmp/sType/Area#"
 xmlns:stDim="http://ns.adobe.com/xmp/sType/Dimensions#"
 xmlns:Iptc4xmpExt="http://iptc.org/std/Iptc4xmpExt/2008-02-29/"
 xmlns:acdsee-rs="http://ns.acdsee.com/regions/"
 xmlns:acdsee-stArea="http://ns.acdsee.com/sType/Area#"
 xmlns:acdsee-stDim="http://ns.acdsee.com/sType/Dimensions#"
 xmlns:MP="http://ns.microsoft.com/photo/1.2/"
 xmlns:MPRI="http://ns.microsoft.com/photo/1.2/t/RegionInfo#"
 xmlns:MPReg="http://ns.microsoft.com/photo/1.2/t/Region#">
 <rdf:RDF><rdf:Description rdf:about="">`

const xmpFacesFooter = `</rdf:Description></rdf:RDF></x:xmpmeta>`

func TestXmpDocument_Faces_MWG(t *testing.T) {
	body := xmpFacesHeader + `
  <mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:AppliedToDimensions stDim:w="4000" stDim:h="3000" stDim:unit="pixel"/>
   <mwg-rs:RegionList><rdf:Bag>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Alice</mwg-rs:Name>
     <mwg-rs:Type>Face</mwg-rs:Type>
     <mwg-rs:Area stArea:x="0.5" stArea:y="0.5" stArea:w="0.2" stArea:h="0.3" stArea:unit="normalized"/>
    </rdf:li>
   </rdf:Bag></mwg-rs:RegionList>
  </mwg-rs:Regions>` + xmpFacesFooter

	faces := loadXmpString(t, body).Faces(1)
	if len(faces) != 1 {
		t.Fatalf("want 1 face, got %d", len(faces))
	}
	f := faces[0]
	if f.Name != "Alice" || !almost(f.X, 0.4) || !almost(f.Y, 0.35) || !almost(f.W, 0.2) || !almost(f.H, 0.3) {
		t.Errorf("got %+v", f)
	}
}

// TestXmpDocument_Faces_LightroomNestedDescription verifies MWG attributes on nested RDF descriptions.
func TestXmpDocument_Faces_LightroomNestedDescription(t *testing.T) {
	body := xmpFacesHeader + `
  <mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:AppliedToDimensions stDim:w="6000" stDim:h="4000" stDim:unit="pixel"/>
   <mwg-rs:RegionList><rdf:Bag>
    <rdf:li>
     <rdf:Description mwg-rs:Rotation="0.00000" mwg-rs:Name="Anja" mwg-rs:Type="Face">
      <mwg-rs:Area stArea:x="0.39404" stArea:y="0.34384" stArea:w="0.04199" stArea:h="0.06305"/>
     </rdf:Description>
    </rdf:li>
    <rdf:li>
     <rdf:Description mwg-rs:Rotation="0.00000" mwg-rs:Name="Barcode123" mwg-rs:Type="BarCode">
      <mwg-rs:Area stArea:x="0.1" stArea:y="0.1" stArea:w="0.05" stArea:h="0.05"/>
     </rdf:Description>
    </rdf:li>
   </rdf:Bag></mwg-rs:RegionList>
  </mwg-rs:Regions>` + xmpFacesFooter

	faces := loadXmpString(t, body).Faces(1)
	if len(faces) != 1 {
		t.Fatalf("want 1 face, got %d", len(faces))
	}
	f := faces[0]
	if f.Name != "Anja" || !almost(f.X, 0.373045) || !almost(f.Y, 0.312315) || !almost(f.W, 0.04199) || !almost(f.H, 0.06305) {
		t.Errorf("got %+v", f)
	}
}

func TestXmpDocument_Faces_DigikamPixel(t *testing.T) {
	// digiKam-style: pixel area units resolved against AppliedToDimensions.
	body := xmpFacesHeader + `
  <mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:AppliedToDimensions stDim:w="4000" stDim:h="3000"/>
   <mwg-rs:RegionList><rdf:Bag>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Carl</mwg-rs:Name>
     <mwg-rs:Type>Face</mwg-rs:Type>
     <mwg-rs:Area stArea:x="2000" stArea:y="1500" stArea:w="400" stArea:h="600" stArea:unit="pixel"/>
    </rdf:li>
   </rdf:Bag></mwg-rs:RegionList>
  </mwg-rs:Regions>` + xmpFacesFooter

	faces := loadXmpString(t, body).Faces(1)
	if len(faces) != 1 {
		t.Fatalf("want 1 face, got %d", len(faces))
	}
	f := faces[0]
	if f.Name != "Carl" || !almost(f.X, 0.45) || !almost(f.Y, 0.4) || !almost(f.W, 0.1) || !almost(f.H, 0.2) {
		t.Errorf("got %+v", f)
	}
}

// TestXmpDocument_Faces_MWGEdgeCases verifies optional MWG geometry and names.
func TestXmpDocument_Faces_MWGEdgeCases(t *testing.T) {
	body := xmpFacesHeader + `
  <Iptc4xmpExt:PersonInImage><rdf:Bag><rdf:li>Referenced Person</rdf:li></rdf:Bag></Iptc4xmpExt:PersonInImage>
  <mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:AppliedToDimensions stDim:w="4000" stDim:h="2000" stDim:unit="pixel"/>
   <mwg-rs:RegionList><rdf:Bag>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Title>Title Person</mwg-rs:Title><mwg-rs:Type>Face</mwg-rs:Type>
     <mwg-rs:Area stArea:x="0.2" stArea:y="0.2" stArea:w="0.1" stArea:h="0.2"/>
    </rdf:li>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Type>Face</mwg-rs:Type><rdfs:seeAlso rdf:resource="Iptc4xmpExt:PersonInImage"/>
     <mwg-rs:Area stArea:x="0.4" stArea:y="0.2" stArea:w="0.1" stArea:h="0.2"/>
    </rdf:li>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Type>Face</mwg-rs:Type>
     <mwg-rs:Extensions><Iptc4xmpExt:PersonInImage>Extension Person</Iptc4xmpExt:PersonInImage></mwg-rs:Extensions>
     <mwg-rs:Area stArea:x="0.6" stArea:y="0.2" stArea:w="0.1" stArea:h="0.2"/>
    </rdf:li>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Circle Person</mwg-rs:Name><mwg-rs:Type>Face</mwg-rs:Type>
     <mwg-rs:Area stArea:x="0.5" stArea:y="0.5" stArea:d="0.2" stArea:unit="normalized"/>
    </rdf:li>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Rotated Person</mwg-rs:Name><mwg-rs:Type>Face</mwg-rs:Type><mwg-rs:Rotation>1.5707963</mwg-rs:Rotation>
     <mwg-rs:Area stArea:x="0.8" stArea:y="0.6" stArea:w="0.2" stArea:h="0.2"/>
    </rdf:li>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Invalid Rotation</mwg-rs:Name><mwg-rs:Type>Face</mwg-rs:Type><mwg-rs:Rotation>invalid</mwg-rs:Rotation>
     <mwg-rs:Area stArea:x="0.2" stArea:y="0.8" stArea:w="0.1" stArea:h="0.1"/>
    </rdf:li>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Untyped Person</mwg-rs:Name>
     <mwg-rs:Area stArea:x="0.9" stArea:y="0.9" stArea:w="0.1" stArea:h="0.1"/>
    </rdf:li>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Barcode Object</mwg-rs:Name><mwg-rs:Type>BarCode</mwg-rs:Type>
     <mwg-rs:Area stArea:x="0.1" stArea:y="0.9" stArea:w="0.1" stArea:h="0.1"/>
    </rdf:li>
   </rdf:Bag></mwg-rs:RegionList>
  </mwg-rs:Regions>` + xmpFacesFooter

	faces := loadXmpString(t, body).Faces(1)
	if len(faces) != 7 {
		t.Fatalf("want 7 faces, got %d: %+v", len(faces), faces)
	}

	byName := make(map[string]Face, len(faces))
	for _, parsed := range faces {
		byName[parsed.Name] = parsed
	}

	// mwg-rs:Type is optional, so an untyped region is imported; only a region
	// that explicitly declares a non-face type is excluded.
	for _, name := range []string{"Title Person", "Referenced Person", "Extension Person", "Circle Person", "Rotated Person", "Invalid Rotation", "Untyped Person"} {
		if _, exists := byName[name]; !exists {
			t.Errorf("missing resolved face name %q: %+v", name, faces)
		}
	}
	if _, exists := byName["Barcode Object"]; exists {
		t.Errorf("an explicit non-face type must be excluded: %+v", faces)
	}
	if circle := byName["Circle Person"]; !almost(circle.W, 0.1) || !almost(circle.H, 0.2) {
		t.Errorf("circle got %+v", circle)
	}
	if rotated := byName["Rotated Person"]; !almost(rotated.W, 0.1) || !almost(rotated.H, 0.4) {
		t.Errorf("rotated rectangle got %+v", rotated)
	}
	if invalid := byName["Invalid Rotation"]; !almost(invalid.W, 0.1) || !almost(invalid.H, 0.1) {
		t.Errorf("invalid rotation must be treated as zero, got %+v", invalid)
	}
}

// TestXmpDocument_Faces_ACDSee verifies DLY and ALG face regions.
func TestXmpDocument_Faces_ACDSee(t *testing.T) {
	body := xmpFacesHeader + `
  <acdsee-rs:Regions rdf:parseType="Resource">
   <acdsee-rs:AppliedToDimensions acdsee-stDim:w="4000" acdsee-stDim:h="2000" acdsee-stDim:unit="pixel"/>
   <acdsee-rs:RegionList><rdf:Seq>
    <rdf:li rdf:parseType="Resource">
     <acdsee-rs:Name>DLY Person</acdsee-rs:Name><acdsee-rs:Type>Face</acdsee-rs:Type>
     <acdsee-rs:DLYArea acdsee-stArea:x="0.3" acdsee-stArea:y="0.4" acdsee-stArea:w="0.2" acdsee-stArea:h="0.3"/>
     <acdsee-rs:ALGArea acdsee-stArea:x="0.8" acdsee-stArea:y="0.8" acdsee-stArea:w="0.1" acdsee-stArea:h="0.1"/>
    </rdf:li>
    <rdf:li rdf:parseType="Resource">
     <acdsee-rs:Name>ALG Person</acdsee-rs:Name><acdsee-rs:Type>Face</acdsee-rs:Type>
     <acdsee-rs:ALGArea acdsee-stArea:x="0.7" acdsee-stArea:y="0.6" acdsee-stArea:w="0.1" acdsee-stArea:h="0.2"/>
    </rdf:li>
    <rdf:li rdf:parseType="Resource">
     <acdsee-rs:Name>Chair</acdsee-rs:Name><acdsee-rs:Type>Object</acdsee-rs:Type>
     <acdsee-rs:DLYArea acdsee-stArea:x="0.5" acdsee-stArea:y="0.5" acdsee-stArea:w="0.2" acdsee-stArea:h="0.2"/>
    </rdf:li>
   </rdf:Seq></acdsee-rs:RegionList>
  </acdsee-rs:Regions>` + xmpFacesFooter

	faces := loadXmpString(t, body).Faces(1)
	if len(faces) != 2 {
		t.Fatalf("want 2 ACDSee faces, got %d: %+v", len(faces), faces)
	}
	if faces[0].Name != "DLY Person" || !almost(faces[0].X, 0.2) || !almost(faces[0].Y, 0.25) {
		t.Errorf("DLY region got %+v", faces[0])
	}
	if faces[1].Name != "ALG Person" || !almost(faces[1].X, 0.65) || !almost(faces[1].Y, 0.5) {
		t.Errorf("ALG region got %+v", faces[1])
	}
}

// TestXmpDocument_Faces_ACDSeePixel verifies pixel-unit ACDSee areas resolved
// against the ACDSee applied dimensions.
func TestXmpDocument_Faces_ACDSeePixel(t *testing.T) {
	body := xmpFacesHeader + `
  <acdsee-rs:Regions rdf:parseType="Resource">
   <acdsee-rs:AppliedToDimensions acdsee-stDim:w="4000" acdsee-stDim:h="2000" acdsee-stDim:unit="pixel"/>
   <acdsee-rs:RegionList><rdf:Seq>
    <rdf:li rdf:parseType="Resource">
     <acdsee-rs:Name>Pixel Person</acdsee-rs:Name><acdsee-rs:Type>Face</acdsee-rs:Type>
     <acdsee-rs:DLYArea acdsee-stArea:x="2000" acdsee-stArea:y="1000" acdsee-stArea:w="400" acdsee-stArea:h="600" acdsee-stArea:unit="pixel"/>
    </rdf:li>
   </rdf:Seq></acdsee-rs:RegionList>
  </acdsee-rs:Regions>` + xmpFacesFooter

	faces := loadXmpString(t, body).Faces(1)
	if len(faces) != 1 {
		t.Fatalf("want 1 pixel ACDSee face, got %d: %+v", len(faces), faces)
	}
	// center (2000,1000) size (400,600)px against 4000x2000 -> center (0.5,0.5)
	// size (0.1,0.3); top-left (0.45,0.35).
	f := faces[0]
	if f.Name != "Pixel Person" || !almost(f.X, 0.45) || !almost(f.Y, 0.35) || !almost(f.W, 0.1) || !almost(f.H, 0.3) {
		t.Errorf("got %+v", f)
	}
}

// TestXmpDocument_Faces_SeeAlsoAmbiguous verifies that a seeAlso PersonInImage
// reference with more than one candidate name resolves to an unnamed region.
func TestXmpDocument_Faces_SeeAlsoAmbiguous(t *testing.T) {
	body := xmpFacesHeader + `
  <Iptc4xmpExt:PersonInImage><rdf:Bag><rdf:li>Person A</rdf:li><rdf:li>Person B</rdf:li></rdf:Bag></Iptc4xmpExt:PersonInImage>
  <mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:AppliedToDimensions stDim:w="4000" stDim:h="2000" stDim:unit="pixel"/>
   <mwg-rs:RegionList><rdf:Bag>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Type>Face</mwg-rs:Type><rdfs:seeAlso rdf:resource="Iptc4xmpExt:PersonInImage"/>
     <mwg-rs:Area stArea:x="0.4" stArea:y="0.2" stArea:w="0.1" stArea:h="0.2"/>
    </rdf:li>
   </rdf:Bag></mwg-rs:RegionList>
  </mwg-rs:Regions>` + xmpFacesFooter

	faces := loadXmpString(t, body).Faces(1)
	if len(faces) != 1 {
		t.Fatalf("want 1 face, got %d: %+v", len(faces), faces)
	}
	if faces[0].Name != "" {
		t.Errorf("ambiguous seeAlso must yield an unnamed region, got %q", faces[0].Name)
	}
}

// TestRotatedRegionSize verifies the axis-aligned bounds of a rotated region.
func TestRotatedRegionSize(t *testing.T) {
	if w, h := rotatedRegionSize(800, 400, 0); !almost(w, 800) || !almost(h, 400) {
		t.Errorf("zero rotation must pass through, got %v %v", w, h)
	}
	if w, h := rotatedRegionSize(800, 400, math.Pi/2); !almost(w, 400) || !almost(h, 800) {
		t.Errorf("90deg must swap the bounds, got %v %v", w, h)
	}
	pw, ph := rotatedRegionSize(800, 400, math.Pi/2)
	nw, nh := rotatedRegionSize(800, 400, -math.Pi/2)
	if !almost(pw, nw) || !almost(ph, nh) {
		t.Errorf("negative rotation must match positive bounds, got %v %v vs %v %v", nw, nh, pw, ph)
	}
}

func TestXmpDocument_Faces_MP(t *testing.T) {
	body := xmpFacesHeader + `
  <MP:RegionInfo rdf:parseType="Resource"><MPRI:Regions><rdf:Bag>
   <rdf:li MPReg:Rectangle="0.3, 0.2, 0.1, 0.15" MPReg:PersonDisplayName="Cara"/>
  </rdf:Bag></MPRI:Regions></MP:RegionInfo>` + xmpFacesFooter

	faces := loadXmpString(t, body).Faces(1)
	if len(faces) != 1 {
		t.Fatalf("want 1 face, got %d", len(faces))
	}
	f := faces[0]
	if f.Name != "Cara" || !almost(f.X, 0.3) || !almost(f.Y, 0.2) || !almost(f.W, 0.1) || !almost(f.H, 0.15) {
		t.Errorf("got %+v", f)
	}
}

func TestXmpDocument_Faces_UnnamedAndNonFace(t *testing.T) {
	body := xmpFacesHeader + `
  <mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:RegionList><rdf:Bag>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Type>Face</mwg-rs:Type>
     <mwg-rs:Area stArea:x="0.5" stArea:y="0.5" stArea:w="0.2" stArea:h="0.2"/>
    </rdf:li>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Barcode123</mwg-rs:Name>
     <mwg-rs:Type>BarCode</mwg-rs:Type>
     <mwg-rs:Area stArea:x="0.1" stArea:y="0.1" stArea:w="0.1" stArea:h="0.1"/>
    </rdf:li>
   </rdf:Bag></mwg-rs:RegionList>
  </mwg-rs:Regions>` + xmpFacesFooter

	faces := loadXmpString(t, body).Faces(1)
	if len(faces) != 1 {
		t.Fatalf("want 1 face (unnamed kept, barcode skipped), got %d", len(faces))
	}
	if faces[0].Name != "" {
		t.Errorf("want unnamed face, got %q", faces[0].Name)
	}
}

func TestXmpDocument_Faces_None(t *testing.T) {
	if faces := loadXmpString(t, xmpFacesHeader+xmpFacesFooter).Faces(1); len(faces) != 0 {
		t.Errorf("want 0 faces, got %d", len(faces))
	}
}

func TestListItemExpr(t *testing.T) {
	doc := loadXmpString(t, regionListXMP(`<mwg-rs:RegionList>
  <rdf:Seq><rdf:li>Seq</rdf:li></rdf:Seq>
  <rdf:Bag><rdf:li>Bag</rdf:li></rdf:Bag>
 </mwg-rs:RegionList>`))

	t.Run("BagBeforeSeq", func(t *testing.T) {
		var items []string
		for _, n := range selectAll(doc.doc, listItemExpr("mwg-rs:RegionList")) {
			items = append(items, n.InnerText())
		}
		assert.Equal(t, []string{"Bag", "Seq"}, items)
	})
	t.Run("RegionLists", func(t *testing.T) {
		for _, exprs := range [][]*xpath.Expr{xmpRegionListLi, xmpMPRegionLi, xmpAcdRegionLi, xmpRegionContainer} {
			for _, expr := range exprs {
				assert.NotContains(t, expr.String(), "|")
			}
		}
	})
	t.Run("NoMatch", func(t *testing.T) {
		assert.Empty(t, selectAll(doc.doc, listItemExpr("MPRI:Regions")))
	})
	t.Run("PanicsOnUnknownPrefix", func(t *testing.T) {
		assert.Panics(t, func() { listItemExpr("bogus:List") })
	})
}

func TestMatchesAny(t *testing.T) {
	for name, element := range map[string]string{
		"MWG":       `<mwg-rs:RegionList/>`,
		"Microsoft": `<MPRI:Regions/>`,
		"ACDSee":    `<acdsee-rs:RegionList/>`,
	} {
		t.Run(name, func(t *testing.T) {
			doc := loadXmpString(t, regionListXMP(element))
			assert.True(t, matchesAny(doc.doc, xmpRegionContainer))
			assert.True(t, doc.FaceRegions(FaceOptions{}).Declared)
		})
	}

	t.Run("StopsAtFirstMatch", func(t *testing.T) {
		allocs := func(n int) float64 {
			doc := loadXmpString(t, regionListXMP(strings.Repeat(`<mwg-rs:RegionList/>`, n)))
			return testing.AllocsPerRun(5, func() { matchesAny(doc.doc, xmpRegionContainer) })
		}
		assert.InDelta(t, allocs(1), allocs(50), 10)
	})
	t.Run("NoMatch", func(t *testing.T) {
		assert.False(t, matchesAny(loadXmpString(t, regionListXMP("")).doc, xmpRegionContainer))
	})
}

func TestXmpDocument_PersonInImage(t *testing.T) {
	// load returns a document with the given Bag and Seq person names.
	load := func(bag, seq string) *XmpDocument {
		return loadXmpString(t, regionListXMP(`<Iptc4xmpExt:PersonInImage><rdf:Bag>`+bag+`</rdf:Bag></Iptc4xmpExt:PersonInImage>
 <Iptc4xmpExt:PersonInImage><rdf:Seq>`+seq+`</rdf:Seq></Iptc4xmpExt:PersonInImage>`))
	}

	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, "Jane Doe", load(`<rdf:li>Jane Doe</rdf:li>`, `<rdf:li>Jane Doe</rdf:li>`).personInImage())
	})
	t.Run("Ambiguous", func(t *testing.T) {
		assert.Equal(t, "", load(`<rdf:li>Jane Doe</rdf:li>`, `<rdf:li>John Doe</rdf:li>`).personInImage())
	})
	t.Run("None", func(t *testing.T) {
		assert.Equal(t, "", load("", "").personInImage())
	})
}

func TestXmpDocument_FaceRegions_PersonReference(t *testing.T) {
	// load returns a document with regions that refer to the listed person.
	load := func(regions, persons int) *XmpDocument {
		return loadXmpString(t, regionListXMP(`<Iptc4xmpExt:PersonInImage><rdf:Bag>`+strings.Repeat(`<rdf:li>Jane Doe</rdf:li>`, persons)+`</rdf:Bag></Iptc4xmpExt:PersonInImage>
 <mwg-rs:RegionList><rdf:Bag>`+strings.Repeat(`<rdf:li><rdfs:seeAlso rdf:resource="Iptc4xmpExt:PersonInImage"/>`+
			`<mwg-rs:Area stArea:x="0.5" stArea:y="0.5" stArea:w="0.1" stArea:h="0.1"/></rdf:li>`, regions)+`</rdf:Bag></mwg-rs:RegionList>`))
	}

	t.Run("Name", func(t *testing.T) {
		if faces := load(2, 2).FaceRegions(FaceOptions{}).Faces; assert.Len(t, faces, 1) {
			assert.Equal(t, "Jane Doe", faces[0].Name)
		}
	})
	t.Run("ResolvedOncePerDocument", func(t *testing.T) {
		// cost returns the allocations that additional list entries add.
		cost := func(regions int) float64 {
			allocs := func(persons int) float64 {
				doc := load(regions, persons)
				return testing.AllocsPerRun(5, func() { doc.FaceRegions(FaceOptions{}) })
			}
			return allocs(50) - allocs(1)
		}
		assert.Less(t, cost(10), 2*cost(1))
	})
	t.Run("CleanedOncePerDocument", func(t *testing.T) {
		long := "J;" + strings.Repeat("a", 256*1024) + "\u00e9"
		// doc returns a document with regions that refer to a long person name.
		doc := func(regions int) *XmpDocument {
			return loadXmpString(t, regionListXMP(`<Iptc4xmpExt:PersonInImage><rdf:Bag><rdf:li>`+long+`</rdf:li></rdf:Bag></Iptc4xmpExt:PersonInImage>
 <mwg-rs:RegionList><rdf:Bag>`+strings.Repeat(`<rdf:li><rdfs:seeAlso rdf:resource="Iptc4xmpExt:PersonInImage"/>`+
				`<mwg-rs:Area stArea:x="0.5" stArea:y="0.5" stArea:w="0.1" stArea:h="0.1"/></rdf:li>`, regions)+`</rdf:Bag></mwg-rs:RegionList>`))
		}
		if faces := doc(1).FaceRegions(FaceOptions{}).Faces; assert.Len(t, faces, 1) {
			assert.Equal(t, 160, len([]rune(faces[0].Name)), "the name is cleaned and clipped")
			assert.False(t, strings.Contains(faces[0].Name, ";"))
		}
		one, ten := doc(1), doc(10)
		assert.Less(t, allocatedBytes(func() { ten.FaceRegions(FaceOptions{}) }), 2*allocatedBytes(func() { one.FaceRegions(FaceOptions{}) }))
	})
}

// regionListXMP returns an XMP document with the given rdf:Description content
// and all namespaces that the reader knows.
func regionListXMP(body string) string {
	var ns strings.Builder
	for prefix, uri := range xmpNamespaces {
		if prefix != "xml" {
			ns.WriteString(` xmlns:` + prefix + `="` + uri + `"`)
		}
	}
	return `<rdf:RDF` + ns.String() + `><rdf:Description>` + body + `</rdf:Description></rdf:RDF>`
}

func TestFace_Valid(t *testing.T) {
	assert := func(f Face, want bool) {
		if f.Valid() != want {
			t.Errorf("Face%+v Valid()=%v, want %v", f, f.Valid(), want)
		}
	}
	assert(Face{X: 0.1, Y: 0.1, W: 0.2, H: 0.2}, true)
	assert(Face{X: 0.1, Y: 0.1, W: 0, H: 0.2}, false)    // zero width
	assert(Face{X: -0.1, Y: 0.1, W: 0.2, H: 0.2}, false) // negative origin
	assert(Face{X: 0.9, Y: 0.1, W: 0.2, H: 0.2}, false)  // exceeds right edge
}

func TestXmpDocument_Orientation(t *testing.T) {
	body := xmpFacesHeader + `<tiff:Orientation>6</tiff:Orientation>` + xmpFacesFooter
	if got := loadXmpString(t, body).Orientation(); got != 6 {
		t.Errorf("orientation = %d, want 6", got)
	}
	if got := loadXmpString(t, xmpFacesHeader+xmpFacesFooter).Orientation(); got != 0 {
		t.Errorf("missing orientation = %d, want 0", got)
	}
}

func TestXMP_Faces_RotatedSidecar(t *testing.T) {
	// A sidecar carrying tiff:Orientation must rotate its region into the
	// displayed frame end-to-end via meta.XMP.
	body := xmpFacesHeader + `<tiff:Orientation>6</tiff:Orientation>
  <mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:RegionList><rdf:Bag>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Rita</mwg-rs:Name>
     <mwg-rs:Type>Face</mwg-rs:Type>
     <mwg-rs:Area stArea:x="0.5" stArea:y="0.4" stArea:w="0.1" stArea:h="0.15" stArea:unit="normalized"/>
    </rdf:li>
   </rdf:Bag></mwg-rs:RegionList>
  </mwg-rs:Regions>` + xmpFacesFooter

	tmp := t.TempDir() + "/rotated.xmp"
	if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil { //nolint:gosec // test writes a temporary fixture
		t.Fatal(err)
	}
	data, err := XMP(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Faces) != 1 {
		t.Fatalf("want 1 face, got %d", len(data.Faces))
	}
	f := data.Faces[0]
	// center (0.5,0.4) size (0.1,0.15) -> TL (0.45,0.325); rotateRect(...,6) = (0.525,0.45,0.15,0.1).
	if f.Name != "Rita" || !almost(f.X, 0.525) || !almost(f.Y, 0.45) || !almost(f.W, 0.15) || !almost(f.H, 0.10) {
		t.Errorf("got %+v", f)
	}
}

// TestXMPWithOptions_FacesFallbacks verifies dimensions and orientation from the source image.
func TestXMPWithOptions_FacesFallbacks(t *testing.T) {
	body := xmpFacesHeader + `
  <mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:RegionList><rdf:Bag>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Fallback</mwg-rs:Name><mwg-rs:Type>Face</mwg-rs:Type>
     <mwg-rs:Area stArea:x="0.25" stArea:y="0.5" stArea:d="0.2" stArea:unit="normalized"/>
    </rdf:li>
   </rdf:Bag></mwg-rs:RegionList>
  </mwg-rs:Regions>` + xmpFacesFooter

	tmp := t.TempDir() + "/fallback.xmp"
	if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil { //nolint:gosec // test writes a temporary fixture
		t.Fatal(err)
	}
	data, err := XMPWithOptions(tmp, FaceOptions{Orientation: 2, Width: 4000, Height: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Faces) != 1 {
		t.Fatalf("want 1 face, got %d", len(data.Faces))
	}
	f := data.Faces[0]
	if f.Name != "Fallback" || !almost(f.X, 0.7) || !almost(f.Y, 0.4) || !almost(f.W, 0.1) || !almost(f.H, 0.2) {
		t.Errorf("got %+v", f)
	}
}

func TestXMP_Faces_SidecarFixtures(t *testing.T) {
	// Exercises the real .xmp sidecar fixtures end-to-end through meta.XMP, one
	// per supported writer/schema, so the Adobe/Lightroom, digiKam, and Microsoft
	// region formats are each covered by an actual file (not only inline XMP).
	// The expected values are displayed-orientation top-left rectangles.
	cases := []struct {
		name string
		path string
		want Face
	}{
		{
			// center (0.4,0.35) size (0.12,0.16) -> top-left (0.34,0.27).
			name: "AdobeLightroomMWG",
			path: "testdata/faces/adobe-mwg.xmp",
			want: Face{Name: "Diana", X: 0.34, Y: 0.27, W: 0.12, H: 0.16},
		},
		{
			// center (0.6,0.5) size (0.1,0.15) -> top-left (0.55,0.425).
			name: "DigikamMWG",
			path: "testdata/faces/digikam-mwg.xmp",
			want: Face{Name: "Carl", X: 0.55, Y: 0.425, W: 0.1, H: 0.15},
		},
		{
			name: "MicrosoftMP",
			path: "testdata/faces/microsoft-mp.xmp",
			want: Face{Name: "Cara", X: 0.3, Y: 0.2, W: 0.1, H: 0.15},
		},
		{
			// Orientation 6 without MWG faces maps the Microsoft rectangle like orientation 8.
			name: "MicrosoftMPRotated",
			path: "testdata/faces/mp-rotated.xmp",
			want: Face{Name: "Cara", X: 0.2, Y: 0.6, W: 0.15, H: 0.3},
		},
		{
			// Orientation 8 with an MWG face: both copies map like MWG regions and merge into one.
			name: "MwgAndMicrosoftRotated",
			path: "testdata/faces/mwg-mp-rotated.xmp",
			want: Face{Name: "Cara", X: 0.2, Y: 0.6, W: 0.15, H: 0.3},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := XMP(tc.path)
			if err != nil {
				t.Fatalf("XMP(%s): %v", tc.path, err)
			}
			if len(data.Faces) != 1 {
				t.Fatalf("want 1 face, got %d (%+v)", len(data.Faces), data.Faces)
			}
			f := data.Faces[0]
			if f.Name != tc.want.Name || !almost(f.X, tc.want.X) || !almost(f.Y, tc.want.Y) || !almost(f.W, tc.want.W) || !almost(f.H, tc.want.H) {
				t.Errorf("got %+v, want %+v", f, tc.want)
			}
		})
	}
}

func TestParseFloat32(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		v, ok := parseFloat32(" 0.5 ")
		if !ok || !almost(v, 0.5) {
			t.Errorf("got %v %v", v, ok)
		}
	})
	t.Run("Empty", func(t *testing.T) {
		if _, ok := parseFloat32("  "); ok {
			t.Error("empty must fail")
		}
	})
	t.Run("NonNumeric", func(t *testing.T) {
		if _, ok := parseFloat32("abc"); ok {
			t.Error("non-numeric must fail")
		}
	})
	t.Run("NotFinite", func(t *testing.T) {
		for _, s := range []string{"NaN", "Inf", "-Inf", "+infinity", "1e39"} {
			if v, ok := parseFloat32(s); ok || v != 0 {
				t.Errorf("%s must fail, got %v %v", s, v, ok)
			}
		}
	})
}

func TestClampUnit(t *testing.T) {
	if clampUnit(-0.1) != 0 {
		t.Error("negative must clamp to 0")
	}
	if clampUnit(1.5) != 1 {
		t.Error(">1 must clamp to 1")
	}
	if !almost(clampUnit(0.3), 0.3) {
		t.Error("in-range must pass through")
	}
}

// TestXmpDocument_FaceRegions verifies the flags that decide whether an empty
// region set may be treated as authoritative.
func TestXmpDocument_FaceRegions(t *testing.T) {
	t.Run("DeclaredWithFaces", func(t *testing.T) {
		body := xmpFacesHeader + `
  <mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:AppliedToDimensions stDim:w="4000" stDim:h="2000"/>
   <mwg-rs:RegionList><rdf:Bag>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Ada</mwg-rs:Name><mwg-rs:Type>Face</mwg-rs:Type>
     <mwg-rs:Area stArea:x="0.5" stArea:y="0.5" stArea:w="0.1" stArea:h="0.2"/>
    </rdf:li>
   </rdf:Bag></mwg-rs:RegionList>
  </mwg-rs:Regions>` + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{Orientation: 1})
		if !regions.Declared || regions.Partial || len(regions.Faces) != 1 {
			t.Fatalf("got %+v", regions)
		}
	})
	t.Run("DeclaredButEmpty", func(t *testing.T) {
		body := xmpFacesHeader + `
  <mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:RegionList><rdf:Bag/></mwg-rs:RegionList>
  </mwg-rs:Regions>` + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{Orientation: 1})
		if !regions.Declared {
			t.Error("an empty region container must still be declared")
		}
		if regions.Partial || len(regions.Faces) != 0 {
			t.Fatalf("got %+v", regions)
		}
	})
	t.Run("NotDeclared", func(t *testing.T) {
		body := xmpFacesHeader + `<tiff:Orientation>1</tiff:Orientation>` + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{Orientation: 1})
		if regions.Declared || regions.Partial || len(regions.Faces) != 0 {
			t.Fatalf("a document without a region container must not be declared: %+v", regions)
		}
	})
	t.Run("PartialUnresolvableRegion", func(t *testing.T) {
		// Pixel coordinates with neither AppliedToDimensions nor source
		// dimensions cannot be normalized, so the parse is partial.
		body := xmpFacesHeader + `
  <mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:RegionList><rdf:Bag>
    <rdf:li rdf:parseType="Resource">
     <mwg-rs:Name>Ada</mwg-rs:Name><mwg-rs:Type>Face</mwg-rs:Type>
     <mwg-rs:Area stArea:x="1000" stArea:y="800" stArea:w="400" stArea:h="400" stArea:unit="pixel"/>
    </rdf:li>
   </rdf:Bag></mwg-rs:RegionList>
  </mwg-rs:Regions>` + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{Orientation: 1})
		if !regions.Declared || !regions.Partial {
			t.Fatalf("an unresolvable region must be declared and partial: %+v", regions)
		}
		if len(regions.Faces) != 0 {
			t.Fatalf("got %+v", regions.Faces)
		}
		// The same document resolves once the source dimensions are known.
		resolved := loadXmpString(t, body).FaceRegions(FaceOptions{Orientation: 1, Width: 4000, Height: 3000})
		if resolved.Partial || len(resolved.Faces) != 1 {
			t.Fatalf("got %+v", resolved)
		}
	})
}

// mwgRegionItems returns n MWG region items with distinct areas, or identical ones if same is set.
func mwgRegionItems(n int, same bool) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		x, y := 0.5, 0.5
		if !same {
			x, y = 0.05+float64(i%30)*0.03, 0.05+float64(i/30)*0.02
		}
		fmt.Fprintf(&b, `<rdf:li><mwg-rs:Area stArea:x="%.4f" stArea:y="%.4f" stArea:w="0.01" stArea:h="0.01"/></rdf:li>`, x, y)
	}
	return b.String()
}

// mwgRegionList returns a region list with the given items.
func mwgRegionList(items string) string {
	return `<mwg-rs:Regions><mwg-rs:RegionList><rdf:Bag>` + items + `</rdf:Bag></mwg-rs:RegionList></mwg-rs:Regions>`
}

func TestXmpDocument_FaceRegions_Limits(t *testing.T) {
	t.Run("NestedItemsSkipped", func(t *testing.T) {
		nested := `<rdf:li><mwg-rs:Name>Outer</mwg-rs:Name><mwg-rs:Area stArea:x="0.2" stArea:y="0.2" stArea:w="0.1" stArea:h="0.1"/>` +
			mwgRegionList(`<rdf:li><mwg-rs:Name>Inner</mwg-rs:Name><mwg-rs:Area stArea:x="0.7" stArea:y="0.7" stArea:w="0.1" stArea:h="0.1"/></rdf:li>`) +
			`</rdf:li>`
		regions := loadXmpString(t, regionListXMP(mwgRegionList(nested))).FaceRegions(FaceOptions{})
		if assert.Len(t, regions.Faces, 1) {
			assert.Equal(t, "Outer", regions.Faces[0].Name)
		}
		assert.True(t, regions.Declared)
		assert.True(t, regions.Partial)
		assert.False(t, regions.Limited, "skipped nested items are not left out by the limit")
		assert.Equal(t, 1, regions.Found)
	})
	t.Run("NestedAcrossDialectsSkipped", func(t *testing.T) {
		mp := `<MP:RegionInfo><MPRI:Regions><rdf:Bag><rdf:li MPReg:Rectangle="0.9, 0.9, 0.05, 0.05" MPReg:PersonDisplayName="Inner"/></rdf:Bag></MPRI:Regions></MP:RegionInfo>`
		nested := `<rdf:li><mwg-rs:Name>Outer</mwg-rs:Name><mwg-rs:Area stArea:x="0.2" stArea:y="0.2" stArea:w="0.1" stArea:h="0.1"/>` +
			`<mwg-rs:Extensions>` + mp + `</mwg-rs:Extensions></rdf:li>`
		regions := loadXmpString(t, regionListXMP(mwgRegionList(nested))).FaceRegions(FaceOptions{})
		if assert.Len(t, regions.Faces, 1) {
			assert.Equal(t, "Outer", regions.Faces[0].Name)
		}
		assert.True(t, regions.Partial)
	})
	t.Run("ItemsAtLimit", func(t *testing.T) {
		regions := loadXmpString(t, regionListXMP(mwgRegionList(mwgRegionItems(MaxFaceRegions, false)))).FaceRegions(FaceOptions{})
		assert.Len(t, regions.Faces, MaxFaceRegions)
		assert.False(t, regions.Partial)
		assert.False(t, regions.Limited)
		assert.Equal(t, MaxFaceRegions, regions.Found)
	})
	t.Run("ItemsExceedLimit", func(t *testing.T) {
		regions := loadXmpString(t, regionListXMP(mwgRegionList(mwgRegionItems(MaxFaceRegions+1, true)))).FaceRegions(FaceOptions{})
		assert.Len(t, regions.Faces, 1)
		assert.True(t, regions.Declared)
		assert.True(t, regions.Partial)
		assert.True(t, regions.Limited)
		assert.Equal(t, MaxFaceRegions+1, regions.Found, "items beyond the limit are counted")
	})
	t.Run("ItemsFarBeyondLimitCounted", func(t *testing.T) {
		regions := loadXmpString(t, regionListXMP(mwgRegionList(mwgRegionItems(MaxFaceRegions+234, false)))).FaceRegions(FaceOptions{})
		assert.Len(t, regions.Faces, MaxFaceRegions)
		assert.True(t, regions.Limited)
		assert.Equal(t, MaxFaceRegions+234, regions.Found)
	})
	t.Run("FacesExceedLimit", func(t *testing.T) {
		mp := `<MP:RegionInfo><MPRI:Regions><rdf:Bag><rdf:li MPReg:Rectangle="0.9, 0.9, 0.05, 0.05" MPReg:PersonDisplayName="Last"/></rdf:Bag></MPRI:Regions></MP:RegionInfo>`
		regions := loadXmpString(t, regionListXMP(mwgRegionList(mwgRegionItems(MaxFaceRegions, false))+mp)).FaceRegions(FaceOptions{})
		if assert.Len(t, regions.Faces, MaxFaceRegions) {
			assert.InDelta(t, 0.045, regions.Faces[0].X, 0.001, "the first faces are kept")
			assert.Empty(t, regions.Faces[MaxFaceRegions-1].Name, "the last face is left out")
		}
		assert.True(t, regions.Partial)
		assert.True(t, regions.Limited, "faces left out after deduplication count as limited")
		assert.Equal(t, MaxFaceRegions+1, regions.Found)
	})
	t.Run("MicrosoftItemsExceedLimit", func(t *testing.T) {
		items := strings.Repeat(`<rdf:li MPReg:Rectangle="0.5, 0.5, 0.05, 0.05"/>`, MaxFaceRegions) + `<rdf:li MPReg:Rectangle="0.1, 0.1, 0.05, 0.05"/>`
		mp := `<MP:RegionInfo><MPRI:Regions><rdf:Bag>` + items + `</rdf:Bag></MPRI:Regions></MP:RegionInfo>`
		regions := loadXmpString(t, regionListXMP(mp)).FaceRegions(FaceOptions{})
		assert.Len(t, regions.Faces, 1)
		assert.True(t, regions.Partial)
		assert.True(t, regions.Limited)
		assert.Equal(t, MaxFaceRegions+1, regions.Found)
	})
	t.Run("AcdSeeItemsExceedLimit", func(t *testing.T) {
		item := `<rdf:li><acdsee-rs:Type>Face</acdsee-rs:Type><acdsee-rs:DLYArea acdsee-stArea:x="0.5" acdsee-stArea:y="0.5" acdsee-stArea:w="0.05" acdsee-stArea:h="0.05"/></rdf:li>`
		last := strings.ReplaceAll(item, `"0.5"`, `"0.2"`)
		acd := `<acdsee-rs:RegionInfo><acdsee-rs:RegionList><rdf:Bag>` + strings.Repeat(item, MaxFaceRegions) + last + `</rdf:Bag></acdsee-rs:RegionList></acdsee-rs:RegionInfo>`
		regions := loadXmpString(t, regionListXMP(acd)).FaceRegions(FaceOptions{})
		assert.Len(t, regions.Faces, 1)
		assert.True(t, regions.Partial)
		assert.True(t, regions.Limited)
		assert.Equal(t, MaxFaceRegions+1, regions.Found)
	})
	t.Run("LimitCountsOtherTypes", func(t *testing.T) {
		pets := strings.Repeat(`<rdf:li><mwg-rs:Type>Pet</mwg-rs:Type><mwg-rs:Area stArea:x="0.5" stArea:y="0.5" stArea:w="0.1" stArea:h="0.1"/></rdf:li>`, MaxFaceRegions)
		regions := loadXmpString(t, regionListXMP(mwgRegionList(pets+mwgRegionItems(1, true)))).FaceRegions(FaceOptions{})
		assert.Empty(t, regions.Faces)
		assert.True(t, regions.Partial)
		assert.True(t, regions.Limited)
		assert.Equal(t, MaxFaceRegions+1, regions.Found, "other region types count too")
	})
	t.Run("OtherTypesBelowLimitNotLimited", func(t *testing.T) {
		pets := strings.Repeat(`<rdf:li><mwg-rs:Type>Pet</mwg-rs:Type><mwg-rs:Area stArea:x="0.5" stArea:y="0.5" stArea:w="0.1" stArea:h="0.1"/></rdf:li>`, 5)
		regions := loadXmpString(t, regionListXMP(mwgRegionList(pets+mwgRegionItems(1, true)))).FaceRegions(FaceOptions{})
		assert.Len(t, regions.Faces, 1)
		assert.False(t, regions.Partial)
		assert.False(t, regions.Limited)
		assert.Equal(t, 6, regions.Found)
	})
}

func TestOutermostRegions(t *testing.T) {
	doc := parseXMPString(t, `<r><li id="a"><li id="b"/></li><li id="c"/><x><li id="d"/></x></r>`)
	nodes := xmlquery.Find(doc, "//li")
	require.Len(t, nodes, 4)
	a, b, c, d := nodes[0], nodes[1], nodes[2], nodes[3]

	t.Run("Success", func(t *testing.T) {
		result, found, nested := outermostRegions([]*xmlquery.Node{a, c}, []*xmlquery.Node{d})
		assert.Equal(t, [][]*xmlquery.Node{{a, c}, {d}}, result)
		assert.Equal(t, 3, found)
		assert.False(t, nested)
	})
	t.Run("NestedSkipped", func(t *testing.T) {
		result, found, nested := outermostRegions([]*xmlquery.Node{a, b, c})
		assert.Equal(t, [][]*xmlquery.Node{{a, c}}, result)
		assert.Equal(t, 2, found)
		assert.True(t, nested)
	})
	t.Run("NestedAcrossLists", func(t *testing.T) {
		result, found, nested := outermostRegions([]*xmlquery.Node{a}, []*xmlquery.Node{b})
		assert.Equal(t, [][]*xmlquery.Node{{a}, nil}, result)
		assert.Equal(t, 1, found)
		assert.True(t, nested)
	})
	t.Run("Empty", func(t *testing.T) {
		result, found, nested := outermostRegions(nil, nil)
		assert.Equal(t, [][]*xmlquery.Node{nil, nil}, result)
		assert.Zero(t, found)
		assert.False(t, nested)
	})
	t.Run("Truncated", func(t *testing.T) {
		many := parseXMPString(t, "<r>"+strings.Repeat("<li/>", MaxFaceRegions+2)+"</r>")
		items := xmlquery.Find(many, "//li")
		result, found, nested := outermostRegions(items[:MaxFaceRegions])
		assert.Len(t, result[0], MaxFaceRegions)
		assert.Equal(t, MaxFaceRegions, found)
		assert.False(t, nested)
		result, found, nested = outermostRegions(items)
		assert.Equal(t, items[:MaxFaceRegions], result[0])
		assert.Equal(t, MaxFaceRegions+2, found, "items beyond the limit are counted")
		assert.False(t, nested)
	})
	t.Run("LimitPerList", func(t *testing.T) {
		many := parseXMPString(t, "<r>"+strings.Repeat("<li/>", MaxFaceRegions+1)+"<x/></r>")
		items := xmlquery.Find(many, "//li")
		result, found, _ := outermostRegions(items, []*xmlquery.Node{xmlquery.FindOne(many, "//x")})
		assert.Len(t, result[0], MaxFaceRegions)
		assert.Len(t, result[1], 1, "each list has its own limit")
		assert.Equal(t, MaxFaceRegions+2, found)
	})
}

func TestHasAncestorIn(t *testing.T) {
	doc := parseXMPString(t, `<r><a><b/></a><c/></r>`)
	a, b, c := xmlquery.FindOne(doc, "//a"), xmlquery.FindOne(doc, "//b"), xmlquery.FindOne(doc, "//c")
	set := map[*xmlquery.Node]struct{}{a: {}}

	t.Run("Ancestor", func(t *testing.T) {
		assert.True(t, hasAncestorIn(b, set))
	})
	t.Run("Self", func(t *testing.T) {
		assert.False(t, hasAncestorIn(a, set))
	})
	t.Run("Sibling", func(t *testing.T) {
		assert.False(t, hasAncestorIn(c, set))
	})
	t.Run("EmptySet", func(t *testing.T) {
		assert.False(t, hasAncestorIn(b, nil))
	})
}

func TestXmpDocument_FaceRegions_NotFinite(t *testing.T) {
	// load returns the face regions of a document with one MWG region with the given area attributes and rotation.
	load := func(area, rotation string) FaceRegions {
		item := `<rdf:li><mwg-rs:Area ` + area + `/><mwg-rs:Rotation>` + rotation + `</mwg-rs:Rotation></rdf:li>`
		return loadXmpString(t, regionListXMP(mwgRegionList(item))).FaceRegions(FaceOptions{})
	}
	rect := `stArea:x="0.5" stArea:y="0.5" stArea:w="0.1" stArea:h="0.1"`

	t.Run("RotationIgnored", func(t *testing.T) {
		for _, rotation := range []string{"NaN", "Inf", "-Inf"} {
			regions := load(rect, rotation)
			if assert.Len(t, regions.Faces, 1, rotation) {
				assert.InDelta(t, 0.1, regions.Faces[0].W, 0.001, rotation)
			}
			assert.False(t, regions.Partial, rotation)
		}
	})
	t.Run("DiameterIgnored", func(t *testing.T) {
		regions := load(rect+` stArea:d="Inf"`, "0")
		if assert.Len(t, regions.Faces, 1) {
			assert.InDelta(t, 0.1, regions.Faces[0].H, 0.001)
		}
		assert.False(t, regions.Partial)
	})
	t.Run("CoordinateRejected", func(t *testing.T) {
		regions := load(`stArea:x="NaN" stArea:y="0.5" stArea:w="0.1" stArea:h="0.1"`, "0")
		assert.Empty(t, regions.Faces)
		assert.True(t, regions.Partial)
	})
}

// TestLimitFaces verifies that only the first MaxFaceRegions faces are kept.
func TestLimitFaces(t *testing.T) {
	faces := make([]Face, MaxFaceRegions+1)
	for i := range faces {
		faces[i] = Face{Name: fmt.Sprintf("Person %d", i)}
	}

	t.Run("AtLimit", func(t *testing.T) {
		result, cut := LimitFaces(faces[:MaxFaceRegions])
		assert.Len(t, result, MaxFaceRegions)
		assert.False(t, cut)
	})
	t.Run("ExceedsLimit", func(t *testing.T) {
		result, cut := LimitFaces(faces)
		assert.Equal(t, faces[:MaxFaceRegions], result)
		assert.True(t, cut)
	})
	t.Run("Empty", func(t *testing.T) {
		result, cut := LimitFaces(nil)
		assert.Empty(t, result)
		assert.False(t, cut)
	})
}

// TestSoleName verifies that a name is returned only when it is the only one.
func TestSoleName(t *testing.T) {
	t.Run("Single", func(t *testing.T) {
		assert.Equal(t, "Jane Doe", soleName([]string{"Jane Doe"}))
	})
	t.Run("Duplicates", func(t *testing.T) {
		assert.Equal(t, "Jane Doe", soleName([]string{"Jane Doe", "Jane Doe"}))
	})
	t.Run("Ambiguous", func(t *testing.T) {
		assert.Equal(t, "", soleName([]string{"Jane Doe", "John Doe"}))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", soleName(nil))
	})
}

// TestXmpDocument_FaceRegions_NameCleanedOnce verifies that region names are cleaned exactly once.
func TestXmpDocument_FaceRegions_NameCleanedOnce(t *testing.T) {
	doc := loadXmpString(t, regionListXMP(`<Iptc4xmpExt:PersonInImage><rdf:Bag><rdf:li>John ; Doe</rdf:li></rdf:Bag></Iptc4xmpExt:PersonInImage>
 <mwg-rs:RegionList><rdf:Bag>
  <rdf:li><mwg-rs:Name>Jane ; Doe</mwg-rs:Name><mwg-rs:Area stArea:x="0.1" stArea:y="0.5" stArea:w="0.1" stArea:h="0.1"/></rdf:li>
  <rdf:li><mwg-rs:Title>Tom ; Doe</mwg-rs:Title><mwg-rs:Area stArea:x="0.3" stArea:y="0.5" stArea:w="0.1" stArea:h="0.1"/></rdf:li>
  <rdf:li><mwg-rs:Extensions><Iptc4xmpExt:PersonInImage>Ann ; Doe</Iptc4xmpExt:PersonInImage></mwg-rs:Extensions><mwg-rs:Area stArea:x="0.5" stArea:y="0.5" stArea:w="0.1" stArea:h="0.1"/></rdf:li>
  <rdf:li><rdfs:seeAlso rdf:resource="Iptc4xmpExt:PersonInImage"/><mwg-rs:Area stArea:x="0.7" stArea:y="0.5" stArea:w="0.1" stArea:h="0.1"/></rdf:li>
 </rdf:Bag></mwg-rs:RegionList>
 <MP:RegionInfo><MPRI:Regions><rdf:Bag><rdf:li MPReg:Rectangle="0.1, 0.8, 0.05, 0.05" MPReg:PersonDisplayName="Mia ; Doe"/></rdf:Bag></MPRI:Regions></MP:RegionInfo>
 <acdsee-rs:RegionInfo><acdsee-rs:RegionList><rdf:Bag><rdf:li><acdsee-rs:Name>Leo ; Doe</acdsee-rs:Name><acdsee-rs:Type>Face</acdsee-rs:Type>`+
		`<acdsee-rs:DLYArea acdsee-stArea:x="0.5" acdsee-stArea:y="0.2" acdsee-stArea:w="0.05" acdsee-stArea:h="0.05"/></rdf:li></rdf:Bag></acdsee-rs:RegionList></acdsee-rs:RegionInfo>`))
	var names []string
	for _, f := range doc.FaceRegions(FaceOptions{}).Faces {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{"Jane  Doe", "Tom  Doe", "Ann  Doe", "John  Doe", "Mia  Doe", "Leo  Doe"}, names)
}

// TestData_FacesFound verifies that the region count and the limit flag reach the metadata.
func TestData_FacesFound(t *testing.T) {
	t.Run("Sidecar", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "regions.xmp")
		require.NoError(t, os.WriteFile(fileName, []byte(regionListXMP(mwgRegionList(mwgRegionItems(MaxFaceRegions+1, true)))), fs.ModeFile))
		data, err := XMP(fileName)
		require.NoError(t, err)
		assert.Equal(t, MaxFaceRegions+1, data.FacesFound)
		assert.True(t, data.FacesLimited)
		assert.True(t, data.FacesPartial)
	})
	t.Run("SidecarAtLimit", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "regions.xmp")
		require.NoError(t, os.WriteFile(fileName, []byte(regionListXMP(mwgRegionList(mwgRegionItems(MaxFaceRegions, true)))), fs.ModeFile))
		data, err := XMP(fileName)
		require.NoError(t, err)
		assert.Equal(t, MaxFaceRegions, data.FacesFound)
		assert.False(t, data.FacesLimited)
	})
	t.Run("ExifTool", func(t *testing.T) {
		var data Data
		require.NoError(t, data.Exiftool([]byte(`[{"ExifToolVersion":13,"RegionAreaX":[0.2,0.6],"RegionAreaY":[0.5,0.5],"RegionAreaW":[0.1,0.1],"RegionAreaH":[0.1,0.1]}]`), ""))
		assert.Equal(t, 2, data.FacesFound)
		assert.False(t, data.FacesLimited)
	})
}

// TestMpOrientation verifies which orientation maps Microsoft rectangles into the displayed frame.
func TestMpOrientation(t *testing.T) {
	t.Run("RotatedWithoutMwgFaces", func(t *testing.T) {
		assert.Equal(t, 8, mpOrientation(6, false))
		assert.Equal(t, 6, mpOrientation(8, false))
	})
	t.Run("RotatedWithMwgFaces", func(t *testing.T) {
		assert.Equal(t, 6, mpOrientation(6, true))
		assert.Equal(t, 8, mpOrientation(8, true))
	})
	t.Run("OtherOrientationsUnchanged", func(t *testing.T) {
		for _, o := range []int{0, 1, 2, 3, 4, 5, 7, 9} {
			assert.Equal(t, o, mpOrientation(o, false), "orientation %d", o)
			assert.Equal(t, o, mpOrientation(o, true), "orientation %d", o)
		}
	})
}

// TestIsFrameRegion verifies which regions count as covering the whole image.
func TestIsFrameRegion(t *testing.T) {
	t.Run("UnnamedUntypedWholeImage", func(t *testing.T) {
		assert.True(t, isFrameRegion(Face{X: 0, Y: 0, W: 1, H: 1}, ""))
		assert.True(t, isFrameRegion(Face{X: 0.02, Y: 0.01, W: 0.96, H: 0.98}, " "))
	})
	t.Run("Named", func(t *testing.T) {
		assert.False(t, isFrameRegion(Face{Name: "Jane", W: 1, H: 1}, ""))
	})
	t.Run("Typed", func(t *testing.T) {
		assert.False(t, isFrameRegion(Face{W: 1, H: 1}, "Face"))
	})
	t.Run("SmallerThanImage", func(t *testing.T) {
		assert.False(t, isFrameRegion(Face{W: 0.9, H: 1}, ""))
		assert.False(t, isFrameRegion(Face{W: 1, H: 0.9}, ""))
		assert.False(t, isFrameRegion(Face{X: 0.4, Y: 0.4, W: 0.2, H: 0.2}, ""))
	})
}

// TestXmpDocument_FaceRegions_MicrosoftRotated verifies that Microsoft rectangles on photos
// rotated by 90 or 270 degrees use the opposite rotation unless MWG face regions are present.
func TestXmpDocument_FaceRegions_MicrosoftRotated(t *testing.T) {
	mp := `<MP:RegionInfo rdf:parseType="Resource"><MPRI:Regions><rdf:Bag>
   <rdf:li MPReg:Rectangle="0.1, 0.2, 0.3, 0.15" MPReg:PersonDisplayName="Cara"/>
  </rdf:Bag></MPRI:Regions></MP:RegionInfo>`
	mwg := `<mwg-rs:Regions rdf:parseType="Resource"><mwg-rs:RegionList><rdf:Bag>
   <rdf:li rdf:parseType="Resource"><mwg-rs:Name>Cara</mwg-rs:Name><mwg-rs:Type>Face</mwg-rs:Type>
    <mwg-rs:Area stArea:x="0.25" stArea:y="0.275" stArea:w="0.3" stArea:h="0.15" stArea:unit="normalized"/></rdf:li>
  </rdf:Bag></mwg-rs:RegionList></mwg-rs:Regions>`

	t.Run("Orientation8", func(t *testing.T) {
		body := xmpFacesHeader + `<tiff:Orientation>8</tiff:Orientation>` + mp + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{})
		require.Len(t, regions.Faces, 1)
		// rotateRect(0.1, 0.2, 0.3, 0.15, 6) = (0.65, 0.1, 0.15, 0.3).
		f := regions.Faces[0]
		assert.Equal(t, "Cara", f.Name)
		assert.True(t, almost(f.X, 0.65) && almost(f.Y, 0.1) && almost(f.W, 0.15) && almost(f.H, 0.3), "got %+v", f)
		assert.True(t, regions.Declared)
		assert.False(t, regions.Partial)
	})
	t.Run("Orientation6", func(t *testing.T) {
		body := xmpFacesHeader + `<tiff:Orientation>6</tiff:Orientation>` + mp + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{})
		require.Len(t, regions.Faces, 1)
		// rotateRect(0.1, 0.2, 0.3, 0.15, 8) = (0.2, 0.6, 0.15, 0.3).
		f := regions.Faces[0]
		assert.True(t, almost(f.X, 0.2) && almost(f.Y, 0.6) && almost(f.W, 0.15) && almost(f.H, 0.3), "got %+v", f)
	})
	t.Run("Orientation3Unchanged", func(t *testing.T) {
		body := xmpFacesHeader + `<tiff:Orientation>3</tiff:Orientation>` + mp + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{})
		require.Len(t, regions.Faces, 1)
		f := regions.Faces[0]
		assert.True(t, almost(f.X, 0.6) && almost(f.Y, 0.65) && almost(f.W, 0.3) && almost(f.H, 0.15), "got %+v", f)
	})
	t.Run("WithUnresolvedMwgFace", func(t *testing.T) {
		// An MWG face region without an area still declares MWG faces.
		unresolved := `<mwg-rs:Regions rdf:parseType="Resource"><mwg-rs:RegionList><rdf:Bag>
   <rdf:li rdf:parseType="Resource"><mwg-rs:Name>Cara</mwg-rs:Name><mwg-rs:Type>Face</mwg-rs:Type></rdf:li>
  </rdf:Bag></mwg-rs:RegionList></mwg-rs:Regions>`
		body := xmpFacesHeader + `<tiff:Orientation>8</tiff:Orientation>` + unresolved + mp + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{})
		require.Len(t, regions.Faces, 1)
		assert.True(t, regions.Partial)
		f := regions.Faces[0]
		assert.True(t, almost(f.X, 0.2) && almost(f.Y, 0.6), "got %+v", f)
	})
	t.Run("WithMwgFaceAndFrameRegion", func(t *testing.T) {
		frame := `<rdf:li rdf:parseType="Resource"><mwg-rs:Area stArea:x="0.5" stArea:y="0.5" stArea:w="1" stArea:h="1" stArea:unit="normalized"/></rdf:li>
  </rdf:Bag>`
		body := xmpFacesHeader + `<tiff:Orientation>8</tiff:Orientation>` + strings.Replace(mwg, "</rdf:Bag>", frame, 1) + mp + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{})
		require.Len(t, regions.Faces, 1)
		assert.False(t, regions.Partial)
		f := regions.Faces[0]
		assert.True(t, almost(f.X, 0.2) && almost(f.Y, 0.6), "got %+v", f)
	})
	t.Run("WithMwgFaces", func(t *testing.T) {
		// Both regions describe the same face in the stored frame and merge into one.
		body := xmpFacesHeader + `<tiff:Orientation>8</tiff:Orientation>` + mwg + mp + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{})
		require.Len(t, regions.Faces, 1)
		// rotateRect(0.1, 0.2, 0.3, 0.15, 8) = (0.2, 0.6, 0.15, 0.3).
		f := regions.Faces[0]
		assert.True(t, almost(f.X, 0.2) && almost(f.Y, 0.6) && almost(f.W, 0.15) && almost(f.H, 0.3), "got %+v", f)
	})
}

// TestXmpDocument_FaceRegions_FrameRegion verifies that an unnamed, untyped region covering
// the whole image is not returned as a face and does not make the set partial.
func TestXmpDocument_FaceRegions_FrameRegion(t *testing.T) {
	frame := `<mwg-rs:Regions rdf:parseType="Resource">
   <mwg-rs:AppliedToDimensions stDim:w="3000" stDim:h="4000" stDim:unit="pixel"/>
   <mwg-rs:RegionList><rdf:Bag>
    <rdf:li rdf:parseType="Resource"><mwg-rs:Title></mwg-rs:Title>
     <mwg-rs:Area rdf:parseType="Resource"><stArea:x>0.5</stArea:x><stArea:y>0.5</stArea:y><stArea:w>1</stArea:w><stArea:h>1</stArea:h><stArea:unit>normalized</stArea:unit></mwg-rs:Area></rdf:li>
   </rdf:Bag></mwg-rs:RegionList></mwg-rs:Regions>`
	mp := `<MP:RegionInfo rdf:parseType="Resource"><MPRI:Regions><rdf:Bag>
   <rdf:li MPReg:Rectangle="0.3, 0.2, 0.1, 0.15" MPReg:PersonDisplayName="Cara"/>
  </rdf:Bag></MPRI:Regions></MP:RegionInfo>`

	t.Run("MwgSkipped", func(t *testing.T) {
		regions := loadXmpString(t, xmpFacesHeader+frame+mp+xmpFacesFooter).FaceRegions(FaceOptions{Orientation: 1})
		require.Len(t, regions.Faces, 1)
		assert.Equal(t, "Cara", regions.Faces[0].Name)
		assert.True(t, regions.Declared)
		assert.False(t, regions.Partial)
		assert.Equal(t, 2, regions.Found)
	})
	t.Run("MwgDoesNotCountForMicrosoftRegions", func(t *testing.T) {
		body := xmpFacesHeader + `<tiff:Orientation>8</tiff:Orientation>` + frame + mp + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{})
		require.Len(t, regions.Faces, 1)
		// rotateRect(0.3, 0.2, 0.1, 0.15, 6) = (0.65, 0.3, 0.15, 0.1).
		f := regions.Faces[0]
		assert.True(t, almost(f.X, 0.65) && almost(f.Y, 0.3) && almost(f.W, 0.15) && almost(f.H, 0.1), "got %+v", f)
	})
	t.Run("NamedKept", func(t *testing.T) {
		named := strings.Replace(frame, "<mwg-rs:Title></mwg-rs:Title>", "<mwg-rs:Name>Group</mwg-rs:Name>", 1)
		regions := loadXmpString(t, xmpFacesHeader+named+xmpFacesFooter).FaceRegions(FaceOptions{Orientation: 1})
		require.Len(t, regions.Faces, 1)
		assert.Equal(t, "Group", regions.Faces[0].Name)
	})
	t.Run("TypedKept", func(t *testing.T) {
		typed := strings.Replace(frame, "<mwg-rs:Title></mwg-rs:Title>", "<mwg-rs:Type>Face</mwg-rs:Type>", 1)
		regions := loadXmpString(t, xmpFacesHeader+typed+xmpFacesFooter).FaceRegions(FaceOptions{Orientation: 1})
		require.Len(t, regions.Faces, 1)
	})
	t.Run("MicrosoftSkipped", func(t *testing.T) {
		body := xmpFacesHeader + `<MP:RegionInfo rdf:parseType="Resource"><MPRI:Regions><rdf:Bag>
   <rdf:li MPReg:Rectangle="0, 0, 1, 1"/></rdf:Bag></MPRI:Regions></MP:RegionInfo>` + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{Orientation: 1})
		assert.Empty(t, regions.Faces)
		assert.True(t, regions.Declared)
		assert.False(t, regions.Partial)
	})
	t.Run("AcdSeeSkipped", func(t *testing.T) {
		body := xmpFacesHeader + `<acdsee-rs:Regions rdf:parseType="Resource"><acdsee-rs:RegionList><rdf:Bag>
   <rdf:li rdf:parseType="Resource"><acdsee-rs:DLYArea acdsee-stArea:x="0.5" acdsee-stArea:y="0.5" acdsee-stArea:w="1" acdsee-stArea:h="1"/></rdf:li>
  </rdf:Bag></acdsee-rs:RegionList></acdsee-rs:Regions>` + xmpFacesFooter
		regions := loadXmpString(t, body).FaceRegions(FaceOptions{Orientation: 1})
		assert.Empty(t, regions.Faces)
		assert.False(t, regions.Partial)
	})
	t.Run("AcdSeeTypedOrNamedKept", func(t *testing.T) {
		for _, member := range []string{`<acdsee-rs:Type>Face</acdsee-rs:Type>`, `<acdsee-rs:Name>Group</acdsee-rs:Name>`} {
			body := xmpFacesHeader + `<acdsee-rs:Regions rdf:parseType="Resource"><acdsee-rs:RegionList><rdf:Bag>
   <rdf:li rdf:parseType="Resource">` + member + `<acdsee-rs:DLYArea acdsee-stArea:x="0.5" acdsee-stArea:y="0.5" acdsee-stArea:w="1" acdsee-stArea:h="1"/></rdf:li>
  </rdf:Bag></acdsee-rs:RegionList></acdsee-rs:Regions>` + xmpFacesFooter
			require.Len(t, loadXmpString(t, body).FaceRegions(FaceOptions{Orientation: 1}).Faces, 1, member)
		}
	})
}

// TestFace_CoversImage verifies which regions cover essentially the whole image.
func TestFace_CoversImage(t *testing.T) {
	t.Run("WholeImage", func(t *testing.T) {
		assert.True(t, Face{W: 1, H: 1}.CoversImage())
		assert.True(t, Face{X: 0.05, Y: 0.05, W: 0.95, H: 0.95}.CoversImage())
	})
	t.Run("Smaller", func(t *testing.T) {
		assert.False(t, Face{W: 0.94, H: 1}.CoversImage())
		assert.False(t, Face{W: 1, H: 0.94}.CoversImage())
		assert.False(t, Face{}.CoversImage())
	})
}
