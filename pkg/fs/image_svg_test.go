package fs

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSvgSize(t *testing.T) {
	// size returns the size of an SVG document.
	size := func(svg string) (float64, float64, bool) {
		return SvgSize(strings.NewReader(svg))
	}

	t.Run("Pixels", func(t *testing.T) {
		w, h, ok := size(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="400" height="300px"/>`)
		require.True(t, ok)
		assert.Equal(t, 400.0, w)
		assert.Equal(t, 300.0, h)
	})
	t.Run("Units", func(t *testing.T) {
		w, h, ok := size(`<svg width='72pt' height="1in"></svg>`)
		require.True(t, ok)
		assert.Equal(t, 96.0, w)
		assert.Equal(t, 96.0, h)
	})
	t.Run("Exponent", func(t *testing.T) {
		w, _, ok := size(`<svg width="1e5" height="10"/>`)
		require.True(t, ok)
		assert.Equal(t, 100000.0, w)
	})
	t.Run("ViewBox", func(t *testing.T) {
		w, h, ok := size(`<svg viewBox="0,0 20000 10000"/>`)
		require.True(t, ok)
		assert.Equal(t, 20000.0, w)
		assert.Equal(t, 10000.0, h)
	})
	t.Run("RelativeWithViewBox", func(t *testing.T) {
		w, _, ok := size(`<svg width="100%" height="100%" viewBox="0 0 640 480"/>`)
		require.True(t, ok)
		assert.Equal(t, 640.0, w)
	})
	t.Run("Prefixed", func(t *testing.T) {
		w, _, ok := size(`<svg:svg xmlns:svg="http://www.w3.org/2000/svg" width="50" height="60"/>`)
		require.True(t, ok)
		assert.Equal(t, 50.0, w)
	})
	t.Run("CommentBeforeRoot", func(t *testing.T) {
		w, _, ok := size(`<!-- <svg width="1" height="1"> --><svg width="30000" height="30000"/>`)
		require.True(t, ok)
		assert.Equal(t, 30000.0, w)
	})
	t.Run("Entities", func(t *testing.T) {
		_, _, ok := size(`<!DOCTYPE svg [<!ENTITY w "30000">]><svg width="&w;" height="10"/>`)
		assert.False(t, ok)
	})
	t.Run("FontRelative", func(t *testing.T) {
		_, _, ok := size(`<svg width="1000em" height="10"/>`)
		assert.False(t, ok)
	})
	t.Run("DuplicateAttribute", func(t *testing.T) {
		_, _, ok := size(`<svg width="10" width="30000" height="10"/>`)
		assert.False(t, ok)
	})
	t.Run("NoSize", func(t *testing.T) {
		_, _, ok := size(`<svg xmlns="http://www.w3.org/2000/svg"/>`)
		assert.False(t, ok)
	})
	t.Run("ProcessingInstructionBeforeRoot", func(t *testing.T) {
		w, _, ok := size(`<?pi <svg width="1" height="1"?><svg xmlns="http://www.w3.org/2000/svg" width="30000" height="30000"/>`)
		require.True(t, ok)
		assert.Equal(t, 30000.0, w)
	})
	t.Run("DoctypeSystemLiteral", func(t *testing.T) {
		w, _, ok := size(`<!DOCTYPE svg SYSTEM "<svg width='1' height='1'>"><svg xmlns="http://www.w3.org/2000/svg" width="30000" height="30000"/>`)
		require.True(t, ok)
		assert.Equal(t, 30000.0, w)
	})
	t.Run("GreaterThanInValue", func(t *testing.T) {
		w, _, ok := size(`<svg viewBox="0 0 10 10" data-x="a>b" width="30000" height="30000"/>`)
		require.True(t, ok)
		assert.Equal(t, 30000.0, w)
	})
	t.Run("HexFloat", func(t *testing.T) {
		_, _, ok := size(`<svg width="0x1p4" height="10" viewBox="0 0 30000 30000"/>`)
		assert.False(t, ok)
	})
	t.Run("TrailingDot", func(t *testing.T) {
		_, _, ok := size(`<svg width="5." height="5." viewBox="0 0 400 300"/>`)
		assert.False(t, ok)
	})
	t.Run("Underscore", func(t *testing.T) {
		_, _, ok := size(`<svg width="1_6" height="1_6" viewBox="0 0 30000 30000"/>`)
		assert.False(t, ok)
	})
	t.Run("CharacterReference", func(t *testing.T) {
		w, _, ok := size(`<svg width="3&#48;000" height="10"/>`)
		require.True(t, ok)
		assert.Equal(t, 30000.0, w)
	})
	t.Run("UndefinedEntity", func(t *testing.T) {
		_, _, ok := size(`<svg width="&w;" height="10"/>`)
		assert.False(t, ok)
	})
	t.Run("NotSvg", func(t *testing.T) {
		_, _, ok := size(`<html width="10" height="10"/>`)
		assert.False(t, ok)
	})
	t.Run("Compressed", func(t *testing.T) {
		var b bytes.Buffer
		zw := gzip.NewWriter(&b)
		_, _ = zw.Write([]byte(`<svg width="10" height="10"/>`))
		_ = zw.Close()
		_, _, ok := SvgSize(&b)
		assert.False(t, ok)
	})
}

func TestSvgLength(t *testing.T) {
	for in, want := range map[string]float64{"10": 10, " 10px ": 10, "1.5in": 144, "25.4mm": 96, "2.54cm": 96, "1pc": 16} {
		v, ok := svgLength(in)
		require.True(t, ok, in)
		assert.InDelta(t, want, v, 1e-9, in)
	}
	for _, in := range []string{"", "px", "50%", "-10", "0", "10em", "abc", "0x10", "1_0", "Inf", "NaN", "5."} {
		_, ok := svgLength(in)
		assert.False(t, ok, in)
	}
}
