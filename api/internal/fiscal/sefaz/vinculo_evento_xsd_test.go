package sefaz

import (
	"context"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/beevik/etree"
	"nitrous/api/internal/fiscal"
)

// X-37: eventos 110300 (vincular a transação de pagamento a uma nota autorizada, NT 2026.006 v1.01 §4) e 110001 (cancelamento de
// evento, NT 2025.002 RTC §8.13) passam nos XSD oficiais do PL 010h (e110300, e110001 e o envelope genérico), saem no leiaute
// dourado, com o Id e o nSeqEvento certos e assinados, e o que a SEFAZ rejeitaria (1273, 1274, protocolo) nem sai da máquina.

func vinculoEventoTeste() *fiscal.PagamentoVinculado {
	return &fiscal.PagamentoVinculado{IDTransacao: "E12345678202612011200abcdef12345", Meio: "17", CNPJReceb: "11222333000181", CNPJBasePSP: "00416968"}
}

func envEventoCapturado(t *testing.T, captura *atomic.Value, op func() (fiscal.Retorno, error)) []byte {
	t.Helper()
	captura.Store([]byte(nil))
	_, err := op()
	corpo, _ := captura.Load().([]byte)
	if len(corpo) == 0 {
		t.Fatalf("evento válido não chegou ao servidor: %v", err)
	}
	d := etree.NewDocument()
	if err := d.ReadFromBytes(corpo); err != nil {
		t.Fatal(err)
	}
	env := find(d.Root(), "envEvento")
	if env == nil {
		t.Fatal("envEvento ausente")
	}
	iso := etree.NewDocument()
	iso.SetRoot(env.Copy())
	b, err := iso.WriteToBytes()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestXSDOficialEventoVinculoPagamento(t *testing.T) {
	ctx := context.Background()
	n := notaTeste()
	k, _, _ := GerarChave(n)
	for _, modelo := range []int{55, 65} {
		nome := map[int]string{55: "nfe", 65: "nfce"}[modelo]
		t.Run(nome, func(t *testing.T) {
			var captura atomic.Value
			cfg := ConfigNFCe{}
			chave := k
			if modelo == 65 {
				cfg = ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr", URLConsulta: "https://consulta.nitrous.test/chave"}
				n65 := notaTeste()
				n65.Modelo, n65.Destinatario = 65, nil
				chave, _, _ = GerarChave(n65)
			}
			c, _ := clienteOficialCapturando(t, modelo, cfg, &captura)
			ev := fiscal.Evento{Chave: chave, CNPJ: n.Emitente.CNPJ, Protocolo: "135260000000001", Sequencia: 2, Data: n.Emissao, Vinculo: vinculoEventoTeste()}
			vinc := envEventoCapturado(t, &captura, func() (fiscal.Retorno, error) { return c.VincularPagamento(ctx, ev) })
			if err := c.validarPayload(ctx, "Evento", vinc); err != nil {
				t.Fatalf("110300 reprovado nos XSD oficiais: %v", err)
			}
			s := string(vinc)
			if !strings.Contains(s, `Id="ID110300`+chave+`02"`) || !strings.Contains(s, "<tpEvento>110300</tpEvento>") || !strings.Contains(s, "<nSeqEvento>2</nSeqEvento>") || !strings.Contains(s, "<Signature") {
				t.Fatalf("cabeçalho do 110300: %s", s)
			}
			det := regexp.MustCompile(`<detEvento.*?</detEvento>`).FindString(s)
			want := `<detEvento versao="1.00"><descEvento>Vinculacao Pagamento</descEvento><cOrgaoAutor>35</cOrgaoAutor><tpAutor>1</tpAutor><verAplic>Nitrous-1.0</verAplic><nProt>135260000000001</nProt>` +
				`<gPgto idTransacao="E12345678202612011200abcdef12345"><tpMeioPgto>17</tpMeioPgto><CNPJReceb>11222333000181</CNPJReceb><CNPJBasePSP>00416968</CNPJBasePSP></gPgto></detEvento>`
			if det != want {
				t.Fatalf("detEvento difere do dourado:\n got %s\nwant %s", det, want)
			}

			// 110001 cancela o 110300 de sequência 2: o nSeqEvento é o do evento cancelado e o protocolo é o dele.
			cv := fiscal.Evento{Chave: chave, CNPJ: n.Emitente.CNPJ, ProtocoloEvento: "135260000000777", Sequencia: 2, Data: n.Emissao}
			canc := envEventoCapturado(t, &captura, func() (fiscal.Retorno, error) { return c.CancelarVinculo(ctx, cv) })
			if err := c.validarPayload(ctx, "Evento", canc); err != nil {
				t.Fatalf("110001 reprovado nos XSD oficiais: %v", err)
			}
			s = string(canc)
			if !strings.Contains(s, `Id="ID110001`+chave+`02"`) || !strings.Contains(s, "<tpEvento>110001</tpEvento>") || !strings.Contains(s, "<nSeqEvento>2</nSeqEvento>") {
				t.Fatalf("cabeçalho do 110001: %s", s)
			}
			det = regexp.MustCompile(`<detEvento.*?</detEvento>`).FindString(s)
			want = `<detEvento versao="1.00"><descEvento>Cancelamento de Evento</descEvento><cOrgaoAutor>35</cOrgaoAutor><verAplic>Nitrous-1.0</verAplic><tpEventoAut>110300</tpEventoAut><nProtEvento>135260000000777</nProtEvento></detEvento>`
			if det != want {
				t.Fatalf("detEvento do 110001 difere do dourado:\n got %s\nwant %s", det, want)
			}

			// O que o XSD oficial barra, alterando um evento válido.
			casos := []struct {
				nome, esquema string
				base          []byte
				altera        func(string) string
			}{
				{"vinculo_tpAutor_destinatario", "e110300_v1.00.xsd", vinc, func(s string) string { return strings.Replace(s, "<tpAutor>1</tpAutor>", "<tpAutor>2</tpAutor>", 1) }},
				{"vinculo_descEvento", "e110300_v1.00.xsd", vinc, func(s string) string {
					return strings.Replace(s, "Vinculacao Pagamento", "Vinculo de pagamento", 1)
				}},
				{"vinculo_idTransacao_curto", "e110300_v1.00.xsd", vinc, func(s string) string {
					return strings.Replace(s, `idTransacao="E12345678202612011200abcdef12345"`, `idTransacao="x"`, 1)
				}},
				{"vinculo_sem_psp", "e110300_v1.00.xsd", vinc, func(s string) string {
					return regexp.MustCompile(`<CNPJBasePSP>[^<]*</CNPJBasePSP>`).ReplaceAllString(s, "")
				}},
				{"vinculo_nProt_curto", "e110300_v1.00.xsd", vinc, func(s string) string {
					return strings.Replace(s, "<nProt>135260000000001</nProt>", "<nProt>1352600</nProt>", 1)
				}},
				{"cancelamento_evento_proibido", "e110001_v1.00.xsd", canc, func(s string) string {
					return strings.Replace(s, "<tpEventoAut>110300</tpEventoAut>", "<tpEventoAut>110001</tpEventoAut>", 1)
				}},
				{"cancelamento_sem_protocolo", "e110001_v1.00.xsd", canc, func(s string) string {
					return regexp.MustCompile(`<nProtEvento>[^<]*</nProtEvento>`).ReplaceAllString(s, "")
				}},
			}
			for _, cs := range casos {
				alterado := cs.altera(string(cs.base))
				if alterado == string(cs.base) {
					t.Fatalf("%s: a alteração não mudou o XML", cs.nome)
				}
				err := c.validarPayload(ctx, "Evento", []byte(alterado))
				if err == nil || !strings.Contains(err.Error(), cs.esquema) {
					t.Fatalf("%s: deveria ser barrado pelo %s, deu %v", cs.nome, cs.esquema, err)
				}
			}
		})
	}
}

// As rejeições locais (1273, 1274, protocolo) saem antes de assinar e de falar com a SEFAZ.
func TestEventoVinculoPagamentoValidacaoLocal(t *testing.T) {
	ctx := context.Background()
	n := notaTeste()
	k, _, _ := GerarChave(n)
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	base := func() fiscal.Evento {
		return fiscal.Evento{Chave: k, CNPJ: n.Emitente.CNPJ, Protocolo: "135260000000001", Sequencia: 1, Data: n.Emissao, Vinculo: vinculoEventoTeste()}
	}
	casos := map[string]func(*fiscal.Evento){
		"meio_cartao_1273":        func(e *fiscal.Evento) { e.Vinculo.Meio = "03" },
		"cnpj_receb_1274":         func(e *fiscal.Evento) { e.Vinculo.CNPJReceb = "11222333000182" },
		"base_psp_curta":          func(e *fiscal.Evento) { e.Vinculo.CNPJBasePSP = "0041" },
		"id_transacao_curto":      func(e *fiscal.Evento) { e.Vinculo.IDTransacao = "x" },
		"sem_transacao":           func(e *fiscal.Evento) { e.Vinculo = nil },
		"protocolo_invalido":      func(e *fiscal.Evento) { e.Protocolo = "123" },
		"sequencia_acima_de_20":   func(e *fiscal.Evento) { e.Sequencia = 21 },
		"cnpj_diferente_da_chave": func(e *fiscal.Evento) { e.CNPJ = "11222333000181" },
		"chave_invalida":          func(e *fiscal.Evento) { e.Chave = "123" },
	}
	for nome, altera := range casos {
		t.Run(nome, func(t *testing.T) {
			antes := chamadas.Load()
			e := base()
			v := *e.Vinculo
			e.Vinculo = &v
			altera(&e)
			if _, err := c.VincularPagamento(ctx, e); err == nil {
				t.Fatal("deveria ser barrado localmente")
			}
			if chamadas.Load() != antes {
				t.Fatal("o evento inválido chegou ao servidor")
			}
		})
	}
	for nome, ev := range map[string]fiscal.Evento{
		"cancelamento_protocolo_invalido": {Chave: k, CNPJ: n.Emitente.CNPJ, ProtocoloEvento: "12", Sequencia: 1, Data: n.Emissao},
		"cancelamento_sequencia_zero":     {Chave: k, CNPJ: n.Emitente.CNPJ, ProtocoloEvento: "135260000000777", Sequencia: 0, Data: n.Emissao},
	} {
		t.Run(nome, func(t *testing.T) {
			antes := chamadas.Load()
			if _, err := c.CancelarVinculo(ctx, ev); err == nil || chamadas.Load() != antes {
				t.Fatalf("deveria ser barrado localmente: %v", err)
			}
		})
	}
}
