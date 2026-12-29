package repositories

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/sirini/goapi/internal/changes"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type AuthRepository interface {
	CheckPermissionByUid(userUid uint, boardUid uint) bool
	CheckPermissionForAction(userUid uint, action models.UserAction) bool
	CheckRefreshToken(userUid uint, refreshToken string) bool
	ConsumeVerificationCode(verifyUid uint, code string, expectedEmail string) (string, bool)
	ClearRefreshToken(userUid uint)
	FindIdByImportedLogin(loginId string) string
	FindMyInfoByIDPW(id string, pw string) models.MyInfoResult
	FindMyInfoByUid(userUid uint) models.MyInfoResult
	FindUserInfoByUid(userUid uint) (models.UserInfoResult, error)
	FindUserPasswordByUid(userUid uint) string
	FindUserUidById(id string) uint
	GetAdminUid(boardUid uint) models.BoardAdminUid
	HasImportedLogin() bool
	InsertVerificationCode(id string, code string) uint
	FindSessions(userUid uint) ([]models.UserSession, error)
	RemoveSession(userUid uint, session string) error
	SaveRefreshToken(userUid uint, refreshToken string, device string)
	RotateRefreshToken(userUid uint, oldRefreshToken string, newRefreshToken string) bool
	SaveVerificationCode(id string, code string) uint
	VerificationRecentlyIssued(id string, cooldown time.Duration) bool
	DeleteVerificationCode(verifyUid uint)
	UpdateUserPasswordHash(userUid uint, newBcryptHash string) error
	UpdateUserSignin(userUid uint)
	UpdateVerificationCode(id string, code string, uid uint)
}

const verificationCodeLifetime = 10 * time.Minute

type NuboAuthRepository struct {
	db *sql.DB
}

// sql.DB 포인터 주입받기
func NewNuboAuthRepository(db *sql.DB) *NuboAuthRepository {
	return &NuboAuthRepository{db: db}
}

// 게시판, 그룹 혹은 최고 관리자인지 확인
func (r *NuboAuthRepository) CheckPermissionByUid(userUid uint, boardUid uint) bool {
	if userUid < 1 {
		// 관리자 정보를 찾지 못하면 관리자 번호도 0이므로 비로그인 방문자와 일치하면 안 된다.
		return false
	}
	if userUid == 1 {
		return true
	}
	if boardUid < 1 {
		return false
	}
	adminUid := r.GetAdminUid(boardUid)
	if userUid == adminUid.Group || userUid == adminUid.Board {
		return true
	}
	return false
}

// 사용자가 지정된 액션에 대한 권한이 있는지 확인. 기간이 남은 이용 제한도 함께 본다.
func (r *NuboAuthRepository) CheckPermissionForAction(userUid uint, action models.UserAction) bool {
	if scope, ok := action.SanctionScope(); ok && !r.isFreeFromSanction(userUid, scope) {
		return false
	}
	query := fmt.Sprintf("SELECT %s AS action FROM %s%s WHERE user_uid = ? LIMIT 1",
		action.String(), configs.Env.Prefix, models.TABLE_USER_PERM)

	var actionValue uint8
	err := r.db.QueryRow(query, userUid).Scan(&actionValue)
	if err == sql.ErrNoRows {
		return true // 별도 기록이 없다면 기본 허용
	}
	return actionValue > 0
}

func (r *NuboAuthRepository) isFreeFromSanction(userUid uint, scope models.SanctionScope) bool {
	now := time.Now().UnixMilli()
	var restricted bool
	err := r.db.QueryRow(fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s%s WHERE user_uid = ? AND scope = ?
		AND revoked = 0 AND started <= ? AND (ends = 0 OR ends > ?))`, configs.Env.Prefix, models.TABLE_USER_SANCTION),
		userUid, scope, now, now).Scan(&restricted)
	return err == nil && !restricted
}

// 리프레시 토큰이 유효한지 확인
func (r *NuboAuthRepository) CheckRefreshToken(userUid uint, refreshToken string) bool {
	var timestamp int64
	query := fmt.Sprintf("SELECT timestamp FROM %s%s WHERE user_uid = ? AND refresh = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_USER_TOKEN)

	hashed := utils.GetHashedString(refreshToken)
	err := r.db.QueryRow(query, userUid, hashed).Scan(&timestamp)
	if err != nil {
		return false
	}

	_, refreshDays := configs.GetJWTAccessRefresh()
	now := time.Now().UnixMilli()
	validTerm := timestamp + int64(refreshDays*86400000)

	return validTerm > now
}

// 인증 코드를 만료 시간 안에 한 번만 소비한다.
func (r *NuboAuthRepository) ConsumeVerificationCode(verifyUid uint, code string, expectedEmail string) (string, bool) {
	tx, err := r.db.Begin()
	if err != nil {
		return "", false
	}
	defer tx.Rollback()

	var email, storedCode string
	var timestamp int64
	query := fmt.Sprintf("SELECT email, code, timestamp FROM %s%s WHERE uid = ? LIMIT 1 FOR UPDATE",
		configs.Env.Prefix, models.TABLE_USER_VERIFY)
	if err := tx.QueryRow(query, verifyUid).Scan(&email, &storedCode, &timestamp); err != nil {
		return "", false
	}
	// 6자리 코드를 추측하지 못하도록 발급된 코드마다 시도 횟수를 제한한다.
	// 행은 남겨 두어 재발급 대기 시간(VerificationRecentlyIssued)이 유지되게 한다.
	if !verificationAttempts.Reserve(fmt.Sprintf("%d:%d", verifyUid, timestamp), time.Now()) {
		return "", false
	}
	if storedCode != code || (expectedEmail != "" && email != expectedEmail) || !verificationCodeValid(timestamp, time.Now()) {
		return "", false
	}

	query = fmt.Sprintf("DELETE FROM %s%s WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_USER_VERIFY)
	result, err := tx.Exec(query, verifyUid)
	if err != nil {
		return "", false
	}
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 || tx.Commit() != nil {
		return "", false
	}
	return email, true
}

const maxVerificationAttempts = 5

var verificationAttempts = utils.NewAttemptLimiter(maxVerificationAttempts, verificationCodeLifetime)

func verificationCodeValid(timestamp int64, now time.Time) bool {
	createdAt := time.UnixMilli(timestamp)
	return !createdAt.After(now) && now.Sub(createdAt) <= verificationCodeLifetime
}

// 모든 기기에서 로그아웃시킨다. 이미 나간 액세스 토큰도 더는 쓸 수 없다.
func (r *NuboAuthRepository) ClearRefreshToken(userUid uint) {
	sessions, _ := r.FindSessions(userUid)
	for _, session := range sessions {
		utils.EndSessions(session.Id)
	}
	r.db.Exec(withPrefix("DELETE FROM {p}user_token WHERE user_uid = ?"), userUid)
}

// 지금 로그인해 있는 기기들. 최근에 쓴 기기가 먼저 나온다.
func (r *NuboAuthRepository) FindSessions(userUid uint) ([]models.UserSession, error) {
	items := make([]models.UserSession, 0)
	rows, err := r.db.Query(withPrefix(`SELECT sid, device, created, timestamp FROM {p}user_token
		WHERE user_uid = ? AND refresh <> '' AND timestamp > ? ORDER BY timestamp DESC`), userUid, sessionsValidSince())
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.UserSession{}
		if err := rows.Scan(&item.Id, &item.Device, &item.Created, &item.Used); err != nil {
			return items, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// 기기 하나만 로그아웃시킨다.
func (r *NuboAuthRepository) RemoveSession(userUid uint, session string) error {
	if session == "" {
		return nil
	}
	result, err := r.db.Exec(withPrefix("DELETE FROM {p}user_token WHERE user_uid = ? AND sid = ?"), userUid, session)
	if err != nil {
		return err
	}
	if removed, err := result.RowsAffected(); err == nil && removed > 0 {
		utils.EndSessions(session)
	}
	return nil
}

func sessionsValidSince() int64 {
	_, refreshDays := configs.GetJWTAccessRefresh()
	return time.Now().UnixMilli() - int64(refreshDays)*24*60*60*1000
}

// 회원번호에 해당하는 사용자의 공개 정보 반환
func (r *NuboAuthRepository) FindUserInfoByUid(userUid uint) (models.UserInfoResult, error) {
	info := models.UserInfoResult{}
	query := fmt.Sprintf(`SELECT name, profile, level, signature, signup, signin, blocked 
												FROM %s%s WHERE uid = ? LIMIT 1`, configs.Env.Prefix, models.TABLE_USER)

	var blocked uint
	err := r.db.QueryRow(query, userUid).Scan(
		&info.Name, &info.Profile, &info.Level, &info.Signature, &info.Signup, &info.Signin, &blocked)
	if err != nil {
		return info, err
	}

	info.Uid = userUid
	info.Blocked = blocked > 0
	info.Admin = r.CheckPermissionByUid(userUid, models.FAILED)
	return info, nil
}

// 아이디와 (sha256으로 해시된)비밀번호로 내정보 가져오기
func (r *NuboAuthRepository) FindMyInfoByIDPW(id string, pw string) models.MyInfoResult {
	info := models.MyInfoResult{}
	query := fmt.Sprintf(`SELECT uid, name, profile, level, point, signature, locale, signup 
												FROM %s%s WHERE blocked = 0 AND id = ? AND password = ? LIMIT 1`,
		configs.Env.Prefix, models.TABLE_USER)

	err := r.db.QueryRow(query, id, pw).Scan(&info.Uid, &info.Name, &info.Profile, &info.Level, &info.Point, &info.Signature, &info.Locale, &info.Signup)
	if err == sql.ErrNoRows {
		return info
	}

	info.Id = id
	info.Blocked = false
	info.Signin = uint64(time.Now().UnixMilli())
	info.Admin = r.CheckPermissionByUid(info.Uid, models.FAILED)
	return info
}

// 사용자 고유 번호로 내정보 가져오기
func (r *NuboAuthRepository) FindMyInfoByUid(userUid uint) models.MyInfoResult {
	return findUserRow(r.db, userUid)
}

// 회원 한 명의 행. 로그인 확인, 권한, 레벨과 포인트가 모두 읽으므로 기억해 둔다. 없는 회원이면 빈 값이다.
func findUserRow(db *sql.DB, userUid uint) models.MyInfoResult {
	return remember(rowKey{db: db, kind: "user", a: userUid}, userRowLifetime, func() (models.MyInfoResult, bool) {
		info := models.MyInfoResult{}
		query := fmt.Sprintf(`SELECT uid, id, name, profile, level, point, signature, locale, signup, signin, blocked 
												FROM %s%s WHERE uid = ? LIMIT 1`, configs.Env.Prefix, models.TABLE_USER)
		err := db.QueryRow(query, userUid).Scan(&info.Uid, &info.Id, &info.Name, &info.Profile, &info.Level, &info.Point, &info.Signature, &info.Locale, &info.Signup, &info.Signin, &info.Blocked)
		// 게시판과 무관한 관리자 표시는 최고 관리자뿐이다.
		info.Admin = err == nil && info.Uid == 1
		return info, err == nil
	}, models.TABLE_USER, models.TABLE_USER_POINT)
}

// 아이디에 해당하는 고유번호 반환
func (r *NuboAuthRepository) FindUserUidById(id string) uint {
	var userUid uint
	query := fmt.Sprintf("SELECT uid FROM %s%s WHERE id = ? LIMIT 1", configs.Env.Prefix, models.TABLE_USER)

	err := r.db.QueryRow(query, id).Scan(&userUid)
	if err != nil {
		return models.FAILED
	}
	return userUid
}

// 사용자의 비밀번호(해시값) 반환
func (r *NuboAuthRepository) FindUserPasswordByUid(userUid uint) string {
	var hash string
	query := fmt.Sprintf("SELECT password FROM %s%s WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_USER)

	err := r.db.QueryRow(query, userUid).Scan(&hash)
	if err != nil {
		return ""
	}
	if hash == models.ImportedPassword {
		query = fmt.Sprintf("SELECT password FROM %simported_member WHERE user_uid = ? LIMIT 1", configs.Env.Prefix)
		if err := r.db.QueryRow(query, userUid).Scan(&hash); err != nil {
			return ""
		}
	}
	return hash
}

// 다른 게시판 프로그램에서 쓰던 아이디로 지금의 로그인 메일을 찾는다. 옮겨 온 회원이 없으면 빈 값이다.
func (r *NuboAuthRepository) FindIdByImportedLogin(loginId string) string {
	var id string
	query := fmt.Sprintf(`SELECT u.id FROM %simported_member m JOIN %s%s u ON u.uid = m.user_uid WHERE m.login_id = ? LIMIT 1`,
		configs.Env.Prefix, configs.Env.Prefix, models.TABLE_USER)
	if err := r.db.QueryRow(query, loginId).Scan(&id); err != nil {
		return ""
	}
	return id
}

// 예전 아이디로 로그인할 수 있는 사이트인지 확인
func (r *NuboAuthRepository) HasImportedLogin() bool {
	var found bool
	err := r.db.QueryRow(fmt.Sprintf("SELECT EXISTS(SELECT 1 FROM %simported_member)", configs.Env.Prefix)).Scan(&found)
	return err == nil && found
}

// 지정된 게시판 UID로 그룹/게시판 관리자 반환하기
func (r *NuboAuthRepository) GetAdminUid(boardUid uint) models.BoardAdminUid {
	return changes.Setting(fmt.Sprintf("board-admin:%d", boardUid), func() (models.BoardAdminUid, bool) {
		return r.loadAdminUid(boardUid)
	})
}

func (r *NuboAuthRepository) loadAdminUid(boardUid uint) (models.BoardAdminUid, bool) {
	var groupAdminUid, boardAdminUid uint
	query := fmt.Sprintf(`SELECT g.admin_uid, b.admin_uid FROM %s%s AS g JOIN %s%s AS b 
												ON g.uid = b.group_uid WHERE b.uid = ? LIMIT 1`,
		configs.Env.Prefix, models.TABLE_GROUP, configs.Env.Prefix, models.TABLE_BOARD)

	err := r.db.QueryRow(query, boardUid).Scan(&groupAdminUid, &boardAdminUid)
	return models.BoardAdminUid{Group: groupAdminUid, Board: boardAdminUid}, err == nil
}

// 인증코드 추가하기
func (r *NuboAuthRepository) InsertVerificationCode(id string, code string) uint {
	query := fmt.Sprintf("INSERT INTO %s%s (email, code, timestamp) VALUES (?, ?, ?)",
		configs.Env.Prefix, models.TABLE_USER_VERIFY)

	result, err := r.db.Exec(query, id, code, time.Now().UnixMilli())
	if err != nil {
		return models.FAILED
	}
	insertId, err := result.LastInsertId()
	if err != nil {
		return models.FAILED
	}
	return uint(insertId)
}

// 로그인한 기기를 더한다. 다른 기기의 로그인은 그대로 두고, 끝난 것과 너무 많은 것만 오래된 순서로 지운다.
func (r *NuboAuthRepository) SaveRefreshToken(userUid uint, refreshToken string, device string) {
	now := time.Now().UnixMilli()
	if _, err := r.db.Exec(withPrefix("INSERT INTO {p}user_token (user_uid, refresh, timestamp, sid, device, created) VALUES (?, ?, ?, ?, ?, ?)"),
		userUid, utils.GetHashedString(refreshToken), now, utils.ExtractSession(refreshToken), utils.CutString(device, 60), now); err != nil {
		return
	}
	r.db.Exec(withPrefix("DELETE FROM {p}user_token WHERE user_uid = ? AND (refresh = '' OR timestamp <= ?)"), userUid, sessionsValidSince())
	sessions, err := r.FindSessions(userUid)
	if err != nil {
		return
	}
	for _, old := range sessions[min(len(sessions), models.MaxUserSessions):] {
		r.RemoveSession(userUid, old.Id)
	}
}

// 저장된 기존 토큰이 아직 유효할 때만 새 토큰으로 원자적으로 교체한다.
func (r *NuboAuthRepository) RotateRefreshToken(userUid uint, oldRefreshToken string, newRefreshToken string) bool {
	oldHash := utils.GetHashedString(oldRefreshToken)
	newHash := utils.GetHashedString(newRefreshToken)
	now := time.Now().UnixMilli()
	// 예전에 만든 토큰에는 로그인 이름이 없으므로 갱신할 때 함께 적는다.
	query := fmt.Sprintf(`UPDATE %s%s SET refresh = ?, timestamp = ?, sid = ?
		WHERE user_uid = ? AND refresh = ? AND timestamp > ? LIMIT 1`, configs.Env.Prefix, models.TABLE_USER_TOKEN)
	result, err := r.db.Exec(query, newHash, now, utils.ExtractSession(newRefreshToken), userUid, oldHash, sessionsValidSince())
	if err != nil {
		return false
	}
	rows, err := result.RowsAffected()
	return err == nil && rows == 1
}

// (회원가입 시) 인증 코드 보관해놓기
func (r *NuboAuthRepository) SaveVerificationCode(id string, code string) uint {
	cutoff := time.Now().Add(-verificationCodeLifetime).UnixMilli()
	cleanupQuery := fmt.Sprintf("DELETE FROM %s%s WHERE timestamp < ?", configs.Env.Prefix, models.TABLE_USER_VERIFY)
	_, _ = r.db.Exec(cleanupQuery, cutoff)

	var uid uint
	query := fmt.Sprintf("SELECT uid FROM %s%s WHERE email = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_USER_VERIFY)

	err := r.db.QueryRow(query, id).Scan(&uid)
	if err == sql.ErrNoRows {
		return r.InsertVerificationCode(id, code)
	}
	if err != nil {
		return models.FAILED
	}
	r.UpdateVerificationCode(id, code, uid)
	return uid
}

func (r *NuboAuthRepository) VerificationRecentlyIssued(id string, cooldown time.Duration) bool {
	var timestamp int64
	query := fmt.Sprintf("SELECT timestamp FROM %s%s WHERE email = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_USER_VERIFY)
	if err := r.db.QueryRow(query, id).Scan(&timestamp); err != nil {
		return false
	}
	issuedAt := time.UnixMilli(timestamp)
	return !issuedAt.After(time.Now()) && time.Since(issuedAt) < cooldown
}

func (r *NuboAuthRepository) DeleteVerificationCode(verifyUid uint) {
	query := fmt.Sprintf("DELETE FROM %s%s WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_USER_VERIFY)
	r.db.Exec(query, verifyUid)
}

// 인증코드 업데이트하기
func (r *NuboAuthRepository) UpdateVerificationCode(id string, code string, uid uint) {
	query := fmt.Sprintf("UPDATE %s%s SET code = ?, timestamp = ? WHERE uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_USER_VERIFY)

	r.db.Exec(query, code, time.Now().UnixMilli(), uid)
}

// 로그인 시간 업데이트
func (r *NuboAuthRepository) UpdateUserSignin(userUid uint) {
	query := fmt.Sprintf("UPDATE %s%s SET signin = ? WHERE uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_USER)

	r.db.Exec(query, time.Now().UnixMilli(), userUid)
}

// 사용자의 비밀번호를 SHA256 해시값에서 Bcrypt 해시값으로 업데이트
func (r *NuboAuthRepository) UpdateUserPasswordHash(userUid uint, newBcryptHash string) error {
	query := fmt.Sprintf("UPDATE %s%s SET password = ? WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_USER)
	if _, err := r.db.Exec(query, newBcryptHash, userUid); err != nil {
		return err
	}
	// 옮겨 온 예전 비밀번호는 더 쓰지 않으므로 남겨 두지 않는다.
	_, err := r.db.Exec(fmt.Sprintf("UPDATE %simported_member SET password = '' WHERE user_uid = ? AND password <> ''", configs.Env.Prefix), userUid)
	return err
}
