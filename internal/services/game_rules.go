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
	// 키보드 청소. 점수는 한 시간에서 걸린 시간과 벌점을 뺀 값이라 빠를수록 높다.
	"clean": {modes: map[string]gameCheck{
		"pad":  cleaningPlausible(17),
		"65":   cleaningPlausible(68),
		"tkl":  cleaningPlausible(87),
		"full": cleaningPlausible(104),
	}},
}

const (
	// 사람이 낼 수 있는 가장 빠른 속도보다 넉넉하게 잡은 분당 타수
	typingMaxKeysPerMinute = 1500
	// 떨어지는 낱말에서 한 타가 받을 수 있는 가장 큰 점수: 10점 × 단계 배수 4 × 연속 배수 2
	typingMaxPointsPerKey = 80

	cleaningHourMs = 3_600_000
	// 잘못 끼울 때마다 더하는 시간
	cleaningMissMs = 3_000
	// 키캡 하나를 뽑고, 그 둘레를 닦고, 다시 끼우는 데 드는 시간. 아무리 빨라도 이보다는 길다.
	cleaningMinMsPerKey = 400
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

func cleaningPlausible(keys uint) gameCheck {
	return func(param models.GameScoreParam, detail map[string]any) bool {
		misses, ok := detail["misses"].(float64)
		if !ok || misses < 0 || misses > 1000 || misses != float64(uint(misses)) || param.PlayMs < keys*cleaningMinMsPerKey {
			return false
		}
		return uint64(param.Score)+uint64(param.PlayMs)+uint64(misses)*cleaningMissMs == cleaningHourMs
	}
}
