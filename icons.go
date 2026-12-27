package main

import "github.com/egoist/mygo/ui"

// Small application-specific monochrome vector icons.
var brandIcon = navIcon(`<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="5.4"/><path d="M12 3v2.2m9.0 6.8h-2.2M12 21v-2.2M3 12h2.2m6.8 0 5.1-3.2"/><path d="m6.7 14.5 3.2 3.1 5.5-2.5"/><circle cx="12" cy="12" r="1.25" fill="currentColor" stroke="none"/>`)

func navIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var navIcons = []*ui.SVG{
	navIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 5v3m7 4h-3m-4 7v-3m-7-4h3m4 0 4-4"/>`),
	navIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`),
	navIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-9v.1"/>`),
	navIcon(`<path d="M2 12h4l3-7 5 14 3-7h5"/>`),
	navIcon(`<circle cx="12" cy="12" r="9"/><ellipse cx="12" cy="12" rx="4" ry="9"/><path d="M3 12h18M5 7h14M5 17h14"/>`),
	navIcon(`<path d="M4 5h16v14H4zM4 10h16M7 7.5h.1m2 0h.1M7 13h10m-10 3h6"/>`),
	navIcon(`<path d="M12 3 4 6v6c0 5 8 9 8 9s8-4 8-9V6zM9 12l2 2 4-4"/>`),
	navIcon(`<path d="M3 7h15l-3-3m3 3-3 3M21 17H6l3-3m-3 3 3 3"/>`),
	navIcon(`<path d="M3 6h18M3 12h13M3 18h8m8-4 3 4-3 4"/>`),
	navIcon(`<path d="M5 4 2 12l3 8m14-16 3 8-3 8M8 12h8m-5-3-3 3 3 3m2-6 3 3-3 3"/>`),
	navIcon(`<circle cx="12" cy="12" r="3"/><path d="M12 3v3m0 12v3M3 12h3m12 0h3M5.6 5.6l2.1 2.1m8.6 8.6 2.1 2.1m0-12.8-2.1 2.1m-8.6 8.6-2.1 2.1"/>`),
	navIcon(`<rect x="3" y="4" width="18" height="13" rx="2"/><path d="M8 21h8m-4-4v4M6 11h3l2-4 2 7 2-4h3"/>`),
	navIcon(`<circle cx="5" cy="6" r="2.4"/><circle cx="19" cy="18" r="2.4"/><path d="M7.5 6H16a3 3 0 0 1 0 6H8a3 3 0 0 0 0 6h8.5"/>`),
	navIcon(`<path d="M3 17a10 10 0 1 1 18 0M12 15l5-6M5 11l2 1m5-7v2m5 5 2-1M6 20h12"/><circle cx="12" cy="15" r="1.5"/>`),
	navIcon(`<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M7 9h.1M11 9h6M7 15h.1M11 15h4"/>`),
	navIcon(`<path d="M4 3v17h17M8 16v-5m5 5V6m5 10V9"/>`),
	navIcon(`<rect x="6" y="5" width="14" height="16" rx="2"/><path d="M3 16V5a3 3 0 0 1 3-3h10M10 10h6m-6 4h6m-6 4h3"/>`),
}
