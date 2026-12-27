package services

import "github.com/sirini/goapi/pkg/models"

// 게임마다 받을 수 있는 모드와, 그 모드에서 나올 수 있는 기록인지 확인하는 규칙.
// 여기에 없는 게임은 공통 한도만 확인한다. 새 게임을 만든 스킨은 규칙을 더하면 조작을 더 잘 막을 수 있다.
type gameCheck func(param models.GameScoreParam, detail map[string]any) bool

type gameRule struct{ modes map[string]gameCheck }

var gameRules = map[string]gameRule{
	// 타자 연습. 긴 글과 코드의 점수는 정확도를 곱한 분당 타수이고, 떨어지는 낱말은 친 타수에 단계와 연속 배수를 곱해 쌓는다.
	"typing": {modes: map[string]gameCheck{
		"drop-ko": typingDropPlausible,
		"drop-en": typingDropPlausible,
		"text-ko": typingSpeedPlausible,
		"text-en": typingSpeedPlausible,
		"code-c":  typingSpeedPlausible,
	}},
}

const (
	// 사람이 낼 수 있는 가장 빠른 속도보다 넉넉하게 잡은 분당 타수
	typingMaxKeysPerMinute = 1500
	// 떨어지는 낱말에서 한 타가 받을 수 있는 가장 큰 점수: 10점 × 단계 배수 4 × 연속 배수 2
	typingMaxPointsPerKey = 80
)

func gameNumber(detail map[string]any, name string) float64 {
	value, _ := detail[name].(float64)
	return value
}

func typingKeysPlausible(param models.GameScoreParam, detail map[string]any) (float64, bool) {
	keys := gameNumber(detail, "keys")
	perMinute := keys * 60_000 / float64(param.PlayMs)
	return keys, keys >= 1 && perMinute <= typingMaxKeysPerMinute
}

// 가장 짧은 코드도 50타는 넘는다. 점수는 정확도를 곱한 값이라 분당 타수보다 클 수 없다.
func typingSpeedPlausible(param models.GameScoreParam, detail map[string]any) bool {
	keys, ok := typingKeysPlausible(param, detail)
	return ok && keys >= 50 && float64(param.Score) <= keys*60_000/float64(param.PlayMs)+1
}

// 축 다섯 개가 모두 빠지려면 키캡이 바닥까지 내려와야 하므로 한 판은 15초보다 길다.
func typingDropPlausible(param models.GameScoreParam, detail map[string]any) bool {
	keys, ok := typingKeysPlausible(param, detail)
	return ok && param.PlayMs >= 15_000 && float64(param.Score) <= keys*typingMaxPointsPerKey
}
