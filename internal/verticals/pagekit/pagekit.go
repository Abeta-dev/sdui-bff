// Package pagekit holds SDUI page scaffolding shared by the verticals.
package pagekit

import (
	"github.com/abeta-dev/kmp/bff/pkg/sdui/atoms"
	"github.com/abeta-dev/kmp/bff/pkg/sdui/snippets"
	"github.com/abeta-dev/kmp/bff/pkg/sdui/theming"
)

// DetailPageSpec describes a centered detail screen with a back toolbar and a
// split-pane secondary snippet.
type DetailPageSpec struct {
	PageID      string
	PageTitle   string
	Title       string
	Subtitle    string
	BackIcon    atoms.IconAtom
	SecondaryID string
}

// NewDetailPage returns a page builder with the shared toolbar (title,
// subtitle, back icon) and a centered 960dp adaptive layout. The split pane is
// enabled only when spec.SecondaryID is set.
func NewDetailPage(spec DetailPageSpec) *snippets.PageBuilder {
	title := atoms.NewText(spec.Title, theming.TypographyTitleMedium, theming.ColorTextPrimary)
	subtitle := atoms.NewText(spec.Subtitle, theming.TypographyBodySmall, theming.ColorTextSecondary)
	back := spec.BackIcon
	var secondary []string
	if spec.SecondaryID != "" {
		secondary = []string{spec.SecondaryID}
	}
	return snippets.NewPage(spec.PageID, spec.PageTitle).
		WithToolbar(snippets.ToolbarSpec{
			Title:          &title,
			Subtitle:       &subtitle,
			NavigationIcon: &back,
			BgColor:        atoms.ColorRef(theming.ColorSurfacePrimary),
		}).
		WithAdaptiveLayout(snippets.AdaptivePageSpec{
			LayoutMode:          snippets.LayoutModeCentered,
			MaxWidthDp:          atoms.IntPtr(960),
			SplitPaneEnabled:    len(secondary) > 0,
			SecondarySnippetIDs: secondary,
		})
}
