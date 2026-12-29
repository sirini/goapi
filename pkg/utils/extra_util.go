package utils

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/pkg/models"
)

// CleanLine은 한 줄로 적는 짧은 글을 저장할 모양으로 바꾼다. limit는 이스케이프하기 전의 글자 수다.
func CleanLine(raw string, limit int) (string, bool) {
	line := strings.Join(strings.Fields(raw), " ")
	// 이스케이프하면 한 글자가 여섯 글자까지 늘어난다. DB 열은 limit의 네 배보다 넉넉하게 잡아 두었다.
	escaped := Escape(line)
	return escaped, utf8.RuneCountInString(line) <= limit && utf8.RuneCountInString(escaped) <= limit*4
}

// 글과 함께 받은 추가 입력 항목과 투표. 보내지 않은 것은 nil이다.
func checkPostExtras(c fiber.Ctx) (*map[uint]string, *models.PollParam, error) {
	var fields *map[uint]string
	if raw := c.FormValue("fields"); raw != "" {
		values := map[string]string{}
		if err := json.Unmarshal([]byte(raw), &values); err != nil || len(values) > models.MaxBoardFields {
			return nil, nil, fmt.Errorf("invalid extra fields")
		}
		parsed := make(map[uint]string, len(values))
		for key, value := range values {
			uid, err := strconv.ParseUint(key, 10, 32)
			if err != nil || uid < 1 {
				return nil, nil, fmt.Errorf("invalid extra fields")
			}
			parsed[uint(uid)] = value
		}
		fields = &parsed
	}
	var poll *models.PollParam
	if raw := c.FormValue("poll"); raw != "" {
		poll = &models.PollParam{}
		if err := json.Unmarshal([]byte(raw), poll); err != nil {
			return nil, nil, fmt.Errorf("invalid poll")
		}
	}
	return fields, poll, nil
}
