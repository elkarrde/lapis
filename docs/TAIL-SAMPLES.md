# What real photos carry after the end of the image

Recorded 2026-12-30, before changing code (see the opaque-tail item in `TODO.md`), with
ExifTool and `exifinspector --map`. The 32 photos are the ones in `../masterdata/testdata`,
which must not be committed. In all 32, walking the markers after SOS finds the EOI.

Four have data after it, which lapis copied at every level, `clean` included, up to `04dc981`:

| Photo | After EOI | What it is |
|---|---|---|
| `DSC01296` (Sony) | 460,564 bytes | 1616 × 1080 preview, with its own EXIF and Sony MakerNote; zero padding around it |
| `P1080364` (Panasonic) | 247,178 bytes | 1440 × 1080 preview, with its own EXIF and Panasonic MakerNote; 394 and 256 unidentified bytes |
| `P2660960` (Panasonic) | 534,943 bytes | the same kind of preview; 384 and 76 unidentified bytes |
| `PICT0512` (Minolta) | 30,953 bytes | 640 × 480 preview whose first byte is `02`, not `FF`; 3 unidentified bytes |

- The preview is a second, smaller copy of the picture as the camera took it. No GPS position
  was found in any of the four; the Sony and Panasonic ones name the maker.
- Two things point at it: an MPF index in APP2 (Sony, Panasonic), and the MakerNote (Sony,
  Minolta). A level that drops the preview has to drop the MPF index too, or it points
  past the end of the file.
- Searching for `FFD8` would miss the Minolta preview, and searching for the last `FFD9`
  would keep all four. Only cutting at the EOI found by walking the markers is safe.
- Six of the 32 are progressive. None has metadata between its scans. Tested instead by
  inserting real EXIF with GPS, IPTC and a comment between the scans of those six: gone at
  every level as it should be, pixels unchanged, and `clean` gives the same file as for the
  untouched photo.

**Still missing:** a Pixel Motion Photo and a Samsung phone photo.

## Checking the result

`exifinspector` (`../exifinspector`) shares no parsing code with lapis:

```sh
exifinspector --leaks --only location originals/ no-gps/_lapis/
exifinspector --leaks --only location,camera,person,id,software,text,leftover originals/ no-camera/_lapis/
exifinspector --leaks originals/ clean/_lapis/
exifinspector --map photo.jpg      # account for every byte
```

The exit code is 3 if it finds something. It can show a leak, not prove there is none.
At `no-camera` the date is left out because that level keeps the capture time on purpose.

Result on 2026-12-30, lapis `411e030`: `no-gps` 0 of 32 (only 2 have a location to look
for); `no-camera` and `clean` 4 of 32, exactly the four above. After the fix: 0 of 32 at both
levels, all 32 decode to the same pixels as before, and `no-gps` output is unchanged.
