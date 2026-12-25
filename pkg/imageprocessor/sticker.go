package imageprocessor

import (
	"errors"
	"os"

	"github.com/davidbyttow/govips/v2/vips"
)

const (
	stickerMaxSource = 2000
	stickerMaxFrames = 200
	// 모든 프레임을 펼친 픽셀 수의 한도. 용량이 작아도 펼치면 메모리를 다 쓰는 그림을 막는다.
	stickerMaxPixels = 80_000_000
)

var ErrStickerImage = errors.New("sticker images must be png, jpg, gif or webp up to 2000 pixels")

// SaveSticker는 움직임과 비율을 지키며 그림을 size 안에 들어가게 줄여 WebP로 저장한다.
func SaveSticker(input []byte, path string, size int) error {
	if _, err := NewGovipsProcessor(); err != nil {
		return err
	}
	params := vips.NewImportParams()
	switch vips.DetermineImageType(input) {
	case vips.ImageTypeGIF, vips.ImageTypeWEBP:
		params.NumPages.Set(-1)
	case vips.ImageTypePNG, vips.ImageTypeJPEG:
	default:
		return ErrStickerImage
	}
	// 헤더만 읽어 크기를 먼저 확인한다.
	header, err := vips.LoadImageFromBuffer(input, params)
	if err != nil {
		return ErrStickerImage
	}
	width, height, frames := header.Width(), header.PageHeight(), max(header.Pages(), 1)
	header.Close()
	if width < 1 || height < 1 || width > stickerMaxSource || height > stickerMaxSource || frames > stickerMaxFrames ||
		width*height*frames > stickerMaxPixels {
		return ErrStickerImage
	}
	image, err := vips.LoadThumbnailFromBuffer(input, size, size, vips.InterestingNone, vips.SizeDown, params)
	if err != nil {
		return ErrStickerImage
	}
	defer image.Close()
	export := vips.NewWebpExportParams()
	export.Quality = 82
	output, _, err := image.ExportWebp(export)
	if err != nil {
		return ErrStickerImage
	}
	return os.WriteFile(path, output, 0o644)
}
