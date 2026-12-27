package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

func shown(t *testing.T, inputs map[string]any) (view.Image, *image.RGBA) {
	t.Helper()
	v, err := run(t, "pdf.show", inputs)
	if err != nil {
		t.Fatalf("pdf.show: %v", err)
	}
	page, ok := v.(view.Image)
	if !ok {
		t.Fatalf("pdf.show answered with %T", v)
	}
	drawn, err := png.Decode(bytes.NewReader(page.Data))
	if err != nil {
		t.Fatalf("the page is not a PNG: %v", err)
	}
	// What a PNG of an opaque picture in colours is decoded to.
	opaque, ok := drawn.(*image.RGBA)
	if !ok {
		t.Fatalf("the page is drawn as %T, want an opaque picture", drawn)
	}
	return page, opaque
}

// inkIn is how many pixels of a drawn page inside r are dark. It reads the bytes of the
// picture rather than ask it for each pixel: a page is millions of them, and a call and
// a colour made for each is slow under the race detector.
func inkIn(page *image.RGBA, r image.Rectangle) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := page.Pix[page.PixOffset(r.Min.X, y):page.PixOffset(r.Max.X, y)]
		for i := 0; i < len(row); i += 4 {
			if red, green, blue := int(row[i]), int(row[i+1]), int(row[i+2]); (red+green+blue)*0x101 < 3*0x8000 {
				n++
			}
		}
	}
	return n
}

func TestAPageIsDrawnAsItLooks(t *testing.T) {
	doc := write(t, t.TempDir(), "two.pdf", spec{pages: []string{"Hello page one", ""}})
	page, drawn := shown(t, map[string]any{"file": doc})
	if !page.Page {
		t.Error("the page is not said to be one, so a screen draws all of it at once")
	}
	if want := "page 1 of 2 of " + doc; page.Alt != want {
		t.Errorf("the page is called %q, want %q", page.Alt, want)
	}
	size := drawn.Bounds()
	if size.Dx() != shownWidth || size.Dy() != (shownWidth*792+611)/612 {
		t.Errorf("the page is %v, want a sheet of 612 by 792 points %d pixels wide", size, shownWidth)
	}
	// The text is 72 points from the left and 92 from the top, 24 points tall.
	scale := float64(shownWidth) / 612
	at := func(points float64) int { return int(points * scale) }
	line := image.Rect(at(70), at(70), at(300), at(100))
	if inkIn(drawn, line) == 0 {
		t.Error("nothing is written where the page has its line")
	}
	if all := inkIn(drawn, size); all != inkIn(drawn, line) {
		t.Errorf("%d dark pixels, and only %d of them where the line is", all, inkIn(drawn, line))
	}

	second, blank := shown(t, map[string]any{"file": doc, "page": 2})
	if want := "page 2 of 2 of " + doc; second.Alt != want {
		t.Errorf("the second page is called %q, want %q", second.Alt, want)
	}
	if red, green, blue, alpha := blank.At(5, 5).RGBA(); red&green&blue&alpha != 0xffff {
		t.Errorf("the paper is %d %d %d %d, want white", red, green, blue, alpha)
	}
	if n := inkIn(blank, blank.Bounds()); n != 0 {
		t.Errorf("a blank page has %d dark pixels", n)
	}
}

// A contract sent to be signed is its page and what was filled in and written over it,
// which are drawn by two other parts of PDFium.
func TestAPageIsDrawnWithItsFormAndItsNotes(t *testing.T) {
	doc := write(t, t.TempDir(), "form.pdf", spec{pages: []string{""}, marked: true})
	_, drawn := shown(t, map[string]any{"file": doc})
	for name, at := range map[string][4]int{"note": noteAt, "form's field": fieldAt} {
		scale := float64(shownWidth) / 612
		box := image.Rect(int(float64(at[0])*scale), int(float64(792-at[3])*scale), int(float64(at[2])*scale), int(float64(792-at[1])*scale))
		if inked, all := inkIn(drawn, box), box.Dx()*box.Dy(); inked < all*9/10 {
			t.Errorf("%d of the %d pixels of the %s are drawn", inked, all, name)
		}
	}
}

func TestFromWhatAPDFIsAKeyShowsItsPagesAndAnotherItsText(t *testing.T) {
	c := Plugin().Capability("pdf.inspect")
	for key, target := range map[string]string{"v": "pdf.show", "t": "pdf.text"} {
		if !slices.ContainsFunc(c.Actions, func(a plugin.Action) bool {
			return a.Key == key && a.Target == target && a.Source == plugin.ActionSelf && a.Bare
		}) {
			t.Errorf("pdf.inspect offers %v, want %s on %s", c.Actions, target, key)
		}
	}
}

// Page is the input a screen turns pages by, and a page past the last is refused by
// its name, which is how the screen knows that there is no such page and stays on the
// one it shows.
func TestAPageThatIsNotThereIsRefusedByItsNumber(t *testing.T) {
	doc := write(t, t.TempDir(), "two.pdf", spec{pages: []string{"a", "b"}})
	_, err := run(t, "pdf.show", map[string]any{"file": doc, "page": 3})
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "pdf.pages.invalid" || verr.Input != "page" || !strings.Contains(verr.Message, "2 pages") {
		t.Errorf("page 3 of 2: %v", err)
	}
	empty := write(t, t.TempDir(), "none.pdf", spec{})
	if _, err := run(t, "pdf.show", map[string]any{"file": empty}); code(err) != "pdf.pages.invalid" {
		t.Errorf("a page of a PDF with none: %v", err)
	}
}

// A page of a roll is drawn narrower, and whole: the bound is on what is drawn, never a
// cut.
func TestALongPageIsDrawnWhole(t *testing.T) {
	doc := write(t, t.TempDir(), "roll.pdf", spec{pages: []string{"top"}, height: 612 * 12})
	_, drawn := shown(t, map[string]any{"file": doc})
	if got := drawn.Bounds(); got.Dy() != shownHeight || got.Dx() != shownHeight/12 {
		t.Errorf("a page twelve times taller than wide is %v, want %d tall", got, shownHeight)
	}
}

// The picture is for eyes. An agent is given a page's text by pdf.text, behind a grant
// naming the file.
func TestAPageIsNeverShownToAnAgent(t *testing.T) {
	c := Plugin().Capability("pdf.show")
	if !c.HumanOnly {
		t.Error("pdf.show can be offered as a tool")
	}
	if c.Safety != plugin.Read {
		t.Errorf("looking at a page is %q", c.Safety)
	}
}

func TestLookingAheadDrawsNothing(t *testing.T) {
	doc := write(t, t.TempDir(), "two.pdf", spec{pages: []string{"a", "b"}})
	v, err := sdktest.Run(context.Background(), Plugin(), "pdf.show", map[string]any{"file": doc, "page": 2}, true)
	if err != nil {
		t.Fatal(err)
	}
	if text, ok := v.(view.Text); !ok || !strings.HasPrefix(text.Body, "would draw page 2 of "+doc) {
		t.Errorf("a dry run says %v", v)
	}
}
