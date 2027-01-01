package repositories

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/sirini/goapi/pkg/models"
)

var ErrSlugTaken = errors.New("the page address is already in use")

// 고정 화면, 관리 메뉴를 맡은 회원, 회원 목록 파일에 쓰는 값
type SiteRepository interface {
	EachMember(visit func(models.MemberRow) error) error
	FindPage(slug string) (models.SitePage, error)
	FindPageByUid(uid uint) (models.SitePage, error)
	FindPages() ([]models.SitePage, error)
	FindStaff() ([]models.Staff, error)
	RemovePage(uid uint) (bool, error)
	SavePage(page models.SitePage) (uint, error)
	SaveStaff(param models.StaffParam) error
}

type NuboSiteRepository struct{ db *sql.DB }

func NewNuboSiteRepository(db *sql.DB) *NuboSiteRepository { return &NuboSiteRepository{db: db} }

const sitePageColumns = "uid, slug, title, folded, hidden, created, modified"

func (r *NuboSiteRepository) FindPages() ([]models.SitePage, error) {
	items := make([]models.SitePage, 0)
	rows, err := r.db.Query(withPrefix("SELECT " + sitePageColumns + " FROM {p}site_page ORDER BY title, uid"))
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		page := models.SitePage{}
		if err := rows.Scan(&page.Uid, &page.Slug, &page.Title, &page.Folded, &page.Hidden, &page.Created, &page.Modified); err != nil {
			return items, err
		}
		items = append(items, page)
	}
	return items, rows.Err()
}

// 없으면 Uid가 0이다.
func (r *NuboSiteRepository) findPage(column string, value any) (models.SitePage, error) {
	page := models.SitePage{}
	err := r.db.QueryRow(withPrefix("SELECT "+sitePageColumns+", content FROM {p}site_page WHERE "+column+" = ?"), value).
		Scan(&page.Uid, &page.Slug, &page.Title, &page.Folded, &page.Hidden, &page.Created, &page.Modified, &page.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return models.SitePage{}, nil
	}
	return page, err
}

func (r *NuboSiteRepository) FindPage(slug string) (models.SitePage, error) {
	return r.findPage("slug", slug)
}

func (r *NuboSiteRepository) FindPageByUid(uid uint) (models.SitePage, error) {
	return r.findPage("uid", uid)
}

// Uid가 0이면 새로 만든다.
func (r *NuboSiteRepository) SavePage(page models.SitePage) (uint, error) {
	var result sql.Result
	var err error
	if page.Uid > 0 {
		_, err = r.db.Exec(withPrefix("UPDATE {p}site_page SET slug = ?, title = ?, content = ?, folded = ?, hidden = ?, modified = ? WHERE uid = ?"),
			page.Slug, page.Title, page.Content, page.Folded, page.Hidden, page.Modified, page.Uid)
	} else {
		result, err = r.db.Exec(withPrefix("INSERT INTO {p}site_page (slug, title, content, folded, hidden, created, modified) VALUES (?, ?, ?, ?, ?, ?, ?)"),
			page.Slug, page.Title, page.Content, page.Folded, page.Hidden, page.Modified, page.Modified)
	}
	var duplicated *mysql.MySQLError
	if errors.As(err, &duplicated) && duplicated.Number == 1062 {
		return 0, ErrSlugTaken
	}
	if err != nil || page.Uid > 0 {
		return page.Uid, err
	}
	uid, err := result.LastInsertId()
	return uint(uid), err
}

func (r *NuboSiteRepository) RemovePage(uid uint) (bool, error) {
	return changedRows(r.db.Exec(withPrefix("DELETE FROM {p}site_page WHERE uid = ?"), uid))
}

// 막힌 회원과 탈퇴한 회원은 뺀다.
func (r *NuboSiteRepository) FindStaff() ([]models.Staff, error) {
	items := make([]models.Staff, 0)
	rows, err := r.db.Query(withPrefix("SELECT u.uid, u.name, u.profile, s.menus FROM {p}admin_staff s JOIN {p}user u ON u.uid = s.user_uid WHERE u.blocked = 0 AND u.id <> '' ORDER BY u.uid"))
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		staff, menus := models.Staff{}, ""
		if err := rows.Scan(&staff.User.UserUid, &staff.User.Name, &staff.User.Profile, &menus); err != nil {
			return items, err
		}
		staff.Menus = strings.Split(menus, ",")
		items = append(items, staff)
	}
	return items, rows.Err()
}

func (r *NuboSiteRepository) SaveStaff(param models.StaffParam) error {
	if len(param.Menus) == 0 {
		_, err := r.db.Exec(withPrefix("DELETE FROM {p}admin_staff WHERE user_uid = ?"), param.UserUid)
		return err
	}
	_, err := r.db.Exec(withPrefix("REPLACE INTO {p}admin_staff (user_uid, menus) VALUES (?, ?)"), param.UserUid, strings.Join(param.Menus, ","))
	return err
}

// 탈퇴하지 않은 회원을 가입한 순서로 하나씩 넘긴다.
func (r *NuboSiteRepository) EachMember(visit func(models.MemberRow) error) error {
	rows, err := r.db.Query(withPrefix(`SELECT u.uid, u.id, u.name, u.level, u.point, u.signup, u.signin, u.blocked, COALESCE(c.granted, 0)
		FROM {p}user u
		LEFT JOIN (SELECT MAX(uid) AS uid, user_uid FROM {p}user_consent WHERE kind = ? GROUP BY user_uid) latest ON latest.user_uid = u.uid
		LEFT JOIN {p}user_consent c ON c.uid = latest.uid
		WHERE u.id <> '' ORDER BY u.uid`), models.CONSENT_NEWSLETTER)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		row := models.MemberRow{}
		if err := rows.Scan(&row.Uid, &row.Id, &row.Name, &row.Level, &row.Point, &row.Signup, &row.Signin, &row.Blocked, &row.Newsletter); err != nil {
			return err
		}
		if err := visit(row); err != nil {
			return err
		}
	}
	return rows.Err()
}
