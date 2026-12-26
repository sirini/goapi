package services

import (
	"embed"
	"fmt"
	"os"
	"path"

	"github.com/google/uuid"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

//go:embed stickers/*/*.webp
var builtInStickerFiles embed.FS

// 처음부터 모든 회원이 쓸 수 있는 이모티콘. Key는 그림이 든 폴더 이름이며 바꾸면 새 묶음으로 추가된다.
var builtInStickerPacks = []models.BuiltInStickerPack{
	{Key: "crayon-robot", Name: "크레파스 로봇", Description: "크레파스로 서툴게 그린 초록 로봇입니다. " + androidRobotCredit},
	{Key: "crayon-robot-movie", Name: "크레파스 로봇 영화관", Description: "영화 속 한 장면을 흉내 내는 초록 로봇입니다. " + androidRobotCredit},
}

// 안드로이드 로봇의 이용 조건(CC BY 3.0)이 요구하는 출처 표시. 설명에서 빼면 안 된다. stickers/NOTICE.md 참고.
const androidRobotCredit = "The Android robot is reproduced or modified from work created and shared by Google and used according to terms described in the Creative Commons 3.0 Attribution License."

// 기본 이모티콘을 한 번만 추가한다. 관리자가 내린 묶음은 기록이 남아 있으므로 다시 추가하지 않는다.
func InstallBuiltInStickers(repo repositories.StickerRepository) error {
	for _, pack := range builtInStickerPacks {
		if err := installBuiltInStickers(repo, pack); err != nil {
			return fmt.Errorf("built-in stickers %s: %w", pack.Key, err)
		}
	}
	return nil
}

func installBuiltInStickers(repo repositories.StickerRepository, pack models.BuiltInStickerPack) error {
	if exists, err := repo.HasBuiltInPack(pack.Key); err != nil || exists {
		return err
	}
	folder := path.Join("stickers", pack.Key)
	files, err := builtInStickerFiles.ReadDir(folder)
	if err != nil {
		return err
	}
	directory, err := utils.MakeSavePath(models.UPLOAD_STICKER)
	if err != nil {
		return err
	}
	paths := make([]string, 0, len(files))
	err = func() error {
		for _, file := range files {
			content, err := builtInStickerFiles.ReadFile(path.Join(folder, file.Name()))
			if err != nil {
				return err
			}
			target := fmt.Sprintf("%s/%s.webp", directory, uuid.New().String())
			public, err := utils.PublicUploadPath(target)
			if err != nil {
				return err
			}
			if err := os.WriteFile(target, content, 0o644); err != nil {
				return err
			}
			paths = append(paths, public)
		}
		return repo.InsertBuiltInPack(pack, paths)
	}()
	if err != nil {
		removeStickerFiles(paths)
	}
	return err
}
