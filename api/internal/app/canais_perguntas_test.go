package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
)

// CV-09: perguntas dos compradores e mensagens pós-venda, de ponta a ponta contra o Mercado Livre falso.

func (x *cenarioML) pergunta(t *testing.T, ext string) map[string]any {
	t.Helper()
	var pag struct {
		Items []map[string]any `json:"items"`
	}
	x.c.do("GET", "/v1/canais/perguntas?busca="+ext, nil).JSON(&pag)
	for _, q := range pag.Items {
		if q["ext_id"] == ext {
			return q
		}
	}
	t.Fatalf("pergunta %s não encontrada: %+v", ext, pag.Items)
	return nil
}

func (x *cenarioML) semearAnuncioML(ext, titulo string) {
	x.mundo.SemearAnuncios([]conector.Anuncio{{ExtID: ext, Titulo: titulo, SKU: "SKU-" + ext, Estado: "ativo", Preco: decimal.RequireFromString("30"), Qtd: 5, Permalink: "https://produto.mercadolivre.com.br/" + ext}})
}

func TestCanaisPerguntasAvisoGravaNotificaERespondePeloNitrous(t *testing.T) {
	h := setup(t)
	x := novoCenarioML(t, h, "Canais Perguntas")
	conta := x.conectar(t, "1001")
	limparJobs(t, h)
	x.semearAnuncioML("MLB1", "Camiseta algodão")
	q := x.mundo.AdicionarPergunta(conector.Pergunta{AnuncioExtID: "MLB1", Texto: "Tem no tamanho G? Faz entrega rápida?", CompradorExtID: "5550001"})

	// o aviso repetido (mesmo _id) e o do mesmo recurso viram uma busca; a pergunta entra uma vez e o sino avisa uma vez
	corpo, _ := x.mundo.Aviso("1001", "questions", q.ExtID, "q-1")
	for range 3 {
		if st := x.aviso(t, corpo); st != 200 {
			t.Fatalf("aviso: %d", st)
		}
	}
	corpo2, _ := x.mundo.Aviso("1001", "questions", q.ExtID, "q-2")
	x.aviso(t, corpo2)
	rodadasCanais(t, h, 4)
	if got := x.mundo.ChamadasPerguntas("question"); got != 1 {
		t.Fatalf("vários avisos da mesma pergunta deveriam virar UMA busca; foram %d", got)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_perguntas WHERE conta_id = $1 AND ext_id = $2 AND estado = 'sem_resposta' AND prazo_resposta IS NOT NULL`, conta, q.ExtID) != 1 {
		t.Fatal("a pergunta deveria estar gravada, sem resposta e com a meta de 24 h")
	}
	// o aviso de novo, depois de gravada: a pergunta não duplica e o evento não repete
	x.aviso(t, corpo2)
	x.aviso(t, func() []byte { b, _ := x.mundo.Aviso("1001", "questions", q.ExtID, "q-3"); return b }())
	rodadasCanais(t, h, 4)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_perguntas WHERE conta_id = $1`, conta) != 1 || contaSQL(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'canal.pergunta_nova'`, x.tenant) != 1 {
		t.Fatal("o aviso repetido não pode duplicar a pergunta nem o evento do sino")
	}
	// sino: o administrador recebe o aviso, sem o nome do comprador
	entregaTudo(t, h)
	n := notifs(t, x.c, "")
	achou := false
	for _, it := range n.Items {
		if it.Aviso == "canal_pergunta" {
			achou = true
			if it.Link != "/canais/perguntas" || !strings.Contains(it.Titulo, "Mercado Livre") || !strings.Contains(it.Texto, "tamanho G") {
				t.Fatalf("aviso do sino: %+v", it)
			}
		}
	}
	if !achou || selo(t, x.c) < 1 {
		t.Fatalf("o sino deveria avisar da pergunta nova: %+v", n)
	}

	// lista: filtros e o anúncio do espelho (o título veio do canal, depois do aviso da pergunta)
	rodadasCanais(t, h, 2)
	var pag struct {
		Total int              `json:"total"`
		Items []map[string]any `json:"items"`
	}
	expect(t, x.c.do("GET", "/v1/canais/perguntas?estado=sem_resposta&conta_id="+conta.String(), nil), 200)
	x.c.do("GET", "/v1/canais/perguntas?estado=sem_resposta", nil).JSON(&pag)
	if pag.Total != 1 || pag.Items[0]["anuncio_titulo"] != "Camiseta algodão" || pag.Items[0]["comprador"] != "Comprador 0001" || pag.Items[0]["max_resposta"].(float64) != 2000 {
		t.Fatalf("lista: %+v", pag)
	}
	if !strings.HasPrefix(pag.Items[0]["anuncio_link"].(string), "https://produto.mercadolivre.com.br/") {
		t.Fatalf("o endereço do anúncio vem do espelho: %v", pag.Items[0]["anuncio_link"])
	}
	x.c.do("GET", "/v1/canais/perguntas?estado=respondida", nil).JSON(&pag)
	if pag.Total != 0 {
		t.Fatalf("nenhuma respondida ainda: %+v", pag)
	}
	expect(t, x.c.do("GET", "/v1/canais/perguntas?estado=xxx", nil), 422)
	var resumo map[string]any
	x.c.do("GET", "/v1/canais/perguntas/resumo", nil).JSON(&resumo)
	if resumo["sem_resposta"].(float64) != 1 || resumo["atrasadas"].(float64) != 0 {
		t.Fatalf("resumo: %v", resumo)
	}

	// responder: texto vazio, grande demais e com contato são recusados ANTES de falar com o canal
	id := x.pergunta(t, q.ExtID)["id"].(string)
	for nome, txt := range map[string]string{
		"vazio":    "   ",
		"grande":   strings.Repeat("a", 2001),
		"telefone": "Chama no (11) 91234-5678 que eu resolvo",
		"email":    "Escreve para loja@nitrous.test",
		"site":     "Veja em www.minhaloja.com.br",
		"whatsapp": "Fala comigo no zap",
	} {
		if r := x.c.do("POST", "/v1/canais/perguntas/"+id+"/responder", map[string]any{"texto": txt}); r.Status != 422 {
			t.Fatalf("%s deveria dar 422: %d %s", nome, r.Status, r.Body)
		}
	}
	if x.mundo.ChamadasPerguntas("answer") != 0 {
		t.Fatal("a resposta inválida não pode chegar ao canal")
	}
	// o canal recusa: o motivo volta ao vendedor, a pergunta continua aberta e pode tentar de novo
	x.mundo.RecusarRespostas("Texto não permitido")
	r := x.c.do("POST", "/v1/canais/perguntas/"+id+"/responder", map[string]any{"texto": "Temos sim."})
	if r.Status != 422 || !strings.Contains(string(r.Body), "Texto não permitido") {
		t.Fatalf("recusa do canal: %d %s", r.Status, r.Body)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_perguntas WHERE id = $1 AND estado = 'sem_resposta' AND respondendo_ate IS NULL`, id) != 1 {
		t.Fatal("a recusa do canal deve deixar a pergunta aberta e destravada")
	}
	// responde de verdade
	r = x.c.do("POST", "/v1/canais/perguntas/"+id+"/responder", map[string]any{"texto": "  Temos G em estoque. Enviamos em até 1 dia útil.  "})
	expect(t, r, 200)
	if r.M()["estado"] != "respondida" || r.M()["resposta"] != "Temos G em estoque. Enviamos em até 1 dia útil." || r.M()["prazo_resposta"] != nil || r.M()["respondida_por"] == "" {
		t.Fatalf("resposta: %s", r.Body)
	}
	if got, _ := x.mundo.Pergunta(q.ExtID); got.Estado != conector.PerguntaRespondida || got.Resposta != "Temos G em estoque. Enviamos em até 1 dia útil." {
		t.Fatalf("o canal deveria ter a resposta: %+v", got)
	}
	expect(t, x.c.do("POST", "/v1/canais/perguntas/"+id+"/responder", map[string]any{"texto": "De novo"}), 409)
	if x.mundo.ChamadasPerguntas("answer") != 2 {
		t.Fatalf("o canal deveria ter recebido duas tentativas (uma recusada): %d", x.mundo.ChamadasPerguntas("answer"))
	}
	// o aviso que o canal manda da resposta não reabre nem duplica
	x.aviso(t, func() []byte { b, _ := x.mundo.Aviso("1001", "questions", q.ExtID, "q-4"); return b }())
	rodadasCanais(t, h, 3)
	if x.pergunta(t, q.ExtID)["estado"] != "respondida" || contaSQL(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'canal.pergunta_nova'`, x.tenant) != 1 {
		t.Fatal("o aviso da resposta não pode reabrir a pergunta nem avisar de novo")
	}
	x.c.do("GET", "/v1/canais/perguntas/resumo", nil).JSON(&resumo)
	if resumo["sem_resposta"].(float64) != 0 {
		t.Fatalf("resumo depois de responder: %v", resumo)
	}
	// 404 de id desconhecido; vendedor sem a permissão de responder só lê
	expect(t, x.c.do("GET", "/v1/canais/perguntas/"+uuid.NewString(), nil), 404)
	ver, _ := usuarioNoGrupo(t, h, x.c, "Ver perguntas canais", []string{"canais.perguntas.ver"})
	sem, _ := usuarioNoGrupo(t, h, x.c, "Sem perguntas canais", []string{"canais.ver"})
	expect(t, ver.do("GET", "/v1/canais/perguntas", nil), 200)
	expect(t, ver.do("GET", "/v1/canais/perguntas/resumo", nil), 200)
	expect(t, ver.do("POST", "/v1/canais/perguntas/"+id+"/responder", map[string]any{"texto": "x"}), 403)
	expect(t, ver.do("POST", "/v1/canais/respostas-rapidas", map[string]any{"titulo": "x", "texto": "y"}), 403)
	for _, rota := range []string{"/v1/canais/perguntas", "/v1/canais/perguntas/resumo", "/v1/canais/mensagens", "/v1/canais/respostas-rapidas"} {
		expect(t, sem.do("GET", rota, nil), 403)
	}
}

// A consulta de reserva cobre o aviso perdido (páginas do canal) e fecha a pergunta que o vendedor respondeu direto no canal.
func TestCanaisPerguntasConsultaDeReserva(t *testing.T) {
	h := setup(t)
	x := novoCenarioML(t, h, "Canais Perguntas Reserva")
	conta := x.conectar(t, "1001")
	limparJobs(t, h)
	x.semearAnuncioML("MLB1", "Camiseta")
	var ids []string
	for i := range 3 { // a página do canal falso tem 2: precisa seguir o cursor
		p := x.mundo.AdicionarPergunta(conector.Pergunta{AnuncioExtID: "MLB1", Texto: fmt.Sprintf("Pergunta %d?", i), CriadaEm: time.Now().Add(time.Duration(-3+i) * time.Hour)})
		ids = append(ids, p.ExtID)
	}
	// uma já respondida e uma encerrada no canal entram com o estado certo e sem avisar o sino
	x.mundo.AdicionarPergunta(conector.Pergunta{AnuncioExtID: "MLB1", Texto: "Antiga", Estado: conector.PerguntaRespondida, Resposta: "Sim.", RespondidaEm: time.Now()})
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil), 202)
	rodadasCanais(t, h, 4)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_perguntas WHERE conta_id = $1 AND estado = 'sem_resposta'`, conta) != 3 {
		t.Fatal("as três perguntas sem resposta deveriam entrar, seguindo as páginas do canal")
	}
	if contaSQL(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'canal.pergunta_nova'`, x.tenant) != 3 {
		t.Fatal("cada pergunta nova avisa o sino uma vez")
	}
	// a primeira ficou 3 h na fila; a ordem é a da mais antiga para a mais nova
	var pag struct {
		Items []map[string]any `json:"items"`
	}
	x.c.do("GET", "/v1/canais/perguntas?estado=sem_resposta", nil).JSON(&pag)
	if len(pag.Items) != 3 || pag.Items[0]["ext_id"] != ids[0] || pag.Items[2]["ext_id"] != ids[2] {
		t.Fatalf("ordem das sem resposta: %+v", pag.Items)
	}
	// o vendedor responde a segunda direto no canal; a próxima consulta a fecha aqui, sem avisar o sino de novo
	q, _ := x.mundo.Pergunta(ids[1])
	q.Estado, q.Resposta, q.RespondidaEm = conector.PerguntaRespondida, "Sim, tem.", time.Now()
	x.mundo.AdicionarPergunta(q)
	x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil)
	rodadasCanais(t, h, 4)
	if x.pergunta(t, ids[1])["estado"] != "respondida" || x.pergunta(t, ids[1])["resposta"] != "Sim, tem." || x.pergunta(t, ids[1])["respondida_por"] != nil && x.pergunta(t, ids[1])["respondida_por"] != "" {
		t.Fatalf("a resposta dada no canal deveria chegar: %+v", x.pergunta(t, ids[1]))
	}
	if contaSQL(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'canal.pergunta_nova'`, x.tenant) != 3 {
		t.Fatal("a consulta repetida não pode avisar o sino de novo")
	}
}

func TestCanaisMensagensPosVenda(t *testing.T) {
	h := setup(t)
	x := novoCenarioML(t, h, "Canais Mensagens")
	conta := x.conectar(t, "1001")
	limparJobs(t, h)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO mkt_pedidos (tenant_id, conta_id, ext_pedido_id, ext_pack_id, comprador_apelido, status_canal, criado_canal_em) VALUES ($1, $2, '2000001', '2000009', 'COMPRADOR.TESTE', 'pago', now())`, x.tenant, conta); err != nil {
		t.Fatal(err)
	}

	id1 := x.mundo.AdicionarMensagem("2000009", "m1", "5550001", "1001", "Bom dia, quando chega?")
	x.mundo.AdicionarMensagem("2000009", "m2", "5550001", "1001", "Pode mandar o código de rastreio?")
	for i, id := range []string{id1, "m2"} {
		corpo, _ := x.mundo.Aviso("1001", "messages", id, fmt.Sprintf("msg-%d", i))
		if st := x.aviso(t, corpo); st != 200 {
			t.Fatalf("aviso: %d", st)
		}
	}
	rodadasCanais(t, h, 4)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_mensagens WHERE conta_id = $1 AND ext_pack_id = '2000009' AND sentido = 'recebida'`, conta) != 2 {
		t.Fatal("as duas mensagens do pacote deveriam estar gravadas (uma vez cada)")
	}
	// repetir o aviso não duplica
	corpo, _ := x.mundo.Aviso("1001", "messages", "m1", "msg-9")
	x.aviso(t, corpo)
	rodadasCanais(t, h, 3)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_mensagens WHERE conta_id = $1`, conta) != 2 {
		t.Fatal("a mensagem repetida não pode duplicar")
	}

	var pag struct {
		Total int              `json:"total"`
		Items []map[string]any `json:"items"`
	}
	x.c.do("GET", "/v1/canais/mensagens", nil).JSON(&pag)
	if pag.Total != 1 || pag.Items[0]["nao_lidas"].(float64) != 2 || pag.Items[0]["ultimo_sentido"] != "recebida" || pag.Items[0]["comprador"] != "COMPRADOR.TESTE" ||
		pag.Items[0]["ext_pedido_id"] != "2000001" || pag.Items[0]["pedido_canal_id"] == nil || pag.Items[0]["max_mensagem"].(float64) != 350 {
		t.Fatalf("conversa: %+v", pag.Items)
	}
	x.c.do("GET", "/v1/canais/mensagens?filtro=respondidas", nil).JSON(&pag)
	if pag.Total != 0 {
		t.Fatalf("nenhuma respondida: %+v", pag)
	}
	var resumo map[string]any
	x.c.do("GET", "/v1/canais/perguntas/resumo", nil).JSON(&resumo)
	if resumo["mensagens_novas"].(float64) != 2 || resumo["conversas_aguardando"].(float64) != 1 {
		t.Fatalf("resumo: %v", resumo)
	}
	var det struct {
		Mensagens []map[string]any `json:"mensagens"`
	}
	expect(t, x.c.do("GET", "/v1/canais/mensagens/"+conta.String()+"/2000009", nil), 200)
	x.c.do("GET", "/v1/canais/mensagens/"+conta.String()+"/2000009", nil).JSON(&det)
	if len(det.Mensagens) != 2 || det.Mensagens[0]["texto"] != "Bom dia, quando chega?" || det.Mensagens[0]["lida"] != false {
		t.Fatalf("detalhe: %+v", det)
	}
	expect(t, x.c.do("POST", "/v1/canais/mensagens/"+conta.String()+"/2000009/lida", nil), 204)
	x.c.do("GET", "/v1/canais/perguntas/resumo", nil).JSON(&resumo)
	if resumo["mensagens_novas"].(float64) != 0 {
		t.Fatalf("depois de ler: %v", resumo)
	}
	expect(t, x.c.do("GET", "/v1/canais/mensagens/"+conta.String()+"/nao-existe", nil), 404)

	// enviar: regras do canal antes (350 caracteres, sem contato); depois a mensagem fica na conversa uma vez
	url := "/v1/canais/mensagens/" + conta.String() + "/2000009/enviar"
	for nome, txt := range map[string]string{"vazio": " ", "grande": strings.Repeat("b", 351), "telefone": "Me liga 11 91234 5678", "site": "Veja https://loja.example/rastreio"} {
		if r := x.c.do("POST", url, map[string]any{"texto": txt}); r.Status != 422 {
			t.Fatalf("%s deveria dar 422: %d %s", nome, r.Status, r.Body)
		}
	}
	r := x.c.do("POST", url, map[string]any{"texto": "Bom dia! Enviamos hoje; o rastreio aparece no pedido."})
	expect(t, r, 200)
	r.JSON(&det)
	if len(det.Mensagens) != 3 || det.Mensagens[2]["sentido"] != "enviada" {
		t.Fatalf("depois de enviar: %s", r.Body)
	}
	if got := x.mundo.MensagensDoPacote("2000009"); len(got) != 3 || got[2] != "1001: Bom dia! Enviamos hoje; o rastreio aparece no pedido." {
		t.Fatalf("o canal deveria ter a mensagem: %v", got)
	}
	// o aviso da mensagem enviada não duplica
	corpo, _ = x.mundo.Aviso("1001", "messages", "msg3", "msg-10")
	x.aviso(t, corpo)
	rodadasCanais(t, h, 3)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_mensagens WHERE conta_id = $1`, conta) != 3 {
		t.Fatal("a mensagem enviada não pode duplicar quando o aviso dela chegar")
	}
	x.c.do("GET", "/v1/canais/mensagens?filtro=respondidas", nil).JSON(&pag)
	if pag.Total != 1 {
		t.Fatalf("a conversa respondida deveria aparecer em «respondidas»: %+v", pag)
	}
	// sem mensagem do comprador não há o que responder
	expect(t, x.c.do("POST", "/v1/canais/mensagens/"+conta.String()+"/9999/enviar", map[string]any{"texto": "oi"}), 409)
	// duplo clique: o mesmo texto de novo, logo depois, é recusado; dois envios iguais ao mesmo tempo viram um só
	expect(t, x.c.do("POST", url, map[string]any{"texto": "Bom dia! Enviamos hoje; o rastreio aparece no pedido."}), 409)
	status := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { status <- x.c.do("POST", url, map[string]any{"texto": "Mensagem em paralelo"}).Status }()
	}
	a, b := <-status, <-status
	if !(a == 200 && b == 409 || a == 409 && b == 200) {
		t.Fatalf("envio em paralelo: %d e %d (esperava um 200 e um 409)", a, b)
	}
	if n := contaSQL(t, h, `SELECT count(*) FROM mkt_mensagens WHERE conta_id = $1 AND texto = 'Mensagem em paralelo'`, conta); n != 1 {
		t.Fatalf("a mensagem em paralelo deveria estar gravada uma vez, há %d", n)
	}
	// rajada: no máximo 10 mensagens enviadas por pacote em 10 minutos (já foram 2)
	for i := 0; i < 8; i++ {
		expect(t, x.c.do("POST", url, map[string]any{"texto": fmt.Sprintf("Rajada número %d", i)}), 200)
	}
	expect(t, x.c.do("POST", url, map[string]any{"texto": "Rajada de mais"}), 409)
	ver, _ := usuarioNoGrupo(t, h, x.c, "Ver mensagens canais", []string{"canais.perguntas.ver"})
	expect(t, ver.do("GET", "/v1/canais/mensagens", nil), 200)
	expect(t, ver.do("POST", url, map[string]any{"texto": "oi"}), 403)
}

func TestCanaisRespostasRapidas(t *testing.T) {
	h := setup(t)
	x := novoCenarioML(t, h, "Canais Respostas Rapidas")
	var lista []map[string]any
	x.c.do("GET", "/v1/canais/respostas-rapidas", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("começa vazia: %v", lista)
	}
	r := x.c.do("POST", "/v1/canais/respostas-rapidas", map[string]any{"titulo": "Pronta entrega", "texto": "Sim, temos pronta entrega e enviamos em até 1 dia útil."})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, x.c.do("POST", "/v1/canais/respostas-rapidas", map[string]any{"titulo": "Prazo", "texto": "O prazo aparece no anúncio, com o CEP."}), 201)
	// os modelos também não podem ter contato (o canal bloquearia a resposta)
	expect(t, x.c.do("POST", "/v1/canais/respostas-rapidas", map[string]any{"titulo": "Contato", "texto": "Chame no whatsapp"}), 422)
	expect(t, x.c.do("POST", "/v1/canais/respostas-rapidas", map[string]any{"titulo": "  ", "texto": "x"}), 422)
	expect(t, x.c.do("PUT", "/v1/canais/respostas-rapidas/"+id, map[string]any{"titulo": "Pronta entrega", "texto": "Temos pronta entrega."}), 200)
	x.c.do("GET", "/v1/canais/respostas-rapidas", nil).JSON(&lista)
	if len(lista) != 2 || lista[0]["texto"] != "Temos pronta entrega." || lista[1]["titulo"] != "Prazo" {
		t.Fatalf("lista: %v", lista)
	}
	expect(t, x.c.do("DELETE", "/v1/canais/respostas-rapidas/"+id, nil), 204)
	expect(t, x.c.do("DELETE", "/v1/canais/respostas-rapidas/"+id, nil), 404)
	expect(t, x.c.do("PUT", "/v1/canais/respostas-rapidas/"+uuid.NewString(), map[string]any{"titulo": "a", "texto": "b"}), 404)
	// cada empresa vê só as suas
	outra := novoCenarioML(t, h, "Canais Respostas Rapidas B")
	outra.c.do("GET", "/v1/canais/respostas-rapidas", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("a outra empresa não pode ver: %v", lista)
	}
}
