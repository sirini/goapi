//go:build !linux || !cgo

package imageprocessor

func limitNativeMemory() {}

func releaseNativeMemory() {}
