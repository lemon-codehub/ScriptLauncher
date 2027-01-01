package icons

import (
	_ "embed"
	"strings"
)

//go:embed lucide.tsv
var lucideData string

var (
	paths = map[string]string{}
	names []string
)

func init() {
	for line := range strings.SplitSeq(lucideData, "\n") {
		name, path, ok := strings.Cut(line, "\t")
		if ok {
			paths[name] = path
			names = append(names, name)
		}
	}
}

// Names returns all available Lucide icon names in catalog order.
func Names() []string {
	return names
}

// Path returns the SVG inner markup for a Lucide icon, falling back to Terminal.
func Path(name string) string {
	if path := paths[name]; path != "" {
		return path
	}
	return paths["Terminal"]
}
