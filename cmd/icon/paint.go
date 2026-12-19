package main

import (
	"image"
	"image/color"
	"image/draw"

	"golang.org/x/image/vector"
)

// size 是画布边长，也是输出图片的像素数。
const size = 1024

// canvas 是一张画布，连同往上填形状用的光栅器。
type canvas struct {
	img *image.RGBA
	z   *vector.Rasterizer
}

func newCanvas() *canvas {
	return &canvas{
		img: image.NewRGBA(image.Rect(0, 0, size, size)),
		z:   vector.NewRasterizer(size, size),
	}
}

// fill 用 src 填充一个或多个轮廓。
func (c *canvas) fill(src image.Image, parts ...builder) {
	c.z.Reset(size, size)
	for _, b := range parts {
		b.trace(c.z)
	}
	c.z.Draw(c.img, c.img.Bounds(), src, image.Point{})
}

// mask 把轮廓画成覆盖率遮罩。
func (c *canvas) mask(b builder) *image.Alpha {
	m := image.NewAlpha(c.img.Bounds())
	c.z.Reset(size, size)
	b.trace(c.z)
	c.z.Draw(m, m.Bounds(), image.NewUniform(color.Alpha{255}), image.Point{})
	return m
}

// shade 画轮廓平移 (dx, dy) 后投下的软影，模糊半径为 r。
func (c *canvas) shade(col color.NRGBA, dx, dy float64, r int, b builder) {
	m := c.mask(b.scale(1, 1, dx, dy))
	blur(m, r)
	for i, v := range m.Pix {
		m.Pix[i] = uint8(int(v) * int(col.A) / 255)
	}
	src := image.NewUniform(color.RGBA{col.R, col.G, col.B, 255})
	draw.DrawMask(c.img, c.img.Bounds(), src, image.Point{}, m, image.Point{}, draw.Over)
}

// blur 用三遍盒式模糊近似半径为 r 的高斯模糊。
func blur(a *image.Alpha, r int) {
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	src, tmp := make([]float32, w*h), make([]float32, w*h)
	for i, v := range a.Pix {
		src[i] = float32(v)
	}
	for range 3 {
		box(tmp, src, w, r, 1, h, w) // 横向
		box(src, tmp, h, r, w, w, 1) // 纵向
	}
	for i, v := range src {
		a.Pix[i] = uint8(v + 0.5)
	}
}

// box 对 lines 条线各做一遍宽 2r+1 的均值：每条线有 n 个样本，样本间隔 stride，
// 线与线间隔 lineStride；越界取边缘的值。
func box(dst, src []float32, n, r, stride, lines, lineStride int) {
	width := float32(2*r + 1)
	for l := range lines {
		base := l * lineStride
		at := func(i int) float32 { return src[base+min(max(i, 0), n-1)*stride] }
		var sum float32
		for i := -r; i <= r; i++ {
			sum += at(i)
		}
		for i := range n {
			dst[base+i*stride] = sum / width
			sum += at(i+r+1) - at(i-r)
		}
	}
}

// plate 画纯白底板配中性双层软影，无内描边。底板 824 见方，四周各留 100 像素，
// 是 macOS 图标的规格。
func (c *canvas) plate(fill color.RGBA) {
	body := squirclePath(size/2, size/2, 412)
	c.shade(color.NRGBA{0, 0, 0, 18}, 0, 4, 4, body)
	c.shade(color.NRGBA{0, 0, 0, 30}, 0, 14, 16, body)
	c.fill(image.NewUniform(fill), body)
}

// mark 用纯平单色画瑞士极简 45° 斜切 T，不加图形外阴影。
func (c *canvas) mark(fill color.RGBA) {
	c.fill(image.NewUniform(fill), markPaths()...)
}

// squirclePath 把超椭圆轮廓转成可填充的路径。
func squirclePath(cx, cy, r float64) builder {
	p := squircle(cx, cy, r)
	b := builder{start: p[0]}
	for _, v := range p[1:] {
		b.line(v.x, v.y)
	}
	return b
}
