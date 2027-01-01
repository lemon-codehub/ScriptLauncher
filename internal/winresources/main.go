// Command winresources builds the native Windows icon, version and DPI manifest.
package main

import (
	"encoding/json"
	"log"
	"os"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: winresources ARCH OUTPUT.syso")
	}
	var rs winres.ResourceSet
	f, err := os.Open("build/windows/icon.ico")
	check(err)
	defer f.Close()
	ico, err := winres.LoadICO(f)
	check(err)
	check(rs.SetIcon(winres.ID(1), ico))
	manifest, err := os.ReadFile("build/windows/wails.exe.manifest")
	check(err)
	check(rs.Set(winres.RT_MANIFEST, winres.ID(1), winres.LCIDDefault, manifest))
	info, err := os.ReadFile("build/windows/info.json")
	check(err)
	var vi version.Info
	check(json.Unmarshal(info, &vi))
	vi.ProductVersion = vi.FileVersion
	rs.SetVersionInfo(vi)
	out, err := os.OpenFile(os.Args[2], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	check(err)
	check(rs.WriteObject(out, winres.Arch(os.Args[1])))
	check(out.Close())
}
