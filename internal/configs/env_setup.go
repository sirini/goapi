package configs

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/AlecAivazis/survey/v2"
	"github.com/fatih/color"
	"github.com/google/uuid"
)

type DBInfo struct {
	Host    string
	User    string
	Pass    string
	Name    string
	Port    string
	Prefix  string
	Socket  string
	MaxIdle string
	MaxOpen string
}

type AdminInfo struct {
	Id string
	Pw string
}

// 게시판 생성 시 기본값 정의
const (
	CREATE_BOARD_ADMIN       = 1
	CREATE_BOARD_TYPE        = 0 /* board */
	CREATE_BOARD_NAME        = "board name"
	CREATE_BOARD_INFO        = "description for this board"
	CREATE_BOARD_ROWS        = 15
	CREATE_BOARD_WIDTH       = 1000
	CREATE_BOARD_USE_CAT     = 1
	CREATE_BOARD_LV_LIST     = 0
	CREATE_BOARD_LV_VIEW     = 0
	CREATE_BOARD_LV_WRITE    = 1 /* 0 is not allowed */
	CREATE_BOARD_LV_COMMENT  = 1 /* 0 is not allowed */
	CREATE_BOARD_LV_DOWNLOAD = 1 /* 0 is not allowed */
	CREATE_BOARD_PT_VIEW     = 0
	CREATE_BOARD_PT_WRITE    = 5
	CREATE_BOARD_PT_COMMENT  = 2
	CREATE_BOARD_PT_DOWNLOAD = -10
)

// 게시판 타입 목록
const (
	BOARD_DEFAULT = 0
	BOARD_GALLERY = 1
	BOARD_BLOG    = 2
	BOARD_WEBZINE = 3
	BOARD_TRADE   = 4
)

// NUBO 백엔드 실행 시 설치 여부 검사 후 필요 시 설치 진행
func Install() bool {
	if isInstalled := isAlreadyInstalled(); isInstalled {
		return true
	}

	welcome()

	dbInfo := askDBInfo()
	if len(dbInfo.Pass) < 1 {
		return false
	}

	adminInfo := askAdminInfo()
	if len(adminInfo.Id) < 1 {
		return false
	}

	if isEnv := makeEnv(dbInfo, adminInfo); !isEnv {
		return false
	}

	dbNoName, _ := connWithoutName(dbInfo)
	defer dbNoName.Close()

	if isDB := createDatabase(dbNoName, dbInfo.Name); !isDB {
		fmt.Printf(" [createDatabase] Failed to create database: %s\n", dbInfo.Name)
		return false
	}

	db, _ := connWithName(dbInfo)
	defer db.Close()

	if err := createTables(db, dbInfo); err != nil {
		return false
	}
	insertRows(db, dbInfo, adminInfo)

	return true
}

// 바이너리 실행 시 "update" 인자가 넘어오면 업데이트 진행
func Update(db *sql.DB, prefix string) {
	red := color.New(color.FgRed).SprintFunc()
	yellow := color.New(color.FgYellow).SprintFunc()
	green := color.New(color.FgGreen).SprintFunc()

	fmt.Println("⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯")
	fmt.Printf(" → Update from ~v1.0.5 to %s\n", yellow("v2.10.0"))

	if err := createTradeTable(db, prefix); err != nil {
		fmt.Printf("%s\n", red(err.Error()))
	}

	fmt.Printf(" → created a new table: %s\n", green("trade"))
	fmt.Println(` → Now NUBO (goapi) starts a backend service`)
	fmt.Println("⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯")
}

// InstallSchema adds tables and columns introduced after the initial installation.
// It is safe to run repeatedly with `goapi install`.
func InstallSchema(db *sql.DB, prefix string) error {
	if err := createOAuthTables(db, prefix); err != nil {
		return err
	}
	createSkinSettingTable(db, prefix)
	if err := createBadgeTables(db, prefix); err != nil {
		return err
	}
	if err := seedBuiltInBadges(db, prefix); err != nil {
		return err
	}
	if err := backfillBuiltInBadges(db, prefix); err != nil {
		return err
	}
	if err := createPushDeviceTable(db, prefix); err != nil {
		return err
	}
	if err := createSignupInviteTable(db, prefix); err != nil {
		return err
	}
	if err := createMailCampaignTable(db, prefix); err != nil {
		return err
	}
	if err := createMailDeliveryTable(db, prefix); err != nil {
		return err
	}
	if err := ensureNotificationSenderForeignKey(db, prefix); err != nil {
		return err
	}
	if err := ensureChatSchema(db, prefix); err != nil {
		return err
	}
	if err := ensureTradeSchema(db, prefix); err != nil {
		return err
	}
	if err := ensureReactionSchema(db, prefix); err != nil {
		return err
	}
	if err := ensureCommentThreadSchema(db, prefix); err != nil {
		return err
	}
	if err := ensureUserLocaleSchema(db, prefix); err != nil {
		return err
	}
	if err := ensureSiteSettingSchema(db, prefix); err != nil {
		return err
	}
	if err := ensureAiUsageSchema(db, prefix); err != nil {
		return err
	}
	if err := ensurePointHistorySchema(db, prefix); err != nil {
		return err
	}
	if err := ensureCommentHelpfulSchema(db, prefix); err != nil {
		return err
	}
	if err := ensureCommunitySchema(db, prefix); err != nil {
		return err
	}
	var count uint
	err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'skin_key'`, prefix+"board").Scan(&count)
	if err != nil {
		return err
	}
	if count == 0 {
		_, err = db.Exec(fmt.Sprintf("ALTER TABLE %sboard ADD COLUMN skin_key VARCHAR(80) NOT NULL DEFAULT 'nubo-basic-board' AFTER type", prefix))
	}
	return err
}

// user 테이블에 사용자 선호 언어(locale) 컬럼이 없으면 추가한다.
func ensureUserLocaleSchema(db *sql.DB, prefix string) error {
	table := prefix + "user"
	var count uint
	err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'locale'`, table).Scan(&count)
	if err != nil {
		return err
	}
	if count == 0 {
		_, err = db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN locale VARCHAR(16) NOT NULL DEFAULT '' AFTER signature", table))
	}
	return err
}

// 런타임 사이트·AI·보상 정책을 저장하는 site_setting 테이블을 생성한다.
func ensureSiteSettingSchema(db *sql.DB, prefix string) error {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %ssite_setting (
  setting_key VARCHAR(100) NOT NULL,
  setting_value TEXT NOT NULL,
  updated BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (setting_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	_, err := db.Exec(query)
	return err
}

// 월별 AI 예산과 사용자 일일 사용량을 추적하는 ai_usage_log 테이블을 생성한다.
func ensureAiUsageSchema(db *sql.DB, prefix string) error {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %sai_usage_log (
  uid INT UNSIGNED NOT NULL auto_increment,
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  board_uid INT UNSIGNED NOT NULL DEFAULT 0,
  action VARCHAR(32) NOT NULL DEFAULT '',
  model VARCHAR(120) NOT NULL DEFAULT '',
  input_tokens INT UNSIGNED NOT NULL DEFAULT 0,
  output_tokens INT UNSIGNED NOT NULL DEFAULT 0,
  cost_micro_usd BIGINT UNSIGNED NOT NULL DEFAULT 0,
  points_charged INT NOT NULL DEFAULT 0,
  created BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY idx_ai_usage_created (created),
  KEY idx_ai_usage_user_created (user_uid, created)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	_, err := db.Exec(query)
	return err
}

// 댓글 '도움이 됐어요' 감사 기록 테이블을 생성한다.
func ensureCommentHelpfulSchema(db *sql.DB, prefix string) error {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %scomment_helpful (
  comment_uid INT UNSIGNED NOT NULL,
  user_uid INT UNSIGNED NOT NULL,
  created BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (comment_uid, user_uid),
  KEY idx_ch_comment (comment_uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	_, err := db.Exec(query)
	return err
}

// point_history 테이블에 생성 시각(created) 컬럼이 없으면 추가한다.
func ensurePointHistorySchema(db *sql.DB, prefix string) error {
	table := prefix + "point_history"
	var count uint
	err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'created'`, table).Scan(&count)
	if err != nil {
		return err
	}
	if count == 0 {
		_, err = db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN created BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER point", table))
	}
	return err
}

// 기존 2단계 comment 테이블을 다층 스레드 원본으로 확장하고 재실행 가능성을 유지한다.
// reply_uid는 구 계약(스레드 루트 uid)을 그대로 유지하고 parent_uid·depth를 추가한다.
func ensureCommentThreadSchema(db *sql.DB, prefix string) error {
	table := prefix + "comment"
	if err := ensureCommentThreadColumns(db, table); err != nil {
		return err
	}
	return backfillCommentThreadColumns(db, table)
}

func ensureCommentThreadColumns(db *sql.DB, table string) error {
	columns := []struct{ name, ddl string }{
		{"parent_uid", "ALTER TABLE %s ADD COLUMN parent_uid INT UNSIGNED NOT NULL DEFAULT 0 AFTER reply_uid"},
		{"depth", "ALTER TABLE %s ADD COLUMN depth SMALLINT UNSIGNED NOT NULL DEFAULT 0 AFTER parent_uid"},
	}
	for _, column := range columns {
		var count uint
		if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`, table, column.name).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			if _, err := db.Exec(fmt.Sprintf(column.ddl, table)); err != nil {
				return err
			}
		}
	}
	var indexCount uint
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = 'idx_comment_parent'`, table).Scan(&indexCount); err != nil {
		return err
	}
	if indexCount == 0 {
		if _, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD KEY idx_comment_parent (parent_uid)", table)); err != nil {
			return err
		}
	}
	return nil
}

// 2단계 시절 데이터를 parent_uid·depth로 백필한다. parent_uid가 0인 행만 다루므로
// 새로 쓴 다층 행은 다시 건드리지 않는다.
func backfillCommentThreadColumns(db *sql.DB, table string) error {
	_, err := db.Exec(fmt.Sprintf(`UPDATE %s SET
		parent_uid = IF(reply_uid = uid OR reply_uid = 0, 0, reply_uid),
		depth = IF(reply_uid = uid OR reply_uid = 0, 0, 1)
		WHERE parent_uid = 0 AND depth = 0`, table))
	return err
}

func ensureChatSchema(db *sql.DB, prefix string) error {
	table := prefix + "chat"
	var count uint
	err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'read_at'`, table).Scan(&count)
	if err != nil {
		return err
	}
	if count == 0 {
		if _, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN read_at BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER timestamp", table)); err != nil {
			return err
		}
	}

	var messageLength sql.NullInt64
	err = db.QueryRow(`SELECT CHARACTER_MAXIMUM_LENGTH FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'message' LIMIT 1`, table).Scan(&messageLength)
	if err != nil {
		return err
	}
	if !messageLength.Valid {
		return fmt.Errorf("chat message column metadata is unavailable")
	}
	if messageLength.Int64 < 2000 {
		if _, err := db.Exec(fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN message VARCHAR(2000) NOT NULL DEFAULT ''", table)); err != nil {
			return err
		}
	}

	err = db.QueryRow(`SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = 'idx_chat_recipient_sender_uid'`, table).Scan(&count)
	if err != nil {
		return err
	}
	if count == 0 {
		_, err = db.Exec(fmt.Sprintf("ALTER TABLE %s ADD KEY idx_chat_recipient_sender_uid (to_uid, from_uid, uid)", table))
	}
	return err
}

func ensureTradeSchema(db *sql.DB, prefix string) error {
	if err := createTradeTable(db, prefix); err != nil {
		return err
	}
	table := prefix + "trade"
	for _, column := range []struct {
		name string
		ddl  string
	}{
		{"price_type", "TINYINT UNSIGNED NOT NULL DEFAULT 0 AFTER price"},
		{"currency", "CHAR(3) NOT NULL DEFAULT 'KRW' AFTER price_type"},
	} {
		var count uint
		err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`, table, column.name).Scan(&count)
		if err != nil {
			return err
		}
		if count == 0 {
			if _, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column.name, column.ddl)); err != nil {
				return err
			}
		}
	}
	if _, err := db.Exec(fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN price BIGINT UNSIGNED NOT NULL DEFAULT 0", table)); err != nil {
		return err
	}

	var uniqueCount uint
	err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'post_uid' AND NON_UNIQUE = 0`, table).Scan(&uniqueCount)
	if err != nil {
		return err
	}
	if uniqueCount == 0 {
		if _, err := db.Exec(fmt.Sprintf("DELETE newer FROM %[1]s newer JOIN %[1]s older ON newer.post_uid = older.post_uid AND newer.uid > older.uid", table)); err != nil {
			return err
		}
		_, err = db.Exec(fmt.Sprintf("ALTER TABLE %s ADD UNIQUE KEY uq_trade_post_uid (post_uid)", table))
	}
	if err != nil {
		return err
	}
	_, err = db.Exec(fmt.Sprintf(`UPDATE %sboard SET skin_key = 'nubo-basic-trade'
		WHERE type = ? AND skin_key = 'nubo-basic-board'`, prefix), BOARD_TRADE)
	return err
}

func ensureNotificationSenderForeignKey(db *sql.DB, prefix string) error {
	table := prefix + "notification"
	expectedReference := prefix + "user"
	var referencedTable sql.NullString
	err := db.QueryRow(`SELECT REFERENCED_TABLE_NAME FROM information_schema.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND CONSTRAINT_NAME = 'fk_nf'
		AND COLUMN_NAME = 'from_uid' LIMIT 1`, table).Scan(&referencedTable)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == nil && referencedTable.Valid && referencedTable.String == expectedReference {
		return nil
	}
	if err == nil {
		if _, err := db.Exec(fmt.Sprintf("ALTER TABLE %s DROP FOREIGN KEY fk_nf", table)); err != nil {
			return err
		}
	}
	_, err = db.Exec(notificationSenderForeignKeyDDL(prefix))
	return err
}

func notificationSenderForeignKeyDDL(prefix string) string {
	return fmt.Sprintf("ALTER TABLE %snotification ADD CONSTRAINT fk_nf FOREIGN KEY (from_uid) REFERENCES %suser(uid)", prefix, prefix)
}

type reactionLikeTableSpec struct {
	table         string
	targetColumn  string
	targetName    string
	uniqueIndex   string
	reactionIndex string
	boardFk       string
	targetFk      string
	userFk        string
}

// 기존 좋아요 테이블을 다중 리액션 원본으로 확장하고 재실행 가능성을 유지한다.
func ensureReactionSchema(db *sql.DB, prefix string) error {
	specs := []reactionLikeTableSpec{
		{
			table: "post_like", targetColumn: "post_uid", targetName: "post",
			uniqueIndex: "uq_post_like_post_user", reactionIndex: "idx_post_like_reaction",
			boardFk: "fk_plb", targetFk: "fk_plp", userFk: "fk_plu",
		},
		{
			table: "comment_like", targetColumn: "comment_uid", targetName: "comment",
			uniqueIndex: "uq_comment_like_comment_user", reactionIndex: "idx_comment_like_reaction",
			boardFk: "fk_clb", targetFk: "fk_clc", userFk: "fk_clu",
		},
	}
	for _, spec := range specs {
		table := prefix + spec.table
		if err := ensureReactionLikeColumn(db, table); err != nil {
			return err
		}
		if err := migrateLikeTableForReactions(db, table, prefix, spec); err != nil {
			return err
		}
	}
	return nil
}

func ensureReactionLikeColumn(db *sql.DB, table string) error {
	var count uint
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'reaction_type'`, table).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if _, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN reaction_type TINYINT UNSIGNED NOT NULL DEFAULT 0 AFTER liked", table)); err != nil {
			return err
		}
	}
	// 이행 중 예전 서버가 남긴 좋아요를 리액션 원본으로 다시 맞춘다.
	_, err := db.Exec(fmt.Sprintf("UPDATE %s SET reaction_type = ? WHERE liked = 1 AND reaction_type = 0", table), uint8(1))
	return err
}

func migrateLikeTableForReactions(db *sql.DB, table string, prefix string, spec reactionLikeTableSpec) error {
	var hasPK uint
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = 'PRIMARY'`, table).Scan(&hasPK); err != nil {
		return err
	}
	if hasPK == 0 {
		if _, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN uid BIGINT UNSIGNED NOT NULL auto_increment, ADD PRIMARY KEY (uid)", table)); err != nil {
			return err
		}
	}

	if err := validateReactionTableReferences(db, table, spec, prefix); err != nil {
		return err
	}

	removed, err := deduplicateReactionLikeRows(db, table, spec.targetColumn)
	if err != nil {
		return err
	}
	log.Printf("[install] %s duplicate reaction rows removed: %d", table, removed)

	if err := ensureReactionTableIndex(db, table, spec.uniqueIndex,
		fmt.Sprintf("UNIQUE KEY %s (%s, user_uid)", spec.uniqueIndex, spec.targetColumn)); err != nil {
		return err
	}
	return ensureReactionTableIndex(db, table, spec.reactionIndex,
		fmt.Sprintf("KEY %s (%s, reaction_type)", spec.reactionIndex, spec.targetColumn))
}

func ensureReactionTableIndex(db *sql.DB, table, indexName, ddl string) error {
	var count uint
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = ?`, table, indexName).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD %s", table, ddl))
	return err
}

func deduplicateReactionLikeRows(db *sql.DB, table, targetColumn string) (int64, error) {
	// 동일 대상·사용자 중 최신 timestamp, 동률은 새 PK가 큰 행을 채택한다.
	query := fmt.Sprintf(`DELETE older FROM %[1]s older
		JOIN %[1]s newer ON older.%[2]s = newer.%[2]s AND older.user_uid = newer.user_uid
		AND (older.timestamp < newer.timestamp OR (older.timestamp = newer.timestamp AND older.uid < newer.uid))`, table, targetColumn)
	result, err := db.Exec(query)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func validateReactionTableReferences(db *sql.DB, table string, spec reactionLikeTableSpec, prefix string) error {
	references := []struct {
		constraint string
		column     string
		expected   string
	}{
		{spec.boardFk, "board_uid", prefix + "board"},
		{spec.targetFk, spec.targetColumn, prefix + spec.targetName},
		{spec.userFk, "user_uid", prefix + "user"},
	}
	for _, reference := range references {
		var referenced sql.NullString
		err := db.QueryRow(`SELECT REFERENCED_TABLE_NAME FROM information_schema.KEY_COLUMN_USAGE
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND CONSTRAINT_NAME = ? AND COLUMN_NAME = ? LIMIT 1`,
			table, reference.constraint, reference.column).Scan(&referenced)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil && referenced.Valid && referenced.String == reference.expected {
			continue
		}
		if err == sql.ErrNoRows {
			if _, addErr := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s(uid)",
				table, reference.constraint, reference.column, reference.expected)); addErr != nil {
				return addErr
			}
			continue
		}
		return fmt.Errorf("%s has unexpected foreign key %s -> %v", table, reference.constraint, referenced.String)
	}
	return nil
}

// 선택된 환경 파일이 존재하는지 확인하기
func isAlreadyInstalled() bool {
	info, err := os.Stat(EnvironmentFilePath())
	if os.IsNotExist(err) {
		return false
	}
	return !info.IsDir()
}

// 터미널 화면 비우기
func clearScreen() {
	fmt.Print("\033[H\033[2J")
}

// NUBO 설치 웰컴 메시지 보여주기
func welcome() {
	clearScreen()

	cyan := color.New(color.FgCyan, color.Bold).SprintFunc()
	fmt.Print(cyan(`

  ███╗  ██╗██╗   ██╗██████╗  █████╗
  ████╗ ██║██║   ██║██╔══██╗██╔══██╗
  ██╔██╗██║██║   ██║██████╦╝██║  ██║
  ██║╚████║██║   ██║██╔══██╗██║  ██║
  ██║ ╚███║╚██████╔╝██████╦╝╚█████╔╝
  ╚═╝  ╚══╝ ╚═════╝ ╚═════╝  ╚════╝

`))
	fmt.Println(color.HiBlackString(" a new unified board | https://nubohub.org"))
	fmt.Println()
}

// NUBO 에서 DB정보 사용을 위한 정보 확인하기
func askDBInfo() DBInfo {
	dbInfo := DBInfo{}

	yellow := color.New(color.FgYellow).SprintFunc()
	blue := color.New(color.FgCyan).SprintFunc()

	fmt.Println(color.HiBlackString("⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯"))
	fmt.Printf(" %s  NUBO is %s.\n", blue("ℹ"), color.RedString("not installed yet"))
	fmt.Printf(" %s  Please ensure %s and %s are ready.\n", blue("ℹ"), yellow("libvips"), yellow("MySQL"))
	fmt.Println(color.HiBlackString("⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯"))
	fmt.Println()

	// Survey 질문 정의
	var questions = []*survey.Question{
		{
			Name: "host",
			Prompt: &survey.Input{
				Message: "Database Hostname:",
				Default: "localhost",
				Help:    "IP address or domain of your MySQL server",
			},
		},
		{
			Name: "user",
			Prompt: &survey.Input{
				Message: "Username:",
				Default: "root",
			},
		},
		{
			Name: "pass",
			Prompt: &survey.Password{
				Message: "Password:",
			},
		},
		{
			Name: "name",
			Prompt: &survey.Input{
				Message: "Database Name:",
				Default: "nubo",
			},
		},
		{
			Name: "prefix",
			Prompt: &survey.Input{
				Message: "Table Prefix:",
				Default: "nubo_",
			},
		},
		{
			Name: "port",
			Prompt: &survey.Input{
				Message: "Port Number:",
				Default: "3306",
			},
		},
		{
			Name: "socket",
			Prompt: &survey.Input{
				Message: "Socket Path (Optional):",
				Help:    "Ubuntu: /var/run/mysqld/mysqld.sock | Mac: /tmp/mysql.sock",
			},
		},
		{
			Name: "maxIdle",
			Prompt: &survey.Input{
				Message: "Max Idle Connections:",
				Default: "10",
			},
		},
		{
			Name: "maxOpen",
			Prompt: &survey.Input{
				Message: "Max Open Connections:",
				Default: "10",
			},
		},
	}

	for {
		err := survey.Ask(questions, &dbInfo)
		if err != nil {
			fmt.Println(color.RedString("✘ Installation cancelled: %v", err))
			os.Exit(0)
		}

		confirm := false
		prompt := &survey.Confirm{
			Message: "Are you sure all the information is correct?",
			Default: true,
		}
		survey.AskOne(prompt, &confirm)

		if confirm {
			fmt.Print(color.CyanString("\n➔ Testing database connection... "))

			if isConn := testConnDB(dbInfo); !isConn {
				fmt.Println(color.RedString("FAILED"))
				fmt.Println(color.RedString("✘ Could not connect to the database. Please check your info and try again.\n"))
				continue
			}
			fmt.Println(color.GreenString("SUCCESS!"))
			break
		}
	}

	return dbInfo
}

// DB 이름 없이 연결하고 db 포인터 반환
func connWithoutName(dbInfo DBInfo) (*sql.DB, error) {
	addr := fmt.Sprintf("tcp(%s:%s)", dbInfo.Host, dbInfo.Port)
	if len(dbInfo.Socket) > 0 {
		addr = fmt.Sprintf("unix(%s)", dbInfo.Socket)
	}
	dsn := fmt.Sprintf("%s:%s@%s/", dbInfo.User, dbInfo.Pass, addr)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}

	if err = db.Ping(); err != nil {
		return nil, err
	}
	return db, nil
}

// DB 이름으로 연결 및 db 포인터 반환
func connWithName(dbInfo DBInfo) (*sql.DB, error) {
	addr := fmt.Sprintf("tcp(%s:%s)", dbInfo.Host, dbInfo.Port)
	if len(dbInfo.Socket) > 0 {
		addr = fmt.Sprintf("unix(%s)", dbInfo.Socket)
	}
	dsn := fmt.Sprintf("%s:%s@%s/%s?charset=utf8mb4&loc=Local", dbInfo.User, dbInfo.Pass, addr, dbInfo.Name)

	red := color.New(color.FgRed).SprintFunc()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		fmt.Printf(" [connWithName] %s\n", red(err.Error()))
		return nil, err
	}

	if err = db.Ping(); err != nil {
		fmt.Printf(" [connWithName] %s\n", red(err.Error()))
		return nil, err
	}
	return db, nil
}

// DB 연결 시험하기
func testConnDB(dbInfo DBInfo) bool {
	db, err := connWithoutName(dbInfo)
	if err != nil {
		red := color.New(color.FgRed).SprintFunc()
		fmt.Printf(" [testConnDB] %s\n", red(err.Error()))
		return false
	}
	defer db.Close()
	return true
}

// 관리자 ID, PW 정보 입력받기
func askAdminInfo() AdminInfo {
	blue := color.New(color.FgCyan).SprintFunc()

	adminInfo := AdminInfo{}
	var surveyAdmin = []*survey.Question{
		{
			Name: "Id",
			Prompt: &survey.Input{
				Message: "Admin's email:",
				Default: "admin@example.com",
				Help:    "An email address of yours",
			},
		},
		{
			Name: "Pw",
			Prompt: &survey.Password{
				Message: "Admin's password:",
				Help:    "Your password!",
			},
		},
	}

	for {
		fmt.Println()

		err := survey.Ask(surveyAdmin, &adminInfo)
		if err != nil {
			fmt.Println(color.RedString("✘ Installation cancelled: %v", err))
			os.Exit(0)
		}

		fmt.Println()
		fmt.Println(color.HiBlackString("⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯"))
		fmt.Printf(" %s  Email: %s\n", blue("ℹ"), blue(adminInfo.Id))
		fmt.Printf(" %s  Password: %s\n", blue("ℹ"), blue(adminInfo.Pw))
		fmt.Println(color.HiBlackString("⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯"))
		fmt.Println()

		confirm := false
		prompt := &survey.Confirm{
			Message: "Are you sure all the information is correct?",
			Default: true,
		}
		survey.AskOne(prompt, &confirm)

		if confirm {
			fmt.Println()
			fmt.Println(color.GreenString("Done! Now starting GOAPI for NUBO ..."))
			fmt.Println()
			break
		}
	}
	return adminInfo
}

// .env 파일 생성하기
func makeEnv(dbInfo DBInfo, adminInfo AdminInfo) bool {
	sample, err := os.ReadFile("env.sample")
	if err != nil {
		return false
	}
	env := string(sample)
	env = strings.ReplaceAll(env, "#dbhost#", dbInfo.Host)
	env = strings.ReplaceAll(env, "#dbuser#", dbInfo.User)
	env = strings.ReplaceAll(env, "#dbpass#", dbInfo.Pass)
	env = strings.ReplaceAll(env, "#dbname#", dbInfo.Name)
	env = strings.ReplaceAll(env, "#dbprefix#", dbInfo.Prefix)
	env = strings.ReplaceAll(env, "#dbport#", dbInfo.Port)
	env = strings.ReplaceAll(env, "#dbsock#", dbInfo.Socket)
	env = strings.ReplaceAll(env, "#dbmaxidle#", dbInfo.MaxIdle)
	env = strings.ReplaceAll(env, "#dbmaxopen#", dbInfo.MaxOpen)
	env = strings.ReplaceAll(env, "#jwtsecret#", uuid.New().String())
	env = strings.ReplaceAll(env, "#adminid#", adminInfo.Id)
	env = strings.ReplaceAll(env, "#adminpw#", adminInfo.Pw)

	err = os.WriteFile(EnvironmentFilePath(), []byte(env), 0600)
	return err == nil
}

// 데이터베이스 생성하기
func createDatabase(db *sql.DB, dbName string) bool {
	query := fmt.Sprintf("CREATE DATABASE IF NOT EXISTS %s", dbName)
	_, err := db.Exec(query)
	return err == nil
}

// 테이블들 생성하기
func createTables(db *sql.DB, dbInfo DBInfo) error {
	createUserTable(db, dbInfo.Prefix)
	_ = createOAuthTables(db, dbInfo.Prefix)
	createUserTokenTable(db, dbInfo.Prefix)
	createUserPermissionTable(db, dbInfo.Prefix)
	createUserVerificationTable(db, dbInfo.Prefix)
	_ = createSignupInviteTable(db, dbInfo.Prefix)
	createUserAccessLogTable(db, dbInfo.Prefix)
	createUserBlackListTable(db, dbInfo.Prefix)
	createReportTable(db, dbInfo.Prefix)
	createChatTable(db, dbInfo.Prefix)
	createGroupTable(db, dbInfo.Prefix)
	createBoardTable(db, dbInfo.Prefix)
	createSkinSettingTable(db, dbInfo.Prefix)
	createBoardCategoryTable(db, dbInfo.Prefix)
	createPointHistoryTable(db, dbInfo.Prefix)
	createPostTable(db, dbInfo.Prefix)
	createHashtagTable(db, dbInfo.Prefix)
	createPostHashtagTable(db, dbInfo.Prefix)
	if err := createPostLikeTable(db, dbInfo.Prefix); err != nil {
		return err
	}
	createCommentTable(db, dbInfo.Prefix)
	if err := createCommentLikeTable(db, dbInfo.Prefix); err != nil {
		return err
	}
	if err := createBadgeTables(db, dbInfo.Prefix); err != nil {
		return err
	}
	createFileTable(db, dbInfo.Prefix)
	createFileThumbnailTable(db, dbInfo.Prefix)
	createImageTable(db, dbInfo.Prefix)
	createNotificationTable(db, dbInfo.Prefix)
	_ = createPushDeviceTable(db, dbInfo.Prefix)
	createExifTable(db, dbInfo.Prefix)
	createImageDescriptionTable(db, dbInfo.Prefix)
	createTradeTable(db, dbInfo.Prefix)
	_ = createMailCampaignTable(db, dbInfo.Prefix)
	_ = createMailDeliveryTable(db, dbInfo.Prefix)
	_ = ensureSiteSettingSchema(db, dbInfo.Prefix)
	_ = ensureAiUsageSchema(db, dbInfo.Prefix)
	_ = ensureCommentHelpfulSchema(db, dbInfo.Prefix)
	return createCommunityTables(db, dbInfo.Prefix)
}

// OAuth 제공자의 고유 subject와 일회성 nonce를 사용자 계정과 분리해 보관한다.
func createOAuthTables(db *sql.DB, prefix string) error {
	identityQuery := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %suser_oauth_identity (
  uid BIGINT UNSIGNED NOT NULL auto_increment,
  user_uid INT UNSIGNED NOT NULL,
  provider VARCHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  subject VARCHAR(255) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  email VARCHAR(100) NOT NULL DEFAULT '',
  created BIGINT UNSIGNED NOT NULL DEFAULT 0,
  last_used BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  UNIQUE KEY uq_oauth_provider_subject (provider, subject),
  UNIQUE KEY uq_oauth_provider_user (provider, user_uid),
  KEY (user_uid),
  FOREIGN KEY (user_uid) REFERENCES %suser(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix)
	if _, err := db.Exec(identityQuery); err != nil {
		return err
	}

	nonceQuery := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %soauth_nonce (
  digest CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  provider VARCHAR(30) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  purpose VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  expires BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (digest),
  KEY idx_oauth_nonce_expiry (expires),
  KEY idx_oauth_nonce_user (provider, purpose, user_uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	_, err := db.Exec(nonceQuery)
	return err
}

// 배지 정의와 획득 내역은 업적만 다룬다. 관리자 여부 같은 현재 상태는 기존 권한 응답으로 유지한다.
func createBadgeTables(db *sql.DB, prefix string) error {
	definitionQuery := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %sbadge_definition (
  badge_key VARCHAR(80) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  name VARCHAR(100) NOT NULL DEFAULT '',
  description VARCHAR(300) NOT NULL DEFAULT '',
  icon_key VARCHAR(80) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'award',
  rule_key VARCHAR(80) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  active TINYINT UNSIGNED NOT NULL DEFAULT 1,
  show_inline TINYINT UNSIGNED NOT NULL DEFAULT 0,
  sort_order INT UNSIGNED NOT NULL DEFAULT 0,
  backfilled_at BIGINT UNSIGNED NOT NULL DEFAULT 0,
  created BIGINT UNSIGNED NOT NULL DEFAULT 0,
  updated BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (badge_key),
  KEY (active),
  KEY (show_inline)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	if _, err := db.Exec(definitionQuery); err != nil {
		return err
	}

	userBadgeQuery := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %suser_badge (
  user_uid INT UNSIGNED NOT NULL,
  badge_key VARCHAR(80) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  qualified_at BIGINT UNSIGNED NOT NULL DEFAULT 0,
  awarded_at BIGINT UNSIGNED NOT NULL DEFAULT 0,
  announced_at BIGINT UNSIGNED NOT NULL DEFAULT 0,
  grant_source VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'system',
  granted_by INT UNSIGNED NOT NULL DEFAULT 0,
  evidence_type VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  evidence_uid INT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (user_uid, badge_key),
  KEY (badge_key),
  CONSTRAINT fk_ub_user FOREIGN KEY (user_uid) REFERENCES %suser(uid) ON DELETE CASCADE,
  CONSTRAINT fk_ub_badge FOREIGN KEY (badge_key) REFERENCES %sbadge_definition(badge_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix)
	if _, err := db.Exec(userBadgeQuery); err != nil {
		return err
	}
	if err := ensureBadgeAnnouncementColumn(db, prefix); err != nil {
		return err
	}

	postOriginQuery := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %spost_origin (
  post_uid INT UNSIGNED NOT NULL,
  client_key VARCHAR(80) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  app_version VARCHAR(40) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  recorded_at BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (post_uid),
  KEY (client_key),
  CONSTRAINT fk_po_post FOREIGN KEY (post_uid) REFERENCES %spost(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix)
	_, err := db.Exec(postOriginQuery)
	return err
}

func ensureBadgeAnnouncementColumn(db *sql.DB, prefix string) error {
	table := prefix + "user_badge"
	var count uint
	err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'announced_at'`, table).Scan(&count)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	if _, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN announced_at BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER awarded_at", table)); err != nil {
		return err
	}
	// Achievements earned before this feature existed must not appear as newly acquired.
	_, err = db.Exec(fmt.Sprintf("UPDATE %s SET announced_at = awarded_at WHERE announced_at = 0", table))
	return err
}

func seedBuiltInBadges(db *sql.DB, prefix string) error {
	now := time.Now().UnixMilli()
	query := fmt.Sprintf(`INSERT IGNORE INTO %sbadge_definition
		(badge_key, name, description, icon_key, rule_key, active, show_inline, sort_order, created, updated)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, ?)`, prefix)
	badges := []struct {
		key, name, description, icon, rule string
		inline                             uint8
		order                              uint
	}{
		{"first-post", "첫 발자국", "첫 게시글을 작성했습니다.", "notebook-pen", "first-post", 0, 10},
		{"first-comment", "첫 대화", "첫 댓글을 작성했습니다.", "message-circle", "first-comment", 0, 20},
		{"sensta-app", "SENSTA 앱 포토그래퍼", "SENSTA 앱으로 사진을 공유한 사용자입니다.", "aperture", "sensta-app", 1, 30},
		{"first-photo", "첫 사진 기록", "사진이 담긴 첫 게시글을 남겼습니다.", "camera", "first-photo", 0, 40},
		{"active-writer-10", "꾸준한 기록가", "게시글 10개를 작성해 커뮤니티의 결을 쌓았습니다.", "award", "active-writer-10", 0, 50},
		{"kind-commenter-10", "다정한 대화 상대", "댓글 10개로 이웃과 따뜻하게 소통했습니다.", "heart", "kind-commenter-10", 0, 60},
		{"beloved-post", "공감받은 이야기", "내 게시글에 5개 이상의 공감을 받았습니다.", "sparkles", "beloved-post", 0, 70},
		{"helpful-neighbor", "고마운 이웃", "다른 회원에게 '도움이 됐어요' 감사를 받았습니다.", "award", "helpful-neighbor", 0, 80},
		{"streak-7", "일주일의 발걸음", "7일 연속으로 출석했습니다.", "flame", "streak-7", 0, 90},
		{"streak-30", "한 달의 단골", "30일 연속으로 출석했습니다.", "flame", "streak-30", 0, 100},
		{"deal-scout", "알뜰한 길잡이", "내 구매 정보가 여러 회원에게 추천받았습니다.", "tag", "deal-scout", 0, 110},
		{"trusted-member", "믿음직한 이웃", "꾸준히 활동해 레벨 3이 되었습니다.", "shield-check", "trusted-member", 0, 120},
	}
	for _, badge := range badges {
		if _, err := db.Exec(query, badge.key, badge.name, badge.description, badge.icon, badge.rule,
			badge.inline, badge.order, now, now); err != nil {
			return err
		}
	}
	return nil
}

// 기존 콘텐츠를 원본으로 삼아 최초 도입 시의 업적만 한 번 소급한다.
func backfillBuiltInBadges(db *sql.DB, prefix string) error {
	now := time.Now().UnixMilli()
	badges := []struct {
		key, evidenceType, sourceTable string
	}{
		{"first-post", "post", "post"},
		{"first-comment", "comment", "comment"},
	}
	for _, badge := range badges {
		var backfilledAt uint64
		definitionQuery := fmt.Sprintf(`SELECT backfilled_at FROM %sbadge_definition WHERE badge_key = ?`, prefix)
		if err := db.QueryRow(definitionQuery, badge.key).Scan(&backfilledAt); err != nil {
			return err
		}
		if backfilledAt > 0 {
			continue
		}
		backfillQuery := fmt.Sprintf(`INSERT IGNORE INTO %suser_badge
		(user_uid, badge_key, qualified_at, awarded_at, announced_at, grant_source, evidence_type, evidence_uid)
		SELECT source.user_uid, ?, MIN(source.submitted), ?, ?, 'backfill', ?, MIN(source.uid)
		FROM %s%s AS source WHERE source.user_uid > 0 GROUP BY source.user_uid`, prefix, prefix, badge.sourceTable)
		if _, err := db.Exec(backfillQuery, badge.key, now, now, badge.evidenceType); err != nil {
			return err
		}
		completeQuery := fmt.Sprintf(`UPDATE %sbadge_definition SET backfilled_at = ?, updated = ? WHERE badge_key = ?`, prefix)
		if _, err := db.Exec(completeQuery, now, now, badge.key); err != nil {
			return err
		}
	}
	return nil
}

// 사용자별 FCM 등록 토큰을 저장한다. 토큰은 계정 전환 시 한 사용자에게만 귀속된다.
func createPushDeviceTable(db *sql.DB, prefix string) error {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %spush_device (
  uid INT UNSIGNED NOT NULL auto_increment,
  user_uid INT UNSIGNED NOT NULL,
  token VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  platform VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'android',
  updated BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  UNIQUE KEY uq_push_device_token (token),
  KEY (user_uid),
  CONSTRAINT fk_pdu FOREIGN KEY (user_uid) REFERENCES %suser(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix)
	_, err := db.Exec(query)
	return err
}

// 기본 레코드들 추가하기
func insertRows(db *sql.DB, dbInfo DBInfo, adminInfo AdminInfo) {
	insertDefaultGroup(db, dbInfo.Prefix)
	insertDefaultAdmin(db, dbInfo.Prefix, adminInfo)
	insertDefaultBoard(db, dbInfo.Prefix)
	insertDefaultCategory(db, dbInfo.Prefix)
	insertDefaultGallery(db, dbInfo.Prefix)
	insertDefaultGalleryCategory(db, dbInfo.Prefix)
	_ = seedLegalInstalled(db, dbInfo.Prefix)
	_ = seedConsentSince(db, dbInfo.Prefix)
}

// user 테이블 생성
func createUserTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %suser (
	uid INT UNSIGNED NOT NULL auto_increment,
  id VARCHAR(100) NOT NULL DEFAULT '',
  name VARCHAR(30) NOT NULL DEFAULT '',
  password CHAR(64) NOT NULL DEFAULT '',
  profile VARCHAR(300) NOT NULL DEFAULT '',
  level TINYINT UNSIGNED NOT NULL DEFAULT 0,
  point INT UNSIGNED NOT NULL DEFAULT 0,
  signature VARCHAR(300) NOT NULL DEFAULT '',
  locale VARCHAR(16) NOT NULL DEFAULT '',
  signup BIGINT UNSIGNED NOT NULL DEFAULT 0,
  signin BIGINT UNSIGNED NOT NULL DEFAULT 0,
  blocked TINYINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	db.Exec(query)
}

// user_token 테이블 생성
func createUserTokenTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %suser_token (
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  refresh CHAR(64) NOT NULL DEFAULT '',
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  KEY (user_uid),
  CONSTRAINT fk_ut FOREIGN KEY (user_uid) REFERENCES %suser(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix)
	db.Exec(query)
}

// user_permission 테이블 생성
func createUserPermissionTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %suser_permission (
  uid INT UNSIGNED NOT NULL auto_increment,
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  write_post TINYINT UNSIGNED NOT NULL DEFAULT '1',
  write_comment TINYINT UNSIGNED NOT NULL DEFAULT '1',
  send_chat TINYINT UNSIGNED NOT NULL DEFAULT '1',
  send_report TINYINT UNSIGNED NOT NULL DEFAULT '1',
  PRIMARY KEY (uid),
  KEY (user_uid),
  CONSTRAINT fk_up FOREIGN KEY (user_uid) REFERENCES %suser(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix)
	db.Exec(query)
}

// user_verification 테이블 생성
func createUserVerificationTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %suser_verification (
  uid INT UNSIGNED NOT NULL auto_increment,
  email VARCHAR(100) NOT NULL DEFAULT '',
  code CHAR(6) NOT NULL DEFAULT '',
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	db.Exec(query)
}

func createSignupInviteTable(db *sql.DB, prefix string) error {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %ssignup_invite (
  uid INT UNSIGNED NOT NULL auto_increment,
  email VARCHAR(100) NOT NULL DEFAULT '',
  token_hash CHAR(64) NOT NULL,
  created BIGINT UNSIGNED NOT NULL DEFAULT 0,
  expires BIGINT UNSIGNED NOT NULL DEFAULT 0,
  used BIGINT UNSIGNED NOT NULL DEFAULT 0,
  revoked TINYINT UNSIGNED NOT NULL DEFAULT 0,
  created_by INT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  UNIQUE KEY uq_signup_invite_token_hash (token_hash),
  KEY idx_signup_invite_email (email)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	_, err := db.Exec(query)
	return err
}

// user_access_log 테이블 생성
func createUserAccessLogTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %suser_access_log (
  uid INT UNSIGNED NOT NULL auto_increment,
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	db.Exec(query)
}

// user_black_list 테이블 생성
func createUserBlackListTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %suser_black_list (
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  black_uid INT UNSIGNED NOT NULL DEFAULT 0,
  KEY (user_uid),
  CONSTRAINT fk_ubl FOREIGN KEY (user_uid) REFERENCES %suser(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix)
	db.Exec(query)
}

// report 테이블 생성
func createReportTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %sreport (
  uid INT UNSIGNED NOT NULL auto_increment,
  to_uid INT UNSIGNED NOT NULL DEFAULT 0,
  from_uid INT UNSIGNED NOT NULL DEFAULT 0,
  request VARCHAR(1000) NOT NULL DEFAULT '',
  response VARCHAR(1000) NOT NULL DEFAULT '',
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  solved TINYINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY (solved)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	db.Exec(query)
}

// chat 테이블 생성
func createChatTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %schat (
  uid INT UNSIGNED NOT NULL auto_increment,
  to_uid INT UNSIGNED NOT NULL DEFAULT 0,
  from_uid INT UNSIGNED NOT NULL DEFAULT 0,
  message VARCHAR(2000) NOT NULL DEFAULT '',
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  read_at BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY (to_uid),
  KEY (from_uid),
  KEY idx_chat_recipient_sender_uid (to_uid, from_uid, uid),
  CONSTRAINT fk_ct FOREIGN KEY (to_uid) REFERENCES %suser(uid),
  CONSTRAINT fk_cf FOREIGN KEY (from_uid) REFERENCES %suser(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix)
	db.Exec(query)
}

// group 테이블 생성
func createGroupTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %sgroup (
  uid INT UNSIGNED NOT NULL auto_increment,
  id VARCHAR(30) NOT NULL DEFAULT '',
  admin_uid INT UNSIGNED NOT NULL DEFAULT 0,
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	db.Exec(query)
}

// board 테이블 생성
func createBoardTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %sboard (
  uid INT UNSIGNED NOT NULL auto_increment,
  id VARCHAR(30) NOT NULL DEFAULT '',
  group_uid INT UNSIGNED NOT NULL DEFAULT 0,
  admin_uid INT UNSIGNED NOT NULL DEFAULT 0,
  type TINYINT NOT NULL DEFAULT 0,
  skin_key VARCHAR(80) NOT NULL DEFAULT 'nubo-basic-board',
  name VARCHAR(20) NOT NULL DEFAULT '',
  info VARCHAR(100) NOT NULL DEFAULT '',
  row_count TINYINT UNSIGNED NOT NULL DEFAULT '20',
  width INT UNSIGNED NOT NULL DEFAULT '1000',
  use_category TINYINT UNSIGNED NOT NULL DEFAULT 0,
  level_list TINYINT UNSIGNED NOT NULL DEFAULT 0,
  level_view TINYINT UNSIGNED NOT NULL DEFAULT 0,
  level_write TINYINT UNSIGNED NOT NULL DEFAULT 0,
  level_comment TINYINT UNSIGNED NOT NULL DEFAULT 0,
  level_download TINYINT UNSIGNED NOT NULL DEFAULT 0,
  point_view INT NOT NULL DEFAULT 0,
  point_write INT NOT NULL DEFAULT 0,
  point_comment INT NOT NULL DEFAULT 0,
  point_download INT NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  CONSTRAINT fk_bg FOREIGN KEY (group_uid) REFERENCES %sgroup(uid),
  CONSTRAINT fk_ba FOREIGN KEY (admin_uid) REFERENCES %suser(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix)
	db.Exec(query)
}

// board_category 테이블 생성
func createSkinSettingTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %sskin_setting (
  type VARCHAR(20) NOT NULL,
  skin_key VARCHAR(80) NOT NULL,
  updated_at BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (type)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	db.Exec(query)
	defaults := map[string]string{"layout": "nubo-basic-layout", "home": "nubo-basic-home", "admin": "nubo-basic-admin", "login": "nubo-basic-login", "profile": "nubo-basic-profile", "privacy": "nubo-basic-privacy", "error": "nubo-basic-error"}
	for skinType, key := range defaults {
		db.Exec(fmt.Sprintf("INSERT IGNORE INTO %sskin_setting (type, skin_key, updated_at) VALUES (?, ?, ?)", prefix), skinType, key, time.Now().Unix())
	}
}

func createBoardCategoryTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %sboard_category (
  uid INT UNSIGNED NOT NULL auto_increment,
  board_uid INT UNSIGNED NOT NULL DEFAULT 0,
  name VARCHAR(30) NOT NULL DEFAULT '',
  PRIMARY KEY (uid),
  KEY (board_uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	db.Exec(query)
}

// point_history 테이블 생성
func createPointHistoryTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %spoint_history (
  uid INT UNSIGNED NOT NULL auto_increment,
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  board_uid INT UNSIGNED NOT NULL DEFAULT 0,
  action TINYINT UNSIGNED NOT NULL DEFAULT 0,
  point INT NOT NULL DEFAULT 0,
  created BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY (user_uid),
  CONSTRAINT fk_ph_u FOREIGN KEY (user_uid) REFERENCES %suser(uid),
  CONSTRAINT fk_ph_b FOREIGN KEY (board_uid) REFERENCES %sboard(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix)
	db.Exec(query)
}

// post 테이블 생성
func createPostTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %spost (
  uid INT UNSIGNED NOT NULL auto_increment,
  board_uid INT UNSIGNED NOT NULL DEFAULT 0,
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  category_uid INT UNSIGNED NOT NULL DEFAULT 0,
  title VARCHAR(300) NOT NULL DEFAULT '',
  content TEXT,
  submitted BIGINT UNSIGNED NOT NULL DEFAULT 0,
  modified BIGINT UNSIGNED NOT NULL DEFAULT 0,
  hit INT UNSIGNED NOT NULL DEFAULT 0,
  status TINYINT NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY (board_uid),
  KEY (user_uid),
  KEY (category_uid),
  KEY (submitted),
  KEY (hit),
  KEY (status),
  CONSTRAINT fk_pb FOREIGN KEY (board_uid) REFERENCES %sboard(uid),
  CONSTRAINT fk_pu FOREIGN KEY (user_uid) REFERENCES %suser(uid),
  CONSTRAINT fk_pc FOREIGN KEY (category_uid) REFERENCES %sboard_category(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix, prefix)
	db.Exec(query)
}

// hashtag 테이블 생성
func createHashtagTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %shashtag (
  uid INT UNSIGNED NOT NULL auto_increment,
  name VARCHAR(30) NOT NULL DEFAULT '',
  used INT UNSIGNED NOT NULL DEFAULT 0,
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	db.Exec(query)
}

// post_hashtag 테이블 생성
func createPostHashtagTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %spost_hashtag (
  board_uid INT UNSIGNED NOT NULL DEFAULT 0,
  post_uid INT UNSIGNED NOT NULL DEFAULT 0,
  hashtag_uid INT UNSIGNED NOT NULL DEFAULT 0,
  KEY (board_uid),
  KEY (post_uid),
  KEY (hashtag_uid),
  CONSTRAINT fk_phb FOREIGN KEY (board_uid) REFERENCES %sboard(uid),
  CONSTRAINT fk_php FOREIGN KEY (post_uid) REFERENCES %spost(uid),
  CONSTRAINT fk_phh FOREIGN KEY (hashtag_uid) REFERENCES %shashtag(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix, prefix)
	db.Exec(query)
}

// post_like 테이블 생성
func createPostLikeTable(db *sql.DB, prefix string) error {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %spost_like (
  uid BIGINT UNSIGNED NOT NULL auto_increment,
  board_uid INT UNSIGNED NOT NULL DEFAULT 0,
  post_uid INT UNSIGNED NOT NULL DEFAULT 0,
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  liked TINYINT UNSIGNED NOT NULL DEFAULT 0,
  reaction_type TINYINT UNSIGNED NOT NULL DEFAULT 0,
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  UNIQUE KEY uq_post_like_post_user (post_uid, user_uid),
  KEY idx_post_like_reaction (post_uid, reaction_type),
  KEY (post_uid),
  KEY (user_uid),
  KEY (liked),
  CONSTRAINT fk_plb FOREIGN KEY (board_uid) REFERENCES %sboard(uid),
  CONSTRAINT fk_plp FOREIGN KEY (post_uid) REFERENCES %spost(uid),
  CONSTRAINT fk_plu FOREIGN KEY (user_uid) REFERENCES %suser(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix, prefix)
	_, err := db.Exec(query)
	return err
}

// comment 테이블 생성
func createCommentTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %scomment (
  uid INT UNSIGNED NOT NULL auto_increment,
  reply_uid INT UNSIGNED NOT NULL DEFAULT 0,
  parent_uid INT UNSIGNED NOT NULL DEFAULT 0,
  depth SMALLINT UNSIGNED NOT NULL DEFAULT 0,
  board_uid INT UNSIGNED NOT NULL DEFAULT 0,
  post_uid INT UNSIGNED NOT NULL DEFAULT 0,
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  content VARCHAR(10000) NOT NULL DEFAULT '',
  submitted BIGINT UNSIGNED NOT NULL DEFAULT 0,
  modified BIGINT UNSIGNED NOT NULL DEFAULT 0,
  status TINYINT NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY (reply_uid),
  KEY (parent_uid),
  KEY (board_uid),
  KEY (post_uid),
  KEY (user_uid),
  KEY (submitted),
  KEY (status),
  CONSTRAINT fk_cb FOREIGN KEY (board_uid) REFERENCES %sboard(uid),
  CONSTRAINT fk_cp FOREIGN KEY (post_uid) REFERENCES %spost(uid),
  CONSTRAINT fk_cu FOREIGN KEY (user_uid) REFERENCES %suser(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix, prefix)
	db.Exec(query)
}

// comment_like 테이블 생성
func createCommentLikeTable(db *sql.DB, prefix string) error {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %scomment_like (
  uid BIGINT UNSIGNED NOT NULL auto_increment,
  board_uid INT UNSIGNED NOT NULL DEFAULT 0,
  comment_uid INT UNSIGNED NOT NULL DEFAULT 0,
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  liked TINYINT UNSIGNED NOT NULL DEFAULT 0,
  reaction_type TINYINT UNSIGNED NOT NULL DEFAULT 0,
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  UNIQUE KEY uq_comment_like_comment_user (comment_uid, user_uid),
  KEY idx_comment_like_reaction (comment_uid, reaction_type),
  KEY (comment_uid),
  KEY (user_uid),
  KEY (liked),
  CONSTRAINT fk_clb FOREIGN KEY (board_uid) REFERENCES %sboard(uid),
  CONSTRAINT fk_clc FOREIGN KEY (comment_uid) REFERENCES %scomment(uid),
  CONSTRAINT fk_clu FOREIGN KEY (user_uid) REFERENCES %suser(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix, prefix)
	_, err := db.Exec(query)
	return err
}

// file 테이블 생성
func createFileTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %sfile (
  uid INT UNSIGNED NOT NULL auto_increment,
  board_uid INT UNSIGNED NOT NULL DEFAULT 0,
  post_uid INT UNSIGNED NOT NULL DEFAULT 0,
  name VARCHAR(100) NOT NULL DEFAULT '',
  path VARCHAR(300) NOT NULL DEFAULT '',
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY (post_uid),
  CONSTRAINT fk_fb FOREIGN KEY (board_uid) REFERENCES %sboard(uid),
  CONSTRAINT fk_fp FOREIGN KEY (post_uid) REFERENCES %spost(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix)
	db.Exec(query)
}

// file_thumbnail 테이블 생성
func createFileThumbnailTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %sfile_thumbnail (
  uid INT UNSIGNED NOT NULL auto_increment,
  file_uid INT UNSIGNED NOT NULL DEFAULT 0,
  post_uid INT UNSIGNED NOT NULL DEFAULT 0,
  path VARCHAR(300) NOT NULL DEFAULT '',
  full_path VARCHAR(300) NOT NULL DEFAULT '',
  PRIMARY KEY (uid),
  KEY (file_uid),
  KEY (post_uid),
  CONSTRAINT fk_ftf FOREIGN KEY (file_uid) REFERENCES %sfile(uid),
  CONSTRAINT fk_ftp FOREIGN KEY (post_uid) REFERENCES %spost(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix)
	db.Exec(query)
}

// image 테이블 생성
func createImageTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %simage (
  uid INT UNSIGNED NOT NULL auto_increment,
  board_uid INT UNSIGNED NOT NULL DEFAULT 0,
  user_uid INT UNSIGNED NOT NULL DEFAULT 0,
  path VARCHAR(300) NOT NULL DEFAULT '',
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY (user_uid),
  CONSTRAINT fk_ib FOREIGN KEY (board_uid) REFERENCES %sboard(uid),
  CONSTRAINT fk_iu FOREIGN KEY (user_uid) REFERENCES %suser(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix)
	db.Exec(query)
}

// notification 테이블 생성
func createNotificationTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %snotification (
  uid INT UNSIGNED NOT NULL auto_increment,
  to_uid INT UNSIGNED NOT NULL DEFAULT 0,
  from_uid INT UNSIGNED NOT NULL DEFAULT 0,
  type TINYINT UNSIGNED NOT NULL DEFAULT 0,
  post_uid INT UNSIGNED NOT NULL DEFAULT 0,
  comment_uid INT UNSIGNED NOT NULL DEFAULT 0,
  checked TINYINT UNSIGNED NOT NULL DEFAULT 0,
  timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY (to_uid),
  KEY (from_uid),
  KEY (post_uid),
  KEY (checked),
  CONSTRAINT fk_nt FOREIGN KEY (to_uid) REFERENCES %suser(uid),
  CONSTRAINT fk_nf FOREIGN KEY (from_uid) REFERENCES %suser(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix)
	db.Exec(query)
}

// exif 테이블 생성
func createExifTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %sexif (
  uid INT UNSIGNED NOT NULL auto_increment,
  file_uid INT UNSIGNED NOT NULL DEFAULT 0,
  post_uid INT UNSIGNED NOT NULL DEFAULT 0,
  make VARCHAR(20) NOT NULL DEFAULT '',
  model VARCHAR(20) NOT NULL DEFAULT '',
  aperture INT UNSIGNED NOT NULL DEFAULT 0,
  iso INT UNSIGNED NOT NULL DEFAULT 0,
  focal_length INT UNSIGNED NOT NULL DEFAULT 0,
  exposure INT UNSIGNED NOT NULL DEFAULT 0,
  width INT UNSIGNED NOT NULL DEFAULT 0,
  height INT UNSIGNED NOT NULL DEFAULT 0,
  date BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY (file_uid),
  KEY (post_uid),
  CONSTRAINT fk_ef FOREIGN KEY (file_uid) REFERENCES %sfile(uid),
  CONSTRAINT fk_ep FOREIGN KEY (post_uid) REFERENCES %spost(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix)
	db.Exec(query)
}

// image_description 테이블 생성
func createImageDescriptionTable(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %simage_description (
  uid INT UNSIGNED NOT NULL auto_increment,
  file_uid INT UNSIGNED NOT NULL DEFAULT 0,
  post_uid INT UNSIGNED NOT NULL DEFAULT 0,
  description VARCHAR(500) NOT NULL DEFAULT '',
  PRIMARY KEY (uid),
  KEY (file_uid),
  KEY (post_uid),
  CONSTRAINT fk_idf FOREIGN KEY (file_uid) REFERENCES %sfile(uid),
  CONSTRAINT fk_idp FOREIGN KEY (post_uid) REFERENCES %spost(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix, prefix)
	db.Exec(query)
}

// trade 테이블 생성 (v1.0.4)
func createTradeTable(db *sql.DB, prefix string) error {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %strade (
	uid INT UNSIGNED NOT NULL auto_increment,
	post_uid INT UNSIGNED NOT NULL DEFAULT 0,
	brand VARCHAR(100) NOT NULL DEFAULT '',
	category TINYINT UNSIGNED NOT NULL DEFAULT 0,
	price BIGINT UNSIGNED NOT NULL DEFAULT 0,
	price_type TINYINT UNSIGNED NOT NULL DEFAULT 0,
	currency CHAR(3) NOT NULL DEFAULT 'KRW',
	product_condition TINYINT UNSIGNED NOT NULL DEFAULT 0,
	location VARCHAR(100) NOT NULL DEFAULT '',
	shipping_type TINYINT UNSIGNED NOT NULL DEFAULT 0,
	status TINYINT UNSIGNED NOT NULL DEFAULT 0,
	completed BIGINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (uid),
	UNIQUE KEY uq_trade_post_uid (post_uid),
	KEY (status),
	CONSTRAINT fk_tpp FOREIGN KEY (post_uid) REFERENCES %spost(uid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix, prefix)
	_, err := db.Exec(query)
	return err
}

func createMailCampaignTable(db *sql.DB, prefix string) error {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %smail_campaign (
  uid INT UNSIGNED NOT NULL auto_increment,
  subject VARCHAR(200) NOT NULL DEFAULT '',
  markdown MEDIUMTEXT NOT NULL,
  status VARCHAR(20) NOT NULL DEFAULT 'draft',
  recipient_count INT UNSIGNED NOT NULL DEFAULT 0,
  resend_segment_id VARCHAR(100) NOT NULL DEFAULT '',
  resend_import_id VARCHAR(100) NOT NULL DEFAULT '',
  resend_broadcast_id VARCHAR(100) NOT NULL DEFAULT '',
  last_error VARCHAR(1000) NOT NULL DEFAULT '',
  created BIGINT UNSIGNED NOT NULL DEFAULT 0,
  updated BIGINT UNSIGNED NOT NULL DEFAULT 0,
  sent BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY status (status),
  KEY updated (updated)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	_, err := db.Exec(query)
	return err
}

func createMailDeliveryTable(db *sql.DB, prefix string) error {
	query := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %smail_delivery (
  uid BIGINT UNSIGNED NOT NULL auto_increment,
  type VARCHAR(50) NOT NULL DEFAULT '',
  recipient VARCHAR(320) NOT NULL DEFAULT '',
  subject VARCHAR(200) NOT NULL DEFAULT '',
  provider VARCHAR(30) NOT NULL DEFAULT '',
  provider_message_id VARCHAR(100) NOT NULL DEFAULT '',
  status VARCHAR(20) NOT NULL DEFAULT '',
  error VARCHAR(1000) NOT NULL DEFAULT '',
  created BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (uid),
  KEY created (created),
  KEY recipient (recipient),
  KEY type_created (type, created),
  KEY status_created (status, created)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`, prefix)
	_, err := db.Exec(query)
	return err
}

// 기본 그룹 생성
func insertDefaultGroup(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`INSERT INTO %sgroup (id, admin_uid, timestamp) VALUES (?, ?, ?)`, prefix)
	db.Exec(query, "boards", 1, time.Now().UnixMilli())
}

// 기본 관리자 생성
func insertDefaultAdmin(db *sql.DB, prefix string, adminInfo AdminInfo) {
	hash := sha256.New()
	hash.Write([]byte(adminInfo.Pw))
	hashBytes := hash.Sum(nil)
	hashed := hex.EncodeToString(hashBytes)

	query := fmt.Sprintf(`INSERT INTO %suser (
		id, name, password, profile, level, point, signature, signup, signin, blocked
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, prefix)
	db.Exec(query, adminInfo.Id, "Admin", hashed, "", 9, 1000, "", time.Now().UnixMilli(), 0, 0)
}

// 기본 게시판 생성
func insertDefaultBoard(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`INSERT INTO %sboard (
  id, group_uid, admin_uid, type, name, info, row_count, width, use_category,
  level_list, level_view, level_write, level_comment, level_download,
  point_view, point_write, point_comment, point_download
) VALUES (
  ?, ?, ?, ?, ?, ?, ?, ?, ?,
  ?, ?, ?, ?, ?,
  ?, ?, ?, ?
)`, prefix)
	db.Exec(query,
		"free",
		1,
		1,
		BOARD_DEFAULT,
		"free",
		"write everything you want",
		CREATE_BOARD_ROWS,
		CREATE_BOARD_WIDTH,
		CREATE_BOARD_USE_CAT,
		CREATE_BOARD_LV_LIST,
		CREATE_BOARD_LV_VIEW,
		CREATE_BOARD_LV_WRITE,
		CREATE_BOARD_LV_COMMENT,
		CREATE_BOARD_LV_DOWNLOAD,
		CREATE_BOARD_PT_VIEW,
		CREATE_BOARD_PT_WRITE,
		CREATE_BOARD_PT_COMMENT,
		CREATE_BOARD_PT_DOWNLOAD,
	)
}

// 기본 분류들 생성
func insertDefaultCategory(db *sql.DB, prefix string) {
	query := fmt.Sprintf("INSERT INTO %sboard_category (board_uid, name) VALUES (?, ?)", prefix)
	db.Exec(query, 1, "open")

	query = fmt.Sprintf("INSERT INTO %sboard_category (board_uid, name) VALUES (?, ?)", prefix)
	db.Exec(query, 1, "qna")

	query = fmt.Sprintf("INSERT INTO %sboard_category (board_uid, name) VALUES (?, ?)", prefix)
	db.Exec(query, 1, "news")
}

// 기본 갤러리 생성
func insertDefaultGallery(db *sql.DB, prefix string) {
	query := fmt.Sprintf(`INSERT INTO %sboard (
  id, group_uid, admin_uid, type, name, info, row_count, width, use_category,
  level_list, level_view, level_write, level_comment, level_download,
  point_view, point_write, point_comment, point_download
) VALUES (
  ?, ?, ?, ?, ?, ?, ?, ?, ?,
  ?, ?, ?, ?, ?,
  ?, ?, ?, ?
)`, prefix)
	db.Exec(query,
		"photo",
		1,
		1,
		BOARD_GALLERY,
		"gallery",
		"home of photographers",
		CREATE_BOARD_ROWS,
		CREATE_BOARD_WIDTH,
		CREATE_BOARD_USE_CAT,
		CREATE_BOARD_LV_LIST,
		CREATE_BOARD_LV_VIEW,
		CREATE_BOARD_LV_WRITE,
		CREATE_BOARD_LV_COMMENT,
		CREATE_BOARD_LV_DOWNLOAD,
		CREATE_BOARD_PT_VIEW,
		CREATE_BOARD_PT_WRITE,
		CREATE_BOARD_PT_COMMENT,
		CREATE_BOARD_PT_DOWNLOAD,
	)
}

// 기본 갤러리의 분류들 생성
func insertDefaultGalleryCategory(db *sql.DB, prefix string) {
	query := fmt.Sprintf("INSERT INTO %sboard_category (board_uid, name) VALUES (?, ?)", prefix)
	db.Exec(query, 2, "daily")

	query = fmt.Sprintf("INSERT INTO %sboard_category (board_uid, name) VALUES (?, ?)", prefix)
	db.Exec(query, 2, "landscape")

	query = fmt.Sprintf("INSERT INTO %sboard_category (board_uid, name) VALUES (?, ?)", prefix)
	db.Exec(query, 2, "portrait")
}
