package summary

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// jsonPartialMin 是半截 JSON 至少要读到这么多字节才算数：免得把开头碰巧是 { 的别的东西当成 JSON。
const jsonPartialMin = 64

// parseJSON 把 data 当 JSON 读成树，返回树和说明。保留键的先后顺序——存档里靠前的字段多半是主要的，
// 而 encoding/json 直接解到 map 会把顺序打乱，所以逐个令牌地读。
//
// 读到一半出错（文件坏了一处，或者只是读了开头）不算失败：把读完的部分给出来，说明里记一笔。
func parseJSON(data []byte) (Node, string, bool) {
	data = bytes.TrimPrefix(data, utf8BOM)
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // 数字原样留着，别变成浮点数丢精度
	budget := MaxNodes
	root, err := readJSON(dec, 0, &budget)
	if err == nil {
		// 一个 JSON 文本就是一个值，后面只能剩空白。
		if _, err := dec.Token(); err != io.EOF {
			return Node{}, "", false
		}
		return root, "", true
	}
	// 半截的：要是读到了像样的一截，就给。
	if dec.InputOffset() < jsonPartialMin || root.Kind == "" || root.Count < 3 {
		return Node{}, "", false
	}
	return root, "文件后面有认不出的内容，摘要可能不完整", true
}

// readJSON 读下一个值。depth 是它在树里的深度，budget 是整棵树还能建多少个容器节点。
// 出错时把已经读到的部分连同错一起返回。
func readJSON(dec *json.Decoder, depth int, budget *int) (Node, error) {
	tok, err := dec.Token()
	if err != nil {
		return Node{}, err
	}
	switch t := tok.(type) {
	case json.Delim:
		if t != '{' && t != '[' {
			return Node{}, fmt.Errorf("多出来的 %v", t)
		}
		kind := Object
		if t == '[' {
			kind = List
		}
		n := Node{Kind: kind}
		if depth >= MaxDepth || *budget <= 0 {
			n.Value = "…" // 太深了，只占一行
			if err := skipJSONContainer(dec); err != nil {
				return Node{}, err
			}
			return n, nil
		}
		*budget--
		for dec.More() {
			name := ""
			if kind == Object {
				keyTok, err := dec.Token()
				if err != nil {
					return n, err
				}
				name, _ = keyTok.(string)
			}
			if len(n.Children) >= MaxChildren || *budget <= 0 {
				// 列不出来的也要读过去，不然位置就乱了。
				if err := skipJSONValue(dec); err != nil {
					return n, err
				}
				n.Count++
			} else {
				child, err := readJSON(dec, depth+1, budget)
				if child.Kind != "" { // 读了一半的也留下，能看几项是几项
					child.Name = name
					n.Children = append(n.Children, child)
					n.Count++
				}
				if err != nil {
					return n, err
				}
			}
		}
		if _, err := dec.Token(); err != nil { // } 或 ]
			return n, err
		}
		n.More = n.Count - len(n.Children)
		finishPreview(&n)
		return n, nil
	case string:
		return Node{Kind: Text, Value: clip(t)}, nil
	case json.Number:
		return Node{Kind: Scalar, Value: t.String()}, nil
	case bool:
		return Node{Kind: Scalar, Value: strconv.FormatBool(t)}, nil
	case nil:
		return Node{Kind: Scalar, Value: "null"}, nil
	}
	return Node{}, fmt.Errorf("认不出的值 %v", tok)
}

// skipJSONValue 跳过下一个值。
func skipJSONValue(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); ok && (d == '{' || d == '[') {
		return skipJSONContainer(dec)
	}
	return nil
}

// skipJSONContainer 在开头的 { 或 [ 已经读掉之后，把整个容器读过去。
func skipJSONContainer(dec *json.Decoder) error {
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		switch tok {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
	}
	return nil
}

// jsonFields 单独扫一遍 JSON 顶层的所有字段：展示的树只留前 MaxChildren 个，挑概况得看全。
// 只收字段名、标量值（截短）和容器的项数，不建树；读不动的地方就停，返回已经读到的。
func jsonFields(data []byte) []fieldInfo {
	data = bytes.TrimPrefix(data, utf8BOM)
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil
	}
	var fields []fieldInfo
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return fields
		}
		name, ok := keyTok.(string)
		if !ok {
			return fields
		}
		f, err := nextFieldInfo(dec, name)
		if err != nil {
			return fields
		}
		fields = append(fields, f)
	}
	return fields
}

// nextFieldInfo 读一个顶层字段的类型和值（容器只数项数）。
func nextFieldInfo(dec *json.Decoder, name string) (fieldInfo, error) {
	tok, err := dec.Token()
	if err != nil {
		return fieldInfo{}, err
	}
	f := fieldInfo{Name: name}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			f.Kind = Object
			f.Count, err = countObject(dec)
		case '[':
			f.Kind = List
			f.Count, err = countArray(dec)
		default:
			err = fmt.Errorf("多出来的 %v", t)
		}
	case string:
		f.Kind = Text
		f.Value = clip(t)
	case json.Number:
		f.Kind = Scalar
		f.Value = t.String()
	case bool:
		f.Kind = Scalar
		f.Value = strconv.FormatBool(t)
	case nil:
		f.Kind = Scalar
		f.Value = "null"
	default:
		err = fmt.Errorf("认不出的值 %v", tok)
	}
	return f, err
}

// countObject 在开头的 { 已经读掉之后，数一数有多少个键并把内容跳过去。
func countObject(dec *json.Decoder) (int, error) {
	n := 0
	for dec.More() {
		if _, err := dec.Token(); err != nil {
			return n, err
		}
		if err := skipJSONValue(dec); err != nil {
			return n, err
		}
		n++
	}
	_, err := dec.Token() // }
	return n, err
}

// countArray 在开头的 [ 已经读掉之后，数一数有多少项并把内容跳过去。
func countArray(dec *json.Decoder) (int, error) {
	n := 0
	for dec.More() {
		if err := skipJSONValue(dec); err != nil {
			return n, err
		}
		n++
	}
	_, err := dec.Token() // ]
	return n, err
}
