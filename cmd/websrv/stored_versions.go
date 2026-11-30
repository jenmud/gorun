package websrv

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jenmud/gorun"
	"github.com/jenmud/gorun/cmd/web/ui"
	"github.com/jenmud/gorun/internal/store"
)

// diffCap bounds the work of a diff: past it, the two texts are shown whole, one after the other.
const diffCap = 4_000_000

// lineDiff is one line of a diff: '+' added, '-' removed or ' ' kept, with its text.
type lineDiff struct {
	Op   byte
	Text string
}

// diffLines returns the lines that turn a into b, in order, from their longest common subsequence.
func diffLines(a, b string) []lineDiff {
	x, y := strings.Split(strings.TrimSuffix(a, "\n"), "\n"), strings.Split(strings.TrimSuffix(b, "\n"), "\n")
	if len(x)*len(y) > diffCap {
		out := make([]lineDiff, 0, len(x)+len(y))
		for _, l := range x {
			out = append(out, lineDiff{'-', l})
		}
		for _, l := range y {
			out = append(out, lineDiff{'+', l})
		}
		return out
	}
	// lcs[i][j] is the longest common subsequence of x[i:] and y[j:]
	lcs := make([][]int, len(x)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(y)+1)
	}
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []lineDiff
	i, j := 0, 0
	for i < len(x) && j < len(y) {
		switch {
		case x[i] == y[j]:
			out = append(out, lineDiff{' ', x[i]})
			i, j = i+1, j+1
		case lcs[i+1][j] >= lcs[i][j+1]:
			out = append(out, lineDiff{'-', x[i]})
			i++
		default:
			out = append(out, lineDiff{'+', y[j]})
			j++
		}
	}
	for ; i < len(x); i++ {
		out = append(out, lineDiff{'-', x[i]})
	}
	for ; j < len(y); j++ {
		out = append(out, lineDiff{'+', y[j]})
	}
	return out
}

// diffCounts returns how many lines a diff adds and removes.
func diffCounts(d []lineDiff) (added, removed int) {
	for _, l := range d {
		switch l.Op {
		case '+':
			added++
		case '-':
			removed++
		}
	}
	return added, removed
}

// versionsPage lists a stored Gorunfile's saved versions, and shows the diff between two of them
// when asked: from, an older version, and to, a newer one or the current one when empty.
func (a *app) versionsPage(w http.ResponseWriter, r *http.Request) {
	msg, bad := flashFrom(r)
	name := r.FormValue("name")
	d := ui.GorunfileVersionsData{Name: name, Flash: msg, FlashBad: bad, Open: a.currentStored() == name}
	if !storedNamePattern.MatchString(name) {
		d.Flash, d.FlashBad = "Pick a stored Gorunfile to see its versions.", true
		a.page(w, r, "Versions", "gorunfiles", ui.GorunfileVersionsPage(d))
		return
	}
	list, err := a.store.GorunfileHistory(r.Context(), name)
	if err != nil {
		d.Flash, d.FlashBad = "Could not read its versions: "+err.Error(), true
		a.page(w, r, "Versions", "gorunfiles", ui.GorunfileVersionsPage(d))
		return
	}
	for i, v := range list {
		row := ui.GorunfileVersionRow{ID: v.ID, SavedAt: v.SavedAt.Local().Format("2006-01-02 15:04:05"), Newest: i == 0}
		if i+1 < len(list) {
			old := list[i+1].Content
			row.Added, row.Removed = diffCounts(diffLines(old, v.Content))
			row.ChangesURL = versionsURL(name, list[i+1].ID, v.ID)
		}
		row.CompareURL = versionsURL(name, v.ID, 0)
		d.Versions = append(d.Versions, row)
	}
	if len(list) == 0 {
		d.Flash, d.FlashBad = name+" has no saved versions.", true
	}

	from, _ := strconv.ParseInt(r.FormValue("from"), 10, 64)
	to, _ := strconv.ParseInt(r.FormValue("to"), 10, 64)
	if from != 0 {
		older, newer, ok := pickVersions(list, from, to)
		if !ok {
			d.Flash, d.FlashBad = "That version isn't one of this Gorunfile's.", true
		} else {
			d.FromID, d.ToID = older.ID, newer.ID
			d.Diff = toUIDiff(diffLines(older.Content, newer.Content))
			d.CanSwitch = older.ID != list[0].ID
			d.Title = fmt.Sprintf("%s: version %d against %s", name, older.ID, versionLabel(newer, list))
		}
	}
	a.page(w, r, "Versions", "gorunfiles", ui.GorunfileVersionsPage(d))
}

// versionsURL is the versions page of name, comparing from with to (0 for the current version).
func versionsURL(name string, from, to int64) string {
	q := url.Values{"name": {name}, "from": {strconv.FormatInt(from, 10)}}
	if to != 0 {
		q.Set("to", strconv.FormatInt(to, 10))
	}
	return "/gorunfiles/versions?" + q.Encode()
}

// pickVersions returns the older version from and the newer one to, which is the current one when
// to is 0. ok is false when either isn't among list, or from isn't older than to.
func pickVersions(list []store.GorunfileVersion, from, to int64) (older, newer store.GorunfileVersion, ok bool) {
	if len(list) == 0 {
		return older, newer, false
	}
	if to == 0 {
		to = list[0].ID
	}
	var foundFrom, foundTo bool
	for _, v := range list {
		if v.ID == from {
			older, foundFrom = v, true
		}
		if v.ID == to {
			newer, foundTo = v, true
		}
	}
	return older, newer, foundFrom && foundTo && from < to
}

// versionLabel names a version in a title, calling the newest one the current version.
func versionLabel(v store.GorunfileVersion, list []store.GorunfileVersion) string {
	if len(list) > 0 && v.ID == list[0].ID {
		return "the current version"
	}
	return "version " + strconv.FormatInt(v.ID, 10)
}

// toUIDiff converts a diff for the page.
func toUIDiff(d []lineDiff) []ui.GorunfileDiffLine {
	out := make([]ui.GorunfileDiffLine, len(d))
	for i, l := range d {
		out[i] = ui.GorunfileDiffLine{Op: string(l.Op), Text: l.Text}
	}
	return out
}

// switchVersionHandler makes an older version the current one, by saving its text as the newest
// version, so every version stays and the switch can be undone the same way. The Gorunfile must
// still load with the others it includes, and when it is open, it is reloaded.
func (a *app) switchVersionHandler(w http.ResponseWriter, r *http.Request) {
	name := r.FormValue("name")
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	back := versionsURL(name, id, 0)
	if !storedNamePattern.MatchString(name) || id == 0 {
		redirectWith(w, r, back, "Pick a version to switch to.", true)
		return
	}
	list, err := a.store.GorunfileHistory(r.Context(), name)
	if err != nil {
		redirectWith(w, r, back, "Could not read its versions: "+err.Error(), true)
		return
	}
	chosen, _, ok := pickVersions(list, id, list[0].ID)
	if !ok {
		redirectWith(w, r, back, "That version isn't one of this Gorunfile's.", true)
		return
	}
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	if list[0].Content == chosen.Content {
		redirectWith(w, r, back, "That is already the current version.", false)
		return
	}
	if err := a.saveStored(map[string]string{name: chosen.Content}, []string{name}); err != nil {
		redirectWith(w, r, back, "Could not switch to it: "+err.Error(), true)
		return
	}
	if a.currentStored() == name {
		if err := a.loadConfig(gorun.StoredPath(name)); err != nil {
			redirectWith(w, r, back, "Switched, but it doesn't load now: "+err.Error(), true)
			return
		}
	}
	msg := fmt.Sprintf("Switched %s to version %d. Its versions are all still kept, so you can switch back.", name, chosen.ID)
	redirectWith(w, r, back, msg, false)
}
