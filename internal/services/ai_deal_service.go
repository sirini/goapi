package services

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// 구매 게시판에 글을 쓸 수 있는 회원이 넣은 주소 두 개만 한 번 읽어 AI에게 줄 자료를 만든다.
// 페이지를 읽지 못해도 회원이 붙여 넣은 글이나 화면 캡처가 있으면 계속한다.
func (s *NuboAiService) readDealSources(ctx context.Context, userUid uint, req *models.AiAssistRequest) (models.AiDealResult, error) {
	found := models.AiDealResult{}
	if req.Deal == nil || req.BoardUid < 1 || s.repos.Board.GetBoardConfig(req.BoardUid).Type != models.BOARD_DEAL ||
		!s.repos.Auth.CheckPermissionForAction(userUid, models.USER_ACTION_WRITE_POST) {
		return found, ErrAiInvalidRequest
	}
	input := *req.Deal
	req.Deal = &input
	if utils.CheckAiImage(input.Image) != nil {
		return found, ErrAiInvalidRequest
	}
	if !s.dealLimiter.Reserve(strconv.FormatUint(uint64(userUid), 10), s.nowFn()) {
		return found, ErrAiTooManyRequests
	}

	var shop, official models.LinkPage
	var shopErr, officialErr error
	wait := sync.WaitGroup{}
	load := func(address string, page *models.LinkPage, err *error) {
		if strings.TrimSpace(address) != "" {
			wait.Go(func() { *page, *err = s.loadPage(ctx, address) })
		}
	}
	load(input.Url, &shop, &shopErr)
	load(input.OfficialUrl, &official, &officialErr)
	wait.Wait()

	found.Url, found.OfficialUrl = shop.Preview.Url, official.Preview.Url
	found.Affiliate = shop.Preview.Affiliate
	found.ShopRead = input.Url != "" && shopErr == nil
	found.OfficialRead = input.OfficialUrl != "" && officialErr == nil
	// 공식 페이지의 소개 이미지를 먼저 쓰고, 없으면 판매 페이지의 대표 이미지를 쓴다.
	if found.PreviewImage = official.Preview.Image; found.PreviewImage == "" {
		found.PreviewImage = shop.Preview.Image
	}
	found.Price, found.OriginalPrice = models.AiPrice(shop.Preview.Price), models.AiPrice(shop.Preview.OriginalPrice)
	found.Currency, found.Shop = shop.Preview.Currency, shop.Preview.SiteName
	input.ShopPage, input.OfficialPage = utils.DescribeLinkPage(shop), utils.DescribeLinkPage(official)
	if input.ShopPage == "" && input.OfficialPage == "" && strings.TrimSpace(input.Note) == "" && input.Image == "" {
		return found, ErrAiNoProductInfo
	}
	return found, nil
}

// AI의 답을 다듬고, 비어 있는 값은 서버가 페이지에서 직접 읽은 값으로 채운다.
func fillDealResult(result *models.AiDealResult, found models.AiDealResult, input models.AiDealInput, now time.Time) {
	utils.TidyAiDeal(result, input, now)
	if result.Price <= 0 && found.Price > 0 {
		result.Price, result.OriginalPrice, result.Currency = found.Price, found.OriginalPrice, found.Currency
	}
	if result.Shop == "" {
		result.Shop = found.Shop
	}
	result.Url, result.OfficialUrl, result.PreviewImage = found.Url, found.OfficialUrl, found.PreviewImage
	result.Affiliate, result.ShopRead, result.OfficialRead = found.Affiliate, found.ShopRead, found.OfficialRead
}
