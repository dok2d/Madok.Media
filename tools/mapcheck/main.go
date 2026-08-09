// mapcheck валидирует карту проекта docs/map/*.json.
//
// Карта — строго типизированные записи (см. docs/map/README.md); валидатор
// отклоняет всё, что не влезает в схему: неизвестные поля, многострочный или
// сверхлимитный текст, записи без якорей и якоря на несуществующие файлы или
// строки. Прогоняется в make map-check (входит в make test).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type MapFile struct {
	Domain     string      `json:"domain"`
	Base       string      `json:"base,omitempty"`
	Nodes      []Node      `json:"nodes,omitempty"`
	Edges      []Edge      `json:"edges,omitempty"`
	Flows      []Flow      `json:"flows,omitempty"`
	Invariants []Invariant `json:"invariants,omitempty"`
	Tasks      []Task      `json:"tasks,omitempty"`
	Routes     []Route     `json:"routes,omitempty"`
	Tables     []Table     `json:"tables,omitempty"`
	DTOs       []DTO       `json:"dtos,omitempty"`
	Screens    []Screen    `json:"screens,omitempty"`
	Stores     []Store     `json:"stores,omitempty"`
}

type Node struct {
	Path    string   `json:"path"`
	Role    string   `json:"role"`
	Anchors []string `json:"anchors,omitempty"`
}

type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

type Flow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Steps []Step `json:"steps"`
}

type Step struct {
	Text   string `json:"text"`
	Anchor string `json:"anchor"`
}

type Invariant struct {
	Text    string   `json:"text"`
	Anchors []string `json:"anchors"`
}

type Task struct {
	Task string   `json:"task"`
	See  []string `json:"see"`
}

type Route struct {
	Group    string   `json:"group"`
	Prefixes []string `json:"prefixes"`
	Count    int      `json:"count"`
	Anchor   string   `json:"anchor"`
	Access   string   `json:"access"`
}

type Table struct {
	Name      string   `json:"name"`
	Owner     string   `json:"owner"`
	Migration string   `json:"migration"`
	Readers   []string `json:"readers,omitempty"`
}

type DTO struct {
	Name   string   `json:"name"`
	File   string   `json:"file"`
	Fields []string `json:"fields,omitempty"`
	Note   string   `json:"note,omitempty"`
}

type Screen struct {
	Route string `json:"route"`
	File  string `json:"file"`
	Role  string `json:"role"`
}

type Store struct {
	Name string `json:"name"`
	File string `json:"file"`
	Role string `json:"role"`
}

var (
	domains    = map[string]bool{"index": true, "server": true, "web": true, "android": true}
	edgeKinds  = map[string]bool{"import": true, "calls": true, "uses": true, "reads": true, "serves": true}
	accessSet  = map[string]bool{"public": true, "auth": true, "admin": true, "token-or-session": true, "mixed": true}
	flowIDRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	fieldRe    = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	migRe      = regexp.MustCompile(`^\d{6}$`)
	anchorRe   = regexp.MustCompile(`^(.+?)(?::(\d+)(?:-(\d+))?)?$`)
	lineCounts = map[string]int{}
)

type checker struct {
	root   string
	file   string
	base   string
	errors []string
}

func (c *checker) errf(where, format string, a ...any) {
	c.errors = append(c.errors, fmt.Sprintf("%s: %s: %s", filepath.Base(c.file), where, fmt.Sprintf(format, a...)))
}

// text: однострочность и лимит длины (в рунах) — общие для всех полей.
func (c *checker) text(where, name, val string, max int, required bool) {
	if val == "" {
		if required {
			c.errf(where, "пустое поле %q", name)
		}
		return
	}
	if strings.ContainsAny(val, "\n\r\t") {
		c.errf(where, "поле %q многострочное — запись не влезает в формат, ей место в docs/", name)
	}
	if n := len([]rune(val)); n > max {
		c.errf(where, "поле %q длиннее %d символов (%d) — сократить или вынести в docs/", name, max, n)
	}
}

// path: файл/каталог обязан существовать — относительно base или корня репо.
func (c *checker) path(where, val string) string {
	if val == "" {
		c.errf(where, "пустой путь")
		return ""
	}
	for _, p := range []string{filepath.Join(c.root, c.base, val), filepath.Join(c.root, val)} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	c.errf(where, "путь %q не существует (проверено от base %q и от корня)", val, c.base)
	return ""
}

// anchor: path | path:N | path:N-M; строки в пределах файла.
func (c *checker) anchor(where, val string) {
	m := anchorRe.FindStringSubmatch(val)
	if m == nil || m[1] == "" {
		c.errf(where, "не разобран якорь %q", val)
		return
	}
	p := c.path(where, m[1])
	if p == "" || m[2] == "" {
		return
	}
	if st, err := os.Stat(p); err == nil && st.IsDir() {
		c.errf(where, "якорь %q: номер строки у каталога", val)
		return
	}
	total, ok := lineCounts[p]
	if !ok {
		data, err := os.ReadFile(p)
		if err != nil {
			c.errf(where, "якорь %q: %v", val, err)
			return
		}
		total = strings.Count(string(data), "\n") + 1
		lineCounts[p] = total
	}
	from, _ := strconv.Atoi(m[2])
	to := from
	if m[3] != "" {
		to, _ = strconv.Atoi(m[3])
	}
	if from < 1 || to < from || to > total {
		c.errf(where, "якорь %q: строки %d-%d вне файла (%d строк)", val, from, to, total)
	}
}

func (c *checker) unique(kind string, seen map[string]bool, where, key string) {
	if key == "" {
		return
	}
	if seen[key] {
		c.errf(where, "дубликат %s %q", kind, key)
	}
	seen[key] = true
}

func (c *checker) checkFile(mf *MapFile) {
	stem := strings.TrimSuffix(filepath.Base(c.file), ".json")
	if !domains[mf.Domain] {
		c.errf("domain", "недопустимый домен %q", mf.Domain)
	}
	if mf.Domain != stem {
		c.errf("domain", "домен %q не совпадает с именем файла %q", mf.Domain, stem)
	}
	if mf.Base != "" {
		c.path("base", mf.Base)
	}
	c.base = mf.Base

	seen := map[string]bool{}
	for i, n := range mf.Nodes {
		w := fmt.Sprintf("nodes[%d] (%s)", i, n.Path)
		c.unique("node.path", seen, w, n.Path)
		c.path(w, strings.TrimSuffix(n.Path, "/"))
		c.text(w, "role", n.Role, 220, true)
		for _, a := range n.Anchors {
			c.anchor(w, a)
		}
	}
	for i, e := range mf.Edges {
		w := fmt.Sprintf("edges[%d] (%s→%s)", i, e.From, e.To)
		if !edgeKinds[e.Kind] {
			c.errf(w, "недопустимый kind %q", e.Kind)
		}
		c.text(w, "from", e.From, 160, true)
		c.text(w, "to", e.To, 220, true)
		c.path(w, e.From)
		if e.Kind == "import" {
			c.path(w, e.To)
		}
	}
	seen = map[string]bool{}
	for i, f := range mf.Flows {
		w := fmt.Sprintf("flows[%d] (%s)", i, f.ID)
		c.unique("flow.id", seen, w, f.ID)
		if !flowIDRe.MatchString(f.ID) {
			c.errf(w, "id не по формату [a-z0-9-]")
		}
		c.text(w, "title", f.Title, 90, true)
		if len(f.Steps) < 2 {
			c.errf(w, "меньше двух шагов — это не поток")
		}
		for j, s := range f.Steps {
			sw := fmt.Sprintf("%s.steps[%d]", w, j)
			c.text(sw, "text", s.Text, 220, true)
			if s.Anchor == "" {
				c.errf(sw, "шаг без якоря")
			} else {
				c.anchor(sw, s.Anchor)
			}
		}
	}
	for i, v := range mf.Invariants {
		w := fmt.Sprintf("invariants[%d]", i)
		c.text(w, "text", v.Text, 320, true)
		if len(v.Anchors) == 0 {
			c.errf(w, "инвариант без якорей")
		}
		for _, a := range v.Anchors {
			c.anchor(w, a)
		}
	}
	for i, t := range mf.Tasks {
		w := fmt.Sprintf("tasks[%d] (%s)", i, t.Task)
		c.text(w, "task", t.Task, 160, true)
		if len(t.See) == 0 {
			c.errf(w, "задача без ссылок see")
		}
		for _, s := range t.See {
			c.anchor(w, s)
		}
	}
	seen = map[string]bool{}
	for i, r := range mf.Routes {
		w := fmt.Sprintf("routes[%d] (%s)", i, r.Group)
		c.unique("route.group", seen, w, r.Group)
		c.text(w, "group", r.Group, 60, true)
		if len(r.Prefixes) == 0 {
			c.errf(w, "группа без префиксов")
		}
		for _, p := range r.Prefixes {
			c.text(w, "prefix", p, 90, true)
		}
		if r.Count < 1 {
			c.errf(w, "count < 1")
		}
		if r.Anchor == "" {
			c.errf(w, "группа без якоря регистрации")
		} else {
			c.anchor(w, r.Anchor)
		}
		if !accessSet[r.Access] {
			c.errf(w, "недопустимый access %q", r.Access)
		}
	}
	seen = map[string]bool{}
	for i, t := range mf.Tables {
		w := fmt.Sprintf("tables[%d] (%s)", i, t.Name)
		c.unique("table.name", seen, w, t.Name)
		c.text(w, "name", t.Name, 63, true)
		c.text(w, "owner", t.Owner, 160, true)
		if !migRe.MatchString(t.Migration) {
			c.errf(w, "migration %q не 6-значный номер", t.Migration)
		} else if !c.migrationExists(t.Migration) {
			c.errf(w, "миграции %s нет в migrations/", t.Migration)
		}
		for _, r := range t.Readers {
			c.text(w, "reader", r, 60, true)
		}
	}
	seen = map[string]bool{}
	for i, d := range mf.DTOs {
		w := fmt.Sprintf("dtos[%d] (%s)", i, d.Name)
		c.unique("dto.name", seen, w, d.Name)
		c.text(w, "name", d.Name, 80, true)
		c.path(w, d.File)
		for _, f := range d.Fields {
			if !fieldRe.MatchString(f) {
				c.errf(w, "поле %q не идентификатор [A-Za-z0-9_] — комментариям тут не место (есть note)", f)
			}
		}
		c.text(w, "note", d.Note, 160, false)
	}
	seen = map[string]bool{}
	for i, s := range mf.Screens {
		w := fmt.Sprintf("screens[%d] (%s)", i, s.Route)
		c.unique("screen.route", seen, w, s.Route)
		c.text(w, "route", s.Route, 120, true)
		c.path(w, s.File)
		c.text(w, "role", s.Role, 220, true)
	}
	seen = map[string]bool{}
	for i, s := range mf.Stores {
		w := fmt.Sprintf("stores[%d] (%s)", i, s.Name)
		c.unique("store.name", seen, w, s.Name)
		c.text(w, "name", s.Name, 80, true)
		c.path(w, s.File)
		c.text(w, "role", s.Role, 220, true)
	}
}

func (c *checker) migrationExists(num string) bool {
	entries, err := os.ReadDir(filepath.Join(c.root, "migrations"))
	if err != nil {
		return false
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), num+"_") {
			return true
		}
	}
	return false
}

func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod не найден вверх от cwd")
		}
		dir = parent
	}
}

func main() {
	root, err := repoRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "mapcheck:", err)
		os.Exit(2)
	}
	files, err := filepath.Glob(filepath.Join(root, "docs", "map", "*.json"))
	if err != nil || len(files) == 0 {
		fmt.Fprintln(os.Stderr, "mapcheck: docs/map/*.json не найдены")
		os.Exit(2)
	}
	sort.Strings(files)
	var all []string
	for _, f := range files {
		c := &checker{root: root, file: f}
		data, err := os.ReadFile(f)
		if err != nil {
			all = append(all, fmt.Sprintf("%s: %v", filepath.Base(f), err))
			continue
		}
		dec := json.NewDecoder(strings.NewReader(string(data)))
		dec.DisallowUnknownFields()
		var mf MapFile
		if err := dec.Decode(&mf); err != nil {
			all = append(all, fmt.Sprintf("%s: не по схеме: %v", filepath.Base(f), err))
			continue
		}
		if dec.More() {
			all = append(all, fmt.Sprintf("%s: лишние данные после JSON-объекта", filepath.Base(f)))
		}
		c.checkFile(&mf)
		all = append(all, c.errors...)
	}
	if len(all) > 0 {
		for _, e := range all {
			fmt.Fprintln(os.Stderr, "mapcheck:", e)
		}
		fmt.Fprintf(os.Stderr, "mapcheck: %d ошибок\n", len(all))
		os.Exit(1)
	}
	fmt.Printf("mapcheck: OK (%d файлов)\n", len(files))
}
