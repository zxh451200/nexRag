// Command fakecodec 是测试用的假外部解码器：忽略 stdin 的 JBIG2/JPX 原始流，
// 输出一张固定的 400×400 PNG，用于验证 NEXRAG_JBIG2_DECODER / NEXRAG_JPX_DECODER 钩子。
package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
)

func main() {
	img := image.NewGray(image.Rect(0, 0, 400, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 400; x++ {
			v := uint8(255)
			if (x/20+y/20)%2 == 0 {
				v = 30
			}
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	_ = png.Encode(os.Stdout, img)
}
