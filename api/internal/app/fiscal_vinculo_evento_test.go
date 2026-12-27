package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
)

// vinculoFalso é a SEFAZ falsa dos eventos 110300 e 110001: guarda o que recebeu e devolve o que o teste manda.
type vinculoFalso struct {
	*sefazFalsa
	mu        sync.Mutex
	vinculos  []fiscal.Evento
	cancelam  []fiscal.Evento
	cstat     atomic.Int32 // 0 = 135
	cai       atomic.Bool  // o envio devolve erro de comunicação (a SEFAZ pode ter registrado)
	consulta  atomic.Value // string: XML devolvido pela consulta da nota
	consultar atomic.Bool  // a consulta falha
}

func comVinculo(f *vinculoFalso) notas.FabricaEmissor {
	return func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }
}

func (f *vinculoFalso) ret(prefixo string, n int) fiscal.Retorno {
	cs := int(f.cstat.Load())
	if cs == 0 {
		cs = 135
	}
	r := fiscal.Retorno{CStat: cs, XMotivo: "Evento registrado e vinculado a NF-e", Protocolo: fmt.Sprintf("%s%08d", prefixo, n)}
	if cs != 135 && cs != 136 {
		r.XMotivo, r.Protocolo = map[int]string{466: "Rejeicao: Evento com Tipo de Autor incompatível", 1273: "Rejeicao: Meio de pagamento inválido", 573: "Rejeicao: Duplicidade de evento", 459: "Rejeicao: Cancelamento de Evento inexistente"}[cs], ""
	}
	return r
}

func (f *vinculoFalso) VincularPagamento(_ context.Context, e fiscal.Evento) (fiscal.Retorno, error) {
	f.mu.Lock()
	f.vinculos = append(f.vinculos, e)
	n := len(f.vinculos)
	f.mu.Unlock()
	if f.cai.Load() {
		return fiscal.Retorno{}, errors.New("timeout aguardando a SEFAZ")
	}
	return f.ret("1352603", n), nil
}

func (f *vinculoFalso) CancelarVinculo(_ context.Context, e fiscal.Evento) (fiscal.Retorno, error) {
	f.mu.Lock()
	f.cancelam = append(f.cancelam, e)
	n := len(f.cancelam)
	f.mu.Unlock()
	if f.cai.Load() {
		return fiscal.Retorno{}, errors.New("timeout aguardando a SEFAZ")
	}
	return f.ret("1352604", n), nil
}

func (f *vinculoFalso) Consultar(ctx context.Context, chave string) (fiscal.Retorno, error) {
	if f.consultar.Load() {
		return fiscal.Retorno{}, errors.New("consulta indisponivel")
	}
	r, err := f.sefazFalsa.Consultar(ctx, chave)
	if x, _ := f.consulta.Load().(string); x != "" {
		r.XMLResposta = []byte(x)
	}
	return r, err
}

func (f *vinculoFalso) enviados() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.vinculos), len(f.cancelam)
}

// consultaComEvento monta a resposta da consulta da nota com um evento registrado (procEventoNFe). disc é o idTransacao do 110300
// ou o protocolo do evento cancelado pelo 110001.
func consultaComEvento(tp string, seq int, disc, protocolo string) string {
	det := fmt.Sprintf(`<gPgto idTransacao="%s"><tpMeioPgto>17</tpMeioPgto></gPgto>`, disc)
	if tp == "110001" {
		det = fmt.Sprintf(`<tpEventoAut>110300</tpEventoAut><nProtEvento>%s</nProtEvento>`, disc)
	}
	return fmt.Sprintf(`<retConsSitNFe xmlns="http://www.portalfiscal.inf.br/nfe"><cStat>100</cStat><procEventoNFe versao="1.00"><evento versao="1.00"><infEvento><tpEvento>%s</tpEvento><nSeqEvento>%d</nSeqEvento><detEvento versao="1.00">%s</detEvento></infEvento></evento><retEvento versao="1.00"><infEvento><cStat>135</cStat><nProt>%s</nProt></infEvento></retEvento></procEventoNFe></retConsSitNFe>`, tp, seq, det, protocolo)
}

// envelhecerEventos faz os eventos da nota parecerem enviados há 10 minutos (a conferência só libera linha pendente com 5 minutos ou mais).
func envelhecerEventos(t *testing.T, h *harness, nota string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE nota_eventos SET created_at = now() - interval '10 minutes' WHERE nota_id = $1 AND status = 'pendente'`, nota); err != nil {
		t.Fatal(err)
	}
}

func notaAutorizadaParaVinculo(t *testing.T, c *client, x cenarioFiscal) string {
	t.Helper()
	id := novaNFe(t, c, x, nil)["id"].(string)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" {
		t.Fatalf("nota não autorizou: %s", r.Body)
	}
	return id
}

func listaVinculos(t *testing.T, c *client, id string) []map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/fiscal/nfe/"+id+"/vinculos-pagamento", nil)
	expect(t, r, 200)
	var out []map[string]any
	r.JSON(&out)
	return out
}

// X-37: vincular a transação à nota já autorizada (110300) e cancelar o vínculo isolado (110001), com a chave da loja, as regras locais,
// a sequência reservada, a resposta incerta (pendente) conciliada pela consulta e a rejeição que libera a sequência.
func TestFiscalVinculoEventoAposAutorizacao(t *testing.T) {
	f := &vinculoFalso{sefazFalsa: &sefazFalsa{}}
	_, c, x := cenarioEmissao(t, "Mercado Vinculo Evento", comVinculo(f), false)
	h := c.h
	id := notaAutorizadaParaVinculo(t, c, x)
	t1 := novaTransacaoPagamento(t, c, nil)["id"].(string)
	t2 := novaTransacaoPagamento(t, c, map[string]any{"id_transacao": "boleto-0001", "meio": "15"})["id"].(string)
	base := "/v1/fiscal/nfe/" + id + "/vinculos-pagamento"

	// chave da loja desligada (padrão): nada sai e nada aparece
	r := c.do("POST", base, map[string]any{"transacao_id": t1})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Vincular pagamento") {
		t.Fatalf("mensagem da chave desligada: %s", r.Body)
	}
	if v, k := f.enviados(); v != 0 || k != 0 || len(listaVinculos(t, c, id)) != 0 {
		t.Fatal("com a chave desligada nada pode ser enviado")
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"vincular_pagamento": true})), 200)

	// validações locais: transação inexistente e corpo inválido
	expect(t, c.do("POST", base, map[string]any{"transacao_id": "00000000-0000-0000-0000-000000000001"}), 422)
	expect(t, c.do("POST", base, map[string]any{"transacao_id": "x"}), 422)

	// vincula: o evento leva a transação, o protocolo da nota e a sequência 1
	r = c.do("POST", base, map[string]any{"transacao_id": t1})
	expect(t, r, 200)
	v1 := r.M()
	if v1["status"] != "registrado" || v1["sequencia"].(float64) != 1 || v1["vigente"] != true || v1["id_transacao"] != "E1234567820261201abcdef01" || v1["meio_nome"] != "Pix QRCode" {
		t.Fatalf("vínculo: %v", v1)
	}
	f.mu.Lock()
	ev := f.vinculos[0]
	f.mu.Unlock()
	var nota map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id, nil).JSON(&nota)
	if ev.Vinculo == nil || ev.Vinculo.IDTransacao != "E1234567820261201abcdef01" || ev.Vinculo.Meio != "17" || ev.Vinculo.CNPJReceb != cnpjRecebedorVinculo || ev.Vinculo.CNPJBasePSP != basePSPVinculo ||
		ev.Protocolo != nota["protocolo"] || ev.Chave != nota["chave"] || ev.Sequencia != 1 {
		t.Fatalf("evento enviado: %+v", ev)
	}
	// a nota continua autorizada e livre
	if nota["status"] != "autorizada" || nota["transmitindo"] != false {
		t.Fatalf("nota depois do vínculo: %v %v", nota["status"], nota["transmitindo"])
	}
	// a mesma transação não vincula de novo enquanto o vínculo vale
	expect(t, c.do("POST", base, map[string]any{"transacao_id": t1}), 409)
	// transação com evento não se exclui
	expect(t, c.do("DELETE", "/v1/fiscal/transacoes-pagamento/"+t1, nil), 409)
	// outra transação: sequência 2
	r = c.do("POST", base, map[string]any{"transacao_id": t2})
	expect(t, r, 200)
	v2 := r.M()
	if v2["sequencia"].(float64) != 2 {
		t.Fatalf("sequência do segundo vínculo: %v", v2["sequencia"])
	}

	// cancela só o primeiro: 110001 com a sequência e o protocolo do 110300, sem tocar no segundo
	r = c.do("POST", base+"/"+v1["id"].(string)+"/cancelar", nil)
	expect(t, r, 200)
	cv := r.M()
	canc, _ := cv["cancelamento"].(map[string]any)
	if cv["vigente"] != false || canc["status"] != "registrado" || canc["protocolo"] == "" {
		t.Fatalf("vínculo cancelado: %v", cv)
	}
	f.mu.Lock()
	ec := f.cancelam[0]
	f.mu.Unlock()
	if ec.Sequencia != 1 || ec.ProtocoloEvento != v1["protocolo"] || ec.Chave != nota["chave"] {
		t.Fatalf("evento de cancelamento: %+v", ec)
	}
	expect(t, c.do("POST", base+"/"+v1["id"].(string)+"/cancelar", nil), 409) // já cancelado
	lista := listaVinculos(t, c, id)
	if len(lista) != 2 {
		t.Fatalf("lista: %v", lista)
	}
	for _, v := range lista {
		if v["id"] == v2["id"] && (v["vigente"] != true || v["cancelamento"] != nil) {
			t.Fatalf("o segundo vínculo não pode mudar: %v", v)
		}
	}
	// cancelada a ligação, a transação volta a poder vincular (nova sequência)
	r = c.do("POST", base, map[string]any{"transacao_id": t1})
	expect(t, r, 200)
	if r.M()["sequencia"].(float64) != 3 {
		t.Fatalf("revinculo: %v", r.M())
	}
	expect(t, c.do("DELETE", "/v1/fiscal/transacoes-pagamento/"+t1, nil), 409)

	// rejeição (466/1273...) fica registrada, orienta e libera a sequência
	t3 := novaTransacaoPagamento(t, c, map[string]any{"id_transacao": "ted-0001", "meio": "18"})["id"].(string)
	f.cstat.Store(1273)
	r = c.do("POST", base, map[string]any{"transacao_id": t3})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "1273") || !strings.Contains(string(r.Body), "Informe Técnico 2026.001") {
		t.Fatalf("rejeição sem a orientação: %s", r.Body)
	}
	f.cstat.Store(0)
	r = c.do("POST", base, map[string]any{"transacao_id": t3})
	expect(t, r, 200)
	if r.M()["sequencia"].(float64) != 4 {
		t.Fatalf("a rejeição devia liberar a sequência 4: %v", r.M())
	}
	var rej int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM nota_eventos WHERE nota_id = $1 AND status = 'rejeitado' AND cstat = 1273`, id).Scan(&rej); err != nil || rej != 1 {
		t.Fatalf("a rejeição devia ficar no histórico: %d %v", rej, err)
	}
}

// Resposta que se perde: o evento fica «pendente» com a sequência reservada, bloqueia reenvio e é resolvido pela consulta da nota.
func TestFiscalVinculoEventoRespostaIncerta(t *testing.T) {
	f := &vinculoFalso{sefazFalsa: &sefazFalsa{}}
	h, c, x := cenarioEmissao(t, "Mercado Vinculo Incerto", comVinculo(f), false)
	id := notaAutorizadaParaVinculo(t, c, x)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"vincular_pagamento": true})), 200)
	t1 := novaTransacaoPagamento(t, c, nil)["id"].(string)
	t2 := novaTransacaoPagamento(t, c, map[string]any{"id_transacao": "boleto-0001", "meio": "15"})["id"].(string)
	base := "/v1/fiscal/nfe/" + id + "/vinculos-pagamento"

	// a SEFAZ registrou (seq 1) mas a resposta se perdeu
	f.cai.Store(true)
	r := c.do("POST", base, map[string]any{"transacao_id": t1})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Conferir com a SEFAZ") {
		t.Fatalf("a mensagem deve mandar conferir: %s", r.Body)
	}
	f.cai.Store(false)
	lista := listaVinculos(t, c, id)
	if len(lista) != 1 || lista[0]["status"] != "pendente" || lista[0]["pode_cancelar"] != false {
		t.Fatalf("lista com evento pendente: %v", lista)
	}
	pend := lista[0]["id"].(string)
	// pendente não se cancela, e a mesma transação não é enviada de novo; a nota segue livre para outro vínculo (sequência 2)
	expect(t, c.do("POST", base+"/"+pend+"/cancelar", nil), 409)
	expect(t, c.do("POST", base, map[string]any{"transacao_id": t1}), 409)
	r = c.do("POST", base, map[string]any{"transacao_id": t2})
	expect(t, r, 200)
	if r.M()["sequencia"].(float64) != 2 {
		t.Fatalf("a pendente ocupa a sequência 1: %v", r.M())
	}
	// consulta indisponível: continua pendente, sem decidir nada
	f.consultar.Store(true)
	expect(t, c.do("POST", base+"/"+pend+"/conferir", nil), 409)
	f.consultar.Store(false)
	// a consulta mostra o evento: registrado com o protocolo da SEFAZ
	f.consulta.Store(consultaComEvento("110300", 1, "E1234567820261201abcdef01", "135260000000555"))
	r = c.do("POST", base+"/"+pend+"/conferir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "registrado" || r.M()["protocolo"] != "135260000000555" || r.M()["vigente"] != true {
		t.Fatalf("conferido: %v", r.M())
	}
	expect(t, c.do("POST", base+"/"+pend+"/conferir", nil), 409) // nada mais a conferir

	// cancelamento perdido: pendente, depois conferido pela consulta
	f.cai.Store(true)
	expect(t, c.do("POST", base+"/"+pend+"/cancelar", nil), 409)
	f.cai.Store(false)
	expect(t, c.do("POST", base+"/"+pend+"/cancelar", nil), 409) // o cancelamento pendente segura um segundo envio
	f.consulta.Store(consultaComEvento("110001", 1, "135260000000555", "135260000000556"))
	r = c.do("POST", base+"/"+pend+"/conferir", nil)
	expect(t, r, 200)
	canc, _ := r.M()["cancelamento"].(map[string]any)
	if canc["status"] != "registrado" || canc["protocolo"] != "135260000000556" || r.M()["vigente"] != false {
		t.Fatalf("cancelamento conferido: %v", r.M())
	}

	// resposta perdida de um evento que a SEFAZ não registrou: a consulta (sem o evento) libera a linha para novo envio
	t3 := novaTransacaoPagamento(t, c, map[string]any{"id_transacao": "ted-0001", "meio": "18"})["id"].(string)
	f.consulta.Store("")
	f.cai.Store(true)
	expect(t, c.do("POST", base, map[string]any{"transacao_id": t3}), 409)
	f.cai.Store(false)
	var pend3 string
	var seq3 int
	for _, v := range listaVinculos(t, c, id) {
		if v["status"] == "pendente" {
			pend3, seq3 = v["id"].(string), int(v["sequencia"].(float64))
		}
	}
	// recém-enviado: a consulta sem o evento ainda não libera (a SEFAZ pode estar processando)
	expect(t, c.do("POST", base+"/"+pend3+"/conferir", nil), 409)
	if vs := listaVinculos(t, c, id); vs[0]["status"] != "pendente" {
		t.Fatalf("a linha recente não pode ser liberada: %v", vs[0])
	}
	envelhecerEventos(t, h, id)
	r = c.do("POST", base+"/"+pend3+"/conferir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "rejeitado" || !strings.Contains(r.M()["motivo"].(string), "não tem este evento") {
		t.Fatalf("evento não registrado devia ser liberado: %v", r.M())
	}
	// A perdido e liberado; Y reaproveita a sequência e a SEFAZ responde 573 porque o A (outra transação) existe nessa sequência:
	// a consulta mostra o evento do A, e o Y NÃO pode ficar registrado com o protocolo do A.
	tY := novaTransacaoPagamento(t, c, map[string]any{"id_transacao": "pix-0005"})["id"].(string)
	f.cstat.Store(573)
	f.consulta.Store(consultaComEvento("110300", seq3, "ted-0001", "135260000000888"))
	expect(t, c.do("POST", base, map[string]any{"transacao_id": tY}), 422)
	var indevido int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM nota_eventos WHERE nota_id = $1 AND transacao_id = $2 AND status = 'registrado'`, id, tY).Scan(&indevido); err != nil || indevido != 0 {
		t.Fatalf("o Y foi registrado com o protocolo do A: %d %v", indevido, err)
	}
	f.cstat.Store(0)
	f.consulta.Store("")
	expect(t, c.do("POST", base, map[string]any{"transacao_id": t3}), 200)
	// 136 (registrado, ainda não vinculado) também é evento registrado
	t6 := novaTransacaoPagamento(t, c, map[string]any{"id_transacao": "pix-0006"})["id"].(string)
	f.cstat.Store(136)
	r = c.do("POST", base, map[string]any{"transacao_id": t6})
	expect(t, r, 200)
	if r.M()["status"] != "registrado" || r.M()["protocolo"] == "" {
		t.Fatalf("136 devia valer como registrado: %v", r.M())
	}
	f.cstat.Store(0)

	// duplicidade (573) com o evento na consulta vale como registrado
	t4 := novaTransacaoPagamento(t, c, map[string]any{"id_transacao": "pix-0004"})["id"].(string)
	f.cstat.Store(573)
	var proxima int
	for _, v := range listaVinculos(t, c, id) {
		proxima = max(proxima, int(v["sequencia"].(float64)))
	}
	f.consulta.Store(consultaComEvento("110300", proxima+1, "pix-0004", "135260000000777"))
	r = c.do("POST", base, map[string]any{"transacao_id": t4})
	expect(t, r, 200)
	if r.M()["status"] != "registrado" || r.M()["protocolo"] != "135260000000777" {
		t.Fatalf("573 conciliado pela consulta: %v", r.M())
	}
	f.cstat.Store(0)
}

// Só nota autorizada, só quem emite, só a empresa dona.
func TestFiscalVinculoEventoPermissaoEIsolamento(t *testing.T) {
	f := &vinculoFalso{sefazFalsa: &sefazFalsa{}}
	h, c, x := cenarioEmissao(t, "Mercado Vinculo Perm A", comVinculo(f), false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"vincular_pagamento": true})), 200)
	tr := novaTransacaoPagamento(t, c, nil)["id"].(string)
	rascunho := novaNFe(t, c, x, nil)["id"].(string)
	base := "/v1/fiscal/nfe/" + rascunho + "/vinculos-pagamento"
	expect(t, c.do("POST", base, map[string]any{"transacao_id": tr}), 409) // rascunho
	id := notaAutorizadaParaVinculo(t, c, x)
	base = "/v1/fiscal/nfe/" + id + "/vinculos-pagamento"

	// só consulta: vê a lista, não envia
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Consulta fiscal", "permissoes": []string{"fiscal.notas.ver", "fiscal.auxiliares.ver"}})
	expect(t, g, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Leitora", "email": "leitora@vinculoevento.nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "leitora-123"}}), 201)
	lg := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "leitora@vinculoevento.nitrous.test", "senha": "leitora-123"})
	expect(t, lg, 200)
	leitor := &client{h: h, token: lg.M()["access_token"].(string)}
	expect(t, leitor.do("GET", base, nil), 200)
	expect(t, leitor.do("POST", base, map[string]any{"transacao_id": tr}), 403)
	v := c.do("POST", base, map[string]any{"transacao_id": tr})
	expect(t, v, 200)
	vid := v.M()["id"].(string)
	expect(t, leitor.do("POST", base+"/"+vid+"/cancelar", nil), 403)
	expect(t, leitor.do("POST", base+"/"+vid+"/conferir", nil), 403)

	// outra empresa não enxerga nem mexe
	b, _ := h.empresa("Mercado Vinculo Perm B")
	montarFiscal(t, b)
	expect(t, b.do("GET", base, nil), 404)
	expect(t, b.do("POST", base, map[string]any{"transacao_id": tr}), 404)
	expect(t, b.do("POST", base+"/"+vid+"/cancelar", nil), 404)
	// nota cancelada não recebe evento
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "Cancelamento de teste do vínculo"}), 200)
	expect(t, c.do("POST", base, map[string]any{"transacao_id": tr}), 409)
}

// Cada evento só aponta transação e evento da própria empresa (FK composta) e a regra de linhas de cada tipo vale no banco.
func TestIsolamentoVinculoEventos(t *testing.T) {
	f := &vinculoFalso{sefazFalsa: &sefazFalsa{}}
	h, a, xa := cenarioEmissao(t, "Vinculo Evento Iso A", comVinculo(f), false)
	expect(t, a.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"vincular_pagamento": true})), 200)
	b, _ := h.empresa("Vinculo Evento Iso B")
	xb := montarFiscal(t, b)
	ta := novaTransacaoPagamento(t, a, nil)["id"].(string)
	ida := notaAutorizadaParaVinculo(t, a, xa)
	expect(t, a.do("POST", "/v1/fiscal/nfe/"+ida+"/vinculos-pagamento", map[string]any{"transacao_id": ta}), 200)
	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Vinculo Evento Iso B'`).Scan(&tenantB)
	// uma nota da B para apontar o evento
	_ = xb
	var notaB string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM notas_fiscais WHERE tenant_id = $1 LIMIT 1`, tenantB).Scan(&notaB); err != nil {
		// a B ainda não tem nota: cria um rascunho pela API
		nb := b.do("POST", "/v1/fiscal/nfe", notaBody(xb, "Venda de mercadoria", destCompleto, "3", "20,00"))
		expect(t, nb, 201)
		notaB = nb.M()["id"].(string)
	}
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO nota_eventos (id, tenant_id, nota_id, tipo, sequencia, texto, status, transacao_id) VALUES (gen_random_uuid(), $1, $2, 'vinculo_pagamento', 1, 'x', 'registrado', $3)`, tenantB, notaB, ta)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta da transação deveria barrar a transação de outra empresa: %v", err)
	}
	var alvoA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM nota_eventos WHERE tipo = 'vinculo_pagamento' LIMIT 1`).Scan(&alvoA)
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO nota_eventos (id, tenant_id, nota_id, tipo, sequencia, texto, status, alvo_id) VALUES (gen_random_uuid(), $1, $2, 'cancelamento_vinculo', 1, 'x', 'registrado', $3)`, tenantB, notaB, alvoA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do alvo deveria barrar o evento de outra empresa: %v", err)
	}
	// a regra de colunas por tipo
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO nota_eventos (id, tenant_id, nota_id, tipo, sequencia, texto, status) SELECT gen_random_uuid(), tenant_id, nota_id, 'vinculo_pagamento', 9, 'x', 'registrado' FROM nota_eventos WHERE id = $1`, alvoA)
	if err == nil || !strings.Contains(err.Error(), "nota_eventos_vinculo_ck") {
		t.Fatalf("110300 sem transação deveria ser barrado: %v", err)
	}
	// RLS: sem tenant, o papel da aplicação não vê nenhum evento
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM nota_eventos`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou em nota_eventos: %d (%v)", n, err)
	}
	// e a B não lista os vínculos da nota da A
	expect(t, b.do("GET", "/v1/fiscal/nfe/"+ida+"/vinculos-pagamento", nil), 404)
}

// MCP: as ferramentas chamam o mesmo service; a escrita exige mcp:write e passa pela aprovação da empresa.
func TestMCPFiscalVinculoPagamentoNota(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Mercado MCP Vinculo", nil, true)
	h := c.h
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	tr := novaTransacaoPagamento(t, c, nil)["id"].(string)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	leitura := h.sessaoMCP(t, c)
	emissor := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	args := map[string]any{"id": id, "transacao_id": tr}

	res, _ := leitura.CallTool(ctx, &mcp.CallToolParams{Name: "vincular_pagamento_nota", Arguments: args})
	if !res.IsError {
		t.Fatalf("vincular com mcp:read deveria falhar: %s", textoMCP(res))
	}
	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "vincular_pagamento_nota", Arguments: args})
	if !res.IsError || !strings.Contains(textoMCP(res), "Vincular pagamento") {
		t.Fatalf("com a chave da loja desligada deveria recusar: %s", textoMCP(res))
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"vincular_pagamento": true})), 200)
	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "vincular_pagamento_nota", Arguments: args})
	if res.IsError || !strings.Contains(textoMCP(res), `"status":"registrado"`) || !strings.Contains(textoMCP(res), `"simulado":true`) {
		t.Fatalf("vincular_pagamento_nota: %s", textoMCP(res))
	}
	res, _ = leitura.CallTool(ctx, &mcp.CallToolParams{Name: "listar_vinculos_pagamento_nota", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"vigente":true`) {
		t.Fatalf("listar_vinculos_pagamento_nota: %s", textoMCP(res))
	}
	lista := listaVinculos(t, c, id)
	vid := lista[0]["id"].(string)
	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "conferir_vinculo_pagamento_nota", Arguments: map[string]any{"id": id, "vinculo_id": vid}})
	if !res.IsError {
		t.Fatalf("conferir sem pendência deveria falhar: %s", textoMCP(res))
	}
	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "cancelar_vinculo_pagamento_nota", Arguments: map[string]any{"id": id, "vinculo_id": vid}})
	if res.IsError || !strings.Contains(textoMCP(res), `"vigente":false`) {
		t.Fatalf("cancelar_vinculo_pagamento_nota: %s", textoMCP(res))
	}
}
