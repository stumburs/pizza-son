package webui

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func TestPanelPageHasBertcheckTab(t *testing.T) {
	var buf bytes.Buffer
	if err := PanelPage().Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}

	html := buf.String()
	for _, want := range []string{
		`id="tabBtnBertcheck"`,
		`id="bertcheckTab"`,
		`id="bertUserSelect"`,
		`id="bertFrom"`,
		`id="bertUntil"`,
		`id="bertApproximate"`,
		`id="bertCount"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestPlacePageHasCanvasAndPalette(t *testing.T) {
	var buf bytes.Buffer
	if err := PlacePage().Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}

	html := buf.String()
	for _, want := range []string{
		`id="placeCanvas"`,
		`id="placeViewport"`,
		`width="1000"`,
		`height="1000"`,
		`id="placePill"`,
		`id="placePalette"`,
		`data-hex="#FFD635"`,
		`id="placeSelectedOutline"`,
		`id="placeStart"`,
		`id="placeToolbar"`,
		`id="placeCancel"`,
		`id="placeConfirm"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, unwanted := range []string{
		`id="placeNameForm"`,
		`id="placeStatsSummary"`,
		`id="placeRecent"`,
		`id="placeCooldown"`,
		`id="placeZoomIn"`,
		`id="placeCursorColor"`,
		`id="placeHoverOutline"`,
	} {
		if strings.Contains(html, unwanted) {
			t.Errorf("unexpected %q", unwanted)
		}
	}
	if got := strings.Count(html, `class="place-swatch"`); got != 32 {
		t.Errorf("palette swatches = %d, want 32", got)
	}
}

func TestOverviewPageLinksKanbanBoard(t *testing.T) {
	var buf bytes.Buffer
	if err := OverviewPage().Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}

	html := buf.String()
	for _, want := range []string{
		`class="planning-link"`,
		`href="https://trello.com/b/0yYnFH46/pizzason"`,
		`target="_blank"`,
		`rel="noopener"`,
		`working on`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestPagesRender(t *testing.T) {
	pages := []struct {
		name string
		page templ.Component
	}{
		{"overview", OverviewPage()},
		{"berts", BertsPage()},
		{"bertle", BertlePage()},
		{"quotes", QuotesPage()},
		{"docs", DocsPage()},
		{"vote", VotePage()},
		{"place", PlacePage()},
		{"panel", PanelPage()},
	}

	for _, tc := range pages {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := tc.page.Render(context.Background(), &buf); err != nil {
				t.Fatalf("render: %v", err)
			}

			html := buf.String()
			if !strings.HasPrefix(html, "<!doctype html>") {
				t.Fatalf("unexpected document start: %.40q", html)
			}
			for _, want := range []string{
				`class="topbar"`,
				"/css/site.css",
				"/js/" + tc.name + ".js",
				`class="site-main page-` + tc.name + `"`,
			} {
				if !strings.Contains(html, want) {
					t.Errorf("missing %q", want)
				}
			}
			if strings.Contains(html, "/views/") || strings.Contains(html, "/view.js") {
				t.Errorf("legacy iframe assets are still referenced")
			}
		})
	}
}
