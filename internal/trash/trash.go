// Package trash 把目录送进系统的回收站。删存档这种事，删错了还能还原才算稳妥。
package trash

import "errors"

// ErrUnavailable 表示这个东西所在的地方没有回收站（网络盘、部分 U 盘，或者这个系统还没接）。
// 调用方应当停下来告诉用户，而不是改成直接删。
var ErrUnavailable = errors.New("没有可用的回收站")

// Recycler 分两步：Available 先看放不放得进（不动任何东西），Recycle 再真的放进去。
// 删好几个目录时先把每个都查一遍再动手，免得放到一半才发现放不进。
type Recycler interface {
	Available(path string) error
	Recycle(path string) error
}

// Bin 是当前系统的回收站。
var Bin Recycler = bin{}
