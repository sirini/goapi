package utils

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/pkg/models"
)

func CheckTradeParams(c fiber.Ctx) (models.TradeCommonItem, error) {
	result := models.TradeCommonItem{}
	brand := Escape(c.FormValue("brand"))
	if utf8.RuneCountInString(brand) > 100 {
		return result, fmt.Errorf("invalid brand name, too long")
	}
	price, err := strconv.ParseUint(c.FormValue("price"), 10, 64)
	if err != nil {
		return result, fmt.Errorf("invalid price")
	}
	priceTypeValue, err := strconv.ParseUint(c.FormValue("priceType"), 10, 8)
	if err != nil {
		return result, fmt.Errorf("invalid price type")
	}
	priceType := models.TradePriceType(priceTypeValue)
	if !priceType.Valid() {
		return result, fmt.Errorf("invalid price type")
	}
	if priceType == models.TRADE_PRICE_FREE {
		price = 0
	} else if price == 0 {
		return result, fmt.Errorf("price must be greater than zero")
	}
	currency := strings.ToUpper(strings.TrimSpace(c.FormValue("currency")))
	if currency == "" {
		currency = "KRW"
	}
	if len(currency) != 3 || currency[0] < 'A' || currency[0] > 'Z' ||
		currency[1] < 'A' || currency[1] > 'Z' || currency[2] < 'A' || currency[2] > 'Z' {
		return result, fmt.Errorf("invalid currency")
	}
	productConditionValue, err := strconv.ParseUint(c.FormValue("productCondition"), 10, 8)
	if err != nil {
		return result, fmt.Errorf("invalid product condition")
	}
	productCondition := models.TradeProductCondition(productConditionValue)
	if !productCondition.Valid() {
		return result, fmt.Errorf("invalid product condition")
	}
	location := Escape(c.FormValue("location"))
	if utf8.RuneCountInString(location) > 100 {
		return result, fmt.Errorf("invalid location, too long")
	}
	shippingTypeValue, err := strconv.ParseUint(c.FormValue("shippingType"), 10, 8)
	if err != nil {
		return result, fmt.Errorf("invalid shipping type")
	}
	shippingType := models.TradeShippingType(shippingTypeValue)
	if !shippingType.Valid() {
		return result, fmt.Errorf("invalid shipping type")
	}
	if shippingType.NeedsLocation() && utf8.RuneCountInString(location) < 2 {
		return result, fmt.Errorf("location is required for meetup")
	}

	result = models.TradeCommonItem{
		Brand:            brand,
		Price:            price,
		PriceType:        priceType,
		Currency:         currency,
		ProductCondition: productCondition,
		Location:         location,
		ShippingType:     shippingType,
		Status:           models.TRADE_AVAILABLE,
	}
	return result, nil
}

// 거래 목록 필터를 읽는다. 보내지 않았거나 빈 항목은 조건으로 쓰지 않는다.
func CheckTradeFilter(c fiber.Ctx) (*models.TradeFilter, error) {
	filter := models.TradeFilter{Location: Escape(CutString(strings.TrimSpace(c.Query("location")), 100)), Sort: models.TradeSort(c.Query("sort"))}
	number := func(name string, bits int) (*uint64, error) {
		raw := c.Query(name)
		if raw == "" {
			return nil, nil
		}
		value, err := strconv.ParseUint(raw, 10, bits)
		if err != nil {
			return nil, fmt.Errorf("invalid %s", name)
		}
		return &value, nil
	}
	var err error
	if filter.MinPrice, err = number("minPrice", 63); err != nil {
		return nil, err
	}
	if filter.MaxPrice, err = number("maxPrice", 63); err != nil {
		return nil, err
	}
	status, err := number("status", 8)
	if err != nil {
		return nil, err
	}
	if status != nil {
		value := models.TradeStatus(*status)
		filter.Status = &value
	}
	condition, err := number("condition", 8)
	if err != nil {
		return nil, err
	}
	if condition != nil {
		value := models.TradeProductCondition(*condition)
		filter.Condition = &value
	}
	shipping, err := number("shipping", 8)
	if err != nil {
		return nil, err
	}
	if shipping != nil {
		value := models.TradeShippingType(*shipping)
		filter.Shipping = &value
	}
	filter.OpenOnly, _ = strconv.ParseBool(c.Query("open"))
	if filter.Sort != models.TRADE_SORT_LATEST && filter.Sort != models.TRADE_SORT_PRICE_ASC && filter.Sort != models.TRADE_SORT_PRICE_DESC {
		return nil, fmt.Errorf("invalid sort")
	}
	if !filter.Active() {
		return nil, nil
	}
	return &filter, nil
}
