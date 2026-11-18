package book

import (
	"encoding/base64"
	"testing"
)

func TestPhotoRejectsInvalidRasterContent(t *testing.T) {
	const validPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4//8/AAX+Av4N70a4AAAAAElFTkSuQmCC"
	png, err := base64.StdEncoding.DecodeString(validPNG)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, media string
		data        []byte
	}{
		{"nonimage", "image/png", []byte("abc")},
		{"mislabeled JPEG", "image/jpeg", png},
		{"mislabeled WebP", "image/webp", png},
		{"truncated PNG pixels", "image/png", png[:40]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParsePhoto("data:"+tc.media+";base64,"+base64.StdEncoding.EncodeToString(tc.data), ""); err == nil {
				t.Fatal("invalid raster accepted")
			}
		})
	}
}
