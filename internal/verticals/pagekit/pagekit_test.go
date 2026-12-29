package pagekit

import (
	"testing"

	"github.com/abeta-dev/kmp/bff/pkg/sdui/atoms"
	"github.com/abeta-dev/kmp/bff/pkg/sdui/snippets"
	"github.com/abeta-dev/kmp/bff/pkg/sdui/theming"
)

func TestNewDetailPage(t *testing.T) {
	back := atoms.NewIcon("arrow_back", 22, theming.ColorTextPrimary)
	back.ContentDescription = "Back"
	page := NewDetailPage(DetailPageSpec{
		PageID: "detail", PageTitle: "Thing · Abeta", Title: "Thing", Subtitle: "Sub",
		BackIcon: back, SecondaryID: "side",
	}).Build()

	if page.PageID != "detail" || page.Toolbar == nil || page.Toolbar.Title.Text != "Thing" || page.Toolbar.Subtitle.Text != "Sub" {
		t.Fatalf("toolbar not set: %+v", page.Toolbar)
	}
	if page.Toolbar.NavigationIcon == nil || page.Toolbar.NavigationIcon.ContentDescription != "Back" {
		t.Fatalf("back icon not set: %+v", page.Toolbar.NavigationIcon)
	}
	al := page.AdaptiveLayout
	if al == nil || al.LayoutMode != snippets.LayoutModeCentered || *al.MaxWidthDp != 960 || !al.SplitPaneEnabled || al.SecondarySnippetIDs[0] != "side" {
		t.Fatalf("adaptive layout not set: %+v", al)
	}
}

func TestNewDetailPageWithoutSecondaryHasNoSplitPane(t *testing.T) {
	page := NewDetailPage(DetailPageSpec{PageID: "detail", PageTitle: "Thing", Title: "Thing"}).Build()
	al := page.AdaptiveLayout
	if al == nil || al.SplitPaneEnabled || len(al.SecondarySnippetIDs) != 0 {
		t.Fatalf("blank SecondaryID should disable the split pane: %+v", al)
	}
}
