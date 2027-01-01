//go:build !windows

package trash

import "fmt"

// Windows 以外还没接系统的废纸篓。宁可拒绝也不改成直接删：等 Mac 版做了再接。
type bin struct{}

func (bin) Available(path string) error {
	return fmt.Errorf("%w：这个系统还没有接回收站", ErrUnavailable)
}

func (bin) Recycle(path string) error {
	return bin{}.Available(path)
}
