package services

import (
	"errors"

	"github.com/sirini/goapi/internal/repositories"
)

// 아이템 기능을 쓰는지. 값이 없으면 쓰는 것으로 본다.
const settingItemEnabled = "community.item_enabled"

var ErrItemsOff = errors.New("items are turned off on this site")

func itemsEnabled(repos *repositories.Repository) bool {
	if repos == nil || repos.SiteSetting == nil {
		return true
	}
	value, ok, err := repos.SiteSetting.Get(settingItemEnabled)
	return err != nil || !ok || value != "0"
}

func (s *NuboItemService) Enabled() bool { return itemsEnabled(s.repos) }

// 끄면 메뉴, 글의 아이템 연결, 아이템 페이지, 후기가 화면에서 사라진다. 저장된 자료는 지우지 않는다.
func (s *NuboItemService) SetEnabled(enabled bool) error {
	value := "1"
	if !enabled {
		value = "0"
	}
	return s.repos.SiteSetting.SetMany(map[string]string{settingItemEnabled: value})
}
