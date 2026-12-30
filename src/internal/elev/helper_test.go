package elev

import (
	"bytes"
	"image"
	"image/png"
)

// makeSolidTile 测试辅助：256x256 等值 terrain-rgb PNG
func makeSolidTile(r, g, b uint8) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for i := range img.Pix {
		img.Pix[i] = []byte{r, g, b, 255}[i%4]
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}
