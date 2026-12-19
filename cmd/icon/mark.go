package main

import "math"

// markPaths 是 Tuck 的瑞士极简斜切 T：由顶部横梁与下方斜切竖柱两段闭合轮廓组成，
// 坐标基于 1024 画布，并向下做 10 像素的光学居中微调。
func markPaths() []builder {
	const (
		cx        = 512.0
		barW      = 508.0
		barH      = 136.0
		stemW     = 136.0
		totalH    = 508.0
		cutDrop   = 136.0
		opticalDY = 10.0
	)

	yTop := 512.0 - totalH/2 + opticalDY
	yBarBot := yTop + barH
	yBot := yTop + totalH

	xBarL := cx - barW/2
	xBarR := cx + barW/2
	xStemL := cx - stemW/2
	xStemR := cx + stemW/2

	bar := builder{start: pt{xBarL, yTop}}
	bar.line(xBarR, yTop)
	bar.line(xBarR, yBarBot)
	bar.line(xBarL, yBarBot)

	stem := builder{start: pt{xStemR, yBarBot}}
	stem.line(xStemR, yBot)
	stem.line(xStemL, yBot)
	stem.line(xStemL, yBarBot+cutDrop)

	return []builder{bar, stem}
}

// markBounds 返回组合图形的总包围盒。
func markBounds(parts []builder) (minX, minY, maxX, maxY float64) {
	minX, minY, maxX, maxY = parts[0].bounds()
	for _, p := range parts[1:] {
		x0, y0, x1, y1 := p.bounds()
		minX = math.Min(minX, x0)
		minY = math.Min(minY, y0)
		maxX = math.Max(maxX, x1)
		maxY = math.Max(maxY, y1)
	}
	return minX, minY, maxX, maxY
}
