package cms

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

/* The SVG → PNG renderer of generated OG images: resvg compiled to wasm
(cms/ogwasm, rebuilt by bin/build-og-wasm), run by wazero, so the cms stays
pure Go. It starts on the first image (about a second) and renders one image at
a time. Text is measured in Go, with the same font files, for wrap. */

//go:embed ogwasm/og.wasm.gz
var ogWasmGz []byte

//go:embed ogfonts/Inter-Regular.otf
var interRegular []byte

//go:embed ogfonts/Inter-Bold.otf
var interBold []byte

// ogFace is one font file, parsed for measuring.
type ogFace struct {
	family string
	weight int
	italic bool
	data   []byte
	font   *opentype.Font
}

// ogRenderer holds the fonts and, after the first render, the wasm module.
type ogRenderer struct {
	faces []ogFace
	// fingerprint is the fonts' hash, part of every image's.
	fingerprint string

	mu  sync.Mutex
	rt  wazero.Runtime
	mod api.Module
}

var (
	ogCompileOnce sync.Once
	ogCache       wazero.CompilationCache
	ogWasm        []byte
	ogWasmErr     error
)

func newOGRenderer(fonts []Font) (*ogRenderer, error) {
	r := &ogRenderer{}
	all := append([]Font{{Family: "Inter", Weight: 400, Data: interRegular}, {Family: "Inter", Weight: 700, Data: interBold}}, fonts...)
	sum := sha256.New()
	for i, f := range all {
		if strings.TrimSpace(f.Family) == "" {
			return nil, fmt.Errorf("OG font %d has no Family", i-1)
		}
		parsed, err := opentype.Parse(f.Data)
		if err != nil {
			return nil, fmt.Errorf("OG font %s %d: %w", f.Family, f.Weight, err)
		}
		weight := f.Weight
		if weight == 0 {
			weight = 400
		}
		r.faces = append(r.faces, ogFace{family: f.Family, weight: weight, italic: f.Italic, data: f.Data, font: parsed})
		fmt.Fprintf(sum, "%s/%d/%t/%d\x00", f.Family, weight, f.Italic, len(f.Data))
		sum.Write(f.Data)
	}
	r.fingerprint = hex.EncodeToString(sum.Sum(nil))

	return r, nil
}

// face is the font closest to "Family weight" (or "weight", or ""): the
// family as named, else the first; then the nearest weight.
func (r *ogRenderer) face(spec string) *opentype.Font {
	family, weight := "", 400
	for _, part := range strings.Fields(spec) {
		var n int
		if _, err := fmt.Sscanf(part, "%d", &n); err == nil && n > 0 {
			weight = n
		} else {
			family = strings.TrimSpace(family + " " + part)
		}
	}
	var best *ogFace
	for i := range r.faces {
		f := &r.faces[i]
		if f.italic || (family != "" && !strings.EqualFold(f.family, family)) {
			continue
		}
		if best == nil || abs(f.weight-weight) < abs(best.weight-weight) {
			best = f
		}
	}
	if best == nil && family != "" {
		return r.face(fmt.Sprint(weight))
	}

	return best.font
}

func abs(n int) int {
	if n < 0 {
		return -n
	}

	return n
}

// wrap breaks text into lines no wider than width px at size px, at most
// max lines; the last ends in … when text does not fit. A word wider than a
// line stays whole.
func (r *ogRenderer) wrap(text string, size, width float64, max int, spec ...string) []string {
	words := strings.Fields(text)
	if len(words) == 0 || max < 1 {
		return nil
	}
	f, err := opentype.NewFace(r.face(strings.Join(spec, " ")), &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return []string{text}
	}
	defer f.Close()
	limit := fixed.Int26_6(width * 64)
	fits := func(s string) bool { return font.MeasureString(f, s) <= limit }
	var lines []string
	line := ""
	for i, w := range words {
		if line == "" || fits(line+" "+w) {
			line = strings.TrimSpace(line + " " + w)

			continue
		}
		if len(lines) == max-1 {
			return append(lines, ellipsis(line+" "+strings.Join(words[i:], " "), fits))
		}
		lines = append(lines, line)
		line = w
	}

	return append(lines, line)
}

// ellipsis cuts s at a word so that it fits with "…" after it.
func ellipsis(s string, fits func(string) bool) string {
	for {
		cut := strings.LastIndex(s, " ")
		if cut < 0 {
			return s + "…"
		}
		s = strings.TrimRight(s[:cut], " ,;:–—-")
		if fits(s + "…") {
			return s + "…"
		}
	}
}

// render turns an SVG into PNG bytes.
func (r *ogRenderer) render(ctx context.Context, svg []byte) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.start(ctx); err != nil {
		return nil, err
	}
	out, err := r.call(ctx, svg)
	if err != nil {
		// A trapped module is not reused: the next image starts a fresh one.
		_ = r.rt.Close(ctx)
		r.rt, r.mod = nil, nil
	}

	return out, err
}

func (r *ogRenderer) start(ctx context.Context) error {
	if r.mod != nil {
		return nil
	}
	ogCompileOnce.Do(func() {
		ogCache = wazero.NewCompilationCache()
		zr, err := gzip.NewReader(bytes.NewReader(ogWasmGz))
		if err == nil {
			ogWasm, err = io.ReadAll(zr)
		}
		ogWasmErr = err
	})
	if ogWasmErr != nil {
		return ogWasmErr
	}
	rt := wazero.NewRuntimeWithConfig(context.WithoutCancel(ctx), wazero.NewRuntimeConfig().WithCompilationCache(ogCache))
	mod, err := rt.Instantiate(context.WithoutCancel(ctx), ogWasm)
	if err != nil {
		_ = rt.Close(ctx)

		return fmt.Errorf("starting the OG image renderer: %w", err)
	}
	r.rt, r.mod = rt, mod
	for _, f := range r.faces {
		p, err := r.put(ctx, f.data)
		if err == nil {
			_, err = mod.ExportedFunction("add_font").Call(ctx, uint64(p), uint64(len(f.data)))
		}
		if err != nil {
			_ = rt.Close(ctx)
			r.rt, r.mod = nil, nil

			return fmt.Errorf("loading the OG fonts: %w", err)
		}
	}

	return nil
}

func (r *ogRenderer) put(ctx context.Context, b []byte) (uint32, error) {
	res, err := r.mod.ExportedFunction("alloc").Call(ctx, uint64(len(b)))
	if err != nil {
		return 0, err
	}
	p := uint32(res[0])
	if !r.mod.Memory().Write(p, b) {
		return 0, errors.New("the OG renderer's memory is out of range")
	}

	return p, nil
}

func (r *ogRenderer) call(ctx context.Context, svg []byte) ([]byte, error) {
	p, err := r.put(ctx, svg)
	if err != nil {
		return nil, err
	}
	res, err := r.mod.ExportedFunction("render").Call(ctx, uint64(p), uint64(len(svg)))
	if err != nil {
		return nil, fmt.Errorf("rendering an OG image: %w", err)
	}
	if res[0] == 0 {
		return nil, errors.New("rendering an OG image: the SVG does not parse")
	}
	at, err := r.mod.ExportedFunction("out_ptr").Call(ctx)
	if err != nil {
		return nil, err
	}
	png, ok := r.mod.Memory().Read(uint32(at[0]), uint32(res[0]))
	if !ok {
		return nil, errors.New("the OG renderer's memory is out of range")
	}

	return bytes.Clone(png), nil
}
