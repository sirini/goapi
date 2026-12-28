package configs

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/sirini/goapi/pkg/linkurl"
)

// 신고 대상·기간제 이용 제한·아이템·구매 정보·거래 확정에 필요한 테이블과 컬럼.
// 모두 추가만 하므로 여러 번 실행해도 안전하고, 이전 바이너리도 그대로 동작한다.
var communityTables = []struct {
	name string
	ddl  string
}{
	{"user_sanction", `CREATE TABLE IF NOT EXISTS {p}user_sanction (
	uid INT UNSIGNED NOT NULL auto_increment,
	user_uid INT UNSIGNED NOT NULL,
	admin_uid INT UNSIGNED NOT NULL DEFAULT 0,
	report_uid INT UNSIGNED NOT NULL DEFAULT 0,
	scope TINYINT UNSIGNED NOT NULL DEFAULT 0,
	reason VARCHAR(500) NOT NULL DEFAULT '',
	started BIGINT UNSIGNED NOT NULL DEFAULT 0,
	ends BIGINT UNSIGNED NOT NULL DEFAULT 0,
	revoked BIGINT UNSIGNED NOT NULL DEFAULT 0,
	revoked_by INT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	KEY idx_user_sanction_active (user_uid, scope, revoked, ends),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"item_kind", `CREATE TABLE IF NOT EXISTS {p}item_kind (
	uid INT UNSIGNED NOT NULL auto_increment,
	name VARCHAR(50) NOT NULL DEFAULT '',
	attributes TEXT,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	UNIQUE KEY uq_item_kind_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"item", `CREATE TABLE IF NOT EXISTS {p}item (
	uid INT UNSIGNED NOT NULL auto_increment,
	kind_uid INT UNSIGNED NOT NULL,
	slug VARCHAR(120) NOT NULL DEFAULT '',
	name VARCHAR(120) NOT NULL DEFAULT '',
	brand VARCHAR(100) NOT NULL DEFAULT '',
	summary VARCHAR(1000) NOT NULL DEFAULT '',
	image VARCHAR(500) NOT NULL DEFAULT '',
	official_url VARCHAR(1000) NOT NULL DEFAULT '',
	attributes TEXT,
	status TINYINT UNSIGNED NOT NULL DEFAULT 0,
	merged_into INT UNSIGNED NOT NULL DEFAULT 0,
	requested_by INT UNSIGNED NOT NULL DEFAULT 0,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	modified BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	UNIQUE KEY uq_item_slug (slug),
	KEY idx_item_kind_status (kind_uid, status),
	KEY idx_item_status_name (status, name),
	FOREIGN KEY (kind_uid) REFERENCES {p}item_kind(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"post_item", `CREATE TABLE IF NOT EXISTS {p}post_item (
	uid INT UNSIGNED NOT NULL auto_increment,
	post_uid INT UNSIGNED NOT NULL,
	item_uid INT UNSIGNED NOT NULL,
	PRIMARY KEY (uid),
	UNIQUE KEY uq_post_item (post_uid, item_uid),
	KEY idx_post_item_item (item_uid, post_uid),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE,
	FOREIGN KEY (item_uid) REFERENCES {p}item(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 회원이 써 본 아이템과 후기. 한 회원은 한 아이템에 하나만 남긴다.
	{"item_review", `CREATE TABLE IF NOT EXISTS {p}item_review (
	uid INT UNSIGNED NOT NULL auto_increment,
	user_uid INT UNSIGNED NOT NULL,
	item_uid INT UNSIGNED NOT NULL,
	status TINYINT UNSIGNED NOT NULL DEFAULT 0,
	satisfaction TINYINT UNSIGNED NOT NULL DEFAULT 0,
	bought CHAR(7) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
	detail VARCHAR(600) NOT NULL DEFAULT '',
	reason VARCHAR(3000) NOT NULL DEFAULT '',
	good VARCHAR(3000) NOT NULL DEFAULT '',
	bad VARCHAR(3000) NOT NULL DEFAULT '',
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	modified BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	UNIQUE KEY uq_item_review_user_item (user_uid, item_uid),
	KEY idx_item_review_item (item_uid, uid),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid),
	FOREIGN KEY (item_uid) REFERENCES {p}item(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"item_review_answer", `CREATE TABLE IF NOT EXISTS {p}item_review_answer (
	uid INT UNSIGNED NOT NULL auto_increment,
	review_uid INT UNSIGNED NOT NULL,
	question VARCHAR(300) NOT NULL DEFAULT '',
	answer VARCHAR(300) NOT NULL DEFAULT '',
	PRIMARY KEY (uid),
	KEY idx_item_review_answer_review (review_uid),
	KEY idx_item_review_answer_value (question(60), answer(60)),
	FOREIGN KEY (review_uid) REFERENCES {p}item_review(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"deal", `CREATE TABLE IF NOT EXISTS {p}deal (
	uid INT UNSIGNED NOT NULL auto_increment,
	post_uid INT UNSIGNED NOT NULL,
	url VARCHAR(2000) NOT NULL DEFAULT '',
	shop VARCHAR(100) NOT NULL DEFAULT '',
	price DECIMAL(14,2) NOT NULL DEFAULT 0,
	original_price DECIMAL(14,2) NOT NULL DEFAULT 0,
	currency CHAR(3) NOT NULL DEFAULT 'KRW',
	coupon VARCHAR(200) NOT NULL DEFAULT '',
	ends BIGINT UNSIGNED NOT NULL DEFAULT 0,
	checked BIGINT UNSIGNED NOT NULL DEFAULT 0,
	affiliate TINYINT UNSIGNED NOT NULL DEFAULT 0,
	closed TINYINT UNSIGNED NOT NULL DEFAULT 0,
	official_url VARCHAR(1000) NOT NULL DEFAULT '',
	preview_title VARCHAR(300) NOT NULL DEFAULT '',
	preview_description VARCHAR(500) NOT NULL DEFAULT '',
	preview_image VARCHAR(1000) NOT NULL DEFAULT '',
	PRIMARY KEY (uid),
	UNIQUE KEY uq_deal_post (post_uid),
	KEY idx_deal_open (closed, ends),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"trade_watch", `CREATE TABLE IF NOT EXISTS {p}trade_watch (
	uid INT UNSIGNED NOT NULL auto_increment,
	post_uid INT UNSIGNED NOT NULL,
	user_uid INT UNSIGNED NOT NULL,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	UNIQUE KEY uq_trade_watch (post_uid, user_uid),
	KEY idx_trade_watch_user (user_uid, uid),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE,
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"trade_contract", `CREATE TABLE IF NOT EXISTS {p}trade_contract (
	uid INT UNSIGNED NOT NULL auto_increment,
	post_uid INT UNSIGNED NOT NULL,
	seller_uid INT UNSIGNED NOT NULL,
	buyer_uid INT UNSIGNED NOT NULL,
	status TINYINT UNSIGNED NOT NULL DEFAULT 0,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	confirmed BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	UNIQUE KEY uq_trade_contract_post (post_uid),
	KEY idx_trade_contract_seller (seller_uid, status),
	KEY idx_trade_contract_buyer (buyer_uid, status),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE,
	FOREIGN KEY (seller_uid) REFERENCES {p}user(uid),
	FOREIGN KEY (buyer_uid) REFERENCES {p}user(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"trade_review", `CREATE TABLE IF NOT EXISTS {p}trade_review (
	uid INT UNSIGNED NOT NULL auto_increment,
	contract_uid INT UNSIGNED NOT NULL,
	writer_uid INT UNSIGNED NOT NULL,
	target_uid INT UNSIGNED NOT NULL,
	rating TINYINT UNSIGNED NOT NULL DEFAULT 0,
	content VARCHAR(500) NOT NULL DEFAULT '',
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	UNIQUE KEY uq_trade_review (contract_uid, writer_uid),
	KEY idx_trade_review_target (target_uid, uid),
	FOREIGN KEY (contract_uid) REFERENCES {p}trade_contract(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"user_memo", `CREATE TABLE IF NOT EXISTS {p}user_memo (
	user_uid INT UNSIGNED NOT NULL,
	target_uid INT UNSIGNED NOT NULL,
	first_name VARCHAR(100) NOT NULL DEFAULT '',
	memo VARCHAR(600) NOT NULL DEFAULT '',
	updated BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (user_uid, target_uid),
	KEY idx_user_memo_target (target_uid),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid),
	FOREIGN KEY (target_uid) REFERENCES {p}user(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 구매 정보가 끝났다는 회원 제보. 작성자가 다시 열면 dismissed로 바꿔 같은 제보가 되풀이되지 않게 한다.
	{"deal_report", `CREATE TABLE IF NOT EXISTS {p}deal_report (
	post_uid INT UNSIGNED NOT NULL,
	user_uid INT UNSIGNED NOT NULL,
	dismissed TINYINT UNSIGNED NOT NULL DEFAULT 0,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (post_uid, user_uid),
	KEY idx_deal_report_user (user_uid),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE,
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"keyword_alert", `CREATE TABLE IF NOT EXISTS {p}keyword_alert (
	uid INT UNSIGNED NOT NULL auto_increment,
	user_uid INT UNSIGNED NOT NULL,
	keyword VARCHAR(150) NOT NULL,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	UNIQUE KEY uq_keyword_alert (user_uid, keyword),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 같은 보상을 두 번 주지 않기 위한 기록
	{"reward_grant", `CREATE TABLE IF NOT EXISTS {p}reward_grant (
	user_uid INT UNSIGNED NOT NULL,
	reward_key VARCHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
	ref_uid INT UNSIGNED NOT NULL,
	point INT NOT NULL DEFAULT 0,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (user_uid, reward_key, ref_uid),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"user_attendance", `CREATE TABLE IF NOT EXISTS {p}user_attendance (
	user_uid INT UNSIGNED NOT NULL,
	last_day INT UNSIGNED NOT NULL DEFAULT 0,
	streak INT UNSIGNED NOT NULL DEFAULT 0,
	best INT UNSIGNED NOT NULL DEFAULT 0,
	total INT UNSIGNED NOT NULL DEFAULT 0,
	grace_day INT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (user_uid),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 회원이 만든 댓글 이모티콘 묶음. 관리자가 승인해야 다른 회원에게 보인다.
	{"sticker_pack", `CREATE TABLE IF NOT EXISTS {p}sticker_pack (
	uid INT UNSIGNED NOT NULL auto_increment,
	user_uid INT UNSIGNED NOT NULL,
	name VARCHAR(100) NOT NULL DEFAULT '',
	description VARCHAR(600) NOT NULL DEFAULT '',
	status TINYINT UNSIGNED NOT NULL DEFAULT 0,
	reason VARCHAR(600) NOT NULL DEFAULT '',
	reviewer_uid INT UNSIGNED NOT NULL DEFAULT 0,
	reviewed BIGINT UNSIGNED NOT NULL DEFAULT 0,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	KEY idx_sticker_pack_status (status, uid),
	KEY idx_sticker_pack_user (user_uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"sticker", `CREATE TABLE IF NOT EXISTS {p}sticker (
	uid INT UNSIGNED NOT NULL auto_increment,
	pack_uid INT UNSIGNED NOT NULL,
	path VARCHAR(300) NOT NULL DEFAULT '',
	PRIMARY KEY (uid),
	KEY idx_sticker_pack (pack_uid, uid),
	FOREIGN KEY (pack_uid) REFERENCES {p}sticker_pack(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"sticker_owner", `CREATE TABLE IF NOT EXISTS {p}sticker_owner (
	user_uid INT UNSIGNED NOT NULL,
	pack_uid INT UNSIGNED NOT NULL,
	paid INT UNSIGNED NOT NULL DEFAULT 0,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (user_uid, pack_uid),
	KEY idx_sticker_owner_pack (pack_uid),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid),
	FOREIGN KEY (pack_uid) REFERENCES {p}sticker_pack(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"post_reminder", `CREATE TABLE IF NOT EXISTS {p}post_reminder (
	user_uid INT UNSIGNED NOT NULL,
	post_uid INT UNSIGNED NOT NULL,
	remind_at BIGINT UNSIGNED NOT NULL,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (user_uid, post_uid),
	KEY idx_post_reminder_due (remind_at),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 첫 화면에 다시 소개한 글. 소개가 끝난 뒤에도 남겨 같은 글이 되풀이되지 않게 한다.
	{"post_spotlight", `CREATE TABLE IF NOT EXISTS {p}post_spotlight (
	post_uid INT UNSIGNED NOT NULL,
	user_uid INT UNSIGNED NOT NULL,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	ends BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (post_uid),
	KEY idx_post_spotlight_ends (ends),
	KEY idx_post_spotlight_user (user_uid, created),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 탈퇴한 회원의 신원·거래·제재 기록. 만료 없이 보관하며 최고 관리자만 보고 지울 수 있다.
	{"withdrawn_member", `CREATE TABLE IF NOT EXISTS {p}withdrawn_member (
	uid INT UNSIGNED NOT NULL auto_increment,
	user_uid INT UNSIGNED NOT NULL,
	email VARCHAR(100) NOT NULL DEFAULT '',
	name VARCHAR(100) NOT NULL DEFAULT '',
	signup BIGINT UNSIGNED NOT NULL DEFAULT 0,
	withdrawn BIGINT UNSIGNED NOT NULL DEFAULT 0,
	records MEDIUMTEXT,
	PRIMARY KEY (uid),
	KEY idx_withdrawn_member_user (user_uid),
	KEY idx_withdrawn_member_email (email)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 다른 게시판 프로그램에서 옮겨 온 회원의 예전 아이디와 비밀번호. 비밀번호는 첫 로그인 때 bcrypt로 바뀌고 여기서는 지워진다.
	{"imported_member", `CREATE TABLE IF NOT EXISTS {p}imported_member (
	user_uid INT UNSIGNED NOT NULL,
	login_id VARCHAR(100) NOT NULL,
	password VARCHAR(255) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
	PRIMARY KEY (user_uid),
	KEY idx_imported_member_login (login_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 옮겨 온 글의 예전 주소. 검색 결과와 즐겨찾기로 들어온 방문자를 새 주소로 보낸다.
	{"imported_post", `CREATE TABLE IF NOT EXISTS {p}imported_post (
	board VARCHAR(30) CHARACTER SET ascii NOT NULL,
	old_id INT UNSIGNED NOT NULL,
	post_uid INT UNSIGNED NOT NULL,
	slug_key CHAR(40) CHARACTER SET ascii NOT NULL DEFAULT '',
	PRIMARY KEY (board, old_id),
	KEY idx_imported_post_slug (board, slug_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 약관·개인정보처리방침·소식 받기에 언제 무엇을 동의하고 거절했는지. 고치지 않고 쌓기만 한다.
	{"user_consent", `CREATE TABLE IF NOT EXISTS {p}user_consent (
	uid BIGINT UNSIGNED NOT NULL auto_increment,
	user_uid INT UNSIGNED NOT NULL,
	kind VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
	version VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
	granted TINYINT UNSIGNED NOT NULL DEFAULT 0,
	source VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
	wording VARCHAR(300) NOT NULL DEFAULT '',
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	KEY idx_user_consent_latest (user_uid, kind, uid),
	KEY idx_user_consent_kind (kind, user_uid, uid),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 로그인 메일과 따로 정한 연락받을 메일. 코드로 확인한 주소만 email에 들어간다.
	{"user_contact", `CREATE TABLE IF NOT EXISTS {p}user_contact (
	user_uid INT UNSIGNED NOT NULL,
	email VARCHAR(100) NOT NULL DEFAULT '',
	verified BIGINT UNSIGNED NOT NULL DEFAULT 0,
	pending VARCHAR(100) NOT NULL DEFAULT '',
	code CHAR(64) CHARACTER SET ascii NOT NULL DEFAULT '',
	code_expires BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (user_uid),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 되돌아오거나 스팸으로 신고된 주소. 인증 메일이 아닌 메일은 보내지 않는다.
	{"mail_suppression", `CREATE TABLE IF NOT EXISTS {p}mail_suppression (
	email VARCHAR(100) NOT NULL,
	reason VARCHAR(20) CHARACTER SET ascii NOT NULL DEFAULT '',
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (email)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 스킨 화면의 작은 게임이 남기는 기록. 회원마다 게임·모드별로 전체 기간(week 0)과 주마다(그 주 월요일의 날짜) 최고 기록 하나씩을 둔다.
	{"game_score", `CREATE TABLE IF NOT EXISTS {p}game_score (
	game VARCHAR(40) CHARACTER SET ascii NOT NULL,
	mode VARCHAR(40) CHARACTER SET ascii NOT NULL,
	week INT UNSIGNED NOT NULL DEFAULT 0,
	user_uid INT UNSIGNED NOT NULL,
	score INT UNSIGNED NOT NULL DEFAULT 0,
	play_ms INT UNSIGNED NOT NULL DEFAULT 0,
	detail VARCHAR(500) NOT NULL DEFAULT '',
	plays INT UNSIGNED NOT NULL DEFAULT 0,
	achieved BIGINT UNSIGNED NOT NULL DEFAULT 0,
	played BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (game, mode, week, user_uid),
	KEY idx_game_score_rank (game, mode, week, score),
	KEY idx_game_score_user (user_uid),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
}

func createCommunityTables(db *sql.DB, prefix string) error {
	for _, table := range communityTables {
		if _, err := db.Exec(strings.ReplaceAll(table.ddl, "{p}", prefix)); err != nil {
			return fmt.Errorf("create %s: %w", table.name, err)
		}
	}
	return nil
}

const (
	settingConsentSince   = "consent.since"
	settingLegalInstalled = "legal.installed"
)

// 동의를 기록하기 시작한 때를 한 번만 남긴다. 그 뒤에 가입한 회원에게만 첫 화면에서 약관 동의를 받는다.
func seedConsentSince(db *sql.DB, prefix string) error {
	now := time.Now().UnixMilli()
	_, err := db.Exec(fmt.Sprintf("INSERT IGNORE INTO %ssite_setting (setting_key, setting_value, updated) VALUES (?, ?, ?)", prefix),
		settingConsentSince, strconv.FormatInt(now, 10), now)
	return err
}

// 새로 설치한 날을 남긴다. 그날까지 나온 약관과 개인정보처리방침은 알림 없이 바로 시행한다.
func seedLegalInstalled(db *sql.DB, prefix string) error {
	now := time.Now()
	_, err := db.Exec(fmt.Sprintf("INSERT IGNORE INTO %ssite_setting (setting_key, setting_value, updated) VALUES (?, ?, ?)", prefix),
		settingLegalInstalled, now.In(time.FixedZone("KST", 9*60*60)).Format(time.DateOnly), now.UnixMilli())
	return err
}

func ensureCommunitySchema(db *sql.DB, prefix string) error {
	if err := createCommunityTables(db, prefix); err != nil {
		return err
	}
	for _, column := range []struct{ table, name, ddl string }{
		{"report", "target_type", "TINYINT UNSIGNED NOT NULL DEFAULT 0"},
		{"report", "target_uid", "INT UNSIGNED NOT NULL DEFAULT 0"},
		{"report", "reason", "TINYINT UNSIGNED NOT NULL DEFAULT 0"},
		{"report", "snapshot", "TEXT"},
		{"report", "resolution", "TINYINT UNSIGNED NOT NULL DEFAULT 0"},
		{"report", "resolved", "BIGINT UNSIGNED NOT NULL DEFAULT 0"},
		{"chat", "post_uid", "INT UNSIGNED NOT NULL DEFAULT 0"},
		// 처음부터 들어 있는 묶음의 이름표. 회원이 올린 묶음은 비어 있다.
		{"sticker_pack", "built_in", "VARCHAR(50) NOT NULL DEFAULT ''"},
		// 후기를 쓸 때 고르는 질문과 선택지
		{"item_kind", "questions", "TEXT"},
		// 사람이 쓴 사진 설명(옮겨 온 글)이면 1, AI가 만들었으면 0
		{"image_description", "written", "TINYINT UNSIGNED NOT NULL DEFAULT 0"},
		{"deal", "url_key", "CHAR(40) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT ''"},
	} {
		if err := ensureColumn(db, prefix+column.table, column.name, column.ddl); err != nil {
			return err
		}
	}
	for _, index := range []struct{ table, name, columns string }{
		{"report", "idx_report_target", "(target_type, target_uid)"},
		{"report", "idx_report_to_uid", "(to_uid, uid)"},
		{"trade", "idx_trade_price", "(price, post_uid)"},
		{"deal", "idx_deal_url_key", "(url_key, post_uid)"},
		// 목록과 글 수를 본문을 읽지 않고 색인만으로 구한다.
		{"post", "idx_post_board_list", "(board_uid, uid, status)"},
		// 제목 검색도 본문을 읽지 않는다.
		{"post", "idx_post_title_search", "(board_uid, uid, status, title)"},
	} {
		if err := ensureIndex(db, prefix+index.table, index.name, index.columns); err != nil {
			return err
		}
	}
	if err := seedConsentSince(db, prefix); err != nil {
		return err
	}
	return backfillDealUrlKeys(db, prefix)
}

// 이전 버전이 저장한 구매 링크에도 중복을 찾는 값을 채운다.
func backfillDealUrlKeys(db *sql.DB, prefix string) error {
	rows, err := db.Query(fmt.Sprintf("SELECT post_uid, url FROM %sdeal WHERE url_key = '' AND url <> ''", prefix))
	if err != nil {
		return err
	}
	defer rows.Close()
	keys := make(map[uint]string)
	for rows.Next() {
		var postUid uint
		var address string
		if err := rows.Scan(&postUid, &address); err != nil {
			return err
		}
		keys[postUid] = linkurl.Key(address)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_ = rows.Close()
	for postUid, key := range keys {
		if _, err := db.Exec(fmt.Sprintf("UPDATE %sdeal SET url_key = ? WHERE post_uid = ?", prefix), key, postUid); err != nil {
			return err
		}
	}
	return nil
}

func ensureColumn(db *sql.DB, table, name, ddl string) error {
	var count uint
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`, table, name).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, name, ddl))
	return err
}

func ensureIndex(db *sql.DB, table, name, columns string) error {
	var count uint
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = ?`, table, name).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD KEY %s %s", table, name, columns))
	return err
}
