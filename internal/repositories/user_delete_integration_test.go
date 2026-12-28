package repositories

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/sirini/goapi/internal/configs"
)

// 실제 MySQL에서 삭제 SQL과 트랜잭션을 검증한다. 전용 테스트 DB만 허용한다.
// NUBO_ACCOUNT_DELETE_TEST_DSN='root@tcp(127.0.0.1:13367)/goapi_account_delete_test' go test ./internal/repositories -run TestDeleteAccountMySQL -v
func TestDeleteAccountMySQL(t *testing.T) {
	dsn := os.Getenv("NUBO_ACCOUNT_DELETE_TEST_DSN")
	if dsn == "" {
		t.Skip("set NUBO_ACCOUNT_DELETE_TEST_DSN for the disposable MySQL integration database")
	}
	config, err := mysql.ParseDSN(dsn)
	if err != nil || config.DBName != "goapi_account_delete_test" {
		t.Fatal("integration DSN must use the dedicated goapi_account_delete_test database")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}

	for _, scenario := range []string{"empty_account", "populated_account", "rollback_after_content_deletion"} {
		t.Run(scenario, func(t *testing.T) {
			prefix := fmt.Sprintf("delete_test_%d_", time.Now().UnixNano())
			old := configs.Env.Prefix
			configs.Env.Prefix = prefix
			t.Cleanup(func() { configs.Env.Prefix = old })
			exec := func(query string, args ...any) {
				t.Helper()
				if _, err := db.Exec(strings.ReplaceAll(query, "{p}", prefix), args...); err != nil {
					t.Fatalf("fixture SQL: %v", err)
				}
			}
			// 리포지토리가 사용하는 열과 삭제 순서를 검증할 외래 키를 구성한다.
			tables := []struct{ name, columns string }{
				{"user", "uid INT UNSIGNED PRIMARY KEY, id VARCHAR(100), name VARCHAR(100), password VARCHAR(100), profile VARCHAR(100), level INT, point INT, signature TEXT, locale VARCHAR(16), signup BIGINT, signin BIGINT, blocked INT"},
				{"post", "uid INT UNSIGNED PRIMARY KEY, user_uid INT UNSIGNED, board_uid INT UNSIGNED DEFAULT 1, title VARCHAR(300) DEFAULT 'title', submitted BIGINT DEFAULT 5, status INT DEFAULT 0, FOREIGN KEY (user_uid) REFERENCES {p}user(uid)"},
				{"comment", "uid INT UNSIGNED PRIMARY KEY, user_uid INT UNSIGNED, post_uid INT UNSIGNED, submitted BIGINT DEFAULT 5, status INT DEFAULT 0, FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"comment_like", "user_uid INT UNSIGNED, comment_uid INT UNSIGNED, FOREIGN KEY (comment_uid) REFERENCES {p}comment(uid)"},
				{"notification", "to_uid INT UNSIGNED, from_uid INT UNSIGNED, post_uid INT UNSIGNED"},
				{"post_like", "user_uid INT UNSIGNED, post_uid INT UNSIGNED, FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"file", "uid INT UNSIGNED PRIMARY KEY, post_uid INT UNSIGNED, path VARCHAR(100), FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"file_thumbnail", "file_uid INT UNSIGNED, post_uid INT UNSIGNED, path VARCHAR(100), full_path VARCHAR(100), FOREIGN KEY (file_uid) REFERENCES {p}file(uid)"},
				{"exif", "post_uid INT UNSIGNED, FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"image_description", "post_uid INT UNSIGNED, FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"trade", "post_uid INT UNSIGNED, FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"post_hashtag", "post_uid INT UNSIGNED, FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"post_origin", "post_uid INT UNSIGNED, FOREIGN KEY (post_uid) REFERENCES {p}post(uid) ON DELETE CASCADE"},
				{"trade_contract", "uid INT UNSIGNED PRIMARY KEY, seller_uid INT UNSIGNED, buyer_uid INT UNSIGNED"},
				{"trade_review", "writer_uid INT UNSIGNED, target_uid INT UNSIGNED"},
				{"trade_watch", "post_uid INT UNSIGNED, user_uid INT UNSIGNED"},
				{"post_item", "post_uid INT UNSIGNED, FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"deal", "post_uid INT UNSIGNED, FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"deal_report", "post_uid INT UNSIGNED, user_uid INT UNSIGNED, FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"item", "uid INT UNSIGNED PRIMARY KEY, requested_by INT UNSIGNED"},
				{"image", "user_uid INT UNSIGNED, path VARCHAR(100)"},
				{"chat", "to_uid INT UNSIGNED, from_uid INT UNSIGNED"},
				{"report", "to_uid INT UNSIGNED, from_uid INT UNSIGNED"},
				{"user_black_list", "user_uid INT UNSIGNED, black_uid INT UNSIGNED"},
				{"user_memo", "user_uid INT UNSIGNED, target_uid INT UNSIGNED"},
				{"sticker_pack", "uid INT UNSIGNED PRIMARY KEY, user_uid INT UNSIGNED, status TINYINT UNSIGNED"},
				{"sticker", "uid INT UNSIGNED, pack_uid INT UNSIGNED, path VARCHAR(300), FOREIGN KEY (pack_uid) REFERENCES {p}sticker_pack(uid) ON DELETE CASCADE"},
				{"sticker_owner", "user_uid INT UNSIGNED, pack_uid INT UNSIGNED"},
				{"post_reminder", "user_uid INT UNSIGNED, post_uid INT UNSIGNED, FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"post_spotlight", "post_uid INT UNSIGNED, user_uid INT UNSIGNED, FOREIGN KEY (post_uid) REFERENCES {p}post(uid)"},
				{"user_consent", "user_uid INT UNSIGNED, uid INT UNSIGNED, kind VARCHAR(20), version VARCHAR(20), granted TINYINT, source VARCHAR(20), wording VARCHAR(300), created BIGINT"},
				{"user_contact", "user_uid INT UNSIGNED"},
				{"imported_member", "user_uid INT UNSIGNED"},
				{"mail_delivery", "recipient VARCHAR(100)"},
				{"user_verification", "email VARCHAR(100)"},
				{"signup_invite", "email VARCHAR(100)"},
			}
			for _, name := range []string{"point_history", "push_device", "user_token", "user_permission", "user_access_log", "user_oauth_identity", "oauth_nonce", "user_sanction", "item_review", "keyword_alert", "reward_grant", "user_attendance", "game_score"} {
				tables = append(tables, struct{ name, columns string }{name, "user_uid INT UNSIGNED"})
			}
			exec("CREATE TABLE {p}withdrawn_member (uid INT UNSIGNED PRIMARY KEY auto_increment, user_uid INT UNSIGNED, email VARCHAR(100), name VARCHAR(100), signup BIGINT, withdrawn BIGINT, records MEDIUMTEXT) ENGINE=InnoDB")
			t.Cleanup(func() { _, _ = db.Exec("DROP TABLE " + prefix + "withdrawn_member") })
			for _, table := range tables {
				exec("CREATE TABLE {p}" + table.name + " (" + table.columns + ") ENGINE=InnoDB")
				name := prefix + table.name
				t.Cleanup(func() {
					if _, err := db.Exec("DROP TABLE " + name); err != nil {
						t.Errorf("cleanup %s: %v", name, err)
					}
				})
			}
			exec("INSERT INTO {p}user VALUES (7, 'delete@example.test', 'Delete', 'hash', 'profile', 1, 100, 'bio', '', 10, 20, 0), (9, 'keep@example.test', 'Keep', 'other', '', 1, 100, '', '', 10, 20, 0)")
			exec("INSERT INTO {p}post (uid, user_uid) VALUES (91, 9)")
			exec("INSERT INTO {p}comment (uid, user_uid, post_uid) VALUES (912, 9, 91)")
			exec("INSERT INTO {p}comment_like VALUES (9, 912)")
			if scenario != "empty_account" {
				exec("INSERT INTO {p}post (uid, user_uid) VALUES (71, 7)")
				// 본인의 다른 글에 쓴 댓글과 삭제할 글에 달린 다른 사람의 댓글을 포함한다.
				exec("INSERT INTO {p}comment (uid, user_uid, post_uid) VALUES (711, 9, 71), (911, 7, 91)")
				exec("INSERT INTO {p}comment_like VALUES (9, 711), (9, 911), (7, 912)")
				exec("INSERT INTO {p}notification VALUES (9, 9, 71), (7, 9, 91), (9, 7, 91), (9, 9, 91)")
				exec("INSERT INTO {p}post_like VALUES (9, 71), (7, 91), (9, 91)")
				exec("INSERT INTO {p}file VALUES (710, 71, 'deleted.jpg'), (910, 91, 'kept.jpg')")
				exec("INSERT INTO {p}file_thumbnail VALUES (710, 71, 'thumb.webp', 'full.webp'), (910, 91, 'keep-thumb.webp', 'keep-full.webp')")
				for _, name := range []string{"exif", "image_description", "trade", "post_hashtag", "post_origin", "post_item", "deal"} {
					exec("INSERT INTO {p}" + name + " VALUES (71), (91)")
				}
				exec("INSERT INTO {p}image VALUES (7, 'editor.jpg'), (9, 'keep-editor.jpg')")
				for _, name := range []string{"chat", "report", "user_black_list", "user_memo"} {
					exec("INSERT INTO {p}" + name + " VALUES (7, 9), (9, 7), (9, 9)")
				}
				exec("INSERT INTO {p}trade_contract VALUES (1, 7, 9), (2, 9, 7), (3, 9, 9)")
				exec("INSERT INTO {p}trade_review VALUES (7, 9), (9, 7), (9, 9)")
				exec("INSERT INTO {p}trade_watch VALUES (71, 9), (91, 7), (91, 9)")
				exec("INSERT INTO {p}deal_report VALUES (71, 9), (91, 7), (91, 9)")
				exec("INSERT INTO {p}post_reminder VALUES (9, 71), (7, 91), (9, 91)")
				exec("INSERT INTO {p}post_spotlight VALUES (71, 9), (91, 9)")
				exec("INSERT INTO {p}sticker_pack VALUES (5, 7, 0), (6, 9, 1)")
				exec("INSERT INTO {p}sticker VALUES (51, 5, 'sticker.webp'), (61, 6, 'keep-sticker.webp')")
				exec("INSERT INTO {p}sticker_owner VALUES (7, 6), (9, 6)")
				exec("INSERT INTO {p}item VALUES (1, 7), (2, 9)")
				exec("INSERT INTO {p}user_consent VALUES (7, 1, 'terms', '2026-12-28', 1, 'signup', '', 10), (9, 2, 'terms', '2026-12-28', 1, 'signup', '', 10)")
				exec("INSERT INTO {p}user_contact VALUES (7), (9)")
				exec("INSERT INTO {p}imported_member VALUES (7), (9)")
				for _, name := range []string{"mail_delivery", "user_verification", "signup_invite"} {
					exec("INSERT INTO {p}" + name + " VALUES ('delete@example.test'), ('keep@example.test')")
				}
				for _, name := range []string{"point_history", "push_device", "user_token", "user_permission", "user_access_log", "user_oauth_identity", "oauth_nonce", "user_sanction", "item_review", "keyword_alert", "reward_grant", "user_attendance", "game_score"} {
					exec("INSERT INTO {p}" + name + " VALUES (7), (9)")
				}
			}
			counts := func() map[string]int {
				t.Helper()
				result := make(map[string]int)
				for _, table := range tables {
					var n int
					if err := db.QueryRow("SELECT COUNT(*) FROM " + prefix + table.name).Scan(&n); err != nil {
						t.Fatal(err)
					}
					result[table.name] = n
				}
				return result
			}
			before := counts()
			if scenario == "rollback_after_content_deletion" {
				exec("CREATE TRIGGER {p}reject_update BEFORE UPDATE ON {p}user FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'test rollback'")
			}
			paths, err := NewNuboUserRepository(db).DeleteAccount(7)
			if scenario == "rollback_after_content_deletion" {
				if err == nil || !strings.Contains(err.Error(), "test rollback") || len(paths) != 0 {
					t.Fatalf("failed transaction returned paths=%v, err=%v", paths, err)
				}
				if archived, err := NewNuboWithdrawnRepository(db).ListWithdrawn("", 10, 0); err != nil || archived.Total != 0 {
					t.Fatalf("a rolled back withdrawal left a record: %+v, %v", archived, err)
				}
				if after := counts(); !reflect.DeepEqual(before, after) {
					t.Fatalf("rollback changed rows: before=%v after=%v", before, after)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "populated_account" {
				sort.Strings(paths)
				if !reflect.DeepEqual(paths, []string{"deleted.jpg", "editor.jpg", "full.webp", "sticker.webp", "thumb.webp"}) {
					t.Fatalf("file cleanup scope = %v", paths)
				}
				for table, n := range counts() {
					want := 1
					if table == "user" || table == "item" {
						want = 2
					}
					if n != want {
						t.Errorf("%s retained %d rows, want %d", table, n, want)
					}
				}
			} else if len(paths) != 0 || !reflect.DeepEqual(before, counts()) {
				t.Fatal("empty account deletion affected unrelated content")
			}
			archive := NewNuboWithdrawnRepository(db)
			for _, keyword := range []string{"", "7", "delete@", "Delete"} {
				list, err := archive.ListWithdrawn(keyword, 10, 0)
				if err != nil || list.Total != 1 || list.Items[0].UserUid != 7 || list.Items[0].Email != "delete@example.test" || list.Items[0].Signup != 10 {
					t.Fatalf("archive search %q = %+v, %v", keyword, list, err)
				}
			}
			if list, err := archive.ListWithdrawn("%", 10, 0); err != nil || list.Total != 0 {
				t.Fatalf("wildcard matched the archive: %+v, %v", list, err)
			}
			list, _ := archive.ListWithdrawn("7", 10, 0)
			detail, err := archive.GetWithdrawn(list.Items[0].Uid)
			if err != nil {
				t.Fatal(err)
			}
			records := map[string][]map[string]any{}
			if err := json.Unmarshal(detail.Records.(json.RawMessage), &records); err != nil {
				t.Fatal(err)
			}
			if _, leaked := records["account"][0]["password"]; leaked || strings.Contains(string(detail.Records.(json.RawMessage)), "hash") {
				t.Fatal("the archive kept a password")
			}
			if scenario == "populated_account" {
				for section, want := range map[string]int{"account": 1, "oauth": 1, "signins": 1, "posts": 1, "comments": 1, "trades": 1, "contracts": 2, "reviews": 2, "sanctions": 1, "reports": 2, "consents": 1} {
					if len(records[section]) != want {
						t.Errorf("archived %s = %d rows, want %d", section, len(records[section]), want)
					}
				}
			}
			if removed, err := archive.RemoveWithdrawn(list.Items[0].Uid); err != nil || !removed {
				t.Fatalf("remove archive: %v, %v", removed, err)
			}
			var id, name, password, profile, signature string
			var level, point, signup, signin, blocked int
			if err := db.QueryRow("SELECT id, name, password, profile, signature, level, point, signup, signin, blocked FROM "+prefix+"user WHERE uid = 7").Scan(&id, &name, &password, &profile, &signature, &level, &point, &signup, &signin, &blocked); err != nil {
				t.Fatal(err)
			}
			if id != "" || name != "탈퇴한 사용자" || password != "" || profile != "" || signature != "" || level != 0 || point != 0 || signup != 0 || signin != 0 || blocked != 1 {
				t.Fatal("deleted account retained credentials/profile or remained active")
			}
			var survivor int
			if err := db.QueryRow("SELECT COUNT(*) FROM " + prefix + "comment WHERE uid = 912 AND user_uid = 9 AND post_uid = 91").Scan(&survivor); err != nil || survivor != 1 {
				t.Fatalf("unrelated comment was not preserved: %d, %v", survivor, err)
			}
		})
	}
}
