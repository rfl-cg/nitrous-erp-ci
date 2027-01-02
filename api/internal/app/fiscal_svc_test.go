package app_test

// svc-55: NF-e pelo servidor de contingência (SVC-AN/SVC-RS, NT 2013.007). Dois emissores falsos: o da SEFAZ da UF, que pode cair ou
// perder a resposta, e o do servidor reserva. Nada vai à SEFAZ de verdade.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/db/dbtest"
)

// sefazUF é a SEFAZ da UF: «fora» derruba status, envio e consulta; a consulta responde 217 até «temNota» (ou a chave estar em
// «tem»; a chave em «falha» não responde). Com «lote», o envio só devolve o recibo, e o recibo responde «reciboCStat» (0 = 105).
type sefazUF struct {
	sefazFalsa
	fora, temNota, lote atomic.Bool
	reciboCStat         atomic.Int32
	tem, falha          sync.Map
}

func (f *sefazUF) StatusServico(ctx context.Context) (fiscal.Retorno, error) {
	if f.fora.Load() {
		return fiscal.Retorno{}, errors.New("SEFAZ da UF fora do ar")
	}
	return f.sefazFalsa.StatusServico(ctx)
}
func (f *sefazUF) Autorizar(ctx context.Context, n fiscal.Nota) (fiscal.Retorno, error) {
	if f.fora.Load() {
		f.autorizar.Add(1)
		return fiscal.Retorno{}, errors.New("timeout aguardando a SEFAZ")
	}
	if f.lote.Load() {
		f.autorizar.Add(1)
		return loteRecebido("135000000000123"), nil
	}
	return f.sefazFalsa.Autorizar(ctx, n)
}
func (f *sefazUF) ConsultarRecibo(context.Context, string) (fiscal.Retorno, error) {
	if f.fora.Load() {
		return fiscal.Retorno{}, errors.New("consulta de recibo indisponivel")
	}
	if cs := int(f.reciboCStat.Load()); cs != 0 {
		return fiscal.Retorno{CStat: cs, XMotivo: "Rejeicao do lote de teste"}, nil
	}
	return fiscal.Retorno{CStat: 105, XMotivo: "Lote em processamento"}, nil
}
func (f *sefazUF) Consultar(_ context.Context, chave string) (fiscal.Retorno, error) {
	f.consultar.Add(1)
	_, falha := f.falha.Load(chave)
	_, tem := f.tem.Load(chave)
	switch {
	case f.fora.Load() || falha:
		return fiscal.Retorno{}, errors.New("consulta indisponivel")
	case f.temNota.Load() || tem:
		return fiscal.Retorno{CStat: 100, XMotivo: "Autorizado o uso da NF-e", Chave: chave, Protocolo: "135260000000999"}, nil
	}
	return fiscal.Retorno{CStat: 217, XMotivo: "NF-e nao consta na base de dados da SEFAZ", Chave: chave}, nil
}

// sefazReserva é a SVC: o status é configurável (0 = 107) e ela só conhece as próprias notas; a consulta responde 217 até «temNota».
type sefazReserva struct {
	sefazFalsa
	temNota atomic.Bool
	status  atomic.Int32
	mu      sync.Mutex
	ultima  fiscal.Nota
	// duplicada faz o envio responder 539; outra é a chave que o autorizador diz já ter com a mesma numeração.
	duplicada atomic.Bool
	outra     atomic.Value
}

func (f *sefazReserva) StatusServico(context.Context) (fiscal.Retorno, error) {
	cs := int(f.status.Load())
	if cs == 0 {
		cs = 107
	}
	return fiscal.Retorno{CStat: cs, XMotivo: "Resposta do servidor reserva de teste"}, nil
}
func (f *sefazReserva) Autorizar(ctx context.Context, n fiscal.Nota) (fiscal.Retorno, error) {
	f.mu.Lock()
	f.ultima = n
	f.mu.Unlock()
	if f.duplicada.Load() {
		f.autorizar.Add(1)
		n.CodigoNumerico = "99999999"
		outra := autorizadaDe(n).Chave
		f.outra.Store(outra)
		return fiscal.Retorno{CStat: 539, XMotivo: "Duplicidade [chNFe:" + outra + "]"}, nil
	}
	return f.sefazFalsa.Autorizar(ctx, n)
}
func (f *sefazReserva) Consultar(_ context.Context, chave string) (fiscal.Retorno, error) {
	f.consultar.Add(1)
	if outra, _ := f.outra.Load().(string); f.temNota.Load() || chave == outra {
		return fiscal.Retorno{CStat: 100, XMotivo: "Autorizado o uso da NF-e", Chave: chave, Protocolo: "935260000000999"}, nil
	}
	return fiscal.Retorno{CStat: 217, XMotivo: "NF-e nao consta na base de dados do servidor reserva", Chave: chave}, nil
}
func (f *sefazReserva) enviada() fiscal.Nota {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ultima
}

const justificativaSVC = "SEFAZ da UF sem responder desde o inicio da manha"

func pedidoSVC() map[string]any {
	return map[string]any{"justificativa": justificativaSVC, "confirmar": true}
}

func cenarioSVC(t *testing.T, nome string, ligar bool) (*harness, *client, cenarioFiscal, *sefazUF, *sefazReserva) {
	t.Helper()
	return cenarioSVCDe(t, nome, "SVC-AN", ligar) // a loja do cenário é de SP
}

// cenarioSVCDe é o cenarioSVC com o autorizador reserva esperado para a UF da loja.
func cenarioSVCDe(t *testing.T, nome, autorizador string, ligar bool) (*harness, *client, cenarioFiscal, *sefazUF, *sefazReserva) {
	t.Helper()
	uf, svc := &sefazUF{}, &sefazReserva{}
	h, c, x := cenarioEmissao(t, nome, func(sc sefaz.Config) (fiscal.Emissor, error) {
		if sc.Contingencia != "" {
			if sc.Contingencia != autorizador {
				t.Errorf("autorizador reserva: %q, esperava %q", sc.Contingencia, autorizador)
			}
			return svc, nil
		}
		return uf, nil
	}, false)
	t.Cleanup(notas.AjustarSondagemParaTeste(time.Second, time.Second))
	if ligar {
		expect(t, c.do("PUT", "/v1/fiscal/nfe/contingencia-svc", map[string]any{"ativa": true}), 200)
	}
	return h, c, x, uf, svc
}

func lerNFe(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/fiscal/nfe/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

// enviarSemResposta deixa a NF-e como fica quando o envio normal não tem retorno.
func enviarSemResposta(t *testing.T, c *client, uf *sefazUF, id string) {
	t.Helper()
	uf.fora.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	envelhecerEnvio(t, c.h, id) // a SEFAZ volta bem depois: o 217 já vale
}

// envelhecerEnvio põe o último envio da nota uma hora no passado, como se o tempo tivesse passado.
func envelhecerEnvio(t *testing.T, h *harness, id string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE audit_log SET created_at = created_at - interval '1 hour'
		WHERE entidade = 'nota_fiscal' AND entidade_id = $1 AND acao = 'enviada_sefaz'`, id); err != nil {
		t.Fatal(err)
	}
}

func TestNFeSVCDesligadaPorPadraoNaoMudaNada(t *testing.T) {
	h, c, x, uf, svc := cenarioSVC(t, "Mercado SVC Desligada", false)
	r := c.do("GET", "/v1/fiscal/nfe/contingencia-svc", nil)
	expect(t, r, 200)
	if r.M()["ativa"] != false {
		t.Fatalf("a chave deve nascer desligada: %s", r.Body)
	}
	id := novaNFe(t, c, x, nil)["id"].(string)
	enviarSemResposta(t, c, uf, id)
	for _, rota := range []string{"disponibilidade-svc", "emitir-svc"} {
		var corpo any
		if rota == "emitir-svc" {
			corpo = pedidoSVC()
		}
		r = c.do("POST", "/v1/fiscal/nfe/"+id+"/"+rota, corpo)
		expect(t, r, 409)
		if !strings.Contains(string(r.Body), "desativada") {
			t.Fatalf("%s desligada: %s", rota, r.Body)
		}
	}
	if svc.autorizar.Load() != 0 || svc.consultar.Load() != 0 {
		t.Fatal("com a chave desligada nada vai ao servidor reserva")
	}
	// quando a SEFAZ volta, a mesma nota sai normal: tpEmis 1, sem dhCont nem xJust, mesmo número
	uf.fora.Store(false)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	xml := string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body)
	if r.M()["numero"].(float64) != 1 || !strings.Contains(xml, "<tpEmis>1</tpEmis>") || strings.Contains(xml, "dhCont") || strings.Contains(xml, "xJust") {
		t.Fatalf("emissão normal mudou: %s\n%s", r.Body, xml)
	}

	// só quem administra liga; outra empresa não vê a chave nem a nota
	gestor, _ := usuarioComPerms(t, h, c, "Fiscal sem admin", "fiscal-svc@nitrous.test", []string{"fiscal.notas.ver", "fiscal.notas.emitir", "fiscal.auxiliares.ver", "fiscal.auxiliares.editar"})
	expect(t, gestor.do("PUT", "/v1/fiscal/nfe/contingencia-svc", map[string]any{"ativa": true}), 403)
	expect(t, c.do("PUT", "/v1/fiscal/nfe/contingencia-svc", map[string]any{"ativa": true}), 200)
	outra, _ := h.empresa("Mercado SVC Vizinha")
	r = outra.do("GET", "/v1/fiscal/nfe/contingencia-svc", nil)
	expect(t, r, 200)
	if r.M()["ativa"] != false {
		t.Fatalf("a chave vazou entre empresas: %s", r.Body)
	}
	expect(t, outra.do("PUT", "/v1/fiscal/nfe/contingencia-svc", map[string]any{"ativa": true}), 200)
	expect(t, outra.do("POST", "/v1/fiscal/nfe/"+id+"/disponibilidade-svc", nil), 404)
	expect(t, outra.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC()), 404)
}

func TestNFeSVCEmiteComOutroNumeroEConciliaQuandoASEFAZVolta(t *testing.T) {
	h, c, x, uf, svc := cenarioSVC(t, "Mercado SVC Fluxo", true)
	id := novaNFe(t, c, x, nil)["id"].(string)

	// SEFAZ respondendo e nota nunca enviada: não se oferece o servidor reserva
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/disponibilidade-svc", nil)
	expect(t, r, 200)
	if r.M()["disponivel"] != false || !strings.Contains(r.M()["motivo"].(string), "respondendo") {
		t.Fatalf("SEFAZ no ar: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC()), 409)
	if svc.autorizar.Load() != 0 || lerNFe(t, c, id)["transmitindo"] != false {
		t.Fatal("a recusa não pode enviar nem deixar a nota travada")
	}

	enviarSemResposta(t, c, uf, id)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/disponibilidade-svc", nil)
	expect(t, r, 200)
	if r.M()["disponivel"] != true || r.M()["autorizador"] != "SVC-AN" || r.M()["novo_numero"] != true {
		t.Fatalf("disponibilidade: %s", r.Body)
	}
	// justificativa e confirmação são obrigatórias
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", map[string]any{"justificativa": "curta", "confirmar": true}), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", map[string]any{"justificativa": strings.Repeat("a", 257), "confirmar": true}), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", map[string]any{"justificativa": justificativaSVC, "confirmar": false}), 422)

	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC())
	expect(t, r, 200)
	s := r.M()
	novo, chave := s["id"].(string), s["chave"].(string)
	if novo == id || s["status"] != "autorizada" || s["forma_emissao"].(float64) != 6 || s["numero"].(float64) != 2 || chave[34] != '6' {
		t.Fatalf("emitida pela SVC: %s", r.Body)
	}
	reserva := s["servidor_reserva"].(map[string]any)
	if reserva["autorizador"] != "SVC-AN" || reserva["justificativa"] != justificativaSVC || reserva["original_id"] != id || reserva["original_numero"].(float64) != 1 {
		t.Fatalf("dados da contingência: %v", reserva)
	}
	enviada := svc.enviada()
	if enviada.TipoEmissao != 6 || enviada.Emissao.Before(enviada.DataContingencia) {
		t.Fatalf("documento: tpEmis=%d dhEmi=%s dhCont=%s", enviada.TipoEmissao, enviada.Emissao, enviada.DataContingencia)
	}
	xml := string(c.do("GET", "/v1/fiscal/nfe/"+novo+"/xml", nil).Body)
	for _, parte := range []string{"<tpEmis>6</tpEmis>", "<dhCont>", "<xJust>" + justificativaSVC + "</xJust>"} {
		if !strings.Contains(xml, parte) {
			t.Fatalf("XML sem %s: %s", parte, xml)
		}
	}
	d := c.do("GET", "/v1/fiscal/nfe/"+novo+"/danfe", nil)
	expect(t, d, 200)
	if info := d.M()["info_complementar"].(string); !strings.Contains(info, "EMITIDA EM CONTINGÊNCIA pelo servidor reserva SVC-AN") || !strings.Contains(info, justificativaSVC) {
		t.Fatalf("DANFE: %s", info)
	}

	// a tentativa normal fica ligada, pendente de conciliação, e não se transmite, exclui nem edita
	orig := lerNFe(t, c, id)
	if orig["contingencia_substituta_id"] != novo || orig["status"] != "rascunho" || orig["emissao_incerta"] != true || orig["editavel"] != false {
		t.Fatalf("original: %v", orig)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC()), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{id}}), 409)
	lista := string(c.do("GET", "/v1/fiscal/nfe", nil).Body)
	if !strings.Contains(lista, `"contingencia":"substituida"`) || !strings.Contains(lista, `"contingencia":"svc"`) {
		t.Fatalf("selos da lista: %s", lista)
	}
	// a fila da NFC-e não recebe NF-e
	if fila := c.do("GET", "/v1/fiscal/nfce/contingencias", nil).M(); fila["total"].(float64) != 0 {
		t.Fatalf("fila da NFC-e: %v", fila)
	}

	// a SEFAZ volta e tinha autorizado a tentativa antiga: o job da consulta agendada confere, e as duas aparecem
	uf.fora.Store(false)
	uf.temNota.Store(true)
	conciliarSVC(t, h, x)
	orig = lerNFe(t, c, id)
	if orig["status"] != "autorizada" || !strings.Contains(orig["alerta"].(string), "duas NF-e") || !strings.Contains(orig["motivo"].(string), "não acompanhou a mercadoria") {
		t.Fatalf("duplicidade: %v", orig)
	}
	if lista = string(c.do("GET", "/v1/fiscal/nfe", nil).Body); !strings.Contains(lista, `"contingencia":"duplicada"`) {
		t.Fatalf("selo de duplicidade: %s", lista)
	}

	// eventos: a carta de correção vai à SEFAZ da UF; o cancelamento, ao autorizador de cada nota
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+novo+"/carta-correcao", map[string]any{"texto": "Corrige o endereço de entrega"}), 200)
	if uf.carta.Load() != 1 || svc.carta.Load() != 0 {
		t.Fatalf("carta: uf=%d svc=%d", uf.carta.Load(), svc.carta.Load())
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+novo+"/cancelar", map[string]any{"justificativa": "Mercadoria saiu com a outra nota"}), 200)
	if svc.cancelar.Load() != 1 || uf.cancelar.Load() != 0 {
		t.Fatalf("cancelamento da nota da SVC: uf=%d svc=%d", uf.cancelar.Load(), svc.cancelar.Load())
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "Cancelamento depois da conferencia"}), 200)
	if uf.cancelar.Load() != 1 {
		t.Fatalf("cancelamento da normal: uf=%d", uf.cancelar.Load())
	}
}

func TestNFeSVCSemEnvioAnteriorInativaERejeicao(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC Recusas", true)
	n := novaNFe(t, c, x, nil)
	id := n["id"].(string)
	uf.fora.Store(true)

	// SVC não ativada pela SEFAZ de origem (114) ou em desativação (113): recusa sem reservar nada
	for _, cs := range []int32{114, 113} {
		svc.status.Store(cs)
		r := c.do("POST", "/v1/fiscal/nfe/"+id+"/disponibilidade-svc", nil)
		expect(t, r, 200)
		if r.M()["disponivel"] != false || r.M()["novo_numero"] != false {
			t.Fatalf("cStat %d: %s", cs, r.Body)
		}
		r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC())
		expect(t, r, 409)
		if a := lerNFe(t, c, id); a["forma_emissao"].(float64) != 1 || a["chave"] != "" || a["transmitindo"] != false || a["editavel"] != true || svc.autorizar.Load() != 0 {
			t.Fatalf("cStat %d mexeu na nota: %v", cs, a)
		}
	}
	svc.status.Store(0)

	// rejeição definitiva do servidor reserva: a nota volta à emissão normal, editável
	svc.cstat.Store(778)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC())
	expect(t, r, 200)
	a := r.M()
	if a["id"] != id || a["status"] != "rejeitada" || a["forma_emissao"].(float64) != 1 || a["numero"] != n["numero"] || a["editavel"] != true || a["chave"] != "" || a["servidor_reserva"] != nil {
		t.Fatalf("rejeitada na SVC: %s", r.Body)
	}
	// com nova confirmação, a mesma nota (nunca enviada sem resposta) sai com o mesmo número
	svc.cstat.Store(0)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC())
	expect(t, r, 200)
	if r.M()["id"] != id || r.M()["status"] != "autorizada" || r.M()["numero"] != n["numero"] || r.M()["forma_emissao"].(float64) != 6 {
		t.Fatalf("mesma nota pela SVC: %s", r.Body)
	}
	if uf.autorizar.Load() != 0 {
		t.Fatal("nada foi à SEFAZ da UF")
	}

	// nota-54: data de saída anterior à hora do envio é recusada antes de reservar qualquer coisa
	corpo := notaBody(x, "Venda de mercadoria", destCompleto, "1", "10,00")
	corpo["data_saida"] = diaRelogio(-1) + "T10:00" // ontem: sempre antes da hora do envio
	cr := c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, cr, 201)
	id2 := cr.M()["id"].(string)
	envios := svc.autorizar.Load()
	r = c.do("POST", "/v1/fiscal/nfe/"+id2+"/emitir-svc", pedidoSVC())
	expect(t, r, 422)
	if a := lerNFe(t, c, id2); a["chave"] != "" || a["transmitindo"] != false || a["forma_emissao"].(float64) != 1 || svc.autorizar.Load() != envios {
		t.Fatalf("data de saída: %v (%s)", a, r.Body)
	}
}

func TestNFeSVCRespostaPerdidaReenviaAoServidorReserva(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC Perdida", true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	uf.fora.Store(true)
	svc.cai.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC()), 409)
	a := lerNFe(t, c, id)
	chave := a["chave"].(string)
	if a["forma_emissao"].(float64) != 6 || a["emissao_incerta"] != true || a["editavel"] != false || len(chave) != 44 {
		t.Fatalf("sem resposta da SVC: %v", a)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC()), 409) // o reenvio é pelo «Emitir»
	svc.cai.Store(false)

	// desligar a chave impede o reenvio, mas a consulta continua indo ao servidor reserva
	expect(t, c.do("PUT", "/v1/fiscal/nfe/contingencia-svc", map[string]any{"ativa": false}), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	consultas := svc.consultar.Load()
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil), 200)
	if svc.consultar.Load() != consultas+1 || uf.consultar.Load() != 0 {
		t.Fatalf("consulta: uf=%d svc=%d", uf.consultar.Load(), svc.consultar.Load())
	}
	expect(t, c.do("PUT", "/v1/fiscal/nfe/contingencia-svc", map[string]any{"ativa": true}), 200)

	// reenvio: consulta o servidor reserva antes e manda o mesmo documento (mesma chave)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || r.M()["chave"] != chave || r.M()["forma_emissao"].(float64) != 6 || svc.autorizar.Load() != 2 {
		t.Fatalf("reenvio: %s (envios %d)", r.Body, svc.autorizar.Load())
	}
}

func TestNFeSVCNaoEmiteQuandoASEFAZJaTinhaANota(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC Ja Autorizada", true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	enviarSemResposta(t, c, uf, id)
	uf.fora.Store(false) // a consulta volta a responder e diz que autorizou
	uf.temNota.Store(true)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC())
	expect(t, r, 409)
	a := lerNFe(t, c, id)
	if a["status"] != "autorizada" || a["forma_emissao"].(float64) != 1 || a["contingencia_substituta_id"] != nil || svc.autorizar.Load() != 0 {
		t.Fatalf("já autorizada: %v (%s)", a, r.Body)
	}
}

func TestNFeSVCConcorrenteEmiteUmaSo(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC Concorrencia", true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	enviarSemResposta(t, c, uf, id)
	svc.segura = make(chan struct{})

	const disputa = 4
	codigos := make([]int, disputa)
	var wg sync.WaitGroup
	for i := 0; i < disputa; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codigos[i] = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC()).Status
		}(i)
	}
	dbtest.Esperar(t, func() bool { return svc.autorizar.Load() != 0 }, 10*time.Second, func() string { return "nada chegou ao servidor reserva" })
	time.Sleep(300 * time.Millisecond) // espera:ok de propósito: dá tempo (real) às recusadas voltarem enquanto a nota está presa
	close(svc.segura)
	wg.Wait()
	ok := 0
	for _, s := range codigos {
		if s == 200 {
			ok++
		} else if s != 409 {
			t.Fatalf("códigos: %v", codigos)
		}
	}
	lista := c.do("GET", "/v1/fiscal/nfe", nil).M()
	if ok != 1 || svc.autorizar.Load() != 1 || lista["total"].(float64) != 2 {
		t.Fatalf("concorrência: códigos=%v envios=%d notas=%v", codigos, svc.autorizar.Load(), lista["total"])
	}
}

// A nota de uma venda e a de uma transferência passam à substituta sem colidir com os índices de nota ativa.
func TestNFeSVCVendaETransferenciaPassamASubstituta(t *testing.T) {
	_, c, x, uf, _ := cenarioSVC(t, "Mercado SVC Origens", true)
	filial := filialDaTransferencia(t, c)
	r := c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.b.loja, "loja_destino_id": filial, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	tr := r.M()["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/de-transferencia", map[string]any{"transferencia_id": tr})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	enviarSemResposta(t, c, uf, id)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC())
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || r.M()["transferencia_id"] != tr || r.M()["id"] == id {
		t.Fatalf("transferência pela SVC: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/de-transferencia", map[string]any{"transferencia_id": tr}), 409)
}

// O agente emite pelo mesmo service, com a chave ligada por uma pessoa.
func TestMCPNFeSVC(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC MCP", false)
	h := c.h
	id := novaNFe(t, c, x, nil)["id"].(string)
	enviarSemResposta(t, c, uf, id)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	agente := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	args := map[string]any{"id": id, "justificativa": justificativaSVC, "confirmar": true}
	res, err := agente.CallTool(context.Background(), &mcp.CallToolParams{Name: "emitir_nfe_contingencia_svc", Arguments: args})
	if err != nil || !res.IsError || !strings.Contains(textoMCP(res), "desativada") {
		t.Fatalf("desligada pelo MCP: %v %s", err, textoMCP(res))
	}
	expect(t, c.do("PUT", "/v1/fiscal/nfe/contingencia-svc", map[string]any{"ativa": true}), 200)
	res, err = agente.CallTool(context.Background(), &mcp.CallToolParams{Name: "emitir_nfe_contingencia_svc", Arguments: args})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"forma_emissao":6`) || svc.autorizar.Load() != 1 {
		t.Fatalf("MCP: %v %s", err, textoMCP(res))
	}
}
