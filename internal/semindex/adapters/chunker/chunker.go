// Package chunker implements pure-Go AST and structural code chunking for semantic indexing (REQ-IDX-001).
package chunker

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"

	"github.com/ecrespo/umbral/internal/semindex/domain"
)

// Structural implements ports.Chunker using pure-Go `go/ast` for `.go` files,
// structural symbol/heading boundaries for common code/doc formats, and sliding
// overlapping line windows as fallback (DD-040, REQ-IDX-001).
type Structural struct{}

// New returns a pure-Go structural chunker.
func New() *Structural { return &Structural{} }

// Chunk splits content into bounded chunks with accurate 1-based line ranges.
func (s *Structural) Chunk(relPath string, content []byte, chunkLines, overlapLines int) []domain.Chunk {
	if chunkLines <= 0 {
		chunkLines = 80
	}
	if overlapLines < 0 || overlapLines >= chunkLines {
		overlapLines = 12
	}
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 {
		return nil
	}

	ext := strings.ToLower(filepath.Ext(relPath))
	if ext == ".go" {
		if chunks := chunkGoAST(relPath, text, lines, chunkLines, overlapLines); len(chunks) > 0 {
			return chunks
		}
	}
	if isBoundaryLanguage(ext) {
		if chunks := chunkByBoundary(relPath, ext, lines, chunkLines, overlapLines); len(chunks) > 0 {
			return chunks
		}
	}
	return chunkWindowed(relPath, "", domain.KindText, lines, 1, chunkLines, overlapLines, 0)
}

func chunkGoAST(relPath, src string, lines []string, chunkLines, overlapLines int) []domain.Chunk {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, src, parser.ParseComments)
	if err != nil {
		return nil
	}
	var out []domain.Chunk
	idx := 0

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			start := fset.Position(d.Pos()).Line
			if d.Doc != nil {
				start = fset.Position(d.Doc.Pos()).Line
			}
			end := fset.Position(d.End()).Line
			sym := d.Name.Name
			kind := domain.KindFunc
			if d.Recv != nil && len(d.Recv.List) > 0 {
				kind = domain.KindMethod
				sym = fmt.Sprintf("(%s).%s", exprName(d.Recv.List[0].Type), d.Name.Name)
			}
			sub := sliceLines(lines, start, end)
			pieces := chunkWindowed(relPath, sym, kind, sub, start, chunkLines, overlapLines, idx)
			out = append(out, pieces...)
			idx += len(pieces)

		case *ast.GenDecl:
			if d.Tok == token.IMPORT {
				continue
			}
			start := fset.Position(d.Pos()).Line
			if d.Doc != nil {
				start = fset.Position(d.Doc.Pos()).Line
			}
			end := fset.Position(d.End()).Line
			sym := genDeclSymbol(d)
			kind := domain.KindBlock
			if d.Tok == token.TYPE {
				kind = domain.KindType
			}
			sub := sliceLines(lines, start, end)
			pieces := chunkWindowed(relPath, sym, kind, sub, start, chunkLines, overlapLines, idx)
			out = append(out, pieces...)
			idx += len(pieces)
		}
	}
	return out
}

func exprName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + exprName(t.X)
	case *ast.IndexExpr:
		return exprName(t.X)
	case *ast.IndexListExpr:
		return exprName(t.X)
	default:
		return "T"
	}
}

func genDeclSymbol(d *ast.GenDecl) string {
	for _, spec := range d.Specs {
		switch sp := spec.(type) {
		case *ast.TypeSpec:
			return sp.Name.Name
		case *ast.ValueSpec:
			if len(sp.Names) > 0 {
				return sp.Names[0].Name
			}
		}
	}
	return d.Tok.String()
}

func isBoundaryLanguage(ext string) bool {
	switch ext {
	case ".py", ".js", ".jsx", ".ts", ".tsx", ".rs", ".java", ".c", ".cc", ".cpp", ".h", ".hpp", ".sh", ".md", ".toml", ".yaml", ".yml":
		return true
	}
	return false
}

func chunkByBoundary(relPath, ext string, lines []string, chunkLines, overlapLines int) []domain.Chunk {
	type sec struct {
		symbol string
		kind   string
		start  int // 0-based index into lines
	}
	var sections []sec
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if sym, kind, ok := matchBoundary(ext, raw, trimmed); ok {
			sections = append(sections, sec{symbol: sym, kind: kind, start: i})
		}
	}
	if len(sections) == 0 {
		return nil
	}
	var out []domain.Chunk
	idx := 0
	// Leading preamble before first boundary.
	if sections[0].start > 0 {
		pre := lines[:sections[0].start]
		if strings.TrimSpace(strings.Join(pre, "\n")) != "" {
			pieces := chunkWindowed(relPath, "", domain.KindText, pre, 1, chunkLines, overlapLines, idx)
			out = append(out, pieces...)
			idx += len(pieces)
		}
	}
	for i, s := range sections {
		end := len(lines)
		if i+1 < len(sections) {
			end = sections[i+1].start
		}
		pieces := chunkWindowed(relPath, s.symbol, s.kind, lines[s.start:end], s.start+1, chunkLines, overlapLines, idx)
		out = append(out, pieces...)
		idx += len(pieces)
	}
	return out
}

func matchBoundary(ext, raw, trimmed string) (symbol, kind string, ok bool) {
	switch ext {
	case ".md":
		if strings.HasPrefix(trimmed, "#") {
			h := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			if h != "" {
				return h, domain.KindSection, true
			}
		}
	case ".toml":
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			return strings.Trim(trimmed, "[] "), domain.KindSection, true
		}
	case ".py":
		if strings.HasPrefix(trimmed, "def ") || strings.HasPrefix(trimmed, "async def ") {
			return firstIdent(strings.TrimPrefix(strings.TrimPrefix(trimmed, "async "), "def ")), domain.KindFunc, true
		}
		if strings.HasPrefix(trimmed, "class ") {
			return firstIdent(strings.TrimPrefix(trimmed, "class ")), domain.KindType, true
		}
	case ".rs":
		for _, pfx := range []string{"pub fn ", "pub async fn ", "fn ", "async fn "} {
			if strings.HasPrefix(trimmed, pfx) {
				return firstIdent(strings.TrimPrefix(trimmed, pfx)), domain.KindFunc, true
			}
		}
		for _, pfx := range []string{"pub struct ", "struct ", "pub enum ", "enum ", "pub trait ", "trait ", "impl "} {
			if strings.HasPrefix(trimmed, pfx) {
				return firstIdent(strings.TrimPrefix(trimmed, pfx)), domain.KindType, true
			}
		}
	case ".js", ".jsx", ".ts", ".tsx":
		for _, pfx := range []string{"export function ", "export async function ", "function ", "async function "} {
			if strings.HasPrefix(trimmed, pfx) {
				return firstIdent(strings.TrimPrefix(trimmed, pfx)), domain.KindFunc, true
			}
		}
		for _, pfx := range []string{"export class ", "class ", "export interface ", "interface ", "export type "} {
			if strings.HasPrefix(trimmed, pfx) {
				return firstIdent(strings.TrimPrefix(trimmed, pfx)), domain.KindType, true
			}
		}
	case ".yaml", ".yml":
		if raw != "" && raw[0] != ' ' && raw[0] != '\t' && raw[0] != '#' && strings.Contains(raw, ":") {
			return strings.TrimSpace(strings.SplitN(raw, ":", 2)[0]), domain.KindSection, true
		}
	default:
		if strings.HasPrefix(trimmed, "function ") {
			return firstIdent(strings.TrimPrefix(trimmed, "function ")), domain.KindFunc, true
		}
	}
	return "", "", false
}

func firstIdent(s string) string {
	s = strings.TrimSpace(s)
	end := strings.IndexAny(s, " (:{<[\t")
	if end < 0 {
		return s
	}
	return s[:end]
}

func sliceLines(lines []string, start1, end1 int) []string {
	if start1 < 1 {
		start1 = 1
	}
	if end1 > len(lines) {
		end1 = len(lines)
	}
	if start1 > end1 {
		return nil
	}
	return lines[start1-1 : end1]
}

func chunkWindowed(relPath, symbol, kind string, lines []string, baseLine, chunkLines, overlapLines, startIdx int) []domain.Chunk {
	if len(lines) == 0 {
		return nil
	}
	step := max(chunkLines-overlapLines, 1)
	var out []domain.Chunk
	idx := startIdx
	for pos := 0; pos < len(lines); pos += step {
		end := min(pos+chunkLines, len(lines))
		body := strings.TrimRight(strings.Join(lines[pos:end], "\n"), "\n")
		if strings.TrimSpace(body) != "" {
			out = append(out, domain.Chunk{
				RelPath:    relPath,
				ChunkIndex: idx,
				Symbol:     symbol,
				Kind:       kind,
				StartLine:  baseLine + pos,
				EndLine:    baseLine + end - 1,
				Content:    body,
			})
			idx++
		}
		if end == len(lines) {
			break
		}
	}
	return out
}
