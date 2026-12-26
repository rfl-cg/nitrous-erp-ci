package app_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
)

// OE-32: reserva de estoque por loja (desligada por padrão). Disponível = saldo − reservas.

type cenarioReserva struct {
	x cenarioVenda
	c *client
	h *harness
}

func novoCenarioReserva(t *testing.T, h *harness, nome string) cenarioReserva {
	t.Helper()
	c, _ := h.empresa(nome)
	return cenarioReserva{x: montarVendas(t, c), c: c, h: h}
}

// ligar liga (ou desliga) a reserva da loja pela configuração do Estoque.
func (r cenarioReserva) ligar(t *testing.T, ligada bool) {
	t.Helper()
	var cfg map[string]any
	r.c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	if ligada {
		cfg["reserva_lojas"] = []string{r.x.b.loja}
	} else {
		delete(cfg, "reserva_lojas")
	}
	expect(t, r.c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
}

func (r cenarioReserva) orcamento(t *testing.T, item, qtd string, extra map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{"cliente_id": r.x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": item, "quantidade": qtd}}}
	for k, v := range extra {
		body[k] = v
	}
	rs := r.c.do("POST", "/v1/orcamentos", body)
	expect(t, rs, 201)
	return rs.M()
}

func (r cenarioReserva) situacao(t *testing.T, etapa, id, sit string) map[string]any {
	t.Helper()
	rs := r.c.do("PUT", "/v1/"+etapa+"/"+id+"/situacao", map[string]any{"situacao_id": sit})
	expect(t, rs, 200)
	return rs.M()
}

func (r cenarioReserva) reservado(t *testing.T, item string) string {
	t.Helper()
	var s string
	if err := r.h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(sum(quantidade), 0)::text FROM estoque_reservas WHERE item_id = $1`, item).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return decimal.RequireFromString(s).String()
}

// disponivel lê o que a linha do pedido mostra: saldo, reservado e disponível.
func (r cenarioReserva) disponivel(t *testing.T, item string) (saldo, reservado, disp string) {
	t.Helper()
	var info map[string]any
	expect(t, r.c.do("GET", "/v1/vendas/item/"+item, nil), 200)
	r.c.do("GET", "/v1/vendas/item/"+item, nil).JSON(&info)
	d := func(k string) string { return decimal.RequireFromString(fmt.Sprint(info[k])).String() }
	return d("estoque"), d("reservado"), d("disponivel")
}

func (r cenarioReserva) historico(t *testing.T, item string) int {
	t.Helper()
	var n int
	if err := r.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM estoque_reservas_historico WHERE item_id = $1`, item).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Com a opção desligada nada muda em lugar nenhum: nenhuma linha de reserva, disponível igual ao saldo.
func TestReservaDesligadaNaoMudaNada(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Reserva Desligada")
	o := r.orcamento(t, r.x.arroz, "3", nil)
	r.situacao(t, "orcamentos", o["id"].(string), r.x.sitOrc["Concretizado"])
	if n := r.reservado(t, r.x.arroz); n != "0" {
		t.Fatalf("sem a opção não há reserva: %s", n)
	}
	if r.historico(t, r.x.arroz) != 0 {
		t.Fatal("sem a opção o livro fica vazio")
	}
	// sem nenhuma loja reservando, reservado e disponível nem aparecem (API, lista, ficha, relatório)
	var info map[string]any
	r.c.do("GET", "/v1/vendas/item/"+r.x.arroz, nil).JSON(&info)
	if _, ok := info["disponivel"]; ok || info["reservado"] != nil || info["estoque"] != "8.000" {
		t.Fatalf("a linha do pedido não muda com a opção desligada: %v", info)
	}
	var lista struct {
		Itens []map[string]any `json:"items"`
	}
	r.c.do("GET", "/v1/produtos?q=Arroz", nil).JSON(&lista)
	if _, ok := lista.Itens[0]["disponivel"]; ok {
		t.Fatalf("a lista não mostra disponível: %v", lista.Itens[0])
	}
	var ficha map[string]any
	r.c.do("GET", "/v1/produtos/"+r.x.arroz, nil).JSON(&ficha)
	if _, ok := ficha["lojas"].([]any)[0].(map[string]any)["disponivel"]; ok {
		t.Fatalf("a ficha não mostra disponível: %v", ficha["lojas"])
	}
	expect(t, r.c.do("GET", "/v1/relatorios/estoque?loja_id="+r.x.b.loja+"&colunas=nome,disponivel", nil), 422)
	var cfg map[string]any
	r.c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	if _, ok := cfg["reserva_lojas"]; ok {
		t.Fatalf("a opção vem desligada: %v", cfg["reserva_lojas"])
	}
	// a venda em aberto também não reserva
	rs := r.c.do("POST", "/v1/orcamentos/"+o["id"].(string)+"/gerar-venda", map[string]any{"situacao_id": r.x.sitVen["Em aberto"]})
	expect(t, rs, 200)
	if n := r.reservado(t, r.x.arroz); n != "0" {
		t.Fatalf("venda sem a opção: %s", n)
	}
	if rs.M()["aviso_reserva"] != nil {
		t.Fatalf("sem a opção não há aviso: %v", rs.M()["aviso_reserva"])
	}
}

// O ciclo inteiro: reserva ao aprovar, ajusta ao editar, segue na venda em aberto, solta na baixa.
func TestReservaCicloOrcamentoVenda(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Reserva Ciclo")
	r.ligar(t, true)
	id := ""
	o := r.orcamento(t, r.x.arroz, "2", nil)
	id = o["id"].(string)
	if r.reservado(t, r.x.arroz) != "0" {
		t.Fatal("orçamento em aberto (não aprovado) não reserva")
	}
	// aprovado: reserva 2; o saldo NÃO muda
	r.situacao(t, "orcamentos", id, r.x.sitOrc["Concretizado"])
	if s, rs, d := r.disponivel(t, r.x.arroz); s != "8" || rs != "2" || d != "6" {
		t.Fatalf("aprovado reserva 2: saldo %s reservado %s disponível %s", s, rs, d)
	}
	if saldo(t, r.c, r.x.b.loja, r.x.arroz) != "8" {
		t.Fatal("reservar não é movimento: o saldo continua 8")
	}
	// editar quantidade ajusta a reserva
	var cur map[string]any
	r.c.do("GET", "/v1/orcamentos/"+id, nil).JSON(&cur)
	rs := r.c.do("PUT", "/v1/orcamentos/"+id, map[string]any{"cliente_id": r.x.cliente, "data": "2026-11-08", "versao": cur["atualizado_em"],
		"itens": []map[string]any{{"item_id": r.x.arroz, "quantidade": "5"}}})
	expect(t, rs, 200)
	if r.reservado(t, r.x.arroz) != "5" {
		t.Fatalf("editar ajusta a reserva: %s", r.reservado(t, r.x.arroz))
	}
	// produto trocado: a reserva do antigo some e a do novo nasce
	r.c.do("GET", "/v1/orcamentos/"+id, nil).JSON(&cur)
	expect(t, r.c.do("PUT", "/v1/orcamentos/"+id, map[string]any{"cliente_id": r.x.cliente, "data": "2026-11-08", "versao": cur["atualizado_em"],
		"itens": []map[string]any{{"item_id": r.x.limao, "quantidade": "1"}}}), 200)
	if r.reservado(t, r.x.arroz) != "0" || r.reservado(t, r.x.limao) != "1" {
		t.Fatalf("trocar o produto move a reserva: %s %s", r.reservado(t, r.x.arroz), r.reservado(t, r.x.limao))
	}
	// gerar a venda numa situação que não baixa mantém a reserva (venda ainda sem baixa)
	rs = r.c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{"situacao_id": r.x.sitVen["Em aberto"]})
	expect(t, rs, 200)
	if r.reservado(t, r.x.limao) != "1" {
		t.Fatalf("venda em aberto reserva: %s", r.reservado(t, r.x.limao))
	}
	// a baixa (Concretizada) solta a reserva e o saldo cai pelo movimento
	r.situacao(t, "vendas", id, r.x.sitVen["Concretizada"])
	if r.reservado(t, r.x.limao) != "0" {
		t.Fatalf("a baixa solta a reserva: %s", r.reservado(t, r.x.limao))
	}
	// limão é variação (GET /v1/produtos/{id} só devolve o pai): o saldo vem da ficha de venda do item
	if s, _, _ := r.disponivel(t, r.x.limao); s != "3" {
		t.Fatalf("a baixa mexeu no saldo pelo movimento: %s", s)
	}
	if s, rs, d := r.disponivel(t, r.x.limao); s != "3" || rs != "0" || d != "3" {
		t.Fatalf("depois da baixa: %s %s %s", s, rs, d)
	}
	// o livro guarda cada passo com o motivo
	var motivos []string
	rows, err := h.db.Sys.Query(context.Background(), `SELECT motivo FROM estoque_reservas_historico WHERE item_id = $1 ORDER BY created_at, id`, r.x.limao)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var m string
		rows.Scan(&m)
		motivos = append(motivos, m)
	}
	rows.Close()
	if len(motivos) < 2 || motivos[len(motivos)-1] != "baixa" {
		t.Fatalf("livro: %v", motivos)
	}
	// estornar a baixa (voltar a «Em aberto») reserva de novo
	r.situacao(t, "vendas", id, r.x.sitVen["Em aberto"])
	if r.reservado(t, r.x.limao) != "1" {
		t.Fatalf("venda de volta a em aberto reserva: %s", r.reservado(t, r.x.limao))
	}
	// cancelar solta
	r.situacao(t, "vendas", id, r.x.sitVen["Cancelada"])
	if r.reservado(t, r.x.limao) != "0" {
		t.Fatalf("cancelada solta: %s", r.reservado(t, r.x.limao))
	}
}

func TestReservaLiberaNaPerdaCancelamentoVencimentoEExclusao(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Reserva Libera")
	r.ligar(t, true)
	aprovado := func(qtd string, extra map[string]any) string {
		o := r.orcamento(t, r.x.arroz, qtd, extra)
		r.situacao(t, "orcamentos", o["id"].(string), r.x.sitOrc["Concretizado"])
		return o["id"].(string)
	}
	// perdido (motivo de perda): solta; tirar o motivo reserva de novo
	var motivo map[string]any
	rm := r.c.do("POST", "/v1/motivos-perda", map[string]any{"nome": "Preço"})
	expect(t, rm, 201)
	motivo = rm.M()
	id := aprovado("2", nil)
	if r.reservado(t, r.x.arroz) != "2" {
		t.Fatal("aprovado reserva")
	}
	expect(t, r.c.do("PUT", "/v1/orcamentos/"+id+"/motivo-perda", map[string]any{"motivo_id": motivo["id"]}), 200)
	if r.reservado(t, r.x.arroz) != "0" {
		t.Fatalf("perdido solta: %s", r.reservado(t, r.x.arroz))
	}
	expect(t, r.c.do("PUT", "/v1/orcamentos/"+id+"/motivo-perda", map[string]any{}), 200)
	if r.reservado(t, r.x.arroz) != "2" {
		t.Fatalf("sem o motivo volta a reservar: %s", r.reservado(t, r.x.arroz))
	}
	// cancelado (situação que não reserva): solta
	r.situacao(t, "orcamentos", id, r.x.sitOrc["Cancelado"])
	if r.reservado(t, r.x.arroz) != "0" {
		t.Fatalf("cancelado solta: %s", r.reservado(t, r.x.arroz))
	}
	// vencido: a reserva deixa de valer (o disponível volta ao saldo) mesmo sem ninguém mexer no documento
	velho := aprovado("4", map[string]any{"data": "2020-01-01", "validade_ate": "2020-01-10"})
	// a linha vencida fica na tabela até a varredura diária soltá-la (TestReservaVarreduraDiariaSoltaOsVencidos); o que vale é
	// que ela não conta no reservado (SQLReservado) nem no disponível, conferidos abaixo
	if _, rs, d := r.disponivel(t, r.x.arroz); rs != "0" || d != "8" {
		t.Fatalf("vencido não reduz o disponível: %s %s", rs, d)
	}
	_ = velho
	// excluído solta
	id = aprovado("3", nil)
	if s, rs, d := r.disponivel(t, r.x.arroz); s != "8" || rs != "3" || d != "5" {
		t.Fatalf("antes de excluir: %s %s %s", s, rs, d)
	}
	expect(t, r.c.do("POST", "/v1/orcamentos/excluir", map[string]any{"ids": []string{id}}), 200)
	// só sobra a linha vencida do orçamento «velho» (a varredura a solta); a do excluído saiu: o reservado vivo é 0
	if _, rs, d := r.disponivel(t, r.x.arroz); rs != "0" || d != "8" {
		t.Fatalf("excluído solta: reservado %s disponível %s", rs, d)
	}
	if n := r.reservado(t, r.x.arroz); n != "4" {
		t.Fatalf("só a linha vencida (4) deveria sobrar na tabela: %s", n)
	}
}

// Reservar além do saldo é permitido, com aviso; nunca bloqueia.
func TestReservaAlemDoSaldoAvisaENaoBloqueia(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Reserva Alem")
	r.ligar(t, true)
	o := r.orcamento(t, r.x.arroz, "20", nil)
	rs := r.c.do("PUT", "/v1/orcamentos/"+o["id"].(string)+"/situacao", map[string]any{"situacao_id": r.x.sitOrc["Concretizado"]})
	expect(t, rs, 200)
	if rs.M()["aviso_reserva"] == nil {
		t.Fatalf("reserva além do saldo avisa: %s", rs.Body)
	}
	if s, rv, d := r.disponivel(t, r.x.arroz); s != "8" || rv != "20" || d != "-12" {
		t.Fatalf("disponível negativo é mostrado: %s %s %s", s, rv, d)
	}
}

// Ligar a opção reserva o que já está aprovado; desligar solta tudo.
func TestReservaLigarEDesligarReavaliaDocumentos(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Reserva Liga")
	o := r.orcamento(t, r.x.arroz, "2", nil)
	r.situacao(t, "orcamentos", o["id"].(string), r.x.sitOrc["Concretizado"])
	v := r.orcamento(t, r.x.copo, "3", nil)
	expect(t, r.c.do("POST", "/v1/orcamentos/"+v["id"].(string)+"/gerar-venda", map[string]any{"situacao_id": r.x.sitVen["Em aberto"]}), 200)
	if r.reservado(t, r.x.arroz) != "0" || r.reservado(t, r.x.copo) != "0" {
		t.Fatal("desligada: nada reservado")
	}
	r.ligar(t, true)
	if r.reservado(t, r.x.arroz) != "2" || r.reservado(t, r.x.copo) != "3" {
		t.Fatalf("ligar reserva o que já está aprovado/em aberto: %s %s", r.reservado(t, r.x.arroz), r.reservado(t, r.x.copo))
	}
	r.ligar(t, false)
	if r.reservado(t, r.x.arroz) != "0" || r.reservado(t, r.x.copo) != "0" {
		t.Fatal("desligar solta tudo")
	}
	if r.historico(t, r.x.arroz) != 2 { // +2 e −2
		t.Fatalf("o livro tem a entrada e a saída: %d", r.historico(t, r.x.arroz))
	}
}

// O kit reserva os componentes (a mesma regra da baixa); produto que não movimenta estoque não reserva.
func TestReservaKitReservaOsComponentes(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Reserva Kit")
	r.ligar(t, true)
	o := r.orcamento(t, r.x.kit, "2", nil)
	r.situacao(t, "orcamentos", o["id"].(string), r.x.sitOrc["Concretizado"])
	if r.reservado(t, r.x.copo) != "24" || r.reservado(t, r.x.kit) != "0" {
		t.Fatalf("kit reserva 12 copos por kit: copo %s kit %s", r.reservado(t, r.x.copo), r.reservado(t, r.x.kit))
	}
	o2 := r.orcamento(t, r.x.servico, "1", nil)
	r.situacao(t, "orcamentos", o2["id"].(string), r.x.sitOrc["Concretizado"])
	if r.reservado(t, r.x.servico) != "0" {
		t.Fatal("serviço não reserva")
	}
}

// Reservas simultâneas do mesmo produto não se perdem (nem travam uma à outra ou o movimento).
func TestReservaConcorrenciaConsistente(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Reserva Concorrencia")
	r.ligar(t, true)
	const n = 8
	ids := make([]string, n)
	for i := range ids {
		ids[i] = r.orcamento(t, r.x.arroz, "1", nil)["id"].(string)
	}
	var wg sync.WaitGroup
	erros := make(chan string, n+4)
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rs := r.c.do("PUT", "/v1/orcamentos/"+id+"/situacao", map[string]any{"situacao_id": r.x.sitOrc["Concretizado"]})
			if rs.Status != 200 {
				erros <- fmt.Sprintf("%d %s", rs.Status, rs.Body)
			}
		}()
	}
	// um ajuste de estoque (movimento) no meio da disputa
	wg.Add(1)
	go func() {
		defer wg.Done()
		rs := r.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": r.x.arroz, "quantidade": "2"}}})
		if rs.Status != 201 {
			erros <- fmt.Sprintf("ajuste %d %s", rs.Status, rs.Body)
		}
	}()
	wg.Wait()
	close(erros)
	for e := range erros {
		t.Fatal(e)
	}
	if r.reservado(t, r.x.arroz) != "8" {
		t.Fatalf("as 8 reservas somam 8: %s", r.reservado(t, r.x.arroz))
	}
	if r.historico(t, r.x.arroz) != n {
		t.Fatalf("uma linha de livro por reserva: %d", r.historico(t, r.x.arroz))
	}
	if s, rv, d := r.disponivel(t, r.x.arroz); s != "10" || rv != "8" || d != "2" {
		t.Fatalf("saldo 8+2, reservado 8: %s %s %s", s, rv, d)
	}
	// soltar todas de uma vez também fecha em zero
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.c.do("PUT", "/v1/orcamentos/"+id+"/situacao", map[string]any{"situacao_id": r.x.sitOrc["Cancelado"]})
		}()
	}
	wg.Wait()
	if r.reservado(t, r.x.arroz) != "0" {
		t.Fatalf("soltas: %s", r.reservado(t, r.x.arroz))
	}
}

// A lista de produtos, a ficha e o relatório de posição mostram o disponível.
func TestReservaDisponivelNaListaFichaERelatorio(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Reserva Telas")
	r.ligar(t, true)
	o := r.orcamento(t, r.x.arroz, "3", nil)
	r.situacao(t, "orcamentos", o["id"].(string), r.x.sitOrc["Concretizado"])

	var lista struct {
		Itens []map[string]any `json:"items"`
	}
	r.c.do("GET", "/v1/produtos?q=Arroz", nil).JSON(&lista)
	if len(lista.Itens) != 1 || lista.Itens[0]["estoque"] != "8.000" && lista.Itens[0]["estoque"] != "8" || fmt.Sprint(lista.Itens[0]["reservado"]) == "0" {
		t.Fatalf("lista: %v", lista.Itens)
	}
	if d := decimal.RequireFromString(fmt.Sprint(lista.Itens[0]["disponivel"])); d.String() != "5" {
		t.Fatalf("disponível na lista: %v", lista.Itens[0]["disponivel"])
	}
	var ficha map[string]any
	r.c.do("GET", "/v1/produtos/"+r.x.arroz, nil).JSON(&ficha)
	lj := ficha["lojas"].([]any)[0].(map[string]any)
	if d := decimal.RequireFromString(fmt.Sprint(lj["disponivel"])); d.String() != "5" {
		t.Fatalf("disponível na ficha: %v", lj)
	}
	g := gerarRel(t, r.c, "/v1/relatorios/estoque?loja_id="+r.x.b.loja+"&colunas=nome,estoque,reservado,disponivel&nome=Arroz")
	ms := g.mapas()
	if len(ms) != 1 {
		t.Fatalf("relatório: %v", ms)
	}
	mesmoNumero(t, "reservado no relatório", ms[0]["reservado"], "3")
	mesmoNumero(t, "disponível no relatório", ms[0]["disponivel"], "5")
}

// O canal de venda recebe o disponível (saldo − reservas), não o saldo.
func TestReservaCanalRecebeODisponivel(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Reserva Canais")
	conta := a.conectar(t, "V1", "PJ")
	limparJobs(t, h)
	r := cenarioReserva{x: montarVendas(t, a.c), c: a.c, h: h}
	item := uuid.MustParse(r.x.arroz)
	a.mundo.SemearAnuncios([]conector.Anuncio{{ExtID: "A1", Titulo: "Arroz", Estado: "ativo", Preco: decimal.RequireFromString("20"), Qtd: 8}})
	semearAnuncio(t, h, a, conta, "A1", &item)

	r.ligar(t, true)
	o := r.orcamento(t, r.x.arroz, "3", nil)
	r.situacao(t, "orcamentos", o["id"].(string), r.x.sitOrc["Concretizado"])
	rodadas(t, h, 5)
	rodadasCanais(t, h, 1)
	if an, _ := a.mundo.Anuncio("A1"); an.Qtd != 5 {
		t.Fatalf("o canal recebe o disponível (8 − 3 = 5): %d", an.Qtd)
	}
	// soltar a reserva devolve o número ao saldo
	r.situacao(t, "orcamentos", o["id"].(string), r.x.sitOrc["Cancelado"])
	rodadas(t, h, 5)
	rodadasCanais(t, h, 1)
	if an, _ := a.mundo.Anuncio("A1"); an.Qtd != 8 {
		t.Fatalf("sem a reserva o canal volta a 8: %d", an.Qtd)
	}
}

func TestIsolamentoReservas(t *testing.T) {
	h := setup(t)
	a := novoCenarioReserva(t, h, "Reserva Isolada A")
	b := novoCenarioReserva(t, h, "Reserva Isolada B")
	a.ligar(t, true)
	o := a.orcamento(t, a.x.arroz, "2", nil)
	a.situacao(t, "orcamentos", o["id"].(string), a.x.sitOrc["Concretizado"])

	// B não vê nem a reserva (o disponível dele é o saldo dele) nem consegue ligar a loja de A
	if rs := b.reservado(t, b.x.arroz); rs != "0" {
		t.Fatalf("B não vê reservas de A: %s", rs)
	}
	var cfg map[string]any
	b.c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["reserva_lojas"] = []string{a.x.b.loja}
	expect(t, b.c.do("PUT", "/v1/estoque/configuracoes", cfg), 422)
	expect(t, b.c.do("GET", "/v1/vendas/item/"+a.x.arroz, nil), 404)

	// o papel da aplicação, sem empresa, não enxerga nenhuma linha das duas tabelas
	for _, tabela := range []string{"estoque_reservas", "estoque_reservas_historico"} {
		var n int
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s sem empresa: %d %v", tabela, n, err)
		}
	}
	// a FK composta barra uma reserva com o tenant de B e a loja/produto de A
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO estoque_reservas (id, tenant_id, loja_id, item_id, doc_tipo, doc_id, quantidade)
		SELECT gen_random_uuid(), (SELECT id FROM tenants WHERE nome = 'Reserva Isolada B'), $1, $2, 'pedido', gen_random_uuid(), 1`, a.x.b.loja, a.x.arroz)
	if err == nil {
		t.Fatal("a FK composta (tenant_id, item_id/loja_id) tem de recusar produto e loja de outra empresa")
	}
}

// Baixa de uma venda e reserva de um orçamento, simultâneas, com os produtos em ordem invertida: todos travam os saldos na mesma
// ordem (por produto), então nenhuma das duas espera a outra em círculo (deadlock).
func TestReservaEBaixaEmOrdemInvertidaNaoTravam(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Reserva Deadlock")
	r.ligar(t, true)
	for rodada := 0; rodada < 6; rodada++ {
		venda := r.orcamento(t, r.x.arroz, "1", map[string]any{"itens": []map[string]any{{"item_id": r.x.arroz, "quantidade": "1"}, {"item_id": r.x.limao, "quantidade": "1"}}})
		id := venda["id"].(string)
		expect(t, r.c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{"situacao_id": r.x.sitVen["Em aberto"]}), 200)
		quote := r.orcamento(t, r.x.limao, "1", map[string]any{"itens": []map[string]any{{"item_id": r.x.limao, "quantidade": "1"}, {"item_id": r.x.arroz, "quantidade": "1"}}})
		var wg sync.WaitGroup
		erros := make(chan string, 4)
		wg.Add(2)
		go func() {
			defer wg.Done()
			if rs := r.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": r.x.sitVen["Concretizada"]}); rs.Status != 200 {
				erros <- fmt.Sprintf("baixa %d %s", rs.Status, rs.Body)
			}
		}()
		go func() {
			defer wg.Done()
			if rs := r.c.do("PUT", "/v1/orcamentos/"+quote["id"].(string)+"/situacao", map[string]any{"situacao_id": r.x.sitOrc["Concretizado"]}); rs.Status != 200 {
				erros <- fmt.Sprintf("reserva %d %s", rs.Status, rs.Body)
			}
		}()
		wg.Wait()
		close(erros)
		for e := range erros {
			t.Fatal(e)
		}
	}
}

// O pedido do marketplace é venda real: reserva enquanto não baixa (situação «Em aberto») e solta quando o pagamento baixa o estoque.
func TestReservaPedidoDoMarketplaceReserva(t *testing.T) {
	x := novoCenarioPedidos(t, "Reserva Marketplace", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	cam := x.produto(t, conta, "Camiseta", "CAM-01", "10", "60", "MLB1")
	var cfg map[string]any
	x.c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["reserva_lojas"] = []string{x.loja}
	expect(t, x.c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)

	x.mundo.AdicionarPedido(pedidoML("3000001", "confirmado", "MLB1", "CAM-01", 2, "60", "0", cpfComprador)) // confirmado → «Em aberto»: não baixa
	x.importarPedidos(t, conta)
	if n := textoSQL(t, x.h, `SELECT coalesce(sum(quantidade), 0)::text FROM estoque_reservas WHERE item_id = $1`, cam); n != "2.000" {
		t.Fatalf("o pedido do canal em aberto reserva 2: %s", n)
	}
	if x.saldo(t, cam) != "10.000" {
		t.Fatalf("reservar não baixa: %s", x.saldo(t, cam))
	}
	if an, _ := x.mundo.Anuncio("MLB1"); an.Qtd != 8 {
		t.Fatalf("o canal recebe o disponível (10 − 2): %d", an.Qtd)
	}
	x.mundo.AdicionarPedido(pedidoML("3000001", "pago", "MLB1", "CAM-01", 2, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	if n := textoSQL(t, x.h, `SELECT coalesce(sum(quantidade), 0)::text FROM estoque_reservas WHERE item_id = $1`, cam); n != "0" || x.saldo(t, cam) != "8.000" {
		t.Fatalf("pago baixa e solta a reserva: reservado %s saldo %s", n, x.saldo(t, cam))
	}
}

// A varredura diária solta a reserva do orçamento vencido, grava «vencido» no livro e o disponível volta ao saldo.
func TestReservaVarreduraDiariaSoltaOsVencidos(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Reserva Varredura")
	r.ligar(t, true)
	preparaTempo(t, h)
	amanha := diaRelogio(1)
	o := r.orcamento(t, r.x.arroz, "3", map[string]any{"data": diaRelogio(0), "validade_ate": amanha})
	r.situacao(t, "orcamentos", o["id"].(string), r.x.sitOrc["Concretizado"])
	if r.reservado(t, r.x.arroz) != "3" {
		t.Fatalf("dentro da validade reserva: %s", r.reservado(t, r.x.arroz))
	}
	rodaTempo(t, h, relogioFixo(t)) // hoje: ainda vale
	if r.reservado(t, r.x.arroz) != "3" {
		t.Fatal("a varredura de hoje não solta o que vence amanhã")
	}
	novaRodada(t, h)
	rodaTempo(t, h, relogioFixo(t).AddDate(0, 0, 3)) // «daqui a três dias» (relógio falso)
	if r.reservado(t, r.x.arroz) != "0" {
		t.Fatalf("vencida é solta pela varredura: %s", r.reservado(t, r.x.arroz))
	}
	var motivo string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT motivo FROM estoque_reservas_historico WHERE item_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1`, r.x.arroz).Scan(&motivo); err != nil || motivo != "vencido" {
		t.Fatalf("o livro registra «vencido»: %q %v", motivo, err)
	}
}

// Ao entrar no lote 35: situação que cancela (OE-22b) nunca reserva, mesmo marcada para reservar; a linha opcional do orçamento
// (ORC-03) só reserva depois que o cliente a aceita no link, e solta se ele desmarcar.
func TestReservaSituacaoQueCancelaEOpcionais(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "Reserva Cancela Opcionais")
	r.ligar(t, true)

	sit := r.c.do("POST", "/v1/situacoes-pedido/orcamento", map[string]any{"nome": "Desistiu", "cor": "vermelho", "reserva_estoque": true, "cancela": true})
	expect(t, sit, 201)
	o := r.orcamento(t, r.x.arroz, "2", nil)
	r.situacao(t, "orcamentos", o["id"].(string), r.x.sitOrc["Concretizado"])
	if r.reservado(t, r.x.arroz) != "2" {
		t.Fatalf("aprovado reserva: %s", r.reservado(t, r.x.arroz))
	}
	r.situacao(t, "orcamentos", o["id"].(string), sit.M()["id"].(string))
	if r.reservado(t, r.x.arroz) != "0" {
		t.Fatalf("situação que cancela solta, mesmo marcada para reservar: %s", r.reservado(t, r.x.arroz))
	}

	rs := r.c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": r.x.cliente, "data": "2026-11-08", "itens": []map[string]any{
		{"item_id": r.x.arroz, "quantidade": "1"},
		{"item_id": r.x.limao, "quantidade": "2", "opcional": true},
	}})
	expect(t, rs, 201)
	id, tok := rs.M()["id"].(string), rs.M()["token"].(string)
	r.situacao(t, "orcamentos", id, r.x.sitOrc["Concretizado"])
	if r.reservado(t, r.x.arroz) != "1" || r.reservado(t, r.x.limao) != "0" {
		t.Fatalf("opcional pendente não reserva: arroz %s, limão %s", r.reservado(t, r.x.arroz), r.reservado(t, r.x.limao))
	}
	expect(t, opcionais(h, tok, map[string]any{"ordem": 2, "aceito": true}), 200)
	if r.reservado(t, r.x.limao) != "2" {
		t.Fatalf("opcional aceito reserva: %s", r.reservado(t, r.x.limao))
	}
	expect(t, opcionais(h, tok, map[string]any{"ordem": 2, "aceito": false}), 200)
	if r.reservado(t, r.x.limao) != "0" || r.reservado(t, r.x.arroz) != "1" {
		t.Fatalf("opcional desmarcado solta: limão %s, arroz %s", r.reservado(t, r.x.limao), r.reservado(t, r.x.arroz))
	}
}
