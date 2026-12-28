//go:build linux && cgo

package imageprocessor

/*
#include <malloc.h>

static void limitArenas(void) {
#ifdef __GLIBC__
	mallopt(M_ARENA_MAX, 2);
#endif
}

static void releaseFreed(void) {
#ifdef __GLIBC__
	malloc_trim(0);
#endif
}
*/
import "C"

// 사진 한 장을 푸는 데 수십 MB가 든다. glibc는 스레드마다 따로 메모리를 잡고 다 쓴 뒤에도 돌려주지 않아,
// 그대로 두면 사진을 몇 장 다룬 뒤로 서버가 줄곧 수백 MB를 붙들고 있다.
func limitNativeMemory() { C.limitArenas() }

func releaseNativeMemory() { C.releaseFreed() }
