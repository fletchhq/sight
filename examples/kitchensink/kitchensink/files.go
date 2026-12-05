package kitchensink

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"strings"

	"github.com/fletchhq/fletch/storage"
)

// The storage keys of the files seeded on the first kitchen sink item, so
// its forms show every upload field filled and the second shows them empty.
const (
	SeedAttachment = "sink/files/spec.txt"
	SeedCover      = "sink/covers/cover.png"
)

var seedImages = []struct {
	key string
	rgb color.RGBA
}{
	{SeedCover, color.RGBA{0xa2, 0x1c, 0xaf, 0xff}},
	{"sink/gallery/teal.png", color.RGBA{0x0f, 0x76, 0x6e, 0xff}},
	{"sink/gallery/amber.png", color.RGBA{0xd9, 0x77, 0x06, 0xff}},
}

func seedGallery() []byte {
	keys := make([]string, 0, len(seedImages)-1)
	for _, im := range seedImages[1:] {
		keys = append(keys, im.key)
	}
	b, _ := json.Marshal(keys)
	return b
}

// SeedFiles puts the seeded items' files in store.
func SeedFiles(ctx context.Context, store storage.Store) error {
	if err := store.Put(ctx, SeedAttachment, strings.NewReader("Kitchen sink spec sheet.\n")); err != nil {
		return err
	}
	for _, im := range seedImages {
		img := image.NewRGBA(image.Rect(0, 0, 96, 64))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = im.rgb.R, im.rgb.G, im.rgb.B, im.rgb.A
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return err
		}
		if err := store.Put(ctx, im.key, &buf); err != nil {
			return err
		}
	}
	return nil
}
