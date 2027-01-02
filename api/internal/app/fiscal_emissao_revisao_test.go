package app_test

// Testes da revisão independente da X-05: cada achado tem um teste que falhava antes da correção.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"nitrous/api/internal/platform/authctx"

	"nitrous/api/internal/app"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
)

// sefazRoteiro é um emissor com respostas roteirizadas: cada teste diz o que a SEFAZ responde em cada chamada.
type sefazRoteiro struct {
	autorizarFn func(fiscal.Nota) (fiscal.Retorno, error)
	consultarFn func(chave string) (fiscal.Retorno, error)
	reciboFn    func(recibo string) (fiscal.Retorno, error)
	cancelarFn  func(fiscal.Evento) (fiscal.Retorno, error)
	cartaFn     func(fiscal.Evento) (fiscal.Retorno, error)

	autorizar, consultar, recibo, cancelar, carta, inutilizar, assinar atomic.Int32
	segura                                                             chan struct{} // Autorizar espera ser fechado
	seguraCancelar                                                     chan struct{} // Cancelar espera ser fechado
	notasVistas                                                        chan fiscal.Nota
	seqsCarta                                                          chan int
	assinarErro                                                        error // AssinarNota devolve este erro (o ensaio de assinatura da reserva)
}

func novoRoteiro() *sefazRoteiro {
	return &sefazRoteiro{notasVistas: make(chan fiscal.Nota, 50), seqsCarta: make(chan int, 50)}
}

func autorizadaDe(n fiscal.Nota) fiscal.Retorno {
	xml, chave, _ := sefaz.GerarXML(n)
	corpo := strings.TrimSpace(strings.TrimPrefix(string(xml), `<?xml version="1.0" encoding="UTF-8"?>`))
	prot := fmt.Sprintf("1352600%08d", n.Numero)
	return fiscal.Retorno{CStat: 100, XMotivo: "Autorizado o uso da NF-e", Chave: chave, Protocolo: prot,
		XMLAutorizado: []byte(`<?xml version="1.0" encoding="UTF-8"?><nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00">` + corpo + protocoloXML(chave, prot) + `</nfeProc>`)}
}

func protocoloXML(chave, prot string) string {
	return `<protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><chNFe>` + chave + `</chNFe><dhRecbto>` + time.Now().Format(time.RFC3339) + `</dhRecbto><nProt>` + prot + `</nProt><cStat>100</cStat><xMotivo>Autorizado o uso da NF-e</xMotivo></infProt></protNFe>`
}

// confirmada é o que a consulta (por chave ou por recibo) devolve quando a SEFAZ já autorizou a nota.
func confirmada(chave string) fiscal.Retorno {
	prot := "135260000000321"
	return fiscal.Retorno{CStat: 100, XMotivo: "Autorizado o uso da NF-e", Chave: chave, Protocolo: prot, XMLResposta: []byte(`<retConsSitNFe versao="4.00">` + protocoloXML(chave, prot) + `</retConsSitNFe>`)}
}

func loteRecebido(recibo string) fiscal.Retorno {
	return fiscal.Retorno{CStat: 103, XMotivo: "Lote recebido com sucesso", XMLResposta: []byte(`<retEnviNFe versao="4.00"><tpAmb>2</tpAmb><cStat>103</cStat><xMotivo>Lote recebido com sucesso</xMotivo><infRec><nRec>` + recibo + `</nRec></infRec></retEnviNFe>`)}
}

func (f *sefazRoteiro) Autorizar(ctx context.Context, n fiscal.Nota) (fiscal.Retorno, error) {
	f.autorizar.Add(1)
	f.notasVistas <- n
	if f.segura != nil {
		<-f.segura
	}
	if f.autorizarFn != nil {
		return f.autorizarFn(n)
	}
	return autorizadaDe(n), nil
}

func (f *sefazRoteiro) Consultar(_ context.Context, chave string) (fiscal.Retorno, error) {
	f.consultar.Add(1)
	if f.consultarFn != nil {
		return f.consultarFn(chave)
	}
	return fiscal.Retorno{CStat: 217, XMotivo: "Rejeição: NF-e não consta na base de dados da SEFAZ", Chave: chave}, nil
}

func (f *sefazRoteiro) ConsultarRecibo(_ context.Context, recibo string) (fiscal.Retorno, error) {
	f.recibo.Add(1)
	if f.reciboFn != nil {
		return f.reciboFn(recibo)
	}
	return fiscal.Retorno{CStat: 105, XMotivo: "Lote em processamento"}, nil
}

// AssinarNota existe só para contar: a remontagem do nfeProc não deve assinar de novo o que já foi guardado na reserva.
func (f *sefazRoteiro) AssinarNota(n fiscal.Nota) ([]byte, string, error) {
	f.assinar.Add(1)
	if f.assinarErro != nil {
		return nil, "", f.assinarErro
	}
	xml, chave, err := sefaz.GerarXML(n)
	return xml, chave, err
}

func (f *sefazRoteiro) Cancelar(_ context.Context, ev fiscal.Evento) (fiscal.Retorno, error) {
	f.cancelar.Add(1)
	if f.seguraCancelar != nil {
		<-f.seguraCancelar
	}
	if f.cancelarFn != nil {
		return f.cancelarFn(ev)
	}
	return fiscal.Retorno{CStat: 135, XMotivo: "Evento registrado e vinculado a NF-e", Protocolo: "135260100001"}, nil
}

func (f *sefazRoteiro) CartaCorrecao(_ context.Context, ev fiscal.Evento) (fiscal.Retorno, error) {
	f.carta.Add(1)
	f.seqsCarta <- ev.Sequencia
	if f.cartaFn != nil {
		return f.cartaFn(ev)
	}
	return fiscal.Retorno{CStat: 135, XMotivo: "Evento registrado e vinculado a NF-e", Protocolo: fmt.Sprintf("13526020%04d", ev.Sequencia)}, nil
}

func (f *sefazRoteiro) Inutilizar(context.Context, fiscal.Inutilizacao) (fiscal.Retorno, error) {
	f.inutilizar.Add(1)
	return fiscal.Retorno{CStat: 102, XMotivo: "Inutilização de número homologado", Protocolo: "135260000777"}, nil
}

func (f *sefazRoteiro) StatusServico(context.Context) (fiscal.Retorno, error) {
	return fiscal.Retorno{CStat: 107, XMotivo: "Serviço em operação"}, nil
}

func comRoteiro(f *sefazRoteiro) notas.FabricaEmissor {
	return func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }
}

func lerNotaJSON(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/fiscal/nfe/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

// esperaIncerta confere o estado de uma nota que pode estar autorizada na SEFAZ: nada de rejeitada, chave guardada e nota travada.
func esperaIncerta(t *testing.T, c *client, id string, x cenarioFiscal, rotulo string) map[string]any {
	t.Helper()
	n := lerNotaJSON(t, c, id)
	if n["status"] != "rascunho" || n["emissao_incerta"] != true || len(n["chave"].(string)) != 44 || n["editavel"] != false {
		t.Fatalf("%s: a nota deveria ficar incerta, com a chave guardada e sem edição: %v", rotulo, n)
	}
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, notaBody(x, "Venda de mercadoria", destCompleto, "1", "5")), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{id}}), 409)
	return n
}

// ---------- A2: o que não é rejeição da nota nunca a marca como rejeitada ----------

func TestFiscalEmissaoLoteRecebidoGuardaOReciboEConfirmaPeloRecibo(t *testing.T) {
	f := novoRoteiro()
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) { return loteRecebido("135000000000123"), nil }
	_, c, x := cenarioEmissao(t, "Mercado Recibo", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)

	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 409)
	if !strings.Contains(strings.ToLower(string(r.Body)), "aguardando") {
		t.Fatalf("a resposta deveria pedir para aguardar e consultar: %s", r.Body)
	}
	n := esperaIncerta(t, c, id, x, "lote recebido")
	// a nota ainda pode estar no lote: não dá para inutilizar a numeração dela
	num := int64(n["numero"].(float64))
	expect(t, c.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"serie": 1, "inicial": num, "final": num, "justificativa": "Tentativa de inutilizar nota em lote"}), 422)
	if f.inutilizar.Load() != 0 {
		t.Fatal("a inutilização não deveria chegar à SEFAZ")
	}

	// o lote termina de processar: o recibo guardado confirma a autorização, sem reenviar a nota
	chave := n["chave"].(string)
	var recebido atomic.Value
	f.reciboFn = func(rec string) (fiscal.Retorno, error) {
		recebido.Store(rec)
		return confirmada(chave), nil
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || r.M()["emissao_incerta"] != false || r.M()["chave"] != chave {
		t.Fatalf("depois do recibo: %s", r.Body)
	}
	if rec, _ := recebido.Load().(string); rec != "135000000000123" {
		t.Fatalf("o recibo guardado não foi usado: %q", rec)
	}
	if f.autorizar.Load() != 1 {
		t.Fatalf("a nota não pode ser enviada de novo: %d envios", f.autorizar.Load())
	}
}

func TestFiscalEmissaoDuplicidadeSemConfirmacaoFicaIncerta(t *testing.T) {
	f := novoRoteiro()
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 204, XMotivo: "Rejeição: Duplicidade de NF-e"}, nil
	}
	_, c, x := cenarioEmissao(t, "Mercado Duplicidade", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)

	// a consulta não confirma (217): continua incerta, nunca rejeitada
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	n := esperaIncerta(t, c, id, x, "204 sem confirmação")
	chave := n["chave"].(string)

	// a SEFAZ confirma depois: a nota é autorizada pela chave que já tinha
	f.consultarFn = func(k string) (fiscal.Retorno, error) { return confirmada(k), nil }
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || r.M()["chave"] != chave {
		t.Fatalf("depois da confirmação: %s", r.Body)
	}
}

type sefazRoteiroComXML struct {
	*sefazRoteiro
	enviosXML atomic.Int32
}

func (f *sefazRoteiroComXML) AutorizarXML(context.Context, fiscal.Nota, []byte, string) (fiscal.Retorno, error) {
	f.enviosXML.Add(1)
	return fiscal.Retorno{CStat: 215, XMotivo: "Falha no esquema XML"}, nil
}

func TestFiscalEmissaoRetomadaNFeUsaAutorizarAposConsulta217(t *testing.T) {
	f := &sefazRoteiroComXML{sefazRoteiro: novoRoteiro()}
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) { return fiscal.Retorno{}, errors.New("timeout no envio") }
	h, c, x := cenarioEmissao(t, "Retomada NF-e normal", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	url := "/v1/fiscal/nfe/" + id + "/emitir"

	expect(t, c.do("POST", url, nil), 409)
	chave := esperaIncerta(t, c, id, x, "timeout no envio")["chave"]
	var xml string
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT xml_enviado FROM notas_fiscais WHERE id=$1`, id).Scan(&xml); err != nil || xml == "" {
		t.Fatalf("XML reservado ausente: %v", err)
	}

	f.autorizarFn = nil
	r := c.do("POST", url, nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || r.M()["chave"] != chave {
		t.Fatalf("retomada não autorizou a mesma NF-e: %s", r.Body)
	}
	if f.consultar.Load() != 1 || f.autorizar.Load() != 2 || f.enviosXML.Load() != 0 {
		t.Fatalf("consultas=%d autorizações=%d envios XML=%d", f.consultar.Load(), f.autorizar.Load(), f.enviosXML.Load())
	}
}

func TestFiscalEmissao539ConsultaAChaveInformadaNoMotivo(t *testing.T) {
	f := novoRoteiro()
	var outra atomic.Value
	f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) {
		chave, _, _ := sefaz.GerarChave(n)
		o := chave[:35] + "99999999" + chave[43:] // a SEFAZ já tem esta numeração com outro cNF
		outra.Store(o)
		return fiscal.Retorno{CStat: 539, XMotivo: "Rejeição: Duplicidade de NF-e, com diferença na Chave de Acesso [chNFe:" + o + "]"}, nil
	}
	h, c, x := cenarioEmissao(t, "Mercado Cinco Tres Nove", comRoteiro(f), false)

	// a consulta da chave informada não confirma: incerta, não rejeitada
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	esperaIncerta(t, c, id, x, "539 sem confirmação")

	// a consulta da chave do motivo confirma a autorização de OUTRA chave: o documento guardado não é o autorizado,
	// então a nota NÃO vira autorizada nem recebe o protocolo alheio; fica aguardando a conciliação, com o alerta e a auditoria
	f.consultarFn = func(k string) (fiscal.Retorno, error) {
		if k == outra.Load().(string) {
			return confirmada(k), nil
		}
		return fiscal.Retorno{CStat: 217, XMotivo: "NF-e não consta na base de dados da SEFAZ", Chave: k}, nil
	}
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), outra.Load().(string)) || !strings.Contains(string(r.Body), "conciliar") {
		t.Fatalf("o alerta deveria citar a chave autorizada pela SEFAZ e pedir conciliação: %s", r.Body)
	}
	esperaIncerta(t, c, id, x, "539 com outra chave autorizada")
	esperaNenhumProcGravado(t, h, id)
	var alertas int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade_id=$1 AND acao='chave_divergente'`, id).Scan(&alertas); err != nil || alertas < 1 {
		t.Fatalf("a divergência deveria ficar na auditoria: %d %v", alertas, err)
	}
}

// esperaNenhumProcGravado confere que a nota não ficou autorizada nem com nfeProc/protocolo gravados.
func esperaNenhumProcGravado(t *testing.T, h *harness, id string) {
	t.Helper()
	var status string
	var xml, protocolo *string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT status, xml, protocolo FROM notas_fiscais WHERE id=$1`, id).Scan(&status, &xml, &protocolo); err != nil {
		t.Fatal(err)
	}
	if status == "autorizada" || xml != nil || (protocolo != nil && *protocolo != "") {
		t.Fatalf("nenhum nfeProc podia ser gravado: status=%s xml=%v protocolo=%v", status, xml != nil, protocolo)
	}
}

// A mesma chave que a SEFAZ já tem (204) conclui com um nfeProc coerente; uma chave diferente (539) nunca vira autorizada, mesmo
// depois de uma nova tentativa, e a SEFAZ responder com o protocolo de outra chave à consulta da própria chave também é barrado.
func TestFiscalEmissaoChaveDivergenteNuncaGravaNfeProcInconsistente(t *testing.T) {
	f := novoRoteiro()
	h, c, x := cenarioEmissao(t, "Mercado Chave Divergente", comRoteiro(f), false)
	var outra atomic.Value
	trocada := func(n fiscal.Nota) string {
		chave, _, _ := sefaz.GerarChave(n)
		return chave[:35] + "99999999" + chave[43:]
	}

	// 204: mesma chave; a consulta confirma e o proc junta o documento ao protocolo da mesma chave
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 204, XMotivo: "Rejeição: Duplicidade de NF-e"}, nil
	}
	f.consultarFn = func(k string) (fiscal.Retorno, error) { return confirmada(k), nil }
	id := novaNFe(t, c, x, nil)["id"].(string)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	chave := r.M()["chave"].(string)
	var xml string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT xml FROM notas_fiscais WHERE id=$1`, id).Scan(&xml); err != nil {
		t.Fatal(err)
	}
	if r.M()["status"] != "autorizada" || !strings.Contains(xml, `Id="NFe`+chave+`"`) || !strings.Contains(xml, "<chNFe>"+chave+"</chNFe>") {
		t.Fatalf("o nfeProc deveria juntar documento e protocolo da mesma chave: %s", xml)
	}

	// 539: outra chave autorizada; duas tentativas seguidas, nenhuma grava proc
	f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) {
		o := trocada(n)
		outra.Store(o)
		return fiscal.Retorno{CStat: 539, XMotivo: "Rejeição: Duplicidade de NF-e, com diferença na Chave de Acesso [chNFe:" + o + "]"}, nil
	}
	f.consultarFn = func(k string) (fiscal.Retorno, error) {
		if o, _ := outra.Load().(string); k == o {
			return confirmada(k), nil
		}
		return fiscal.Retorno{CStat: 217, XMotivo: "NF-e não consta na base de dados da SEFAZ", Chave: k}, nil
	}
	id = novaNFe(t, c, x, nil)["id"].(string)
	for i := 0; i < 2; i++ {
		expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
		esperaNenhumProcGravado(t, h, id)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil), 200)
	esperaNenhumProcGravado(t, h, id)

	// a consulta da própria chave devolve o protocolo de outra: também não vira autorizada
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 204, XMotivo: "Rejeição: Duplicidade de NF-e"}, nil
	}
	f.consultarFn = func(k string) (fiscal.Retorno, error) {
		return confirmada(k[:35] + "88888888" + k[43:]), nil
	}
	id = novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	esperaNenhumProcGravado(t, h, id)
}

func TestFiscalEmissaoErroDeLoteNaoRejeitaANota(t *testing.T) {
	f := novoRoteiro()
	var cs atomic.Int32
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: int(cs.Load()), XMotivo: "Erro de lote (teste)"}, nil
	}
	_, c, x := cenarioEmissao(t, "Mercado Erro Lote", comRoteiro(f), false)
	for _, codigo := range []int32{108, 109, 999} {
		cs.Store(codigo)
		id := novaNFe(t, c, x, nil)["id"].(string)
		expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
		esperaIncerta(t, c, id, x, fmt.Sprintf("cStat %d", codigo))
	}

	// uma rejeição da própria nota continua rejeitada, editável e sem chave
	cs.Store(778)
	id := novaNFe(t, c, x, nil)["id"].(string)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "rejeitada" || r.M()["editavel"] != true || r.M()["chave"] != "" || r.M()["emissao_incerta"] != false {
		t.Fatalf("rejeição da nota: %s", r.Body)
	}
}

func TestFiscalExcluirSoDevolveONumeroDeNotaNuncaEnviada(t *testing.T) {
	f := novoRoteiro()
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 778, XMotivo: "Rejeição: NCM inexistente"}, nil
	}
	_, c, x := cenarioEmissao(t, "Mercado Numero Excluir", comRoteiro(f), false)

	// rascunho que nunca foi enviado: excluir devolve o número ao contador
	a := novaNFe(t, c, x, nil)
	expect(t, c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{a["id"].(string)}}), 200)
	b := novaNFe(t, c, x, nil)
	if b["numero"] != a["numero"] {
		t.Fatalf("o número de um rascunho nunca enviado deveria voltar: %v e %v", a["numero"], b["numero"])
	}

	// nota que a SEFAZ já recebeu e rejeitou: o número não volta (a SEFAZ conhece a numeração)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+b["id"].(string)+"/emitir", nil), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{b["id"].(string)}}), 200)
	d := novaNFe(t, c, x, nil)
	if d["numero"].(float64) != b["numero"].(float64)+1 {
		t.Fatalf("o número de uma nota enviada não pode ser reutilizado: %v e depois %v", b["numero"], d["numero"])
	}
}

// ---------- M1: inutilização de nota incerta ou em transmissão ----------

func TestFiscalInutilizarBarraNotaEmTransmissao(t *testing.T) {
	f := novoRoteiro()
	f.segura = make(chan struct{})
	_, c, x := cenarioEmissao(t, "Mercado Inutiliza Transmissao", comRoteiro(f), false)
	n := novaNFe(t, c, x, nil)
	id, num := n["id"].(string), int64(n["numero"].(float64))

	feito := make(chan int, 1)
	go func() { feito <- c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil).Status }()
	dbtest.Esperar(t, func() bool { return f.autorizar.Load() != 0 }, 5*time.Second, func() string { return "a emissão não chegou ao emissor" }, 25*time.Millisecond)
	r := c.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"serie": 1, "inicial": num, "final": num, "justificativa": "Tentativa durante o envio da nota"})
	status := r.Status
	close(f.segura)
	<-feito
	if status != 422 || f.inutilizar.Load() != 0 {
		t.Fatalf("a nota em transmissão não pode ser inutilizada: status %d, chamadas %d: %s", status, f.inutilizar.Load(), r.Body)
	}
	if lerNotaJSON(t, c, id)["status"] != "autorizada" {
		t.Fatal("a nota deveria ter sido autorizada")
	}
}

// ---------- M2: o resultado da SEFAZ é gravado mesmo se o cliente HTTP desiste ----------

func esperarNota(t *testing.T, c *client, id, status string) map[string]any {
	t.Helper()
	var n map[string]any
	dbtest.Esperar(t, func() bool {
		n = lerNotaJSON(t, c, id)
		return n["status"] == status
	}, 5*time.Second, func() string {
		return fmt.Sprintf("a nota deveria ficar %s, mas está %v (incerta=%v)", status, n["status"], n["emissao_incerta"])
	}, 50*time.Millisecond)
	return n
}

func TestFiscalResultadoSobreviveAoClienteQueDesiste(t *testing.T) {
	f := novoRoteiro()
	f.segura = make(chan struct{})
	f.seguraCancelar = make(chan struct{})
	_, c, x := cenarioEmissao(t, "Mercado Cliente Desiste", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)

	// o cliente HTTP desiste enquanto a SEFAZ ainda não respondeu à autorização
	desiste := func(caminho string, corpo string, chamadas *atomic.Int32) {
		ctx, cancela := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, "POST", c.h.srv.URL+caminho, strings.NewReader(corpo))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+c.token)
		go func() { _, _ = http.DefaultClient.Do(req) }()
		dbtest.Esperar(t, func() bool { return chamadas.Load() != 0 }, 5*time.Second, func() string { return "a chamada não chegou ao emissor" }, 25*time.Millisecond)
		cancela()
		time.Sleep(300 * time.Millisecond) // espera:ok o servidor percebe a conexão fechada: não há estado do lado do teste para esperar
	}
	desiste("/v1/fiscal/nfe/"+id+"/emitir", "", &f.autorizar)
	close(f.segura)
	n := esperarNota(t, c, id, "autorizada")
	if n["emissao_incerta"] != false || n["transmitindo"] != false {
		t.Fatalf("a autorização deveria estar gravada por inteiro: %v", n)
	}

	// o mesmo vale para o cancelamento
	desiste("/v1/fiscal/nfe/"+id+"/cancelar", `{"justificativa":"Cancelamento com cliente que desistiu"}`, &f.cancelar)
	close(f.seguraCancelar)
	esperarNota(t, c, id, "cancelada")
	var evs []map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id+"/eventos", nil).JSON(&evs)
	achou := false
	for _, e := range evs {
		if e["acao"] == "cancelada" {
			achou = true
		}
	}
	if !achou {
		t.Fatalf("o histórico deveria registrar o cancelamento: %v", evs)
	}
}

// ---------- M3: a sequência da carta de correção não fica presa ----------

func TestFiscalCartaSequenciaNaoFicaPresaDepoisDeFalhaDeRede(t *testing.T) {
	f := novoRoteiro()
	var cai atomic.Bool
	f.cartaFn = func(ev fiscal.Evento) (fiscal.Retorno, error) {
		if cai.Load() {
			return fiscal.Retorno{}, errors.New("timeout aguardando a SEFAZ")
		}
		if ev.Sequencia == 1 { // a primeira tentativa chegou à SEFAZ mesmo sem resposta
			return fiscal.Retorno{CStat: 573, XMotivo: "Rejeição: Duplicidade de evento"}, nil
		}
		return fiscal.Retorno{CStat: 135, XMotivo: "Evento registrado e vinculado a NF-e", Protocolo: "135260200002"}, nil
	}
	_, c, x := cenarioEmissao(t, "Mercado Carta Sequencia", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)

	cai.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/carta-correcao", map[string]any{"texto": "Corrige o endereço de entrega"}), 409)
	cai.Store(false)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/carta-correcao", map[string]any{"texto": "Corrige o endereço de entrega"})
	expect(t, r, 200)
	if r.M()["status"] != "registrado" || r.M()["sequencia"].(float64) != 2 {
		t.Fatalf("a nova carta deveria usar a sequência seguinte, sem ficar presa na que ficou sem resposta: %s", r.Body)
	}
}

func TestFiscalCartaDuplicidadeConfirmadaPelaConsultaViraRegistrada(t *testing.T) {
	f := novoRoteiro()
	f.cartaFn = func(ev fiscal.Evento) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 573, XMotivo: "Rejeição: Duplicidade de evento"}, nil
	}
	_, c, x := cenarioEmissao(t, "Mercado Carta Duplicada", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	chave := lerNotaJSON(t, c, id)["chave"].(string)
	f.consultarFn = func(string) (fiscal.Retorno, error) {
		xml := `<retConsSitNFe versao="4.00"><cStat>100</cStat><procEventoNFe versao="1.00"><evento><infEvento><chNFe>` + chave + `</chNFe><tpEvento>110110</tpEvento><nSeqEvento>1</nSeqEvento>` +
			`<detEvento><xCorrecao>Corrige o endereço de entrega</xCorrecao></detEvento></infEvento></evento><retEvento><infEvento><cStat>135</cStat><nProt>135260200009</nProt></infEvento></retEvento></procEventoNFe></retConsSitNFe>`
		return fiscal.Retorno{CStat: 100, XMotivo: "Autorizado o uso da NF-e", Chave: chave, XMLResposta: []byte(xml)}, nil
	}
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/carta-correcao", map[string]any{"texto": "Corrige o endereço de entrega"})
	expect(t, r, 200)
	if r.M()["status"] != "registrado" || r.M()["protocolo"] != "135260200009" {
		t.Fatalf("a duplicidade confirmada pela consulta deveria virar evento registrado: %s", r.Body)
	}
}

// ---------- B5: cancelamento: o 101 não é resposta de evento; o 573 se confirma pela consulta ----------

func TestFiscalCancelamento101NaoEAceitoE573ConfirmaPelaConsulta(t *testing.T) {
	f := novoRoteiro()
	_, c, x := cenarioEmissao(t, "Mercado Cancela 573", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)

	f.cancelarFn = func(fiscal.Evento) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 101, XMotivo: "Cancelamento de NF-e homologado"}, nil
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "Cancelamento com resposta estranha"}), 422)
	if lerNotaJSON(t, c, id)["status"] != "autorizada" {
		t.Fatal("o cStat 101 não é resposta de evento: a nota não pode ficar cancelada")
	}

	// 573 (evento já registrado): a consulta confirma que a nota está cancelada
	f.cancelarFn = func(fiscal.Evento) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 573, XMotivo: "Rejeição: Duplicidade de evento"}, nil
	}
	f.consultarFn = func(k string) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 101, XMotivo: "Cancelamento de NF-e homologado", Chave: k, Protocolo: "135260100777"}, nil
	}
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "Cancelamento já registrado antes"})
	expect(t, r, 200)
	if r.M()["status"] != "cancelada" {
		t.Fatalf("o 573 confirmado pela consulta deveria deixar a nota cancelada: %s", r.Body)
	}
}

// ---------- B1 e B2: data de emissão "agora" e XML assinado na reserva ----------

func TestFiscalEmissaoUsaDataAtualEMantemOXmlAssinadoNaReserva(t *testing.T) {
	f := novoRoteiro()
	h, c, x := cenarioEmissao(t, "Mercado Data Emissao", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	// o rascunho ficou parado dois dias: a emissão não pode sair com a data antiga (rejeições 704 e 228)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET emissao = now() - interval '2 days' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{}, errors.New("timeout aguardando a SEFAZ")
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	primeira := <-f.notasVistas
	if d := time.Since(primeira.Emissao); d > 2*time.Minute || d < -time.Minute {
		t.Fatalf("dhEmi deveria ser agora, mas está %v atrás", d)
	}

	// a resposta se perdeu: a nova tentativa mantém a data e o cNF, para a chave e a assinatura não mudarem
	f.autorizarFn = nil
	f.consultarFn = func(k string) (fiscal.Retorno, error) { return confirmada(k), nil }
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" {
		t.Fatalf("depois da consulta: %s", r.Body)
	}
	// o XML autorizado vem do que foi assinado na reserva: nada de assinar de novo na remontagem
	if f.assinar.Load() != 1 {
		t.Fatalf("o XML deveria ser assinado só na reserva (1 vez), foi %d", f.assinar.Load())
	}
	xml := c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil)
	expect(t, xml, 200)
	if !strings.Contains(string(xml.Body), "<nfeProc") || !strings.Contains(string(xml.Body), "<protNFe") {
		t.Fatalf("xml: %s", xml.Body)
	}
}

// ---------- B3: isolamento de verdade, como o papel da aplicação ----------

func TestIsolamentoFiscalEmissaoComoPapelDaAplicacao(t *testing.T) {
	f := novoRoteiro()
	h, a, xa := cenarioEmissao(t, "Isolamento Emissao A", comRoteiro(f), false)
	bc, _ := h.empresa("Isolamento Emissao B")
	montarFiscal(t, bc)

	id := novaNFe(t, a, xa, nil)["id"].(string)
	expect(t, a.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	expect(t, a.do("POST", "/v1/fiscal/nfe/"+id+"/carta-correcao", map[string]any{"texto": "Correção de teste da empresa A"}), 200)
	expect(t, a.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"serie": 1, "inicial": 70, "final": 71, "justificativa": "Numeração pulada por erro"}), 200)
	expect(t, a.do("POST", "/v1/fiscal/nfe/"+id+"/email", map[string]any{"para": "a@nitrous.test"}), 200)

	ctx := context.Background()
	var tenantA, tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Isolamento Emissao A'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Isolamento Emissao B'`).Scan(&tenantB)
	contar := func(tenant, tabela string) int {
		tx, err := h.db.App.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if tenant != "" {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenant); err != nil {
				t.Fatal(err)
			}
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, tabela := range []string{"nota_eventos", "fiscal_inutilizacoes", "nota_envios"} {
		if n := contar(tenantA, tabela); n == 0 {
			t.Fatalf("%s: a empresa A deveria ver os próprios registros", tabela)
		}
		if n := contar(tenantB, tabela); n != 0 {
			t.Fatalf("%s: a empresa B viu %d registros da A", tabela, n)
		}
		if n := contar("", tabela); n != 0 {
			t.Fatalf("%s: sem tenant o RLS deveria devolver zero, veio %d", tabela, n)
		}
	}
}

// ---------- B4: consultar_nfe muda estado e exige escrita ----------

func TestMCPConsultarNFeExigeEscritaEPermissaoDeEmitir(t *testing.T) {
	f := novoRoteiro()
	_, c, x := cenarioEmissao(t, "Mercado MCP Consulta", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{}, errors.New("timeout aguardando a SEFAZ")
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)

	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"}) // P-01b: o padrão fiscal é bloquear; aqui a empresa libera para testar a ferramenta
	leitura := c.h.sessaoMCP(t, c)
	emissor := c.h.sessaoMCP(t, c, "mcp:read", "mcp:write")

	ctx := context.Background()
	res, _ := leitura.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_nfe", Arguments: map[string]any{"id": id}})
	if res == nil || !res.IsError {
		t.Fatal("consultar_nfe muda o estado da nota: uma chave só de leitura não pode chamá-la")
	}
	lista, err := leitura.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range lista.Tools {
		if tool.Name == "consultar_nfe" && tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
			t.Fatal("consultar_nfe não pode ser anunciada como somente leitura")
		}
	}
	f.consultarFn = func(k string) (fiscal.Retorno, error) { return confirmada(k), nil }
	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_nfe", Arguments: map[string]any{"id": id}})
	if res == nil || res.IsError || !strings.Contains(textoMCP(res), `"atualizada":true`) {
		t.Fatalf("consultar_nfe com escrita deveria confirmar a autorização: %+v", res)
	}
}

func TestFiscalConsultarExigePermissaoDeEmitir(t *testing.T) {
	f := novoRoteiro()
	h, c, x := cenarioEmissao(t, "Mercado Consulta Permissao", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{}, errors.New("timeout aguardando a SEFAZ")
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)

	// um usuário que só pode ver notas fiscais
	var g map[string]any
	r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só vê notas", "permissoes": []string{"fiscal.notas.ver"}})
	expect(t, r, 201)
	r.JSON(&g)
	email := fmt.Sprintf("so.ve.%d@nitrous.test", time.Now().UnixNano())
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"]
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Só Vê", "email": email, "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "senha": "senha-forte-123", "grupo_id": g["id"]}}), 201)
	login := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, login, 200)
	u := &client{h: h, token: login.M()["access_token"].(string)}
	expect(t, u.do("GET", "/v1/fiscal/nfe/"+id, nil), 200)
	expect(t, u.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil), 403)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil), 200)
}

// ---------- B6: o SMTP fica fora da transação do banco ----------

type remetenteQueOlhaOBanco struct {
	mail.Memoria
	h          *harness
	abertas    atomic.Int32
	foiChamado atomic.Bool
}

func (r *remetenteQueOlhaOBanco) Enviar(ctx context.Context, m mail.Msg) error {
	r.foiChamado.Store(true)
	var n int32
	_ = r.h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND usename = 'nitrous_app' AND state LIKE 'idle in transaction%'`).Scan(&n)
	r.abertas.Store(n)
	return r.Memoria.Enviar(ctx, m)
}

func TestFiscalEmailNaoSeguraATransacaoDoBancoDuranteOEnvio(t *testing.T) {
	f := novoRoteiro()
	h, c, x := cenarioEmissao(t, "Mercado Email Fora Da Tx", comRoteiro(f), false)
	rem := &remetenteQueOlhaOBanco{h: h}
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Fabrica: comRoteiro(f), Mail: rem, AppURL: "https://erp.nitrous.test"})
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/email", map[string]any{"para": "cliente@nitrous.test"}), 200)
	if !rem.foiChamado.Load() {
		t.Fatal("o e-mail deveria ter sido enviado")
	}
	if rem.abertas.Load() != 0 {
		t.Fatalf("o envio do e-mail aconteceu com %d transações abertas no banco", rem.abertas.Load())
	}
	var envios []map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id+"/envios", nil).JSON(&envios)
	if len(envios) != 1 || envios[0]["status"] != "enviado" {
		t.Fatalf("o envio deveria constar na lista: %v", envios)
	}
}

// ---------- M5: o emissor simulado só roda em ambientes explícitos ----------

func TestEmissorSimuladoSoEmAmbientesExplicitos(t *testing.T) {
	for _, env := range []string{"dev", "test", "ci"} {
		if !config.EmissorSimuladoPermitido(env) {
			t.Fatalf("o simulado deveria valer em %q", env)
		}
	}
	for _, env := range []string{"prod", "production", "staging", "", "homolog"} {
		if config.EmissorSimuladoPermitido(env) {
			t.Fatalf("o simulado não pode valer em %q", env)
		}
	}
}

func TestSubidaRecusaEmissorSimuladoForaDosAmbientesDeTeste(t *testing.T) {
	h := setup(t)
	for _, env := range []string{"prod", "staging"} {
		func() {
			defer func() {
				msg, _ := recover().(string)
				if !strings.Contains(msg, "simulado") {
					t.Fatalf("env %q: a subida deveria ser recusada com pânico explicando o motivo, veio %q", env, msg)
				}
			}()
			app.New(config.Config{Env: env, JWTSecret: "segredo-de-teste-com-tamanho-suficiente", FiscalKey: "chave-de-teste-fiscal-com-tamanho-suficiente", FiscalEmissor: "simulado"}, h.db)
		}()
	}
}

func TestFiscalEmissaoBahiaSimplesELucroReal(t *testing.T) {
	for _, crt := range []int{1, 3} {
		t.Run(fmt.Sprintf("CRT%d", crt), func(t *testing.T) {
			f := novoRoteiro()
			h, c, x := cenarioEmissao(t, fmt.Sprintf("Bahia CRT%d", crt), comRoteiro(f), false)
			emissaoEm2026(h) // PIS e Cofins no XML: nota de 2026
			expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": crt, "uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "cep": "40020000"})), 200)
			b := notaBody(x, "Venda de mercadoria", destCompleto, "1", "100")
			if crt == 3 {
				regra := map[string]any{"ipi": map[string]any{"situacao": "53"}, "ibscbs": map[string]any{"situacao": "000", "classificacao": "000001", "cbs": map[string]any{}, "ibs_estadual": map[string]any{}, "ibs_municipal": map[string]any{}}, "ufs": []string{}, "icms": map[string]any{"situacao": "00", "origem": 0, "aliquota": "20.5"}, "pis": map[string]any{"situacao": "01", "aliquota": "1.65"}, "cofins": map[string]any{"situacao": "01", "aliquota": "7.6"}}
				r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Lucro Real BA", "regras": []map[string]any{regra}})
				expect(t, r, 201)
				b["itens"].([]map[string]any)[0]["grupo_id"] = r.M()["id"]
			}
			r := c.do("POST", "/v1/fiscal/nfe", b)
			expect(t, r, 201)
			id := r.M()["id"].(string)
			r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
			expect(t, r, 200)
			if r.M()["status"] != "autorizada" {
				t.Fatalf("emissão BA: %s", r.Body)
			}
			var n fiscal.Nota
			select {
			case n = <-f.notasVistas:
			case <-time.After(5 * time.Second):
				t.Fatal("emissor não recebeu a nota")
			}
			xml, chave, err := sefaz.GerarXML(n)
			if err != nil || !strings.HasPrefix(chave, "29") || !strings.Contains(string(xml), fmt.Sprintf("<CRT>%d</CRT>", crt)) {
				t.Fatalf("XML BA: %s, %v", xml, err)
			}
			if crt == 3 && (!strings.Contains(string(xml), "<pPIS>1.6500</pPIS>") || !strings.Contains(string(xml), "<pCOFINS>7.6000</pCOFINS>")) {
				t.Fatalf("tributação Lucro Real: %s", xml)
			}
		})
	}
}

func TestFiscalConsultaIndisponivelNaoLiberaReenvio(t *testing.T) {
	f := novoRoteiro()
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) { return fiscal.Retorno{}, errors.New("resposta perdida") }
	f.consultarFn = func(string) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 108, XMotivo: "Serviço paralisado"}, nil
	}
	_, c, x := cenarioEmissao(t, "Consulta indisponível", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	esperaIncerta(t, c, id, x, "consulta indisponível")
	if f.autorizar.Load() != 1 {
		t.Fatalf("reenviou sem confirmação: %d", f.autorizar.Load())
	}
}

func TestFiscalConsultaLeANotaMesmoSeClienteDesiste(t *testing.T) {
	f := novoRoteiro()
	h, c, x := cenarioEmissao(t, "Consulta cliente desiste", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome='Consulta cliente desiste'`).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(authctx.With(context.Background(), authctx.Principal{TenantID: tenant, Perms: []string{"*"}}))
	defer cancel()
	f.consultarFn = func(chave string) (fiscal.Retorno, error) { cancel(); return confirmada(chave), nil }
	out, err := h.app.Fiscal.Consultar(ctx, notas.NFe, uuid.MustParse(id))
	if err != nil || out.Nota.Status != "autorizada" {
		t.Fatalf("leitura após resposta: %+v, %v", out, err)
	}
}
