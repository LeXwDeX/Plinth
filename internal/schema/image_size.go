package schema

import (
	"fmt"
	"math"
)

// Check reports whether a custom width×height output size is within the
// constraint. Input normalization and the canvas output-size rule (#272) use
// the same check, so a size the canvas rule picks is never refused later.
func (c ImageSizeConstraint) Check(width, height int64) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("尺寸必须为正整数宽x高")
	}
	if c.Multiple > 0 && (width%c.Multiple != 0 || height%c.Multiple != 0) {
		return fmt.Errorf("宽高必须为 %d 的倍数", c.Multiple)
	}
	if c.MaxEdge > 0 && (width > c.MaxEdge || height > c.MaxEdge) {
		return fmt.Errorf("边长不能超过 %d", c.MaxEdge)
	}
	if width*height < c.MinPixels || width*height > c.MaxPixels {
		return fmt.Errorf("总像素必须在 %d 到 %d 之间", c.MinPixels, c.MaxPixels)
	}
	if float64(width)/float64(height) > c.MaxRatio || float64(height)/float64(width) > c.MaxRatio {
		return fmt.Errorf("长短边比例不能超过 %g", c.MaxRatio)
	}
	return nil
}

// Covering is the output size a picture of width×height is asked for when the
// answer has to fit back onto it (mask_composite, #1107): its own size when
// legal, else the smallest legal size not below it that has its shape. The
// shape is the same when shrinking the size to the picture's longer edge rounds
// to exactly the picture: 2064×1376 covers 2048×1365. The composition accepts
// this size only, and the web client computes the same one (coveringSize in
// src/lib/workspace/canvas-size.ts).
func (c ImageSizeConstraint) Covering(width, height int64) (int64, int64, bool) {
	if width <= 0 || height <= 0 {
		return 0, 0, false
	}
	if c.Check(width, height) == nil {
		return width, height, true
	}
	long, short := float64(max(width, height)), float64(min(width, height))
	step := max(c.Multiple, 1)
	limit := c.MaxEdge
	if limit <= 0 {
		limit = int64(math.Ceil(math.Sqrt(float64(c.MaxPixels) * long / short)))
	}
	for edge := (max(width, height) + step - 1) / step * step; edge <= limit; edge += step {
		other := int64(math.Round(float64(edge)*short/long/float64(step))) * step
		if math.Round(float64(other)*long/float64(edge)) != short {
			continue
		}
		size := [2]int64{edge, other}
		if height > width {
			size = [2]int64{other, edge}
		}
		if c.Check(size[0], size[1]) == nil {
			return size[0], size[1], true
		}
	}
	return 0, 0, false
}
