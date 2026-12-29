package rhymix

import (
	"cmp"
	"slices"
)

// 라이믹스는 그룹마다 권한을 따로 주고 NUBO는 0~9의 레벨 하나로 정한다.
// 권한이 새지 않는 것이 먼저다. 어떤 권한을 가진 그룹만 정확히 고를 수 있는 레벨이 없으면 관리자만 할 수 있게 잠근다.

const (
	levelGuest  = 0
	levelMember = 1
	levelAdmin  = 9
)

// grant는 한 가지 일을 할 수 있는 사람이다.
type grant struct {
	set     bool // 정한 적이 있다. 아니면 라이믹스의 기본값이다.
	level   int  // groups가 비어 있을 때 쓴다
	groups  []int
	unknown bool // 비회원만 허용하는 것처럼 레벨로 나타낼 수 없는 제한
}

// addGrant는 module_grants의 한 줄을 더한다.
func (g *grant) add(group int) {
	g.set = true
	switch {
	case group == 0:
		g.level, g.groups = levelGuest, nil
	case group == -1 || group == -2:
		g.level, g.groups = levelMember, nil
	case group == -3:
		g.level, g.groups = levelAdmin, nil
	case group > 0:
		g.groups = append(g.groups, group)
	default:
		g.level, g.unknown = levelAdmin, true
	}
}

// rankGroups는 그룹마다 레벨을 정한다. 닫힌 곳에 더 많이 들어갈 수 있는 그룹이 높은 레벨을 갖는다.
func rankGroups(groups []int, base map[int]bool, grants []*grant) map[int]int {
	mentions := make(map[int]int)
	for _, g := range grants {
		for _, group := range g.groups {
			mentions[group]++
		}
	}
	ranked := make([]int, 0)
	levels := make(map[int]int)
	for _, group := range groups {
		levels[group] = levelMember
		if mentions[group] > 0 && !base[group] {
			ranked = append(ranked, group)
		}
	}
	slices.SortStableFunc(ranked, func(a, b int) int { return cmp.Compare(mentions[a], mentions[b]) })
	level := levelMember
	for i, group := range ranked {
		// 같은 만큼 들어갈 수 있어도 서로 다른 그룹이면 레벨을 나눈다.
		if (i == 0 || group != ranked[i-1]) && level < levelAdmin-1 {
			level++
		}
		levels[group] = level
	}
	return levels
}

// levelFor는 이 권한을 가진 사람만 통과하는 가장 낮은 레벨이다. 정확히 나눌 수 없으면 exact가 거짓이다.
func (g grant) levelFor(levels map[int]int, ifUnset int) (level int, exact bool) {
	if !g.set {
		return ifUnset, true
	}
	if len(g.groups) == 0 {
		return g.level, !g.unknown
	}
	allowed := make(map[int]bool)
	for _, group := range g.groups {
		allowed[group] = true
	}
	level = levelAdmin
	for candidate := levelAdmin - 1; candidate >= levelMember; candidate-- {
		for group, at := range levels {
			if at == candidate && !allowed[group] {
				return level, g.reaches(levels, level)
			}
		}
		// 이 레벨에 아무 그룹도 없으면 더 낮출 까닭이 없다.
		for _, at := range levels {
			if at == candidate {
				level = candidate
			}
		}
	}
	return level, g.reaches(levels, level)
}

// reaches는 허용한 그룹이 모두 이 레벨에 닿는지 확인한다.
func (g grant) reaches(levels map[int]int, level int) bool {
	for _, group := range g.groups {
		if at, found := levels[group]; found && at < level {
			return false
		}
	}
	return true
}
