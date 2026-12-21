package sefaz

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"nitrous/api/internal/fiscal"
)

// X-36c: ensaio de ponta a ponta do vínculo de pagamento, que prova o conjunto antes de 14/12/2026 (NT 2026.006 v1.01: o
// autorizador passa a aceitar o grupo YC e o evento 110300; omitir não rejeita). Tudo contra os XSD embutidos do PL 010h v1.03, pelo
// motor (xmllint via validarXSD) e, de novo, pelo xmllint direto. Nenhuma chamada real: o servidor é um httptest.

// vinculosEnsaio gera n vínculos com os seis meios da tabela do IT 2026.001 em rodízio (Pix, boleto, TED, Pix chave...), com
// idTransacao único e nPag de 1 a n.
func vinculosEnsaio(n int) []fiscal.PagamentoVinculado {
	meios := []string{"17", "15", "18", "20", "23", "24"}
	out := make([]fiscal.PagamentoVinculado, n)
	for i := range out {
		out[i] = fiscal.PagamentoVinculado{NPag: i + 1, IDTransacao: fmt.Sprintf("tx-ensaio-%04d", i+1), Meio: meios[i%len(meios)], CNPJReceb: "11222333000181", CNPJBasePSP: "00416968"}
	}
	return out
}

// notaEnsaio traz Pix, boleto e cartão misturados nos pagamentos (YA), e na NF-e o intermediador (YB).
func notaEnsaio(modelo int, vinculos []fiscal.PagamentoVinculado) fiscal.Nota {
	n := notaTeste()
	n.Modelo = modelo
	n.Pagamentos = []fiscal.Pagamento{{Meio: "17", Valor: "4.00"}, {Meio: "15", Valor: "3.00"}, {Meio: "03", Valor: "3.00"}}
	n.InformacoesAdicionais = "Ensaio do vinculo"
	if modelo == 65 {
		n.Destinatario = nil
	} else {
		n.Presenca, n.IndIntermed = 2, intPtr(1)
		n.Intermediador = &fiscal.Intermediador{CNPJ: "03007331000141", IDCadastro: "VENDEDOR-12345"}
	}
	n.VinculosPagamento = vinculos
	return n
}

func configEnsaio(modelo int) ConfigNFCe {
	if modelo == 65 {
		return ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr", URLConsulta: "https://consulta.nitrous.test/chave"}
	}
	return ConfigNFCe{}
}

// Cada nota gerada passa no esquema oficial pelo motor e pelo xmllint direto, com 0, 1, 2 e 99 vínculos, na NF-e e na NFC-e, e
// sai na ordem pag, infIntermed, gPgtoVinc, infAdic, Signature (o vínculo entra antes de assinar).
func TestEnsaioVinculoXSDTabela(t *testing.T) {
	ctx := context.Background()
	esquemaNFe := filepath.Join("schemas", "nfe_v4.00.xsd")
	for _, modelo := range []int{55, 65} {
		c, chamadas := clienteOficial(t, modelo, configEnsaio(modelo))
		for _, qtd := range []int{0, 1, 2, 99} {
			t.Run(fmt.Sprintf("modelo%d_%d_vinculos", modelo, qtd), func(t *testing.T) {
				n := notaEnsaio(modelo, vinculosEnsaio(qtd))
				xml, _, err := c.AssinarNota(n)
				if err != nil {
					t.Fatal(err)
				}
				if err = c.validarXSD(ctx, "nfe_v4.00.xsd", xml); err != nil {
					t.Fatalf("motor: nfe_v4.00.xsd reprovou: %v\n%s", err, detalheXSD(esquemaNFe, xml))
				}
				if msg := detalheXSD(esquemaNFe, xml); msg != "" {
					t.Fatalf("xmllint direto reprovou: %s", msg)
				}
				antes := chamadas.Load()
				_, err = c.Autorizar(ctx, n)
				passou(t, chamadas, antes, err, func() string { return detalheXSD(filepath.Join("schemas", "enviNFe_v4.00.xsd"), xml) })
				if err = VerificarAssinatura(xml, "infNFe", nil); err != nil {
					t.Fatalf("a assinatura não confere: %v", err)
				}
				s := string(xml)
				if qtd == 0 {
					if strings.Contains(s, "gPgtoVinc") {
						t.Fatal("nota sem vínculo não pode trazer gPgtoVinc")
					}
					return
				}
				if got := strings.Count(s, "<gPgto "); got != qtd {
					t.Fatalf("gPgto: %d, esperado %d", got, qtd)
				}
				if strings.Count(s, "<detPag>") != 3 {
					t.Fatal("o YA (detPag) mudou com o vínculo")
				}
				posicoes := []int{strings.Index(s, "</pag>")}
				if modelo == 55 {
					posicoes = append(posicoes, strings.Index(s, "<infIntermed>"))
				}
				posicoes = append(posicoes, strings.Index(s, "<gPgtoVinc>"), strings.Index(s, "<infAdic>"), strings.Index(s, "<Signature"))
				for i, p := range posicoes {
					if p < 0 || (i > 0 && p <= posicoes[i-1]) {
						t.Fatalf("ordem dos grupos errada: %v", posicoes)
					}
				}
				// Adulterar um vínculo depois de assinar derruba a assinatura: o YC está dentro do infNFe assinado.
				adulterado := strings.Replace(s, `idTransacao="tx-ensaio-0001"`, `idTransacao="tx-ensaio-9999"`, 1)
				if adulterado == s || VerificarAssinatura([]byte(adulterado), "infNFe", nil) == nil {
					t.Fatal("o vínculo deveria estar coberto pela assinatura")
				}
			})
		}
	}
}

// Nota sem vínculo sai byte a byte igual com lista nil ou vazia (regra 11); reemitir gera o mesmo XML assinado; e o vínculo só
// acrescenta o gPgtoVinc (e muda a assinatura).
func TestEnsaioVinculoReemissaoEBytes(t *testing.T) {
	c, _ := clienteOficial(t, 55, ConfigNFCe{})
	assinar := func(vs []fiscal.PagamentoVinculado) string {
		xml, _, err := c.AssinarNota(notaEnsaio(55, vs))
		if err != nil {
			t.Fatal(err)
		}
		return string(xml)
	}
	sem, vazio := assinar(nil), assinar([]fiscal.PagamentoVinculado{})
	if sem != vazio {
		t.Fatal("lista nil e vazia devem gerar o mesmo XML")
	}
	v1, v2 := assinar(vinculosEnsaio(2)), assinar(vinculosEnsaio(2))
	if v1 != v2 {
		t.Fatal("reemitir a mesma nota com os mesmos vínculos deve gerar o mesmo XML")
	}
	if v1 == sem {
		t.Fatal("o vínculo deveria mudar o XML")
	}
	tira := func(s string) string {
		s = regexp.MustCompile(`<gPgtoVinc>.*?</gPgtoVinc>`).ReplaceAllString(s, "")
		return regexp.MustCompile(`<Signature.*</Signature>`).ReplaceAllString(s, "")
	}
	if tira(v1) != tira(sem) {
		t.Fatal("fora do gPgtoVinc e da assinatura, a nota com vínculo deve ser igual à sem vínculo")
	}
}

// Fronteiras do YC: nPag de 3 dígitos (990) vale, com zero à esquerda ou 4 dígitos não; idTransacao de 36 e base do PSP com 9
// caracteres não; e o motor barra antes de assinar o que a SEFAZ rejeitaria (215, 1273, 1274), sem chegar ao servidor.
func TestEnsaioVinculoFronteirasERejeicoes(t *testing.T) {
	ctx := context.Background()
	esquemaNFe := filepath.Join("schemas", "nfe_v4.00.xsd")
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	limite := vinculosEnsaio(1)
	limite[0].NPag = 990
	xml, _, err := c.AssinarNota(notaEnsaio(55, limite))
	if err != nil {
		t.Fatal(err)
	}
	if err = c.validarXSD(ctx, "nfe_v4.00.xsd", xml); err != nil || !strings.Contains(string(xml), `nPag="990"`) {
		t.Fatalf("nPag de 3 dígitos deveria valer: %v", err)
	}
	for nome, altera := range map[string]func(string) string{
		"nPag com zero à esquerda": func(s string) string { return strings.Replace(s, `nPag="990"`, `nPag="099"`, 1) },
		"nPag com 4 dígitos":       func(s string) string { return strings.Replace(s, `nPag="990"`, `nPag="1000"`, 1) },
		"idTransacao com 36": func(s string) string {
			return strings.Replace(s, `idTransacao="tx-ensaio-0001"`, `idTransacao="`+strings.Repeat("a", 36)+`"`, 1)
		},
		"CNPJBasePSP com 9": func(s string) string {
			return strings.Replace(s, "<CNPJBasePSP>00416968</CNPJBasePSP>", "<CNPJBasePSP>004169680</CNPJBasePSP>", 1)
		},
		"CNPJBasePSP com 8 e minúscula": func(s string) string {
			return strings.Replace(s, "<CNPJBasePSP>00416968</CNPJBasePSP>", "<CNPJBasePSP>0041696a</CNPJBasePSP>", 1)
		},
	} {
		ruim := altera(string(xml))
		if ruim == string(xml) {
			t.Fatalf("%s: o teste não alterou o XML", nome)
		}
		if c.validarXSD(ctx, "nfe_v4.00.xsd", []byte(ruim)) == nil || detalheXSD(esquemaNFe, []byte(ruim)) == "" {
			t.Fatalf("%s deveria ser reprovado pelo esquema (motor e xmllint direto)", nome)
		}
	}
	alfa := vinculosEnsaio(1)
	alfa[0].CNPJBasePSP, alfa[0].CNPJReceb = "12ABC345", "12ABC34501DE35" // base de 8 e CNPJ alfanuméricos valem
	xml, _, err = c.AssinarNota(notaEnsaio(55, alfa))
	if err != nil || c.validarXSD(ctx, "nfe_v4.00.xsd", xml) != nil {
		t.Fatalf("base e CNPJ alfanuméricos deveriam valer: %v", err)
	}

	locais := []struct {
		nome, codigo string
		qtd          int
		altera       func([]fiscal.PagamentoVinculado)
	}{
		{"idTransacao duplicado (215)", "215", 2, func(v []fiscal.PagamentoVinculado) { v[1].IDTransacao = v[0].IDTransacao }},
		{"nPag duplicado (215)", "215", 2, func(v []fiscal.PagamentoVinculado) { v[1].NPag = v[0].NPag }},
		{"tpMeioPgto fora da tabela", "1273", 2, func(v []fiscal.PagamentoVinculado) { v[1].Meio = "03" }},
		{"tpMeioPgto cartão de débito", "1273", 2, func(v []fiscal.PagamentoVinculado) { v[1].Meio = "04" }},
		{"CNPJ do recebedor inválido", "1274", 2, func(v []fiscal.PagamentoVinculado) { v[1].CNPJReceb = "11222333000180" }},
		{"CNPJ do recebedor com 13", "1274", 2, func(v []fiscal.PagamentoVinculado) { v[1].CNPJReceb = "1122233300018" }},
		{"CNPJBasePSP com 7", "YC07", 2, func(v []fiscal.PagamentoVinculado) { v[1].CNPJBasePSP = "0041696" }},
		{"CNPJBasePSP com 9", "YC07", 2, func(v []fiscal.PagamentoVinculado) { v[1].CNPJBasePSP = "004169680" }},
		{"nPag acima de 990", "nPag", 2, func(v []fiscal.PagamentoVinculado) { v[1].NPag = 1000 }},
		{"100 vínculos", "99", 100, func([]fiscal.PagamentoVinculado) {}},
	}
	for _, cs := range locais {
		t.Run(cs.nome, func(t *testing.T) {
			antes := chamadas.Load()
			vs := vinculosEnsaio(cs.qtd)
			cs.altera(vs)
			n := notaEnsaio(55, vs)
			if _, _, err := c.AssinarNota(n); err == nil || !strings.Contains(err.Error(), cs.codigo) {
				t.Fatalf("deveria barrar antes de assinar (%s): %v", cs.codigo, err)
			}
			if _, err := c.Autorizar(ctx, n); err == nil || chamadas.Load() != antes {
				t.Fatalf("o que a SEFAZ rejeitaria não pode chegar ao servidor: %v", err)
			}
		})
	}
}

// Eventos 110300 e 110001 pós-autorização, na NF-e e na NFC-e, com cada meio da tabela: envelope assinado, tpAutor=1, nProt e
// nSeqEvento, conferidos também no xmllint direto. Resposta incerta (o servidor não devolve retorno): o reenvio repete o MESMO Id
// e o mesmo detEvento, o que a SEFAZ trata como duplicidade (573) em vez de registrar duas vezes. E o cancelamento da nota (110111)
// de uma nota vinculada segue o fluxo comum.
func TestEnsaioVinculoEventosPosAutorizacao(t *testing.T) {
	ctx := context.Background()
	esquemaEvento := filepath.Join("schemas", "envEvento_v1.00.xsd")
	idEvento := regexp.MustCompile(`Id="(ID11[0-9]{4}[0-9A-Z]+)"`)
	det := regexp.MustCompile(`<detEvento.*?</detEvento>`)
	for _, modelo := range []int{55, 65} {
		t.Run(map[int]string{55: "nfe", 65: "nfce"}[modelo], func(t *testing.T) {
			var captura atomic.Value
			n := notaEnsaio(modelo, nil)
			chave, _, _ := GerarChave(n)
			c, chamadas := clienteOficialCapturando(t, modelo, configEnsaio(modelo), &captura)
			for i, v := range vinculosEnsaio(6) {
				ev := fiscal.Evento{Chave: chave, CNPJ: n.Emitente.CNPJ, Protocolo: "135260000000001", Sequencia: i + 1, Data: n.Emissao, Vinculo: &v}
				env := envEventoCapturado(t, &captura, func() (fiscal.Retorno, error) { return c.VincularPagamento(ctx, ev) })
				if err := c.validarPayload(ctx, "Evento", env); err != nil {
					t.Fatalf("110300 meio %s: %v", v.Meio, err)
				}
				s := string(env)
				for _, quer := range []string{"<tpEvento>110300</tpEvento>", "<tpAutor>1</tpAutor>", "<nProt>135260000000001</nProt>", fmt.Sprintf("<nSeqEvento>%d</nSeqEvento>", i+1), "<Signature", "<tpMeioPgto>" + v.Meio + "</tpMeioPgto>"} {
					if !strings.Contains(s, quer) {
						t.Fatalf("110300 meio %s sem %s: %s", v.Meio, quer, s)
					}
				}
				if msg := detalheXSD(esquemaEvento, env); msg != "" {
					t.Fatalf("xmllint direto reprovou o envelope do 110300: %s", msg)
				}
				if err := VerificarAssinatura(env, "infEvento", nil); err != nil {
					t.Fatalf("a assinatura do 110300 não confere: %v", err)
				}
			}

			// Resposta incerta: o mesmo evento sai duas vezes igual.
			ev := fiscal.Evento{Chave: chave, CNPJ: n.Emitente.CNPJ, Protocolo: "135260000000001", Sequencia: 3, Data: n.Emissao, Vinculo: &fiscal.PagamentoVinculado{IDTransacao: "tx-ensaio-0003", Meio: "18", CNPJReceb: "11222333000181", CNPJBasePSP: "00416968"}}
			antes := chamadas.Load()
			primeiro := envEventoCapturado(t, &captura, func() (fiscal.Retorno, error) { return c.VincularPagamento(ctx, ev) })
			segundo := envEventoCapturado(t, &captura, func() (fiscal.Retorno, error) { return c.VincularPagamento(ctx, ev) })
			if chamadas.Load() != antes+2 {
				t.Fatalf("esperava dois envios, foram %d", chamadas.Load()-antes)
			}
			if a, b := idEvento.FindString(string(primeiro)), idEvento.FindString(string(segundo)); a == "" || a != b {
				t.Fatalf("o reenvio deve repetir o Id do evento: %q %q", a, b)
			}
			if det.FindString(string(primeiro)) != det.FindString(string(segundo)) {
				t.Fatal("o reenvio deve repetir o detEvento")
			}

			// 110001 cancela o vínculo registrado (nSeqEvento do evento cancelado), também reenviável sem mudar o Id.
			cv := fiscal.Evento{Chave: chave, CNPJ: n.Emitente.CNPJ, ProtocoloEvento: "135260000000777", Sequencia: 3, Data: n.Emissao}
			canc := envEventoCapturado(t, &captura, func() (fiscal.Retorno, error) { return c.CancelarVinculo(ctx, cv) })
			canc2 := envEventoCapturado(t, &captura, func() (fiscal.Retorno, error) { return c.CancelarVinculo(ctx, cv) })
			if err := c.validarPayload(ctx, "Evento", canc); err != nil {
				t.Fatalf("110001: %v", err)
			}
			if a, b := idEvento.FindString(string(canc)), idEvento.FindString(string(canc2)); a == "" || a != b {
				t.Fatalf("o reenvio do 110001 deve repetir o Id: %q %q", a, b)
			}
			if msg := detalheXSD(esquemaEvento, canc); msg != "" {
				t.Fatalf("xmllint direto reprovou o envelope do 110001: %s", msg)
			}
			for _, quer := range []string{"<tpEvento>110001</tpEvento>", "<tpEventoAut>110300</tpEventoAut>", "<nProtEvento>135260000000777</nProtEvento>", "<nSeqEvento>3</nSeqEvento>"} {
				if !strings.Contains(string(canc), quer) {
					t.Fatalf("110001 sem %s", quer)
				}
			}

			cn := fiscal.Evento{Chave: chave, CNPJ: n.Emitente.CNPJ, Protocolo: "135260000000001", Justificativa: "Cancelamento de ensaio do vinculo", Sequencia: 1, Data: n.Emissao}
			cancNota := envEventoCapturado(t, &captura, func() (fiscal.Retorno, error) { return c.Cancelar(ctx, cn) })
			if err := c.validarPayload(ctx, "Evento", cancNota); err != nil {
				t.Fatalf("110111 da nota vinculada: %v", err)
			}
		})
	}
}
