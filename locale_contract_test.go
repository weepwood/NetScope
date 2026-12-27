package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestChineseFormatArguments(t *testing.T) {
	verb := regexp.MustCompile(`%[-+#0]*[0-9]*(\.[0-9]+)?[bdoxXfFgGeEscqvt%]`)
	for source, translated := range zh {
		expected, actual := verb.FindAllString(source, -1), verb.FindAllString(translated, -1)
		if !slices.Equal(expected, actual) {
			t.Errorf("%q has verbs %q, translation %q has %q", source, expected, translated, actual)
		}
	}
}

func TestChineseUILiterals(t *testing.T) {
	// Follow direct tr("...") calls. Dynamic labels and protocol fields
	// require separate view tests. Keep protocol names, units and URLs intact.
	word := regexp.MustCompile(`[A-Za-z][a-z]{2,}`)
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	fset := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "tr" {
				return true
			}
			literal, ok := call.Args[0].(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			key, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal(err)
			}
			if !word.MatchString(key) || strings.HasPrefix(key, "https://") || strings.HasPrefix(key, "http://") {
				return true
			}
			switch key {
			case "TCP Ping", "ICMP Ping", "example.com":
				return true
			}
			if zh[key] == "" {
				t.Errorf("%v: missing Chinese UI translation for %q", fset.Position(literal.Pos()), key)
			}
			return true
		})
	}
}
