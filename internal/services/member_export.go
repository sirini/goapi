package services

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

var memberColumns = []any{"번호", "아이디(메일)", "이름", "레벨", "포인트", "가입한 때", "마지막 로그인", "이용 막힘", "소식 받기"}

// 엑셀이 여는 데 필요한 최소한의 파일
var workbookParts = [][2]string{
	{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`},
	{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
	{"xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="회원" sheetId="1" r:id="rId1"/></sheets></workbook>`},
	{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
}

// WriteMemberWorkbook은 회원 목록을 엑셀 파일로 쓴다.
// 글자를 수식이 아닌 글자 칸으로 적으므로 이름이 =로 시작해도 엑셀이 계산하지 않는다.
func WriteMemberWorkbook(out io.Writer, repo repositories.SiteRepository) error {
	archive := zip.NewWriter(out)
	for _, part := range workbookParts {
		file, err := archive.Create(part[0])
		if err != nil {
			return err
		}
		if _, err := io.WriteString(file, xml.Header+part[1]); err != nil {
			return err
		}
	}
	file, err := archive.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return err
	}
	sheet := bufio.NewWriter(file)
	sheet.WriteString(xml.Header + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><cols><col min="1" max="1" width="9" customWidth="1"/><col min="2" max="3" width="28" customWidth="1"/><col min="6" max="7" width="18" customWidth="1"/></cols><sheetData>`)
	if err := writeSheetRow(sheet, memberColumns...); err != nil {
		return err
	}
	if err := repo.EachMember(func(row models.MemberRow) error {
		return writeSheetRow(sheet, row.Uid, utils.Unescape(row.Id), utils.Unescape(row.Name), row.Level, row.Point,
			sheetTime(row.Signup), sheetTime(row.Signin), yes(row.Blocked), yes(row.Newsletter))
	}); err != nil {
		return err
	}
	sheet.WriteString("</sheetData></worksheet>")
	if err := sheet.Flush(); err != nil {
		return err
	}
	return archive.Close()
}

func writeSheetRow(sheet *bufio.Writer, cells ...any) error {
	sheet.WriteString("<row>")
	for _, cell := range cells {
		if number, ok := cell.(uint); ok {
			fmt.Fprintf(sheet, "<c><v>%d</v></c>", number)
			continue
		}
		sheet.WriteString(`<c t="inlineStr"><is><t xml:space="preserve">`)
		if err := xml.EscapeText(sheet, []byte(strings.ToValidUTF8(fmt.Sprint(cell), ""))); err != nil {
			return err
		}
		sheet.WriteString("</t></is></c>")
	}
	_, err := sheet.WriteString("</row>")
	return err
}

func sheetTime(millis int64) string {
	if millis < 1 {
		return ""
	}
	return time.UnixMilli(millis).In(time.FixedZone("KST", 9*60*60)).Format("2006-01-02 15:04")
}

func yes(value bool) string {
	if value {
		return "예"
	}
	return ""
}
