package utils

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/openai/openai-go/v3"
	"github.com/rwcarlsen/goexif/exif"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/imageprocessor"
	"github.com/sirini/goapi/pkg/models"
	"golang.org/x/image/webp"
)

var defaultImageProcessor imageprocessor.Processor = newDefaultImageProcessor()

const (
	imageDescriptionMaxCompletionTokens = 220
	imageDescriptionMaxRunes            = 500
	imageDescriptionPrompt              = `사진 접근성 설명과 사이트 검색 색인을 작성해 주세요. 이미지에서 직접 확인되는 사실만 한국어 평문 2~3문장, 350자 이내로 설명하세요. 주요 대상, 장소나 환경, 행동, 시간대, 날씨와 색감을 포함하고 마지막에 "검색어: " 다음으로 검색에 유용한 단순 명사 5~10개를 쉼표로 적으세요. 핵심어와 사용자가 찾을 법한 일상 동의어를 함께 쓰세요(예: 해안, 해변). 제목, 마크다운, 목록 기호는 사용하지 마세요.`
)

type ImageDescriptionResult struct {
	Description  string
	Model        string
	InputTokens  int64
	OutputTokens int64
}

func newDefaultImageProcessor() imageprocessor.Processor {
	processor, err := imageprocessor.NewGovipsProcessor()
	if err != nil {
		panic(fmt.Sprintf("initialize image processor: %v", err))
	}
	return processor
}

// OpenAI의 API를 이용해서 사진에 대한 설명 가져오기
func AskImageDescription(ctx context.Context, path, model string) (ImageDescriptionResult, error) {
	if !configs.HasOpenAIProviderConfigured("") {
		return ImageDescriptionResult{}, fmt.Errorf("api key of openai is empty")
	}
	encoded, err := EncodeImage(path)
	if err != nil {
		return ImageDescriptionResult{}, err
	}

	tc, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	envHeaders := configs.ParseOpenAICustomHeaders(configs.Env.OpenaiCustomHeaders)
	customHeaders := make([]models.AiCustomHeader, 0, len(envHeaders))
	for _, h := range envHeaders {
		customHeaders = append(customHeaders, models.AiCustomHeader{Key: h.Key, Value: h.Value})
	}
	client := NewOpenAIClientWithConfig(OpenAIClientConfig{
		APIKey:             configs.Env.OpenaiKey,
		BaseURL:            configs.Env.OpenaiBaseURL,
		CustomHeaders:      customHeaders,
		InsecureSkipVerify: configs.GetOpenAIInsecureSkipVerify(),
	})
	cc := openai.ChatCompletionNewParams{
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.UserMessage([]openai.ChatCompletionContentPartUnionParam{
				openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{
					URL:    encoded,
					Detail: "low",
				}),
				openai.TextContentPart(imageDescriptionPrompt),
			}),
		},
		Model:               model,
		MaxCompletionTokens: openai.Int(imageDescriptionMaxCompletionTokens),
	}
	if strings.TrimSpace(configs.Env.OpenaiBaseURL) == "" {
		cc.ReasoningEffort = openai.ReasoningEffortNone
	}
	resp, err := client.Chat.Completions.New(tc, cc)
	if err != nil {
		return ImageDescriptionResult{}, err
	}
	if len(resp.Choices) == 0 {
		return ImageDescriptionResult{}, fmt.Errorf("image description response has no choices")
	}
	description := normalizeImageDescription(resp.Choices[0].Message.Content)
	if description == "" {
		return ImageDescriptionResult{}, fmt.Errorf("image description response is empty")
	}
	return ImageDescriptionResult{
		Description:  description,
		Model:        resp.Model,
		InputTokens:  resp.Usage.PromptTokens,
		OutputTokens: resp.Usage.CompletionTokens,
	}, nil
}

func normalizeImageDescription(description string) string {
	description = strings.Join(strings.Fields(description), " ")
	runes := []rune(description)
	if len(runes) <= imageDescriptionMaxRunes {
		return description
	}
	return string(runes[:imageDescriptionMaxRunes-1]) + "…"
}

// URL로부터 이미지 경로를 받아서 지정된 크기로 줄이고 .webp 형식으로 저장
func DownloadImage(imageUrl string, outputPath string, width uint) error {
	client := &http.Client{Timeout: 15 * time.Second}
	return downloadImage(client, imageUrl, outputPath, width)
}

func downloadImage(client *http.Client, imageUrl string, outputPath string, width uint) error {
	resp, err := client.Get(imageUrl)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("image download failed with status %d", resp.StatusCode)
	}

	const maxRemoteImageSize = 10 << 20
	buffer, err := io.ReadAll(io.LimitReader(resp.Body, maxRemoteImageSize+1))
	if err != nil {
		return err
	}
	if len(buffer) > maxRemoteImageSize {
		return fmt.Errorf("remote image exceeds %d bytes", maxRemoteImageSize)
	}
	return SaveImage(buffer, outputPath, width)
}

// 주어진 파일 경로가 이미지 파일인지 아닌지 확인하기
func IsImage(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".avif":
		return true
	case ".jpg":
		return true
	case ".jpeg":
		return true
	case ".png":
		return true
	case ".bmp":
		return true
	case ".webp":
		return true
	case ".gif":
		return true
	default:
		return false
	}
}

// 이미지를 Base64로 인코딩해서 문자열로 반환
func EncodeImage(path string) (string, error) {
	var mediaType string
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		mediaType = "image/jpeg"
	case ".png":
		mediaType = "image/png"
	case ".webp":
		mediaType = "image/webp"
	case ".gif":
		mediaType = "image/gif"
	default:
		return "", fmt.Errorf("unsupported OpenAI image format: %s", filepath.Ext(path))
	}

	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	fileData, err := io.ReadAll(file)
	if err != nil {
		return "", err
	}
	base64Data := base64.StdEncoding.EncodeToString(fileData)
	return fmt.Sprintf("data:%s;base64,%s", mediaType, base64Data), nil
}

// EXIF 정보 추출
func ExtractExif(imagePath string) models.BoardExif {
	result := models.BoardExif{}
	f, err := os.Open(imagePath)
	if err != nil {
		return result
	}
	defer f.Close()

	x, err := exif.Decode(f)
	if err != nil {
		return result
	}

	make, err := x.Get(exif.Make)
	if err == nil {
		result.Make, _ = make.StringVal()
	}

	model, err := x.Get(exif.Model)
	if err == nil {
		result.Model, _ = model.StringVal()
	}

	aperture, err := x.Get(exif.FNumber)
	if err == nil {
		numerator, denominator, _ := aperture.Rat2(0)
		result.Aperture = uint(float32(numerator) / float32(denominator) * models.EXIF_APERTURE_FACTOR)
	}

	iso, err := x.Get(exif.ISOSpeedRatings)
	if err == nil {
		isoNum, _ := iso.Int(0)
		result.ISO = uint(isoNum)
	}

	focalLength, err := x.Get(exif.FocalLengthIn35mmFilm)
	if err == nil {
		fl, _ := focalLength.Int(0)
		result.FocalLength = uint(fl)
	}

	exposure, err := x.Get(exif.ExposureTime)
	if err == nil {
		numerator, denominator, _ := exposure.Rat2(0)
		result.Exposure = uint(float32(numerator) / float32(denominator) * models.EXIF_EXPOSURE_FACTOR)
	}

	width, err := x.Get(exif.PixelXDimension)
	if err == nil {
		w, _ := width.Int(0)
		result.Width = uint(w)
	}

	height, err := x.Get(exif.PixelYDimension)
	if err == nil {
		h, _ := height.Int(0)
		result.Height = uint(h)
	}

	date, err := x.Get(exif.DateTime)
	if err == nil {
		timeStr, _ := date.StringVal()
		result.Date = ConvUnixMilli(timeStr)
	}
	return result
}

// 이미지를 주어진 크기로 줄여서 .webp 형식으로 저장하기
func ResizeImage(inputPath string, outputPath string, width uint) error {
	return defaultImageProcessor.ProcessFile(inputPath, []imageprocessor.Variant{{
		Path:    outputPath,
		Width:   width,
		Quality: 90,
		Format:  imageprocessor.FormatWebP,
	}})
}

// 바이트 버퍼 이미지를 지정된 크기로 줄여서 .webp 형식으로 저장
func SaveImage(inputBuffer []byte, outputPath string, width uint) error {
	return defaultImageProcessor.ProcessBuffer(inputBuffer, []imageprocessor.Variant{{
		Path:    outputPath,
		Width:   width,
		Quality: 90,
		Format:  imageprocessor.FormatWebP,
	}})
}

// SaveAnonymousPhoto는 올린 사진을 촬영 정보 없이 다시 만들어 저장한다. 원본은 디스크에 쓰지 않는다.
func SaveAnonymousPhoto(file *multipart.FileHeader) (string, error) {
	source, err := file.Open()
	if err != nil {
		return "", err
	}
	defer source.Close()
	buffer, err := io.ReadAll(source)
	if err != nil {
		return "", err
	}
	savePath, err := MakeSavePath(models.UPLOAD_ATTACH)
	if err != nil {
		return "", err
	}
	result := fmt.Sprintf("%s/%s.webp", savePath, uuid.New().String()[:8])
	return result, defaultImageProcessor.ProcessBuffer(buffer, []imageprocessor.Variant{{
		Path: result, Quality: 92, Format: imageprocessor.FormatWebP, Strip: true,
	}})
}

// RoundFileTime은 파일의 수정 시각을 한 시간 단위로 맞춘다. 웹 서버가 이 시각을 그대로 알려 준다.
func RoundFileTime(paths ...string) {
	at := time.Now().Truncate(time.Hour)
	for _, path := range paths {
		if path != "" {
			_ = os.Chtimes(path, at, at)
		}
	}
}

// ShrinkImage는 이미지가 width보다 클 때만 줄여서 .webp 형식으로 저장한다.
func ShrinkImage(inputPath string, outputPath string, width uint) error {
	return defaultImageProcessor.ProcessFile(inputPath, []imageprocessor.Variant{{
		Path: outputPath, Width: width, NoEnlarge: true, Quality: 90, Format: imageprocessor.FormatWebP,
	}})
}

// 본문 사진은 이름에 가로 크기를 적는다(<8자리>-w<가로>.webp). 가로가 이 값보다 크면 짝인 작은 사진
// <8자리>-w1024.webp도 함께 있다. 웹의 app/utils/bodyPhoto.ts가 같은 규칙으로 읽는다.
const smallInsertOver = 1280

var insertPhotoName = regexp.MustCompile(`^(.*/[0-9a-f]{8})-w([0-9]{1,5})\.webp$`)

// SmallInsertPath는 본문 사진과 짝인 작은 사진의 경로를 돌려준다. 짝이 없으면 빈 값이다.
func SmallInsertPath(path string) string {
	parts := insertPhotoName.FindStringSubmatch(path)
	if parts == nil {
		return ""
	}
	if width, err := strconv.Atoi(parts[2]); err != nil || width <= smallInsertOver {
		return ""
	}
	return fmt.Sprintf("%s-w%d.webp", parts[1], mediumPhotoWidth)
}

// WebpSize는 저장한 사진의 가로와 세로를 돌려준다.
func WebpSize(path string) (int, int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer file.Close()
	config, err := webp.DecodeConfig(file)
	return config.Width, config.Height, err
}

// 본문 삽입용 이미지 저장하고 경로 반환. strip이면 촬영 정보를 남기지 않는다.
func SaveInsertImage(inputPath string, strip bool) (string, error) {
	result := ""
	savePath, err := MakeSavePath(models.UPLOAD_IMAGE)
	if err != nil {
		return result, err
	}

	base := fmt.Sprintf("%s/%s", savePath, uuid.New().String()[:8])
	// 줄인 뒤에야 가로를 알 수 있으므로 저장한 다음 이름을 붙인다.
	large, small := base+".webp", fmt.Sprintf("%s-w%d.webp", base, mediumPhotoWidth)
	err = defaultImageProcessor.ProcessFile(inputPath, []imageprocessor.Variant{
		{
			Path: large, Width: configs.SIZE_CONTENT_INSERT.Number(), NoEnlarge: true,
			Quality: 90, Format: imageprocessor.FormatWebP, Strip: strip,
		},
		{
			Path: small, Width: mediumPhotoWidth, NoEnlarge: true,
			Quality: mediumPhotoQuality, Format: imageprocessor.FormatWebP, Strip: true,
		},
	})
	width := 0
	if err == nil {
		width, _, err = WebpSize(large)
	}
	if err != nil {
		_ = os.Remove(large)
		_ = os.Remove(small)
		return "", err
	}
	result = fmt.Sprintf("%s-w%d.webp", base, width)
	if SmallInsertPath(result) == "" {
		_ = os.Remove(small)
	}
	if err := os.Rename(large, result); err != nil {
		_ = os.Remove(large)
		_ = os.Remove(small)
		return "", err
	}
	return result, nil
}

// 프로필 이미지 저장하고 경로 반환
func SaveProfileImage(inputPath string) (string, error) {
	result := ""
	savePath, err := MakeSavePath(models.UPLOAD_PROFILE)
	if err != nil {
		return result, err
	}

	result = fmt.Sprintf("%s/%s.webp", savePath, uuid.New().String()[:8])
	err = ResizeImage(inputPath, result, configs.SIZE_PROFILE.Number())
	if err != nil {
		return result, err
	}
	return result, nil
}

// 목록 사진의 가운데 크기. 화면이 촘촘한 휴대폰에서 작은 사진은 흐리고 큰 사진은 너무 무겁다.
const (
	mediumPhotoWidth   = 1024
	mediumPhotoQuality = 80
)

var smallPhotoName = regexp.MustCompile(`^(.*/)t([0-9a-f]{8}\.webp)$`)

// MediumPhotoPath는 작은 사진 t<8자리>.webp와 짝인 가운데 크기 m<8자리>.webp의 경로를 돌려준다.
// 이름의 짝을 알 수 없는 예전 파일이면 빈 값이다.
func MediumPhotoPath(small string) string {
	if parts := smallPhotoName.FindStringSubmatch(small); parts != nil {
		return parts[1] + "m" + parts[2]
	}
	return ""
}

// SaveMediumPhoto는 이미 저장된 사진으로 가운데 크기를 만든다.
func SaveMediumPhoto(inputPath string, outputPath string) error {
	return defaultImageProcessor.ProcessFile(inputPath, []imageprocessor.Variant{mediumPhoto(outputPath)})
}

func mediumPhoto(path string) imageprocessor.Variant {
	return imageprocessor.Variant{Path: path, Width: mediumPhotoWidth, Quality: mediumPhotoQuality, Format: imageprocessor.FormatWebP}
}

// 썸네일 이미지 저장하고 경로 반환
func SaveThumbnailImage(inputPath string) (models.BoardThumbnail, error) {
	result := models.BoardThumbnail{}
	savePath, err := MakeSavePath(models.UPLOAD_THUMB)
	if err != nil {
		return result, err
	}

	randName := uuid.New().String()[:8]
	result.Small = fmt.Sprintf("%s/t%s.webp", savePath, randName)
	result.Large = fmt.Sprintf("%s/f%s.webp", savePath, randName)

	if err := SaveThumbnails(inputPath, result.Small, result.Large); err != nil {
		return result, err
	}
	return result, nil
}

// SaveThumbnails는 정해 둔 이름으로 작은 사진, 큰 사진, 가운데 사진을 만든다. 실패하면 하나도 남기지 않는다.
func SaveThumbnails(inputPath, small, large string) error {
	err := defaultImageProcessor.ProcessFile(inputPath, []imageprocessor.Variant{
		{
			Path:    small,
			Width:   configs.SIZE_THUMBNAIL.Number(),
			Quality: 90,
			Format:  imageprocessor.FormatWebP,
		},
		{
			Path:    large,
			Width:   configs.SIZE_FULL.Number(),
			Quality: 90,
			Format:  imageprocessor.FormatWebP,
		},
		mediumPhoto(MediumPhotoPath(small)),
	})
	if err != nil {
		_ = os.Remove(small)
		_ = os.Remove(MediumPhotoPath(small))
		_ = os.Remove(large)
		return err
	}
	return nil
}
