// Package elev 从 terrain-rgb（mapbox 编码）DEM 瓦片采样高程。
package elev

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"sync"
)

// DecodeRGB 解码 terrain-rgb 像素为高程（米）。
func DecodeRGB(r, g, b uint8) float64 {
	return -10000 + (float64(r)*65536+float64(g)*256+float64(b))*0.1
}

// 采样参数：z13、256px 瓦片
const zoom = 13
const tileSize = 256

// TileFetcher 取一张 DEM 瓦片的 PNG 数据（z/x/y 为 XYZ 坐标）；无瓦片返回 nil, nil。
type TileFetcher func(z, x, y int) ([]byte, error)

// Sampler 采样器，内置瓦片 LRU 缓存。
type Sampler struct {
	fetch TileFetcher
	mu    sync.Mutex
	cache map[int64]*tileEntry
	order []int64 // LRU，尾部最新
	cap   int
}

type tileEntry struct {
	img *image.RGBA
}

func NewSampler(fetch TileFetcher) *Sampler {
	return &Sampler{fetch: fetch, cache: map[int64]*tileEntry{}, cap: 64}
}

func tileKey(x, y int) int64 { return int64(x)<<32 | int64(uint32(y)) }

func (s *Sampler) tile(x, y int) (*image.RGBA, error) {
	k := tileKey(x, y)
	s.mu.Lock()
	if e, ok := s.cache[k]; ok {
		// 提升到最新
		for i, kk := range s.order {
			if kk == k {
				s.order = append(s.order[:i], s.order[i+1:]...)
				break
			}
		}
		s.order = append(s.order, k)
		s.mu.Unlock()
		return e.img, nil
	}
	s.mu.Unlock()

	data, err := s.fetch(zoom, x, y)
	if err != nil {
		return nil, err
	}
	var img *image.RGBA
	if data != nil {
		decoded, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		img = image.NewRGBA(decoded.Bounds())
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				img.Set(x, y, decoded.At(x, y))
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.order) >= s.cap {
		delete(s.cache, s.order[0])
		s.order = s.order[1:]
	}
	s.cache[k] = &tileEntry{img: img}
	s.order = append(s.order, k)
	return img, nil
}

// Sample 返回 (lon,lat) 的高程（双线性插值）；瓦片缺失返回 ok=false。
func (s *Sampler) Sample(lon, lat float64) (float64, bool, error) {
	// Web Mercator 全球像素坐标（z13）
	n := float64(uint64(1) << zoom)
	px := (lon + 180) / 360 * n * tileSize
	sin := math.Sin(lat * math.Pi / 180)
	py := (0.5 - math.Log((1+sin)/(1-sin))/(4*math.Pi)) * n * tileSize

	tx, ty := int(px/tileSize), int(py/tileSize)
	fx, fy := px/tileSize-float64(tx), py/tileSize-float64(ty)
	img, err := s.tile(tx, ty)
	if err != nil || img == nil {
		return 0, false, err
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	// 双线性插值（边界像素钳位）
	x0 := int(fx * float64(w))
	y0 := int(fy * float64(h))
	x1 := min(x0+1, w-1)
	y1 := min(y0+1, h-1)
	dx := fx*float64(w) - float64(x0)
	dy := fy*float64(h) - float64(y0)

	at := func(x, y int) float64 {
		r, g, b, _ := img.At(x, y).RGBA()
		return DecodeRGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
	}
	h00, h10, h01, h11 := at(x0, y0), at(x1, y0), at(x0, y1), at(x1, y1)
	hi := h00*(1-dx)*(1-dy) + h10*dx*(1-dy) + h01*(1-dx)*dy + h11*dx*dy
	return hi, true, nil
}
