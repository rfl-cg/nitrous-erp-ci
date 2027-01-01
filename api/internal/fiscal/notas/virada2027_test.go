package notas

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/ibscbs"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/num"
	"nitrous/api/migrations"
)

// V27-01 e V27-02, com datas fixas no fuso da loja: a virada é a data de emissão da nota.

var datasDe2027 = map[string]time.Time{
	"virada": time.Date(2027, 1, 1, 0, 0, 0, 0, brtVirada),
	"junho":  time.Date(2027, 6, 15, 10, 0, 0, 0, brtVirada),
	"2028":   time.Date(2028, 3, 10, 10, 0, 0, 0, brtVirada),
}

func TestViradaPISCOFINSSomemDoCalculo(t *testing.T) {
	for _, crt := range []int{1, 3} {
		r := regraVirada("00", "01", func(r *RegraTributacao) { r.ICMS.Aliquota, r.PIS.Aliquota, r.COFINS.Aliquota = "18", "1.65", "7.6" })
		if crt == 1 {
			r = regraVirada("102", "99", func(r *RegraTributacao) { r.PIS.Aliquota, r.COFINS.Aliquota = "0.65", "3" })
		}
		e := entrada(crt, r)
		e.Emissao = time.Date(2026, 12, 31, 23, 59, 59, 0, brtVirada)
		antes := CalcularItem(e)
		if !num.DecOuZero(antes.PIS.Valor).IsPositive() || !num.DecOuZero(antes.COFINS.Valor).IsPositive() || antes.PIS.Situacao == "" {
			t.Fatalf("CRT %d: 2026 perdeu o PIS/Cofins: %+v %+v", crt, antes.PIS, antes.COFINS)
		}
		for nome, data := range datasDe2027 {
			e.Emissao = data
			got := CalcularItem(e)
			if got.PIS != pcVazio("") || got.COFINS != pcVazio("") {
				t.Fatalf("CRT %d %s: PIS %+v Cofins %+v", crt, nome, got.PIS, got.COFINS)
			}
			if got.ICMS != antes.ICMS {
				t.Fatalf("CRT %d %s: o ICMS mudou: %+v", crt, nome, got.ICMS)
			}
			if tot := SomarTotais([]LinhaTotais{{Impostos: got}}); !tot.PIS.IsZero() || !tot.COFINS.IsZero() {
				t.Fatalf("CRT %d %s: totais %s %s", crt, nome, tot.PIS, tot.COFINS)
			}
		}
	}
}

// xmlVirada converte o rascunho do caso com a data de envio informada, como a emissão faz.
func xmlVirada(t *testing.T, c casoVirada, envio time.Time) string {
	t.Helper()
	n, cfg := notaVirada(c, func(c casoVirada, e EntradaCalculo) ImpostosItem {
		e.Emissao = c.emissao
		return CalcularItem(e)
	})
	n.Emissao = envio
	return retratoVirada(t, n, cfg)
}

func TestViradaRascunhoEnviadoEm2027SaiSemPISCOFINS(t *testing.T) {
	for _, c := range casosVirada() {
		for nome, envio := range datasDe2027 {
			if c.uf == "AC" { // meia-noite no Acre
				envio = envio.Add(2 * time.Hour)
			}
			// Rascunho calculado em 2026 (com PIS) e rascunho calculado já em 2027: o XML é o mesmo, sem os grupos.
			for _, calculado := range []time.Time{c.emissao, envio} {
				c.emissao = calculado
				_, xml, _ := strings.Cut(xmlVirada(t, c, envio), "\n")
				if strings.Contains(xml, "ERRO XML") {
					t.Fatalf("%s %s: %s", c.nome, nome, xml)
				}
				if strings.Contains(xml, "<PIS>") || strings.Contains(xml, "<COFINS>") || !strings.Contains(xml, "<vPIS>0.00</vPIS><vCOFINS>0.00</vCOFINS>") {
					t.Fatalf("%s %s: PIS/Cofins depois de 2027:\n%s", c.nome, nome, xml)
				}
			}
		}
	}
}

func TestViradaUsaOFusoDaLoja(t *testing.T) {
	// 00h de Brasília do dia 01/01/2027 ainda é 22h de 31/12/2026 no Acre: o dhEmi é de 2026 e o PIS continua.
	c := casoVirada{nome: "ac", crt: 3, modelo: NFe, uf: "AC", ufDestino: "AC", emissao: time.Date(2026, 12, 20, 10, 0, 0, 0, brtVirada), finalidade: 1,
		regras: []RegraTributacao{regraVirada("00", "01", func(r *RegraTributacao) { r.ICMS.Aliquota, r.PIS.Aliquota = "19", "1.65" })}}
	xml := xmlVirada(t, c, time.Date(2027, 1, 1, 0, 0, 0, 0, brtVirada))
	if !strings.Contains(xml, "<dhEmi>2026-12-31T22:00:00-05:00</dhEmi>") || !strings.Contains(xml, "<PIS>") {
		t.Fatalf("fuso da loja ignorado:\n%s", xml)
	}
	if d := dataRTC(FiscalConfig{FiscalConfigDados: FiscalConfigDados{CRT: 3, UF: "AC"}}, time.Date(2027, 1, 1, 0, 0, 0, 0, brtVirada)); d.Format("2006-01-02") != "2026-12-31" {
		t.Fatal("data do fato gerador:", d)
	}
}

func TestViradaRascunhoDe2027EnviadoAntesPedeRecalculo(t *testing.T) {
	c := casosVirada()[0]
	c.emissao = time.Date(2027, 1, 2, 10, 0, 0, 0, brtVirada)
	got := xmlVirada(t, c, time.Date(2026, 12, 30, 10, 0, 0, 0, brtVirada))
	if !strings.Contains(got, "salve o rascunho novamente para calcular o PIS e a Cofins") {
		t.Fatal(got)
	}
}

func TestViradaDevolucaoDeVendaDe2026MantemOIBSCBSDaOrigem(t *testing.T) {
	cfg := FiscalConfig{FiscalConfigDados: FiscalConfigDados{CRT: 3, UF: "BA", IBSCBSModo: modoEmitir}}
	it := NotaItem{Ordem: 1, Impostos: ImpostosItem{IBSCBS: IBSCBSItem{Situacao: "000", Classificacao: "000001", Estado: string(ibscbs.Calculado), Emite: true, DataFatoGerador: "2026-12-20"}}}
	envio := time.Date(2027, 1, 5, 10, 0, 0, 0, brtVirada)
	f := &problemas{}
	if g := ibscbsParaMotor(it, cfg, envio, true, f); g == nil || len(f.lista) != 0 {
		t.Fatalf("devolução: %v %v", g, f.lista)
	}
	f = &problemas{}
	if g := ibscbsParaMotor(it, cfg, envio, false, f); g != nil || len(f.lista) != 1 {
		t.Fatalf("venda calculada em 2026 precisa recalcular: %v %v", g, f.lista)
	}
}

func TestViradaAliquotasOficiais(t *testing.T) {
	urls := dbtest.Exigir(t)
	ctx := context.Background()
	dbtest.Travar(t, urls.Admin)
	if err := db.Migrate(ctx, urls.Admin, migrations.FS); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, urls.App)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ref, err := ibscbs.Carregar(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	regraDe := func(cbs, uf, mun string) RegraIBSCBS {
		return RegraIBSCBS{Situacao: "000", Classificacao: "000001", CBS: AliquotaIBS{Aliquota: cbs}, IBSEstadual: AliquotaIBS{Aliquota: uf}, IBSMunicipal: AliquotaIBS{Aliquota: mun}}
	}
	for _, c := range []struct {
		nome, data   string
		regra        RegraIBSCBS
		cbs, uf, mun string // "" = o motor vai pedir (REG-037)
		aviso        string
	}{
		{nome: "regra com os testes de 2026", data: "2027-01-01", regra: regraDe("0.9", "0.1", ""), cbs: "10.4", uf: "0.05", mun: "0.05"},
		{nome: "regra em branco, junho", data: "2027-06-15", regra: regraDe("", "", "0"), cbs: "10.4", uf: "0.05", mun: "0.05"},
		{nome: "testes escritos com zeros", data: "2027-06-15", regra: regraDe("0.90", "0.10", "0.00"), cbs: "10.4", uf: "0.05", mun: "0.05"},
		{nome: "alíquota da loja vale", data: "2027-06-15", regra: regraDe("8.8", "0.05", "0.05"), cbs: "8.8", uf: "0.05", mun: "0.05", aviso: "diferente da oficial de 2027 (10,4%)"},
		{nome: "2028 sem CBS publicada", data: "2028-03-10", regra: regraDe("0.9", "0.1", ""), aviso: "a alíquota oficial da CBS de 2028 ainda não está no Nitrous"},
		{nome: "2028 com a CBS informada", data: "2028-03-10", regra: regraDe("8.5", "", ""), cbs: "8.5", uf: "0.05", mun: "0.05"},
	} {
		a, faltam, alertas := aliquotasNominais(ref, c.regra, c.regra.Classificacao, "BA", 2927408, c.data, false)
		avisos := append(faltam, alertas...)
		if c.cbs == "" {
			if a != nil {
				t.Errorf("%s: era para faltar alíquota: %+v", c.nome, a)
			}
		} else if a == nil || a.CBS.String() != c.cbs || a.IBSUF.String() != c.uf || a.IBSMun.String() != c.mun {
			t.Errorf("%s: %+v (%v)", c.nome, a, avisos)
		}
		if c.aviso == "" && len(avisos) != 0 || c.aviso != "" && !slices.ContainsFunc(avisos, func(s string) bool { return strings.Contains(s, c.aviso) }) {
			t.Errorf("%s: avisos %v", c.nome, avisos)
		}
		if a == nil {
			continue
		}
		res := ref.CalcularItem(ibscbs.Contexto{Data: c.data, UF: "BA", Municipio: 2927408, Modelo: 55},
			ibscbs.Item{Numero: 1, CST: "000", CClassTrib: "000001", NCM: "61091000", Base: dd("1000"), Quantidade: dd("1"), Aliquotas: a})
		if res.Estado != ibscbs.Calculado {
			t.Errorf("%s: %s %+v", c.nome, res.Estado, res.Erros)
		} else if quer := a.CBS.Mul(dd("10")); !res.CBS.Valor.Equal(quer) {
			t.Errorf("%s: CBS %s, quer %s", c.nome, res.CBS.Valor, quer)
		}
	}
	// Classe sem alíquota (suspensão): a regra em branco ou com os testes de 2026 leva zero; classe de alíquota própria diz o que informar.
	for _, r := range []RegraIBSCBS{regraDe("", "", ""), regraDe("0.9", "0.1", "0")} {
		a, faltam, alertas := aliquotasNominais(ref, r, "550020", "BA", 2927408, "2027-03-10", false)
		if a == nil || !a.CBS.IsZero() || !a.IBSUF.IsZero() || !a.IBSMun.IsZero() || len(faltam)+len(alertas) != 0 {
			t.Errorf("sem alíquota: %+v %v %v", a, faltam, alertas)
		}
	}
	if a, faltam, _ := aliquotasNominais(ref, regraDe("", "", ""), "010001", "BA", 2927408, "2027-03-10", false); a != nil || !strings.Contains(strings.Join(faltam, " "), "usa alíquota própria: informe a alíquota da CBS") {
		t.Errorf("alíquota própria: %+v %v", a, faltam)
	}
	// A explicação de um cálculo preenche o que ficou em branco com a oficial.
	a := completarComOficiais(ref, nil, ExplicarIBSCBSInput{UF: "BA"}, "000001", 2927408, "2027-03-10")
	if a == nil || a.CBS.String() != "10.4" || a.IBSUF.String() != "0.05" || a.IBSMun.String() != "0.05" {
		t.Fatalf("explicação: %+v", a)
	}
	// Classe sem alíquota: a explicação leva zero no que ficou em branco, como a nota; o informado fica.
	sem := completarComOficiais(ref, nil, ExplicarIBSCBSInput{UF: "BA"}, "550020", 2927408, "2027-03-10")
	if sem == nil || sem.CBS == nil || !sem.CBS.IsZero() || sem.IBSUF == nil || !sem.IBSUF.IsZero() || sem.IBSMun == nil || !sem.IBSMun.IsZero() {
		t.Fatalf("explicação sem alíquota: %+v", sem)
	}
	informada := dd("10.4")
	if a := completarComOficiais(ref, &ibscbs.AliquotasNominais{CBS: &informada}, ExplicarIBSCBSInput{UF: "BA", AliquotaCBS: "10.4"}, "550020", 2927408, "2027-03-10"); a.CBS.String() != "10.4" || !a.IBSUF.IsZero() {
		t.Fatalf("a informada vale: %+v", a)
	}
	if completarComOficiais(ref, nil, ExplicarIBSCBSInput{UF: "BA"}, "000001", 2927408, "2026-12-31") != nil {
		t.Fatal("2026 não recebe alíquota nominal (REG-036)")
	}
}

var antesDaVirada = time.Date(2026, 12, 24, 10, 0, 0, 0, brt)

func TestViradaAvisoDaLoja(t *testing.T) {
	regime, regular := 0, 1
	depois := time.Date(2027, 3, 1, 0, 0, 0, 0, brt)
	for _, c := range []struct {
		nome string
		cfg  FiscalConfigDados
		quer string
	}{
		{"regime normal depois da virada", FiscalConfigDados{CRT: 3, IBSCBSModo: "informativo"}, avisoViradaNormalDepois},
		{"Simples depois do prazo", FiscalConfigDados{CRT: 1, IBSCBSModo: "informativo"}, avisoViradaSimplesDepois},
		{"Simples no regime regular", FiscalConfigDados{CRT: 1, IBSCBSModo: modoEmitir, IBSCBSRegime: &regular}, avisoViradaRegular},
		{"sublimite depois do prazo", FiscalConfigDados{CRT: 2, IBSCBSModo: "informativo"}, avisoViradaSublimiteDepois},
	} {
		if got := avisosVirada(FiscalConfig{FiscalConfigDados: c.cfg}, depois); !slices.Equal(got, []string{c.quer}) {
			t.Errorf("%s: %v", c.nome, got)
		}
	}
	for _, c := range []struct {
		crt            int
		modo, ibs, cbs string
		quer           string
	}{
		{crt: 3, modo: "informativo", quer: avisoViradaNormal},
		{crt: 3, modo: "nenhum", quer: avisoViradaNormal},
		{crt: 3, modo: modoEmitir},
		{crt: 2, modo: "informativo", quer: avisoViradaSublimite},
		{crt: 2, modo: modoEmitir, quer: avisoViradaSublimCBS},
		{crt: 2, modo: modoEmitir, cbs: "1.2"},
		{crt: 1, modo: "informativo", quer: avisoViradaSimples},
		{crt: 1, modo: modoEmitir, quer: avisoViradaPGDAS},
		{crt: 1, modo: modoEmitir, ibs: "0.5", cbs: "1.2"},
	} {
		cfg := FiscalConfig{FiscalConfigDados: FiscalConfigDados{CRT: c.crt, IBSCBSModo: c.modo, IBSCBSSNPIBS: c.ibs, IBSCBSSNPCBS: c.cbs, IBSCBSRegime: &regime}}
		got := avisosVirada(cfg, antesDaVirada)
		if c.quer == "" && len(got) != 0 || c.quer != "" && !slices.Equal(got, []string{c.quer}) {
			t.Errorf("CRT %d %s: %v", c.crt, c.modo, got)
		}
	}
	hom := problemasVirada(FiscalConfig{FiscalConfigDados: FiscalConfigDados{CRT: 3}}, 2, antesDaVirada)
	prod := problemasVirada(FiscalConfig{FiscalConfigDados: FiscalConfigDados{CRT: 3}}, 1, antesDaVirada)
	if len(hom) != 1 || hom[0].CStat != 1115 || hom[0].Gravidade != gravAviso || len(prod) != 1 || prod[0].CStat != 0 {
		t.Fatalf("conferência: %+v %+v", hom, prod)
	}
}

// A data que só voltou da tela e é de um ano anterior vira a de agora; a digitada pela pessoa, a do mesmo ano e a de um ano adiante ficam.
func TestVirada57DataDeAnoPassado(t *testing.T) {
	gravada := time.Date(2026, 12, 31, 23, 50, 7, 0, brt)
	em2027, em2026 := time.Date(2027, 1, 2, 9, 0, 0, 0, brt), time.Date(2026, 12, 31, 23, 55, 0, 0, brt)
	for _, c := range []struct {
		digitada string
		agora    time.Time
		quer     bool
	}{
		{"2026-12-31T23:50", em2027, true},
		{gravada.Format(time.RFC3339), em2027, true},
		{"2026-12-30T10:00", em2027, false},
		{"2026-12-31T23:50", em2026, false},
		{"", em2027, false},
		{"ontem", em2027, false},
	} {
		if got := dataDeAnoPassado(gravada, c.digitada, c.agora, brt); got != c.quer {
			t.Errorf("dataDeAnoPassado(%q, %v) = %v", c.digitada, c.agora, got)
		}
	}
	// Loja no Amazonas: 23h30 de 31/12/2026 já é 2027 em Brasília, mas o rascunho é de 2026 e passa a valer a data de agora.
	noite := time.Date(2027, 1, 1, 0, 30, 0, 0, brt)
	if !dataDeAnoPassado(noite, noite.Format(time.RFC3339), em2027, fusoUF("AM")) || dataDeAnoPassado(noite, noite.Format(time.RFC3339), em2027, brt) {
		t.Error("o ano é o do fuso da loja")
	}
	if dataDeAnoPassado(em2027, em2027.Format(time.RFC3339), em2026, brt) {
		t.Error("data de um ano adiante só existe digitada")
	}
}

// A contingência que cruzaria o ano com o grupo do IBS/CBS não sai; a nota complementar de 2026 emitida em 2027 avisa.
func TestVirada57BordasDoAno(t *testing.T) {
	nf := fiscal.Nota{UF: "BA", Emissao: time.Date(2026, 12, 31, 23, 59, 0, 0, brt), Itens: []fiscal.Item{{IBSCBS: &fiscal.IBSCBS{Grupo: &fiscal.IBSCBSGrupo{}}}}}
	em2027 := time.Date(2027, 1, 1, 0, 1, 0, 0, brt)
	if !mudouDeAnoComIBSCBS(nf, em2027) || mudouDeAnoComIBSCBS(nf, nf.Emissao) {
		t.Fatal("virada da contingência")
	}
	nf.Itens[0].IBSCBS = nil
	if mudouDeAnoComIBSCBS(nf, em2027) {
		t.Fatal("sem IBS/CBS a contingência segue")
	}
	chave26, chave27 := "29261211222333000181550010000000011234567890", "29270111222333000181550010000000011234567890"
	n := NotaFiscal{Finalidade: 2, Emissao: em2027, NFeReferenciadas: []string{chave26}}
	if !complementarDe2026(n) {
		t.Fatal("complementar de 2026 devia avisar")
	}
	for _, m := range []func(*NotaFiscal){
		func(n *NotaFiscal) { n.NFeReferenciadas = []string{chave27} },
		func(n *NotaFiscal) { n.Finalidade = 1 },
		func(n *NotaFiscal) { n.Emissao = time.Date(2026, 12, 30, 0, 0, 0, 0, brt) },
	} {
		c := n
		m(&c)
		if complementarDe2026(c) {
			t.Errorf("não é complementar de 2026 em 2027: %+v", c)
		}
	}
}
