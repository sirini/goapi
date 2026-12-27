package repositories

// 적은 글로도 뒤에서 세는 쪽을 시험할 수 있게 기준을 바꾸고 이전 값을 돌려준다.
func SetFarPageOffset(offset uint) uint {
	previous := farPageOffset
	farPageOffset = offset
	return previous
}
