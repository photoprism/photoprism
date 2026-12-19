# XMP Face-Region Fixtures

Test fixtures for reading face markers and names from XMP metadata
(`meta.Data.Faces`). Both metadata schemas and both delivery paths are covered.

| File                 | Schema                      | Path                   | Region(s)                                           |
|----------------------|-----------------------------|------------------------|-----------------------------------------------------|
| `mwg-single.json`    | MWG-RS (`RegionList`)       | Embedded ExifTool JSON | Alice (scalar)                                      |
| `mwg-multi.json`     | MWG-RS (`RegionList`)       | Embedded ExifTool JSON | Alice, Bob (arrays)                                 |
| `mwg-unnamed.json`   | MWG-RS (`RegionList`)       | Embedded ExifTool JSON | 3 boxes, 1 unnamed                                  |
| `mp.json`            | Microsoft `MP:RegionInfo`   | Embedded ExifTool JSON | Cara                                                |
| `adobe-mwg.xmp`      | MWG-RS (attribute form)     | `.xmp` sidecar         | Diana                                               |
| `digikam-mwg.xmp`    | MWG-RS (child-element form) | `.xmp` sidecar         | Carl                                                |
| `microsoft-mp.xmp`   | Microsoft `MP:RegionInfo`   | `.xmp` sidecar         | Cara                                                |
| `mp-rotated.json`    | Microsoft `MP:RegionInfo`   | Embedded ExifTool JSON | Cara, orientation 8                                 |
| `mwg-frame-mp.json`  | MWG-RS + Microsoft          | Embedded ExifTool JSON | Unnamed whole-image MWG region, Cara, orientation 6 |
| `mp-rotated.xmp`     | Microsoft `MP:RegionInfo`   | `.xmp` sidecar         | Cara, orientation 6                                 |
| `mwg-mp-rotated.xmp` | MWG-RS + Microsoft          | `.xmp` sidecar         | Cara in both, orientation 8                         |

`mwg-single.json`, `mwg-multi.json`, and `mp.json` are real
`exiftool -n -m -api LargeFileSupport -j` dumps (PhotoPrism's exact arguments),
so they preserve the scalar-vs-parallel-array shape ExifTool emits for one vs.
many regions. `mwg-unnamed.json` is a hand-authored minimal fixture (not a full
dump) that reproduces ExifTool's compaction, verified against real exiftool
output: an unnamed region is omitted from `RegionName`, so it shortens to two
entries while the geometry arrays keep three — a shape the parser must not zip
positionally. The `.xmp` sidecars cover both
RDF/XML shapes writers emit for the `mwg-rs:Area` sub-fields: the child-element
form (`<stArea:x>0.6</stArea:x>`, digiKam) and the attribute form
(`stArea:x="0.4"`, Adobe/Lightroom); both are handled.

Regenerate a fixture by writing regions into a JPEG and re-exporting, e.g.:

    exiftool -RegionName="Alice" -RegionType="Face" \
      -RegionAreaX=0.5 -RegionAreaY=0.4 -RegionAreaW=0.1 -RegionAreaH=0.15 \
      -RegionAreaUnit=normalized image.jpg
    exiftool -n -m -api LargeFileSupport -j image.jpg > mwg-single.json

The rotated fixtures cover how Microsoft rectangles are mapped on photos rotated by 90 or 270 degrees: without MWG face regions they use the opposite rotation, with them (as writers that store both dialects produce) the same mapping as MWG regions. `mwg-frame-mp.json` adds an unnamed, untyped MWG region that covers the whole image, which is not imported as a face. They were generated from a blank 60x40 JPEG (`convert -size 60x40 xc:'#808080' -strip base.jpg`), so they carry no camera or copyright metadata:

    exiftool -Orientation#=8 '-XMP-MP:RegionInfoMP={Regions=[{PersonDisplayName=Cara,Rectangle=0.1|, 0.2|, 0.3|, 0.15}]}' mp-rotated.jpg
    exiftool -n -m -api LargeFileSupport -j mp-rotated.jpg > mp-rotated.json
    exiftool -Orientation#=6 '-XMP-mwg-rs:RegionInfo={AppliedToDimensions={W=60,H=40,Unit=pixel},RegionList=[{Area={X=0.5,Y=0.5,W=1,H=1,Unit=normalized}}]}' \
      '-XMP-MP:RegionInfoMP={Regions=[{PersonDisplayName=Cara,Rectangle=0.1|, 0.2|, 0.3|, 0.15}]}' mwg-frame-mp.jpg
    exiftool -o mp-rotated.xmp -XMP-tiff:Orientation#=6 '-XMP-MP:RegionInfoMP={Regions=[{PersonDisplayName=Cara,Rectangle=0.1|, 0.2|, 0.3|, 0.15}]}'
    exiftool -o mwg-mp-rotated.xmp -XMP-tiff:Orientation#=8 \
      '-XMP-mwg-rs:RegionInfo={AppliedToDimensions={W=60,H=40,Unit=pixel},RegionList=[{Name=Cara,Type=Face,Area={X=0.25,Y=0.275,W=0.3,H=0.15,Unit=normalized}}]}' \
      '-XMP-MP:RegionInfoMP={Regions=[{PersonDisplayName=Cara,Rectangle=0.1|, 0.2|, 0.3|, 0.15}]}'

ExifTool escapes a comma inside a structure value with `|`.
