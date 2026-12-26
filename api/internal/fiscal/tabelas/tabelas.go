// Package tabelas guarda as tabelas oficiais de consulta do fiscal (CFOP e CEST), embutidas no binário: dado público, igual para
// todas as empresas, sem serviço externo nem banco. Os arquivos de dados trazem a fonte, a versão, a data e o SHA-256 no
// cabeçalho e são gerados por scripts/gerar-tabelas-fiscais.py.
package tabelas

import (
	_ "embed"
	"slices"
	"strings"
	"sync"

	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/br"
)

//go:embed dados/cfop.tsv
var cfopTSV string

//go:embed dados/cest.tsv
var cestTSV string

// CFOP é uma linha da tabela do Portal Nacional da NF-e.
type CFOP struct {
	Codigo    string `json:"codigo"`
	Descricao string `json:"descricao"`
	NFe       bool   `json:"nfe" doc:"Pode ser usado em NF-e"`
	// Transporte marca os CFOP de prestação de serviço de transporte, os únicos aceitos na retenção do ICMS do transporte (rejeição 722).
	Transporte bool `json:"transporte"`
	Devolucao  bool `json:"devolucao"`
	// ExclusivoIBSCBS é a marca indExcIBSCBS da tabela; a regra de validação (rejeição 159) continua como aviso.
	ExclusivoIBSCBS bool `json:"exclusivo_ibs_cbs"`
}

// CEST é uma linha dos anexos do Convênio ICMS 142/18.
type CEST struct {
	Codigo    string   `json:"codigo"`
	Descricao string   `json:"descricao"`
	NCMs      []string `json:"ncms" doc:"Prefixos de NCM que o convênio relaciona ao CEST; vazio nos «não relacionados nos demais itens»"`
}

// Limite padrão e máximo das buscas.
const (
	LimitePadrao = 20
	LimiteMaximo = 100
)

type linhaCFOP struct {
	CFOP
	busca string
}

type linhaCEST struct {
	CEST
	busca string
}

func linhas(tsv string) [][]string {
	var out [][]string
	for l := range strings.Lines(tsv) {
		l = strings.TrimRight(l, "\r\n")
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		out = append(out, strings.Split(l, "\t"))
	}
	return out
}

var cfops = sync.OnceValue(func() []linhaCFOP {
	var out []linhaCFOP
	for _, c := range linhas(cfopTSV) {
		if len(c) != 3 {
			continue
		}
		x := CFOP{Codigo: c[0], Descricao: c[2], NFe: strings.Contains(c[1], "n"), Transporte: strings.Contains(c[1], "t"),
			Devolucao: strings.Contains(c[1], "d"), ExclusivoIBSCBS: strings.Contains(c[1], "x")}
		out = append(out, linhaCFOP{x, ibge.Normalizar(x.Descricao)})
	}
	return out
})

var cests = sync.OnceValue(func() []linhaCEST {
	var out []linhaCEST
	for _, c := range linhas(cestTSV) {
		if len(c) != 3 {
			continue
		}
		x := CEST{Codigo: c[0], Descricao: c[2], NCMs: strings.Fields(c[1])}
		out = append(out, linhaCEST{x, ibge.Normalizar(x.Descricao)})
	}
	return out
})

func limitar(n int) int {
	if n <= 0 {
		return LimitePadrao
	}
	return min(n, LimiteMaximo)
}

// contemTodas diz se o texto normalizado tem todas as palavras do termo.
func contemTodas(texto string, palavras []string) bool {
	for _, p := range palavras {
		if !strings.Contains(texto, p) {
			return false
		}
	}
	return true
}

// termo separa a busca em código (quando só tem dígitos e separadores) ou palavras da descrição.
func termo(q string) (codigo string, palavras []string) {
	q = strings.TrimSpace(q)
	if d := br.Digits(q); d != "" && strings.Trim(q, "0123456789. ") == "" {
		return d, nil
	}
	return "", strings.Fields(ibge.Normalizar(q))
}

// PorCFOP acha um CFOP pelo código de 4 dígitos.
func PorCFOP(codigo string) (CFOP, bool) {
	l := cfops()
	i, ok := slices.BinarySearchFunc(l, codigo, func(a linhaCFOP, c string) int { return strings.Compare(a.Codigo, c) })
	if !ok {
		return CFOP{}, false
	}
	return l[i].CFOP, true
}

// FiltroCFOP estreita a busca. Direcao "entrada" (1, 2, 3) ou "saida" (5, 6, 7); vazia = todas.
type FiltroCFOP struct {
	Direcao    string
	Transporte bool
	NFe        bool
}

// BuscarCFOP procura pelo começo do código ou pelas palavras da descrição (sem acento nem caixa). Vazio lista os primeiros.
func BuscarCFOP(q string, f FiltroCFOP, limite int) []CFOP {
	codigo, palavras := termo(q)
	limite = limitar(limite)
	out := []CFOP{}
	for _, l := range cfops() {
		switch {
		case codigo != "" && !strings.HasPrefix(l.Codigo, codigo), !contemTodas(l.busca, palavras),
			f.Direcao == "entrada" && l.Codigo[0] > '3', f.Direcao == "saida" && l.Codigo[0] < '5',
			f.Transporte && !l.Transporte, f.NFe && !l.NFe:
			continue
		}
		if out = append(out, l.CFOP); len(out) == limite {
			break
		}
	}
	return out
}

// BuscarCEST procura pelo começo do código ou pelas palavras da descrição, com os CEST do NCM informado primeiro (os de prefixo
// mais específico antes). Sem termo, o NCM estreita: só os ligados a ele e, ao fim, o «não relacionado nos demais itens» do mesmo
// segmento (linha sem NCM). Com termo, procura na tabela toda, para um código que o convênio não liga ao NCM continuar achável.
func BuscarCEST(ncm, q string, limite int) []CEST {
	ncm = br.Digits(ncm)
	codigo, palavras := termo(q)
	limite = limitar(limite)
	soDoNCM := ncm != "" && codigo == "" && len(palavras) == 0
	type achado struct {
		CEST
		precisao int
	}
	var achados []achado
	segmentos := map[string]bool{}
	for _, l := range cests() {
		if codigo != "" && !strings.HasPrefix(l.Codigo, codigo) || !contemTodas(l.busca, palavras) {
			continue
		}
		precisao := 0
		if ncm != "" {
			for _, p := range l.NCMs {
				if strings.HasPrefix(ncm, p) {
					precisao = max(precisao, len(p))
				}
			}
		}
		if precisao > 0 {
			segmentos[l.Codigo[:2]] = true
		} else if soDoNCM && len(l.NCMs) > 0 {
			continue
		}
		achados = append(achados, achado{l.CEST, precisao})
	}
	if soDoNCM {
		achados = slices.DeleteFunc(achados, func(a achado) bool { return a.precisao == 0 && !segmentos[a.Codigo[:2]] })
	}
	slices.SortStableFunc(achados, func(a, b achado) int { return b.precisao - a.precisao })
	out := []CEST{}
	for _, a := range achados[:min(len(achados), limite)] {
		out = append(out, a.CEST)
	}
	return out
}
