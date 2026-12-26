package summary

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestParseRealFiles 把一个目录下的文件挨个读成摘要并打印，调规则时用来看效果：
//
//	SAVEHUB_REAL_SUMMARY=<存档目录> go test ./internal/summary -run RealFiles -v
//
// 只读。结果取决于目录里有什么文件，所以不做断言。
func TestParseRealFiles(t *testing.T) {
	root := os.Getenv("SAVEHUB_REAL_SUMMARY")
	if root == "" {
		t.Skip("set SAVEHUB_REAL_SUMMARY=<dir> to summarize the files there")
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		res := Parse(data, false)
		head := fmt.Sprintf("%s (%d 字节) → 格式 %q %s", filepath.Base(path), len(data), res.Format, res.Note)
		if res.Root == nil {
			t.Log(head)
			return nil
		}
		t.Log(head + "\n" + outline(*res.Root, 0))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

const (
	outlineDepth    = 4  // 打印到第几层
	outlineChildren = 12 // 每层最多打印几项
)

// outline 把摘要树压成缩进的几行文字，只看开头和前几层。
func outline(n Node, depth int) string {
	var b strings.Builder
	pad := strings.Repeat("  ", depth)
	name := n.Name
	if name == "" {
		name = "·"
	}
	if n.Kind == Scalar || n.Kind == Text {
		v := firstLine(n.Value)
		if v != n.Value {
			v += " …"
		}
		fmt.Fprintf(&b, "%s%s: %s\n", pad, name, v)
		return b.String()
	}
	head := fmt.Sprintf("%s%s %s", pad, name, kindLabel(n.Kind))
	if n.Value != "" {
		head += " " + n.Value
	}
	fmt.Fprintf(&b, "%s（共 %d 项，列出 %d）", head, n.Count, len(n.Children))
	if n.Preview != "" {
		fmt.Fprintf(&b, "  预览：%s", n.Preview)
	}
	b.WriteByte('\n')
	if depth >= outlineDepth {
		return b.String()
	}
	for i, c := range n.Children {
		if i >= outlineChildren {
			fmt.Fprintf(&b, "%s  …\n", pad)
			break
		}
		b.WriteString(outline(c, depth+1))
	}
	return b.String()
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
