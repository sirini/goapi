package models

// 이모티콘 묶음의 상태
type StickerStatus uint8

const (
	STICKER_PENDING StickerStatus = iota
	STICKER_APPROVED
	STICKER_REJECTED
	STICKER_REMOVED
)

const (
	// 댓글에 표시하는 가장 큰 크기. 더 큰 그림은 비율을 지키며 줄인다.
	StickerMaxPixel = 200
	// 원본 한 장의 용량 한도
	StickerMaxBytes = 2 << 20
	StickerMinCount = 3
	StickerMaxCount = 40
	// 검토를 기다리는 묶음을 한 회원이 이보다 많이 쌓아 두지 못한다.
	StickerMaxPending = 3
	// 회원이 이모티콘 그림을 저장한 공개 경로에 항상 들어가는 부분
	StickerPathMark = "/upload/stickers/"
)

type Sticker struct {
	Uid  uint   `json:"uid"`
	Path string `json:"path"`
}

type StickerPack struct {
	Uid         uint          `json:"uid"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Status      StickerStatus `json:"status"`
	// 거절하거나 내린 이유
	Reason  string        `json:"reason"`
	Created uint64        `json:"created"`
	Writer  UserBasicInfo `json:"writer"`
	// 이 묶음을 받은 회원 수
	Holders uint `json:"holders"`
	Owned   bool `json:"owned"`
	// 처음부터 들어 있어 모든 회원이 포인트 없이 쓰는 묶음
	BuiltIn  bool      `json:"builtIn"`
	Stickers []Sticker `json:"stickers"`
}

type BuiltInStickerPack struct {
	Key         string
	Name        string
	Description string
}

// 사이트의 이모티콘 규칙. Enabled가 false면 화면에 아무것도 보여주지 않는다.
type StickerRule struct {
	Enabled  bool `json:"enabled"`
	MinLevel int  `json:"minLevel"`
	Price    int  `json:"price"`
	// 다른 회원이 받을 때마다 만든 회원이 얻는 포인트
	CreatorPoint int `json:"creatorPoint"`
}

type StickerListParam struct {
	Status  StickerStatus `query:"status"`
	Keyword string        `query:"keyword"`
	Sort    string        `query:"sort"`
	Page    uint          `query:"page"`
	Limit   uint          `query:"-"`
	// 아래 값은 서버가 채운다.
	ViewerUid uint `query:"-"`
	OwnerUid  uint `query:"-"`
	WriterUid uint `query:"-"`
	AnyStatus bool `query:"-"`
}

type StickerListResult struct {
	StickerRule
	Items []StickerPack `json:"items"`
	Total uint          `json:"total"`
}

type StickerMineResult struct {
	StickerRule
	// 댓글에 쓸 수 있는 묶음
	Owned []StickerPack `json:"owned"`
	// 내가 올린 묶음
	Made []StickerPack `json:"made"`
}

type StickerSubmitParam struct {
	UserUid     uint
	Name        string
	Description string
	// 직접 만들었거나 사용 허락을 받았다는 확인
	Consent bool
	Images  [][]byte
}

type StickerReviewParam struct {
	Uid      uint          `json:"uid"`
	Status   StickerStatus `json:"status"`
	Reason   string        `json:"reason"`
	AdminUid uint          `json:"-"`
}
