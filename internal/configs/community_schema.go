package configs

import (
	"database/sql"
	"fmt"
	"strings"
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
}

func createCommunityTables(db *sql.DB, prefix string) error {
	for _, table := range communityTables {
		if _, err := db.Exec(strings.ReplaceAll(table.ddl, "{p}", prefix)); err != nil {
			return fmt.Errorf("create %s: %w", table.name, err)
		}
	}
	return nil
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
	} {
		if err := ensureColumn(db, prefix+column.table, column.name, column.ddl); err != nil {
			return err
		}
	}
	for _, index := range []struct{ table, name, columns string }{
		{"report", "idx_report_target", "(target_type, target_uid)"},
		{"report", "idx_report_to_uid", "(to_uid, uid)"},
		{"trade", "idx_trade_price", "(price, post_uid)"},
	} {
		if err := ensureIndex(db, prefix+index.table, index.name, index.columns); err != nil {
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
