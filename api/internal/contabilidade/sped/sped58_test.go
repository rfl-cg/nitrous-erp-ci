package sped

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func d58(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func codigos(p []PendenciaSPED) map[string]PendenciaSPED {
	m := map[string]PendenciaSPED{}
	for _, x := range p {
		m[x.Codigo] = x
	}
	return m
}

// confereTotais: o 9999 bate com as linhas e cada 9900 e X990 bate com o que existe.
func confereTotais(t *testing.T, r Resultado) {
	t.Helper()
	cont, bloco := map[string]int{}, map[byte]int{}
	for _, l := range r.Linhas {
		cont[l[0]]++
		bloco[l[0][0]]++
	}
	for _, l := range r.Linhas {
		switch {
		case l[0] == "9900" && l[2] != strconv.Itoa(cont[l[1]]):
			t.Errorf("9900 de %s diz %s, há %d", l[1], l[2], cont[l[1]])
		case strings.HasSuffix(l[0], "990") && l[0] != "9990" && l[1] != strconv.Itoa(bloco[l[0][0]]):
			t.Errorf("%s diz %s, há %d", l[0], l[1], bloco[l[0][0]])
		case l[0] == "9999" && l[1] != strconv.Itoa(len(r.Linhas)):
			t.Errorf("9999 diz %s, há %d", l[1], len(r.Linhas))
		}
	}
}

// Estoque desligado (nil): o arquivo é byte a byte o de antes, mesmo com FCP-ST nas notas e a apuração da ST desligada.
func TestSPED58DesligadoIgualAMain(t *testing.T) {
	in := entradaDouradaDesligada()
	for i := range in.Docs {
		for j := range in.Docs[i].Itens {
			in.Docs[i].Itens[j].VlFCPST = d58("7.77")
		}
	}
	confereGolden(t, "efd_difal_st_desligada.golden.txt", string(Gerar(in).Conteudo))
}

// Bloco K com a chave: K010 «restrito aos saldos de estoque», K100 do mês e um K200 por item com saldo, sem negativos.
func TestBlocoK200(t *testing.T) {
	in := entradaDouradaDesligada()
	sem := Gerar(in)
	if got := registros(sem, "K001"); len(got) != 1 || got[0] != "|K001|1|" {
		t.Fatalf("K desligado: %v", got)
	}
	in.Produtos = append(in.Produtos, Produto{Cod: "B2", Descr: "Feijao", Unid: "KG", NCM: "07133319"}, Produto{Cod: "N1", Descr: "Negativo", Unid: "UN", NCM: "07133319"})
	in.Estoque = &EstoqueEscriturado{Itens: []ItemEstoque{{Cod: "B2", Unid: "KG", Qtd: d58("2.5")}, {Cod: "A1", Unid: "UN", Qtd: d58("10")}, {Cod: "N1", Unid: "UN", Qtd: d58("-1")}}}
	r := Gerar(in)
	want := []string{"|K001|0|", "|K010|2|", "|K100|01102026|31102026|", "|K200|31102026|A1|10,000|0||", "|K200|31102026|B2|2,500|0||", "|K990|6|"}
	var k []string
	for _, l := range r.Linhas {
		if l[0][0] == 'K' {
			k = append(k, "|"+strings.Join(l, "|")+"|")
		}
	}
	if strings.Join(k, "\n") != strings.Join(want, "\n") {
		t.Fatalf("bloco K:\n%s", strings.Join(k, "\n"))
	}
	confereTotais(t, r)
	if _, ok := codigos(Validar(in))["k200_negativo"]; !ok {
		t.Error("falta o aviso do saldo negativo")
	}

	// antes de 2023 não há K010
	in.Ini = time.Date(2022, 10, 1, 0, 0, 0, 0, time.UTC)
	in.Fim = in.Ini.AddDate(0, 1, -1)
	if got := registros(Gerar(in), "K010"); len(got) != 0 {
		t.Errorf("K010 antes de 2023: %v", got)
	}
}

// Avisos do K200: produto sem código, unidade do C170 diferente da do 0200 (pede 0220) e remessas (estoque em terceiros).
func TestBlocoK200Avisos(t *testing.T) {
	in := entradaDouradaDesligada()
	in.Estoque = &EstoqueEscriturado{Itens: []ItemEstoque{{Cod: "A1", Unid: "CX", Qtd: d58("3")}}, SemCodigo: 2}
	in.Docs[0].Itens[0].CFOP = "5917"
	p := codigos(Validar(in))
	for _, c := range []string{"k200_sem_codigo", "k200_unidade", "k200_terceiros"} {
		if x, ok := p[c]; !ok || x.Gravidade != Aviso {
			t.Errorf("falta o aviso %s: %+v", c, p)
		}
	}
	in.Estoque = nil
	p = codigos(Validar(in))
	for c := range p {
		if strings.HasPrefix(c, "k200_") {
			t.Errorf("sem o bloco K não há %s", c)
		}
	}
}

// Ativo imobilizado: G001 sai vazio e há aviso com o ICMS que entrou como crédito. Frete por conta do destinatário: sem CT-e, aviso.
func TestSPED58AvisosCIAPeFrete(t *testing.T) {
	in := entradaDouradaDesligada()
	p := codigos(Validar(in))
	if _, ok := p["ciap"]; ok {
		t.Fatal("aviso de ativo sem ativo")
	}
	if _, ok := p["frete_sem_cte"]; ok {
		t.Fatal("aviso de frete sem frete")
	}
	compra := &in.Docs[2]
	compra.IndFrt, compra.VlFrt = "1", d58("15")
	compra.Itens = []ItemDoc{compra.Itens[0]}
	compra.Itens[0].CFOP = "2551"
	p = codigos(Validar(in))
	if x := p["ciap"]; x.Gravidade != Aviso || !strings.Contains(x.Texto, "12,00") {
		t.Errorf("ciap: %+v", x)
	}
	if x := p["frete_sem_cte"]; x.Gravidade != Aviso || !strings.Contains(x.Texto, "CT-e") {
		t.Errorf("frete: %+v", x)
	}
	r := Gerar(in)
	if got := registros(r, "G001"); got[0] != "|G001|1|" {
		t.Errorf("G001: %v", got)
	}
	if got := registros(r, "D001"); got[0] != "|D001|1|" {
		t.Errorf("D001: %v", got)
	}
}

// FCP-ST (Guia 3.2.2, C190 campos 05 e 09): na compra sem crédito entra só no VL_OPR; na devolução de venda 2411 entra no
// VL_ICMS_ST e no E210 (campo 04).
func TestFCPSTNaEFD(t *testing.T) {
	in := entradaDouradaDesligada()
	in.DifalST = &DifalST{}
	compra := in.Docs[2]    // compra com ST: 100 + 13,20
	devolucao := in.Docs[2] // devolução de venda com ST, por nota do cliente
	compra.Itens = []ItemDoc{compra.Itens[0]}
	compra.Itens[0].VlFCPST = d58("2.80")
	devolucao.Num, devolucao.Chave = "31", strings.Repeat("7", 44)
	devolucao.Itens = []ItemDoc{compra.Itens[0]}
	devolucao.Itens[0].CFOP = "2411"
	in.Docs = []Documento{compra, devolucao}
	r := Gerar(in)
	c190 := registros(r, "C190")
	want := []string{
		"|C190|010|2403|12,00|116,00|100,00|12,00|0,00|0,00|0,00|0,00||",
		"|C190|010|2411|12,00|116,00|100,00|12,00|140,00|16,00|0,00|0,00||",
	}
	if strings.Join(c190, "\n") != strings.Join(want, "\n") {
		t.Errorf("C190:\n%s", strings.Join(c190, "\n"))
	}
	c100 := registros(r, "C100")
	if f := strings.Split(c100[1], "|"); f[24] != "16,00" {
		t.Errorf("C100 VL_ICMS_ST da devolução = %q em %s", f[24], c100[1])
	}
	e210 := registros(r, "E210")
	if len(e210) != 1 || strings.Split(e210[0], "|")[4] != "16,00" {
		t.Errorf("E210 VL_DEVOL_ST: %v", e210)
	}
	confereTotais(t, r)
	if x, ok := codigos(Validar(in))["fcp_st"]; !ok || x.Gravidade != Aviso || !strings.Contains(x.Texto, "5,60") {
		t.Errorf("aviso do FCP-ST: %+v", x)
	}
	// desligada, o FCP-ST não entra em lugar nenhum
	in.DifalST = nil
	com := Gerar(in).Conteudo
	for i := range in.Docs {
		in.Docs[i].Itens[0].VlFCPST = decimal.Zero
	}
	if !bytes.Equal(com, Gerar(in).Conteudo) {
		t.Error("desligada, o FCP-ST mudou o arquivo")
	}
}
