package main

import (
	"image"
	"image/color"
	"math"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type orbitTheme struct {
	fyne.Theme
	mode string
}

func (t orbitTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch t.mode {
	case lightTheme:
		v = theme.VariantLight
	case darkTheme:
		v = theme.VariantDark
	}
	// Fyne falls back to its dark palette for an unspecified variant.
	// Use the same fallback for the window background and accent colors.
	dark := v != theme.VariantLight
	switch n {
	case theme.ColorNameForegroundOnPrimary:
		if dark {
			return color.NRGBA{26, 28, 29, 255}
		}
		return color.White
	case theme.ColorNamePrimary:
		if dark {
			return color.NRGBA{255, 140, 81, 255}
		}
		return color.NRGBA{188, 64, 13, 255}
	case theme.ColorNameBackground:
		if dark {
			return color.NRGBA{26, 28, 29, 255}
		}
		return color.NRGBA{251, 249, 244, 255}
	case theme.ColorNameSelection:
		return color.NRGBA{240, 105, 44, 68}
	}
	return t.Theme.Color(n, v)
}

const orbitPeriod = 9600 * time.Millisecond
const tau = 2 * math.Pi

type orbitFrame struct {
	state           AppState
	dark, loading   bool
	progress, angle float64
}

// Interpolate premultiplied channels so the window shows through the
// background and the antialiased edges, even on a scaled canvas.
func blend(a, b color.RGBA, k float64) color.RGBA {
	if k <= 0 {
		return a
	}
	if k >= 1 {
		return b
	}
	mix := func(a, b uint8) uint8 { return uint8(float64(a)*(1-k) + float64(b)*k + .5) }
	return color.RGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), mix(a.A, b.A)}
}

func lineDistance(x, y, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	u := max(0, min(1, ((x-x1)*dx+(y-y1)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(x-x1-u*dx, y-y1-u*dy)
}

// Render the track and the moving light at the same radius. The light follows
// elapsed time, never the number or completion order of in-flight requests.
func (f orbitFrame) image(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	scale := float64(min(w, h)) / 204
	if scale == 0 {
		return img
	}
	ink, fire, glint := color.RGBA{43, 42, 39, 255}, color.RGBA{207, 72, 20, 255}, color.RGBA{251, 111, 40, 255}
	if f.dark {
		ink = color.RGBA{246, 244, 238, 255}
		fire = color.RGBA{255, 111, 53, 255}
		glint = color.RGBA{255, 246, 215, 255}
	}
	track := blend(color.RGBA{}, ink, .16)
	const r = 73
	mx, my := r*math.Sin(f.angle), -r*math.Cos(f.angle)
	for j := 0; j < h; j++ {
		y := (float64(j) + .5 - float64(h)/2) / scale
		for i := 0; i < w; i++ {
			x := (float64(i) + .5 - float64(w)/2) / scale
			var c color.RGBA
			if f.state == StateIdle {
				if math.Abs(x) < 29 && math.Abs(y) < 29 {
					d := min(lineDistance(x, y, -26, 0, 26, 0), lineDistance(x, y, 0, -26, 0, 26))
					c = blend(c, ink, .5+(1.45-d)*scale)
				}
			} else {
				d := math.Abs(math.Sqrt(x*x+y*y) - r)
				if d < 3 {
					a := math.Atan2(x, -y)
					if a < 0 {
						a += tau
					}
					c = blend(c, track, .5+(.6-d)*scale)
					if f.loading {
						trail := math.Mod(f.angle-a+tau, tau)
						if trail < 1.98 {
							c = blend(c, fire, (1-trail/1.98)*min(1, max(0, .5+(1-d)*scale)))
						}
					} else if a <= f.progress*tau && f.progress > 0 {
						warm := blend(fire, color.RGBA{255, 211, 152, 255}, .75*(1-a/tau))
						c = blend(c, warm, .5+(1-d)*scale)
					}
				}
				if f.state == StateProcessing && math.Abs(mx-x) < 26 && math.Abs(my-y) < 26 {
					radius := math.Hypot(x-mx, y-my)
					c = blend(c, color.RGBA{255, 166, 87, 255}, .36*math.Pow(max(0, 1-radius/26), 2))
					if !f.dark {
						c = blend(c, color.RGBA{}, .5+(6-radius)*scale)
					}
					c = blend(c, glint, .5+(4.8-radius)*scale)
				}
				if f.state != StateProcessing && math.Abs(x) < 25 && math.Abs(y) < 25 {
					var dist float64
					switch f.state {
					case StateSuccess:
						dist = min(lineDistance(x, y, -16, 0, -5, 11), lineDistance(x, y, -5, 11, 17, -12))
					case StateFailure:
						dist = min(lineDistance(x, y, -12, -12, 12, 12), lineDistance(x, y, -12, 12, 12, -12))
					default:
						dist = lineDistance(math.Abs(x), y, 6, -11, 6, 11)
					}
					c = blend(c, ink, .5+(1.6-dist)*scale)
				}
			}
			img.SetRGBA(i, j, c)
		}
	}
	return img
}

type orbitView struct {
	widget.BaseWidget
	frame        orbitFrame
	art          *canvas.Raster
	number, unit *canvas.Text
	tap          func()
}

func newOrbit(tap func()) *orbitView {
	o := &orbitView{tap: tap}
	o.art = canvas.NewRaster(func(w, h int) image.Image { return o.frame.image(w, h) })
	o.number = canvas.NewText("", theme.ForegroundColor())
	o.number.TextSize = 42
	o.unit = canvas.NewText("%", theme.ForegroundColor())
	o.unit.TextSize = 17
	o.ExtendBaseWidget(o)
	return o
}

func (o *orbitView) Tapped(*fyne.PointEvent)             { o.tap() }
func (o *orbitView) CreateRenderer() fyne.WidgetRenderer { return &orbitRenderer{o} }

type orbitRenderer struct{ *orbitView }

func (r *orbitRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.art, r.number, r.unit}
}

func (r *orbitRenderer) Destroy() {}
func (r *orbitRenderer) MinSize() fyne.Size {
	// Reserve room for the cleanup report without resizing the fixed window.
	if r.frame.state == StateSuccess {
		return fyne.NewSize(160, 160)
	}
	return fyne.NewSize(204, 204)
}
func (r *orbitRenderer) Layout(size fyne.Size) {
	r.art.Resize(size)
	n, u := r.number.MinSize(), r.unit.MinSize()
	x := (size.Width - n.Width - u.Width - 3) / 2
	r.number.Resize(n)
	r.unit.Resize(u)
	r.number.Move(fyne.NewPos(x, (size.Height-n.Height)/2))
	r.unit.Move(fyne.NewPos(x+n.Width+3, (size.Height-u.Height)/2+9))
}

func (r *orbitRenderer) Refresh() {
	red, _, _, _ := theme.BackgroundColor().RGBA()
	r.frame.dark = red < 32768
	r.number.Color = theme.ForegroundColor()
	r.unit.Color = theme.ForegroundColor()
	if r.frame.state == StateProcessing && !r.frame.loading {
		r.unit.Show()
		r.number.Show()
	} else {
		r.unit.Hide()
		r.number.Hide()
	}
	r.Layout(r.Size())
	r.number.Refresh()
	r.unit.Refresh()
	r.art.Refresh()
}
