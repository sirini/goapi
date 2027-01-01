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
	// 회원이 어떤 화면에 대해 남긴 제안. 운영자가 승인한 것만 보인다.
	{"suggestion", `CREATE TABLE IF NOT EXISTS {p}suggestion (
	uid INT UNSIGNED NOT NULL auto_increment,
	user_uid INT UNSIGNED NOT NULL,
	target VARCHAR(190) NOT NULL,
	title VARCHAR(400) NOT NULL DEFAULT '',
	kind TINYINT UNSIGNED NOT NULL DEFAULT 0,
	content TEXT NOT NULL,
	source VARCHAR(2000) NOT NULL DEFAULT '',
	status TINYINT UNSIGNED NOT NULL DEFAULT 0,
	answer VARCHAR(1800) NOT NULL DEFAULT '',
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	handled BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	KEY idx_suggestion_target (target, status),
	KEY idx_suggestion_status (status, handled),
	KEY idx_suggestion_user (user_uid, created),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid)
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
	// 회원이 모아 둔 글과 그 묶음. folder_uid가 0이면 묶지 않은 것이다.
	{"scrap_folder", `CREATE TABLE IF NOT EXISTS {p}scrap_folder (
	uid INT UNSIGNED NOT NULL auto_increment,
	user_uid INT UNSIGNED NOT NULL,
	name VARCHAR(120) NOT NULL DEFAULT '',
	PRIMARY KEY (uid),
	UNIQUE KEY uq_scrap_folder_name (user_uid, name),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"post_scrap", `CREATE TABLE IF NOT EXISTS {p}post_scrap (
	user_uid INT UNSIGNED NOT NULL,
	post_uid INT UNSIGNED NOT NULL,
	folder_uid INT UNSIGNED NOT NULL DEFAULT 0,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (user_uid, post_uid),
	KEY idx_post_scrap_list (user_uid, folder_uid, created),
	KEY idx_post_scrap_post (post_uid),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 게시판마다 글을 쓸 때 더 받는 항목과 글마다 적은 값
	{"board_field", `CREATE TABLE IF NOT EXISTS {p}board_field (
	uid INT UNSIGNED NOT NULL auto_increment,
	board_uid INT UNSIGNED NOT NULL,
	name VARCHAR(240) NOT NULL DEFAULT '',
	kind VARCHAR(20) CHARACTER SET ascii NOT NULL DEFAULT 'text',
	options TEXT,
	hint VARCHAR(600) NOT NULL DEFAULT '',
	required TINYINT UNSIGNED NOT NULL DEFAULT 0,
	sort INT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	KEY idx_board_field_list (board_uid, sort),
	FOREIGN KEY (board_uid) REFERENCES {p}board(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"post_field", `CREATE TABLE IF NOT EXISTS {p}post_field (
	post_uid INT UNSIGNED NOT NULL,
	field_uid INT UNSIGNED NOT NULL,
	value TEXT NOT NULL,
	PRIMARY KEY (post_uid, field_uid),
	KEY idx_post_field_field (field_uid),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE,
	FOREIGN KEY (field_uid) REFERENCES {p}board_field(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 글에 붙인 투표. 한 글에 하나만 둔다.
	{"poll", `CREATE TABLE IF NOT EXISTS {p}poll (
	post_uid INT UNSIGNED NOT NULL,
	question VARCHAR(600) NOT NULL DEFAULT '',
	max_choices TINYINT UNSIGNED NOT NULL DEFAULT 1,
	ends BIGINT UNSIGNED NOT NULL DEFAULT 0,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (post_uid),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"poll_choice", `CREATE TABLE IF NOT EXISTS {p}poll_choice (
	uid INT UNSIGNED NOT NULL auto_increment,
	post_uid INT UNSIGNED NOT NULL,
	label VARCHAR(600) NOT NULL DEFAULT '',
	-- 다른 프로그램에서 옮겨 온 투표의 표 수. 누가 골랐는지는 옮기지 않는다.
	imported INT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	KEY idx_poll_choice_post (post_uid),
	FOREIGN KEY (post_uid) REFERENCES {p}poll(post_uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"poll_vote", `CREATE TABLE IF NOT EXISTS {p}poll_vote (
	post_uid INT UNSIGNED NOT NULL,
	user_uid INT UNSIGNED NOT NULL,
	choice_uid INT UNSIGNED NOT NULL,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (post_uid, user_uid, choice_uid),
	KEY idx_poll_vote_choice (choice_uid),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid),
	FOREIGN KEY (choice_uid) REFERENCES {p}poll_choice(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 관리자가 지운 글. 정한 날이 지나면 첨부와 함께 아주 지운다. status는 지우기 전의 상태다.
	{"post_trash", `CREATE TABLE IF NOT EXISTS {p}post_trash (
	post_uid INT UNSIGNED NOT NULL,
	status TINYINT NOT NULL DEFAULT 0,
	user_uid INT UNSIGNED NOT NULL DEFAULT 0,
	reason VARCHAR(200) NOT NULL DEFAULT '',
	removed BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (post_uid),
	KEY idx_post_trash_removed (removed),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 휴지통에 든 글의 댓글이 지워지기 전에 가졌던 상태
	{"comment_trash", `CREATE TABLE IF NOT EXISTS {p}comment_trash (
	comment_uid INT UNSIGNED NOT NULL,
	post_uid INT UNSIGNED NOT NULL,
	status TINYINT NOT NULL DEFAULT 0,
	PRIMARY KEY (comment_uid),
	KEY idx_comment_trash_post (post_uid),
	FOREIGN KEY (comment_uid) REFERENCES {p}comment(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 쓰다 만 글. 회원이 다른 기기에서도 이어 쓴다. data는 웹 편집기가 저장한 JSON이다.
	{"post_draft", `CREATE TABLE IF NOT EXISTS {p}post_draft (
	uid INT UNSIGNED NOT NULL auto_increment,
	user_uid INT UNSIGNED NOT NULL,
	board_uid INT UNSIGNED NOT NULL,
	title VARCHAR(600) NOT NULL DEFAULT '',
	data MEDIUMTEXT NOT NULL,
	modified BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	KEY idx_post_draft_list (user_uid, modified),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid),
	FOREIGN KEY (board_uid) REFERENCES {p}board(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 글쓴이가 정한 요약과 표지. 정하지 않은 글에는 행이 없다.
	{"post_meta", `CREATE TABLE IF NOT EXISTS {p}post_meta (
	post_uid INT UNSIGNED NOT NULL,
	summary VARCHAR(1200) NOT NULL DEFAULT '',
	cover VARCHAR(300) NOT NULL DEFAULT '',
	PRIMARY KEY (post_uid),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 게시판에서 새 글을 쓸 때 미리 채워 두는 내용
	{"board_template", `CREATE TABLE IF NOT EXISTS {p}board_template (
	board_uid INT UNSIGNED NOT NULL,
	content MEDIUMTEXT NOT NULL,
	PRIMARY KEY (board_uid),
	FOREIGN KEY (board_uid) REFERENCES {p}board(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 게시판마다 정하는 글쓰기 규칙과 위아래 안내 글
	{"board_rule", `CREATE TABLE IF NOT EXISTS {p}board_rule (
	board_uid INT UNSIGNED NOT NULL,
	lock_commented TINYINT UNSIGNED NOT NULL DEFAULT 0,
	lock_days INT UNSIGNED NOT NULL DEFAULT 0,
	own_only TINYINT UNSIGNED NOT NULL DEFAULT 0,
	always_secret TINYINT UNSIGNED NOT NULL DEFAULT 0,
	min_length INT UNSIGNED NOT NULL DEFAULT 0,
	max_length INT UNSIGNED NOT NULL DEFAULT 0,
	max_files INT UNSIGNED NOT NULL DEFAULT 0,
	max_file_mb INT UNSIGNED NOT NULL DEFAULT 0,
	mail_new_post TINYINT UNSIGNED NOT NULL DEFAULT 0,
	header MEDIUMTEXT NOT NULL,
	footer MEDIUMTEXT NOT NULL,
	PRIMARY KEY (board_uid),
	FOREIGN KEY (board_uid) REFERENCES {p}board(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 글을 고치기 전의 제목과 본문. 글쓴이와 게시판 관리자만 본다.
	{"post_revision", `CREATE TABLE IF NOT EXISTS {p}post_revision (
	uid INT UNSIGNED NOT NULL auto_increment,
	post_uid INT UNSIGNED NOT NULL,
	user_uid INT UNSIGNED NOT NULL DEFAULT 0,
	title VARCHAR(300) NOT NULL DEFAULT '',
	content MEDIUMTEXT NOT NULL,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	KEY idx_post_revision_post (post_uid, uid),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 소개, 자주 묻는 질문처럼 주소가 정해진 화면
	{"site_page", `CREATE TABLE IF NOT EXISTS {p}site_page (
	uid INT UNSIGNED NOT NULL auto_increment,
	slug VARCHAR(50) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
	title VARCHAR(600) NOT NULL DEFAULT '',
	content MEDIUMTEXT NOT NULL,
	folded TINYINT UNSIGNED NOT NULL DEFAULT 0,
	hidden TINYINT UNSIGNED NOT NULL DEFAULT 0,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	modified BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	UNIQUE KEY uk_site_page_slug (slug)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 관리 메뉴의 일부를 맡은 회원
	{"admin_staff", `CREATE TABLE IF NOT EXISTS {p}admin_staff (
	user_uid INT UNSIGNED NOT NULL,
	menus VARCHAR(300) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
	PRIMARY KEY (user_uid),
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 회원 그룹. 게시판을 묶는 group과는 다르다.
	{"member_group", `CREATE TABLE IF NOT EXISTS {p}member_group (
	uid INT UNSIGNED NOT NULL auto_increment,
	name VARCHAR(180) NOT NULL,
	memo VARCHAR(1200) NOT NULL DEFAULT '',
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	UNIQUE KEY uk_member_group_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"member_group_user", `CREATE TABLE IF NOT EXISTS {p}member_group_user (
	group_uid INT UNSIGNED NOT NULL,
	user_uid INT UNSIGNED NOT NULL,
	added BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (group_uid, user_uid),
	KEY idx_member_group_user (user_uid),
	FOREIGN KEY (group_uid) REFERENCES {p}member_group(uid) ON DELETE CASCADE,
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 회원 그룹에 맡긴 게시판과 맡기기 전의 레벨. 맡긴 동안 게시판의 레벨은 254다.
	{"board_gate", `CREATE TABLE IF NOT EXISTS {p}board_gate (
	board_uid INT UNSIGNED NOT NULL,
	scope TINYINT UNSIGNED NOT NULL,
	level_list TINYINT UNSIGNED NOT NULL DEFAULT 0,
	level_view TINYINT UNSIGNED NOT NULL DEFAULT 0,
	level_write TINYINT UNSIGNED NOT NULL DEFAULT 0,
	level_comment TINYINT UNSIGNED NOT NULL DEFAULT 0,
	level_download TINYINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (board_uid),
	FOREIGN KEY (board_uid) REFERENCES {p}board(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	{"board_group", `CREATE TABLE IF NOT EXISTS {p}board_group (
	board_uid INT UNSIGNED NOT NULL,
	group_uid INT UNSIGNED NOT NULL,
	PRIMARY KEY (board_uid, group_uid),
	KEY idx_board_group (group_uid),
	FOREIGN KEY (board_uid) REFERENCES {p}board(uid) ON DELETE CASCADE,
	FOREIGN KEY (group_uid) REFERENCES {p}member_group(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 누가 썼는지 저장하지 않는 게시판과 그 글에 적는 공용 회원
	{"anonymous_board", `CREATE TABLE IF NOT EXISTS {p}anonymous_board (
	board_uid INT UNSIGNED NOT NULL,
	user_uid INT UNSIGNED NOT NULL,
	PRIMARY KEY (board_uid),
	FOREIGN KEY (board_uid) REFERENCES {p}board(uid) ON DELETE CASCADE,
	FOREIGN KEY (user_uid) REFERENCES {p}user(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 익명 글과 댓글을 쓴 브라우저만 가진 열쇠의 해시. comment_uid가 0이면 글의 열쇠다.
	{"anonymous_key", `CREATE TABLE IF NOT EXISTS {p}anonymous_key (
	post_uid INT UNSIGNED NOT NULL,
	comment_uid INT UNSIGNED NOT NULL DEFAULT 0,
	alias INT UNSIGNED NOT NULL DEFAULT 0,
	key_hash BINARY(32) NOT NULL,
	PRIMARY KEY (post_uid, comment_uid),
	KEY idx_anonymous_key_comment (comment_uid),
	FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 가입, 로그인, 글쓰기를 막은 접속 주소
	{"ip_block", `CREATE TABLE IF NOT EXISTS {p}ip_block (
	uid INT UNSIGNED NOT NULL auto_increment,
	address VARCHAR(50) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
	memo VARCHAR(400) NOT NULL DEFAULT '',
	user_uid INT UNSIGNED NOT NULL DEFAULT 0,
	created BIGINT UNSIGNED NOT NULL DEFAULT 0,
	expires BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	UNIQUE KEY uk_ip_block_address (address)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`},
	// 회원이 받지 않기로 한 알림 종류
	{"noti_mute", `CREATE TABLE IF NOT EXISTS {p}noti_mute (
	user_uid INT UNSIGNED NOT NULL,
	type TINYINT UNSIGNED NOT NULL,
	PRIMARY KEY (user_uid, type),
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
		// 로그인 하나(기기 하나)의 이름과 회원이 알아볼 기기 이름, 처음 로그인한 때
		{"user_token", "sid", "CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT ''"},
		{"user_token", "device", "VARCHAR(60) NOT NULL DEFAULT ''"},
		{"user_token", "created", "BIGINT UNSIGNED NOT NULL DEFAULT 0"},
		// 댓글을 닫아 둔 글이면 1
		{"post", "comments_closed", "TINYINT UNSIGNED NOT NULL DEFAULT 0"},
		// 회원이 별명을 마지막으로 바꾼 때. 0이면 바꾼 적이 없다.
		{"user", "renamed", "BIGINT UNSIGNED NOT NULL DEFAULT 0"},
		// 첨부 파일을 내려받은 횟수
		{"file", "downloads", "INT UNSIGNED NOT NULL DEFAULT 0"},
		// 분류를 보여 주는 순서. 같으면 번호 순서다.
		{"board_category", "sort", "INT UNSIGNED NOT NULL DEFAULT 0"},
		// 본문 사진의 이름과 대체 글, 크기. 이 열이 생기기 전에 올린 사진은 비어 있다.
		{"image", "name", "VARCHAR(800) NOT NULL DEFAULT ''"},
		{"image", "alt", "VARCHAR(800) NOT NULL DEFAULT ''"},
		{"image", "width", "SMALLINT UNSIGNED NOT NULL DEFAULT 0"},
		{"image", "height", "SMALLINT UNSIGNED NOT NULL DEFAULT 0"},
		// 쓰다 만 글을 올릴 시각. 0이면 예약하지 않았다. 올리지 못했으면 그 까닭을 남긴다.
		{"post_draft", "publish_at", "BIGINT UNSIGNED NOT NULL DEFAULT 0"},
		{"post_draft", "publish_error", "VARCHAR(300) NOT NULL DEFAULT ''"},
		{"deal", "url_key", "CHAR(40) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT ''"},
	} {
		if err := ensureColumn(db, prefix+column.table, column.name, column.ddl); err != nil {
			return err
		}
	}
	for _, index := range []struct{ table, name, columns string }{
		{"report", "idx_report_target", "(target_type, target_uid)"},
		{"post_draft", "idx_post_draft_publish", "(publish_at, uid)"},
		// 태그가 겹치는 최근 글을 색인만으로 찾는다.
		{"post_hashtag", "idx_post_hashtag_recent", "(hashtag_uid, board_uid, post_uid)"},
		{"report", "idx_report_to_uid", "(to_uid, uid)"},
		{"trade", "idx_trade_price", "(price, post_uid)"},
		{"deal", "idx_deal_url_key", "(url_key, post_uid)"},
		// 목록과 글 수를 본문을 읽지 않고 색인만으로 구한다.
		{"post", "idx_post_board_list", "(board_uid, uid, status)"},
		// 분류를 골라 볼 때도 글 수와 목록을 색인만으로 구한다.
		{"post", "idx_post_category_list", "(category_uid, uid, status, board_uid)"},
		// 추천·댓글이 많은 순서를 색인만으로 센다.
		{"post_like", "idx_post_like_board", "(board_uid, post_uid, liked)"},
		{"comment", "idx_comment_board_post", "(board_uid, post_uid, status)"},
		// 제목 검색도 본문을 읽지 않는다.
		{"post", "idx_post_title_search", "(board_uid, uid, status, title)"},
	} {
		if err := ensureIndex(db, prefix+index.table, index.name, index.columns); err != nil {
			return err
		}
	}
	if err := widenCategoryName(db, prefix); err != nil {
		return err
	}
	if err := repairPostCategories(db, prefix); err != nil {
		return err
	}
	if err := seedConsentSince(db, prefix); err != nil {
		return err
	}
	return backfillDealUrlKeys(db, prefix)
}

// 이스케이프한 이름까지 담도록 넓힌다. 이미 넓으면 표를 다시 만들지 않는다.
func widenCategoryName(db *sql.DB, prefix string) error {
	const width = 150
	var length int
	if err := db.QueryRow(`SELECT CHARACTER_MAXIMUM_LENGTH FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'name'`, prefix+"board_category").Scan(&length); err != nil {
		return err
	}
	if length >= width {
		return nil
	}
	_, err := db.Exec(fmt.Sprintf("ALTER TABLE %sboard_category MODIFY COLUMN name VARCHAR(%d) NOT NULL DEFAULT ''", prefix, width))
	return err
}

// v2.5.0까지의 웹은 분류를 고르지 않은 글을 다른 게시판의 분류로 저장했다. 그런 글을 제 게시판의 첫 분류로 옮긴다.
// 분류가 하나도 없는 게시판에는 글을 쓸 수 없으므로 하나를 만들어 준다. 고칠 것이 없으면 아무것도 바뀌지 않는다.
func repairPostCategories(db *sql.DB, prefix string) error {
	for _, query := range []string{
		"INSERT INTO {p}board_category (board_uid, name) SELECT b.uid, '일반' FROM {p}board b WHERE NOT EXISTS (SELECT 1 FROM {p}board_category c WHERE c.board_uid = b.uid)",
		`UPDATE {p}post p JOIN {p}board_category w ON w.uid = p.category_uid AND w.board_uid <> p.board_uid
			SET p.category_uid = (SELECT c.uid FROM {p}board_category c WHERE c.board_uid = p.board_uid ORDER BY c.sort, c.uid LIMIT 1)`,
	} {
		if _, err := db.Exec(strings.ReplaceAll(query, "{p}", prefix)); err != nil {
			return err
		}
	}
	return nil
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
