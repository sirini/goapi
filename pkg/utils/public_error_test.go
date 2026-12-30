package utils

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/pkg/models"
)

func TestResponsesNeverCarryInternalErrors(t *testing.T) {
	foreignKey := &mysql.MySQLError{Number: 1452, SQLState: [5]byte{'2', '3', '0', '0', '0'},
		Message: "Cannot add or update a child row: a foreign key constraint fails (`keeb`.`nubo_post`, CONSTRAINT `fk_pc` FOREIGN KEY (`category_uid`))"}
	_, number := strconv.ParseUint("", 10, 32)
	_, file := os.Open("/secret/folder/file.webp")
	for _, item := range []struct {
		err    error
		want   string
		logged bool
	}{
		{foreignKey, errorRequestFailed, true},
		{fmt.Errorf("archive account: %w", foreignKey), errorRequestFailed, true},
		{errors.New("saved: " + foreignKey.Error()), errorRequestFailed, true},
		{errors.Join(errors.New("first"), foreignKey), errorRequestFailed, true},
		{&mysql.MySQLError{Number: 1062, Message: "Duplicate entry 'me@example.com' for key 'user.id'"}, errorDuplicated, false},
		{&mysql.MySQLError{Number: 1406, Message: "Data too long for column 'title'"}, errorTooLong, false},
		{sql.ErrNoRows, errorNotFound, false},
		{sql.ErrTxDone, errorRequestFailed, true},
		{number, errorInvalidValue, false},
		{file, errorRequestFailed, true},
		{&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("10.0.0.3 refused")}, errorRequestFailed, true},
		{context.DeadlineExceeded, errorRequestFailed, true},
		{errors.New("not enough point"), "not enough point", false},
		{fmt.Errorf("you have no permission to write a new post"), "you have no permission to write a new post", false},
	} {
		if text, unexpected := describeError(item.err); text != item.want || unexpected != item.logged {
			t.Errorf("%v → %q, %v", item.err, text, unexpected)
		}
	}

	app := fiber.New()
	app.Get("/", func(c fiber.Ctx) error { return Fail(c, foreignKey, models.CODE_FAILED_OPERATION) })
	response, err := app.Test(httptest.NewRequest("GET", "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != 200 || !strings.Contains(string(body), errorRequestFailed) || strings.Contains(string(body), "nubo_post") {
		t.Errorf("%d %s", response.StatusCode, body)
	}
}
