package main

import "github.com/egoist/mygo/ui"

// Small application-specific monochrome vector icons.
func navIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var navIcons = []*ui.SVG{
	navIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 5v3m7 4h-3m-4 7v-3m-7-4h3m4 0 4-4"/>`),
	navIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`),
	navIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-9v.1"/>`),
	navIcon(`<path d="M2 12h4l3-7 5 14 3-7h5"/>`),
	navIcon(`<circle cx="12" cy="12" r="9"/><ellipse cx="12" cy="12" rx="4" ry="9"/><path d="M3 12h18M5 7h14M5 17h14"/>`),
}
