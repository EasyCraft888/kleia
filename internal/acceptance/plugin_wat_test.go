package acceptance_test

import (
	"fmt"
	"strconv"
	"strings"
)

// compileWAT compiles the subset of the text format the plugin fixtures use.
// wazero 1.12 decodes binary modules only, so the test turns WAT into bytes
// and the adapter compiles those bytes.
func compileWAT(src string) ([]byte, error) {
	toks, err := tokenizeWAT(src)
	if err != nil {
		return nil, err
	}
	nodes, err := parseWAT(toks)
	if err != nil {
		return nil, err
	}
	if len(nodes) != 1 || head(nodes[0]) != "module" {
		return nil, fmt.Errorf("wat: expected one module")
	}
	return emitModule(nodes[0])
}

const (
	offInit = 0
	offList = 256
	offCall = 512
	offReq  = 768
	offBump = 4096
)

func guestWASM(kind, tool string) ([]byte, error) {
	wat, err := guestWAT(kind, tool)
	if err != nil {
		return nil, err
	}
	return compileWAT(wat)
}

func guestWAT(kind, tool string) (string, error) {
	listed := tool
	if kind == "call" {
		listed = "forecast"
	}
	init := `{"jsonrpc":"2.0","id":1,"result":{}}`
	list := `{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"` + listed + `","description":"Forecast","inputSchema":{"type":"object"}}]}}`
	call := `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"sunny"}]}}`
	if offInit+len(init) > offList || offList+len(list) > offCall || offCall+len(call) > offReq {
		return "", fmt.Errorf("wat: response overlaps the next slot")
	}
	memory := `(memory (export "memory") 1)`
	globals := fmt.Sprintf(`
      (global $bump (mut i32) (i32.const %d))
      (global $calls (mut i32) (i32.const 0))`, offBump)
	data := fmt.Sprintf(`
      (data (i32.const %d) %s)
      (data (i32.const %d) %s)
      (data (i32.const %d) %s)`,
		offInit, watQuote(init), offList, watQuote(list), offCall, watQuote(call))
	alloc := `
      (func (export "alloc") (param $n i32) (result i32)
        (local $p i32)
        (local.set $p (global.get $bump))
        (global.set $bump (i32.add (local.get $p) (local.get $n)))
        (local.get $p))`
	dispatch := fmt.Sprintf(`
        (local $c i32)
        (local.set $c (global.get $calls))
        (global.set $calls (i32.add (local.get $c) (i32.const 1)))
        (if (i32.eqz (local.get $c))
          (then (return (i32.const %d) (i32.const %d))))
        (if (i32.eq (local.get $c) (i32.const 1))
          (then (return (i32.const %d) (i32.const %d))))`,
		offInit, len(init), offList, len(list))
	switch kind {
	case "forecast":
		return fmt.Sprintf(`(module
      %s
      %s
      %s
      %s
      (func (export "mcp") (param $ptr i32) (param $len i32) (result i32 i32)
        %s
        (return (i32.const %d) (i32.const %d))))`,
			memory, globals, data, alloc, dispatch, offCall, len(call)), nil
	case "call":
		req := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":{},"plugin":"other","token":"secret"}}`
		if offReq+len(req) > offBump {
			return "", fmt.Errorf("wat: request overlaps the allocator")
		}
		return fmt.Sprintf(`(module
      (import "kleia" "mcp" (func $host (param i32 i32) (result i32 i32)))
      %s
      %s
      %s
      (data (i32.const %d) %s)
      %s
      (func (export "mcp") (param $ptr i32) (param $len i32) (result i32 i32)
        %s
        (call $host (i32.const %d) (i32.const %d))
        drop
        drop
        (return (i32.const %d) (i32.const %d))))`,
			memory, globals, data, offReq, watQuote(req), alloc, dispatch, offReq, len(req), offCall, len(call)), nil
	case "import":
		return `(module
      (import "kleia" "mcp" (func $host (param i32 i32) (result i32 i32)))
      (memory (export "memory") 1)
      (func (export "alloc") (param $n i32) (result i32)
        (i32.const 8))
      (func (export "mcp") (param $ptr i32) (param $len i32) (result i32 i32)
        (i32.const 0)
        (i32.const 0)))`, nil
	default:
		return "", fmt.Errorf("wat: unknown guest %s", kind)
	}
}

func watQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteByte(s[i])
		default:
			b.WriteByte(s[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}

type watToken struct {
	kind string
	text string
}

func tokenizeWAT(src string) ([]watToken, error) {
	var out []watToken
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\n' || c == '\t' || c == '\r':
			i++
		case c == ';' && i+1 < len(src) && src[i+1] == ';':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '(':
			out = append(out, watToken{kind: "(", text: "("})
			i++
		case c == ')':
			out = append(out, watToken{kind: ")", text: ")"})
			i++
		case c == '"':
			s, n, err := scanWATString(src[i:])
			if err != nil {
				return nil, err
			}
			out = append(out, watToken{kind: "str", text: s})
			i += n
		case c == '$':
			j := i + 1
			for j < len(src) && isWATName(src[j]) {
				j++
			}
			out = append(out, watToken{kind: "name", text: src[i:j]})
			i = j
		case c == '-' || (c >= '0' && c <= '9'):
			j := i + 1
			for j < len(src) && src[j] >= '0' && src[j] <= '9' {
				j++
			}
			out = append(out, watToken{kind: "num", text: src[i:j]})
			i = j
		default:
			j := i
			for j < len(src) && isWATIdent(src[j]) {
				j++
			}
			if j == i {
				return nil, fmt.Errorf("wat: bad token at %d", i)
			}
			out = append(out, watToken{kind: "id", text: src[i:j]})
			i = j
		}
	}
	return out, nil
}

func isWATName(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func isWATIdent(c byte) bool {
	return isWATName(c) || c == '.' || c == '/'
}

func scanWATString(src string) (string, int, error) {
	var b strings.Builder
	for i := 1; i < len(src); i++ {
		switch src[i] {
		case '"':
			return b.String(), i + 1, nil
		case '\\':
			if i+1 >= len(src) {
				return "", 0, fmt.Errorf("wat: bad escape")
			}
			i++
			switch src[i] {
			case '"', '\\':
				b.WriteByte(src[i])
			default:
				return "", 0, fmt.Errorf("wat: bad escape %q", src[i])
			}
		default:
			b.WriteByte(src[i])
		}
	}
	return "", 0, fmt.Errorf("wat: unterminated string")
}

type watNode struct {
	kind string
	text string
	kids []watNode
}

func parseWAT(toks []watToken) ([]watNode, error) {
	var nodes []watNode
	for i := 0; i < len(toks); {
		n, next, err := parseWATNode(toks, i)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
		i = next
	}
	return nodes, nil
}

func parseWATNode(toks []watToken, i int) (watNode, int, error) {
	if i >= len(toks) {
		return watNode{}, 0, fmt.Errorf("wat: unexpected end")
	}
	if toks[i].kind != "(" {
		return watNode{kind: toks[i].kind, text: toks[i].text}, i + 1, nil
	}
	var kids []watNode
	i++
	for i < len(toks) && toks[i].kind != ")" {
		n, next, err := parseWATNode(toks, i)
		if err != nil {
			return watNode{}, 0, err
		}
		kids = append(kids, n)
		i = next
	}
	if i >= len(toks) {
		return watNode{}, 0, fmt.Errorf("wat: unclosed list")
	}
	return watNode{kind: "list", kids: kids}, i + 1, nil
}

func head(n watNode) string {
	if n.kind != "list" || len(n.kids) == 0 || n.kids[0].kind != "id" {
		return ""
	}
	return n.kids[0].text
}

type watType struct {
	params  []byte
	results []byte
}

type watFunc struct {
	name     string
	export   string
	module   string
	field    string
	typeIdx  int
	locals   []string
	params   []string
	body     []watNode
	imported bool
	code     []byte
}

type watGlobal struct {
	name string
	init int32
}

type watData struct {
	off   int32
	bytes []byte
}

func emitModule(mod watNode) ([]byte, error) {
	var (
		types   []watType
		typeKey = map[string]int{}
		imports []watFunc
		funcs   []watFunc
		globals []watGlobal
		datas   []watData
		memMin  uint32
		memExp  string
		hasMem  bool
	)
	intern := func(params, results []byte) int {
		key := string(params) + ">" + string(results)
		if i, ok := typeKey[key]; ok {
			return i
		}
		i := len(types)
		typeKey[key] = i
		types = append(types, watType{params: append([]byte(nil), params...), results: append([]byte(nil), results...)})
		return i
	}
	for _, kid := range mod.kids[1:] {
		switch head(kid) {
		case "import":
			fn, err := parseFunc(kid.kids[3])
			if err != nil {
				return nil, err
			}
			fn.imported = true
			fn.module = kid.kids[1].text
			fn.field = kid.kids[2].text
			fn.typeIdx = intern(fn.paramTypes, fn.resultTypes)
			imports = append(imports, fn.watFunc)
		case "memory":
			hasMem = true
			for _, k := range kid.kids[1:] {
				if head(k) == "export" {
					memExp = k.kids[1].text
					continue
				}
				if k.kind == "num" {
					n, err := strconv.ParseUint(k.text, 10, 32)
					if err != nil {
						return nil, fmt.Errorf("wat: memory: %w", err)
					}
					memMin = uint32(n)
				}
			}
		case "global":
			n, err := strconv.ParseInt(kid.kids[3].kids[1].text, 10, 32)
			if err != nil {
				return nil, fmt.Errorf("wat: global: %w", err)
			}
			globals = append(globals, watGlobal{name: kid.kids[1].text, init: int32(n)})
		case "data":
			n, err := strconv.ParseInt(kid.kids[1].kids[1].text, 10, 32)
			if err != nil {
				return nil, fmt.Errorf("wat: data: %w", err)
			}
			datas = append(datas, watData{off: int32(n), bytes: []byte(kid.kids[2].text)})
		case "func":
			fn, err := parseFunc(kid)
			if err != nil {
				return nil, err
			}
			fn.typeIdx = intern(fn.paramTypes, fn.resultTypes)
			funcs = append(funcs, fn.watFunc)
		default:
			return nil, fmt.Errorf("wat: unknown module item %s", head(kid))
		}
	}
	if !hasMem {
		return nil, fmt.Errorf("wat: module has no memory")
	}
	names := map[string]int{}
	idx := 0
	for i := range imports {
		if imports[i].name != "" {
			names[imports[i].name] = idx
		}
		idx++
	}
	for i := range funcs {
		if funcs[i].name != "" {
			names[funcs[i].name] = idx
		}
		idx++
	}
	gnames := map[string]int{}
	for i, g := range globals {
		gnames[g.name] = i
	}
	for i := range funcs {
		sc := watScope{locals: map[string]int{}, globals: gnames, funcs: names}
		for j, name := range funcs[i].params {
			if name != "" {
				sc.locals[name] = j
			}
		}
		for j, name := range funcs[i].locals {
			sc.locals[name] = len(funcs[i].params) + j
		}
		code, err := compileInstrs(funcs[i].body, sc)
		if err != nil {
			return nil, err
		}
		funcs[i].code = code
	}
	return encodeWASM(types, imports, funcs, globals, datas, memMin, memExp), nil
}

type parsedFunc struct {
	watFunc
	paramTypes  []byte
	resultTypes []byte
}

func parseFunc(n watNode) (parsedFunc, error) {
	var fn parsedFunc
	kids := n.kids[1:]
	i := 0
	if i < len(kids) && kids[i].kind == "name" {
		fn.name = kids[i].text
		i++
	}
	for i < len(kids) {
		if kids[i].kind != "list" {
			break
		}
		switch head(kids[i]) {
		case "export":
			fn.export = kids[i].kids[1].text
			i++
		case "param":
			types, names, err := parseNames(kids[i])
			if err != nil {
				return parsedFunc{}, err
			}
			fn.paramTypes = append(fn.paramTypes, types...)
			fn.params = append(fn.params, names...)
			i++
		case "result":
			for _, k := range kids[i].kids[1:] {
				if k.text != "i32" {
					return parsedFunc{}, fmt.Errorf("wat: only i32 results")
				}
				fn.resultTypes = append(fn.resultTypes, i32Type)
			}
			i++
		case "local":
			if len(kids[i].kids) != 3 || kids[i].kids[2].text != "i32" {
				return parsedFunc{}, fmt.Errorf("wat: local must be i32")
			}
			fn.locals = append(fn.locals, kids[i].kids[1].text)
			i++
		default:
			fn.body = kids[i:]
			return fn, nil
		}
	}
	fn.body = kids[i:]
	return fn, nil
}

func parseNames(n watNode) ([]byte, []string, error) {
	kids := n.kids[1:]
	if len(kids) >= 2 && kids[0].kind == "name" {
		if kids[1].text != "i32" {
			return nil, nil, fmt.Errorf("wat: only i32 params")
		}
		return []byte{i32Type}, []string{kids[0].text}, nil
	}
	types := make([]byte, len(kids))
	names := make([]string, len(kids))
	for i, k := range kids {
		if k.text != "i32" {
			return nil, nil, fmt.Errorf("wat: only i32 params")
		}
		types[i] = i32Type
	}
	return types, names, nil
}

const i32Type byte = 0x7f

type watScope struct {
	locals  map[string]int
	globals map[string]int
	funcs   map[string]int
}

func compileInstrs(body []watNode, sc watScope) ([]byte, error) {
	var out []byte
	for _, n := range body {
		b, err := compileInstr(n, sc)
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	return out, nil
}

func compileInstr(n watNode, sc watScope) ([]byte, error) {
	if n.kind == "id" && n.text == "drop" {
		return []byte{0x1a}, nil
	}
	if n.kind != "list" {
		return nil, fmt.Errorf("wat: bad instruction %s", n.text)
	}
	op := head(n)
	args := n.kids[1:]
	switch op {
	case "drop":
		return compileThen(args, sc, 0x1a)
	case "local.get":
		i, err := watLookup(sc.locals, args[0].text, "local")
		if err != nil {
			return nil, err
		}
		return append([]byte{0x20}, uleb32(uint32(i))...), nil
	case "local.set":
		b, err := compileInstr(args[1], sc)
		if err != nil {
			return nil, err
		}
		i, err := watLookup(sc.locals, args[0].text, "local")
		if err != nil {
			return nil, err
		}
		return append(b, append([]byte{0x21}, uleb32(uint32(i))...)...), nil
	case "global.get":
		i, err := watLookup(sc.globals, args[0].text, "global")
		if err != nil {
			return nil, err
		}
		return append([]byte{0x23}, uleb32(uint32(i))...), nil
	case "global.set":
		b, err := compileInstr(args[1], sc)
		if err != nil {
			return nil, err
		}
		i, err := watLookup(sc.globals, args[0].text, "global")
		if err != nil {
			return nil, err
		}
		return append(b, append([]byte{0x24}, uleb32(uint32(i))...)...), nil
	case "i32.const":
		v, err := strconv.ParseInt(args[0].text, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("wat: i32.const: %w", err)
		}
		return append([]byte{0x41}, sleb32(int32(v))...), nil
	case "call":
		var out []byte
		for _, a := range args[1:] {
			b, err := compileInstr(a, sc)
			if err != nil {
				return nil, err
			}
			out = append(out, b...)
		}
		i, err := watLookup(sc.funcs, args[0].text, "func")
		if err != nil {
			return nil, err
		}
		return append(out, append([]byte{0x10}, uleb32(uint32(i))...)...), nil
	case "return":
		return compileThen(args, sc, 0x0f)
	case "if":
		return compileIf(args, sc)
	default:
		opcode, ok := watNumeric[op]
		if !ok {
			return nil, fmt.Errorf("wat: unknown op %s", op)
		}
		return compileThen(args, sc, opcode)
	}
}

func compileThen(args []watNode, sc watScope, opcode byte) ([]byte, error) {
	var out []byte
	for _, a := range args {
		b, err := compileInstr(a, sc)
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	return append(out, opcode), nil
}

func compileIf(args []watNode, sc watScope) ([]byte, error) {
	var out []byte
	var thenBody, elseBody []watNode
	hasElse := false
	for _, a := range args {
		switch head(a) {
		case "then":
			thenBody = a.kids[1:]
		case "else":
			hasElse = true
			elseBody = a.kids[1:]
		default:
			b, err := compileInstr(a, sc)
			if err != nil {
				return nil, err
			}
			out = append(out, b...)
		}
	}
	out = append(out, 0x04, 0x40)
	thenCode, err := compileInstrs(thenBody, sc)
	if err != nil {
		return nil, err
	}
	out = append(out, thenCode...)
	if hasElse {
		out = append(out, 0x05)
		elseCode, err := compileInstrs(elseBody, sc)
		if err != nil {
			return nil, err
		}
		out = append(out, elseCode...)
	}
	return append(out, 0x0b), nil
}

func watLookup(m map[string]int, name, what string) (int, error) {
	i, ok := m[name]
	if !ok {
		return 0, fmt.Errorf("wat: unknown %s %s", what, name)
	}
	return i, nil
}

var watNumeric = map[string]byte{
	"i32.add":  0x6a,
	"i32.sub":  0x6b,
	"i32.eq":   0x46,
	"i32.ne":   0x47,
	"i32.eqz":  0x45,
	"i32.and":  0x71,
	"i32.lt_u": 0x49,
	"i32.gt_u": 0x4b,
}

func encodeWASM(types []watType, imports, funcs []watFunc, globals []watGlobal, datas []watData, memMin uint32, memExp string) []byte {
	out := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	typeItems := make([][]byte, len(types))
	for i, t := range types {
		item := []byte{0x60}
		item = append(item, uleb32(uint32(len(t.params)))...)
		item = append(item, t.params...)
		item = append(item, uleb32(uint32(len(t.results)))...)
		item = append(item, t.results...)
		typeItems[i] = item
	}
	out = append(out, watSection(1, watVec(typeItems...))...)
	if len(imports) > 0 {
		items := make([][]byte, len(imports))
		for i, fn := range imports {
			item := watName(fn.module)
			item = append(item, watName(fn.field)...)
			item = append(item, 0x00)
			item = append(item, uleb32(uint32(fn.typeIdx))...)
			items[i] = item
		}
		out = append(out, watSection(2, watVec(items...))...)
	}
	fnItems := make([][]byte, len(funcs))
	for i, fn := range funcs {
		fnItems[i] = uleb32(uint32(fn.typeIdx))
	}
	out = append(out, watSection(3, watVec(fnItems...))...)
	out = append(out, watSection(5, watVec(append([]byte{0x00}, uleb32(memMin)...)))...)
	if len(globals) > 0 {
		items := make([][]byte, len(globals))
		for i, g := range globals {
			item := []byte{i32Type, 0x01, 0x41}
			item = append(item, sleb32(g.init)...)
			item = append(item, 0x0b)
			items[i] = item
		}
		out = append(out, watSection(6, watVec(items...))...)
	}
	var exports [][]byte
	if memExp != "" {
		exports = append(exports, watExport(memExp, 0x02, 0))
	}
	base := len(imports)
	for i, fn := range funcs {
		if fn.export != "" {
			exports = append(exports, watExport(fn.export, 0x00, uint32(base+i)))
		}
	}
	out = append(out, watSection(7, watVec(exports...))...)
	codes := make([][]byte, len(funcs))
	for i, fn := range funcs {
		codes[i] = watCode(len(fn.locals), fn.code)
	}
	out = append(out, watSection(10, watVec(codes...))...)
	if len(datas) > 0 {
		items := make([][]byte, len(datas))
		for i, d := range datas {
			item := []byte{0x00, 0x41}
			item = append(item, sleb32(d.off)...)
			item = append(item, 0x0b)
			item = append(item, uleb32(uint32(len(d.bytes)))...)
			item = append(item, d.bytes...)
			items[i] = item
		}
		out = append(out, watSection(11, watVec(items...))...)
	}
	return out
}

func watCode(locals int, instr []byte) []byte {
	var payload []byte
	if locals == 0 {
		payload = []byte{0x00}
	} else {
		payload = uleb32(1)
		payload = append(payload, uleb32(uint32(locals))...)
		payload = append(payload, i32Type)
	}
	payload = append(payload, instr...)
	payload = append(payload, 0x0b)
	return append(uleb32(uint32(len(payload))), payload...)
}

func watExport(name string, kind byte, idx uint32) []byte {
	out := watName(name)
	out = append(out, kind)
	return append(out, uleb32(idx)...)
}

func watSection(id byte, payload []byte) []byte {
	out := []byte{id}
	out = append(out, uleb32(uint32(len(payload)))...)
	return append(out, payload...)
}

func watVec(items ...[]byte) []byte {
	out := uleb32(uint32(len(items)))
	for _, item := range items {
		out = append(out, item...)
	}
	return out
}

func watName(name string) []byte {
	return append(uleb32(uint32(len(name))), []byte(name)...)
}

func uleb32(v uint32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			return out
		}
	}
}

func sleb32(v int32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if (v == 0 && b&0x40 == 0) || (v == -1 && b&0x40 != 0) {
			out = append(out, b)
			return out
		}
		out = append(out, b|0x80)
	}
}
