package notas

import (
	"strings"
	"testing"
	"unicode/utf8"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/num"
)

func difalEntrada(crt int, sit, ufOrig, ufDest string) EntradaCalculo {
	rg := regra(sit, "49")
	rg.ICMS.PartilhaInterestadual = true
	if crt == 3 {
		rg.ICMS.Aliquota = "12"
	}
	e := entrada(crt, rg)
	e.Quantidade, e.ValorUnit, e.Desconto = dd("1"), dd("5998"), dd("0")
	e.Interestadual, e.ConsumidorFinal, e.NaoContribuinte = true, true, true
	e.UFOrigem, e.UFDestino = ufOrig, ufDest
	return e
}

func TestDIFALTabelaCompleta(t *testing.T) {
	if len(tabelaDIFALUFs) != 27 {
		t.Fatalf("a tabela deve ter as 27 UFs, tem %d", len(tabelaDIFALUFs))
	}
	for uf, d := range tabelaDIFALUFs {
		if !num.DecOuZero(d.Interna).IsPositive() {
			t.Fatalf("%s sem alíquota interna", uf)
		}
	}
}

// BA -> PE, consumidor final (exemplo do GestãoClick, nota 21 da RDM): 6102, ICMS 12%, UF destino pela alíquota de PE.
func TestDIFALTabelaBaseUnicaBAParaPE(t *testing.T) {
	e := difalEntrada(3, "00", "BA", "PE")
	e.Regra.ICMS.AliquotaDestino = "18" // sobreposição do grupo, como o GC usa 18% em PE
	r := CalcularItem(e)
	if len(r.BloqueiosEmissao) > 0 || r.DIFAL == nil {
		t.Fatalf("%+v", r)
	}
	if r.ICMS.Valor != "719.76" || r.DIFAL.ValorDestino != "359.88" || r.DIFAL.Base != "5998.00" || r.DIFAL.AliquotaDestino != "18.0000" {
		t.Fatalf("esperado ICMS 719,76 e UF destino 359,88 (6%% da base): %+v", r.DIFAL)
	}
	// Sem sobreposição: vale a tabela (PE 20,5%): 8,5% de 5998 = 509,83.
	e.Regra.ICMS.AliquotaDestino = ""
	r = CalcularItem(e)
	if r.DIFAL == nil || r.DIFAL.AliquotaDestino != "20.5000" || r.DIFAL.ValorDestino != "509.83" {
		t.Fatalf("alíquota da tabela: %+v", r.DIFAL)
	}
}

func TestDIFALBaseDuplaPorDentro(t *testing.T) {
	e := difalEntrada(3, "00", "BA", "MG")
	e.Regra.ICMS.BaseDIFAL = "dupla"
	e.Quantidade, e.ValorUnit = dd("1"), dd("100")
	r := CalcularItem(e)
	if len(r.BloqueiosEmissao) > 0 || r.DIFAL == nil {
		t.Fatalf("%+v", r)
	}
	// MG 18%: vBCUFDest = 100 x 0,88 / 0,82 = 107,32; DIFAL = 107,32 x 18% - 12 = 7,32.
	if r.DIFAL.Base != "107.32" || r.DIFAL.ValorDestino != "7.32" {
		t.Fatalf("base dupla: %+v", r.DIFAL)
	}
	e.Regra.ICMS.BaseDIFAL = "x"
	if r := CalcularItem(e); r.DIFAL != nil || len(r.BloqueiosEmissao) == 0 {
		t.Fatal("base inválida deve bloquear")
	}
}

func TestDIFALFCPDaTabelaEOverride(t *testing.T) {
	e := difalEntrada(3, "00", "BA", "RJ")
	e.Quantidade, e.ValorUnit = dd("1"), dd("100")
	if r := CalcularItem(e); r.DIFAL == nil || r.DIFAL.ValorFCP != "0.00" || r.DIFAL.ValorDestino != "8.00" {
		t.Fatalf("sem fcp_destino_tabela o FCP é zero: %+v", r.DIFAL)
	}
	e.Regra.ICMS.FCPDestinoTabela = true
	r := CalcularItem(e)
	if r.DIFAL == nil || r.DIFAL.ValorFCP != "2.00" || r.DIFAL.AliquotaFCP != "2.0000" {
		t.Fatalf("FCP do RJ pela tabela: %+v", r.DIFAL)
	}
	e.Regra.ICMS.AliquotaFCP = "1"
	if r := CalcularItem(e); r.DIFAL.ValorFCP != "1.00" {
		t.Fatalf("o FCP do grupo prevalece: %+v", r.DIFAL)
	}
}

func TestDIFALContribuinteOuInternaNaoGera(t *testing.T) {
	e := difalEntrada(3, "00", "BA", "PE")
	e.NaoContribuinte = false
	if r := CalcularItem(e); r.DIFAL != nil {
		t.Fatal("contribuinte destinatário não gera ICMSUFDest")
	}
	e = difalEntrada(3, "00", "BA", "BA")
	e.Interestadual = false
	e.Regra.ICMS.PartilhaInterestadual = false
	if r := CalcularItem(e); r.DIFAL != nil || len(r.BloqueiosEmissao) > 0 {
		t.Fatalf("%+v", r)
	}
}

// Decisão X-57 (a): o Simples Nacional nunca calcula DIFAL nem informa ICMSUFDest, mesmo com a opção ligada no grupo
// (antes, no X-56, a opção do grupo liberava o cálculo; a asserção antiga foi trocada pela decisão aprovada).
func TestDIFALSimplesNuncaCalcula(t *testing.T) {
	for _, partilha := range []bool{false, true} {
		e := difalEntrada(1, "102", "BA", "PE")
		e.Quantidade, e.ValorUnit = dd("1"), dd("100")
		e.Regra.ICMS.PartilhaInterestadual = partilha
		r := CalcularItem(e)
		if r.DIFAL != nil || len(r.BloqueiosEmissao) > 0 {
			t.Fatalf("Simples (partilha=%v) não informa DIFAL: %+v", partilha, r)
		}
		if partilha && len(r.Avisos) == 0 {
			t.Fatal("opção ligada no grupo do Simples deve gerar aviso de que foi ignorada")
		}
	}
}

func TestInfCplDIFALSimplesNaoEhCortadoPeloLimite(t *testing.T) {
	n := NotaFiscal{TipoOperacao: 1, Finalidade: 1, Destino: 2, ConsumidorFinal: true, Destinatario: &NotaDestinatario{IndicadorIE: 9}, InfoComplementar: strings.Repeat("a", 2500)}
	got := infoComplementar(n, 1)
	if utf8.RuneCountInString(got) > 2000 || !strings.HasSuffix(got, TextoDIFALSimples) {
		t.Fatalf("o texto da ADI fica inteiro no fim e o total cabe em 2000: %d %q", utf8.RuneCountInString(got), got[len(got)-70:])
	}
}

func TestInfCplDIFALSimples(t *testing.T) {
	n := NotaFiscal{TipoOperacao: 1, Finalidade: 1, Destino: 2, ConsumidorFinal: true, Destinatario: &NotaDestinatario{IndicadorIE: 9}, InfoComplementar: "Pedido 10"}
	if got := infoComplementar(n, 1); got != "Pedido 10 "+TextoDIFALSimples {
		t.Fatalf("Simples interestadual a consumidor final: %q", got)
	}
	if got := infoComplementar(n, 3); got != "Pedido 10" {
		t.Fatalf("regime normal não leva o texto: %q", got)
	}
	n.InfoComplementar = "x " + TextoDIFALSimples
	if got := infoComplementar(n, 1); got != n.InfoComplementar {
		t.Fatalf("não duplica o texto: %q", got)
	}
	n.InfoComplementar = ""
	for nome, alt := range map[string]func(*NotaFiscal){
		"interna": func(n *NotaFiscal) { n.Destino = 1 }, "contribuinte": func(n *NotaFiscal) { n.Destinatario.IndicadorIE = 1 },
		"não consumidor final": func(n *NotaFiscal) { n.ConsumidorFinal = false }, "entrada": func(n *NotaFiscal) { n.TipoOperacao = 0 },
	} {
		c := n
		d := *n.Destinatario
		c.Destinatario = &d
		alt(&c)
		if got := infoComplementar(c, 1); got != "" {
			t.Fatalf("%s: não leva o texto, veio %q", nome, got)
		}
	}
	if got := infoComplementar(n, 1); got != TextoDIFALSimples {
		t.Fatalf("sem texto livre: %q", got)
	}
}

// Decisão X-57 (b): PA usa base dupla por padrão (Lei PA 8.315/2015, arts. 6 e 7); as demais UFs, base única.
func TestDIFALPABaseDuplaAutomatica(t *testing.T) {
	e := difalEntrada(3, "00", "BA", "PA")
	e.Quantidade, e.ValorUnit = dd("1"), dd("100")
	r := CalcularItem(e)
	if len(r.BloqueiosEmissao) > 0 || r.DIFAL == nil {
		t.Fatalf("%+v", r)
	}
	// PA 19%: vBCUFDest = 100 x 0,88 / 0,81 = 108,64; DIFAL = 108,64 x 19% - 12 = 8,64.
	if r.DIFAL.Base != "108.64" || r.DIFAL.ValorDestino != "8.64" {
		t.Fatalf("PA em base dupla: %+v", r.DIFAL)
	}
	e.Regra.ICMS.BaseDIFAL = "unica" // o grupo ainda sobrepõe
	if r := CalcularItem(e); r.DIFAL == nil || r.DIFAL.Base != "100.00" || r.DIFAL.ValorDestino != "7.00" {
		t.Fatalf("grupo em base única: %+v", r.DIFAL)
	}
	for uf := range tabelaDIFALUFs {
		want := BaseUnica
		if uf == "PA" {
			want = BaseDupla
		}
		if got, _ := DadosDIFALUF(uf); got.Base != want {
			t.Fatalf("%s: base %s, esperado %s", uf, got.Base, want)
		}
	}
	if d, _ := DadosDIFALUF("PA"); d.Base != BaseDupla {
		t.Fatal("PA: base dupla esperada")
	}
}

// Resolução do Senado 13/2012 (rejeição 697): 4% só para importado (origens 1, 2, 3, 8); 7% ou 12% nos demais casos.
func TestDIFALAliquotaInterestadualPorOrigem(t *testing.T) {
	for _, c := range []struct {
		origem   int
		aliquota string
		ok       bool
	}{{0, "12", true}, {0, "7", true}, {0, "4", false}, {1, "4", true}, {1, "12", false}, {2, "4", true}, {3, "4", true}, {8, "4", true}, {8, "7", false}, {5, "4", false}, {6, "12", true}} {
		e := difalEntrada(3, "00", "BA", "PE")
		e.Regra.ICMS.Aliquota = c.aliquota
		o := c.origem
		e.OrigemItem = &o
		r := CalcularItem(e)
		if ok := r.DIFAL != nil && len(r.BloqueiosEmissao) == 0; ok != c.ok {
			t.Fatalf("origem %d, %s%%: emitível=%v, esperado %v (%v)", c.origem, c.aliquota, ok, c.ok, r.BloqueiosEmissao)
		}
	}
}

func TestAliquotaInterestadualPadrao(t *testing.T) {
	for _, c := range []struct {
		o, d string
		og   int
		want string
	}{{"BA", "PE", 0, "12"}, {"SP", "BA", 0, "7"}, {"SP", "MG", 0, "12"}, {"MG", "ES", 0, "7"}, {"ES", "BA", 0, "12"}, {"SP", "BA", 2, "4"}} {
		if g := AliquotaInterestadualPadrao(c.o, c.d, c.og); g != c.want {
			t.Fatalf("%s->%s origem %d: %s, esperado %s", c.o, c.d, c.og, g, c.want)
		}
	}
}

// Fixa as 27 alíquotas internas de 2026 aprovadas em 30/11/2026 (X-57; fonte: barbieriadvogados.com.br/tabela-icms-2026,
// que cita a lei de cada UF); mudar a tabela exige mudar aqui e aumentar TabelaDIFALVersao.
func TestDIFALTabelaAliquotasConferidas(t *testing.T) {
	esperado := map[string]string{
		"AC": "19", "AL": "20.5", "AM": "20", "AP": "18", "BA": "20.5", "CE": "20", "DF": "20", "ES": "17", "GO": "19",
		"MA": "23", "MG": "18", "MS": "17", "MT": "17", "PA": "19", "PB": "20", "PE": "20.5", "PI": "22.5", "PR": "19.5",
		"RJ": "20", "RN": "20", "RO": "19.5", "RR": "20", "RS": "17", "SC": "17", "SE": "19", "SP": "18", "TO": "20",
	}
	if len(esperado) != 27 || len(tabelaDIFALUFs) != 27 {
		t.Fatalf("27 UFs esperadas: pinadas %d, tabela %d", len(esperado), len(tabelaDIFALUFs))
	}
	for uf, want := range esperado {
		if got := num.DecOuZero(tabelaDIFALUFs[uf].Interna); !got.Equal(num.DecOuZero(want)) {
			t.Fatalf("%s: alíquota interna %s, esperado %s", uf, got, want)
		}
		if uf != "RJ" && tabelaDIFALUFs[uf].FCP != "" {
			t.Fatalf("%s: só o RJ tem FCP geral; os demais são por produto", uf)
		}
	}
	if !num.DecOuZero(tabelaDIFALUFs["RJ"].FCP).Equal(num.DecOuZero("2")) {
		t.Fatal("RJ: FECP de 2% esperado")
	}
	if TabelaDIFALVersao != "2026.11c" {
		t.Fatalf("versão da tabela: %s", TabelaDIFALVersao)
	}
}

// nota-55: as retenções federais aparecem nas informações complementares (IN SRF 459/2004 e IN RFB 1.234/2012); sem valor, o
// texto é o de sempre.
func TestInfCplRetencoesFederais(t *testing.T) {
	n := NotaFiscal{InfoComplementar: "Pedido 10"}
	for _, r := range []*fiscal.RetencoesFederaisNFe{nil, {}, {PIS: "0", BaseIRRF: "100.00"}} {
		n.RetencoesFederais = r
		if got := infoComplementar(n, 3); got != "Pedido 10" {
			t.Fatalf("sem valor retido o texto não muda: %q", got)
		}
	}
	n.RetencoesFederais = &fiscal.RetencoesFederaisNFe{PIS: "0.65", COFINS: "3.00", CSLL: "1.00", BaseIRRF: "100.00", IRRF: "1.50"}
	linha := "Retenções na fonte: PIS R$ 0,65; COFINS R$ 3,00; CSLL R$ 1,00; IRRF R$ 1,50 (base R$ 100,00)."
	if got := infoComplementar(n, 3); got != "Pedido 10 "+linha {
		t.Fatalf("com retenção: %q", got)
	}
	// O limite de 2000 corta o texto livre, nunca a linha nem o texto da ADI.
	n.InfoComplementar = strings.Repeat("a", 2500)
	n.TipoOperacao, n.Finalidade, n.Destino, n.ConsumidorFinal, n.Destinatario = 1, 1, 2, true, &NotaDestinatario{IndicadorIE: 9}
	got := infoComplementar(n, 1)
	if utf8.RuneCountInString(got) > 2000 || !strings.HasSuffix(got, linha+" "+TextoDIFALSimples) {
		t.Fatalf("o fim fica inteiro: %d %q", utf8.RuneCountInString(got), got)
	}
}
