package models

import (
	"encoding/json"
	"strings"
)

const (
	MaxBoardCategories = 500
	// 화면에 보이는 글자 수. DB 열은 이스케이프한 글자까지 담도록 더 넓다.
	CategoryNameLimit = 30
)

// 관리 화면에 보여 주는 분류. Posts는 지우지 않은 글의 수다.
type BoardCategory struct {
	Uid   uint   `json:"uid"`
	Name  string `json:"name"`
	Posts uint   `json:"posts"`
}

// 지울 분류. 이 분류의 글은 To(저장할 목록에서의 순서, 0부터)로 옮긴다.
type RemovedCategory struct {
	Uid uint `json:"uid"`
	To  int  `json:"to"`
}

// 게시판의 분류 전체를 한 번에 저장한다. Items의 순서가 화면의 순서이고, 번호가 0이면 새 분류다.
type CategoryEdit struct {
	Items   []Pair            `json:"items"`
	Removed []RemovedCategory `json:"removed"`
}

// 이름만 적은 분류 목록. 예전 방식대로 쉼표로 이은 글자 하나로 보내도 받는다.
type CategoryNames []string

func (n *CategoryNames) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var line string
		if err := json.Unmarshal(data, &line); err != nil {
			return err
		}
		*n = strings.Split(line, ",")
		return nil
	}
	return json.Unmarshal(data, (*[]string)(n))
}
