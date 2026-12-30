package services

import (
	"errors"
	"slices"
	"strings"

	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

var (
	ErrCategoryName      = errors.New("invalid category name")
	ErrCategoryDuplicate = errors.New("duplicated category name")
	ErrTooManyCategories = errors.New("too many categories")
)

func (s *NuboAdminService) GetBoardCategories(boardUid uint) ([]models.BoardCategory, error) {
	return s.repos.Admin.GetCategoryUsage(boardUid)
}

// cleanCategories는 저장할 이름을 다듬는다. 빈 이름, 너무 긴 이름, 겹치는 이름은 받지 않는다.
func cleanCategories(items []models.Pair) ([]models.Pair, error) {
	if len(items) > models.MaxBoardCategories {
		return nil, ErrTooManyCategories
	}
	cleaned, names := make([]models.Pair, 0, len(items)), make(map[string]bool)
	for _, item := range items {
		name, ok := utils.CleanLine(item.Name, models.CategoryNameLimit)
		if !ok || name == "" {
			return nil, ErrCategoryName
		}
		if key := strings.ToLower(name); names[key] {
			return nil, ErrCategoryDuplicate
		} else {
			names[key] = true
		}
		cleaned = append(cleaned, models.Pair{Uid: item.Uid, Name: name})
	}
	return cleaned, nil
}

// uniqueNames는 이름만 적은 목록에서 빈 것과 겹치는 것을 뺀다. 화면에 나온 이름을 그대로 돌려보낼 수 있으므로 이스케이프는 푼다.
func uniqueNames(names []string) []string {
	result := make([]string, 0, len(names))
	for _, raw := range names {
		name := categoryText(raw)
		if name != "" && !slices.ContainsFunc(result, func(other string) bool { return strings.EqualFold(other, name) }) {
			result = append(result, name)
		}
	}
	return result
}

func categoryText(name string) string {
	return strings.Join(strings.Fields(utils.Unescape(name)), " ")
}

func newCategories(names []string, kind models.Board) ([]models.Pair, error) {
	wanted := uniqueNames(names)
	if len(wanted) == 0 {
		wanted = kind.DefaultCategories()
	}
	items := make([]models.Pair, 0, len(wanted))
	for _, name := range wanted {
		items = append(items, models.Pair{Name: name})
	}
	return cleanCategories(items)
}

// saveBoardCategories는 게시판 설정과 함께 온 분류를 저장한다. 분류를 보내지 않았으면 그대로 둔다.
func (s *NuboAdminService) saveBoardCategories(boardUid uint, param models.AdminBoardModifyParam) error {
	edit := param.CategoryEdit
	if edit == nil {
		wanted := uniqueNames(param.Categories)
		if len(wanted) == 0 {
			return nil
		}
		current, err := s.repos.Admin.GetCategoryUsage(boardUid)
		if err != nil {
			return err
		}
		if edit = editFromNames(current, wanted, param.Categories); edit == nil {
			return nil
		}
	}
	items, err := cleanCategories(edit.Items)
	if err != nil {
		return err
	}
	return s.repos.Admin.SaveCategories(boardUid, models.CategoryEdit{Items: items, Removed: edit.Removed})
}

// editFromNames는 이름만 보내는 예전 방식을 바꿔 준다. 이름이 같은 분류는 남기고, 빠진 분류의 글은 첫 분류로 옮긴다.
// 쉼표가 든 이름은 예전 방식으로 나타낼 수 없으므로, 받은 목록을 그대로 돌려보냈으면 바뀐 것이 없다고 본다.
func editFromNames(current []models.BoardCategory, wanted []string, sent []string) *models.CategoryEdit {
	names := make([]string, 0, len(current))
	for _, item := range current {
		names = append(names, item.Name)
	}
	if strings.Join(names, ",") == strings.Join(sent, ",") {
		return nil
	}
	edit := &models.CategoryEdit{Items: make([]models.Pair, len(wanted))}
	for i, name := range wanted {
		edit.Items[i].Name = name
	}
	for _, item := range current {
		at := slices.IndexFunc(edit.Items, func(kept models.Pair) bool {
			return kept.Uid == 0 && strings.EqualFold(kept.Name, categoryText(item.Name))
		})
		if at < 0 {
			edit.Removed = append(edit.Removed, models.RemovedCategory{Uid: item.Uid})
			continue
		}
		edit.Items[at].Uid = item.Uid
	}
	return edit
}
