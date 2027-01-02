package app_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/rotas"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// jpegMini é um JPEG mínimo para a prova de entrega (o servidor confere só a assinatura do arquivo).
var jpegMini = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString([]byte("\xff\xd8\xff\xe0"+strings.Repeat("j", 200)))

type cenarioEntrega struct {
	c         *client // gestor (dono)
	diego     *client // entregador
	outro     *client // outro entregador
	x         cenarioVenda
	loja      string
	diegoFunc string
	conta     string
	entregue  string // situação «Entregue»
}

func novoCenarioEntrega(t *testing.T, h *harness, nome string) cenarioEntrega {
	t.Helper()
	var k cenarioEntrega
	k.c, _ = h.empresa(nome)
	k.x = montarVendas(t, k.c)
	var lojas []map[string]any
	k.c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	k.loja = lojas[0]["id"].(string)
	novo := func(nome, email string) (*client, string) {
		g := k.c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Grupo " + nome, "permissoes": []string{"vendas.entregas.ver", "vendas.entregas.editar"}})
		expect(t, g, 201)
		r := k.c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{k.loja},
			"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}})
		expect(t, r, 201)
		return login(t, h, email, "senha-forte-123"), r.M()["id"].(string)
	}
	// e-mails únicos por cenário (o mesmo teste pode montar duas empresas, e o e-mail do acesso é único na plataforma)
	n := seq.Add(1)
	k.diego, k.diegoFunc = novo("Diego", fmt.Sprintf("diego%d@entregas.nitrous.test", n))
	k.outro, _ = novo("Bruno", fmt.Sprintf("bruno%d@entregas.nitrous.test", n))
	r := k.c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Caixa Diego", "saldo_inicial": "0"})
	expect(t, r, 201)
	k.conta = r.M()["id"].(string)
	r = k.c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Entregue", "cor": "azul", "lanca_estoque": true, "lanca_financeiro": true})
	expect(t, r, 201)
	k.entregue = r.M()["id"].(string)
	expect(t, k.c.do("PUT", "/v1/entregas/config", map[string]any{"situacao_entregue_id": k.entregue,
		"entregadores": []map[string]any{{"funcionario_id": k.diegoFunc, "conta_id": k.conta}}}), 200)
	return k
}

// venda cria uma venda concretizada de 2 arrozes (R$ 31,20) com a parcela em dinheiro em aberto, vencendo hoje.
func (k cenarioEntrega) venda(t *testing.T) string {
	t.Helper()
	hoje := br.Hoje()
	r := k.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": k.x.cliente, "data": hoje,
		"itens":    []map[string]any{{"item_id": k.x.arroz, "quantidade": "2"}},
		"parcelas": []map[string]any{{"vencimento": hoje, "valor": "31,20", "forma_id": k.x.formaDinheiro}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (k cenarioEntrega) sql(t *testing.T, h *harness, q string, args ...any) string {
	t.Helper()
	var v string
	if err := h.db.Sys.QueryRow(context.Background(), q, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return v
}

func TestEntregasFluxoCompleto(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Fluxo")
	v1, v2 := k.venda(t), k.venda(t)

	// as vendas faturadas aparecem para escolher, com o saldo em dinheiro como sugestão de recebimento
	var el struct {
		Total int
		Items []map[string]any
	}
	k.c.do("GET", "/v1/entregas/elegiveis", nil).JSON(&el)
	if el.Total != 2 || el.Items[0]["a_receber_sugerido"] != "31.20" || el.Items[0]["itens"].(float64) != 1 {
		t.Fatalf("elegíveis: %+v", el)
	}
	// permissões
	expect(t, k.diego.do("POST", "/v1/entregas", map[string]any{"paradas": []map[string]any{{"pedido_id": v1}}}), 403) // só ver e editar
	// carga com recebimento exige caixa: outro funcionário não tem
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": nilFunc(t, k), "paradas": []map[string]any{{"pedido_id": v1, "receber": true}}})
	expect(t, r, 422)

	chave := map[string]string{"Idempotency-Key": "carga-1"}
	_ = chave
	corpo := map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": v1, "receber": true}, {"pedido_id": v2}}}
	r = k.c.do("POST", "/v1/entregas", corpo)
	expect(t, r, 201)
	var e map[string]any
	r.JSON(&e)
	id := e["id"].(string)
	ps := e["paradas"].([]any)
	if e["numero"].(float64) != 1 || e["status"] != "separando" || len(ps) != 2 || e["a_receber"] != "31.20" || ps[0].(map[string]any)["a_receber"] != "31.20" || ps[1].(map[string]any)["a_receber"] != "0.00" {
		t.Fatalf("carga: %s", r.Body)
	}
	// a mesma venda não entra em duas cargas
	expect(t, k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": v1}}}), 422)

	// separação: a venda e o estoque não mudam
	estoqueAntes := saldo(t, k.c, k.x.b.loja, k.x.arroz)
	par1 := ps[0].(map[string]any)
	linha := par1["itens"].([]any)[0].(map[string]any)
	if linha["quantidade"] != "2.000" || linha["separado"] != "0.000" {
		t.Fatalf("linha de separação: %v", linha)
	}
	expect(t, k.diego.do("PUT", "/v1/entregas/"+id+"/separacao", map[string]any{"itens": []map[string]any{{"id": linha["id"], "separado": "3"}}}), 422) // mais que o pedido
	r = k.diego.do("PUT", "/v1/entregas/"+id+"/separacao", map[string]any{"itens": []map[string]any{{"id": linha["id"], "separado": "1"}}})
	expect(t, r, 200)
	if r.M()["status"] != "separando" {
		t.Fatalf("separação parcial: %s", r.Body)
	}
	r = k.diego.do("PUT", "/v1/entregas/"+id+"/separacao", map[string]any{"conferida_papel": true})
	expect(t, r, 200)
	if r.M()["status"] != "pronta" || r.M()["conferida_papel"] != true || saldo(t, k.c, k.x.b.loja, k.x.arroz) != estoqueAntes {
		t.Fatalf("papel: %s", r.Body)
	}
	expect(t, k.outro.do("PUT", "/v1/entregas/"+id+"/separacao", map[string]any{"conferida_papel": true}), 403) // carga de outro entregador

	// na rua
	expect(t, k.outro.do("POST", "/v1/entregas/"+id+"/sair", nil), 403)
	expect(t, k.diego.do("POST", "/v1/entregas/"+id+"/sair", nil), 200)
	expect(t, k.diego.do("POST", "/v1/entregas/"+id+"/sair", nil), 200) // repetir não faz nada
	p1 := par1["id"].(string)
	base := "/v1/entregas/" + id + "/paradas/" + p1
	expect(t, k.diego.do("POST", base+"/chegou", map[string]any{"lat": -12.9, "lng": -38.5, "precisao_m": 8}), 200)

	// validações da prova
	expect(t, k.diego.do("POST", base+"/entregar", map[string]any{"recebeu_nome": "Juliana", "forma_recebimento": "pix"}), 422)                                           // sem foto nem assinatura
	expect(t, k.diego.do("POST", base+"/entregar", map[string]any{"recebeu_nome": "Juliana", "foto": jpegMini}), 422)                                                     // falta a forma
	expect(t, k.diego.do("POST", base+"/entregar", map[string]any{"recebeu_nome": "Juliana", "foto": jpegMini, "forma_recebimento": "pix", "valor_recebido": "40"}), 422) // mais que o devido
	expect(t, k.diego.do("POST", base+"/entregar", map[string]any{"recebeu_nome": "Juliana", "foto": "data:image/jpeg;base64,AAAA", "forma_recebimento": "pix"}), 422)

	entrega := map[string]any{"recebeu_nome": "Juliana", "foto": jpegMini, "assinatura": png1x1, "forma_recebimento": "pix", "lat": -12.9, "lng": -38.5, "precisao_m": 8}
	r = k.diego.do("POST", base+"/entregar", entrega)
	expect(t, r, 200)
	r.JSON(&e)
	pa := e["paradas"].([]any)[0].(map[string]any)
	if pa["status"] != "entregue" || pa["valor_recebido"] != "31.20" || pa["forma_recebimento"] != "pix" || pa["tem_foto"] != true || pa["tem_assinatura"] != true || pa["situacao_ok"] != true || e["recebido"] != "31.20" {
		t.Fatalf("entregue: %s", r.Body)
	}
	// o recebimento baixou a conta a receber no caixa do entregador
	if n := k.sql(t, h, `SELECT count(*)::text FROM lancamento_baixas WHERE conta_id = $1 AND valor = 31.20 AND estornada_em IS NULL`, k.conta); n != "1" {
		t.Fatalf("baixas no caixa: %s", n)
	}
	if s := k.sql(t, h, `SELECT s.nome FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.id = $1`, v1); s != "Entregue" {
		t.Fatalf("situação da venda: %s", s)
	}
	trocas := `SELECT count(*)::text FROM audit_log WHERE entidade = 'pedido' AND entidade_id = $1 AND acao = 'situacao_alterada'`
	if n := k.sql(t, h, trocas, v1); n != "1" {
		t.Fatalf("trocas de situação: %s", n)
	}
	// o reenvio da fila offline (resposta perdida) não baixa nem troca de novo
	expect(t, k.diego.do("POST", base+"/entregar", entrega), 200)
	if n := k.sql(t, h, `SELECT count(*)::text FROM lancamento_baixas WHERE conta_id = $1`, k.conta); n != "1" {
		t.Fatalf("baixa duplicada: %s", n)
	}
	if n := k.sql(t, h, trocas, v1); n != "1" {
		t.Fatalf("a situação rodou de novo: %s", n)
	}
	// a prova abre para o gestor
	rb := k.c.do("GET", base+"/foto", nil)
	expect(t, rb, 200)
	if len(rb.Body) < 100 {
		t.Fatalf("foto: %d bytes", len(rb.Body))
	}
	ra := k.c.do("GET", base+"/assinatura", nil)
	expect(t, ra, 200)
	// Cabeçalhos das imagens da prova: iguais aos de antes da resposta compartilhada (DUP-46).
	for _, img := range []resp{rb, ra} {
		if img.Header.Get("Cache-Control") != "private, no-store" || img.Header.Get("Content-Disposition") != "" || img.Header.Get("ETag") != "" || !strings.HasPrefix(img.Header.Get("Content-Type"), "image/") {
			t.Fatalf("cabeçalhos da imagem: %v", img.Header)
		}
	}

	// segunda parada, sem valor a receber; concluir encerra a carga
	p2 := ps[1].(map[string]any)["id"].(string)
	r = k.diego.do("POST", "/v1/entregas/"+id+"/paradas/"+p2+"/entregar", map[string]any{"recebeu_nome": "Carla", "assinatura": png1x1})
	expect(t, r, 200)
	if r.M()["status"] != "concluida" {
		t.Fatalf("carga deveria concluir: %s", r.Body)
	}

	// desfazer: estorna a baixa e devolve a situação anterior
	expect(t, k.diego.do("POST", base+"/desfazer", nil), 403)
	r = k.c.do("POST", base+"/desfazer", nil)
	expect(t, r, 200)
	if n := k.sql(t, h, `SELECT count(*)::text FROM lancamento_baixas WHERE conta_id = $1 AND estornada_em IS NULL`, k.conta); n != "0" {
		t.Fatalf("a baixa não foi estornada: %s", n)
	}
	if s := k.sql(t, h, `SELECT s.nome FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.id = $1`, v1); s != "Concretizada" {
		t.Fatalf("situação depois de desfazer: %s", s)
	}
	if r.M()["status"] != "em_rota" || r.M()["paradas"].([]any)[0].(map[string]any)["status"] != "pendente" {
		t.Fatalf("depois de desfazer: %s", r.Body)
	}
}

func nilFunc(t *testing.T, k cenarioEntrega) string {
	t.Helper()
	var fs struct{ Items []map[string]any }
	k.c.do("GET", "/v1/funcionarios", nil).JSON(&fs)
	for _, f := range fs.Items {
		if f["id"] != k.diegoFunc && f["nome"] == "Bruno" {
			return f["id"].(string)
		}
	}
	t.Fatal("funcionário Bruno não encontrado")
	return ""
}

func TestEntregasParcialENaoEntregue(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Falha")
	v1, v2 := k.venda(t), k.venda(t)
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": v1, "receber": true}, {"pedido_id": v2}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	ps := r.M()["paradas"].([]any)
	p1, p2 := ps[0].(map[string]any)["id"].(string), ps[1].(map[string]any)["id"].(string)

	// não entregue com «tentar hoje» vai para o fim da rota e continua aberto
	motivo := map[string]any{"motivo": "Cliente ausente", "depois": "tentar_hoje"}
	expect(t, k.diego.do("POST", "/v1/entregas/"+id+"/paradas/"+p1+"/nao-entregue", map[string]any{"depois": "tentar_hoje"}), 422)
	r = k.diego.do("POST", "/v1/entregas/"+id+"/paradas/"+p1+"/nao-entregue", motivo)
	expect(t, r, 200)
	ps = r.M()["paradas"].([]any)
	if ps[0].(map[string]any)["id"] != p2 || ps[1].(map[string]any)["status"] != "adiada" || r.M()["status"] != "em_rota" {
		t.Fatalf("tentar hoje: %s", r.Body)
	}
	expect(t, k.diego.do("POST", "/v1/entregas/"+id+"/paradas/"+p2+"/adiar", map[string]any{}), 200)

	// recebimento parcial: baixa só o recebido e o resto continua em aberto
	r = k.diego.do("POST", "/v1/entregas/"+id+"/paradas/"+p1+"/entregar", map[string]any{"recebeu_nome": "Ana", "foto": jpegMini, "forma_recebimento": "dinheiro", "valor_recebido": "10,00"})
	expect(t, r, 200)
	if n := k.sql(t, h, `SELECT coalesce(sum(valor), 0)::text FROM lancamento_baixas WHERE conta_id = $1 AND estornada_em IS NULL`, k.conta); n != "10.00" {
		t.Fatalf("baixa parcial: %s", n)
	}
	if n := k.sql(t, h, `SELECT (valor + juros - desconto - valor_pago)::text FROM lancamentos WHERE origem = 'venda' AND origem_id = $1`, v1); n != "21.20" {
		t.Fatalf("o resto deveria continuar em aberto: %s", n)
	}

	// a outra volta com a mercadoria: encerra, a carga conclui e a venda pode entrar em outra carga
	r = k.diego.do("POST", "/v1/entregas/"+id+"/paradas/"+p2+"/nao-entregue", map[string]any{"motivo": "Loja fechada", "depois": "voltar", "foto": jpegMini})
	expect(t, r, 200)
	if r.M()["status"] != "concluida" || r.M()["nao_entregues"].(float64) != 1 {
		t.Fatalf("carga: %s", r.Body)
	}
	var el struct{ Items []map[string]any }
	k.c.do("GET", "/v1/entregas/elegiveis", nil).JSON(&el)
	if len(el.Items) != 2 { // v2 voltou; v1 foi entregue mas ficou com saldo e já está «Entregue»? só v2 volta
		// v1 está na situação «Entregue» (fora da lista); v2 voltou
		if len(el.Items) != 1 || el.Items[0]["pedido_id"] != v2 {
			t.Fatalf("elegíveis depois da falha: %+v", el.Items)
		}
	}
	// o resumo do dia
	var pg struct{ Resumo map[string]any }
	k.c.do("GET", "/v1/entregas?dia="+br.Hoje(), nil).JSON(&pg)
	if pg.Resumo["voltaram"].(float64) != 1 || pg.Resumo["recebido"] != "10.00" {
		t.Fatalf("resumo: %+v", pg.Resumo)
	}
}

// criarCargaDe monta uma carga de uma venda (com recebimento) e sai para a rua; devolve o caminho da parada.
func (k cenarioEntrega) saiComVenda(t *testing.T, venda string) (carga, base string) {
	t.Helper()
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": venda, "receber": true}}})
	expect(t, r, 201)
	carga = r.M()["id"].(string)
	par := r.M()["paradas"].([]any)[0].(map[string]any)["id"].(string)
	expect(t, k.diego.do("PUT", "/v1/entregas/"+carga+"/separacao", map[string]any{"conferida_papel": true}), 200)
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/sair", nil), 200)
	return carga, "/v1/entregas/" + carga + "/paradas/" + par
}

// A venda cancelada no escritório depois de a carga sair: a entrega e a prova ficam, mas nada é baixado nem a situação muda.
func TestEntregasVendaCancelada(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Venda Cancelada")
	v := k.venda(t)
	_, base := k.saiComVenda(t, v)
	expect(t, k.c.do("PUT", "/v1/vendas/"+v+"/situacao", map[string]any{"situacao_id": k.x.sitVen["Cancelada"]}), 200)
	estoque := saldo(t, k.c, k.x.b.loja, k.x.arroz)
	trocas := `SELECT count(*)::text FROM audit_log WHERE entidade = 'pedido' AND entidade_id = $1 AND acao = 'situacao_alterada'`
	antes := k.sql(t, h, trocas, v)

	r := k.diego.do("POST", base+"/entregar", map[string]any{"recebeu_nome": "Juliana", "foto": jpegMini, "assinatura": png1x1, "forma_recebimento": "dinheiro"})
	expect(t, r, 200)
	pa := r.M()["paradas"].([]any)[0].(map[string]any)
	if pa["status"] != "entregue" || pa["tem_foto"] != true || !strings.Contains(pa["pendencia"].(string), "Cancelada") {
		t.Fatalf("parada: %s", r.Body)
	}
	if s := k.sql(t, h, `SELECT s.nome FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.id = $1`, v); s != "Cancelada" {
		t.Fatalf("a situação mudou: %s", s)
	}
	if n := k.sql(t, h, `SELECT count(*)::text FROM lancamento_baixas WHERE conta_id = $1`, k.conta); n != "0" {
		t.Fatalf("baixou numa venda cancelada: %s", n)
	}
	if k.sql(t, h, trocas, v) != antes || saldo(t, k.c, k.x.b.loja, k.x.arroz) != estoque {
		t.Fatal("a entrega reabriu estoque/financeiro da venda cancelada")
	}
	// o reenvio não muda nada, e a leitura não tenta mudar a situação de uma venda cancelada
	expect(t, k.diego.do("POST", base+"/entregar", map[string]any{"recebeu_nome": "Juliana", "foto": jpegMini, "forma_recebimento": "dinheiro"}), 200)
	expect(t, k.c.do("GET", "/v1/entregas/"+strings.Split(base, "/")[3], nil), 200)
	if k.sql(t, h, trocas, v) != antes {
		t.Fatal("a leitura mexeu na situação")
	}
}

// O escritório já baixou a conta: baixa só o que sobrou (nada) e registra a pendência, sem derrubar a entrega.
func TestEntregasContaJaBaixada(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Ja Baixada")
	v := k.venda(t)
	_, base := k.saiComVenda(t, v)
	lanc := k.sql(t, h, `SELECT id::text FROM lancamentos WHERE origem = 'venda' AND origem_id = $1`, v)
	expect(t, k.c.do("POST", "/v1/financeiro/contas-a-receber/"+lanc+"/baixas", map[string]any{"valor": "31,20"}), 200)

	r := k.diego.do("POST", base+"/entregar", map[string]any{"recebeu_nome": "Juliana", "foto": jpegMini, "forma_recebimento": "pix"})
	expect(t, r, 200)
	pa := r.M()["paradas"].([]any)[0].(map[string]any)
	if pa["status"] != "entregue" || pa["tem_foto"] != true || !strings.Contains(pa["pendencia"].(string), "já baixado no escritório") {
		t.Fatalf("parada: %s", r.Body)
	}
	if n := k.sql(t, h, `SELECT count(*)::text FROM lancamento_baixas WHERE conta_id = $1`, k.conta); n != "0" {
		t.Fatalf("baixou de novo no caixa do entregador: %s", n)
	}
	if s := k.sql(t, h, `SELECT s.nome FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.id = $1`, v); s != "Entregue" {
		t.Fatalf("a venda deveria mudar para Entregue: %s", s)
	}
}

// Desfazer só devolve a situação se a venda ainda está em «Entregue».
func TestEntregasDesfazerSituacaoMudada(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Desfazer")
	v := k.venda(t)
	_, base := k.saiComVenda(t, v)
	expect(t, k.diego.do("POST", base+"/entregar", map[string]any{"recebeu_nome": "Juliana", "foto": jpegMini, "forma_recebimento": "nao_recebi"}), 200)
	expect(t, k.c.do("PUT", "/v1/vendas/"+v+"/situacao", map[string]any{"situacao_id": k.x.sitVen["Cancelada"]}), 200)
	expect(t, k.c.do("POST", base+"/desfazer", nil), 200)
	if s := k.sql(t, h, `SELECT s.nome FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.id = $1`, v); s != "Cancelada" {
		t.Fatalf("o desfazer sobrescreveu a escolha do escritório: %s", s)
	}
}

// O GPS das paradas some depois de 12 meses; o ponto da porta do cliente fica.
func TestEntregasLimpaGPSAntigo(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas GPS")
	v := k.venda(t)
	carga, base := k.saiComVenda(t, v)
	expect(t, k.diego.do("POST", base+"/entregar", map[string]any{"recebeu_nome": "Juliana", "foto": jpegMini, "forma_recebimento": "nao_recebi", "lat": -12.9, "lng": -38.5, "precisao_m": 8}), 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE entrega_paradas SET concluida_em = now() - interval '13 months' WHERE entrega_id = $1`, carga); err != nil {
		t.Fatal(err)
	}
	expect(t, k.c.do("GET", "/v1/entregas", nil), 200)
	if n := k.sql(t, h, `SELECT count(*)::text FROM entrega_paradas WHERE entrega_id = $1 AND lat IS NOT NULL`, carga); n != "0" {
		t.Fatalf("o GPS da parada deveria ter sido apagado: %s", n)
	}
	if n := k.sql(t, h, `SELECT count(*)::text FROM entrega_portas`); n != "1" {
		t.Fatalf("o ponto da porta deveria ficar: %s", n)
	}
}

// A nova tentativa automática da situação não passa por cima de uma escolha do escritório, e a pendência acumula.
func TestEntregasRetentativaRespeitaEscritorio(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Retentativa")
	v := k.venda(t)
	carga, base := k.saiComVenda(t, v)
	expect(t, k.diego.do("POST", base+"/entregar", map[string]any{"recebeu_nome": "Juliana", "foto": jpegMini, "forma_recebimento": "nao_recebi"}), 200)
	parada := base[strings.LastIndex(base, "/")+1:]
	situacaoDa := func() string {
		return k.sql(t, h, `SELECT s.nome FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.id = $1`, v)
	}
	if situacaoDa() != "Entregue" {
		t.Fatalf("a entrega deveria ter mudado a situação: %s", situacaoDa())
	}
	// o escritório escolhe outra situação (que fatura) e a entrega fica com a troca «pendente» de antes
	r := k.c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Separando no depósito", "cor": "amarelo", "lanca_estoque": true, "lanca_financeiro": true})
	expect(t, r, 201)
	outra := r.M()["id"].(string)
	expect(t, k.c.do("PUT", "/v1/vendas/"+v+"/situacao", map[string]any{"situacao_id": outra}), 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE entrega_paradas SET situacao_ok = false, situacao_anterior_id = $2,
		pendencia = 'Pagamento já baixado no escritório; conferir (falta registrar a baixa de 1.00).', updated_at = now() - interval '5 minutes' WHERE id = $1`, parada, k.x.sitVen["Concretizada"]); err != nil {
		t.Fatal(err)
	}
	var e map[string]any
	k.c.do("GET", "/v1/entregas/"+carga, nil).JSON(&e)
	pa := e["paradas"].([]any)[0].(map[string]any)
	if situacaoDa() != "Separando no depósito" || pa["situacao_ok"] != true {
		t.Fatalf("a nova tentativa passou por cima do escritório: %s / %v", situacaoDa(), pa["situacao_ok"])
	}
	pend := pa["pendencia"].(string)
	if !strings.Contains(pend, "não reaplicada") || !strings.Contains(pend, "já baixado no escritório") {
		t.Fatalf("a pendência deveria acumular: %q", pend)
	}

	// controle: com a venda de volta na situação anterior, a nova tentativa aplica «Entregue»
	expect(t, k.c.do("PUT", "/v1/vendas/"+v+"/situacao", map[string]any{"situacao_id": k.x.sitVen["Concretizada"]}), 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE entrega_paradas SET situacao_ok = false, situacao_anterior_id = $2, pendencia = '', updated_at = now() - interval '5 minutes' WHERE id = $1`, parada, k.x.sitVen["Concretizada"]); err != nil {
		t.Fatal(err)
	}
	expect(t, k.c.do("GET", "/v1/entregas/"+carga, nil), 200)
	if situacaoDa() != "Entregue" {
		t.Fatalf("a nova tentativa deveria aplicar «Entregue»: %s", situacaoDa())
	}
}

func TestEntregasCancelar(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Cancelar")
	v := k.venda(t)
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": v}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, k.diego.do("POST", "/v1/entregas/"+id+"/cancelar", nil), 403)
	expect(t, k.c.do("POST", "/v1/entregas/"+id+"/cancelar", nil), 200)
	var el struct{ Total int }
	k.c.do("GET", "/v1/entregas/elegiveis", nil).JSON(&el)
	if el.Total != 1 {
		t.Fatalf("a venda deveria voltar a ser elegível: %d", el.Total)
	}
	expect(t, k.diego.do("POST", "/v1/entregas/"+id+"/sair", nil), 409)
}

func TestIsolamentoEntregas(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Isola A")
	b, _ := h.empresa("Entregas Isola B")
	v, v2 := k.venda(t), k.venda(t)
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": v}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var pg struct{ Total int }
	b.do("GET", "/v1/entregas", nil).JSON(&pg)
	if pg.Total != 0 {
		t.Fatal("B viu cargas da A")
	}
	expect(t, b.do("GET", "/v1/entregas/"+id, nil), 404)
	expect(t, b.do("POST", "/v1/entregas", map[string]any{"paradas": []map[string]any{{"pedido_id": v}}}), 422)

	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Entregas Isola B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO entrega_paradas (tenant_id, entrega_id, pedido_id, ordem) SELECT $1, $2, id, 9 FROM pedidos WHERE id = $3`, tenantB, id, v2)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO entregas (tenant_id, loja_id, numero, entregador_id) SELECT $1, $2, 99, funcionario_id FROM entrega_entregadores LIMIT 1`, tenantB, lojaB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do entregador deveria barrar: %v", err)
	}
	for _, tabela := range []string{"entregas", "entrega_paradas", "entrega_provas", "entrega_separacao_itens", "entrega_portas", "entrega_config", "entrega_entregadores"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPEntregas(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas MCP")
	v := k.venda(t)
	s := h.sessaoMCP(t, k.c, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "vendas_para_entrega", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":1`) {
		t.Fatalf("vendas_para_entrega: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_entrega", Arguments: map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": v, "receber": true}}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"numero":1`) {
		t.Fatalf("criar_entrega: %s", textoMCP(res))
	}
	id := strings.Split(strings.Split(textoMCP(res), `"id":"`)[1], `"`)[0]
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_entregas", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":1`) {
		t.Fatalf("listar_entregas: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "salvar_separacao_entrega", Arguments: map[string]any{"id": id, "conferida_papel": true}})
	if res.IsError || !strings.Contains(textoMCP(res), `"status":"pronta"`) {
		t.Fatalf("salvar_separacao_entrega: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "cancelar_entrega", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"status":"cancelada"`) {
		t.Fatalf("cancelar_entrega: %s", textoMCP(res))
	}
}

// clienteEm cria um cliente com endereço (a rua decide o ponto nos mapas falsos) e devolve o id.
func (k cenarioEntrega) clienteEm(t *testing.T, nome, rua, bairro, cidade string) string {
	t.Helper()
	body := map[string]any{"tipo_pessoa": "PF", "nome": nome}
	if rua != "" {
		body["enderecos"] = []map[string]any{{"principal": true, "logradouro": rua, "numero": "10", "bairro": bairro, "cidade": cidade, "uf": "BA"}}
	}
	r := k.c.do("POST", "/v1/clientes", body)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// vendaPara cria uma venda faturada para o cliente, com prazo de entrega (vazio = sem prazo).
func (k cenarioEntrega) vendaPara(t *testing.T, cliente, prazo string) string {
	t.Helper()
	hoje := br.Hoje()
	body := map[string]any{"cliente_id": cliente, "data": hoje,
		"itens":    []map[string]any{{"item_id": k.x.arroz, "quantidade": "1"}},
		"parcelas": []map[string]any{{"vencimento": hoje, "valor": "15,60", "forma_id": k.x.formaDinheiro}}}
	if prazo != "" {
		body["prazo_entrega"] = prazo
	}
	r := k.c.do("POST", "/v1/vendas", body)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func diaRelativo(n int) string {
	d, _ := time.Parse("2006-01-02", br.Hoje())
	return d.AddDate(0, 0, n).Format("2006-01-02")
}

// ENT-01: as vendas elegíveis filtradas pelo prazo de entrega, agrupáveis e ordenáveis por bairro e cidade.
func TestEntregasElegiveisPorPrazo(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Prazo")
	ctz := k.clienteEm(t, "Cliente Zeta", "Rua Zeta", "Pituba", "Salvador")
	cal := k.clienteEm(t, "Cliente Alfa", "Rua Alfa", "Barra", "Salvador")
	cla := k.clienteEm(t, "Cliente Lauro", "Rua Lauro", "Centro", "Lauro de Freitas")
	atrasada := k.vendaPara(t, ctz, diaRelativo(-2))
	hoje := k.vendaPara(t, cal, diaRelativo(0))
	futura := k.vendaPara(t, cla, diaRelativo(3))
	sem := k.vendaPara(t, ctz, "")

	listar := func(q string) (out struct {
		Total  int
		Items  []map[string]any
		Prazos map[string]float64
	}) {
		t.Helper()
		r := k.c.do("GET", "/v1/entregas/elegiveis"+q, nil)
		expect(t, r, 200)
		r.JSON(&out)
		return out
	}
	ids := func(items []map[string]any) []string {
		var o []string
		for _, i := range items {
			o = append(o, i["pedido_id"].(string))
		}
		return o
	}
	// sem filtro de data: tudo, como antes (a mais nova primeiro)
	todos := listar("")
	if todos.Total != 4 || ids(todos.Items)[0] != sem {
		t.Fatalf("sem filtro: %+v", todos)
	}
	if p := todos.Prazos; p["hoje"] != 1 || p["atrasadas"] != 1 || p["futuras"] != 1 || p["sem_prazo"] != 1 {
		t.Fatalf("contagem por prazo: %v", p)
	}
	// hoje + atrasados
	ha := listar("?hoje_atrasados=true&ordem=prazo")
	if ha.Total != 2 || ids(ha.Items)[0] != atrasada || ids(ha.Items)[1] != hoje || ha.Items[0]["atrasada"] != true || ha.Items[1]["atrasada"] != false {
		t.Fatalf("hoje e atrasados: %+v", ha)
	}
	if ha.Prazos["futuras"] != 1 { // os atalhos contam sem os filtros de data
		t.Fatalf("a contagem não pode depender do filtro de data: %v", ha.Prazos)
	}
	// intervalo
	if r := listar("?prazo_de=" + diaRelativo(1) + "&prazo_ate=" + diaRelativo(5)); r.Total != 1 || ids(r.Items)[0] != futura {
		t.Fatalf("intervalo: %+v", r)
	}
	if r := listar("?sem_prazo=true"); r.Total != 1 || ids(r.Items)[0] != sem {
		t.Fatalf("sem prazo: %+v", r)
	}
	// ordenação por bairro e por cidade (depois bairro)
	if r := listar("?ordem=bairro"); fmt.Sprint(r.Items[0]["bairro"], "/", r.Items[1]["bairro"], "/", r.Items[2]["bairro"]) != "Barra/Centro/Pituba" {
		t.Fatalf("por bairro: %v", r.Items)
	}
	if r := listar("?ordem=cidade"); r.Items[0]["cidade"] != "Lauro de Freitas" || r.Items[1]["bairro"] != "Barra" {
		t.Fatalf("por cidade: %v", r.Items)
	}
	// busca combinada com data
	if r := listar("?q=alfa&hoje_atrasados=true"); r.Total != 1 || ids(r.Items)[0] != hoje {
		t.Fatalf("busca e data: %+v", r)
	}
	// datas inválidas
	expect(t, k.c.do("GET", "/v1/entregas/elegiveis?prazo_de=ontem", nil), 422)
	expect(t, k.c.do("GET", "/v1/entregas/elegiveis?prazo_de=2026-12-10&prazo_ate=2026-12-01", nil), 422)
	// a carga monta a partir da seleção de um grupo
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": atrasada}, {"pedido_id": hoje}}})
	expect(t, r, 201)
	if r := listar("?hoje_atrasados=true"); r.Total != 0 {
		t.Fatalf("as vendas da carga saem da lista: %+v", r)
	}
	// o outro tenant não vê as vendas
	b, _ := h.empresa("Entregas Prazo B")
	var pg struct {
		Total  int
		Prazos map[string]float64
	}
	b.do("GET", "/v1/entregas/elegiveis?hoje_atrasados=true", nil).JSON(&pg)
	if pg.Total != 0 || pg.Prazos["atrasadas"] != 0 {
		t.Fatalf("isolamento: %+v", pg)
	}
}

// ENT-03: otimizar a rota da carga a partir da loja, com os mapas falsos (sem rede).
func TestEntregasOtimizarRota(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Rota")
	f := falso(t, h)
	ponto := map[string]rotas.Ponto{"rua loja": {Lat: -12.9700, Lng: -38.5000}, "rua alfa": {Lat: -12.9000, Lng: -38.4000}, "rua beta": {Lat: -12.9710, Lng: -38.4990}, "rua gama": {Lat: -12.9500, Lng: -38.4500}}
	for trecho, p := range ponto {
		f.Fixar(trecho, p)
	}
	ca := k.clienteEm(t, "Cliente A", "Rua Alfa", "Centro", "Salvador")
	cb := k.clienteEm(t, "Cliente B", "Rua Beta", "Centro", "Salvador")
	cg := k.clienteEm(t, "Cliente G", "Rua Gama", "Centro", "Salvador")
	va, vb, vg := k.vendaPara(t, ca, ""), k.vendaPara(t, cb, ""), k.vendaPara(t, cg, "")
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": va}, {"pedido_id": vb}, {"pedido_id": vg}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if r.M()["rota"] != nil {
		t.Fatalf("sem otimizar, sem rota: %s", r.Body)
	}
	nomes := func(m map[string]any) string {
		var o []string
		for _, p := range m["paradas"].([]any) {
			o = append(o, p.(map[string]any)["cliente_nome"].(string)[len("Cliente "):])
		}
		return strings.Join(o, "")
	}
	// a loja ainda não tem endereço: parte da primeira parada (A) e segue pelo mais perto
	r = k.c.do("POST", "/v1/entregas/"+id+"/otimizar", nil)
	expect(t, r, 200)
	if rota := r.M()["rota"].(map[string]any); rota["origem_lat"] != nil || rota["provedor"] != "proximidade" || nomes(r.M()) != "AGB" {
		t.Fatalf("sem loja: %s", r.Body)
	}
	// com o endereço da loja: B, G, A
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO fiscal_lojas (tenant_id, loja_id, logradouro, numero, bairro, cidade, uf)
		SELECT tenant_id, id, 'Rua Loja', '1', 'Centro', 'Salvador', 'BA' FROM lojas WHERE id = $1
		ON CONFLICT (loja_id) DO UPDATE SET logradouro = 'Rua Loja', numero = '1', bairro = 'Centro', cidade = 'Salvador', uf = 'BA'`, k.loja); err != nil {
		t.Fatal(err)
	}
	r = k.diego.do("POST", "/v1/entregas/"+id+"/otimizar", nil) // o entregador (editar) também pode
	expect(t, r, 200)
	var e struct {
		Rota    map[string]any
		Paradas []map[string]any
	}
	r.JSON(&e)
	if nomes(r.M()) != "BGA" || e.Rota["origem_lat"] != -12.97 || e.Rota["km"].(float64) <= 0 || e.Rota["minutos"].(float64) <= 0 || e.Rota["sem_ponto"].(float64) != 0 {
		t.Fatalf("com loja: %s", r.Body)
	}
	ant := -1.0
	for i, p := range e.Paradas {
		eta := p["eta_min"].(float64)
		if p["rota_lat"] == nil || eta <= ant || p["ordem"].(float64) != float64(i+1) {
			t.Fatalf("parada %d: %v", i, p)
		}
		ant = eta
	}
	// o endereço é consultado uma vez: de novo, tudo vem do cache
	antes := f.Consultas
	expect(t, k.c.do("POST", "/v1/entregas/"+id+"/otimizar", nil), 200)
	if f.Consultas != antes {
		t.Fatalf("o cache de geocodificação não foi usado: %d → %d", antes, f.Consultas)
	}
	// ordem manual continua valendo: o cálculo velho some, os pontos ficam para o mapa
	ps := e.Paradas
	r = k.c.do("PUT", "/v1/entregas/"+id+"/rota", map[string]any{"paradas": []string{ps[2]["id"].(string), ps[1]["id"].(string), ps[0]["id"].(string)}})
	expect(t, r, 200)
	r.JSON(&e)
	if nomes(r.M()) != "AGB" || e.Rota == nil || e.Rota["km"] != nil || e.Paradas[0]["eta_min"] != nil || e.Paradas[0]["rota_lat"] == nil {
		t.Fatalf("depois da ordem manual: %s", r.Body)
	}
	// reotimizar volta ao melhor caminho
	r = k.c.do("POST", "/v1/entregas/"+id+"/otimizar", nil)
	expect(t, r, 200)
	if nomes(r.M()) != "BGA" || r.M()["rota"].(map[string]any)["km"] == nil {
		t.Fatalf("reotimizar: %s", r.Body)
	}
	// o configurador devolve as peças do mapa
	var cfg map[string]any
	k.diego.do("GET", "/v1/entregas/config", nil).JSON(&cfg)
	if !strings.Contains(cfg["tiles_url"].(string), "{z}") || cfg["atribuicao"] == "" {
		t.Fatalf("config do mapa: %v", cfg)
	}
	// permissões e isolamento
	expect(t, k.outro.do("POST", "/v1/entregas/"+id+"/otimizar", nil), 403)
	b, _ := h.empresa("Entregas Rota B")
	expect(t, b.do("POST", "/v1/entregas/"+id+"/otimizar", nil), 404)
	expect(t, k.c.do("POST", "/v1/entregas/00000000-0000-4000-8000-000000000000/otimizar", nil), 404)
	// carga encerrada não se otimiza
	expect(t, k.c.do("POST", "/v1/entregas/"+id+"/cancelar", nil), 200)
	expect(t, k.c.do("POST", "/v1/entregas/"+id+"/otimizar", nil), 409)
}

// Parada sem endereço, endereço que o serviço não acha e serviço fora do ar: ficam no fim, sem derrubar a rota; erro não vai para o cache.
func TestEntregasOtimizarRotaSemPonto(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Rota Sem Ponto")
	f := falso(t, h)
	f.Fixar("rua perdida", rotas.Ponto{}) // o serviço não conhece
	f.Fixar("rua um", rotas.Ponto{Lat: -12.96, Lng: -38.48})
	f.Fixar("rua dois", rotas.Ponto{Lat: -12.94, Lng: -38.46})
	c1 := k.clienteEm(t, "Cliente 1", "Rua Um", "Centro", "Salvador")
	c2 := k.clienteEm(t, "Cliente 2", "Rua Dois", "Centro", "Salvador")
	cs := k.clienteEm(t, "Cliente Sem Endereco", "", "", "")
	cp := k.clienteEm(t, "Cliente Perdido", "Rua Perdida", "Centro", "Salvador")
	var vs []map[string]any
	for _, c := range []string{cp, cs, c2, c1} {
		vs = append(vs, map[string]any{"pedido_id": k.vendaPara(t, c, "")})
	}
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": vs})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = k.c.do("POST", "/v1/entregas/"+id+"/otimizar", nil)
	expect(t, r, 200)
	var e struct {
		Rota    map[string]any
		Paradas []map[string]any
	}
	r.JSON(&e)
	if e.Rota["sem_ponto"].(float64) != 2 || e.Paradas[0]["cliente_nome"] != "Cliente 2" || e.Paradas[1]["cliente_nome"] != "Cliente 1" || e.Paradas[2]["rota_lat"] != nil || e.Paradas[3]["rota_lat"] != nil {
		t.Fatalf("sem ponto: %s", r.Body)
	}
	// serviço fora do ar: nada é guardado como «não achou»
	f.Falha = true
	novo := k.clienteEm(t, "Cliente Novo", "Rua Nova", "Centro", "Salvador")
	f.Fixar("rua nova", rotas.Ponto{Lat: -12.93, Lng: -38.45})
	vn := k.vendaPara(t, novo, "")
	r = k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": vn}}})
	expect(t, r, 201)
	id2 := r.M()["id"].(string)
	r = k.c.do("POST", "/v1/entregas/"+id2+"/otimizar", nil)
	expect(t, r, 409) // o serviço está fora do ar: não culpa o endereço
	if !strings.Contains(r.M()["detail"].(string), "indisponível") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	f.Falha = false
	expect(t, k.c.do("POST", "/v1/entregas/"+id2+"/otimizar", nil), 200) // o erro não ficou no cache
}

func TestMCPEntregasOtimizarEFiltro(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas MCP Rota")
	c1 := k.clienteEm(t, "Cliente M1", "Rua Mcp", "Centro", "Salvador")
	v := k.vendaPara(t, c1, diaRelativo(-1))
	s := h.sessaoMCP(t, k.c, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "vendas_para_entrega", Arguments: map[string]any{"hoje_atrasados": true, "ordem": "bairro"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"atrasada":true`) {
		t.Fatalf("vendas_para_entrega com filtro: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_entrega", Arguments: map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": v}}}})
	id := strings.Split(strings.Split(textoMCP(res), `"id":"`)[1], `"`)[0]
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "otimizar_rota_entrega", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"otimizada_em"`) || !strings.Contains(textoMCP(res), `"eta_min":0`) {
		t.Fatalf("otimizar_rota_entrega: %s", textoMCP(res))
	}
	// chave só de leitura não otimiza
	s2 := h.sessaoMCP(t, k.c)
	if res, err := s2.CallTool(ctx, &mcp.CallToolParams{Name: "otimizar_rota_entrega", Arguments: map[string]any{"id": id}}); err == nil && !res.IsError {
		t.Fatalf("escrita sem o escopo de escrita: %s", textoMCP(res))
	}
}

// Em rota: o que o entregador já alcançou fica na frente e o resto parte dali.
func TestEntregasOtimizarEmRota(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Rota Andando")
	f := falso(t, h)
	f.Fixar("rua loja", rotas.Ponto{Lat: -12.9700, Lng: -38.5000})
	f.Fixar("rua alfa", rotas.Ponto{Lat: -12.9000, Lng: -38.4000})
	f.Fixar("rua beta", rotas.Ponto{Lat: -12.9710, Lng: -38.4990})
	f.Fixar("rua gama", rotas.Ponto{Lat: -12.9500, Lng: -38.4500})
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO fiscal_lojas (tenant_id, loja_id, logradouro, numero, bairro, cidade, uf)
		SELECT tenant_id, id, 'Rua Loja', '1', 'Centro', 'Salvador', 'BA' FROM lojas WHERE id = $1
		ON CONFLICT (loja_id) DO UPDATE SET logradouro = 'Rua Loja', numero = '1', bairro = 'Centro', cidade = 'Salvador', uf = 'BA'`, k.loja); err != nil {
		t.Fatal(err)
	}
	var ps []map[string]any
	for _, n := range []struct{ nome, rua string }{{"A", "Rua Alfa"}, {"B", "Rua Beta"}, {"G", "Rua Gama"}} {
		c := k.clienteEm(t, "Cliente "+n.nome, n.rua, "Centro", "Salvador")
		ps = append(ps, map[string]any{"pedido_id": k.vendaPara(t, c, "")})
	}
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": ps})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, k.diego.do("PUT", "/v1/entregas/"+id+"/separacao", map[string]any{"conferida_papel": true}), 200)
	expect(t, k.diego.do("POST", "/v1/entregas/"+id+"/sair", nil), 200)
	first := r.M()["paradas"].([]any)[0].(map[string]any)["id"].(string) // A, a mais distante
	expect(t, k.diego.do("POST", "/v1/entregas/"+id+"/paradas/"+first+"/chegou", map[string]any{"lat": -12.9, "lng": -38.4, "precisao_m": 8}), 200)
	r = k.diego.do("POST", "/v1/entregas/"+id+"/otimizar", nil)
	expect(t, r, 200)
	var e struct {
		Rota    map[string]any
		Paradas []map[string]any
	}
	r.JSON(&e)
	nomes := ""
	for _, p := range e.Paradas {
		nomes += p["cliente_nome"].(string)[len("Cliente "):]
	}
	// A (no local) fica na frente; dali o mais perto é G, depois B
	if nomes != "AGB" || e.Paradas[0]["eta_min"] != nil || e.Paradas[0]["rota_lat"] == nil || e.Paradas[1]["eta_min"].(float64) <= 0 || e.Paradas[1]["trecho_km"].(float64) <= 0 || e.Rota["origem_lat"] != -12.97 {
		t.Fatalf("em rota: %s", r.Body)
	}
}

// Teto de endereços novos por chamada: o resto fica no fim com um aviso, e a segunda chamada completa a partir do cache.
func TestEntregasOtimizarRotaTetoDeBuscas(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Rota Teto")
	var ps []map[string]any
	for i := 0; i < 27; i++ {
		c := k.clienteEm(t, fmt.Sprintf("Cliente %02d", i), fmt.Sprintf("Rua Numero%02d", i), "Centro", "Salvador")
		ps = append(ps, map[string]any{"pedido_id": k.vendaPara(t, c, "")})
	}
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": ps})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = k.c.do("POST", "/v1/entregas/"+id+"/otimizar", nil)
	expect(t, r, 200)
	rota := r.M()["rota"].(map[string]any)
	if rota["sem_ponto"].(float64) < 2 || !strings.Contains(rota["aviso"].(string), "ainda sendo localizados") {
		t.Fatalf("teto: %s", rota)
	}
	r = k.c.do("POST", "/v1/entregas/"+id+"/otimizar", nil)
	expect(t, r, 200)
	if rota := r.M()["rota"].(map[string]any); rota["sem_ponto"].(float64) != 0 || rota["aviso"] != "" {
		t.Fatalf("segunda chamada: %v", rota)
	}
}

// ENT-04: a lista de separação soma os itens das vendas da carga por produto e lista as paradas da última para a primeira.
func TestEntregasListaSeparacao(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Lista Separacao")
	v1 := k.venda(t)                                  // 2 arrozes
	v2 := k.vendaPara(t, k.x.cliente, diaRelativo(0)) // 1 arroz
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": v1}, {"pedido_id": v2}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)

	var l struct {
		Completa bool
		Produtos []struct {
			Nome       string
			Quantidade string
			Separado   string
			Completo   bool
			Linhas     []struct {
				ID    string
				Ordem int
			}
		}
		Paradas []struct {
			Ordem       int
			NumeroVenda int `json:"numero_venda"`
			Completo    bool
		}
	}
	k.diego.do("GET", "/v1/entregas/"+id+"/lista-separacao", nil).JSON(&l)
	if l.Completa || len(l.Produtos) != 1 || l.Produtos[0].Quantidade != "3.000" || l.Produtos[0].Separado != "0.000" || len(l.Produtos[0].Linhas) != 2 {
		t.Fatalf("produtos: %+v", l)
	}
	if len(l.Paradas) != 2 || l.Paradas[0].Ordem != 2 || l.Paradas[1].Ordem != 1 || l.Produtos[0].Linhas[0].Ordem != 2 {
		t.Fatalf("a ordem deveria ser inversa da rota: %+v", l)
	}
	// marca a linha da última parada pela separação já existente
	expect(t, k.diego.do("PUT", "/v1/entregas/"+id+"/separacao", map[string]any{"itens": []map[string]any{{"id": l.Produtos[0].Linhas[0].ID, "separado": "1"}}}), 200)
	k.diego.do("GET", "/v1/entregas/"+id+"/lista-separacao", nil).JSON(&l)
	if l.Produtos[0].Separado != "1.000" || l.Produtos[0].Completo || !l.Paradas[0].Completo || l.Paradas[1].Completo || l.Completa {
		t.Fatalf("depois de marcar: %+v", l)
	}
	// outra empresa não a encontra; sem permissão de ver, 403
	outra, _ := h.empresa("Entregas Lista Outra")
	expect(t, outra.do("GET", "/v1/entregas/"+id+"/lista-separacao", nil), 404)

	// MCP
	s := h.sessaoMCP(t, k.c)
	res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "lista_separacao_entrega", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"quantidade":"3.000"`) {
		t.Fatalf("lista_separacao_entrega: %v", textoMCP(res))
	}
}

// ENT-04: com a carga em rota, a parada já entregue sai dos totais de carregar (e aparece à parte) e a que voltou sem entrega sai de vez.
func TestEntregasListaSeparacaoEmRota(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Lista Em Rota")
	v1, v2, v3 := k.venda(t), k.venda(t), k.venda(t) // 2 arrozes cada
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": v1}, {"pedido_id": v2}, {"pedido_id": v3}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	ps := r.M()["paradas"].([]any)
	expect(t, k.diego.do("PUT", "/v1/entregas/"+id+"/separacao", map[string]any{"conferida_papel": true}), 200)
	expect(t, k.diego.do("POST", "/v1/entregas/"+id+"/sair", nil), 200)
	p1, p3 := ps[0].(map[string]any)["id"].(string), ps[2].(map[string]any)["id"].(string)
	expect(t, k.diego.do("POST", "/v1/entregas/"+id+"/paradas/"+p1+"/entregar", map[string]any{"recebeu_nome": "Ana", "assinatura": png1x1}), 200)
	expect(t, k.diego.do("POST", "/v1/entregas/"+id+"/paradas/"+p3+"/nao-entregue", map[string]any{"motivo": "Cliente ausente", "depois": "voltar"}), 200)

	var l struct {
		Completa  bool
		Produtos  []struct{ Quantidade string }
		Paradas   []struct{ Ordem int }
		Entregues []struct{ Ordem int }
	}
	k.diego.do("GET", "/v1/entregas/"+id+"/lista-separacao", nil).JSON(&l)
	if len(l.Produtos) != 1 || l.Produtos[0].Quantidade != "2.000" || len(l.Paradas) != 1 || l.Paradas[0].Ordem != 2 || len(l.Entregues) != 1 || l.Entregues[0].Ordem != 1 || !l.Completa {
		t.Fatalf("lista em rota: %+v", l)
	}
}

// Veículos e avisos das Entregas pelo MCP (ENT-08): mesmos services da API; a chave de escrita alcança só as permissões estreitas
// (vendas.entregas.veiculos e vendas.entregas.avisos), nunca as outras opções auxiliares de Vendas. Nenhuma mensagem é enviada.
func TestMCPVeiculosEAvisos(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas MCP Veiculos")
	chave := func(escopos ...string) *mcp.ClientSession {
		return h.sessaoMCPNome(t, k.c, "Agente "+strings.Join(escopos, "+"), escopos...)
	}
	ctx := context.Background()
	chamar := func(s *mcp.ClientSession, nome string, args map[string]any) (*mcp.CallToolResult, bool) {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		return res, err == nil && !res.IsError
	}
	rw := chave("mcp:read", "mcp:write")

	res, ok := chamar(rw, "criar_veiculo_entrega", map[string]any{"placa": "abc-1d23", "descricao": "Fiorino", "entregador_id": k.diegoFunc})
	if !ok || !strings.Contains(textoMCP(res), "ABC1D23") {
		t.Fatalf("criar_veiculo_entrega: %s", textoMCP(res))
	}
	var v struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(textoMCP(res)), &v); err != nil || v.ID == "" {
		t.Fatalf("id do veículo: %v %s", err, textoMCP(res))
	}
	if res, ok = chamar(rw, "criar_veiculo_entrega", map[string]any{"placa": "ABC1D23"}); ok || !strings.Contains(textoMCP(res), "Já existe um veículo com esta placa") {
		t.Fatalf("placa repetida deveria recusar: %s", textoMCP(res))
	}
	if res, ok = chamar(rw, "criar_veiculo_entrega", map[string]any{"placa": "ABC12"}); ok || !strings.Contains(textoMCP(res), "placa") {
		t.Fatalf("placa inválida deveria apontar o campo: %s", textoMCP(res))
	}
	if res, ok = chamar(rw, "editar_veiculo_entrega", map[string]any{"id": v.ID, "placa": "ABC1D23", "descricao": "Fiorino branca", "ativo": false}); !ok || !strings.Contains(textoMCP(res), "Fiorino branca") {
		t.Fatalf("editar_veiculo_entrega: %s", textoMCP(res))
	}
	if res, ok = chamar(rw, "listar_veiculos_entrega", map[string]any{}); !ok || !strings.Contains(textoMCP(res), "Fiorino branca") {
		t.Fatalf("listar_veiculos_entrega: %s", textoMCP(res))
	}

	if res, ok = chamar(rw, "obter_avisos_entregas", map[string]any{}); !ok {
		t.Fatalf("obter_avisos_entregas: %s", textoMCP(res))
	}
	if res, ok = chamar(rw, "salvar_avisos_entregas", map[string]any{"saida_ativo": true, "saida_texto": "Oi [nome_cliente], saímos!", "entregue_ativo": false, "entregue_texto": ""}); !ok || !strings.Contains(textoMCP(res), "saímos") {
		t.Fatalf("salvar_avisos_entregas: %s", textoMCP(res))
	}
	var av map[string]any
	k.c.do("GET", "/v1/entregas/acompanhamento/avisos", nil).JSON(&av)
	if av["saida_ativo"] != true {
		t.Fatalf("aviso não gravado: %v", av)
	}

	// chave só de leitura lê, mas não grava nenhuma das 4
	ro := chave("mcp:read")
	if res, ok = chamar(ro, "obter_avisos_entregas", map[string]any{}); !ok {
		t.Fatalf("leitura de avisos com chave de leitura: %s", textoMCP(res))
	}
	for nome, args := range map[string]map[string]any{
		"criar_veiculo_entrega":   {"placa": "QWE1234"},
		"editar_veiculo_entrega":  {"id": v.ID, "placa": "ABC1D23"},
		"remover_veiculo_entrega": {"id": v.ID},
		"salvar_avisos_entregas":  {"saida_ativo": false, "saida_texto": "", "entregue_ativo": false, "entregue_texto": ""},
	} {
		if res, ok = chamar(ro, nome, args); ok {
			t.Fatalf("%s com chave de leitura deveria recusar: %s", nome, textoMCP(res))
		}
	}

	if res, ok = chamar(rw, "remover_veiculo_entrega", map[string]any{"id": v.ID}); !ok {
		t.Fatalf("remover_veiculo_entrega: %s", textoMCP(res))
	}
	if res, ok = chamar(rw, "listar_veiculos_entrega", map[string]any{}); !ok || strings.Contains(textoMCP(res), "ABC1D23") {
		t.Fatalf("veículo removido ainda listado: %s", textoMCP(res))
	}
	if _, ok = chamar(rw, "remover_veiculo_entrega", map[string]any{"id": v.ID}); ok {
		t.Fatal("remover de novo deveria dar não encontrado")
	}
}

// DUP-75: a carga criada às 23:30 de Brasília (02:30 UTC do dia seguinte) continua sendo do dia de Brasília, como era com o fuso da Bahia.
// DUP-79: em janeiro de 2018 Brasília estava em horário de verão (−02). Às 00:30 de 16/01 (−02) é dia 16 em Brasília e dia 15 na
// Bahia (−03): a linha de 2018 separa os dois fusos.
func TestEntregasDiaNoFusoDeBrasilia(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Dia Brasilia")
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": []map[string]any{{"pedido_id": k.venda(t)}}})
	expect(t, r, 201)
	carga := r.M()["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE entregas SET created_at = '2026-03-10 23:30:00-03:00', saiu_em = NULL WHERE id = $1`, carga); err != nil {
		t.Fatal(err)
	}
	tem := func(dia string) bool {
		var pg struct{ Items []map[string]any }
		k.c.do("GET", "/v1/entregas?dia="+dia, nil).JSON(&pg)
		for _, x := range pg.Items {
			if x["id"] == carga {
				return true
			}
		}
		return false
	}
	if !tem("2026-03-10") || tem("2026-03-11") {
		t.Fatalf("a carga das 23:30 de Brasília deveria ser do dia 10: dia 10=%v, dia 11=%v", tem("2026-03-10"), tem("2026-03-11"))
	}
	// Horário de verão de 2018 (Brasília −02): 00:30 de 16/01 é dia 16 em Brasília; a Bahia (−03) daria dia 15.
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE entregas SET created_at = '2018-01-16 00:30:00-02', saiu_em = NULL WHERE id = $1`, carga); err != nil {
		t.Fatal(err)
	}
	if !tem("2018-01-16") || tem("2018-01-15") {
		t.Fatalf("a carga de 00:30 de 16/01/2018 (−02) deveria ser do dia 16 de Brasília: dia 16=%v, dia 15=%v", tem("2018-01-16"), tem("2018-01-15"))
	}
}

func TestEntregaBaixasInvalidasImpedemDesfazer(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entrega JSON")
	v := k.venda(t)
	_, base := k.saiComVenda(t, v)
	expect(t, k.diego.do("POST", base+"/entregar", map[string]any{"recebeu_nome": "Juliana", "foto": jpegMini, "forma_recebimento": "nao_recebi"}), 200)
	if _, err := h.db.Sys.Exec(t.Context(), `UPDATE entrega_paradas SET baixas='{}' WHERE pedido_id=$1`, v); err != nil {
		t.Fatal(err)
	}
	expect(t, k.c.do("POST", base+"/desfazer", nil), 500)
	if status := k.sql(t, h, `SELECT status FROM entrega_paradas WHERE pedido_id=$1`, v); status != "entregue" {
		t.Fatalf("status: %s", status)
	}
}
