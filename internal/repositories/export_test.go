package repositories

import "time"

// 적은 글로도 뒤에서 세는 쪽을 시험할 수 있게 기준을 바꾸고 이전 값을 돌려준다.
func SetFarPageOffset(offset uint) uint {
	previous := farPageOffset
	farPageOffset = offset
	return previous
}

// 찾는 데 기다리는 시간을 바꾸고 이전 값을 돌려준다.
func SetSearchFindPatience(patience time.Duration) time.Duration {
	previous := searchFindPatience
	searchFindPatience = patience
	return previous
}

// 개수를 끝까지 세는 데 기다리는 시간을 바꾸고 이전 값을 돌려준다.
func SetSearchCountPatience(patience time.Duration) time.Duration {
	previous := searchCountPatience
	searchCountPatience = patience
	return previous
}
