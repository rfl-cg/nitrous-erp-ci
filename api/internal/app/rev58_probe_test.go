package app_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRev58ProbeExec(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Rev58 Exec")
	camp, it := campanhaExec(t, c)
	corpo := func(exec, status, nota string, resp []map[string]any) map[string]any {
		agora := time.Now().UTC().Format(time.RFC3339Nano)
		m := map[string]any{"id": exec, "campanha_id": camp, "cliente_id": c.clientes[0], "status": status, "iniciada_em": agora, "respostas": resp, "nota": nota}
		if status == "concluida" {
			m["concluida_em"] = agora
		}
		return m
	}
	post := func(m map[string]any) resp { return c.vend.do("POST", "/v1/campo/execucoes", m) }
	so := func(v string) []map[string]any {
		return []map[string]any{{"item_id": it["Promoção do concorrente ativa?"], "valor_texto": v}}
	}
	// A: blank entries on resend
	e := uuid.NewString()
	expect(t, post(corpo(e, "concluida", "", so("sim"))), 200)
	vazios := append(so("sim"), map[string]any{"item_id": it["Material de ponto de venda"], "presenca": ""},
		map[string]any{"item_id": it["Preço do café concorrente (500 g)"], "valor_num": "  "},
		map[string]any{"item_id": it["Nosso espaço na gôndola"], "valor_texto": " "})
	t.Errorf("PROBE A blank entries: %d", post(corpo(e, "concluida", "   ", vazios)).Status)

	// B: supervisor changes the campaign after conclude; identical resend
	f := uuid.NewString()
	full := respostasExec(it, "Ponta de gôndola da campanha")
	expect(t, post(corpo(f, "concluida", "linha1\nlinha2\n", full)), 200)
	ed := c.ger.do("PUT", "/v1/crm-campo/execucao/campanhas/"+camp, map[string]any{"nome": "Campanha de café", "ativa": false, "itens": []map[string]any{
		{"id": it["Nosso espaço na gôndola"], "tipo": "escolha", "texto": "Espaço", "opcoes": []string{"Zero", "Muito"}},
		{"id": it["Promoção do concorrente ativa?"], "tipo": "numero", "texto": "Outra"},
		{"tipo": "presenca", "texto": "Novo obrigatório", "obrigatorio": true}}})
	t.Errorf("PROBE B edit campaign: %d", ed.Status)
	r := post(corpo(f, "concluida", "linha1\nlinha2\n", full))
	t.Errorf("PROBE B identical resend after edit/deactivate: %d %s", r.Status, map[bool]string{true: "", false: string(r.Body)}[r.Status == 200])
	expect(t, c.ger.do("PUT", "/v1/crm-campo/execucao/campanhas/"+camp, map[string]any{"nome": "Campanha de café", "ativa": true, "itens": []map[string]any{
		{"id": it["Material de ponto de venda"], "tipo": "presenca", "texto": "Material de ponto de venda"},
		{"id": it["Ponta de gôndola da campanha"], "tipo": "presenca", "texto": "Ponta de gôndola da campanha"},
		{"id": it["Preço do café concorrente (500 g)"], "tipo": "preco", "texto": "Preço do café concorrente (500 g)"},
		{"id": it["Nosso espaço na gôndola"], "tipo": "escolha", "texto": "Nosso espaço na gôndola", "opcoes": []string{"Menor", "Igual", "Maior"}},
		{"id": it["Promoção do concorrente ativa?"], "tipo": "sim_nao", "texto": "Promoção do concorrente ativa?"}}}), 200)

	// C: concurrency, identical and divergent
	for rodada := range 4 {
		g := uuid.NewString()
		if rodada%2 == 1 {
			expect(t, post(corpo(g, "rascunho", "", so("sim"))), 200)
		}
		var mu sync.Mutex
		cont := map[string]int{}
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				v := "sim"
				if rodada >= 2 && i%2 == 1 {
					v = "nao"
				}
				r := post(corpo(g, "concluida", "", so(v)))
				mu.Lock()
				cont[fmt.Sprintf("%s/%d", v, r.Status)]++
				mu.Unlock()
			}()
		}
		wg.Wait()
		t.Errorf("PROBE C round %d (rascunho first=%v, divergent=%v): %v", rodada, rodada%2 == 1, rodada >= 2, cont)
	}

	// D: late draft with more content; refused second conclude then its photo
	d := uuid.NewString()
	expect(t, post(corpo(d, "concluida", "primeira", so("sim"))), 200)
	t.Errorf("PROBE D late draft with other content: %d", post(corpo(d, "rascunho", "mais coisas", full)).Status)
	t.Errorf("PROBE D second conclude: %d", post(corpo(d, "concluida", "segunda", so("nao"))).Status)
	foto := c.vend.do("POST", "/v1/campo/execucoes/"+d+"/fotos/"+uuid.NewString(), map[string]any{"foto": "data:image/jpeg;base64,/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAP//////////////", "tirada_em": time.Now().UTC().Format(time.RFC3339)})
	t.Errorf("PROBE D photo of the refused attempt: %d %.200s", foto.Status, foto.Body)
}

func TestRev58ProbePromo(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Rev58 Promo")
	c := k.dono
	expect(t, c.do("POST", "/v1/promocoes", map[string]any{"nome": "Cabo a 3", "tipo": "preco_fixo", "escopo": "item", "valor": "3,00", "alvos": []map[string]any{{"item_id": k.zerado, "quantidade": "1"}}}), 201)
	ver := func(quando string) {
		r := k.vendedor.do("GET", "/v1/campo/regras", nil)
		expect(t, r, 200)
		cat := k.vendedor.do("GET", "/v1/campo/catalogo", nil)
		conf := k.vendedor.do("POST", "/v1/campo/conferir", map[string]any{"cliente_id": k.x.cliente, "data": time.Now().Format("2006-01-02"),
			"itens": []map[string]any{{"item_id": k.zerado, "quantidade": "1"}}})
		t.Errorf("PROBE E %s: promos=%v | in catalog=%v | conferir %d %.300s", quando, r.M()["promocoes"], contemNome(nomesCampo(cat), "Cabo com saldo"), conf.Status, conf.Body)
	}
	ver("with stock")
	h.sysExec(t, `UPDATE item_lojas SET atual = 0 WHERE item_id = $1`, uuid.MustParse(k.zerado))
	ver("stock zero")
	_ = context.Background
}
