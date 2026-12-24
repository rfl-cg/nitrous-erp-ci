package notas

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
)

// TEST-120: as buscas de evento na resposta da consulta (eventoNaConsulta, eventoVinculoNaConsulta), o aceite do vínculo e a remontagem
// do nfeProc, sem banco. XMLs sintéticos em testdata/adocao (consulta_evento_cancelamento, consulta_eventos_varios, consulta_vinculo).

func TestEventoNaConsultaAchaOEventoPeloTipoESequencia(t *testing.T) {
	canc := adocFixture(t, "consulta_evento_cancelamento.xml")
	varios := adocFixture(t, "consulta_eventos_varios.xml")
	casos := []struct {
		nome       string
		xml        string
		tp         string
		seq        int
		substituta string
		prot       string // vazio: não acha
	}{
		{"consulta que traz o evento", canc, "110111", 1, "", "129250000000002"},
		{"outro tipo de evento", canc, "110110", 1, "", ""},
		{"outra sequência", canc, "110111", 2, "", ""},
		{"consulta que traz outro evento: a carta de correção não é o cancelamento", varios, "110111", 1, "", ""}, // o cancelamento da amostra veio com cStat 573
		{"dois eventos do mesmo tipo: a sequência 1", varios, "110110", 1, "", "129250000000011"},
		{"dois eventos do mesmo tipo: a sequência 2", varios, "110110", 2, "", "129250000000012"},
		{"dois eventos do mesmo tipo: a sequência 3 não existe", varios, "110110", 3, "", ""},
		{"substituição aceita o cStat 155 e confere a chave de referência", varios, "110112", 1, "29250111222333000181550010000001241123456782", "129250000000014"},
		{"substituição de outra nota", varios, "110112", 1, "29250111222333000181550010000001231123456785", ""},
		{"o 155 só vale na substituição", varios, "110112", 1, "", ""},
		{"cancelamento não traz chNFeRef: não é a substituição", canc, "110111", 1, "29250111222333000181550010000001241123456782", ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			prot, ok := eventoNaConsulta([]byte(c.xml), c.tp, c.seq, c.substituta)
			if prot != c.prot || ok != (c.prot != "") {
				t.Fatalf("eventoNaConsulta = (%q, %v), quer (%q, %v)", prot, ok, c.prot, c.prot != "")
			}
		})
	}
}

func TestEventoNaConsultaCStatsAceitos(t *testing.T) {
	canc := adocFixture(t, "consulta_evento_cancelamento.xml")
	// Só o cStat do retEvento decide (o da consulta da nota é outro): 135 e 136 aceitam; os demais não.
	for cs, quer := range map[string]bool{"135": true, "136": true, " 135 ": true, "573": false, "155": false, "100": false, "": false} {
		xml := adocTroca(t, canc, "<cStat>135</cStat>", "<cStat>"+cs+"</cStat>")
		prot, ok := eventoNaConsulta([]byte(xml), "110111", 1, "")
		if ok != quer || (ok && prot != "129250000000002") {
			t.Fatalf("cStat %q: (%q, %v), quer aceito=%v", cs, prot, ok, quer)
		}
	}
	// O espaço em volta dos textos não atrapalha.
	xml := adocTroca(t, canc, "<tpEvento>110111</tpEvento>", "<tpEvento> 110111 </tpEvento>")
	xml = adocTroca(t, xml, "<nSeqEvento>1</nSeqEvento>", "<nSeqEvento>\n 1\n</nSeqEvento>")
	if prot, ok := eventoNaConsulta([]byte(xml), "110111", 1, ""); !ok || prot != "129250000000002" {
		t.Fatalf("o texto com espaços deveria casar: (%q, %v)", prot, ok)
	}
}

func TestEventoNaConsultaSemEventoOuMalformada(t *testing.T) {
	canc := adocFixture(t, "consulta_evento_cancelamento.xml")
	casos := map[string]string{
		"vazia":                  "",
		"só espaços":             "   \n",
		"malformada":             "<retConsSitNFe><procEventoNFe>",
		"texto":                  "não é XML",
		"sem eventos":            adocFixture(t, "consulta_autorizada.xml"),
		"evento sem retEvento":   adocCorta(t, canc, "<retEvento", "</retEvento>"),
		"evento sem nProt":       adocTroca(t, canc, "<nProt>129250000000002</nProt>", ""),
		"evento sem tpEvento":    adocTroca(t, canc, "<tpEvento>110111</tpEvento>\n        <nSeqEvento>1</nSeqEvento>\n        <verEvento>", "<verEvento>"),
		"raiz sem procEvento":    "<retConsSitNFe><evento/></retConsSitNFe>",
		"procEventoNFe vazio":    "<procEventoNFe/>",
		"procEventoNFe aninhado": "<a><b><procEventoNFe/></b></a>",
	}
	for nome, xml := range casos {
		t.Run(nome, func(t *testing.T) {
			if prot, ok := eventoNaConsulta([]byte(xml), "110111", 1, ""); ok || prot != "" {
				t.Fatalf("não deveria achar: (%q, %v)", prot, ok)
			}
			if prot, ok := eventoVinculoNaConsulta([]byte(xml), "110111", 1, "129250000000001"); ok || prot != "" {
				t.Fatalf("eventoVinculoNaConsulta não deveria achar: (%q, %v)", prot, ok)
			}
		})
	}
	// nil e a raiz sendo o próprio procEventoNFe.
	if _, ok := eventoNaConsulta(nil, "110111", 1, ""); ok {
		t.Fatal("nil não tem evento")
	}
	soEvento := canc[strings.Index(canc, "<procEventoNFe") : strings.Index(canc, "</procEventoNFe>")+len("</procEventoNFe>")]
	soEvento = adocTroca(t, soEvento, "<procEventoNFe ", `<procEventoNFe xmlns="http://www.portalfiscal.inf.br/nfe" `)
	if prot, ok := eventoNaConsulta([]byte(soEvento), "110111", 1, ""); !ok || prot != "129250000000002" {
		t.Fatalf("a raiz procEventoNFe também vale: (%q, %v)", prot, ok)
	}
}

func TestAceitoVinculoSoParaRegistrado(t *testing.T) {
	for cs, quer := range map[int]bool{135: true, 136: true, 100: false, 0: false, 155: false, 573: false, 128: false} {
		if got := aceitoVinculo(cs); got != quer {
			t.Fatalf("aceitoVinculo(%d) = %v, quer %v", cs, got, quer)
		}
	}
}

func TestEventoVinculoNaConsultaConfereOConteudo(t *testing.T) {
	xml := []byte(adocFixture(t, "consulta_vinculo.xml"))
	casos := []struct {
		nome   string
		tp     string
		seq    int
		disc   string
		quer   string // protocolo do retEvento; vazio: não acha
		quemXM []byte
	}{
		{"110300 pelo idTransacao (registrado, ainda não vinculado: 136)", "110300", 1, "TRANSACAO-TESTE-001", "129250000000031", xml},
		{"110300 de outra transação na mesma sequência (reaproveitada)", "110300", 1, "TRANSACAO-TESTE-002", "129250000000033", xml},
		{"110300 de transação que não está na consulta", "110300", 1, "TRANSACAO-TESTE-999", "", xml},
		{"110300 de outra sequência", "110300", 2, "TRANSACAO-TESTE-001", "", xml},
		{"110300 sem discriminador", "110300", 1, "", "", xml},
		{"110300 com o idTransacao em minúsculas não casa", "110300", 1, "transacao-teste-001", "", xml},
		{"110001 pelo protocolo do 110300 cancelado", "110001", 1, "129250000000031", "129250000000032", xml},
		{"110001 de outro protocolo", "110001", 1, "129250000000033", "", xml},
		{"110001 sem discriminador", "110001", 1, "", "", xml},
		{"tipo que não está na consulta", "110111", 1, "129250000000031", "", xml},
		{"consulta vazia", "110300", 1, "TRANSACAO-TESTE-001", "", nil},
		{"consulta malformada", "110300", 1, "TRANSACAO-TESTE-001", "", []byte("<retConsSitNFe><procEventoNFe")},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			prot, ok := eventoVinculoNaConsulta(c.quemXM, c.tp, c.seq, c.disc)
			if prot != c.quer || ok != (c.quer != "") {
				t.Fatalf("eventoVinculoNaConsulta = (%q, %v), quer (%q, %v)", prot, ok, c.quer, c.quer != "")
			}
		})
	}
}

func TestEventoVinculoNaConsultaExigeRegistroDoEvento(t *testing.T) {
	xml := adocFixture(t, "consulta_vinculo.xml")
	// O cStat do retEvento tem de ser 135 ou 136 (o 573, duplicidade, não é registro).
	rejeitado := adocTroca(t, xml, "<cStat>136</cStat>", "<cStat>573</cStat>")
	if prot, ok := eventoVinculoNaConsulta([]byte(rejeitado), "110300", 1, "TRANSACAO-TESTE-001"); ok {
		t.Fatalf("evento rejeitado não vale: %q", prot)
	}
	if prot, ok := eventoVinculoNaConsulta([]byte(rejeitado), "110300", 1, "TRANSACAO-TESTE-002"); !ok || prot != "129250000000033" {
		t.Fatalf("o outro 110300 (135) continua valendo: (%q, %v)", prot, ok)
	}
	// Sem o retEvento ou sem o detEvento não há o que conferir.
	if _, ok := eventoVinculoNaConsulta([]byte(adocCorta(t, xml, "<retEvento", "</retEvento>")), "110300", 1, "TRANSACAO-TESTE-001"); ok {
		t.Fatal("evento sem retEvento não vale")
	}
	semDet := adocTroca(t, xml, `<detEvento versao="1.00">`, `<xDet versao="1.00">`)
	semDet = adocTroca(t, semDet, "</detEvento>", "</xDet>")
	if _, ok := eventoVinculoNaConsulta([]byte(semDet), "110300", 1, "TRANSACAO-TESTE-002"); ok {
		t.Fatal("evento sem detEvento não vale")
	}
	// O 110300 sem o gPgto não tem conteúdo para comparar: só o discriminador vazio casaria, e ele é recusado antes.
	semGPgto := adocTroca(t, xml, "gPgto", "outroGrupo")
	if _, ok := eventoVinculoNaConsulta([]byte(semGPgto), "110300", 1, "TRANSACAO-TESTE-001"); ok {
		t.Fatal("110300 sem gPgto não pode casar")
	}
}

// ---------- remontarProc ----------

// emissorAssina é um emissor que só sabe assinar a nota (o que remontarProc procura por asserção de tipo).
type emissorAssina struct {
	fiscal.Emissor
	xml    string
	err    error
	chamou int
}

func (e *emissorAssina) AssinarNota(fiscal.Nota) ([]byte, string, error) {
	e.chamou++
	return []byte(e.xml), "NFe", e.err
}

const adocNFeAssinada = `<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe29250111222333000181550010000001231123456785" versao="4.00"><ide><nNF>123</nNF></ide></infNFe>` +
	`<Signature xmlns="http://www.w3.org/2000/09/xmldsig#"><SignatureValue>dGVzdGU=</SignatureValue></Signature></NFe>`

func TestRemontarProcMontaONFeProcComAAssinaturaGuardada(t *testing.T) {
	resposta := []byte(adocFixture(t, "consulta_autorizada.xml"))
	// Com a nota assinada guardada na reserva, o emissor nem é consultado (pode ser nil).
	b := remontarProc(nil, fiscal.Nota{}, resposta, []byte(adocNFeAssinada))
	d := etree.NewDocument()
	if err := d.ReadFromBytes(b); err != nil {
		t.Fatalf("o proc remontado não é XML: %v (%q)", err, b)
	}
	raiz := d.Root()
	if raiz.Tag != "nfeProc" || raiz.SelectAttrValue("xmlns", "") != nsNFe || raiz.SelectAttrValue("versao", "") != "4.00" {
		t.Fatalf("raiz errada: %s", b)
	}
	if rec := filhosExatos(raiz, "NFe", "protNFe"); rec != nil {
		t.Fatalf("filhos do nfeProc: %v", rec)
	}
	if got := textoDe(raiz, "NFe", "infNFe", "ide", "nNF"); got != "123" {
		t.Fatalf("a nota guardada foi mantida? nNF = %q", got)
	}
	if raiz.SelectElement("NFe").SelectElement("Signature") == nil {
		t.Fatal("a assinatura da nota guardada tem de seguir no proc")
	}
	if got := textoDe(raiz, "protNFe", "infProt", "nProt"); got != adocProtocolo {
		t.Fatalf("protocolo = %q, quer o da resposta da consulta", got)
	}
	if got := textoDe(raiz, "protNFe", "infProt", "cStat"); got != "100" {
		t.Fatalf("cStat = %q", got)
	}
}

func TestRemontarProcSemAAssinaturaGuardadaAssinaDeNovo(t *testing.T) {
	resposta := []byte(adocFixture(t, "consulta_autorizada.xml"))
	em := &emissorAssina{xml: adocNFeAssinada}
	b := remontarProc(em, fiscal.Nota{}, resposta, nil)
	if em.chamou != 1 || b == nil {
		t.Fatalf("deveria assinar de novo uma vez: chamou=%d proc=%q", em.chamou, b)
	}
	d := etree.NewDocument()
	if err := d.ReadFromBytes(b); err != nil || textoDe(d.Root(), "protNFe", "infProt", "nProt") != adocProtocolo {
		t.Fatalf("proc remontado errado: %v %q", err, b)
	}
	// Com a assinada guardada, o emissor não é chamado.
	em = &emissorAssina{xml: adocNFeAssinada}
	if remontarProc(em, fiscal.Nota{}, resposta, []byte(adocNFeAssinada)) == nil || em.chamou != 0 {
		t.Fatalf("o emissor não deveria ser chamado: chamou=%d", em.chamou)
	}
}

func TestRemontarProcSemComoRemontarDevolveNil(t *testing.T) {
	resposta := []byte(adocFixture(t, "consulta_autorizada.xml"))
	casos := []struct {
		nome     string
		emissor  fiscal.Emissor
		resposta []byte
		guardada []byte
	}{
		{"resposta vazia", nil, nil, []byte(adocNFeAssinada)},
		{"emissor que não assina e sem a nota guardada", &emissorSemAssinar{}, resposta, nil},
		{"emissor nil e sem a nota guardada", nil, resposta, nil},
		{"o emissor falha ao assinar", &emissorAssina{err: errors.New("certificado vencido")}, resposta, nil},
		{"o emissor devolve XML ilegível", &emissorAssina{xml: "<NFe"}, resposta, nil},
		{"o emissor devolve vazio", &emissorAssina{xml: ""}, resposta, nil},
		{"nota guardada ilegível", nil, resposta, []byte("<NFe")},
		{"resposta ilegível", nil, []byte("<retConsSitNFe"), []byte(adocNFeAssinada)},
		{"resposta sem protNFe", nil, []byte(adocFixture(t, "consulta_evento_cancelamento.xml")), []byte(adocNFeAssinada)},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if b := remontarProc(c.emissor, fiscal.Nota{}, c.resposta, c.guardada); b != nil {
				t.Fatalf("deveria devolver nil, veio %q", b)
			}
		})
	}
}

// emissorSemAssinar é um fiscal.Emissor que não tem AssinarNota.
type emissorSemAssinar struct{ fiscal.Emissor }

func (emissorSemAssinar) Consultar(context.Context, string) (fiscal.Retorno, error) {
	return fiscal.Retorno{}, nil
}

// Com mais de um protNFe na resposta, o primeiro (em profundidade) é o usado; o protocolo pode estar dentro de um nfeProc.
func TestRemontarProcUsaOPrimeiroProtocoloDaResposta(t *testing.T) {
	prot := func(nprot string) string {
		return `<protNFe versao="4.00"><infProt><nProt>` + nprot + `</nProt></infProt></protNFe>`
	}
	resposta := `<retConsSitNFe xmlns="http://www.portalfiscal.inf.br/nfe"><proc>` + prot("111") + `</proc>` + prot("222") + `</retConsSitNFe>`
	b := remontarProc(nil, fiscal.Nota{}, []byte(resposta), []byte(adocNFeAssinada))
	d := etree.NewDocument()
	if err := d.ReadFromBytes(b); err != nil || textoDe(d.Root(), "protNFe", "infProt", "nProt") != "111" {
		t.Fatalf("deveria usar o primeiro protNFe: %v %q", err, b)
	}
}
