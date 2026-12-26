package contabilidade

// DUP-195: o dourado do roteiro de gerar o SPED, tirado do código de ANTES de unir `sped()` e `contrib()` (commit 1fde21c47, que
// ainda traz o roteiro antigo copiado em Go). Os arquivos em testdata/*.golden.json guardam o que o roteiro antigo produzia
// (arquivo, SHA256, resumo, pendências, o que vai no INSERT e na auditoria). Estes testes provam que o roteiro novo produz
// exatamente o mesmo, sem banco. `NITROUS_GOLDEN_ATUALIZAR=1` regrava os arquivos: só faz sentido ao mudar o leiaute de propósito.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/contabilidade/sped"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// saidaGolden é tudo o que o roteiro devolve ou grava para um caso.
type saidaGolden struct {
	Geracao   ContabGeracao  `json:"geracao"`
	Chave     string         `json:"chave"`
	Conteudo  string         `json:"conteudo"`
	Pendencia string         `json:"pendencias_json"` // o que vai na coluna `pendencias`
	Resumo    string         `json:"resumo_json"`     // o que vai na coluna `resumo`
	Auditoria map[string]any `json:"auditoria"`
	Conferiu  ContabGeracao  `json:"conferiu"` // o que `Checar*` devolve (gravar = false)
}

func compararGolden(t *testing.T, nome string, got any) {
	t.Helper()
	b, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	arq := filepath.Join("testdata", nome+".golden.json")
	if os.Getenv("NITROUS_GOLDEN_ATUALIZAR") == "1" {
		if err := os.WriteFile(arq, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(arq)
	if err != nil {
		t.Fatalf("falta o dourado %s: %v", arq, err)
	}
	if string(want) != string(b) {
		t.Fatalf("%s mudou: o arquivo SPED (ou o que se grava) não pode mudar.\nesperado:\n%s\nobtido:\n%s", nome, want, b)
	}
}

var (
	goldenMes = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	goldenID  = uuid.MustParse("0192f0a0-0000-7000-8000-00000000d195")
	goldenLoj = uuid.MustParse("0192f0a0-0000-7000-8000-00000000a001")
)

// ---------- cenários ----------

type casoEFD struct {
	nome    string
	entrada sped.Entrada
	pend    []sped.PendenciaSPED // col.pendentes
	nPend   int                  // pendências do contador que bloqueiam
	cnpj    string
}

func entradaEFD() sped.Entrada {
	ini := goldenMes
	fim := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	chave := strings.Repeat("1", 44)
	item := sped.ItemDoc{Num: 1, CodItem: "A1", Descr: "Arroz tipo 1 - ação", Unid: "UN", Qtd: dec("2"), VlItem: dec("100"), CST: "000", CFOP: "5102", BC: dec("100"), Aliq: dec("18"), Vl: dec("18"),
		CSTPIS: "01", BCPIS: dec("100"), AliqPIS: dec("1.65"), VlPIS: dec("1.65"), CSTCofins: "01", BCCofins: dec("100"), AliqCofins: dec("7.6"), VlCofins: dec("7.60")}
	ent := item
	ent.CFOP = "1102"
	return sped.Entrada{Ini: ini, Fim: fim,
		Estab:         sped.Estabelecimento{Nome: "Loja Teste Ltda", CNPJ: "11222333000181", UF: "BA", IE: "123456", CodMun: "2927408", CRT: 3},
		Contador:      sped.Contador{Nome: "Contador Teste", CPF: "11144477735", CRC: "BA-000123"},
		Participantes: []sped.Participante{{Cod: "11222333000181", Nome: "Cliente | Teste", CNPJ: "11222333000181", IE: "99", CodMun: "2927408"}, {Cod: "44555666000100", Nome: "Fornecedor", CNPJ: "44555666000100", IE: "5", CodMun: "2927408"}},
		Produtos:      []sped.Produto{{Cod: "A1", Descr: "Arroz", Unid: "UN", NCM: "10063021"}},
		Docs: []sped.Documento{
			{Oper: "1", Emit: "0", CodPart: "11222333000181", Mod: "55", Sit: "00", Ser: "1", Num: "10", Chave: chave, DtDoc: ini, DtES: ini, VlDoc: dec("100"), VlMerc: dec("100"), IndFrt: "9", BCICMS: dec("100"), ICMS: dec("18"), Itens: []sped.ItemDoc{item}},
			{Oper: "1", Emit: "0", Mod: "55", Sit: "02", Ser: "1", Num: "11", Chave: chave, IndFrt: "9"},
			{Oper: "0", Emit: "1", CodPart: "44555666000100", Mod: "55", Sit: "00", Ser: "1", Num: "20", Chave: strings.Repeat("2", 44), DtDoc: ini, DtES: ini, VlDoc: dec("100"), VlMerc: dec("100"), IndFrt: "9", BCICMS: dec("100"), ICMS: dec("18"), Itens: []sped.ItemDoc{ent}},
		},
		ICMS: sped.ParamsICMS{SaldoCredorAnterior: dec("0")},
	}
}

func casosEFD() []casoEFD {
	base := entradaEFD()
	semCredito := entradaEFD() // só a saída: ICMS a recolher
	semCredito.Docs = semCredito.Docs[:2]
	comGuia := semCredito
	comGuia.ICMS = sped.ParamsICMS{CodReceita: "000", Vencimento: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)}
	semEstab := entradaEFD() // a validação acusa o que falta
	semEstab.Estab.CNPJ, semEstab.Contador.CRC = "", ""
	aviso := []sped.PendenciaSPED{{Gravidade: sped.Aviso, Codigo: "x_aviso", Texto: "Aviso da coleta."}, {Gravidade: sped.Bloqueante, Codigo: "x_bloq", Texto: "Bloqueio da coleta.", Referencia: "10/1"}}
	return []casoEFD{
		{nome: "regular", entrada: base, cnpj: "11222333000181"},
		{nome: "icms_recolher_sem_guia", entrada: semCredito, cnpj: "11222333000181"},
		{nome: "icms_recolher_com_guia", entrada: comGuia, cnpj: "11222333000181"},
		{nome: "pendencia_do_contador", entrada: base, nPend: 2, cnpj: "11222333000181"},
		{nome: "avisos_e_bloqueio_da_coleta", entrada: base, pend: aviso, cnpj: "11222333000181"},
		{nome: "validacao_acusa", entrada: semEstab, cnpj: ""},
	}
}

type notaLegado struct {
	modelo, serie, tipo int
	numero              int64
	status, chave       string
	dt, ds              time.Time
	v                   [6]string // vDoc, vProd, vDesc, vFrt, vSeg, vOut
	t                   [7]string // bc, icms, bcst, st, ipi, pis, cof
	modalidade          *int
}

func notasLegado() []notaLegado {
	mod := 1
	dt := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	ds := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	return []notaLegado{
		{55, 1, 1, 10, "autorizada", strings.Repeat("1", 44), dt, ds, [6]string{"100.50", "90", "1.5", "5", "2", "5"}, [7]string{"90", "16.2", "10", "3", "4", "1.5", "6.9"}, &mod},
		{65, 2, 0, 3, "cancelada", "", dt, dt, [6]string{"0", "0", "0", "0", "0", "0"}, [7]string{"0", "0", "0", "0", "0", "0", "0"}, nil},
		{55, 3, 1, 99999999999, "denegada", strings.Repeat("9", 44), ds, dt, [6]string{"1", "1", "0", "0", "0", "0"}, [7]string{"0", "0", "0", "0", "0", "0", "0"}, nil},
		{55, 1, 0, 7, "outra", strings.Repeat("5", 44), dt, dt, [6]string{"2", "2", "0", "0", "0", "0"}, [7]string{"0", "0", "0", "0", "0", "0", "0"}, nil},
	}
}

type casoContrib struct {
	nome    string
	entrada sped.EntradaContrib
	pend    []sped.PendenciaSPED
	nPend   int
}

func entradaContribGolden() sped.EntradaContrib {
	ini := goldenMes
	fim := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	cnpj := "11222333000181"
	venda := sped.ContribItem{Num: 1, CodItem: "A1", Descr: "Arroz", Unid: "UN", Qtd: dec("2"), VlItem: dec("1000"), CSTICMS: "000", CFOP: "5102", BCICMS: dec("1000"), AliqICMS: dec("18"), VlICMS: dec("180"),
		CSTPIS: "01", BCPIS: dec("820"), AliqPIS: dec("1.65"), VlPIS: dec("13.53"), CSTCofins: "01", BCCofins: dec("820"), AliqCof: dec("7.6"), VlCofins: dec("62.32")}
	compra := sped.ContribItem{Num: 1, CodItem: "A1", Descr: "Arroz", Unid: "UN", Qtd: dec("5"), VlItem: dec("400"), CSTICMS: "000", CFOP: "1102",
		CSTPIS: "50", BCPIS: dec("400"), AliqPIS: dec("1.65"), VlPIS: dec("6.60"), CSTCofins: "50", BCCofins: dec("400"), AliqCof: dec("7.6"), VlCofins: dec("30.40")}
	srv := sped.ContribItem{Num: 1, CodItem: "SRV", Descr: "Serviço", VlItem: dec("2000"), CSTPIS: "01", BCPIS: dec("2000"), AliqPIS: dec("1.65"), VlPIS: dec("33.00"), CSTCofins: "01", BCCofins: dec("2000"), AliqCof: dec("7.6"), VlCofins: dec("152.00")}
	return sped.EntradaContrib{Ini: ini, Fim: fim,
		Matriz:   sped.Estabelecimento{Nome: "Matriz Ltda", CNPJ: cnpj, UF: "BA", CodMun: "2927408"},
		Contador: sped.Contador{Nome: "Contador Teste", CPF: "11144477735", CRC: "BA-000123"},
		Estabs:   []sped.ContribEstab{{CNPJ: cnpj, Nome: "Matriz Ltda", UF: "BA", IE: "123", CodMun: "2927408"}},
		Participantes: []sped.Participante{{Cod: "99999999000191", Nome: "Cliente", CNPJ: "99999999000191", CodMun: "2927408"},
			{Cod: "44555666000100", Nome: "Fornecedor", CNPJ: "44555666000100", CodMun: "2927408"}},
		Produtos: []sped.Produto{{Cod: "A1", Descr: "Arroz", Unid: "UN", NCM: "10063021"}, {Cod: "SRV", Descr: "Serviço", Unid: "UN", Tipo: "09"}},
		Docs: []sped.ContribDoc{
			{CNPJ: cnpj, Oper: "1", Emit: "0", CodPart: "99999999000191", Mod: "55", Sit: "00", Ser: "1", Num: "10", Chave: strings.Repeat("1", 44), DtDoc: ini, DtES: ini, VlDoc: dec("1000"), VlMerc: dec("1000"), IndFrt: "9", Itens: []sped.ContribItem{venda}},
			{CNPJ: cnpj, Oper: "1", Emit: "0", Mod: "55", Sit: "02", Ser: "1", Num: "11", Chave: strings.Repeat("1", 44), IndFrt: "9"},
			{CNPJ: cnpj, Oper: "0", Emit: "1", CodPart: "44555666000100", Mod: "55", Sit: "00", Ser: "1", Num: "20", Chave: strings.Repeat("2", 44), DtDoc: ini, DtES: ini, VlDoc: dec("400"), VlMerc: dec("400"), IndFrt: "9", Itens: []sped.ContribItem{compra}},
		},
		Servicos: []sped.ContribServico{{CNPJ: cnpj, CodPart: "99999999000191", Sit: "00", Ser: "1", Num: "7", Chave: "ABC123", DtDoc: ini, VlDoc: dec("2000"), BCPIS: dec("2000"), PIS: dec("33"), BCCofins: dec("2000"), Cofins: dec("152"), Item: srv}},
		F100:     []sped.ContribF100{{CNPJ: cnpj, Oper: "0", Dt: ini, VlOper: dec("500"), CSTPIS: "50", BCPIS: dec("500"), AliqPIS: dec("1.65"), VlPIS: dec("8.25"), CSTCofins: "50", BCCofins: dec("500"), AliqCof: dec("7.6"), VlCofins: dec("38.00"), Nat: "05", CodCta: "4.1.01", Desc: "Aluguel da loja"}},
		Params:   sped.ParamsContrib{CodRecPIS: "691201", CodRecCofins: "585601", NatRec: map[string]string{"04": "401"}, Contas: sped.ContribContas{Receita: "3.1.01", Servicos: "3.1.02", Compras: "1.1.05", Despesa: "4.1.01"}},
	}
}

func casosContrib() []casoContrib {
	base := entradaContribGolden()
	semCNPJ := entradaContribGolden()
	semCNPJ.Matriz.CNPJ, semCNPJ.Contador.CRC = "", ""
	aviso := []sped.PendenciaSPED{{Gravidade: sped.Aviso, Codigo: "x_aviso", Texto: "Aviso da coleta."}, {Gravidade: sped.Bloqueante, Codigo: "x_bloq", Texto: "Bloqueio da coleta."}}
	return []casoContrib{
		{nome: "regular", entrada: base},
		{nome: "pendencia_do_contador", entrada: base, nPend: 1},
		{nome: "avisos_e_bloqueio_da_coleta", entrada: base, pend: aviso},
		{nome: "validacao_acusa", entrada: semCNPJ},
	}
}

// ---------- o roteiro NOVO contra o dourado ----------

// executar faz o que gerarArquivoSPED faz depois da coleta, sem banco e sem armazenamento.
func executar(esp especificacaoSPED, parte parteSPED, nPend int, gravar bool) saidaGolden {
	p := struct{ Nome string }{"Contador Teste"}
	m := esp.montar(goldenMes, p.Nome, parte, nPend, goldenID)
	out := saidaGolden{Conferiu: m.g}
	if !gravar {
		return out
	}
	m.selar()
	if m.g.Gerado {
		out.Conteudo = string(m.arq.Conteudo)
	}
	pj, _ := json.Marshal(m.g.Pendencias)
	rj, _ := json.Marshal(m.g.Resumo)
	out.Geracao, out.Chave, out.Pendencia, out.Resumo = m.g, m.chave, string(pj), string(rj)
	out.Auditoria = esp.auditoriaDe(m.g)
	return out
}

func TestSPEDEFDIgualAoRoteiroAntigo(t *testing.T) {
	s := &Service{}
	for _, c := range casosEFD() {
		t.Run(c.nome, func(t *testing.T) {
			esp := s.especificacaoEFD(ContabParamsSPED{LojaID: goldenLoj, Competencia: "2026-10"})
			parte := parteEFD(coletado{entrada: c.entrada, pendentes: c.pend, cnpj: c.cnpj})
			compararGolden(t, "efd_"+c.nome, executar(esp, parte, c.nPend, true))
		})
	}
}

func TestSPEDContribIgualAoRoteiroAntigo(t *testing.T) {
	s := &Service{}
	for _, c := range casosContrib() {
		t.Run(c.nome, func(t *testing.T) {
			esp := s.especificacaoContrib(ContabParamsContrib{Competencia: "2026-10"})
			parte := parteContrib(coletadoContrib{entrada: c.entrada, pendentes: c.pend})
			compararGolden(t, "contrib_"+c.nome, executar(esp, parte, c.nPend, true))
		})
	}
}

// Conferir (gravar = false) devolve a geração sem Gerado, SHA256 nem Bytes: a mesma do dourado, no campo `conferiu`.
func TestSPEDConferirNaoSela(t *testing.T) {
	s := &Service{}
	esp := s.especificacaoEFD(ContabParamsSPED{LojaID: goldenLoj, Competencia: "2026-10"})
	got := executar(esp, parteEFD(coletado{entrada: entradaEFD(), cnpj: "11222333000181"}), 0, false)
	if got.Conferiu.Gerado || got.Conferiu.SHA256 != "" || got.Conferiu.Bytes != 0 {
		t.Fatalf("conferir não pode selar: %+v", got.Conferiu)
	}
}

func notaDeLegado(n notaLegado) linhaNotaSPED {
	return linhaNotaSPED{modelo: n.modelo, serie: n.serie, tipo: n.tipo, numero: n.numero, status: n.status, chave: n.chave, dt: n.dt, ds: n.ds,
		vDoc: dec(n.v[0]), vProd: dec(n.v[1]), vDesc: dec(n.v[2]), vFrt: dec(n.v[3]), vSeg: dec(n.v[4]), vOut: dec(n.v[5]),
		bc: dec(n.t[0]), icms: dec(n.t[1]), bcst: dec(n.t[2]), st: dec(n.t[3]), ipi: dec(n.t[4]), pis: dec(n.t[5]), cof: dec(n.t[6])}
}

func TestDocDaNotaIgualAoDeAntes(t *testing.T) {
	var efd []sped.Documento
	var ctr []sped.ContribDoc
	for i, n := range notasLegado() {
		d := docDaNota(notaDeLegado(n))
		e := d.efd()
		if n.modalidade != nil { // só a EFD ICMS/IPI lê a modalidade do frete (coleta.go)
			e.IndFrt = fmt.Sprint(*n.modalidade)
		}
		efd = append(efd, e)
		c := d.contrib()
		c.Devolucao = i%2 == 0 // só a Contribuições lê a devolução (contrib.go)
		ctr = append(ctr, c)
	}
	compararGolden(t, "notas_efd", efd)
	compararGolden(t, "notas_contrib", ctr)
}
