//go:build windows

package scan

import "testing"

// 这台机器上有哪些盘说不准，只核对形状：至少得有系统盘，每个都是「盘符 + :\」，不重复。
func TestFixedDriveRootsLookLikeDriveRoots(t *testing.T) {
	roots := fixedDriveRoots()
	if len(roots) == 0 {
		t.Fatal("no fixed drives found")
	}
	seen := map[string]bool{}
	for _, root := range roots {
		if len(root) != 3 || root[1] != ':' || root[2] != '\\' || root[0] < 'A' || root[0] > 'Z' {
			t.Errorf("root %q does not look like a drive root", root)
		}
		if seen[root] {
			t.Errorf("root %q is listed twice", root)
		}
		seen[root] = true
	}
}
