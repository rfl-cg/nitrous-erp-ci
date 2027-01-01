package app_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/rotas"
)

// LX-05: rotas de visita, âncora dos clientes, check-in por GPS (marca, nunca bloqueia), retenção dos pontos e isolamento.

var pontoBase = rotas.Ponto{Lat: -12.9714, Lng: -38.5014}

// aoNorte devolve um ponto m metros ao norte (1° de latitude = 111,2 km).
func aoNorte(p rotas.Ponto, m float64) rotas.Ponto {
	return rotas.Ponto{Lat: p.Lat + m/111200, Lng: p.Lng}
}

type cenarioRotas struct {
	x        cenarioLojas
	vend     *client // rotas.visitar, loja A
	vendID   string  // funcionário do vendedor
	ger      *client // rotas.ver + rotas.editar, loja A
	soVer    *client // só rotas.ver
	clientes []string
}

func funcionarioComAcesso(t *testing.T, h *harness, admin *client, nome string, perms, lojas []string) (*client, string) {
	t.Helper()
	g := admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": nome, "permissoes": perms})
	expect(t, g, 201)
	email := fmt.Sprintf("%s%d@nitrous.test", strings.ToLower(strings.ReplaceAll(nome, " ", "")), seq.Add(1))
	r := admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Usuário " + nome, "email": email, "lojas": lojas,
		"horario": map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}},
		"acesso":  map[string]any{"permitir": true, "grupo_id": g.M()["id"].(string), "senha": "senha-do-grupo-123"}})
	expect(t, r, 201)
	return login(t, h, email, "senha-do-grupo-123"), r.M()["id"].(string)
}

func novoCenarioRotas(t *testing.T, h *harness, nome string) cenarioRotas {
	t.Helper()
	c := cenarioRotas{x: novoCenarioLojas(t, h, nome)}
	c.vend, c.vendID = funcionarioComAcesso(t, h, c.x.admin, "Vendedor Rota", []string{"rotas.visitar", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	c.ger, _ = funcionarioComAcesso(t, h, c.x.admin, "Gerente Rota", []string{"rotas.ver", "rotas.editar", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	c.soVer, _ = funcionarioComAcesso(t, h, c.x.admin, "Gestor So Ver", []string{"rotas.ver"}, []string{c.x.lojaA})
	for i, n := range []string{"Mercearia São Jorge", "Padaria Pão Quente", "Empório da Praça"} {
		r := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": n, "vendedor_id": c.vendID,
			"enderecos": []map[string]any{{"principal": true, "logradouro": fmt.Sprintf("Rua Teste %d", i+1), "numero": fmt.Sprint(10 * (i + 1)), "bairro": "Centro", "cidade": "Salvador", "uf": "BA"}}})
		expect(t, r, 201)
		c.clientes = append(c.clientes, r.M()["id"].(string))
	}
	return c
}

func falso(t *testing.T, h *harness) *rotas.Falso {
	t.Helper()
	f, ok := h.app.Rotas.Mapas().(*rotas.Falso)
	if !ok {
		t.Fatal("o harness deveria usar os mapas falsos")
	}
	return f
}

func (c cenarioRotas) ancora(t *testing.T, cliente string, p rotas.Ponto) {
	t.Helper()
	expect(t, c.ger.do("PUT", "/v1/rotas-visita/ancoras/"+cliente, map[string]any{"lat": p.Lat, "lng": p.Lng}), 200)
}

func (c cenarioRotas) montar(t *testing.T, data string, ids ...string) map[string]any {
	t.Helper()
	ps := []map[string]any{}
	for _, id := range ids {
		ps = append(ps, map[string]any{"cliente_id": id})
	}
	r := c.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": c.vendID, "data": data, "paradas": ps})
	expect(t, r, 201)
	return r.M()
}

func visitaIn(cliente string, p *rotas.Ponto, prec float64, extra map[string]any) map[string]any {
	m := map[string]any{"id": uuid.NewString(), "cliente_id": cliente, "checkin_em": time.Now().UTC().Format(time.RFC3339), "resultado": "pedido"}
	if p != nil {
		m["lat"], m["lng"], m["precisao_m"] = p.Lat, p.Lng, prec
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestRotasMontarPermissoesEDuplicidade(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Montar")
	d := diaRelogio(0)

	// quem só vê não monta; quem só visita não vê as rotas dos outros
	expect(t, c.soVer.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": c.vendID, "data": d, "paradas": []map[string]any{{"cliente_id": c.clientes[0]}}}), 403)
	expect(t, c.vend.do("GET", "/v1/rotas-visita", nil), 403)
	expect(t, c.vend.do("GET", "/v1/rotas-visita/config", nil), 200) // o vendedor lê o raio e o checklist
	expect(t, c.x.soA.do("GET", "/v1/campo/rota", nil), 403)         // sem rotas.visitar

	r := c.montar(t, d, c.clientes[0], c.clientes[1], c.clientes[2])
	rota := r["rota"].(map[string]any)
	if n := len(rota["paradas"].([]any)); n != 3 || rota["cumprimento"].(map[string]any)["paradas"].(float64) != 3 {
		t.Fatalf("paradas: %v", rota)
	}
	// o mesmo vendedor no mesmo dia: 409
	expect(t, c.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": c.vendID, "data": d, "paradas": []map[string]any{{"cliente_id": c.clientes[0]}}}), 409)
	// cliente repetido, cliente inexistente, data ruim: 422
	expect(t, c.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": c.vendID, "data": "2031-01-02", "paradas": []map[string]any{{"cliente_id": c.clientes[0]}, {"cliente_id": c.clientes[0]}}}), 422)
	expect(t, c.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": c.vendID, "data": "2031-01-02", "paradas": []map[string]any{{"cliente_id": uuid.NewString()}}}), 422)
	expect(t, c.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": c.vendID, "data": "02/01/2031", "paradas": []map[string]any{{"cliente_id": c.clientes[0]}}}), 422)

	// editar: nova ordem e um cliente a menos
	id := rota["id"].(string)
	e := c.ger.do("PUT", "/v1/rotas-visita/"+id, map[string]any{"nome": "Centro", "paradas": []map[string]any{{"cliente_id": c.clientes[2]}, {"cliente_id": c.clientes[0], "minutos": 45}}})
	expect(t, e, 200)
	ps := e.M()["paradas"].([]any)
	if len(ps) != 2 || ps[0].(map[string]any)["cliente_id"] != c.clientes[2] || ps[1].(map[string]any)["minutos"].(float64) != 45 || e.M()["nome"] != "Centro" {
		t.Fatalf("edição: %s", e.Body)
	}

	// repetir toda semana: 2 semanas à frente; uma delas já ocupada é pulada
	seg := time.Date(2031, 3, 3, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	pulo := time.Date(2031, 3, 17, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	c.montar(t, pulo, c.clientes[0])
	rr := c.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": c.vendID, "data": seg, "repetir_semanas": 3, "paradas": []map[string]any{{"cliente_id": c.clientes[0]}, {"cliente_id": c.clientes[1]}}})
	expect(t, rr, 201)
	if rep := rr.M()["repetidas"].([]any); len(rep) != 2 || rep[0] != "2031-03-10" || rep[1] != "2031-03-24" {
		t.Fatalf("repetidas: %s", rr.Body)
	}
	if ig := rr.M()["ignoradas"].([]any); len(ig) != 1 || ig[0] != pulo {
		t.Fatalf("ignoradas: %s", rr.Body)
	}
	if lista := c.ger.do("GET", "/v1/rotas-visita?de=2031-03-01&ate=2031-03-31", nil); len(lista.Body) < 10 {
		t.Fatalf("lista: %s", lista.Body)
	} else {
		var itens []map[string]any
		lista.JSON(&itens)
		if len(itens) != 4 {
			t.Fatalf("esperava 4 rotas em março (3 da série + a do dia 17), vieram %d", len(itens))
		}
	}

	// cancelar: sai da lista, nada some do banco
	expect(t, c.ger.do("DELETE", "/v1/rotas-visita/"+id, nil), 204)
	var lista []map[string]any
	c.ger.do("GET", "/v1/rotas-visita?de="+d+"&ate="+d, nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("rota cancelada continua na lista: %v", lista)
	}
	if n := contar(t, h, `SELECT count(*) FROM rotas_visita WHERE id = $1 AND cancelada_em IS NOT NULL`, id); n != 1 {
		t.Fatal("a rota cancelada deveria continuar no banco")
	}
	expect(t, c.ger.do("PUT", "/v1/rotas-visita/"+id, map[string]any{"paradas": []map[string]any{{"cliente_id": c.clientes[0]}}}), 409)
	// e agora o vendedor pode ter outra rota no mesmo dia
	c.montar(t, d, c.clientes[1])
}

func TestRotasGeocodificaComCache(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Geocodifica")
	f := falso(t, h)
	f.Fixar("rua teste 1,", pontoBase)
	f.Fixar("rua teste 2,", rotas.Ponto{}) // o serviço não conhece este endereço
	geo := func(ids ...string) []any {
		r := c.ger.do("POST", "/v1/rotas-visita/ancoras/geocodificar", map[string]any{"cliente_ids": ids})
		expect(t, r, 200)
		return r.M()["resultados"].([]any)
	}
	res := geo(c.clientes[0], c.clientes[1], c.clientes[2])
	sit := func(i int) string { return res[i].(map[string]any)["situacao"].(string) }
	if sit(0) != "ok" || sit(1) != "nao_achou" || sit(2) != "ok" {
		t.Fatalf("resultados: %v", res)
	}
	a := res[0].(map[string]any)["ancora"].(map[string]any)
	if a["origem"] != "geocodificada" || a["raio_efetivo_m"].(float64) != 150 || a["lat"].(float64) < pontoBase.Lat-0.0001 {
		t.Fatalf("âncora: %v", a)
	}
	consultas := f.Consultas
	// de novo: o ponto já está guardado e o que não foi achado fica no cache (nenhuma consulta nova)
	res = geo(c.clientes[0], c.clientes[1])
	if sit(0) != "ja_tinha" || sit(1) != "nao_achou" || f.Consultas != consultas {
		t.Fatalf("segunda rodada: %v (consultas %d → %d)", res, consultas, f.Consultas)
	}
	// o gestor tira o ponto: o endereço volta do cache, sem consultar o serviço
	expect(t, c.ger.do("DELETE", "/v1/rotas-visita/ancoras/"+c.clientes[0], nil), 204)
	res = geo(c.clientes[0])
	if sit(0) != "ok" || !res[0].(map[string]any)["do_cache"].(bool) || f.Consultas != consultas {
		t.Fatalf("do cache: %v (consultas %d → %d)", res, consultas, f.Consultas)
	}
	// o ponto marcado à mão nunca é trocado pela geocodificação
	c.ancora(t, c.clientes[2], aoNorte(pontoBase, 500))
	if res = geo(c.clientes[2]); sit(0) != "ja_tinha" || res[0].(map[string]any)["ancora"].(map[string]any)["origem"] != "manual" {
		t.Fatalf("manual: %v", res)
	}
	// cliente sem endereço
	sem := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Sem endereço"})
	expect(t, sem, 201)
	if res = geo(sem.M()["id"].(string)); sit(0) != "sem_endereco" {
		t.Fatalf("sem endereço: %v", res)
	}
	// serviço fora do ar: erro, sem guardar nada no cache (a próxima tentativa consulta de novo)
	novo := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Endereço novo",
		"enderecos": []map[string]any{{"principal": true, "logradouro": "Travessa Nunca Consultada", "numero": "9", "bairro": "Centro", "cidade": "Salvador", "uf": "BA"}}})
	expect(t, novo, 201)
	nid := novo.M()["id"].(string)
	f.Falha = true
	if res = geo(nid); sit(0) != "erro" {
		t.Fatalf("fora do ar: %v", res)
	}
	f.Falha = false
	if res = geo(nid); sit(0) != "ok" || res[0].(map[string]any)["do_cache"].(bool) {
		t.Fatalf("depois de voltar (o erro não pode ter ido para o cache): %v", res)
	}
	// permissão e cliente de outra empresa
	expect(t, c.soVer.do("POST", "/v1/rotas-visita/ancoras/geocodificar", map[string]any{"cliente_ids": []string{c.clientes[0]}}), 403)
	outro := novoCenarioRotas(t, h, "Rotas Geocodifica Outra")
	expect(t, outro.ger.do("POST", "/v1/rotas-visita/ancoras/geocodificar", map[string]any{"cliente_ids": []string{c.clientes[0]}}), 422)
	expect(t, outro.ger.do("PUT", "/v1/rotas-visita/ancoras/"+c.clientes[0], map[string]any{"lat": 1.0, "lng": 1.0}), 404)
}

func TestRotasCheckinMarcaMasNaoBloqueia(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Checkin")
	d := diaRelogio(0)
	c.ancora(t, c.clientes[0], pontoBase)
	c.ancora(t, c.clientes[1], pontoBase)
	c.montar(t, d, c.clientes[0], c.clientes[1], c.clientes[2])

	reg := func(cliente string, p *rotas.Ponto, prec float64, extra map[string]any) map[string]any {
		r := c.vend.do("POST", "/v1/campo/visitas", visitaIn(cliente, p, prec, extra))
		expect(t, r, 200)
		return r.M()
	}
	// dentro do raio (35 m) e com GPS bom: normal
	perto := aoNorte(pontoBase, 35)
	v := reg(c.clientes[0], &perto, 12, nil)
	if v["status"] != "normal" || v["motivo"] != "" || v["distancia_m"].(float64) < 30 || v["distancia_m"].(float64) > 40 || v["raio_m"].(float64) != 150 {
		t.Fatalf("dentro do raio: %v", v)
	}
	// a 820 m: contestada, não bloqueada
	longe := aoNorte(pontoBase, 820)
	v = reg(c.clientes[1], &longe, 15, map[string]any{"justificativa": "Atendi na feira"})
	if v["status"] != "contestada" || v["motivo"] != "fora_do_raio" || v["justificativa"] != "Atendi na feira" {
		t.Fatalf("fora do raio: %v", v)
	}
	// GPS impreciso (180 m), mesmo perto
	v = reg(c.clientes[0], &perto, 180, nil)
	if v["status"] != "contestada" || v["motivo"] != "gps_impreciso" {
		t.Fatalf("impreciso: %v", v)
	}
	// sem GPS (permissão negada)
	v = reg(c.clientes[0], nil, 0, map[string]any{"resultado": "sem_pedido", "motivo_sem_pedido": "Comprador ausente", "proxima_visita": "2031-12-05"})
	if v["status"] != "contestada" || v["motivo"] != "sem_gps" || v["motivo_sem_pedido"] != "Comprador ausente" || v["proxima_visita"] != "2031-12-05" {
		t.Fatalf("sem gps: %v", v)
	}
	// cliente sem ponto no mapa
	v = reg(c.clientes[2], &perto, 10, nil)
	if v["status"] != "contestada" || v["motivo"] != "sem_ancora" {
		t.Fatalf("sem âncora: %v", v)
	}
	// raio próprio do cliente (zona rural): os mesmos 820 m passam a valer
	expect(t, c.ger.do("PUT", "/v1/rotas-visita/ancoras/"+c.clientes[1], map[string]any{"lat": pontoBase.Lat, "lng": pontoBase.Lng, "raio_m": 1000}), 200)
	if v = reg(c.clientes[1], &longe, 15, nil); v["status"] != "normal" || v["raio_m"].(float64) != 1000 {
		t.Fatalf("raio por cliente: %v", v)
	}
	// o raio padrão da empresa é ajustável
	expect(t, c.ger.do("PUT", "/v1/rotas-visita/config", map[string]any{"raio_padrao_m": 30, "precisao_max_m": 100, "checklist": []string{"Conferiu a gôndola"}}), 200)
	if v = reg(c.clientes[0], &perto, 12, nil); v["status"] != "contestada" || v["motivo"] != "fora_do_raio" || v["raio_m"].(float64) != 30 {
		t.Fatalf("raio padrão menor: %v", v)
	}
	expect(t, c.soVer.do("PUT", "/v1/rotas-visita/config", map[string]any{"raio_padrao_m": 30, "precisao_max_m": 100, "checklist": []string{}}), 403)
	expect(t, c.ger.do("PUT", "/v1/rotas-visita/config", map[string]any{"raio_padrao_m": 5, "precisao_max_m": 100, "checklist": []string{}}), 422)

	// resultado «sem pedido» exige o motivo; ponto fora do planeta é recusado; quem não visita não registra
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"resultado": "sem_pedido"})), 422)
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &rotas.Ponto{Lat: 120, Lng: 0}, 10, nil)), 422)
	expect(t, c.ger.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, nil)), 403)
	// 403 vence 422: sem permissão, nem se olha o corpo
	expect(t, c.ger.do("POST", "/v1/campo/visitas", map[string]any{"id": uuid.NewString(), "cliente_id": c.clientes[0], "checkin_em": time.Now().UTC().Format(time.RFC3339), "resultado": "sem_pedido"}), 403)
	// o aparelho pode mandar a hora de dias atrás (ficou sem sinal); mais de 30 dias, não
	antigo := relogioFixo(t).AddDate(0, 0, -3).UTC().Format(time.RFC3339)
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"checkin_em": antigo})), 200)
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"checkin_em": relogioFixo(t).AddDate(0, 0, -40).UTC().Format(time.RFC3339)})), 422)

	// o cumprimento é calculado na hora: 3 paradas, as 3 visitadas, e as contestadas ainda sem decisão
	var lista []map[string]any
	c.ger.do("GET", "/v1/rotas-visita?de="+d+"&ate="+d, nil).JSON(&lista)
	cu := lista[0]["cumprimento"].(map[string]any)
	if cu["paradas"].(float64) != 3 || cu["visitadas"].(float64) != 3 || cu["contestadas"].(float64) < 3 {
		t.Fatalf("cumprimento: %v", cu)
	}
	// a lista de contestadas e a decisão do gestor
	var cont []map[string]any
	c.ger.do("GET", "/v1/rotas-visita/visitas", nil).JSON(&cont)
	if len(cont) < 3 {
		t.Fatalf("contestadas: %v", cont)
	}
	alvo := cont[0]["id"].(string)
	expect(t, c.soVer.do("POST", "/v1/rotas-visita/visitas/"+alvo+"/julgar", map[string]any{"decisao": "aceitar"}), 403)
	j := c.ger.do("POST", "/v1/rotas-visita/visitas/"+alvo+"/julgar", map[string]any{"decisao": "aceitar", "observacao": "Conferi com o cliente"})
	expect(t, j, 200)
	if j.M()["revisao"] != "aceita" || j.M()["revisao_obs"] != "Conferi com o cliente" {
		t.Fatalf("julgar: %s", j.Body)
	}
	var depois []map[string]any
	c.ger.do("GET", "/v1/rotas-visita/visitas", nil).JSON(&depois)
	if len(depois) != len(cont)-1 {
		t.Fatalf("a decidida deveria sair das pendentes: %d → %d", len(cont), len(depois))
	}
	// visita normal não passa por decisão
	var todas []map[string]any
	c.ger.do("GET", "/v1/rotas-visita/visitas?situacao=todas", nil).JSON(&todas)
	for _, v := range todas {
		if v["status"] == "normal" {
			t.Fatalf("a lista de contestadas trouxe visita normal: %v", v)
		}
	}
	normal := contarID(t, h, `SELECT id FROM visitas WHERE status = 'normal' LIMIT 1`)
	expect(t, c.ger.do("POST", "/v1/rotas-visita/visitas/"+normal+"/julgar", map[string]any{"decisao": "aceitar"}), 409)
}

func contarID(t *testing.T, h *harness, sql string) string {
	t.Helper()
	var id uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), sql).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id.String()
}

func TestRotasPontoDoClienteNaPortaEAceite(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Porta")
	f := falso(t, h)
	f.Fixar("rua teste 1,", pontoBase) // o endereço geocodificado está errado: o cliente fica 600 m dali
	c.montar(t, diaRelogio(0), c.clientes[0], c.clientes[1])
	expect(t, c.ger.do("POST", "/v1/rotas-visita/ancoras/geocodificar", map[string]any{"cliente_ids": []string{c.clientes[0]}}), 200)

	naPorta := aoNorte(pontoBase, 600)
	// GPS ruim: o pedido para marcar o ponto é ignorado (a visita fica contestada pelo raio)
	v := c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &naPorta, 80, map[string]any{"definir_ancora": true}))
	expect(t, v, 200)
	if v.M()["motivo"] != "fora_do_raio" {
		t.Fatalf("GPS impreciso não define ponto: %s", v.Body)
	}
	// GPS bom: a visita espera o gestor e o ponto de referência NÃO muda (os outros check-ins continuam medidos do endereço)
	v = c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &naPorta, 10, map[string]any{"definir_ancora": true}))
	expect(t, v, 200)
	if v.M()["motivo"] != "ancora_corrigida" || v.M()["status"] != "contestada" || v.M()["ancora_pedida"] != true {
		t.Fatalf("ponto corrigido: %s", v.Body)
	}
	origem := func(cliente string) string {
		var o string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT origem FROM cliente_ancoras WHERE pessoa_id = $1`, cliente).Scan(&o); err != nil {
			return ""
		}
		return o
	}
	if origem(c.clientes[0]) != "geocodificada" {
		t.Fatalf("o ponto do vendedor não pode virar referência antes do aceite: %q", origem(c.clientes[0]))
	}
	if v = c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &naPorta, 10, nil)); v.M()["motivo"] != "fora_do_raio" {
		t.Fatalf("antes do aceite vale o ponto do endereço: %s", v.Body)
	}
	// o gestor MANTÉM: nada muda no ponto de referência
	pedida := v0(t, c, "ancora_corrigida")
	expect(t, c.ger.do("POST", "/v1/rotas-visita/visitas/"+pedida+"/julgar", map[string]any{"decisao": "manter"}), 200)
	if origem(c.clientes[0]) != "geocodificada" {
		t.Fatalf("manter não mexe no ponto: %q", origem(c.clientes[0]))
	}
	// outra visita pedindo o ponto, agora aceita: o ponto vira o do gestor (manual), no lugar visitado
	v = c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &naPorta, 10, map[string]any{"definir_ancora": true}))
	expect(t, v, 200)
	expect(t, c.ger.do("POST", "/v1/rotas-visita/visitas/"+v.M()["id"].(string)+"/julgar", map[string]any{"decisao": "aceitar"}), 200)
	if origem(c.clientes[0]) != "manual" {
		t.Fatalf("origem depois do aceite: %s", origem(c.clientes[0]))
	}
	if v = c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &naPorta, 10, nil)); v.M()["status"] != "normal" {
		t.Fatalf("o ponto aceito deveria valer: %s", v.Body)
	}
	// cliente sem ponto nenhum: o check-in bom pede o ponto, contestado até o aceite (não cria âncora antes)
	v = c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[1], &naPorta, 10, map[string]any{"definir_ancora": true}))
	expect(t, v, 200)
	if v.M()["motivo"] != "ancora_nova" || origem(c.clientes[1]) != "" {
		t.Fatalf("ponto novo: %s", v.Body)
	}
	expect(t, c.ger.do("POST", "/v1/rotas-visita/visitas/"+v.M()["id"].(string)+"/julgar", map[string]any{"decisao": "aceitar"}), 200)
	if origem(c.clientes[1]) != "manual" {
		t.Fatalf("aceite cria o ponto: %q", origem(c.clientes[1]))
	}
	// o ponto marcado pelo gestor não é trocado por quem está na porta
	c.ancora(t, c.clientes[1], pontoBase)
	v = c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[1], &naPorta, 10, map[string]any{"definir_ancora": true}))
	if v.M()["motivo"] != "fora_do_raio" || origem(c.clientes[1]) != "manual" {
		t.Fatalf("manual vence: %s", v.Body)
	}
	// aceitar depois que a retenção apagou o ponto da visita: não cria âncora
	pedido := c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[2], &naPorta, 10, map[string]any{"definir_ancora": true}))
	expect(t, pedido, 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE visitas SET lat = NULL, lng = NULL WHERE id = $1`, pedido.M()["id"]); err != nil {
		t.Fatal(err)
	}
	expect(t, c.ger.do("POST", "/v1/rotas-visita/visitas/"+pedido.M()["id"].(string)+"/julgar", map[string]any{"decisao": "aceitar"}), 200)
	if origem(pedido.M()["cliente_id"].(string)) != "" {
		t.Fatal("ponto apagado não vira âncora")
	}
}

func (c cenarioRotas) montarOuLer(t *testing.T, data string) string {
	var l []map[string]any
	c.ger.do("GET", "/v1/rotas-visita?de="+data+"&ate="+data, nil).JSON(&l)
	return l[0]["id"].(string)
}

func v0(t *testing.T, c cenarioRotas, motivo string) string {
	var l []map[string]any
	c.ger.do("GET", "/v1/rotas-visita/visitas", nil).JSON(&l)
	for _, v := range l {
		if v["motivo"] == motivo {
			return v["id"].(string)
		}
	}
	t.Fatalf("nenhuma visita contestada por %s: %v", motivo, l)
	return ""
}

func TestRotasVisitaIdempotenteEFoto(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Idempotencia")
	c.ancora(t, c.clientes[0], pontoBase)
	perto := aoNorte(pontoBase, 20)
	corpo := visitaIn(c.clientes[0], &perto, 10, nil)
	n := func() int { return contar(t, h, `SELECT count(*) FROM visitas`) }

	r1 := c.vend.doChave("POST", "/v1/campo/visitas", "chave-visita-1", corpo)
	expect(t, r1, 200)
	r2 := c.vend.doChave("POST", "/v1/campo/visitas", "chave-visita-1", corpo)
	expect(t, r2, 200)
	if r2.Header.Get("Idempotent-Replayed") != "true" || n() != 1 || r1.M()["id"] != r2.M()["id"] {
		t.Fatalf("mesma chave: %v %d", r2.Header, n())
	}
	// a chave se perdeu mas o id é o mesmo: devolve a visita que já existe, sem duplicar
	r3 := c.vend.doChave("POST", "/v1/campo/visitas", "chave-visita-2", corpo)
	expect(t, r3, 200)
	if n() != 1 || r3.M()["id"] != r1.M()["id"] {
		t.Fatalf("mesmo id com outra chave: %d %s", n(), r3.Body)
	}
	// mesma chave com outro conteúdo: 422
	outro := visitaIn(c.clientes[0], &perto, 10, map[string]any{"id": corpo["id"], "justificativa": "mudou"})
	expect(t, c.vend.doChave("POST", "/v1/campo/visitas", "chave-visita-1", outro), 422)
	// o id de outro vendedor não vira o seu
	v2, _ := funcionarioComAcesso(t, h, c.x.admin, "Outro Vendedor Rota", []string{"rotas.visitar"}, []string{c.x.lojaA})
	expect(t, v2.do("POST", "/v1/campo/visitas", corpo), 409)

	// foto: JPEG pequeno é guardado e só quem vê as rotas (ou o dono) baixa
	jpeg := append([]byte{0xff, 0xd8, 0xff, 0xe0}, make([]byte, 500)...)
	foto := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
	rf := c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"foto": foto}))
	expect(t, rf, 200)
	if rf.M()["tem_foto"] != true {
		t.Fatalf("foto: %s", rf.Body)
	}
	id := rf.M()["id"].(string)
	g := c.ger.do("GET", "/v1/rotas-visita/visitas/"+id+"/foto", nil)
	expect(t, g, 200)
	if g.Header.Get("Content-Type") != "image/jpeg" || len(g.Body) != len(jpeg) || g.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("download: %v %d", g.Header, len(g.Body))
	}
	expect(t, c.vend.do("GET", "/v1/rotas-visita/visitas/"+id+"/foto", nil), 200)
	expect(t, v2.do("GET", "/v1/rotas-visita/visitas/"+id+"/foto", nil), 403)
	expect(t, c.x.soA.do("GET", "/v1/rotas-visita/visitas/"+id+"/foto", nil), 403)
	// não-JPEG e foto grande demais
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString(jpeg)
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"foto": png})), 422)
	falsa := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString([]byte("isto não é imagem"))
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"foto": falsa})), 422)
	grande := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(append([]byte{0xff, 0xd8, 0xff}, make([]byte, 420<<10)...))
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"foto": grande})), 422)
}

func TestRotasDoCampoLeEmaisUmDia(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Campo")
	c.ancora(t, c.clientes[0], pontoBase)
	amanha := relogioFixo(t).AddDate(0, 0, 1).In(time.FixedZone("BRT", -3*3600)).Format("2006-01-02")
	c.montar(t, diaRelogio(0), c.clientes[0], c.clientes[1])
	c.montar(t, amanha, c.clientes[2])

	r := c.vend.do("GET", "/v1/campo/rota?dias=2", nil)
	expect(t, r, 200)
	dias := r.M()["dias"].([]any)
	if len(dias) != 2 || len(dias[0].(map[string]any)["paradas"].([]any)) != 2 || len(dias[1].(map[string]any)["paradas"].([]any)) != 1 {
		t.Fatalf("dias: %s", r.Body)
	}
	if r.M()["config"].(map[string]any)["raio_padrao_m"].(float64) != 150 || len(r.M()["config"].(map[string]any)["checklist"].([]any)) != 3 {
		t.Fatalf("config: %s", r.Body)
	}
	p0 := dias[0].(map[string]any)["paradas"].([]any)[0].(map[string]any)
	if p0["cliente_id"] != c.clientes[0] || p0["lat"] == nil || p0["raio_m"].(float64) != 150 || p0["visita_id"] != nil || p0["bairro"] != "Centro" {
		t.Fatalf("parada: %v", p0)
	}
	// depois do check-in a parada vem marcada
	perto := aoNorte(pontoBase, 10)
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 8, nil)), 200)
	r = c.vend.do("GET", "/v1/campo/rota", nil)
	p0 = r.M()["dias"].([]any)[0].(map[string]any)["paradas"].([]any)[0].(map[string]any)
	if p0["visita_id"] == nil || p0["visita_status"] != "normal" || len(r.M()["dias"].([]any)[0].(map[string]any)["visitas"].([]any)) != 1 {
		t.Fatalf("depois do check-in: %s", r.Body)
	}
	// a rota de outro vendedor não aparece na minha
	v2, _ := funcionarioComAcesso(t, h, c.x.admin, "Outro Vendedor Campo", []string{"rotas.visitar"}, []string{c.x.lojaA})
	r = v2.do("GET", "/v1/campo/rota", nil)
	expect(t, r, 200)
	if d := r.M()["dias"].([]any)[0].(map[string]any); d["rota_id"] != nil || len(d["paradas"].([]any)) != 0 {
		t.Fatalf("a rota de outro vendedor vazou: %s", r.Body)
	}
	// o gestor vê o dia inteiro, com a hora da visita
	var lista []map[string]any
	c.ger.do("GET", "/v1/rotas-visita", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["cumprimento"].(map[string]any)["visitadas"].(float64) != 1 || lista[0]["vendedor"].(map[string]any)["id"] != c.vendID {
		t.Fatalf("lista do dia: %v", lista)
	}
	det := c.ger.do("GET", "/v1/rotas-visita/"+lista[0]["id"].(string), nil)
	expect(t, det, 200)
	if len(det.M()["visitas"].([]any)) != 1 {
		t.Fatalf("detalhe: %s", det.Body)
	}
	// loja sem acesso
	expect(t, c.x.soA.do("GET", "/v1/rotas-visita?loja_id="+c.x.lojaB, nil), 403)
	expect(t, c.ger.do("GET", "/v1/rotas-visita?loja_id="+c.x.lojaB, nil), 403)
}

func TestRotasSugerirOrdem(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Ordem")
	// três pontos em linha: o do meio, o mais longe, o mais perto da saída
	c.ancora(t, c.clientes[0], pontoBase)
	c.ancora(t, c.clientes[1], aoNorte(pontoBase, 6000))
	c.ancora(t, c.clientes[2], aoNorte(pontoBase, 1000))
	r := c.ger.do("POST", "/v1/rotas-visita/sugerir-ordem", map[string]any{"cliente_ids": []string{c.clientes[0], c.clientes[1], c.clientes[2]}})
	expect(t, r, 200)
	ids := r.M()["cliente_ids"].([]any)
	if ids[0] != c.clientes[0] || ids[1] != c.clientes[2] || ids[2] != c.clientes[1] {
		t.Fatalf("ordem: %s", r.Body)
	}
	if r.M()["km"].(float64) >= r.M()["km_antes"].(float64) || r.M()["provedor"] == "" {
		t.Fatalf("o caminho sugerido deveria ser menor: %s", r.Body)
	}
	// cliente sem ponto vai para o fim
	sem := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Sem ponto"})
	expect(t, sem, 201)
	sid := sem.M()["id"].(string)
	r = c.ger.do("POST", "/v1/rotas-visita/sugerir-ordem", map[string]any{"cliente_ids": []string{c.clientes[0], sid, c.clientes[1], c.clientes[2]}})
	expect(t, r, 200)
	ids = r.M()["cliente_ids"].([]any)
	if ids[3] != sid || len(r.M()["sem_ponto"].([]any)) != 1 {
		t.Fatalf("sem ponto: %s", r.Body)
	}
	expect(t, c.vend.do("POST", "/v1/rotas-visita/sugerir-ordem", map[string]any{"cliente_ids": []string{c.clientes[0], c.clientes[1]}}), 403)
	expect(t, c.ger.do("POST", "/v1/rotas-visita/sugerir-ordem", map[string]any{"cliente_ids": []string{c.clientes[0]}}), 422)
}

func TestRotasClientesDaCarteiraComFiltros(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Carteira")
	outra := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "De outro vendedor"})
	expect(t, outra, 201)
	r := c.ger.do("GET", "/v1/rotas-visita/clientes?vendedor_id="+c.vendID, nil)
	expect(t, r, 200)
	if r.M()["total"].(float64) != 3 {
		t.Fatalf("carteira: %s", r.Body)
	}
	if r = c.ger.do("GET", "/v1/rotas-visita/clientes?vendedor_id="+c.vendID+"&q=padaria", nil); r.M()["total"].(float64) != 1 {
		t.Fatalf("busca: %s", r.Body)
	}
	if r = c.ger.do("GET", "/v1/rotas-visita/clientes?vendedor_id="+c.vendID+"&bairro=Centro&cidade=Salvador", nil); r.M()["total"].(float64) != 3 {
		t.Fatalf("bairro: %s", r.Body)
	}
	if r = c.ger.do("GET", "/v1/rotas-visita/clientes?vendedor_id="+c.vendID+"&bairro=Outro", nil); r.M()["total"].(float64) != 0 {
		t.Fatalf("bairro inexistente: %s", r.Body)
	}
	// ninguém comprou: «sem compra há 30 dias» traz todos; «em risco» (já comprou e parou) não traz ninguém
	if r = c.ger.do("GET", "/v1/rotas-visita/clientes?vendedor_id="+c.vendID+"&sem_compra_dias=30", nil); r.M()["total"].(float64) != 3 {
		t.Fatalf("sem compra: %s", r.Body)
	}
	if r = c.ger.do("GET", "/v1/rotas-visita/clientes?vendedor_id="+c.vendID+"&em_risco=true", nil); r.M()["total"].(float64) != 0 {
		t.Fatalf("em risco: %s", r.Body)
	}
	if b := r.M()["bairros"].([]any); len(b) != 1 || b[0] != "Centro" {
		t.Fatalf("bairros: %s", r.Body)
	}
	expect(t, c.vend.do("GET", "/v1/rotas-visita/clientes", nil), 403)
}

// Retenção (LGPD): depois de 12 meses o ponto do check-in e a foto são apagados; a visita fica.
func TestRotasRetencaoApagaOPontoDepoisDeDozeMeses(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Retencao")
	c.ancora(t, c.clientes[0], pontoBase)
	perto := aoNorte(pontoBase, 10)
	jpeg := append([]byte{0xff, 0xd8, 0xff, 0xe0}, make([]byte, 100)...)
	foto := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
	velha := c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"foto": foto}))
	expect(t, velha, 200)
	nova := c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"foto": foto}))
	expect(t, nova, 200)
	semGPS := c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], nil, 0, nil))
	expect(t, semGPS, 200)
	ctx := context.Background()
	// uma visita de 13 meses atrás (uma de 11 meses e a sem GPS ficam como estão)
	for id, meses := range map[string]int{velha.M()["id"].(string): 13, nova.M()["id"].(string): 11} {
		if _, err := h.db.Sys.Exec(ctx, `UPDATE visitas SET checkin_em = now() - make_interval(months => $2) WHERE id = $1`, id, meses); err != nil {
			t.Fatal(err)
		}
	}
	antes := contar(t, h, `SELECT count(*) FROM visitas`)

	n, err := h.app.Rotas.Purgar(ctx)
	if err != nil || n != 1 {
		t.Fatalf("purgar: %d %v", n, err)
	}
	var lat, precisao *float64
	var guardado bool
	var apagadoEm *time.Time
	var key *string
	if err := h.db.Sys.QueryRow(ctx, `SELECT lat::float8, precisao_m::float8, ponto_guardado, ponto_apagado_em, foto_key FROM visitas WHERE id = $1`, velha.M()["id"]).Scan(&lat, &precisao, &guardado, &apagadoEm, &key); err != nil {
		t.Fatal(err)
	}
	if lat != nil || precisao != nil || guardado || apagadoEm == nil || key != nil {
		t.Fatalf("o ponto de 13 meses deveria ter sido apagado: %v %v %v %v %v", lat, precisao, guardado, apagadoEm, key)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT lat::float8, foto_key FROM visitas WHERE id = $1`, nova.M()["id"]).Scan(&lat, &key); err != nil || lat == nil || key == nil {
		t.Fatalf("o ponto de 11 meses deveria ficar: %v %v %v", lat, key, err)
	}
	if contar(t, h, `SELECT count(*) FROM visitas`) != antes {
		t.Fatal("a retenção apaga o ponto, não a visita")
	}
	// a visita continua na lista e avisa que o ponto foi apagado
	v := c.ger.do("GET", "/v1/rotas-visita/"+c.montarOuLerOuCria(t, diaRelogio(0)), nil)
	expect(t, v, 200)
	apagadas := 0
	for _, x := range v.M()["visitas"].([]any) {
		m := x.(map[string]any)
		if m["ponto_apagado"] == true {
			apagadas++
			if m["lat"] != nil || m["lng"] != nil || m["distancia_m"] == nil {
				t.Fatalf("visita apagada: %v", m)
			}
		}
	}
	if apagadas != 1 {
		t.Fatalf("esperava 1 visita com o ponto apagado: %s", v.Body)
	}
	expect(t, c.ger.do("GET", "/v1/rotas-visita/visitas/"+velha.M()["id"].(string)+"/foto", nil), 404)
	// rodar de novo não acha mais nada
	if n, err = h.app.Rotas.Purgar(ctx); err != nil || n != 0 {
		t.Fatalf("segunda rodada: %d %v", n, err)
	}
}

func (c cenarioRotas) montarOuLerOuCria(t *testing.T, data string) string {
	var l []map[string]any
	c.ger.do("GET", "/v1/rotas-visita?de="+data+"&ate="+data, nil).JSON(&l)
	if len(l) > 0 {
		return l[0]["id"].(string)
	}
	return c.montar(t, data, c.clientes[0])["rota"].(map[string]any)["id"].(string)
}

// O papel que a rotina de retenção usa (nitrous_sys) só enxerga as empresas com ponto vencido, e sem a coordenada.
func TestRotasRetencaoDoPapelSysNaoVeAPosicao(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Sys")
	c.ancora(t, c.clientes[0], pontoBase)
	perto := aoNorte(pontoBase, 10)
	v := c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, nil))
	expect(t, v, 200)
	ctx := context.Background()
	sys := h.api.Sys // o papel nitrous_sys de verdade
	var n int
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM visitas`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("nitrous_sys não deveria ver visitas recentes: %d %v", n, err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE visitas SET checkin_em = now() - interval '13 months'`); err != nil {
		t.Fatal(err)
	}
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM visitas`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("nitrous_sys deveria ver o ponto vencido: %d %v", n, err)
	}
	if err := sys.QueryRow(ctx, `SELECT count(lat) FROM visitas`).Scan(&n); err == nil {
		t.Fatalf("nitrous_sys não pode ler a coordenada (leu %d)", n)
	}
	if _, err := sys.Exec(ctx, `UPDATE visitas SET lat = NULL`); err == nil {
		t.Fatal("nitrous_sys não pode alterar visitas")
	}
}

func TestIsolamentoRotasVisita(t *testing.T) {
	h := setup(t)
	a := novoCenarioRotas(t, h, "Rotas Isolamento A")
	b := novoCenarioRotas(t, h, "Rotas Isolamento B")
	a.ancora(t, a.clientes[0], pontoBase)
	rota := a.montar(t, diaRelogio(0), a.clientes[0])["rota"].(map[string]any)["id"].(string)
	perto := aoNorte(pontoBase, 30)
	cinza := aoNorte(pontoBase, 900)
	vis := a.vend.do("POST", "/v1/campo/visitas", visitaIn(a.clientes[0], &cinza, 10, nil))
	expect(t, vis, 200)
	vid := vis.M()["id"].(string)

	// B não enxerga nada da A
	expect(t, b.ger.do("GET", "/v1/rotas-visita/"+rota, nil), 404)
	expect(t, b.ger.do("PUT", "/v1/rotas-visita/"+rota, map[string]any{"paradas": []map[string]any{{"cliente_id": b.clientes[0]}}}), 404)
	expect(t, b.ger.do("DELETE", "/v1/rotas-visita/"+rota, nil), 404)
	expect(t, b.ger.do("POST", "/v1/rotas-visita/visitas/"+vid+"/julgar", map[string]any{"decisao": "aceitar"}), 404)
	expect(t, b.ger.do("GET", "/v1/rotas-visita/visitas/"+vid+"/foto", nil), 404)
	var l []map[string]any
	b.ger.do("GET", "/v1/rotas-visita", nil).JSON(&l)
	var vs []map[string]any
	b.ger.do("GET", "/v1/rotas-visita/visitas?situacao=todas", nil).JSON(&vs)
	if len(l) != 0 || len(vs) != 0 {
		t.Fatalf("B viu rotas ou visitas da A: %v %v", l, vs)
	}
	// B não monta rota com cliente ou vendedor da A
	expect(t, b.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": b.vendID, "data": diaRelogio(0), "paradas": []map[string]any{{"cliente_id": a.clientes[0]}}}), 422)
	expect(t, b.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": a.vendID, "data": diaRelogio(0), "paradas": []map[string]any{{"cliente_id": b.clientes[0]}}}), 422)
	// nem registra visita a cliente da A
	expect(t, b.vend.do("POST", "/v1/campo/visitas", visitaIn(a.clientes[0], &perto, 10, nil)), 422)
	// o id de uma visita da A reenviado por B não devolve a visita da A
	if r := b.vend.do("POST", "/v1/campo/visitas", visitaIn(b.clientes[0], &perto, 10, map[string]any{"id": vid})); r.Status == 200 && r.M()["cliente_nome"] == vis.M()["cliente_nome"] && r.M()["vendedor"].(map[string]any)["id"] == a.vendID {
		t.Fatalf("B recebeu a visita da A: %s", r.Body)
	}
	// o papel da aplicação, sem empresa definida, não enxerga nenhuma linha das tabelas novas
	for _, tabela := range []string{"rotas_visita", "rotas_visita_paradas", "visitas", "cliente_ancoras", "rotas_visita_config", "cliente_visita_frequencia", "metas_campo", "geocodificacoes", "prospeccoes", "prospeccao_eventos"} {
		var n int
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatalf("%s: a consulta sem empresa deveria funcionar e devolver 0 linhas: %v", tabela, err)
		}
		if n != 0 {
			t.Fatalf("%s: o papel da aplicação sem empresa viu %d linhas", tabela, n)
		}
	}
}

func TestRotasMCP(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas MCP")
	c.ancora(t, c.clientes[0], pontoBase)
	s := h.sessaoMCP(t, c.x.admin, "mcp:read", "mcp:write")
	ctx := context.Background()
	chama := func(nome string, args map[string]any) (string, bool) {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		return textoMCP(res), res.IsError
	}
	txt, erro := chama("montar_rota_visita", map[string]any{"vendedor_id": c.vendID, "data": diaRelogio(0), "cliente_ids": []string{c.clientes[0], c.clientes[1]}})
	if erro || !strings.Contains(txt, "Mercearia") {
		t.Fatalf("montar: %v %s", erro, txt)
	}
	rota := c.montarOuLer(t, diaRelogio(0))
	txt, erro = chama("ver_rota_visita", map[string]any{"id": rota})
	if erro || !strings.Contains(txt, "Mercearia") {
		t.Fatalf("ver: %v %s", erro, txt)
	}
	// coordenadas, endereço e telefone não saem pelo MCP
	for _, proibido := range []string{"-12.97", "-38.50", "Rua Teste 1"} {
		if strings.Contains(txt, proibido) {
			t.Fatalf("o MCP vazou %q: %s", proibido, txt)
		}
	}
	txt, erro = chama("listar_rotas_visita", map[string]any{})
	if erro || !strings.Contains(txt, "itens") {
		t.Fatalf("listar: %v %s", erro, txt)
	}
	// uma visita contestada (sem GPS) e a decisão pelo MCP
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], nil, 0, nil)), 200)
	txt, erro = chama("listar_visitas_contestadas", map[string]any{})
	if erro || !strings.Contains(txt, "sem_gps") {
		t.Fatalf("contestadas: %v %s", erro, txt)
	}
	vid := v0(t, c, "sem_gps")
	if txt, erro = chama("julgar_visita_contestada", map[string]any{"id": vid, "decisao": "aceitar"}); erro || !strings.Contains(txt, "aceita") {
		t.Fatalf("julgar: %v %s", erro, txt)
	}
	// registrar_visita pelo MCP: coordenadas nunca entram; a visita sobe contestada «sem GPS»
	txt, erro = chama("registrar_visita", map[string]any{"cliente_id": c.clientes[1], "resultado": "pedido", "lat": -12.97, "lng": -38.50})
	if erro && !strings.Contains(txt, "ermission") && !strings.Contains(txt, "ermiss") {
		t.Logf("registrar_visita pelo MCP: %s", txt)
	}
	var comGPS int
	_ = h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM visitas WHERE lat IS NOT NULL AND pessoa_id = $1`, c.clientes[1]).Scan(&comGPS)
	if comGPS != 0 {
		t.Fatal("o MCP gravou coordenadas de uma visita")
	}
	// só a chave de leitura não monta nem julga
	s2 := h.sessaoMCP(t, c.x.admin)
	res, _ := s2.CallTool(ctx, &mcp.CallToolParams{Name: "montar_rota_visita", Arguments: map[string]any{"vendedor_id": c.vendID, "data": "2031-05-05", "cliente_ids": []string{c.clientes[0]}}})
	if res == nil || !res.IsError {
		t.Fatal("a chave só de leitura montou uma rota")
	}
}

// Sincronia sem sinal: a rota do aparelho pode ter sido cancelada ou refeita; o check-in não é recusado por isso.
func TestRotasCheckinDeRotaCanceladaOuDeOutroVendedor(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Sincronia")
	c.ancora(t, c.clientes[0], pontoBase)
	perto := aoNorte(pontoBase, 20)
	m := c.montar(t, diaRelogio(0), c.clientes[0], c.clientes[1])
	antiga := m["rota"].(map[string]any)["id"].(string)
	// o gestor cancela a rota depois do download e monta outra para o mesmo dia
	expect(t, c.ger.do("DELETE", "/v1/rotas-visita/"+antiga, nil), 204)
	nova := c.montar(t, diaRelogio(0), c.clientes[0], c.clientes[2])["rota"].(map[string]any)["id"].(string)
	v := c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"rota_id": antiga}))
	expect(t, v, 200)
	var rota *string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT rota_id::text FROM visitas WHERE id = $1`, v.M()["id"]).Scan(&rota); err != nil || rota == nil || *rota != nova {
		t.Fatalf("a visita deveria cair na rota do dia: %v %v", rota, err)
	}
	// o cliente saiu da rota: a visita é gravada sem rota
	v = c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[1], &perto, 10, map[string]any{"rota_id": antiga}))
	expect(t, v, 200)
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT rota_id::text FROM visitas WHERE id = $1`, v.M()["id"]).Scan(&rota); err != nil || rota != nil {
		t.Fatalf("sem parada, sem rota: %v %v", rota, err)
	}
	// a rota de outro vendedor continua recusada
	outro, outroID := funcionarioComAcesso(t, h, c.x.admin, "Outro Vendedor", []string{"rotas.visitar", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	r := c.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": outroID, "data": diaRelogio(0), "paradas": []map[string]any{{"cliente_id": c.clientes[0]}}})
	expect(t, r, 201)
	expect(t, outro.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"rota_id": nova})), 422)
}

// A leitura da configuração não grava; a linha nasce no primeiro salvar.
func TestRotasConfigLeituraNaoGrava(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rotas Config")
	r := c.ger.do("GET", "/v1/rotas-visita/config", nil)
	expect(t, r, 200)
	if r.M()["raio_padrao_m"].(float64) != 150 {
		t.Fatalf("padrão: %s", r.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM rotas_visita_config WHERE tenant_id = (SELECT tenant_id FROM lojas WHERE id = $1)`, c.x.lojaA); n != 0 {
		t.Fatalf("a leitura gravou %d linha(s)", n)
	}
	expect(t, c.ger.do("PUT", "/v1/rotas-visita/config", map[string]any{"raio_padrao_m": 200, "precisao_max_m": 80, "checklist": []string{"Um"}}), 200)
	if n := contar(t, h, `SELECT count(*) FROM rotas_visita_config WHERE tenant_id = (SELECT tenant_id FROM lojas WHERE id = $1)`, c.x.lojaA); n != 1 {
		t.Fatalf("o salvar deveria criar 1 linha: %d", n)
	}
}
