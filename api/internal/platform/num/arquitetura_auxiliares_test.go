package num

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-24: os auxiliares pequenos têm dono único. UUID zerado vira NULL por num.UUIDOuNil, o primeiro texto não vazio vem de
// texto.Primeiro e número em texto é strconv.Itoa. Redefinir qualquer um deles em api/internal reprova aqui.
var reAuxiliares = regexp.MustCompile(`(?m)^func (nuloUUID|ptrUUID|firstNonEmpty|firstNonEmptyStr|primeiroNaoVazio|itoa)\(|^func nilSeVazio\(\w+ uuid\.UUID\)`)

// DUP-25: texto vira decimal por num.DecOuZero e o corte de texto por texto.Limitar, LimitarAparando ou Reticencias; lista sem
// repetição é num.Unicos. As exceções com assinatura própria (dec(any) do Inter, dec do Mercado Pago) têm outra forma e ficam.
var reDup25 = regexp.MustCompile(`(?m)^func (dec\(s string\)|corta\(s string, n int\)|unicos\(|dedup\(|uniqueIDs\(|minimo\(a, b decimal\.Decimal\)|distintosUUID\(|primeiro\(vs \.\.\.string\))`)

// DUP-129: ponteiro opcional tem dono único em num: valor ou zero é num.Val (texto: num.Str), valor com padrão é num.ValOu,
// ponteiro do valor é num.Ptr e ponteiros de mesmo valor, num.IgualPtr.
var reDup129 = regexp.MustCompile(`(?m)^func (deref|derefStr|derefUUID|derefInt|strOuVazio|uuidOuNil|uuidOu|sameUUID|ptr|boolPtr|nilSeZero|nullUUID|nullDec|antecipPct)[\[(]`)

// mercadoPago lê «1.234,56» e «1234.56» pelo último separador: o único arquivo que pode ter o `dec(s string)` próprio.
const mercadoPago = "integracoes/mercadopago/relatorio.go"

// auxiliaresRepetidos devolve um achado por auxiliar redefinido no arquivo (só código: o nome num comentário não conta).
func auxiliaresRepetidos(f arqtest.Fonte) []string {
	b := arqtest.SemComentarios(f.Texto)
	var out []string
	for _, m := range reAuxiliares.FindAll(b, -1) {
		out = append(out, f.Rel+" redefine "+strconv.Quote(strings.TrimSpace(string(m)))+": use num.UUIDOuNil, texto.Primeiro ou strconv.Itoa")
	}
	if f.Rel != mercadoPago {
		for _, m := range reDup25.FindAll(b, -1) {
			out = append(out, f.Rel+" redefine "+strconv.Quote(strings.TrimSpace(string(m)))+": use num.DecOuZero, num.Unicos, decimal.Min, texto.Primeiro, texto.Limitar, texto.LimitarAparando ou texto.Reticencias")
		}
	}
	return append(out, ponteirosRepetidos(f.Rel, b)...)
}

func ponteirosRepetidos(rel string, b []byte) []string {
	var out []string
	for _, m := range reDup129.FindAll(b, -1) {
		out = append(out, rel+" redefine "+strconv.Quote(strings.TrimSpace(string(m)))+": use num.Val, num.Str, num.ValOu, num.Ptr, num.UUIDOuNil, num.PositivoOuNil ou num.IgualPtr")
	}
	return out
}

func TestArquitetura_SemAuxiliaresRepetidos(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{SemParse: true, Testes: true}) {
		if strings.HasSuffix(src.Rel, "_test.go") {
			for _, a := range ponteirosRepetidos(src.Rel, arqtest.SemComentarios(src.Texto)) {
				t.Error(a)
			}
			continue
		}
		for _, a := range auxiliaresRepetidos(src) {
			t.Error(a)
		}
	}
}
