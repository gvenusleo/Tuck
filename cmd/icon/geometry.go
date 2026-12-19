package main

import (
	"math"

	"golang.org/x/image/vector"
)

// pt 是画布上的一点，坐标单位为像素，原点在左上角。
type pt struct{ x, y float64 }

// poly 是一个闭合的多边形。
type poly []pt

// squircle 是以 (cx, cy) 为中心、半边长 r 的连续圆角方块（超椭圆），与 macOS
// 图标的轮廓相近。
func squircle(cx, cy, r float64) poly {
	const steps = 1440
	p := make(poly, steps)
	for i := range p {
		s, c := math.Sincos(2 * math.Pi * float64(i) / steps)
		p[i] = pt{
			cx + r*math.Copysign(math.Pow(math.Abs(c), 0.4), c),
			cy + r*math.Copysign(math.Pow(math.Abs(s), 0.4), s),
		}
	}
	return p
}

// builder 保存闭合多边形轮廓的起点与后续顶点。
type builder struct {
	start pt
	seg   []pt
}

func (b *builder) line(x, y float64) {
	b.seg = append(b.seg, pt{x, y})
}

// trace 把轮廓加进光栅器。逆时针的轮廓与顺时针相抵，可用于挖孔。
func (b builder) trace(z *vector.Rasterizer) {
	z.MoveTo(float32(b.start.x), float32(b.start.y))
	for _, p := range b.seg {
		z.LineTo(float32(p.x), float32(p.y))
	}
	z.ClosePath()
}

// scale 返回缩放并平移到目标框内的轮廓。
func (b builder) scale(sx, sy, dx, dy float64) builder {
	move := func(x, y float64) pt { return pt{x*sx + dx, y*sy + dy} }
	out := builder{start: move(b.start.x, b.start.y), seg: make([]pt, len(b.seg))}
	for i, p := range b.seg {
		out.seg[i] = move(p.x, p.y)
	}
	return out
}

// bounds 返回轮廓顶点的包围盒，用于把图形放进画布。
func (b builder) bounds() (minX, minY, maxX, maxY float64) {
	minX, minY, maxX, maxY = b.start.x, b.start.y, b.start.x, b.start.y
	for _, p := range b.seg {
		minX, minY = math.Min(minX, p.x), math.Min(minY, p.y)
		maxX, maxY = math.Max(maxX, p.x), math.Max(maxY, p.y)
	}
	return minX, minY, maxX, maxY
}
