package models

// 가장 기본적인 서버 응답
type ResponseCommon struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Code    Code   `json:"code"`
	Result  any    `json:"result"`
}

// 게시판 테이블 정의
type Table string

// 게시판 테이블 이름들 정리
const (
	TABLE_BOARD           Table = "board"
	TABLE_BOARD_CAT       Table = "board_category"
	TABLE_BADGE           Table = "badge_definition"
	TABLE_CHAT            Table = "chat"
	TABLE_COMMENT         Table = "comment"
	TABLE_COMMENT_LIKE    Table = "comment_like"
	TABLE_EXIF            Table = "exif"
	TABLE_FILE            Table = "file"
	TABLE_FILE_THUMB      Table = "file_thumbnail"
	TABLE_GROUP           Table = "group"
	TABLE_HASHTAG         Table = "hashtag"
	TABLE_IMAGE           Table = "image"
	TABLE_IMAGE_DESC      Table = "image_description"
	TABLE_NOTI            Table = "notification"
	TABLE_POINT_HISTORY   Table = "point_history"
	TABLE_POST            Table = "post"
	TABLE_POST_HASHTAG    Table = "post_hashtag"
	TABLE_POST_META       Table = "post_meta"
	TABLE_POST_LIKE       Table = "post_like"
	TABLE_POST_ORIGIN     Table = "post_origin"
	TABLE_PUSH_DEVICE     Table = "push_device"
	TABLE_REPORT          Table = "report"
	TABLE_SKIN_SETTING    Table = "skin_setting"
	TABLE_TRADE           Table = "trade"
	TABLE_USER            Table = "user"
	TABLE_USER_ACCESS     Table = "user_access_log"
	TABLE_USER_BLOCK      Table = "user_black_list"
	TABLE_USER_PERM       Table = "user_permission"
	TABLE_USER_TOKEN      Table = "user_token"
	TABLE_USER_VERIFY     Table = "user_verification"
	TABLE_USER_BADGE      Table = "user_badge"
	TABLE_USER_OAUTH      Table = "user_oauth_identity"
	TABLE_MAIL_CAMPAIGN   Table = "mail_campaign"
	TABLE_MAIL_DELIVERY   Table = "mail_delivery"
	TABLE_OAUTH_NONCE     Table = "oauth_nonce"
	TABLE_SIGNUP_INVITE   Table = "signup_invite"
	TABLE_SITE_SETTING    Table = "site_setting"
	TABLE_AI_USAGE_LOG    Table = "ai_usage_log"
	TABLE_COMMENT_HELPFUL Table = "comment_helpful"
	TABLE_USER_SANCTION   Table = "user_sanction"
	TABLE_ITEM_KIND       Table = "item_kind"
	TABLE_ITEM            Table = "item"
	TABLE_POST_ITEM       Table = "post_item"
	TABLE_DEAL            Table = "deal"
	TABLE_TRADE_WATCH     Table = "trade_watch"
	TABLE_TRADE_CONTRACT  Table = "trade_contract"
	TABLE_TRADE_REVIEW    Table = "trade_review"
	TABLE_USER_MEMO       Table = "user_memo"
	TABLE_DEAL_REPORT     Table = "deal_report"
	TABLE_KEYWORD_ALERT   Table = "keyword_alert"
	TABLE_REWARD_GRANT    Table = "reward_grant"
	TABLE_USER_ATTENDANCE Table = "user_attendance"
	TABLE_WITHDRAWN       Table = "withdrawn_member"
	TABLE_SPOTLIGHT       Table = "post_spotlight"
	TABLE_POST_FIELD      Table = "post_field"
	TABLE_POLL            Table = "poll"
	TABLE_BOARD_FIELD     Table = "board_field"
	TABLE_GAME_SCORE      Table = "game_score"
)

// 고유값과 이름 구조체 정의
type Pair struct {
	Uid  uint   `json:"uid"`
	Name string `json:"name"`
}
