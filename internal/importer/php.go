package importer

import (
	"fmt"
	"strconv"
	"strings"
)

// Unserialize는 라이믹스와 워드프레스가 설정을 저장하는 PHP serialize 값을 읽는다. 배열과 객체는 모두 map[string]any가 된다.
// 실행하는 것은 없다. 읽을 수 없으면 nil이다.
func Unserialize(text string) any {
	reader := &phpReader{text: text}
	value, err := reader.value(0)
	if err != nil {
		return nil
	}
	return value
}

type phpReader struct {
	text string
	at   int
}

var errPHP = fmt.Errorf("not a serialized value")

func (r *phpReader) until(mark byte) (string, error) {
	end := strings.IndexByte(r.text[r.at:], mark)
	if end < 0 {
		return "", errPHP
	}
	part := r.text[r.at : r.at+end]
	r.at += end + 1
	return part, nil
}

func (r *phpReader) skip(mark string) error {
	if !strings.HasPrefix(r.text[r.at:], mark) {
		return errPHP
	}
	r.at += len(mark)
	return nil
}

func (r *phpReader) quoted() (string, error) {
	length, err := r.until(':')
	if err != nil {
		return "", err
	}
	size, err := strconv.Atoi(length)
	if err != nil || size < 0 || r.at+size+2 > len(r.text) {
		return "", errPHP
	}
	if err := r.skip(`"`); err != nil {
		return "", err
	}
	part := r.text[r.at : r.at+size]
	r.at += size
	return part, r.skip(`"`)
}

func (r *phpReader) value(depth int) (any, error) {
	if depth > 20 || r.at+2 > len(r.text) {
		return nil, errPHP
	}
	kind := r.text[r.at]
	r.at += 2
	switch kind {
	case 'N':
		return nil, nil
	case 'i', 'd', 'b':
		raw, err := r.until(';')
		if err != nil {
			return nil, err
		}
		number, err := strconv.ParseFloat(raw, 64)
		return number, err
	case 's':
		text, err := r.quoted()
		if err != nil {
			return nil, err
		}
		return text, r.skip(";")
	case 'O':
		if _, err := r.quoted(); err != nil {
			return nil, err
		}
		if err := r.skip(":"); err != nil {
			return nil, err
		}
	case 'a':
	default:
		return nil, errPHP
	}
	raw, err := r.until(':')
	if err != nil {
		return nil, err
	}
	count, err := strconv.Atoi(raw)
	if err != nil || r.skip("{") != nil {
		return nil, errPHP
	}
	values := make(map[string]any)
	for range count {
		key, err := r.value(depth + 1)
		if err != nil {
			return nil, err
		}
		item, err := r.value(depth + 1)
		if err != nil {
			return nil, err
		}
		values[fmt.Sprint(key)] = item
	}
	return values, r.skip("}")
}

// PHPInt는 숫자로도 글자로도 저장된 설정을 읽는다.
func PHPInt(value any) (int, bool) {
	switch value := value.(type) {
	case float64:
		return int(value), true
	case string:
		number, err := strconv.Atoi(strings.TrimSpace(value))
		return number, err == nil
	}
	return 0, false
}
