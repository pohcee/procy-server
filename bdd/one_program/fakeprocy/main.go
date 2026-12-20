// Command fakeprocy stands in for the pinned procy in the compatibility job until the release fetches the
// real one: "version" prints the version set at build time (-X main.version=...), "wait" keeps running
// (a "procy service logs -f" holding procy.exe open).
package main

import (
	"fmt"
	"os"
	"time"
)

var version = "0.0.0"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "wait" {
		time.Sleep(10 * time.Minute)
		return
	}
	fmt.Println(version)
}
