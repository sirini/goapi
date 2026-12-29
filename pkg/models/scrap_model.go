package models

const (
	MaxScrapFolders = 50
	ScrapPageSize   = 20
)

type ScrapFolder struct {
	Uid   uint   `json:"uid"`
	Name  string `json:"name"`
	Count uint   `json:"count"`
}

type ScrapItem struct {
	PostUid   uint   `json:"postUid"`
	BoardId   string `json:"boardId"`
	BoardName string `json:"boardName"`
	Title     string `json:"title"`
	Writer    string `json:"writer"`
	Cover     string `json:"cover"`
	FolderUid uint   `json:"folderUid"`
	Created   uint64 `json:"created"`
	Submitted uint64 `json:"submitted"`
}

type ScrapList struct {
	Folders []ScrapFolder `json:"folders"`
	Total   uint          `json:"total"`
	Items   []ScrapItem   `json:"items"`
	HasNext bool          `json:"hasNext"`
}

type ScrapParam struct {
	UserUid   uint `json:"-"`
	PostUid   uint `json:"postUid"`
	FolderUid uint `json:"folderUid"`
	On        bool `json:"on"`
}

type ScrapFolderParam struct {
	UserUid uint   `json:"-"`
	Uid     uint   `json:"uid"`
	Name    string `json:"name"`
}
