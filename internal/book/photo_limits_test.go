package book

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestPhotoAcceptsTwelveMegapixelUpload(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewGray(image.Rect(0, 0, 4000, 3000))); err != nil {
		t.Fatal(err)
	}
	if _, err := ParsePhoto("data:image/png;base64,"+base64.StdEncoding.EncodeToString(encoded.Bytes()), ""); err != nil {
		t.Fatal(err)
	}
}

func TestPhotoRejectsExcessivePixelsBeforeDecode(t *testing.T) {
	raw, err := base64.StdEncoding.DecodeString(onePixelPNG)
	if err != nil {
		t.Fatal(err)
	}
	binary.BigEndian.PutUint32(raw[16:20], uint32(maxPhotoPixels))
	binary.BigEndian.PutUint32(raw[20:24], 2)
	binary.BigEndian.PutUint32(raw[29:33], crc32.ChecksumIEEE(raw[12:29]))
	_, err = ParsePhoto("data:image/png;base64,"+base64.StdEncoding.EncodeToString(raw), "")
	if err == nil || !strings.Contains(err.Error(), "pixel limit") {
		t.Fatalf("oversize header must be rejected before corrupt pixel stream: %v", err)
	}
}
