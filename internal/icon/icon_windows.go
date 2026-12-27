//go:build windows

package icon

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32 = windows.NewLazySystemDLL("shell32.dll")
	user32  = windows.NewLazySystemDLL("user32.dll")
	gdi32   = windows.NewLazySystemDLL("gdi32.dll")

	procSHDefExtractIcon = shell32.NewProc("SHDefExtractIconW")
	procDestroyIcon      = user32.NewProc("DestroyIcon")
	procGetIconInfo      = user32.NewProc("GetIconInfo")
	procGetDC            = user32.NewProc("GetDC")
	procReleaseDC        = user32.NewProc("ReleaseDC")
	procGetObject        = gdi32.NewProc("GetObjectW")
	procGetDIBits        = gdi32.NewProc("GetDIBits")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
)

// iconInfo 对应 user32 的 ICONINFO。
type iconInfo struct {
	fIcon    uint32
	xHotspot uint32
	yHotspot uint32
	hbmMask  windows.Handle
	hbmColor windows.Handle
}

// bitmap 对应 gdi32 的 BITMAP。
type bitmap struct {
	Type       int32
	Width      int32
	Height     int32
	WidthBytes int32
	Planes     uint16
	BitsPixel  uint16
	Bits       uintptr
}

// bitmapInfoHeader 对应 gdi32 的 BITMAPINFOHEADER。
type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// bitmapInfo 是 GetDIBits 想要的 BITMAPINFO，颜色表占位即可。
type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

// monoBitmapInfo 是读 1bpp 掩码用的 BITMAPINFO，需要两个颜色表项。
type monoBitmapInfo struct {
	Header bitmapInfoHeader
	Colors [2]uint32
}

// Extract 把 exePath 里的主图标存成 dest 指向的 PNG，size 是想要的边长（像素）。
func Extract(exePath, dest string, size int) error {
	if size <= 0 {
		size = 256
	}
	ptr, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return err
	}
	var large windows.Handle
	// 返回值是 HRESULT：S_OK 成功；S_FALSE（1）表示没有正好这个尺寸、给了个就近的，也算成功。
	r, _, _ := procSHDefExtractIcon.Call(
		uintptr(unsafe.Pointer(ptr)),
		0, 0,
		uintptr(unsafe.Pointer(&large)),
		0,
		uintptr(size),
	)
	if int32(r) < 0 || large == 0 {
		return fmt.Errorf("提取 %s 的图标失败", exePath)
	}
	defer procDestroyIcon.Call(uintptr(large))

	return hiconToPNG(large, dest)
}

// hiconToPNG 把一个图标句柄的像素读出来存成 PNG。
func hiconToPNG(hIcon windows.Handle, dest string) error {
	var ii iconInfo
	if r, _, _ := procGetIconInfo.Call(uintptr(hIcon), uintptr(unsafe.Pointer(&ii))); r == 0 {
		return fmt.Errorf("读取图标信息失败")
	}
	defer procDeleteObject.Call(uintptr(ii.hbmMask))
	defer procDeleteObject.Call(uintptr(ii.hbmColor))
	if ii.hbmColor == 0 {
		return fmt.Errorf("图标是单色的，没法当缩略图用")
	}

	var bm bitmap
	if r, _, _ := procGetObject.Call(uintptr(ii.hbmColor), unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r == 0 {
		return fmt.Errorf("读取图标位图信息失败")
	}
	w, h := int(bm.Width), int(bm.Height)
	if w <= 0 || h <= 0 || w*h > 1<<22 { // 兜底：别让离谱的尺寸撑爆内存
		return fmt.Errorf("图标的尺寸不对：%dx%d", w, h)
	}

	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return fmt.Errorf("拿不到屏幕的设备上下文")
	}
	defer procReleaseDC.Call(0, hdc)

	bmi := bitmapInfo{Header: bitmapInfoHeader{
		Size:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		Width:       int32(w),
		Height:      -int32(h), // 负数：从上往下排
		Planes:      1,
		BitCount:    32,
		Compression: 0, // BI_RGB
	}}
	buf := make([]byte, w*h*4)
	if r, _, _ := procGetDIBits.Call(hdc, uintptr(ii.hbmColor), 0, uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bmi)), 0); int32(r) <= 0 {
		return fmt.Errorf("读取图标的像素失败")
	}

	hasAlpha, anyColor := false, false
	for i := 0; i < w*h; i++ {
		if buf[i*4+3] != 0 {
			hasAlpha = true
		}
		if buf[i*4] != 0 || buf[i*4+1] != 0 || buf[i*4+2] != 0 {
			anyColor = true
		}
	}
	// 有些图标的颜色位图 alpha 全是 0，透明信息实际在单色的 AND 掩码里
	// （例如 32x32、256x256 的资源）。这时用掩码生成 alpha，否则会存下一张空白图。
	if !hasAlpha && anyColor && ii.hbmMask != 0 {
		mbmi := monoBitmapInfo{Header: bitmapInfoHeader{
			Size:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			Width:       int32(w),
			Height:      -int32(h),
			Planes:      1,
			BitCount:    1,
			Compression: 0,
		}}
		stride := (w + 31) / 32 * 4
		mask := make([]byte, stride*h)
		if r, _, _ := procGetDIBits.Call(hdc, uintptr(ii.hbmMask), 0, uintptr(h), uintptr(unsafe.Pointer(&mask[0])), uintptr(unsafe.Pointer(&mbmi)), 0); int32(r) > 0 {
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					a := byte(255)
					if mask[y*stride+x/8]&(1<<uint(7-x%8)) != 0 {
						a = 0
					}
					buf[(y*w+x)*4+3] = a
				}
			}
		}
	}

	// 拿到的是 BGRA 一行行排的像素，换成 RGBA。
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	visible := false
	for i := 0; i < w*h; i++ {
		img.Pix[i*4+0] = buf[i*4+2]
		img.Pix[i*4+1] = buf[i*4+1]
		img.Pix[i*4+2] = buf[i*4+0]
		img.Pix[i*4+3] = buf[i*4+3]
		if buf[i*4+3] != 0 {
			visible = true
		}
	}
	if !visible {
		return fmt.Errorf("图标没有可见像素")
	}

	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		os.Remove(dest)
		return err
	}
	return f.Close()
}
