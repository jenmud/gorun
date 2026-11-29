package websrv

import (
	"net/http"

	"github.com/jenmud/gorun/cmd/web/ui"
)

// helpPage is the tutorial and cheat sheet, the same for everyone.
func (a *app) helpPage(w http.ResponseWriter, r *http.Request) {
	a.page(w, r, "Help", "help", ui.HelpPage())
}
