package main

type pageSpec struct {
	label, title, description string
	icon                      int
}

var pages = []pageSpec{
	{"Diagnostics", "Connection diagnostics", "Inspect a real connection, layer by layer.", 0},
	{"History", "History", "Search and export local diagnostic summaries.", 1},
	{"About", "About NetScope", "A local-first native network toolkit.", 2},
	{"Connectivity", "Connectivity", "Measure TCP and ICMP latency, including IPv4 / IPv6.", 3},
	{"DNS Inspector", "DNS Inspector", "Compare system and explicit DNS resolvers.", 4},
	{"HTTP Trace", "HTTP Trace", "Inspect request phases, body transfer and connection reuse.", 5},
	{"TLS Inspector", "TLS Inspector", "Inspect a verified TLS handshake and peer certificates.", 6},
	{"Proxy Inspector", "Proxy Inspector", "Compare direct and explicit proxy connections.", 7},
	{"SSE Inspector", "SSE Inspector", "Observe event arrival and gaps without retaining payloads.", 8},
	{"WebSocket", "WebSocket Inspector", "Inspect upgrade, message timing and peer closure.", 9},
	{"Monitor", "Monitor", "Schedule authorized TCP and HTTP observations.", 3},
	{"Route Trace", "Route Trace", "Inspect observed route hops and repeated replies.", 7},
	{"Performance", "Performance", "Bounded download, upload and stream stability tests.", 3},
	{"IP Inspector", "IP Inspector", "Inspect local interfaces and explicit IP information providers.", 4},
	{"Settings", "Settings", "Appearance, defaults, privacy and recovery.", 10},
	{"Analysis", "Evidence workspace", "Saved targets, related observations and explicit comparisons.", 3},
	{"Sessions", "Diagnostic sessions", "Run bounded diagnostics and inspect correlated evidence.", 0},
}
var navigation = []struct {
	title string
	pages []int
}{
	{"WORKSPACE", []int{0, 16, 3, 4, 15}},
	{"PROTOCOLS", []int{5, 6, 7, 8, 9}},
	{"NETWORK", []int{11, 12, 13}},
	{"LIBRARY", []int{10, 1, 14, 2}},
}
