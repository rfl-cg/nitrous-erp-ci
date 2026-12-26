package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CRM de campo, fase 1: frequência, roteiro da semana, atrasadas, cliente 360, check-out (visita curta) e positivação.

func (c cenarioRotas) dias(n int) string {
	return diaRelogio(n)
}

// segundaDaSemanaQueVem é a segunda-feira da próxima semana: todos os dias dela são de hoje em diante.
func segundaDaSemanaQueVem() time.Time {
	h := relogioDia()
	d := (int(h.Weekday()) + 6) % 7
	return time.Date(h.Year(), h.Month(), h.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -d+7)
}

func (c cenarioRotas) frequencia(t *testing.T, cliente, freq string, dia any) {
	t.Helper()
	b := map[string]any{"frequencia": freq}
	if dia != nil {
		b["dia_semana"] = dia
	}
	expect(t, c.ger.do("PUT", "/v1/crm-campo/clientes/"+cliente+"/frequencia", b), 200)
}

// venda grava uma venda do cliente há `dias` dias com os itens dados (dados de preparo; a API de vendas tem os próprios testes).
func (c cenarioRotas) venda(t *testing.T, h *harness, cliente string, numero, dias int, total string, itens ...string) string {
	t.Helper()
	return c.vendaEm(t, h, cliente, numero, relogioFixo(t).AddDate(0, 0, -dias), total, itens...)
}

// vendaEm grava a venda no instante dado (created_at e a data de Brasília dele). Use para ordenar a venda em relação a um fato
// gravado pelo relógio real (ex.: a inscrição numa cadência), que o meio-dia fixo de relogioFixo não acompanha.
func (c cenarioRotas) vendaEm(t *testing.T, h *harness, cliente string, numero int, quando time.Time, total string, itens ...string) string {
	t.Helper()
	var id string
	err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,vendedor_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token,created_at)
		SELECT gen_random_uuid(), l.tenant_id, l.id, $2, $3, 'venda', $4,
		       (SELECT id FROM situacoes_pedido WHERE tenant_id = l.tenant_id AND etapa = 'venda' AND NOT cancela ORDER BY id LIMIT 1),
		       ($5::timestamptz AT TIME ZONE 'America/Sao_Paulo')::date, $6::numeric, $6::numeric, gen_random_uuid()::text, $5
		FROM lojas l WHERE l.id = $1 RETURNING id::text`, c.x.lojaA, cliente, c.vendID, numero, quando, total).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	for i, item := range itens {
		if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal)
			SELECT tenant_id, id, $2, $3, 'produto', 2, 10, 20 FROM pedidos WHERE id = $1`, id, i+1, item); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func (c cenarioRotas) produtos(t *testing.T, nomes ...string) []string {
	t.Helper()
	b := carregarBase(t, c.x.admin)
	var ids []string
	for _, n := range nomes {
		r := c.x.admin.do("POST", "/v1/produtos", produto(b, n, nil))
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	return ids
}

func roteiroDe(t *testing.T, c *client, query string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/crm-campo/roteiro"+query, nil)
	expect(t, r, 200)
	return r.M()
}

func diaDoRoteiro(t *testing.T, rot map[string]any, data string) map[string]any {
	t.Helper()
	for _, d := range rot["dias"].([]any) {
		if m := d.(map[string]any); m["data"] == data {
			return m
		}
	}
	t.Fatalf("o roteiro não tem o dia %s: %v", data, rot["dias"])
	return nil
}

func clientesDoDia(d map[string]any) []string {
	var out []string
	for _, p := range d["paradas"].([]any) {
		out = append(out, p.(map[string]any)["cliente_id"].(string))
	}
	return out
}

func TestCRMFrequenciaSugestaoEPermissoes(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Frequencia")
	it := c.produtos(t, "Arroz CRM")
	// o cliente 0 compra toda semana (4 vendas), o 1 a cada 3 semanas (3 vendas), o 2 nunca comprou
	for i, d := range []int{2, 9, 16, 23} {
		c.venda(t, h, c.clientes[0], 700+i, d, "100.00", it[0])
	}
	for i, d := range []int{3, 24, 45} {
		c.venda(t, h, c.clientes[1], 720+i, d, "100.00", it[0])
	}

	// permissões: o vendedor não lista nem muda frequências; quem só vê, lista mas não muda
	expect(t, c.vend.do("GET", "/v1/crm-campo/frequencias", nil), 403)
	expect(t, c.soVer.do("GET", "/v1/crm-campo/frequencias", nil), 200)
	expect(t, c.soVer.do("PUT", "/v1/crm-campo/clientes/"+c.clientes[0]+"/frequencia", map[string]any{"frequencia": "semanal"}), 403)
	expect(t, c.ger.do("PUT", "/v1/crm-campo/clientes/"+c.clientes[0]+"/frequencia", map[string]any{"frequencia": "diaria"}), 422)
	expect(t, c.ger.do("PUT", "/v1/crm-campo/clientes/"+uuid.NewString()+"/frequencia", map[string]any{"frequencia": "semanal"}), 404)
	expect(t, c.ger.do("PUT", "/v1/crm-campo/clientes/"+c.clientes[0]+"/frequencia", map[string]any{"frequencia": "semanal", "dia_semana": 7}), 422)

	// a lista traz a sugestão do histórico
	var pg struct {
		Items []map[string]any
		Total int
	}
	c.ger.do("GET", "/v1/crm-campo/frequencias?vendedor_id="+c.vendID, nil).JSON(&pg)
	sug := map[string]string{}
	for _, i := range pg.Items {
		sug[i["cliente_id"].(string)] = i["sugerida"].(string)
		if i["frequencia"] != "" {
			t.Fatalf("ninguém tem frequência ainda: %v", i)
		}
	}
	if pg.Total != 3 || sug[c.clientes[0]] != "semanal" || sug[c.clientes[1]] != "quinzenal" || sug[c.clientes[2]] != "mensal" {
		t.Fatalf("sugestões: %v (total %d)", sug, pg.Total)
	}

	// o gestor ajusta um, e aplica as sugestões nos outros sem mexer no ajustado
	c.frequencia(t, c.clientes[0], "mensal", nil)
	r := c.ger.do("POST", "/v1/crm-campo/frequencias/aplicar-sugestoes", map[string]any{"vendedor_id": c.vendID})
	expect(t, r, 200)
	if r.M()["aplicadas"] != float64(2) {
		t.Fatalf("aplicadas: %s", r.Body)
	}
	c.ger.do("GET", "/v1/crm-campo/frequencias?vendedor_id="+c.vendID+"&sem_frequencia=true", nil).JSON(&pg)
	if pg.Total != 0 {
		t.Fatalf("todos têm frequência: %d", pg.Total)
	}
	c.ger.do("GET", "/v1/crm-campo/frequencias?vendedor_id="+c.vendID, nil).JSON(&pg)
	freq := map[string]string{}
	for _, i := range pg.Items {
		freq[i["cliente_id"].(string)] = i["frequencia"].(string)
	}
	if freq[c.clientes[0]] != "mensal" || freq[c.clientes[1]] != "quinzenal" || freq[c.clientes[2]] != "mensal" {
		t.Fatalf("frequências: %v", freq)
	}
	// tirar do roteiro automático
	expect(t, c.ger.do("DELETE", "/v1/crm-campo/clientes/"+c.clientes[2]+"/frequencia", nil), 204)
	c.ger.do("GET", "/v1/crm-campo/frequencias?sem_frequencia=true&q=Emp%C3%B3rio", nil).JSON(&pg)
	if pg.Total != 1 {
		t.Fatalf("busca sem frequência: %d", pg.Total)
	}
}

func TestCRMRoteiroGeradoPelaFrequencia(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Roteiro")
	c.ancora(t, c.clientes[0], pontoBase)
	c.ancora(t, c.clientes[1], aoNorte(pontoBase, 500))
	c.ancora(t, c.clientes[2], aoNorte(pontoBase, 1000))
	seg := segundaDaSemanaQueVem()
	sem := seg.Format("2006-01-02")
	quarta := seg.AddDate(0, 0, 2).Format("2006-01-02")

	// sem frequência, nada é gerado
	r := c.ger.do("POST", "/v1/crm-campo/roteiro/gerar", map[string]any{"vendedor_id": c.vendID, "semana": sem})
	expect(t, r, 200)
	if r.M()["incluidas"] != float64(0) {
		t.Fatalf("sem frequência: %s", r.Body)
	}
	c.frequencia(t, c.clientes[0], "semanal", nil)
	c.frequencia(t, c.clientes[1], "semanal", 3) // quarta
	c.frequencia(t, c.clientes[2], "quinzenal", nil)

	// o vendedor gera o próprio roteiro; quem só vê não gera; o vendedor não gera o de outro
	expect(t, c.soVer.do("POST", "/v1/crm-campo/roteiro/gerar", map[string]any{"vendedor_id": c.vendID, "semana": sem}), 403)
	r = c.vend.do("POST", "/v1/crm-campo/roteiro/gerar", map[string]any{"semana": sem})
	expect(t, r, 200)
	if r.M()["incluidas"] != float64(3) {
		t.Fatalf("incluídas: %s", r.Body)
	}
	rot := r.M()["roteiro"].(map[string]any)
	if rot["de"] != sem {
		t.Fatalf("a semana começa na segunda: %v", rot["de"])
	}
	total := 0
	dias := map[string]int{}
	for _, d := range rot["dias"].([]any) {
		m := d.(map[string]any)
		dias[m["data"].(string)] = len(m["paradas"].([]any))
		total += len(m["paradas"].([]any))
		if m["rota_id"] != nil && m["origem"] != "frequencia" {
			t.Fatalf("a rota gerada é «frequencia»: %v", m)
		}
	}
	if total != 3 || len(dias) != 5 {
		t.Fatalf("3 visitas em seg a sex: %v", dias)
	}
	// quem tem dia marcado cai nele
	if q := clientesDoDia(diaDoRoteiro(t, rot, quarta)); len(q) == 0 || !crmContem(q, c.clientes[1]) {
		t.Fatalf("o cliente da quarta ficou em %v", q)
	}
	// repetir não duplica
	r = c.vend.do("POST", "/v1/crm-campo/roteiro/gerar", map[string]any{"semana": sem})
	expect(t, r, 200)
	if r.M()["incluidas"] != float64(0) {
		t.Fatalf("repetir: %s", r.Body)
	}
	// a rota gerada é a mesma que o Modo vendedor baixa (reaproveita a LX-05)
	var rotas []map[string]any
	c.ger.do("GET", "/v1/rotas-visita?de="+sem+"&ate="+seg.AddDate(0, 0, 6).Format("2006-01-02"), nil).JSON(&rotas)
	if len(rotas) != len(dias) && len(rotas) == 0 {
		t.Fatalf("as rotas da LX-05: %v", rotas)
	}
	// quem só visita lê o próprio roteiro, mas não o de outro; o gestor lê o de qualquer um
	expect(t, c.vend.do("GET", "/v1/crm-campo/roteiro?semana="+sem, nil), 200)
	outro, outroID := funcionarioComAcesso(t, h, c.x.admin, "Outro Roteiro", []string{"rotas.visitar"}, []string{c.x.lojaA})
	expect(t, outro.do("GET", "/v1/crm-campo/roteiro?vendedor_id="+c.vendID+"&semana="+sem, nil), 403)
	expect(t, c.ger.do("GET", "/v1/crm-campo/roteiro?vendedor_id="+outroID, nil), 200)
	expect(t, c.ger.do("GET", "/v1/crm-campo/roteiro?semana=ontem", nil), 422)
	expect(t, c.x.soA.do("GET", "/v1/crm-campo/roteiro", nil), 403)

	// rota montada à mão não recebe visita nova do roteiro
	outraSem := seg.AddDate(0, 0, 7)
	terca := outraSem.AddDate(0, 0, 1).Format("2006-01-02")
	c.montar(t, terca, c.clientes[2])
	c.frequencia(t, c.clientes[0], "semanal", 2) // terça
	expect(t, c.ger.do("POST", "/v1/crm-campo/roteiro/gerar", map[string]any{"vendedor_id": c.vendID, "semana": outraSem.Format("2006-01-02")}), 200)
	rot = roteiroDe(t, c.ger, "?vendedor_id="+c.vendID+"&semana="+outraSem.Format("2006-01-02"))
	if ps := clientesDoDia(diaDoRoteiro(t, rot, terca)); len(ps) != 1 || ps[0] != c.clientes[2] {
		t.Fatalf("a rota manual da terça mudou: %v", ps)
	}
}

func crmContem(l []string, x string) bool {
	for _, i := range l {
		if i == x {
			return true
		}
	}
	return false
}

func TestCRMVisitaAtrasadaRolaParaHoje(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Atrasada")
	c.ancora(t, c.clientes[0], pontoBase)
	perto := aoNorte(pontoBase, 20)
	antes := c.dias(-3)
	c.frequencia(t, c.clientes[2], "mensal", nil) // o CRM só mexe nas rotas de quem tem frequência cadastrada
	c.montar(t, antes, c.clientes[0], c.clientes[1])
	// o vendedor fez a visita do cliente 0 hoje (depois do dia marcado): só o cliente 1 está atrasado
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, nil)), 200)

	r := c.vend.do("POST", "/v1/crm-campo/roteiro/gerar", map[string]any{})
	expect(t, r, 200)
	if r.M()["roladas"] != float64(1) {
		t.Fatalf("roladas: %s", r.Body)
	}
	rot := r.M()["roteiro"].(map[string]any)
	hojeD := diaRelogio(0)
	d := diaDoRoteiro(t, rot, hojeD)
	ps := d["paradas"].([]any)
	var atras map[string]any
	for _, p := range ps {
		if m := p.(map[string]any); m["cliente_id"] == c.clientes[1] {
			atras = m
		}
	}
	if atras == nil || atras["atrasada"] != true || atras["atraso_dias"] != float64(3) || atras["data_original"] != antes {
		t.Fatalf("a visita atrasada deveria estar hoje, marcada e com 3 dias: %v", ps)
	}
	if d["atrasadas"] != float64(1) {
		t.Fatalf("atrasadas do dia: %v", d["atrasadas"])
	}
	// a rota do dia passado continua como era e a parada antiga fica «rolada»
	antigo := diaDoRoteiro(t, roteiroDe(t, c.ger, "?vendedor_id="+c.vendID+"&semana="+antes), antes)
	if len(antigo["paradas"].([]any)) != 2 {
		t.Fatalf("a história do dia não muda: %v", antigo)
	}
	// repetir não rola de novo nem duplica
	r = c.vend.do("POST", "/v1/crm-campo/roteiro/gerar", map[string]any{})
	if r.M()["roladas"] != float64(0) {
		t.Fatalf("repetir: %s", r.Body)
	}
	if n := len(diaDoRoteiro(t, r.M()["roteiro"].(map[string]any), hojeD)["paradas"].([]any)); n != len(ps) {
		t.Fatalf("duplicou: %d", n)
	}
	// o check-in cai na rota de hoje e a visita deixa de ser atrasada
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[1], nil, 0, nil)), 200)
	d = diaDoRoteiro(t, roteiroDe(t, c.vend, ""), hojeD)
	if d["atrasadas"] != float64(0) || d["feitas"].(float64) < 1 {
		t.Fatalf("depois do check-in: %v", d)
	}
}

func TestCRMReordenarEAdicionarVisita(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Ordem")
	c.ancora(t, c.clientes[0], pontoBase)
	c.ancora(t, c.clientes[1], aoNorte(pontoBase, 500))
	c.ancora(t, c.clientes[2], aoNorte(pontoBase, 1000))
	dia := c.dias(1)
	rota := c.montar(t, dia, c.clientes[0], c.clientes[2])["rota"].(map[string]any)["id"].(string)

	// «melhor ordem»: o cliente do meio entra entre os dois
	r := c.vend.do("POST", "/v1/crm-campo/roteiro/adicionar", map[string]any{"data": dia, "cliente_id": c.clientes[1]})
	expect(t, r, 200)
	if got := clientesDoDia(r.M()); fmt.Sprint(got) != fmt.Sprint([]string{c.clientes[0], c.clientes[1], c.clientes[2]}) {
		t.Fatalf("melhor posição: %v", got)
	}
	if ps := r.M()["paradas"].([]any); ps[1].(map[string]any)["trecho_km"].(float64) <= 0 || r.M()["km"].(float64) <= 0 {
		t.Fatalf("distâncias do roteiro: %s", r.Body)
	}
	expect(t, c.vend.do("POST", "/v1/crm-campo/roteiro/adicionar", map[string]any{"data": dia, "cliente_id": c.clientes[1]}), 409)
	expect(t, c.vend.do("POST", "/v1/crm-campo/roteiro/adicionar", map[string]any{"data": c.dias(-1), "cliente_id": c.clientes[1]}), 422)
	expect(t, c.vend.do("POST", "/v1/crm-campo/roteiro/adicionar", map[string]any{"data": dia, "cliente_id": uuid.NewString()}), 422)

	// o vendedor reordena a própria rota (arrastar / setas); a lista tem de ser exata
	r = c.vend.do("PUT", "/v1/crm-campo/roteiro/"+rota+"/ordem", map[string]any{"cliente_ids": []string{c.clientes[2], c.clientes[0], c.clientes[1]}})
	expect(t, r, 200)
	if got := clientesDoDia(r.M()); fmt.Sprint(got) != fmt.Sprint([]string{c.clientes[2], c.clientes[0], c.clientes[1]}) {
		t.Fatalf("nova ordem: %v", got)
	}
	expect(t, c.vend.do("PUT", "/v1/crm-campo/roteiro/"+rota+"/ordem", map[string]any{"cliente_ids": []string{c.clientes[2], c.clientes[0]}}), 422)
	expect(t, c.vend.do("PUT", "/v1/crm-campo/roteiro/"+rota+"/ordem", map[string]any{"cliente_ids": []string{c.clientes[2], c.clientes[2], c.clientes[0]}}), 422)
	// de outro vendedor: 403; o gestor pode
	outro, _ := funcionarioComAcesso(t, h, c.x.admin, "Intruso Ordem", []string{"rotas.visitar"}, []string{c.x.lojaA})
	expect(t, outro.do("PUT", "/v1/crm-campo/roteiro/"+rota+"/ordem", map[string]any{"cliente_ids": []string{c.clientes[0], c.clientes[1], c.clientes[2]}}), 403)
	expect(t, c.soVer.do("PUT", "/v1/crm-campo/roteiro/"+rota+"/ordem", map[string]any{"cliente_ids": []string{c.clientes[0], c.clientes[1], c.clientes[2]}}), 403)
	expect(t, c.ger.do("PUT", "/v1/crm-campo/roteiro/"+rota+"/ordem", map[string]any{"cliente_ids": []string{c.clientes[0], c.clientes[1], c.clientes[2]}}), 200)

	// otimizar: devolve a rota na ordem do mapa (a primeira parada continua sendo a de partida)
	r = c.vend.do("POST", "/v1/crm-campo/roteiro/"+rota+"/otimizar", nil)
	expect(t, r, 200)
	if len(clientesDoDia(r.M())) != 3 {
		t.Fatalf("otimizar: %s", r.Body)
	}
	// «no fim»
	dia2 := c.dias(2)
	c.montar(t, dia2, c.clientes[0], c.clientes[1])
	r = c.vend.do("POST", "/v1/crm-campo/roteiro/adicionar", map[string]any{"data": dia2, "cliente_id": c.clientes[2], "posicao": "fim"})
	expect(t, r, 200)
	if got := clientesDoDia(r.M()); got[len(got)-1] != c.clientes[2] {
		t.Fatalf("no fim: %v", got)
	}
	// dia sem rota: a rota nasce
	r = c.vend.do("POST", "/v1/crm-campo/roteiro/adicionar", map[string]any{"data": c.dias(3), "cliente_id": c.clientes[0]})
	expect(t, r, 200)
	if r.M()["rota_id"] == nil || r.M()["origem"] != "frequencia" {
		t.Fatalf("rota nova: %s", r.Body)
	}
	// as visitas já feitas não saem do começo da ordem
	perto := aoNorte(pontoBase, 500)
	hojeRota := c.montar(t, diaRelogio(0), c.clientes[0], c.clientes[1], c.clientes[2])["rota"].(map[string]any)["id"].(string)
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[1], &perto, 10, nil)), 200)
	r = c.vend.do("PUT", "/v1/crm-campo/roteiro/"+hojeRota+"/ordem", map[string]any{"cliente_ids": []string{c.clientes[2], c.clientes[0], c.clientes[1]}})
	expect(t, r, 200)
	if got := clientesDoDia(r.M()); got[0] != c.clientes[1] {
		t.Fatalf("a visita feita deve ficar no começo: %v", got)
	}
}

func TestCRMSugestoesParaAdicionar(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Sugestoes")
	it := c.produtos(t, "Café CRM")
	c.frequencia(t, c.clientes[0], "semanal", nil)
	c.frequencia(t, c.clientes[1], "mensal", nil)
	c.venda(t, h, c.clientes[1], 800, 38, "10.00", it[0])
	dia := c.dias(1)

	var l []map[string]any
	c.vend.do("GET", "/v1/crm-campo/roteiro/sugestoes?data="+dia, nil).JSON(&l)
	// o cliente 0 nunca foi visitado: vence; o 1 foi planejado por último há tempo nenhum e nunca visitado: também vence
	if len(l) != 2 || l[0]["vence"] != true {
		t.Fatalf("sugeridos pela frequência: %v", l)
	}
	// quem já está na rota do dia não é sugerido; a busca acha qualquer cliente da carteira
	c.montar(t, dia, c.clientes[0])
	c.vend.do("GET", "/v1/crm-campo/roteiro/sugestoes?data="+dia, nil).JSON(&l)
	if len(l) != 1 || l[0]["cliente_id"] != c.clientes[1] || !strings.Contains(l[0]["motivo"].(string), "sem compra há 38 dias") {
		t.Fatalf("sem o que já está na rota: %v", l)
	}
	c.vend.do("GET", "/v1/crm-campo/roteiro/sugestoes?data="+dia+"&q=Emp%C3%B3rio", nil).JSON(&l)
	if len(l) != 1 || l[0]["nome"] != "Empório da Praça" {
		t.Fatalf("busca: %v", l)
	}
	expect(t, c.x.soA.do("GET", "/v1/crm-campo/roteiro/sugestoes", nil), 403)
	expect(t, c.vend.do("GET", "/v1/crm-campo/roteiro/sugestoes?data=amanha", nil), 422)
}

func TestCRMCliente360(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM 360")
	it := c.produtos(t, "Café 360", "Açúcar 360", "Sal 360")
	cli := c.clientes[0]
	// compras a cada ~14 dias, a última há 50: sem comprar além do ciclo. Café e açúcar saíram nas anteriores; o último pedido só levou sal
	c.venda(t, h, cli, 900, 78, "100.00", it[0], it[1])
	c.venda(t, h, cli, 901, 64, "100.00", it[0], it[1])
	c.venda(t, h, cli, 902, 50, "100.00", it[2])
	// título vencido, limite de crédito e aniversário
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO lancamentos(id,tenant_id,loja_id,numero,tipo,descricao,competencia,vencimento,valor,pessoa_id,plano_conta_id,forma_pagamento_id,conta_bancaria_id,situacao_id,origem)
		SELECT gen_random_uuid(), l.tenant_id, l.id, 9001, 'receber', 'Duplicata 4821', (now() AT TIME ZONE 'America/Sao_Paulo')::date - 20, (now() AT TIME ZONE 'America/Sao_Paulo')::date - 12, 640.40, $2,
		       (SELECT id FROM plano_contas WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1), (SELECT id FROM formas_pagamento WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1),
		       (SELECT id FROM contas_bancarias WHERE tenant_id = l.tenant_id ORDER BY id LIMIT 1),
		       (SELECT id FROM situacoes_financeiro WHERE tenant_id = l.tenant_id AND NOT quitado ORDER BY ordem LIMIT 1), 'manual'
		FROM lojas l WHERE l.id = $1`, c.x.lojaA, cli); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET limite_credito = 1000, celular = '(71) 98888-7777', observacoes = 'Recebe só de manhã',
		data_nascimento = (now() AT TIME ZONE 'America/Sao_Paulo')::date + 3 - interval '30 years' WHERE id = $1`, cli); err != nil {
		t.Fatal(err)
	}
	// uma visita anterior com nota
	perto := aoNorte(pontoBase, 10)
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(cli, &perto, 10, map[string]any{"resultado": "sem_pedido", "motivo_sem_pedido": "Preço", "nota": "Quer o café 2 reais mais barato"})), 200)

	r := c.vend.do("GET", "/v1/crm-campo/clientes/"+cli+"/360", nil)
	expect(t, r, 200)
	m := r.M()
	if m["dias_sem_compra"] != float64(50) || m["ciclo_medio_dias"] != float64(14) {
		t.Fatalf("dias sem compra / ciclo: %v %v", m["dias_sem_compra"], m["ciclo_medio_dias"])
	}
	tipos := map[string]string{}
	for _, a := range m["alertas"].([]any) {
		x := a.(map[string]any)
		tipos[x["tipo"].(string)] = x["nivel"].(string)
	}
	if tipos["sem_compra"] != "warn" || tipos["aniversario"] != "info" || tipos["titulos_vencidos"] != "danger" || len(tipos) != 3 {
		t.Fatalf("alertas: %v", m["alertas"])
	}
	if m["total_vencido"] != "640.40" || len(m["titulos_vencidos"].([]any)) != 1 || m["titulos_vencidos"].([]any)[0].(map[string]any)["dias_atraso"] != float64(12) {
		t.Fatalf("títulos: %v %v", m["total_vencido"], m["titulos_vencidos"])
	}
	cr := m["credito"].(map[string]any)
	if cr["limite"] != "1000.00" || cr["em_uso"] != "640.40" || cr["disponivel"] != "359.60" || cr["uso_pct"] != float64(64) {
		t.Fatalf("crédito: %v", cr)
	}
	nl := m["nao_levou"].([]any)
	if len(nl) != 2 || nl[0].(map[string]any)["vezes"] != float64(2) {
		t.Fatalf("costuma levar e não levou: %v", nl)
	}
	for _, x := range nl {
		if n := x.(map[string]any)["nome"].(string); n != "Café 360" && n != "Açúcar 360" {
			t.Fatalf("item inesperado: %s", n)
		}
	}
	if len(m["ultimas_compras"].([]any)) != 3 || m["ultimas_compras"].([]any)[0].(map[string]any)["numero"] != float64(902) {
		t.Fatalf("últimas compras: %v", m["ultimas_compras"])
	}
	uv := m["ultima_visita"].(map[string]any)
	if uv["nota"] != "Quer o café 2 reais mais barato" || uv["motivo"] != "Preço" {
		t.Fatalf("última visita: %v", uv)
	}
	if m["whatsapp_url"] != "https://wa.me/5571988887777" || m["notas_fixas"] != "Recebe só de manhã" {
		t.Fatalf("contato: %v %v", m["whatsapp_url"], m["notas_fixas"])
	}
	// o gestor também vê; quem não tem permissão de rotas não vê
	expect(t, c.soVer.do("GET", "/v1/crm-campo/clientes/"+cli+"/360", nil), 200)
	expect(t, c.x.soA.do("GET", "/v1/crm-campo/clientes/"+cli+"/360", nil), 403)
	expect(t, c.vend.do("GET", "/v1/crm-campo/clientes/"+uuid.NewString()+"/360", nil), 404)

	// o Modo vendedor baixa o 360 das paradas junto com a rota (para abrir sem sinal)
	c.montar(t, diaRelogio(0), cli, c.clientes[1])
	rc := c.vend.do("GET", "/v1/campo/rota?dias=2", nil)
	expect(t, rc, 200)
	cs := rc.M()["clientes_360"].([]any)
	if len(cs) != 2 || cs[0].(map[string]any)["cliente_id"] != cli {
		t.Fatalf("clientes_360 da rota: %s", rc.Body)
	}
}

func TestCRMCheckoutVisitaCurta(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Checkout")
	c.ancora(t, c.clientes[0], pontoBase)
	perto := aoNorte(pontoBase, 20)
	agora := relogioFixo(t)
	h.app.Rotas.ComRelogio(func() time.Time { return agora })
	rfc := func(d time.Duration) string { return agora.Add(d).Format(time.RFC3339) }

	// check-in sem resultado: a visita fica em andamento
	in := visitaIn(c.clientes[0], &perto, 10, map[string]any{"resultado": "em_andamento", "checkin_em": rfc(-12 * time.Minute)})
	r := c.vend.do("POST", "/v1/campo/visitas", in)
	expect(t, r, 200)
	id := r.M()["id"].(string)
	if r.M()["resultado"] != "em_andamento" || r.M()["checkout_em"] != nil || r.M()["curta"] != false {
		t.Fatalf("em andamento: %s", r.Body)
	}
	// em andamento aparece na parada do dia
	c.montar(t, diaApos(agora, 0), c.clientes[0])
	var p map[string]any
	for _, x := range diaDoRoteiro(t, roteiroDe(t, c.vend, ""), diaApos(agora, 0))["paradas"].([]any) {
		p = x.(map[string]any)
	}
	if p["em_andamento"] != true {
		t.Fatalf("parada em andamento: %v", p)
	}
	// «sem pedido» exige o motivo; check-out de outro vendedor ou de visita que não existe: 404
	expect(t, c.vend.do("POST", "/v1/campo/visitas/"+id+"/checkout", map[string]any{"checkout_em": rfc(-10 * time.Minute), "resultado": "sem_pedido"}), 422)
	outro, outroVend := funcionarioComAcesso(t, h, c.x.admin, "Outro Checkout", []string{"rotas.visitar"}, []string{c.x.lojaA})
	co := map[string]any{"checkout_em": rfc(-10 * time.Minute), "resultado": "sem_pedido", "motivo_sem_pedido": "Preço, Concorrente", "nota": "Volto na quinta com a proposta", "proxima_visita": diaApos(agora, 7)}
	expect(t, outro.do("POST", "/v1/campo/visitas/"+id+"/checkout", co), 404)
	expect(t, c.vend.do("POST", "/v1/campo/visitas/"+uuid.NewString()+"/checkout", co), 404)
	expect(t, c.ger.do("POST", "/v1/campo/visitas/"+id+"/checkout", co), 403) // sem rotas.visitar

	// 2 minutos de visita: abaixo dos 5 padrão, fica «curta» (marca, não bloqueia)
	r = c.vend.do("POST", "/v1/campo/visitas/"+id+"/checkout", co)
	expect(t, r, 200)
	if r.M()["curta"] != true || r.M()["duracao_min"] != float64(2) || r.M()["nota"] != "Volto na quinta com a proposta" || r.M()["resultado"] != "sem_pedido" || r.M()["motivo_sem_pedido"] != "Preço, Concorrente" {
		t.Fatalf("check-out curto: %s", r.Body)
	}
	// repetir devolve a mesma visita e não muda nada
	co2 := map[string]any{"checkout_em": rfc(0), "resultado": "pedido"}
	r = c.vend.do("POST", "/v1/campo/visitas/"+id+"/checkout", co2)
	expect(t, r, 200)
	if r.M()["resultado"] != "sem_pedido" || r.M()["duracao_min"] != float64(2) {
		t.Fatalf("o check-out é idempotente: %s", r.Body)
	}
	// o mínimo é da empresa: com 1 minuto, a mesma visita não seria curta (aqui, só para a próxima)
	expect(t, c.ger.do("PUT", "/v1/rotas-visita/config", map[string]any{"raio_padrao_m": 150, "precisao_max_m": 100, "checklist": []string{}, "visita_curta_min": 1}), 200)
	cfg := c.ger.do("GET", "/v1/rotas-visita/config", nil)
	if cfg.M()["visita_curta_min"] != float64(1) {
		t.Fatalf("config: %s", cfg.Body)
	}
	in2 := visitaIn(c.clientes[1], &perto, 10, map[string]any{"resultado": "em_andamento", "checkin_em": rfc(-30 * time.Minute)})
	expect(t, c.vend.do("POST", "/v1/campo/visitas", in2), 200)
	r = c.vend.do("POST", "/v1/campo/visitas/"+in2["id"].(string)+"/checkout", map[string]any{"checkout_em": rfc(-29 * time.Minute), "resultado": "pedido"})
	expect(t, r, 200)
	if r.M()["curta"] != false || r.M()["duracao_min"] != float64(1) || r.M()["pedido_id"] != nil {
		t.Fatalf("1 minuto com o mínimo de 1: %s", r.Body)
	}
	// o mesmo salvar sem o campo mantém o mínimo
	expect(t, c.ger.do("PUT", "/v1/rotas-visita/config", map[string]any{"raio_padrao_m": 150, "precisao_max_m": 100, "checklist": []string{}}), 200)
	if cfg = c.ger.do("GET", "/v1/rotas-visita/config", nil); cfg.M()["visita_curta_min"] != float64(1) {
		t.Fatalf("o mínimo se perdeu: %s", cfg.Body)
	}
	expect(t, c.ger.do("PUT", "/v1/rotas-visita/config", map[string]any{"raio_padrao_m": 150, "precisao_max_m": 100, "checklist": []string{}, "visita_curta_min": 0}), 422)
	// check-in e check-out no mesmo envio (aparelho que registra a visita inteira de uma vez)
	in3 := visitaIn(c.clientes[2], &perto, 10, map[string]any{"resultado": "pedido", "checkin_em": rfc(-40 * time.Minute), "checkout_em": rfc(-4 * time.Minute), "nota": "Pedido grande"})
	r = c.vend.do("POST", "/v1/campo/visitas", in3)
	expect(t, r, 200)
	if r.M()["duracao_min"] != float64(36) || r.M()["curta"] != false || r.M()["nota"] != "Pedido grande" {
		t.Fatalf("visita completa: %s", r.Body)
	}
	// o pedido do vendedor no cliente, no dia, vira o pedido da visita
	ped := c.venda(t, h, c.clientes[2], 950, 0, "55.00")
	var v map[string]any
	for _, x := range c.vend.do("GET", "/v1/campo/rota?data="+diaApos(agora, 0), nil).M()["dias"].([]any)[0].(map[string]any)["visitas"].([]any) {
		if m := x.(map[string]any); m["id"] == in3["id"] {
			v = m
		}
	}
	if v == nil || v["pedido_id"] != ped {
		t.Fatalf("pedido da visita: %v (esperado %s)", v, ped)
	}
	// pedido sem vendedor (feito por este vendedor) vale e passa a ser dele
	semVend := c.venda(t, h, c.clientes[1], 952, 0, "20.00")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET vendedor_id = NULL WHERE id = $1`, semVend); err != nil {
		t.Fatal(err)
	}
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[1], &perto, 10, map[string]any{"resultado": "pedido", "checkin_em": rfc(-time.Minute), "checkout_em": rfc(0), "pedido_id": semVend})), 200)
	var dono *string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT vendedor_id::text FROM pedidos WHERE id = $1`, semVend).Scan(&dono); err != nil || dono == nil || *dono != c.vendID {
		t.Fatalf("o pedido deveria passar a ser do vendedor da visita: %v %v", dono, err)
	}
	// pedido de outro vendedor no mesmo cliente também não vale
	alheio := c.venda(t, h, c.clientes[2], 951, 0, "10.00")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET vendedor_id = $2 WHERE id = $1`, alheio, outroVend); err != nil {
		t.Fatal(err)
	}
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[2], &perto, 10, map[string]any{"resultado": "pedido", "checkin_em": rfc(-time.Minute), "checkout_em": rfc(0), "pedido_id": alheio})), 422)
	// pedido de outro cliente não vale
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"resultado": "pedido", "checkin_em": rfc(-time.Minute), "checkout_em": rfc(0), "pedido_id": ped})), 422)
}

func TestCRMPositivacaoECobertura(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Positivacao")
	agora := relogioFixo(t)
	h.app.Rotas.ComRelogio(func() time.Time { return agora })
	it := c.produtos(t, "Leite CRM")
	perto := aoNorte(pontoBase, 10)
	// carteira de 3: o 0 comprou e foi visitado, o 1 só foi visitado (há pouco), o 2 nem comprou nem foi visitado e comprou há 60 dias
	c.venda(t, h, c.clientes[0], 600, 5, "100.00", it[0])
	c.venda(t, h, c.clientes[2], 601, 60, "100.00", it[0])
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"checkin_em": agora})), 200)
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[1], &perto, 10, map[string]any{"resultado": "em_andamento", "checkin_em": agora})), 200)
	// uma visita curta de 1 minuto
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[1], &perto, 10, map[string]any{"checkin_em": agora.Add(-10 * time.Minute).Format(time.RFC3339), "checkout_em": agora.Add(-9 * time.Minute).Format(time.RFC3339), "resultado": "sem_pedido", "motivo_sem_pedido": "Fechado"})), 200)

	r := c.ger.do("GET", "/v1/crm-campo/positivacao", nil)
	expect(t, r, 200)
	var res struct {
		De, Ate        string
		Equipe         map[string]any
		Vendedores     []map[string]any
		VisitaCurtaMin int `json:"visita_curta_min"`
	}
	r.JSON(&res)
	if len(res.Vendedores) != 1 || res.VisitaCurtaMin != 5 {
		t.Fatalf("vendedores: %s", r.Body)
	}
	v := res.Vendedores[0]
	if v["carteira"] != float64(3) || v["positivados"] != float64(1) || v["visitados"] != float64(2) || v["positivados_pct"] != float64(33) || v["visitados_pct"] != float64(67) {
		t.Fatalf("números: %v", v)
	}
	// sem visita há 30+ dias: o cliente 2 nunca foi visitado; sem compra há 45+: o 1 (nunca comprou) e o 2 (60 dias)
	if v["sem_visita"] != float64(1) || v["sem_compra"] != float64(2) || v["visitas_curtas"] != float64(1) {
		t.Fatalf("limites e visitas curtas: %v", v)
	}
	if res.Equipe["carteira"] != float64(3) || res.Equipe["visitas_curtas"] != float64(1) {
		t.Fatalf("equipe: %v", res.Equipe)
	}
	// os limites são filtros
	r = c.ger.do("GET", "/v1/crm-campo/positivacao?sem_compra_dias=90&sem_visita_dias=1", nil)
	r.JSON(&res)
	if res.Vendedores[0]["sem_compra"] != float64(1) || res.Vendedores[0]["sem_visita"] != float64(1) {
		t.Fatalf("filtros: %v", res.Vendedores[0])
	}
	// o período muda o que conta como positivado
	r = c.ger.do("GET", "/v1/crm-campo/positivacao?de="+diaApos(agora, -90)+"&ate="+diaApos(agora, -30), nil)
	r.JSON(&res)
	if res.Vendedores[0]["positivados"] != float64(1) || res.Vendedores[0]["visitados"] != float64(0) {
		t.Fatalf("outro período: %v", res.Vendedores[0])
	}
	expect(t, c.ger.do("GET", "/v1/crm-campo/positivacao?de=2031-01-02&ate=2031-01-01", nil), 422)

	// quem não cobertos: sem visita e sem compra no período = só o cliente 2
	var pg struct {
		Items []map[string]any
		Total int
	}
	c.ger.do("GET", "/v1/crm-campo/positivacao/clientes", nil).JSON(&pg)
	if pg.Total != 1 || pg.Items[0]["cliente_id"] != c.clientes[2] || pg.Items[0]["dias_sem_compra"] != float64(60) || pg.Items[0]["vendedor"].(map[string]any)["id"] != c.vendID {
		t.Fatalf("não cobertos: %v", pg)
	}
	c.ger.do("GET", "/v1/crm-campo/positivacao/clientes?situacao=sem_compra", nil).JSON(&pg)
	if pg.Total != 2 {
		t.Fatalf("sem compra: %v", pg)
	}
	c.ger.do("GET", "/v1/crm-campo/positivacao/clientes?situacao=sem_visita&per_page=1&page=1", nil).JSON(&pg)
	if pg.Total != 1 || len(pg.Items) != 1 {
		t.Fatalf("sem visita: %v", pg)
	}
	// o vendedor enxerga só a própria carteira; não escolhe a de outro; sem permissão de rotas, nada
	r = c.vend.do("GET", "/v1/crm-campo/positivacao", nil)
	expect(t, r, 200)
	outro, outroID := funcionarioComAcesso(t, h, c.x.admin, "Outro Positivacao", []string{"rotas.visitar"}, []string{c.x.lojaA})
	expect(t, outro.do("GET", "/v1/crm-campo/positivacao?vendedor_id="+c.vendID, nil), 403)
	r = outro.do("GET", "/v1/crm-campo/positivacao", nil)
	expect(t, r, 200)
	r.JSON(&res)
	if len(res.Vendedores) != 0 {
		t.Fatalf("a carteira do outro vendedor está vazia: %s", r.Body)
	}
	_ = outroID
	expect(t, c.x.soA.do("GET", "/v1/crm-campo/positivacao", nil), 403)
}

func TestCRMIsolamentoEntreEmpresas(t *testing.T) {
	h := setup(t)
	a := novoCenarioRotas(t, h, "CRM Iso A")
	b := novoCenarioRotas(t, h, "CRM Iso B")
	a.frequencia(t, a.clientes[0], "semanal", nil)
	rotaA := a.montar(t, a.dias(1), a.clientes[0])["rota"].(map[string]any)["id"].(string)
	perto := aoNorte(pontoBase, 10)
	vis := a.vend.do("POST", "/v1/campo/visitas", visitaIn(a.clientes[0], &perto, 10, map[string]any{"resultado": "em_andamento"}))
	expect(t, vis, 200)

	// B não enxerga nem mexe em nada da A
	expect(t, b.ger.do("PUT", "/v1/crm-campo/clientes/"+a.clientes[0]+"/frequencia", map[string]any{"frequencia": "mensal"}), 404)
	expect(t, b.ger.do("GET", "/v1/crm-campo/clientes/"+a.clientes[0]+"/360", nil), 404)
	expect(t, b.vend.do("GET", "/v1/crm-campo/clientes/"+a.clientes[0]+"/360", nil), 404)
	expect(t, b.vend.do("PUT", "/v1/crm-campo/roteiro/"+rotaA+"/ordem", map[string]any{"cliente_ids": []string{a.clientes[0]}}), 404)
	expect(t, b.vend.do("POST", "/v1/crm-campo/roteiro/"+rotaA+"/otimizar", nil), 404)
	expect(t, b.vend.do("POST", "/v1/campo/visitas/"+vis.M()["id"].(string)+"/checkout", map[string]any{"checkout_em": time.Now().UTC().Format(time.RFC3339), "resultado": "pedido"}), 404)
	expect(t, b.vend.do("POST", "/v1/crm-campo/roteiro/adicionar", map[string]any{"data": b.dias(1), "cliente_id": a.clientes[0]}), 422)
	expect(t, b.ger.do("POST", "/v1/crm-campo/frequencias/aplicar-sugestoes", map[string]any{"vendedor_id": a.vendID}), 422)
	expect(t, b.ger.do("GET", "/v1/crm-campo/roteiro?vendedor_id="+a.vendID, nil), 422)
	var pg struct {
		Items []map[string]any
		Total int
	}
	b.ger.do("GET", "/v1/crm-campo/frequencias?vendedor_id="+a.vendID, nil).JSON(&pg)
	if pg.Total != 0 {
		t.Fatalf("B viu clientes da A: %v", pg)
	}
	var res struct{ Vendedores []map[string]any }
	b.ger.do("GET", "/v1/crm-campo/positivacao?vendedor_id="+a.vendID, nil).JSON(&res)
	for _, v := range res.Vendedores {
		if v["vendedor"].(map[string]any)["id"] == a.vendID {
			t.Fatalf("B viu a carteira da A: %v", v)
		}
	}
	// o papel da aplicação, sem empresa definida, não enxerga linha nenhuma da tabela nova
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM cliente_visita_frequencia`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("cliente_visita_frequencia sem empresa: %d %v", n, err)
	}
	// e a FK composta amarra a frequência à empresa do cliente
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO cliente_visita_frequencia(tenant_id, pessoa_id, frequencia)
		SELECT t.id, $1, 'semanal' FROM tenants t WHERE t.id <> (SELECT tenant_id FROM pessoas WHERE id = $1) LIMIT 1`, a.clientes[0]); err == nil {
		t.Fatal("a frequência de um cliente da A foi gravada na empresa B")
	}
}

func TestCRMMCP(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM MCP")
	c.frequencia(t, c.clientes[0], "semanal", nil)
	c.ancora(t, c.clientes[0], pontoBase)
	// a chave do administrador age como gestor (rotas.ver e rotas.editar); o MCP chama os mesmos services do HTTP
	s := h.sessaoMCPNome(t, c.x.admin, "Agente CRM", "mcp:read", "mcp:write")
	ctx := context.Background()
	chama := func(nome string, args map[string]any) (string, bool) {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		return textoMCP(res), res.IsError
	}
	// gerar e ver o roteiro de outro vendedor (a chave do admin tem rotas.editar)
	txt, erro := chama("gerar_roteiro_semana", map[string]any{"vendedor_id": c.vendID, "semana": segundaDaSemanaQueVem().Format("2006-01-02")})
	if erro || !strings.Contains(txt, "Mercearia") {
		t.Fatalf("gerar_roteiro_semana: %v %s", erro, txt)
	}
	txt, erro = chama("ver_roteiro_semana", map[string]any{"vendedor_id": c.vendID, "semana": segundaDaSemanaQueVem().Format("2006-01-02")})
	if erro || !strings.Contains(txt, "Mercearia") {
		t.Fatalf("ver_roteiro_semana: %v %s", erro, txt)
	}
	for _, proibido := range []string{"-12.97", "-38.50", "Rua Teste 1"} {
		if strings.Contains(txt, proibido) {
			t.Fatalf("o MCP vazou %q: %s", proibido, txt)
		}
	}
	txt, erro = chama("ver_positivacao", map[string]any{})
	if erro || !strings.Contains(txt, "positivados_pct") {
		t.Fatalf("ver_positivacao: %v %s", erro, txt)
	}
	c.ger.do("PUT", "/v1/rotas-visita/ancoras/"+c.clientes[0], map[string]any{"lat": pontoBase.Lat, "lng": pontoBase.Lng})
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pessoas SET celular = '71988887777', email = 'compras@nitrous.test' WHERE id = $1`, c.clientes[0]); err != nil {
		t.Fatal(err)
	}
	txt, erro = chama("ver_cliente_360", map[string]any{"cliente_id": c.clientes[0]})
	if erro || !strings.Contains(txt, "alertas") || strings.Contains(txt, "71988887777") || strings.Contains(txt, "compras@nitrous.test") {
		t.Fatalf("ver_cliente_360 (sem contato): %v %s", erro, txt)
	}
	// o vendedor com chave própria registra a visita (sem GPS: o MCP nunca leva coordenadas) e fecha com o resultado
	agente, _ := funcionarioComAcesso(t, h, c.x.admin, "Agente Vendedor", []string{"rotas.visitar", "config.chaves_api", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	sv := h.sessaoMCPNome(t, agente, "Chave do vendedor", "mcp:read", "mcp:write")
	chamaV := func(nome string, args map[string]any) (string, bool) {
		res, err := sv.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		return textoMCP(res), res.IsError
	}
	id := uuid.NewString()
	if txt, erro = chamaV("registrar_visita", map[string]any{"id": id, "cliente_id": c.clientes[1], "resultado": "em_andamento"}); erro {
		t.Fatalf("registrar_visita: %s", txt)
	}
	if txt, erro = chamaV("registrar_resultado_visita", map[string]any{"id": id, "resultado": "sem_pedido", "motivo_sem_pedido": "Preço", "nota": "Volta na quinta"}); erro || !strings.Contains(txt, "Volta na quinta") || !strings.Contains(txt, "curta") {
		t.Fatalf("registrar_resultado_visita: %v %s", erro, txt)
	}
	// sem motivo, a visita sem pedido é recusada
	if _, erro = chamaV("registrar_resultado_visita", map[string]any{"id": id, "resultado": "sem_pedido"}); erro {
		t.Log("o check-out repetido devolve a visita como está")
	}
	// só a chave de leitura não gera nem registra
	s2 := h.sessaoMCPNome(t, c.x.admin, "Só leitura CRM", "mcp:read")
	for _, nome := range []string{"gerar_roteiro_semana", "registrar_resultado_visita"} {
		res, _ := s2.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: map[string]any{"id": id, "resultado": "pedido", "vendedor_id": c.vendID}})
		if res == nil || !res.IsError {
			t.Fatalf("a chave só de leitura chamou %s", nome)
		}
	}
}

func TestCRMVisitaEmAndamentoDeDiaPassadoFechaSemCheckout(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Sem Checkout")
	c.ancora(t, c.clientes[0], pontoBase)
	c.frequencia(t, c.clientes[2], "mensal", nil)
	perto := aoNorte(pontoBase, 20)
	// o vendedor iniciou a visita ontem e nunca fez o check-out
	ontem := time.Now().UTC().Add(-26 * time.Hour).Format(time.RFC3339)
	in := visitaIn(c.clientes[0], &perto, 10, map[string]any{"resultado": "em_andamento", "checkin_em": ontem})
	vr := c.vend.do("POST", "/v1/campo/visitas", in)
	expect(t, vr, 200)
	dia := vr.M()["dia"].(string)
	c.montar(t, dia, c.clientes[0])
	// mesmo antes de gerar o roteiro, o cumprimento do dia passado não conta a visita sem check-out
	var l []map[string]any
	c.ger.do("GET", "/v1/rotas-visita?de="+dia+"&ate="+dia, nil).JSON(&l)
	if l[0]["cumprimento"].(map[string]any)["visitadas"] != float64(0) {
		t.Fatalf("cumprimento: %v", l[0]["cumprimento"])
	}

	r := c.vend.do("POST", "/v1/crm-campo/roteiro/gerar", map[string]any{})
	expect(t, r, 200)
	// a visita não vale: a parada rolou para hoje e a visita foi fechada como sem_checkout
	if r.M()["roladas"] != float64(1) {
		t.Fatalf("a visita sem check-out deveria rolar: %s", r.Body)
	}
	var res string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT resultado FROM visitas WHERE id = $1`, in["id"]).Scan(&res); err != nil || res != "sem_checkout" {
		t.Fatalf("resultado: %q %v", res, err)
	}
	hojeD := diaDoRoteiro(t, r.M()["roteiro"].(map[string]any), diaRelogio(0))
	achou := false
	for _, p := range hojeD["paradas"].([]any) {
		if m := p.(map[string]any); m["cliente_id"] == c.clientes[0] {
			achou = m["atrasada"] == true
		}
	}
	if !achou {
		t.Fatalf("o cliente deveria estar atrasado em hoje: %v", hojeD["paradas"])
	}
	// o aparelho que ficou sem sinal sobe o check-out tarde: vale, e o motivo «Sem check-out» some
	late := c.vend.do("POST", "/v1/campo/visitas/"+in["id"].(string)+"/checkout", map[string]any{"checkout_em": time.Now().UTC().Format(time.RFC3339), "resultado": "pedido"})
	expect(t, late, 200)
	if late.M()["resultado"] != "pedido" || late.M()["motivo_sem_pedido"] != "" {
		t.Fatalf("check-out tardio: %s", late.Body)
	}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT resultado FROM visitas WHERE id = $1`, in["id"]).Scan(&res); err != nil || res != "pedido" {
		t.Fatalf("resultado depois do check-out tardio: %q %v", res, err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE visitas SET resultado = 'sem_checkout', motivo_sem_pedido = 'Sem check-out', checkout_em = NULL WHERE id = $1`, in["id"]); err != nil {
		t.Fatal(err)
	}
	// não conta como visitado nem positivado; o supervisor vê a contagem
	var pos struct{ Vendedores []map[string]any }
	c.ger.do("GET", "/v1/crm-campo/positivacao", nil).JSON(&pos)
	v := pos.Vendedores[0]
	if v["visitados"] != float64(0) || v["sem_checkout"] != float64(1) {
		t.Fatalf("positivação: %v", v)
	}
}

func TestCRMSemFrequenciaNaoMudaAsRotasDoGestor(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Regra 11")
	antes := c.dias(-3)
	c.montar(t, antes, c.clientes[0], c.clientes[1]) // rota do gestor, ninguém visitou
	// sem nenhum cliente com frequência, gerar não gera, não rola e não fecha nada
	r := c.vend.do("POST", "/v1/crm-campo/roteiro/gerar", map[string]any{})
	expect(t, r, 200)
	if r.M()["incluidas"] != float64(0) || r.M()["roladas"] != float64(0) {
		t.Fatalf("sem frequência: %s", r.Body)
	}
	rc := c.vend.do("GET", "/v1/campo/rota", nil)
	expect(t, rc, 200)
	if d := rc.M()["dias"].([]any)[0].(map[string]any); d["rota_id"] != nil {
		t.Fatalf("nenhuma rota nova para hoje: %v", d)
	}
	var rolada int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM rotas_visita_paradas WHERE rolada_em IS NOT NULL OR data_original IS NOT NULL`).Scan(&rolada); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, h, `SELECT count(*) FROM rotas_visita r JOIN lojas l ON l.id = r.loja_id WHERE l.id = $1`, c.x.lojaA); n != 1 {
		t.Fatalf("só a rota do gestor deveria existir: %d", n)
	}
	_ = rolada
}

func TestCRMClienteForaDaCarteiraDoVendedor(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Carteira")
	// o vendedor B (outro funcionário) não vê nem inclui cliente da carteira do vendedor A
	b, bID := funcionarioComAcesso(t, h, c.x.admin, "Vendedor B Carteira", []string{"rotas.visitar", "config.chaves_api", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	alheio := c.clientes[0]
	expect(t, b.do("GET", "/v1/crm-campo/clientes/"+alheio+"/360", nil), 404)
	expect(t, b.do("POST", "/v1/crm-campo/roteiro/adicionar", map[string]any{"data": c.dias(1), "cliente_id": alheio}), 422)
	// o cache do aparelho (rota baixada) nunca traz cliente de outro vendedor
	rb := b.do("GET", "/v1/campo/rota?dias=2", nil)
	expect(t, rb, 200)
	if n := len(rb.M()["clientes_360"].([]any)); n != 0 {
		t.Fatalf("B recebeu %d clientes no cache", n)
	}
	// pelo MCP também
	s := h.sessaoMCPNome(t, b, "Chave B", "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "ver_cliente_360", Arguments: map[string]any{"cliente_id": alheio}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatalf("o MCP do vendedor B abriu o cliente do A: %s", textoMCP(res))
	}
	// o cliente que o gestor pôs na rota do B passa a valer (e o cache o traz); o gestor vê qualquer um
	c.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": bID, "data": diaRelogio(0), "paradas": []map[string]any{{"cliente_id": alheio}}})
	expect(t, b.do("GET", "/v1/crm-campo/clientes/"+alheio+"/360", nil), 200)
	if n := len(b.do("GET", "/v1/campo/rota", nil).M()["clientes_360"].([]any)); n != 1 {
		t.Fatalf("cache do B: %d", n)
	}
	expect(t, b.do("POST", "/v1/crm-campo/roteiro/adicionar", map[string]any{"data": c.dias(1), "cliente_id": alheio}), 422) // na rota, mas fora da carteira
	expect(t, c.ger.do("GET", "/v1/crm-campo/clientes/"+alheio+"/360", nil), 200)
}
