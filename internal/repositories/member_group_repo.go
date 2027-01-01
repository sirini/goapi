package repositories

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sirini/goapi/internal/changes"
	"github.com/sirini/goapi/pkg/models"
)

// 회원 그룹과, 그룹 회원에게만 여는 게시판
type MemberGroupRepository interface {
	FindGroups() ([]models.MemberGroup, error)
	SaveGroup(group models.MemberGroup) (uint, error)
	RemoveGroup(groupUid uint) (bool, error)
	FindUsers(groupUid uint, keyword string, page uint) (models.MemberGroupUserList, error)
	SetUsers(param models.MemberGroupUserParam) error
	SetUserGroups(param models.UserMemberGroupParam) error
	GroupsOf(userUid uint) ([]uint, error)
	Gates() (map[uint]models.BoardGate, error)
	SaveGate(gate models.BoardGate) error
	OriginalLevels(boardUid uint) (models.BoardActionLevel, bool, error)
	FindBoards(boardUids []uint) ([]models.MemberBoard, error)
}

type NuboMemberGroupRepository struct{ db *sql.DB }

func NewNuboMemberGroupRepository(db *sql.DB) *NuboMemberGroupRepository {
	return &NuboMemberGroupRepository{db: db}
}

func (r *NuboMemberGroupRepository) FindGroups() ([]models.MemberGroup, error) {
	groups := make([]models.MemberGroup, 0)
	rows, err := r.db.Query(withPrefix(`SELECT g.uid, g.name, g.memo, g.created, (SELECT COUNT(*) FROM {p}member_group_user m WHERE m.group_uid = g.uid)
		FROM {p}member_group g ORDER BY g.name, g.uid`))
	if err != nil {
		return groups, err
	}
	defer rows.Close()
	at := make(map[uint]int)
	for rows.Next() {
		group := models.MemberGroup{Boards: []string{}}
		if err := rows.Scan(&group.Uid, &group.Name, &group.Memo, &group.Created, &group.Members); err != nil {
			return groups, err
		}
		at[group.Uid] = len(groups)
		groups = append(groups, group)
	}
	if err := rows.Err(); err != nil {
		return groups, err
	}
	boards, err := r.db.Query(withPrefix("SELECT bg.group_uid, b.name FROM {p}board_group bg JOIN {p}board b ON b.uid = bg.board_uid ORDER BY b.name"))
	if err != nil {
		return groups, err
	}
	defer boards.Close()
	for boards.Next() {
		var groupUid uint
		var name string
		if err := boards.Scan(&groupUid, &name); err != nil {
			return groups, err
		}
		if i, ok := at[groupUid]; ok {
			groups[i].Boards = append(groups[i].Boards, name)
		}
	}
	return groups, boards.Err()
}

func (r *NuboMemberGroupRepository) SaveGroup(group models.MemberGroup) (uint, error) {
	if group.Uid > 0 {
		_, err := r.db.Exec(withPrefix("UPDATE {p}member_group SET name = ?, memo = ? WHERE uid = ?"), group.Name, group.Memo, group.Uid)
		return group.Uid, err
	}
	result, err := r.db.Exec(withPrefix("INSERT INTO {p}member_group (name, memo, created) VALUES (?, ?, ?)"), group.Name, group.Memo, time.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	uid, err := result.LastInsertId()
	return uint(uid), err
}

// 게시판이 쓰고 있는 그룹은 지우지 않고 false를 돌려준다. 그룹이 사라지면 들어올 수 있는 회원이 없어지기 때문이다.
func (r *NuboMemberGroupRepository) RemoveGroup(groupUid uint) (bool, error) {
	return changedRows(r.db.Exec(withPrefix(`DELETE FROM {p}member_group WHERE uid = ?
		AND NOT EXISTS (SELECT 1 FROM {p}board_group bg WHERE bg.group_uid = ?)`), groupUid, groupUid))
}

func (r *NuboMemberGroupRepository) FindUsers(groupUid uint, keyword string, page uint) (models.MemberGroupUserList, error) {
	list := models.MemberGroupUserList{Items: make([]models.MemberGroupUser, 0)}
	where, args := "FROM {p}member_group_user m JOIN {p}user u ON u.uid = m.user_uid WHERE m.group_uid = ?", []any{groupUid}
	if keyword != "" {
		where, args = where+" AND (INSTR(u.name, ?) > 0 OR INSTR(u.id, ?) > 0)", append(args, keyword, keyword)
	}
	if err := r.db.QueryRow(withPrefix("SELECT COUNT(*) "+where), args...).Scan(&list.Total); err != nil {
		return list, err
	}
	rows, err := r.db.Query(withPrefix("SELECT u.uid, u.name, u.profile, u.id, u.level, m.added "+where+" ORDER BY m.added DESC, u.uid DESC LIMIT ? OFFSET ?"),
		append(args, models.MemberGroupPageSize, (max(page, 1)-1)*models.MemberGroupPageSize)...)
	if err != nil {
		return list, err
	}
	defer rows.Close()
	for rows.Next() {
		user := models.MemberGroupUser{}
		if err := rows.Scan(&user.UserUid, &user.Name, &user.Profile, &user.Id, &user.Level, &user.Added); err != nil {
			return list, err
		}
		list.Items = append(list.Items, user)
	}
	return list, rows.Err()
}

// 탈퇴한 회원은 넣지 않는다.
const addGroupUser = `INSERT IGNORE INTO {p}member_group_user (group_uid, user_uid, added)
	SELECT g.uid, u.uid, ? FROM {p}member_group g JOIN {p}user u ON u.uid = ? AND u.id <> '' WHERE g.uid = ?`

func (r *NuboMemberGroupRepository) SetUsers(param models.MemberGroupUserParam) error {
	return r.inTx(func(tx *sql.Tx) error {
		for _, userUid := range param.Users {
			query, args := addGroupUser, []any{time.Now().UnixMilli(), userUid, param.GroupUid}
			if !param.On {
				query, args = "DELETE FROM {p}member_group_user WHERE group_uid = ? AND user_uid = ?", []any{param.GroupUid, userUid}
			}
			if _, err := tx.Exec(withPrefix(query), args...); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *NuboMemberGroupRepository) SetUserGroups(param models.UserMemberGroupParam) error {
	return r.inTx(func(tx *sql.Tx) error {
		query, args := "DELETE FROM {p}member_group_user WHERE user_uid = ?", []any{param.UserUid}
		if len(param.Groups) > 0 {
			// 그대로 남는 그룹은 들어온 날을 지킨다.
			query += fmt.Sprintf(" AND group_uid NOT IN (%s)", uidList(param.Groups))
		}
		if _, err := tx.Exec(withPrefix(query), args...); err != nil {
			return err
		}
		for _, groupUid := range param.Groups {
			if _, err := tx.Exec(withPrefix(addGroupUser), time.Now().UnixMilli(), param.UserUid, groupUid); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *NuboMemberGroupRepository) GroupsOf(userUid uint) ([]uint, error) {
	var err error
	groups := changes.Setting(fmt.Sprintf("member-groups:%d", userUid), func() ([]uint, bool) {
		var loaded []uint
		loaded, err = r.loadGroupsOf(userUid)
		return loaded, err == nil
	})
	return groups, err
}

func (r *NuboMemberGroupRepository) loadGroupsOf(userUid uint) ([]uint, error) {
	groups := make([]uint, 0)
	rows, err := r.db.Query(withPrefix("SELECT group_uid FROM {p}member_group_user WHERE user_uid = ? ORDER BY group_uid"), userUid)
	if err != nil {
		return groups, err
	}
	defer rows.Close()
	for rows.Next() {
		var uid uint
		if err := rows.Scan(&uid); err != nil {
			return groups, err
		}
		groups = append(groups, uid)
	}
	return groups, rows.Err()
}

// Gates는 회원 그룹에 맡긴 게시판을 모두 준다. 받은 쪽에서 고치지 않는다.
func (r *NuboMemberGroupRepository) Gates() (map[uint]models.BoardGate, error) {
	var err error
	gates := changes.Setting("board-gates", func() (map[uint]models.BoardGate, bool) {
		var loaded map[uint]models.BoardGate
		loaded, err = r.loadGates()
		return loaded, err == nil
	})
	return gates, err
}

func (r *NuboMemberGroupRepository) loadGates() (map[uint]models.BoardGate, error) {
	gates := make(map[uint]models.BoardGate)
	rows, err := r.db.Query(withPrefix(`SELECT g.board_uid, g.scope, COALESCE(bg.group_uid, 0) FROM {p}board_gate g
		LEFT JOIN {p}board_group bg ON bg.board_uid = g.board_uid ORDER BY g.board_uid, bg.group_uid`))
	if err != nil {
		return gates, err
	}
	defer rows.Close()
	for rows.Next() {
		var boardUid, groupUid uint
		var scope models.GateScope
		if err := rows.Scan(&boardUid, &scope, &groupUid); err != nil {
			return gates, err
		}
		gate := gates[boardUid]
		gate.BoardUid, gate.Scope = boardUid, scope
		if groupUid > 0 {
			gate.Groups = append(gate.Groups, groupUid)
		}
		gates[boardUid] = gate
	}
	return gates, rows.Err()
}

const gateLevels = "level_list, level_view, level_write, level_comment, level_download"

func scanLevels(row *sql.Row) (models.BoardActionLevel, error) {
	level := models.BoardActionLevel{}
	err := row.Scan(&level.List, &level.View, &level.Write, &level.Comment, &level.Download)
	return level, err
}

// SaveGate는 원래 레벨을 따로 적어 두고, 그룹에 맡긴 일의 레벨을 아무도 닿지 못하는 값으로 올린다. 풀면 원래 레벨로 돌아간다.
func (r *NuboMemberGroupRepository) SaveGate(gate models.BoardGate) error {
	return r.inTx(func(tx *sql.Tx) error {
		level, err := originalLevelsTx(tx, gate.BoardUid)
		if err != nil {
			return err
		}
		for _, query := range []string{"DELETE FROM {p}board_group WHERE board_uid = ?", "DELETE FROM {p}board_gate WHERE board_uid = ?"} {
			if _, err := tx.Exec(withPrefix(query), gate.BoardUid); err != nil {
				return err
			}
		}
		if gate.Scope != models.GATE_NONE {
			if _, err := tx.Exec(withPrefix("INSERT INTO {p}board_gate (board_uid, scope, "+gateLevels+") VALUES (?, ?, ?, ?, ?, ?, ?)"),
				gate.BoardUid, gate.Scope, level.List, level.View, level.Write, level.Comment, level.Download); err != nil {
				return err
			}
			for _, groupUid := range gate.Groups {
				if _, err := tx.Exec(withPrefix("INSERT INTO {p}board_group (board_uid, group_uid) VALUES (?, ?)"), gate.BoardUid, groupUid); err != nil {
					return err
				}
			}
		}
		return applyGateTx(tx, gate.BoardUid, gate.Scope, level)
	})
}

// 그룹에 맡기기 전의 레벨. 맡기지 않은 게시판이면 지금 레벨이다.
func originalLevelsTx(tx *sql.Tx, boardUid uint) (models.BoardActionLevel, error) {
	// 게시판을 먼저 잠가 설정을 함께 저장하는 요청과 순서를 맞춘다.
	current, err := scanLevels(tx.QueryRow(withPrefix("SELECT "+gateLevels+" FROM {p}board WHERE uid = ? FOR UPDATE"), boardUid))
	if err != nil {
		return current, err
	}
	saved, err := scanLevels(tx.QueryRow(withPrefix("SELECT "+gateLevels+" FROM {p}board_gate WHERE board_uid = ?"), boardUid))
	if errors.Is(err, sql.ErrNoRows) {
		return current, nil
	}
	return saved, err
}

func applyGateTx(tx *sql.Tx, boardUid uint, scope models.GateScope, level models.BoardActionLevel) error {
	if scope == models.GATE_ENTER {
		level.List, level.View, level.Download = models.GROUP_ONLY_LEVEL, models.GROUP_ONLY_LEVEL, models.GROUP_ONLY_LEVEL
	}
	if scope != models.GATE_NONE {
		level.Write, level.Comment = models.GROUP_ONLY_LEVEL, models.GROUP_ONLY_LEVEL
	}
	_, err := tx.Exec(withPrefix("UPDATE {p}board SET level_list = ?, level_view = ?, level_write = ?, level_comment = ?, level_download = ? WHERE uid = ?"),
		level.List, level.View, level.Write, level.Comment, level.Download, boardUid)
	return err
}

// 게시판 설정을 저장한 뒤에 부른다. 새로 정한 레벨은 따로 적어 두고 그룹에 맡긴 상태를 지킨다.
func keepGateTx(tx *sql.Tx, boardUid uint, level models.BoardActionLevel) error {
	var scope models.GateScope
	err := tx.QueryRow(withPrefix("SELECT scope FROM {p}board_gate WHERE board_uid = ? FOR UPDATE"), boardUid).Scan(&scope)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(withPrefix("UPDATE {p}board_gate SET level_list = ?, level_view = ?, level_write = ?, level_comment = ?, level_download = ? WHERE board_uid = ?"),
		level.List, level.View, level.Write, level.Comment, level.Download, boardUid); err != nil {
		return err
	}
	return applyGateTx(tx, boardUid, scope, level)
}

// 그룹에 맡긴 게시판이 아니면 false를 돌려준다.
func (r *NuboMemberGroupRepository) OriginalLevels(boardUid uint) (models.BoardActionLevel, bool, error) {
	level, err := scanLevels(r.db.QueryRow(withPrefix("SELECT "+gateLevels+" FROM {p}board_gate WHERE board_uid = ?"), boardUid))
	if errors.Is(err, sql.ErrNoRows) {
		return level, false, nil
	}
	return level, err == nil, err
}

func (r *NuboMemberGroupRepository) FindBoards(boardUids []uint) ([]models.MemberBoard, error) {
	boards := make([]models.MemberBoard, 0, len(boardUids))
	if len(boardUids) == 0 {
		return boards, nil
	}
	rows, err := r.db.Query(withPrefix("SELECT g.id, b.id, b.type, b.name, b.info FROM {p}board b JOIN {p}group g ON g.uid = b.group_uid WHERE b.uid IN (" + uidList(boardUids) + ") ORDER BY b.uid"))
	if err != nil {
		return boards, err
	}
	defer rows.Close()
	for rows.Next() {
		board := models.MemberBoard{}
		if err := rows.Scan(&board.Group, &board.Id, &board.Type, &board.Name, &board.Info); err != nil {
			return boards, err
		}
		boards = append(boards, board)
	}
	return slices.Clip(boards), rows.Err()
}

func (r *NuboMemberGroupRepository) inTx(work func(tx *sql.Tx) error) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := work(tx); err != nil {
		return err
	}
	return tx.Commit()
}
