package utils

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"os"
	"regexp"
	"strconv"

	"github.com/go-sql-driver/mysql"
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/pkg/models"
)

// 프로그램 안쪽에서 난 오류 대신 화면에 보내는 문장. 웹의 apiError.ts가 이 문장을 화면 언어로 바꾼다.
const (
	errorRequestFailed = "the request could not be completed"
	errorNotFound      = "the requested information was not found"
	errorDuplicated    = "the same value already exists"
	errorTooLong       = "a value is too long"
	errorInvalidValue  = "a value in the request is not valid"
)

// 다른 오류에 글자로 섞여 형식을 잃은 DB 오류
var databaseErrorText = regexp.MustCompile(`Error \d{4}( \([0-9A-Z]{5}\))?: |\bsql: |foreign key constraint`)

// Fail은 오류를 응답으로 보낸다. DB·파일·네트워크 오류의 원문은 서버 기록에만 남긴다.
func Fail(c fiber.Ctx, err error, code models.Code) error {
	text, unexpected := describeError(err)
	if unexpected {
		log.Printf("request failed: %s %s: %v", c.Method(), c.Path(), err)
	}
	return Err(c, text, code)
}

// PublicError는 오류를 밖에 보여도 되는 문장으로 바꾼다. 우리가 직접 적은 이유는 그대로 둔다.
func PublicError(err error) string {
	text, _ := describeError(err)
	return text
}

// describeError는 보낼 문장과, 운영자가 살펴봐야 하는 뜻밖의 오류인지를 돌려준다.
func describeError(err error) (string, bool) {
	if err == nil {
		return errorRequestFailed, false
	}
	var database *mysql.MySQLError
	if errors.As(err, &database) {
		switch database.Number {
		case 1062:
			return errorDuplicated, false
		case 1406:
			return errorTooLong, false
		}
		return errorRequestFailed, true
	}
	if errors.Is(err, sql.ErrNoRows) {
		return errorNotFound, false
	}

	var number *strconv.NumError
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	if errors.As(err, &number) || errors.As(err, &syntax) || errors.As(err, &kind) {
		return errorInvalidValue, false
	}

	for _, known := range []error{sql.ErrTxDone, sql.ErrConnDone, driver.ErrBadConn, mysql.ErrInvalidConn, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, known) {
			return errorRequestFailed, true
		}
	}
	var path *fs.PathError
	var link *os.LinkError
	var system *os.SyscallError
	var network net.Error
	if errors.As(err, &path) || errors.As(err, &link) || errors.As(err, &system) || errors.As(err, &network) ||
		databaseErrorText.MatchString(err.Error()) {
		return errorRequestFailed, true
	}
	return err.Error(), false
}
