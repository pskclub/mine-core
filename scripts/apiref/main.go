//go:build ignore

// apiref reads the v2 module's source and writes everything a reference page
// needs as one JSON file: every exported declaration as it is written, its doc
// comment as markdown, and every error code the framework can answer.
//
//	go run scripts/apiref/main.go <v2 dir> <out.json>
//
// Standard library only, and nothing is type-checked, so it needs no module
// download. The build tag
// keeps it out of `go build ./...`; naming the file on the command line runs it.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/build"
	"go/doc"
	"go/doc/comment"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const module = "github.com/pskclub/mine-core/v2"

// skipDirs are never published: examples have pages of their own, cmd holds
// programs, and a leading "." or "_" is what the go tool ignores too.
func skipDir(name string) bool {
	return name == "internal" || name == "vendor" || name == "cmd" || name == "examples" ||
		name == "testdata" || name == "docs" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

type output struct {
	Module   string        `json:"module"`
	Packages []*apiPackage `json:"packages"`
	Errors   []errorSite   `json:"errors"`
	// Dynamic lists the errors whose code is computed. The site has to say by
	// hand what those can be, and its build fails when one is missing.
	Dynamic []errorSite `json:"dynamicErrors"`
	// Literals is every string in the source that looks like an error code, so
	// a hand-written code that the source no longer has can be caught.
	Literals []string `json:"codeLiterals"`
	Rules    []rule   `json:"validationRules"`
}

type apiPackage struct {
	Path   string `json:"path"` // relative to the module root, "" for core
	Name   string `json:"name"`
	Import string `json:"import"`
	Doc    string `json:"doc"`
	// Files are the sources with no exported declaration as well, so a new file
	// can be told apart from one the site already placed.
	Files   []string  `json:"files"`
	Symbols []*symbol `json:"symbols"`
}

type symbol struct {
	Kind string `json:"kind"` // func, type, method, const, var
	Name string `json:"name"`
	// Names has every name a const or var block declares.
	Names []string `json:"names,omitempty"`
	Recv  string   `json:"recv,omitempty"`
	// Owner is the type a function builds, or that a const block enumerates:
	// the reference shows the symbol under it.
	Owner   string  `json:"owner,omitempty"`
	Type    string  `json:"type,omitempty"` // struct, interface, func, … for a type
	Decl    string  `json:"decl"`
	Doc     string  `json:"doc"`     // the comment as written
	DocMD   string  `json:"docMd"`   // the comment as markdown
	Summary string  `json:"summary"` // its first sentence, as markdown
	Fields  []field `json:"fields,omitempty"`
	Methods []field `json:"methods,omitempty"` // of an interface
	File    string  `json:"file"`
	Line    int     `json:"line"`
}

type field struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Doc      string `json:"doc,omitempty"`
	Summary  string `json:"summary,omitempty"`
	Embedded bool   `json:"embedded,omitempty"`
}

type errorSite struct {
	Code    string `json:"code"`
	Status  int    `json:"status,omitempty"` // 0 when it is decided at run time
	Message string `json:"message,omitempty"`
	// Sentinel is what errors.Is compares with, when there is one.
	Sentinel string `json:"sentinel,omitempty"`
	Pkg      string `json:"pkg"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Func     string `json:"func,omitempty"`
}

type rule struct {
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Rules   []string `json:"rules"`
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: go run scripts/apiref/main.go <v2 dir> <out.json>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "apiref:", err)
		os.Exit(1)
	}
}

func run(root, outPath string) error {
	statuses, err := httpStatuses()
	if err != nil {
		return err
	}
	out := output{Module: module}
	literals := map[string]bool{}

	err = filepath.WalkDir(root, func(dir string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if dir != root && skipDir(d.Name()) {
			return filepath.SkipDir
		}
		src, err := parseDir(root, dir)
		if err != nil || src == nil {
			return err
		}

		// errors and rules first: go/doc rewrites the syntax tree it is given
		src.collectErrors(statuses, &out, literals)
		if src.rel == "valid" {
			out.Rules = src.validationRules()
		}
		pkg, err := src.describe()
		if err != nil {
			return err
		}
		out.Packages = append(out.Packages, pkg)
		return nil
	})
	if err != nil {
		return err
	}

	slices.SortFunc(out.Packages, func(a, b *apiPackage) int { return strings.Compare(a.Path, b.Path) })
	if len(out.Packages) == 0 || out.Packages[0].Name != "core" {
		return fmt.Errorf("%s is not the v2 module: package core is not at its root", root)
	}
	out.Literals = slices.Sorted(maps.Keys(literals))

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(out); err != nil {
		return err
	}
	if found := secretLike.Find(buf.Bytes()); found != nil {
		return fmt.Errorf("the source holds what looks like a credential (%.8s…): remove it before publishing", found)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(outPath, buf.Bytes(), 0o644)
}

// --- source -------------------------------------------------------------------

type source struct {
	fset  *token.FileSet
	rel   string // "" for the root, "llm/goai" for a nested package
	name  string
	files []*ast.File
	names []string // of files, same order
}

func parseDir(root, dir string) (*source, error) {
	entries, err := os.ReadDir(dir) // sorted, which is what makes the output stable
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return nil, err
	}
	src := &source{fset: token.NewFileSet()}
	if rel != "." {
		src.rel = filepath.ToSlash(rel)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, ".") {
			continue
		}
		file, err := parser.ParseFile(src.fset, filepath.Join(dir, name), nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		if file.Name.Name == "main" {
			return nil, nil // a program, or a scratch directory: nothing to import
		}
		src.name = file.Name.Name
		src.files = append(src.files, file)
		src.names = append(src.names, name)
	}
	if len(src.files) == 0 {
		return nil, nil
	}
	return src, nil
}

func (s *source) pos(p token.Pos) (string, int) {
	at := s.fset.Position(p)
	return path.Join(s.rel, filepath.Base(at.Filename)), at.Line
}

// --- declarations ---------------------------------------------------------------

func (s *source) describe() (*apiPackage, error) {
	importPath := path.Join(module, s.rel)
	pkg, err := doc.NewFromFiles(s.fset, s.files, importPath)
	if err != nil {
		return nil, err
	}
	d := &describer{source: s, pkg: pkg, parser: pkg.Parser(), types: map[string]bool{}}
	for _, t := range pkg.Types {
		d.types[t.Name] = true
	}

	out := &apiPackage{Path: s.rel, Name: s.name, Import: importPath, Files: s.names, Doc: d.markdown(pkg.Doc)}

	d.values("const", "", pkg.Consts)
	d.values("var", "", pkg.Vars)
	d.funcs(pkg.Funcs)
	for _, t := range pkg.Types {
		d.typ(t)
		d.values("const", t.Name, t.Consts)
		d.values("var", t.Name, t.Vars)
		d.funcs(t.Funcs)
		for _, m := range t.Methods {
			if m.Level != 0 {
				continue // promoted from an embedded type, documented there
			}
			sym := d.symbol("method", m.Name, m.Doc, m.Decl)
			sym.Recv = t.Name
		}
	}

	// source order: authors put what matters first, and related things together
	slices.SortFunc(d.out, func(a, b *symbol) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		return a.Line - b.Line
	})
	out.Symbols = d.out
	return out, nil
}

type describer struct {
	*source
	pkg    *doc.Package
	parser *comment.Parser
	types  map[string]bool
	out    []*symbol
}

func (d *describer) symbol(kind, name, text string, decl ast.Decl) *symbol {
	// the comment is published as prose, next to the declaration
	switch n := decl.(type) {
	case *ast.FuncDecl:
		n.Doc, n.Body = nil, nil
	case *ast.GenDecl:
		n.Doc = nil
		if len(n.Specs) == 1 {
			switch spec := n.Specs[0].(type) {
			case *ast.TypeSpec:
				spec.Doc = nil
			case *ast.ValueSpec:
				spec.Doc = nil
			}
		}
	}
	text = text
	sym := &symbol{Kind: kind, Name: name, Decl: d.print(decl), Doc: strings.TrimSpace(text), DocMD: d.markdown(text), Summary: d.summary(text)}
	sym.File, sym.Line = d.pos(decl.Pos())
	d.out = append(d.out, sym)
	return sym
}

func (d *describer) print(node any) string {
	var buf bytes.Buffer
	if err := format.Node(&buf, d.fset, node); err != nil {
		panic(err) // the tree came out of the parser: it always prints
	}
	return buf.String()
}

func (d *describer) values(kind, owner string, groups []*doc.Value) {
	for _, g := range groups {
		names := slices.DeleteFunc(slices.Clone(g.Names), func(n string) bool { return !token.IsExported(n) })
		if len(names) == 0 {
			continue
		}
		text := g.Doc
		if spec, ok := g.Decl.Specs[0].(*ast.ValueSpec); ok && text == "" && len(g.Decl.Specs) == 1 {
			text = spec.Doc.Text()
		}
		sym := d.symbol(kind, names[0], text, g.Decl)
		sym.Names, sym.Owner = names, owner
	}
}

func (d *describer) funcs(funcs []*doc.Func) {
	for _, f := range funcs {
		sym := d.symbol("func", f.Name, f.Doc, f.Decl)
		sym.Owner = d.builds(f.Decl)
	}
}

// builds names the type a function exists to make. go/doc's own answer files
// every function returning IError under IError — DBTransaction, valid.Run — so
// the result types that only report an outcome are ignored.
func (d *describer) builds(f *ast.FuncDecl) string {
	if f.Type.Results == nil {
		return ""
	}
	owner := ""
	for _, r := range f.Type.Results.List {
		name := typeName(r.Type)
		if !d.types[name] || name == "IError" || name == "IContext" {
			continue
		}
		if owner != "" && owner != name {
			return ""
		}
		owner = name
	}
	return owner
}

// typeName strips pointers, slices and type arguments down to a local name.
func typeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return typeName(t.X)
	case *ast.ArrayType:
		return typeName(t.Elt)
	case *ast.IndexExpr:
		return typeName(t.X)
	case *ast.IndexListExpr:
		return typeName(t.X)
	}
	return ""
}

func (d *describer) typ(t *doc.Type) {
	spec := t.Decl.Specs[0].(*ast.TypeSpec)
	kind, fields, methods := "", []field(nil), []field(nil)
	switch n := spec.Type.(type) {
	case *ast.StructType:
		kind, fields = "struct", d.members(n.Fields)
	case *ast.InterfaceType:
		kind, methods = "interface", d.members(n.Methods)
	case *ast.FuncType:
		kind = "func"
	default:
		kind = "named"
	}
	sym := d.symbol("type", t.Name, t.Doc, t.Decl)
	sym.Type, sym.Fields, sym.Methods = kind, fields, methods
}

func (d *describer) members(list *ast.FieldList) []field {
	var out []field
	for _, f := range list.List {
		text := f.Doc.Text()
		if text == "" {
			text = f.Comment.Text()
		}
		typ := d.print(f.Type)
		short := d.summary(text)
		text = d.markdown(text)
		if len(f.Names) == 0 {
			name := typeName(f.Type)
			if name == "" { // *echo.Context, or a constraint's ~int64 | ~float64
				name = typ[strings.LastIndex(typ, ".")+1:]
			}
			out = append(out, field{Name: name, Type: typ, Doc: text, Summary: short, Embedded: true})
			continue
		}
		for _, n := range f.Names {
			if n.IsExported() {
				out = append(out, field{Name: n.Name, Type: typ, Doc: text, Summary: short})
			}
		}
	}
	return out
}

// --- doc comments ---------------------------------------------------------------

// secretLike is a real credential, by shape. Nothing can stand in for one:
// it has to leave the source, so the build stops.
var secretLike = regexp.MustCompile(`gh[pousr]_\w{20}|github_pat_\w{20}|glpat-[\w-]{10}|xox[abp]-[\w-]{10}|AKIA[0-9A-Z]{16}|sk-[\w-]{20}|AIza[\w-]{30}|eyJ[\w-]{20}|-----BEGIN [A-Z ]*PRIVATE KEY`)

// summaryLimit keeps a table row to about two lines. Some first sentences are
// a paragraph long; the rest of it is one click away.
const summaryLimit = 150

func (d *describer) summary(text string) string {
	first := []rune(d.pkg.Synopsis(text))
	if len(first) > summaryLimit {
		cut := summaryLimit
		for cut > summaryLimit/2 && first[cut] != ' ' {
			cut--
		}
		first = append([]rune(strings.TrimRight(string(first[:cut]), " ,;:—-([")), '…')
	}
	return strings.Join(strings.Fields(d.markdown(string(first))), " ")
}

// markdown renders a doc comment for VitePress. go/doc/comment has a markdown
// printer, but its code blocks carry no language, it shows backquotes as
// backquotes, and it knows nothing of Vue's {{ }}.
func (d *describer) markdown(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	var b strings.Builder
	for _, block := range d.parser.Parse(text).Content {
		writeBlock(&b, block, "")
	}
	return strings.TrimSpace(b.String())
}

func writeBlock(b *strings.Builder, block comment.Block, indent string) {
	switch n := block.(type) {
	case *comment.Paragraph:
		b.WriteString(inline(n.Text, indent))
		b.WriteString("\n\n")
	case *comment.Heading:
		// bold, not a heading: a heading inside a symbol would join the outline
		// on a level with the symbols themselves
		b.WriteString("**" + inline(n.Text, "") + "**\n\n")
	case *comment.Code:
		b.WriteString(indent + "```" + language(n.Text) + "\n")
		for _, line := range strings.Split(strings.TrimRight(n.Text, "\n"), "\n") {
			b.WriteString(strings.TrimRight(indent+line, " ") + "\n")
		}
		b.WriteString(indent + "```\n\n")
	case *comment.List:
		for i, item := range n.Items {
			marker := "- "
			if item.Number != "" {
				marker = item.Number + ". "
			}
			pad := indent + strings.Repeat(" ", len(marker))
			for j, content := range item.Content {
				if j > 0 {
					writeBlock(b, content, pad)
					continue
				}
				b.WriteString(indent + marker + strings.TrimPrefix(inline(content.(*comment.Paragraph).Text, pad), pad) + "\n")
			}
			if len(item.Content) > 1 && i < len(n.Items)-1 {
				b.WriteString("\n")
			}
		}
		b.WriteString("\n")
	}
}

// language guesses what an indented block holds. Most are Go; the rest are
// HTTP bodies, SQL and directory trees, which Go's highlighter would mangle.
func language(text string) string {
	first := strings.TrimSpace(strings.SplitN(text, "\n", 2)[0])
	switch {
	case regexp.MustCompile(`^(SELECT|INSERT|UPDATE|DELETE FROM|CREATE|ALTER|WITH)\b`).MatchString(first):
		return "sql"
	case strings.HasPrefix(first, "{") && strings.Contains(first, `"`):
		return "json"
	case regexp.MustCompile(`:=|\(|\{|^(var|type|func|import|package|//)\b|^//`).MatchString(text):
		return "go"
	}
	return "text"
}

func inline(texts []comment.Text, indent string) string {
	var b strings.Builder
	for _, t := range texts {
		switch n := t.(type) {
		case comment.Plain:
			b.WriteString(plain(string(n)))
		case comment.Italic:
			b.WriteString("*" + plain(string(n)) + "*")
		case *comment.Link:
			b.WriteString("[" + inline(n.Text, "") + "](" + n.URL + ")")
		case *comment.DocLink:
			b.WriteString(docLink(n))
		}
	}
	return indent + strings.ReplaceAll(b.String(), "\n", "\n"+indent)
}

// docLink leaves "api:core.Name" for the site to resolve: only it knows which
// page a symbol landed on.
func docLink(n *comment.DocLink) string {
	label := "`" + rawText(n.Text) + "`"
	name := n.Name
	if n.Recv != "" {
		name = n.Recv + "." + n.Name
	}
	switch {
	case n.ImportPath == "" || strings.HasPrefix(n.ImportPath, module):
		return "[" + label + "](api:" + strings.TrimPrefix(strings.TrimPrefix(n.ImportPath, module), "/") + "#" + name + ")"
	default:
		return "[" + label + "](" + n.DefaultURL("https://pkg.go.dev") + ")"
	}
}

func rawText(texts []comment.Text) string {
	var b strings.Builder
	for _, t := range texts {
		switch n := t.(type) {
		case comment.Plain:
			b.WriteString(string(n))
		case comment.Italic:
			b.WriteString(string(n))
		}
	}
	return b.String()
}

// codeInProse finds what a comment means as code: what it puts in backquotes,
// a qualified name (core.New, ctx.DB(), *gorm.DB), a pointer and an upper-case
// constant (DATABASE_ERROR, CACHE_*). Go comments write all but the first
// bare, and as prose "job.ID" would even be linked as a website. *Emphasis* is
// matched first so that it is not taken for a pointer.
var codeInProse = regexp.MustCompile("`[^`\n]+`" +
	`|\[[^\]\n]+\]\(\./docs/[\w-]+\.md\)` +
	`|\*[a-z]+(?: [a-z]+)*\*` +
	`|\*?\b(?:[a-z]+/)*[a-zA-Z_]\w*(?:\.[A-Z]\w*(?:\[[\w.*, ]+\])?(?:\((?:[^()\n]|\([^()\n]*\))*\)|\{[^{}\n]*\})?)+` +
	`|\*(?:[A-Z]\w*|string|bool|int64|float64)\b` +
	`|\b[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)*_(?:\*|[A-Z0-9]+\b)`)

func plain(s string) string {
	var b strings.Builder
	last := 0
	for _, at := range codeInProse.FindAllStringIndex(s, -1) {
		found := s[at[0]:at[1]]
		b.WriteString(escape(s[last:at[0]]))
		switch {
		case found[0] == '[': // a guide, by its path in the repository
			b.WriteString(strings.Replace(found, "./docs/", "guide:", 1))
		case found[0] == '*' && found[len(found)-1] == '*':
			b.WriteString(found)
		default:
			b.WriteString("`" + strings.Trim(found, "`") + "`")
		}
		last = at[1]
	}
	b.WriteString(escape(s[last:]))
	return b.String()
}

var markdownSpecial = regexp.MustCompile("[\\\\`*_\\[\\]<>|~{}]")

// lineStart is what would turn a wrapped line of prose into a list or heading.
var lineStart = regexp.MustCompile(`(?m)^(\s*)([-+#]|\d+[.)])(\s)`)

func escape(s string) string {
	s = markdownSpecial.ReplaceAllString(s, `\$0`)
	s = lineStart.ReplaceAllString(s, `$1\$2$3`)
	// Vue would evaluate it as an expression, and entities do not stop it
	return strings.NewReplacer(`\{\{`, "<span v-pre>{{</span>", `\}\}`, "<span v-pre>}}</span>").Replace(s)
}

// --- errors ---------------------------------------------------------------------

var codeLike = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)*_?$`)

// errorNames are the calls that make an error and the types that are one, as
// the package under scan spells them.
func (s *source) isErrorName(e ast.Expr, names ...string) bool {
	switch n := e.(type) {
	case *ast.Ident:
		// `New` is the package's own constructor anywhere but in core
		return s.rel == "" && slices.Contains(names, n.Name)
	case *ast.SelectorExpr:
		x, ok := n.X.(*ast.Ident)
		return ok && x.Name == "core" && slices.Contains(names, n.Sel.Name)
	}
	return false
}

func (s *source) collectErrors(statuses map[string]int, out *output, literals map[string]bool) {
	consts := map[string]int{} // package constants used as a status
	for _, f := range s.files {
		ast.Inspect(f, func(n ast.Node) bool {
			if v, ok := n.(*ast.ValueSpec); ok && len(v.Names) == 1 && len(v.Values) == 1 {
				if lit, ok := v.Values[0].(*ast.BasicLit); ok && lit.Kind == token.INT {
					consts[v.Names[0].Name], _ = strconv.Atoi(lit.Value)
				}
			}
			return true
		})
	}
	status := func(e ast.Expr) int {
		switch n := e.(type) {
		case *ast.BasicLit:
			v, _ := strconv.Atoi(n.Value)
			return v
		case *ast.Ident:
			return consts[n.Name]
		case *ast.SelectorExpr:
			return statuses[n.Sel.Name]
		}
		return 0
	}

	for _, file := range s.files {
		for _, decl := range file.Decls {
			scope := s.scopeOf(decl)
			if scope == "New" || scope == "Newf" {
				if s.rel == "" {
					continue // the constructors themselves
				}
			}
			add := func(site errorSite, code ast.Expr) {
				site.Pkg, site.Func = s.name, scope
				site.File, site.Line = s.pos(code.Pos())
				if lit, ok := stringLit(code); ok {
					site.Code = lit
					out.Errors = append(out.Errors, site)
					return
				}
				site.Code = s.exprText(code)
				out.Dynamic = append(out.Dynamic, site)
			}

			seen := map[ast.Node]bool{} // calls already read as part of a chain
			ast.Inspect(decl, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.BasicLit:
					if v, ok := stringLit(n); ok && codeLike.MatchString(v) {
						literals[v] = true
					}
				case *ast.ValueSpec:
					// a package-level sentinel: name it, so a reader knows what to
					// compare with
					if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.VAR && len(n.Names) == 1 && n.Names[0].IsExported() {
						scope = n.Names[0].Name
					}
				case *ast.CallExpr:
					if seen[n] {
						return true
					}
					site, code := s.chain(n, status, seen)
					if code != nil {
						if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.VAR && token.IsExported(scope) {
							site.Sentinel = s.name + "." + scope
						}
						add(site, code)
					}
				case *ast.CompositeLit:
					if !s.isErrorName(n.Type, "Error", "RunError") {
						return true
					}
					site, code := errorSite{Sentinel: s.sentinel(n)}, ast.Expr(nil)
					for _, el := range n.Elts {
						kv, ok := el.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						switch kv.Key.(*ast.Ident).Name {
						case "Code":
							code = kv.Value
						case "Status":
							site.Status = status(kv.Value)
						case "Message":
							site.Message = message(kv.Value)
						}
					}
					if code != nil {
						add(site, code)
					}
				}
				return true
			})
		}
	}
}

// chain reads New(status, code, msg).WithCause(…) and
// Wrap(err, msg).WithCode(…).WithStatus(…) as the one error they build.
func (s *source) chain(call *ast.CallExpr, status func(ast.Expr) int, seen map[ast.Node]bool) (errorSite, ast.Expr) {
	site, code := errorSite{Sentinel: s.sentinel(call)}, ast.Expr(nil)
	overridden := false
	for {
		seen[call] = true
		if s.isErrorName(call.Fun, "New", "Newf") && len(call.Args) >= 3 {
			if code == nil {
				code = call.Args[1]
			}
			if !overridden {
				site.Status = status(call.Args[0])
			}
			site.Message = message(call.Args[2])
			return site, code
		}
		if s.isErrorName(call.Fun, "Wrap", "Wrapf") && len(call.Args) >= 2 {
			site.Message = message(call.Args[1])
			return site, code
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return site, code
		}
		switch {
		case sel.Sel.Name == "WithCode" && len(call.Args) == 1 && code == nil:
			code = call.Args[0]
		case sel.Sel.Name == "WithStatus" && len(call.Args) == 1 && !overridden:
			site.Status, overridden = status(call.Args[0]), true
		}
		inner, ok := sel.X.(*ast.CallExpr)
		if !ok {
			return site, code
		}
		call = inner
	}
}

func (s *source) sentinel(n ast.Node) string {
	found := ""
	ast.Inspect(n, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && found == "" && regexp.MustCompile(`^Err[A-Z]`).MatchString(id.Name) {
			found = s.name + "." + id.Name
		}
		return true
	})
	return found
}

func (s *source) scopeOf(decl ast.Decl) string {
	f, ok := decl.(*ast.FuncDecl)
	if !ok {
		return ""
	}
	if f.Recv != nil && len(f.Recv.List) == 1 {
		return typeName(f.Recv.List[0].Type) + "." + f.Name.Name
	}
	return f.Name.Name
}

func (s *source) exprText(e ast.Expr) string {
	var buf bytes.Buffer
	_ = format.Node(&buf, s.fset, e)
	return buf.String()
}

func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	v, err := strconv.Unquote(lit.Value)
	return v, err == nil
}

var verb = regexp.MustCompile(`%[-+# 0]*[\d.]*[a-zA-Z]`)

// message is the text a client reads, with … where a value is filled in. A
// message made entirely at run time is left out.
func message(e ast.Expr) string {
	switch n := e.(type) {
	case *ast.BasicLit:
		v, _ := stringLit(n)
		return verb.ReplaceAllString(v, "…")
	case *ast.BinaryExpr:
		l, r := message(n.X), message(n.Y)
		if l == "" && r == "" {
			return ""
		}
		return cmpOr(l, "…") + cmpOr(r, "…")
	case *ast.CallExpr:
		if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "StatusText" && len(n.Args) == 1 {
			if arg, ok := n.Args[0].(*ast.SelectorExpr); ok {
				return http.StatusText(codeOf(arg.Sel.Name))
			}
		}
	}
	return ""
}

func cmpOr(s, or string) string {
	if s == "" {
		return or
	}
	return s
}

func codeOf(name string) int { m, _ := httpStatuses(); return m[name] }

// httpStatuses reads net/http's own constants, so a status can be written
// either way in the source and no table here has to keep up.
func httpStatuses() (map[string]int, error) {
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(build.Default.GOROOT, "src", "net", "http", "status.go"), nil, 0)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	ast.Inspect(file, func(n ast.Node) bool {
		if v, ok := n.(*ast.ValueSpec); ok && len(v.Names) == 1 && len(v.Values) == 1 {
			if lit, ok := v.Values[0].(*ast.BasicLit); ok && lit.Kind == token.INT {
				out[v.Names[0].Name], _ = strconv.Atoi(lit.Value)
			}
		}
		return true
	})
	return out, nil
}

// --- validation -------------------------------------------------------------------

// validationRules pairs the message catalog with the rules that raise each code.
func (s *source) validationRules() []rule {
	var catalog []rule
	index := map[string]int{}
	raises := map[string][]string{} // "StringField.Email" -> codes, called rules
	var order []string
	for _, f := range s.files {
		for _, decl := range f.Decls {
			if gen, ok := decl.(*ast.GenDecl); ok {
				ast.Inspect(gen, func(n ast.Node) bool {
					spec, ok := n.(*ast.ValueSpec)
					if !ok || spec.Names[0].Name != "catalog" {
						return true
					}
					for _, el := range spec.Values[0].(*ast.CompositeLit).Elts {
						kv := el.(*ast.KeyValueExpr)
						code, _ := stringLit(kv.Key)
						msg, _ := stringLit(kv.Value)
						index[code] = len(catalog)
						catalog = append(catalog, rule{Code: code, Message: msg, Rules: []string{}})
					}
					return false
				})
				continue
			}
			fn := decl.(*ast.FuncDecl)
			if fn.Recv == nil || !fn.Name.IsExported() || fn.Body == nil || len(fn.Recv.List[0].Names) == 0 {
				continue
			}
			self := fn.Recv.List[0].Names[0].Name
			recv, name := typeName(fn.Recv.List[0].Type), s.scopeOf(fn)
			order = append(order, name)
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				switch sel.Sel.Name {
				case "fail", "add":
					for _, a := range call.Args {
						if v, ok := stringLit(a); ok {
							raises[name] = append(raises[name], v)
							break
						}
					}
				default:
					// AnyDate is Date with every layout: what Date raises, it does
					if x, ok := sel.X.(*ast.Ident); ok && x.Name == self {
						raises[name] = append(raises[name], "→"+recv+"."+sel.Sel.Name)
					}
				}
				return true
			})
		}
	}
	var codes func(name string, depth int) []string
	codes = func(name string, depth int) []string {
		var out []string
		for _, r := range raises[name] {
			if to, ok := strings.CutPrefix(r, "→"); !ok {
				out = append(out, r)
			} else if depth < 3 {
				out = append(out, codes(to, depth+1)...)
			}
		}
		return out
	}
	for _, name := range order {
		for _, code := range codes(name, 0) {
			if i, ok := index[code]; ok && !slices.Contains(catalog[i].Rules, name) {
				catalog[i].Rules = append(catalog[i].Rules, name)
			}
		}
	}
	return catalog
}
