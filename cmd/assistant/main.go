// Command assistant est la racine de composition : elle assemble les ports,
// les adaptateurs et les modules. C'est le seul package autorisé à le faire.
package main

import (
	"log"

	"github.com/easycraft/kleia"
	"github.com/easycraft/kleia/internal/adapters/wails"
)

func main() {
	desktop, err := wails.NewDesktop(kleia.Frontend)
	if err != nil {
		log.Fatal(err)
	}
	if err := desktop.Run(); err != nil {
		log.Fatal(err)
	}
}
