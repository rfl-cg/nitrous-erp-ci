package notas

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/num"
)

// Virada de 2027 (V27-01 e V27-02): nota com data de emissão até 31/12/2026 sai byte a byte como antes. Os dourados em
// testdata/virada57 foram gerados por este mesmo arquivo sobre o código da main (9cede7c61), antes do pacote. Não os regenere com
// o código novo.

var brtVirada = time.FixedZone("BRT", -3*3600)

type casoVirada struct {
	nome       string
	crt        int
	modelo     int
	uf         string // UF do emitente (muda o fuso do dhEmi)
	ufDestino  string
	emissao    time.Time
	finalidade int
	icmsFora   bool
	regras     []RegraTributacao
}

func regraVirada(icms, pis string, ajustar func(*RegraTributacao)) RegraTributacao {
	r := RegraTributacao{UFs: []string{}, ICMS: RegraICMS{Situacao: icms}, PIS: RegraPISCOFINS{Situacao: pis}, COFINS: RegraPISCOFINS{Situacao: pis},
		IBSCBS: RegraIBSCBS{Situacao: "000", Classificacao: "000001"}}
	if ajustar != nil {
		ajustar(&r)
	}
	return r
}

func casosVirada() []casoVirada {
	tributada := regraVirada("00", "01", func(r *RegraTributacao) {
		r.ICMS.Aliquota, r.ICMS.AliquotaFCP = "18", "2"
		r.IPI = RegraIPI{Situacao: "50", Aliquota: "5"}
		r.PIS.Aliquota, r.COFINS.Aliquota = "0.65", "3"
		r.TributosAprox = "13.45"
	})
	naoCumulativo := regraVirada("00", "01", func(r *RegraTributacao) {
		r.ICMS.Aliquota, r.PIS.Aliquota, r.COFINS.Aliquota = "20.5", "1.65", "7.6"
	})
	st := regraVirada("70", "49", func(r *RegraTributacao) {
		r.ICMS = RegraICMS{Situacao: "70", Aliquota: "18", Reducao: "10", MVA: "40", AliquotaST: "18"}
	})
	difal := regraVirada("00", "01", func(r *RegraTributacao) {
		r.ICMS.Aliquota, r.ICMS.AliquotaDestino, r.ICMS.PartilhaInterestadual = "12", "18", true
		r.PIS.Aliquota, r.COFINS.Aliquota = "1.65", "7.6"
	})
	monofasico := regraVirada("00", "04", func(r *RegraTributacao) { r.ICMS.Aliquota = "18" })
	sn := regraVirada("102", "49", nil)
	snNT := regraVirada("102", "07", nil)
	snCredito := regraVirada("101", "99", func(r *RegraTributacao) { r.ICMS.AliquotaCredito = "1.25" })

	dez := time.Date(2026, 12, 1, 10, 0, 0, 0, brtVirada)
	fim := time.Date(2026, 12, 31, 23, 59, 59, 0, brtVirada)
	// 23h30 no Acre (UTC−5) já é 01/01/2027 em Brasília, mas o dhEmi ainda é de 2026.
	fimAC := time.Date(2026, 12, 31, 23, 30, 0, 0, time.FixedZone("AC", -5*3600))

	var casos []casoVirada
	for _, q := range []struct {
		sufixo  string
		emissao time.Time
	}{{"dez", dez}, {"fim_do_ano", fim}} {
		for _, modelo := range []int{NFe, NFCe} {
			m, normais, simples := "nfe", []RegraTributacao{tributada, naoCumulativo, st, monofasico}, []RegraTributacao{sn, snNT, snCredito}
			if modelo == NFCe { // a NFC-e não aceita CST 70 nem CSOSN 101
				m, normais, simples = "nfce", []RegraTributacao{tributada, naoCumulativo, monofasico}, []RegraTributacao{sn, snNT}
			}
			casos = append(casos,
				casoVirada{nome: "normal_" + m + "_" + q.sufixo, crt: 3, modelo: modelo, uf: "BA", ufDestino: "BA", emissao: q.emissao, finalidade: 1,
					regras: normais},
				casoVirada{nome: "simples_" + m + "_" + q.sufixo, crt: 1, modelo: modelo, uf: "BA", ufDestino: "BA", emissao: q.emissao, finalidade: 1,
					regras: simples},
			)
		}
	}
	casos = append(casos,
		casoVirada{nome: "normal_difal", crt: 3, modelo: NFe, uf: "BA", ufDestino: "SP", emissao: dez, finalidade: 1, regras: []RegraTributacao{difal}},
		casoVirada{nome: "normal_icms_fora_da_base", crt: 3, modelo: NFe, uf: "BA", ufDestino: "BA", emissao: dez, finalidade: 1, icmsFora: true, regras: []RegraTributacao{naoCumulativo}},
		casoVirada{nome: "normal_devolucao", crt: 3, modelo: NFe, uf: "BA", ufDestino: "BA", emissao: fim, finalidade: 4, regras: []RegraTributacao{tributada}},
		casoVirada{nome: "excesso_sublimite", crt: 2, modelo: NFe, uf: "BA", ufDestino: "BA", emissao: fim, finalidade: 1, regras: []RegraTributacao{naoCumulativo}},
		casoVirada{nome: "normal_acre_ultima_hora", crt: 3, modelo: NFe, uf: "AC", ufDestino: "AC", emissao: fimAC, finalidade: 1, regras: []RegraTributacao{naoCumulativo}},
	)
	return casos
}

// notaVirada monta o rascunho como o montar faz (CalcularItem, SomarTotais e os totais da nota) e devolve a nota e a configuração.
func notaVirada(c casoVirada, calcular func(casoVirada, EntradaCalculo) ImpostosItem) (NotaFiscal, FiscalConfig) {
	cfg := cfgSimplesTeste("")
	cfg.CRT, cfg.UF, cfg.IBSCBSModo = c.crt, c.uf, modoInformativo
	var itens []NotaItem
	var linhas []LinhaTotais
	for i, r := range c.regras {
		qtd, vu, desc, frete := dd("2"), dd("50"), dd("10"), dd("3")
		e := EntradaCalculo{CRT: c.crt, Regra: r, Quantidade: qtd, ValorUnit: vu, Desconto: desc, Frete: frete, UFOrigem: c.uf, UFDestino: c.ufDestino,
			ICMSForaBasePISCOFINS: c.icmsFora, NCM: "61091000", Descricao: "Produto Teste", ConsumidorFinal: true, NaoContribuinte: true, Interestadual: c.uf != c.ufDestino}
		imp := calcular(c, e)
		cfop := "5102"
		if c.uf != c.ufDestino {
			cfop = "6108"
		}
		if c.finalidade == 4 {
			cfop = "1202"
		}
		sub := qtd.Mul(vu)
		itens = append(itens, NotaItem{Ordem: i + 1, Codigo: "1", Descricao: "Produto Teste", NCM: "61091000", CFOP: cfop, Unidade: "UN", Quantidade: "2", ValorUnit: "50",
			Desconto: num.S2(desc), Frete: num.S2(frete), Subtotal: num.S2(sub), Impostos: imp})
		linhas = append(linhas, LinhaTotais{Produtos: sub, Frete: frete, Desconto: desc, Impostos: imp})
	}
	n := notaSimplesTeste(c.emissao, itens...)
	n.Modelo, n.Finalidade = c.modelo, c.finalidade
	if c.finalidade == 4 {
		n.TipoOperacao = 0
		n.NFeReferenciadas = []string{"29260811222333000181550010000000011234567890"}
	}
	if c.ufDestino != c.uf {
		n.Destino = 2
		n.Destinatario.UF, n.Destinatario.CodigoMunicipio, n.Destinatario.Cidade = "SP", "3550308", "São Paulo"
	}
	tot := SomarTotais(linhas)
	n.Totais = NotaTotais{Produtos: num.S2(tot.Produtos), Frete: num.S2(tot.Frete), Seguro: num.S2(tot.Seguro), Desconto: num.S2(tot.Desconto), Outras: num.S2(tot.Outras),
		BaseICMS: num.S2(tot.BaseICMS), ICMS: num.S2(tot.ICMS), BaseST: num.S2(tot.BaseST), ST: num.S2(tot.ST), IPI: num.S2(tot.IPI), PIS: num.S2(tot.PIS),
		COFINS: num.S2(tot.COFINS), Tributos: num.S2(tot.Tributos), Total: num.S2(tot.Total), IBSCBS: totaisIBSCBS(n.Itens)}
	n.Pagamentos = []NotaPagamento{{Meio: "17", Valor: num.S2(tot.Total)}}
	return n, cfg
}

// retratoVirada é o que o dourado guarda: os impostos e os totais do rascunho e o XML (ou os problemas da conversão).
func retratoVirada(t *testing.T, n NotaFiscal, cfg FiscalConfig) string {
	t.Helper()
	var impostos []ImpostosItem
	for _, it := range n.Itens {
		impostos = append(impostos, it.Impostos)
	}
	j, err := json.Marshal(map[string]any{"impostos": impostos, "totais": n.Totais})
	if err != nil {
		t.Fatal(err)
	}
	motor, problemas := (&Service{}).paraNotaFiscal(context.Background(), n, cfg, 2, "12345678", n.Emissao)
	out := string(j) + "\n" + strings.Join(problemas.lista, "\n") + "\n"
	raw, _, err := sefaz.GerarXML(motor)
	if err != nil {
		return out + "ERRO XML: " + err.Error() + "\n"
	}
	return out + string(raw) + "\n"
}

func TestViradaAte2026IdenticoAoDeAntes(t *testing.T) {
	// Com a data da nota na entrada do cálculo, como o montar faz: até 31/12/2026 o resultado é o do dourado.
	antes := func(c casoVirada, e EntradaCalculo) ImpostosItem {
		e.Emissao = c.emissao
		return CalcularItem(e)
	}
	for _, c := range casosVirada() {
		t.Run(c.nome, func(t *testing.T) {
			n, cfg := notaVirada(c, antes)
			got := retratoVirada(t, n, cfg)
			arq := filepath.Join("testdata", "virada57", c.nome+".golden")
			if os.Getenv("ATUALIZAR_GOLDEN") != "" {
				if err := os.WriteFile(arq, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			esperado, err := os.ReadFile(arq)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(esperado) {
				t.Fatalf("a nota de 2026 mudou:\n--- antes\n%s\n--- agora\n%s", esperado, got)
			}
		})
	}
}
