package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// LX-08: contagem de estoque (inventário) por leitor, cega, com compensação das vendas no meio, aprovação da diferença grande e desfazer em 24 h.
// O arroz nasce com saldo 8 e custo final R$ 12,00 (produto()).

var chaveContagem atomic.Int64

func chaveC() string { return fmt.Sprintf("k-%d-%d", time.Now().UnixNano(), chaveContagem.Add(1)) }

type cenarioContagem struct {
	h        *harness
	c        *client // administrador
	b        base
	arroz    string
	contador *client // só estoque.contagens.contar
}

func montarContagem(t *testing.T, h *harness, nome string) cenarioContagem {
	t.Helper()
	c, _ := h.empresa(nome)
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Arroz", nil))
	expect(t, r, 201)
	x := cenarioContagem{h: h, c: c, b: b, arroz: r.M()["id"].(string)}
	x.contador = usuarioComLojas(t, h, c, "Contador", []string{"estoque.contagens.contar"}, []string{b.loja})
	return x
}

func (x cenarioContagem) abrir(t *testing.T, nome string) string {
	t.Helper()
	r := x.c.do("POST", "/v1/contagens", map[string]any{"nome": nome, "area": "Corredor 1"})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (x cenarioContagem) ler(t *testing.T, quem *client, contagem, item, qtd string, extra map[string]any) resp {
	t.Helper()
	body := map[string]any{"item_id": item, "quantidade": qtd, "chave": chaveC()}
	for k, v := range extra {
		body[k] = v
	}
	return quem.do("POST", "/v1/contagens/"+contagem+"/leituras", body)
}

func (x cenarioContagem) produto(t *testing.T, nome string, saldo, custo string) string {
	t.Helper()
	r := x.c.do("POST", "/v1/produtos", produto(x.b, nome, map[string]any{"custo": custo, "despesas_acessorias": "0",
		"lojas": []map[string]any{{"loja_id": x.b.loja, "atual": saldo}}}))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (x cenarioContagem) saida(t *testing.T, item, qtd string) {
	t.Helper()
	expect(t, x.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": item, "quantidade": qtd}}}), 201)
}

func (x cenarioContagem) detalhe(t *testing.T, id string) map[string]any {
	t.Helper()
	r := x.c.do("GET", "/v1/contagens/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

func itemContado(t *testing.T, det map[string]any, item string) map[string]any {
	t.Helper()
	for _, i := range det["itens"].([]any) {
		if m := i.(map[string]any); m["item_id"] == item {
			return m
		}
	}
	t.Fatalf("produto %s não está na contagem: %v", item, det["itens"])
	return nil
}

func origensMov(t *testing.T, c *client, item string) []string {
	t.Helper()
	var mov struct {
		Lojas []struct{ Itens []map[string]any }
	}
	c.do("GET", "/v1/produtos/"+item+"/movimentacoes", nil).JSON(&mov)
	var out []string
	for _, m := range mov.Lojas[0].Itens {
		out = append(out, m["origem"].(string))
	}
	return out
}

// semSaldo falha se a resposta (a qualquer profundidade) tiver um campo que revele o saldo ou a proposta do sistema.
func semSaldo(t *testing.T, quem string, corpo []byte) {
	t.Helper()
	var v any
	if err := json.Unmarshal(corpo, &v); err != nil {
		t.Fatalf("%s: JSON inválido: %v", quem, err)
	}
	proibidos := map[string]bool{"saldo": true, "saldo_bip": true, "atual": true, "estoque": true, "vendido_meio": true, "ajuste": true, "contado": true, "minimo": true, "estoque_total": true, "valor": true, "custo_unit": true}
	var anda func(any)
	anda = func(x any) {
		switch y := x.(type) {
		case map[string]any:
			for k, f := range y {
				if proibidos[k] {
					t.Errorf("%s: a resposta traz «%s» (contagem cega): %s", quem, k, corpo)
				}
				anda(f)
			}
		case []any:
			for _, f := range y {
				anda(f)
			}
		}
	}
	anda(v)
}

func TestContagemCompensaVendaNoMeioFechaEDesfaz(t *testing.T) {
	h := setup(t)
	x := montarContagem(t, h, "Contagem Fluxo")
	id := x.abrir(t, "Inventário de novembro")
	if d := x.detalhe(t, id); d["numero"].(float64) != 1 || d["status"] != "aberta" || d["area"] != "Corredor 1" {
		t.Fatalf("contagem aberta: %v", d)
	}
	// o sistema tem 8; a pessoa conta 7 na prateleira
	r := x.ler(t, x.contador, id, x.arroz, "7", nil)
	expect(t, r, 201)
	if r.M()["repetida"] != false || r.M()["quantidade"] != "7" || r.M()["nome"] != "Arroz" {
		t.Fatalf("recibo: %s", r.Body)
	}
	// Depois do bip, a venda concretizada baixa 3 unidades (o sistema passa a 5).
	cliente := x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da contagem"})
	expect(t, cliente, 201)
	venda := x.c.do("POST", "/v1/vendas", map[string]any{
		"cliente_id": cliente.M()["id"], "data": relogioFixo(t).Format(time.DateOnly), "condicao": "sem",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "3"}},
	})
	expect(t, venda, 201)
	if s := saldo(t, x.c, x.b.loja, x.arroz); s != "5" {
		t.Fatalf("saldo depois da venda: %s", s)
	}
	it := itemContado(t, x.detalhe(t, id), x.arroz)
	// no bip eram 8, foram 3 no meio, contou 7: a falta é de 1 (e não de 2)
	if it["saldo_bip"] != "8" || it["vendido_meio"] != "3" || it["contado"] != "7" || it["ajuste"] != "-1" || it["valor"] != "-12.00" || it["precisa_aprovacao"] != false {
		t.Fatalf("proposta: %v", it)
	}
	r = x.c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{})
	expect(t, r, 200)
	if r.M()["status"] != "fechada" || r.M()["com_diferenca"].(float64) != 1 || r.M()["perda"] != "-12.00" || r.M()["pode_desfazer"] != true {
		t.Fatalf("fechada: %s", r.Body)
	}
	if s := saldo(t, x.c, x.b.loja, x.arroz); s != "4" {
		t.Fatalf("saldo depois de fechar: %s (esperava 5 − 1 = 4: a venda continua descontada)", s)
	}
	if o := origensMov(t, x.c, x.arroz); o[len(o)-1] != "contagem" {
		t.Fatalf("movimentos: %v", o)
	}
	// fechada: a mesma proposta fica guardada e não muda com vendas depois
	x.saida(t, x.arroz, "1")
	if it := itemContado(t, x.detalhe(t, id), x.arroz); it["saldo_bip"] != "8" || it["ajuste"] != "-1" || it["situacao"] != "ajustada" {
		t.Fatalf("contagem fechada: %v", it)
	}
	expect(t, x.c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{}), 409)
	// desfazer estorna só a diferença: o saldo sobe 1 e a venda depois continua
	r = x.c.do("POST", "/v1/contagens/"+id+"/desfazer", nil)
	expect(t, r, 200)
	if r.M()["status"] != "desfeita" || r.M()["pode_desfazer"] != false {
		t.Fatalf("desfeita: %s", r.Body)
	}
	if s := saldo(t, x.c, x.b.loja, x.arroz); s != "4" { // 4 − 1 (venda) + 1 (estorno)
		t.Fatalf("saldo depois de desfazer: %s", s)
	}
	if o := origensMov(t, x.c, x.arroz); o[len(o)-1] != "estorno_contagem" {
		t.Fatalf("movimentos: %v", o)
	}
	if it := itemContado(t, x.detalhe(t, id), x.arroz); it["situacao"] != "desfeita" {
		t.Fatalf("item desfeito: %v", it)
	}
	expect(t, x.c.do("POST", "/v1/contagens/"+id+"/desfazer", nil), 409)
	// o número da contagem segue por loja
	if n := x.c.do("POST", "/v1/contagens", map[string]any{"nome": "Outra"}).M()["numero"].(float64); n != 2 {
		t.Fatalf("numeração: %v", n)
	}
}

func TestContagemDesfazerSoEm24Horas(t *testing.T) {
	h := setup(t)
	x := montarContagem(t, h, "Contagem 24h")
	id := x.abrir(t, "Prazo")
	expect(t, x.ler(t, x.contador, id, x.arroz, "7", nil), 201)
	expect(t, x.c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{}), 200)
	d := x.detalhe(t, id)
	ate, _ := time.Parse(time.RFC3339Nano, d["desfazer_ate"].(string))
	if ate.Before(time.Now().Add(23*time.Hour)) || ate.After(time.Now().Add(25*time.Hour)) {
		t.Fatalf("desfazer_ate: %v", d["desfazer_ate"])
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE contagens SET fechada_em = now() - interval '25 hours' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if x.detalhe(t, id)["pode_desfazer"] != false {
		t.Fatal("passou das 24 h")
	}
	r := x.c.do("POST", "/v1/contagens/"+id+"/desfazer", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "24 horas") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if s := saldo(t, x.c, x.b.loja, x.arroz); s != "7" {
		t.Fatalf("o ajuste fica: %s", s)
	}
}

func TestContagemDiferencaGrandePedeAprovacaoDoGerente(t *testing.T) {
	h := setup(t)
	x := montarContagem(t, h, "Contagem Aprovacao")
	id := x.abrir(t, "Aprovação")
	// 8 no sistema, contou 2: falta de 75 %
	expect(t, x.ler(t, x.contador, id, x.arroz, "2", nil), 201)
	// 1000 no sistema a R$ 12: faltar 15 é só 1,5 %, mas são R$ 180 (mais de R$ 100)
	caro := x.produto(t, "Parafuso", "1000", "12")
	expect(t, x.ler(t, x.contador, id, caro, "985", nil), 201)
	// 1000 a R$ 12: faltar 5 é R$ 60 e 0,5 %: passa sem aprovação
	barato := x.produto(t, "Prego", "1000", "12")
	expect(t, x.ler(t, x.contador, id, barato, "995", nil), 201)

	d := x.detalhe(t, id)
	if d["pendentes_aprovacao"].(float64) != 2 || itemContado(t, d, x.arroz)["situacao"] != "aprovar" || itemContado(t, d, caro)["situacao"] != "aprovar" || itemContado(t, d, barato)["precisa_aprovacao"] != false {
		t.Fatalf("pendências: %v", d)
	}
	reg := d["regra"].(map[string]any)
	if reg["limite_pct"].(float64) != 20 || reg["limite_valor"].(float64) != 100 {
		t.Fatalf("regra: %v", reg)
	}
	r := x.c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "aprovação do gerente") {
		t.Fatalf("recusa: %s", r.Body)
	}
	if saldo(t, x.c, x.b.loja, x.arroz) != "8" {
		t.Fatal("recusada: nada foi lançado")
	}
	// quem conta não aprova
	expect(t, x.contador.do("POST", "/v1/contagens/"+id+"/aprovar", map[string]any{"item_id": x.arroz}), 403)
	// produto dentro do limite não precisa de aprovação
	expect(t, x.c.do("POST", "/v1/contagens/"+id+"/aprovar", map[string]any{"item_id": barato}), 422)
	// o gerente aprova o arroz; falta o parafuso
	r = x.c.do("POST", "/v1/contagens/"+id+"/aprovar", map[string]any{"item_id": x.arroz})
	expect(t, r, 200)
	if it := itemContado(t, r.M(), x.arroz); it["aprovado"] != true || it["situacao"] != "diferenca" || it["aprovado_por"] == "" {
		t.Fatalf("aprovado: %v", it)
	}
	expect(t, x.c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{}), 409)
	// Inclusive uma substituição pelo mesmo total invalida a aprovação: a hora do novo bip pode mudar o saldo de referência.
	expect(t, x.ler(t, x.contador, id, x.arroz, "2", map[string]any{"modo": "substituir"}), 201)
	if itemContado(t, x.detalhe(t, id), x.arroz)["aprovado"] != false {
		t.Fatal("uma nova leitura com o mesmo total mantém a aprovação antiga")
	}
	// contar mais uma unidade do arroz derruba a aprovação (ela vale para o que o gerente viu)
	expect(t, x.ler(t, x.contador, id, x.arroz, "1", nil), 201)
	if itemContado(t, x.detalhe(t, id), x.arroz)["situacao"] != "aprovar" {
		t.Fatal("a aprovação deveria cair depois de outra leitura")
	}
	// fechar aprovando junto, pelo gerente logado
	r = x.c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{"aprovar_divergencias": true})
	expect(t, r, 200)
	for item, esperado := range map[string]string{x.arroz: "3", caro: "985", barato: "995"} {
		if s := saldo(t, x.c, x.b.loja, item); s != esperado {
			t.Errorf("saldo de %s: %s, esperava %s", item, s, esperado)
		}
	}
	if it := itemContado(t, x.detalhe(t, id), caro); it["aprovado"] != true {
		t.Fatalf("o fechamento registra quem aprovou: %v", it)
	}
}

func TestContagemRecontagemSubstituirERelogio(t *testing.T) {
	h := setup(t)
	x := montarContagem(t, h, "Contagem Recontagem")
	id := x.abrir(t, "Recontagem")
	expect(t, x.ler(t, x.contador, id, x.arroz, "3", nil), 201)
	expect(t, x.ler(t, x.contador, id, x.arroz, "2", nil), 201)
	if it := itemContado(t, x.detalhe(t, id), x.arroz); it["contado"] != "5" || it["leituras"].(float64) != 2 {
		t.Fatalf("somar: %v", it)
	}
	expect(t, x.ler(t, x.contador, id, x.arroz, "7", map[string]any{"modo": "substituir"}), 201)
	if it := itemContado(t, x.detalhe(t, id), x.arroz); it["contado"] != "7" {
		t.Fatalf("substituir: %v", it)
	}
	// o gerente pede para recontar: o contador vê a lista (sem saldo) e o que contou antes deixa de valer
	r := x.c.do("POST", "/v1/contagens/"+id+"/recontagem", map[string]any{"item_ids": []string{x.arroz}})
	expect(t, r, 200)
	if it := itemContado(t, r.M(), x.arroz); it["recontagem"] != true || it["contado"] != "" {
		t.Fatalf("recontagem pedida: %v", it)
	}
	m := x.contador.do("GET", "/v1/contagens/"+id+"/minhas", nil)
	expect(t, m, 200)
	semSaldo(t, "minhas", m.Body)
	if rec := m.M()["recontar"].([]any); len(rec) != 1 || rec[0].(map[string]any)["nome"] != "Arroz" {
		t.Fatalf("recontar: %s", m.Body)
	}
	// com a recontagem pedida e ainda não feita, não fecha
	expect(t, x.c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{}), 409)
	// o relógio do aparelho está 2 h atrasado: a hora do bip é corrigida pela diferença do envio
	atrasado := time.Now().Add(-2 * time.Hour)
	expect(t, x.ler(t, x.contador, id, x.arroz, "8", map[string]any{"lida_em": atrasado.Format(time.RFC3339Nano), "enviado_em": atrasado.Format(time.RFC3339Nano)}), 201)
	it := itemContado(t, x.detalhe(t, id), x.arroz)
	lido, _ := time.Parse(time.RFC3339Nano, it["lido_em"].(string))
	if it["contado"] != "8" || it["recontagem"] != true || distancia(lido, time.Now()) > 5*time.Second {
		t.Fatalf("depois da recontagem: %v (lido em %v)", it, lido)
	}
	// relógio adiantado: nunca fica no futuro
	futuro := time.Now().Add(3 * time.Hour)
	expect(t, x.ler(t, x.contador, id, x.arroz, "1", map[string]any{"modo": "substituir", "lida_em": futuro.Format(time.RFC3339Nano)}), 201)
	lido, _ = time.Parse(time.RFC3339Nano, itemContado(t, x.detalhe(t, id), x.arroz)["lido_em"].(string))
	if lido.After(time.Now()) {
		t.Fatalf("hora no futuro: %v", lido)
	}
}

func distancia(a, b time.Time) time.Duration {
	if a.After(b) {
		return a.Sub(b)
	}
	return b.Sub(a)
}

// Sem sinal: o aparelho repete o envio com a mesma chave (e a leitura já estava gravada) e sobe leituras de antes de uma venda feita no meio.
func TestContagemOfflineIdempotenteECompensaPelaHoraDoBip(t *testing.T) {
	h := setup(t)
	x := montarContagem(t, h, "Contagem Offline")
	id := x.abrir(t, "Offline")
	bip := time.Now().Add(-30 * time.Second)
	corpo := map[string]any{"item_id": x.arroz, "quantidade": "6", "chave": "chave-fixa-1", "lida_em": bip.Format(time.RFC3339Nano), "enviado_em": time.Now().Format(time.RFC3339Nano)}
	r := x.contador.do("POST", "/v1/contagens/"+id+"/leituras", corpo)
	expect(t, r, 201)
	primeira := r.M()["id"]
	// a venda aconteceu depois do bip (mas antes de o aparelho conseguir subir)
	x.saida(t, x.arroz, "2")
	// o envio se repete: mesma leitura, nada duplicado
	r = x.contador.do("POST", "/v1/contagens/"+id+"/leituras", corpo)
	expect(t, r, 201)
	if r.M()["repetida"] != true || r.M()["id"] != primeira {
		t.Fatalf("repetição: %s", r.Body)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM contagem_leituras WHERE contagem_id = $1`, id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("leituras gravadas: %d %v", n, err)
	}
	// 8 no bip, vendeu 2 depois, contou 6 no bip: bateu (a venda não vira falta)
	it := itemContado(t, x.detalhe(t, id), x.arroz)
	if it["saldo_bip"] != "8" || it["vendido_meio"] != "2" || it["ajuste"] != "-2" {
		t.Fatalf("proposta: %v", it)
	}
	// quantidade inválida
	expect(t, x.ler(t, x.contador, id, x.arroz, "-1", nil), 422)
	expect(t, x.ler(t, x.contador, id, x.arroz, "abc", nil), 422)
	// fechada a contagem, a leitura nova é recusada (vai para revisão no aparelho), mas a repetição de uma que já chegou continua respondendo
	expect(t, x.c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{}), 409) // −2 de 8 = 25 %: precisa de aprovação
	expect(t, x.c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{"aprovar_divergencias": true}), 200)
	expect(t, x.ler(t, x.contador, id, x.arroz, "1", nil), 409)
	r = x.contador.do("POST", "/v1/contagens/"+id+"/leituras", corpo)
	expect(t, r, 201)
	if r.M()["repetida"] != true {
		t.Fatalf("repetição depois de fechar: %s", r.Body)
	}
	if s := saldo(t, x.c, x.b.loja, x.arroz); s != "4" { // 8 −2 (venda) − 2 (falta) = 4
		t.Fatalf("saldo final: %s", s)
	}
}

func TestContagemCegaNaoMostraSaldoParaQuemConta(t *testing.T) {
	h := setup(t)
	x := montarContagem(t, h, "Contagem Cega")
	id := x.abrir(t, "Cega")
	barras := ean("789100010010")
	r := x.c.do("POST", "/v1/produtos", produto(x.b, "Feijão", map[string]any{"codigo_barras": barras}))
	expect(t, r, 201)
	feijao := r.M()["id"].(string)

	// o contador acha o produto pelo código e pelo nome, sem saldo
	r = x.contador.do("GET", "/v1/contagens/"+id+"/produto?codigo="+barras, nil)
	expect(t, r, 200)
	semSaldo(t, "produto por código", r.Body)
	var achados []map[string]any
	r.JSON(&achados)
	if len(achados) != 1 || achados[0]["item_id"] != feijao || achados[0]["fator"] != "1" {
		t.Fatalf("produto: %s", r.Body)
	}
	// o código da caixa traz o fator: o aparelho conta caixas e multiplica
	expect(t, x.c.do("POST", "/v1/produtos/"+x.arroz+"/embalagens", emb("Fardo com 12", "FD", "12", ean("789100010027"), nil)), 201)
	r = x.contador.do("GET", "/v1/contagens/"+id+"/produto?codigo="+ean("789100010027"), nil)
	expect(t, r, 200)
	semSaldo(t, "produto por código de embalagem", r.Body)
	var fardo []map[string]any
	r.JSON(&fardo)
	if len(fardo) != 1 || fardo[0]["item_id"] != x.arroz || fardo[0]["fator"] != "12" || fardo[0]["embalagem_sigla"] != "FD" {
		t.Fatalf("embalagem: %s", r.Body)
	}
	r = x.contador.do("GET", "/v1/contagens/"+id+"/produto?q=arroz", nil)
	expect(t, r, 200)
	semSaldo(t, "produto por nome", r.Body)
	expect(t, x.contador.do("GET", "/v1/contagens/"+id+"/produto?codigo=0000", nil), 200)

	r = x.ler(t, x.contador, id, x.arroz, "7", nil)
	expect(t, r, 201)
	semSaldo(t, "recibo da leitura", r.Body)
	r = x.contador.do("GET", "/v1/contagens/"+id+"/minhas", nil)
	expect(t, r, 200)
	semSaldo(t, "minhas leituras", r.Body)
	r = x.contador.do("GET", "/v1/contagens/abertas", nil)
	expect(t, r, 200)
	semSaldo(t, "contagens abertas", r.Body)
	if !strings.Contains(string(r.Body), "Cega") {
		t.Fatalf("abertas: %s", r.Body)
	}

	// e não consegue ver a proposta, a lista nem mexer na contagem
	for _, rota := range [][2]string{{"GET", "/v1/contagens"}, {"GET", "/v1/contagens/" + id}} {
		expect(t, x.contador.do(rota[0], rota[1], nil), 403)
	}
	expect(t, x.contador.do("POST", "/v1/contagens", map[string]any{"nome": "Minha"}), 403)
	for _, acao := range []string{"fechar", "desfazer", "cancelar"} {
		expect(t, x.contador.do("POST", "/v1/contagens/"+id+"/"+acao, map[string]any{}), 403)
	}
	expect(t, x.contador.do("POST", "/v1/contagens/"+id+"/recontagem", map[string]any{"item_ids": []string{x.arroz}}), 403)
	// quem só vê (gerência sem poder de fechar) enxerga a proposta mas não conta nem fecha
	ver := usuarioComLojas(t, h, x.c, "Gerente que so ve", []string{"estoque.contagens.ver"}, []string{x.b.loja})
	expect(t, ver.do("GET", "/v1/contagens/"+id, nil), 200)
	expect(t, ver.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{}), 403)
	expect(t, x.ler(t, ver, id, x.arroz, "1", nil), 403)
	// sem a permissão nenhuma
	nada := usuarioComLojas(t, h, x.c, "Sem contagem", []string{"estoque.ajustes.ver"}, []string{x.b.loja})
	expect(t, nada.do("GET", "/v1/contagens/abertas", nil), 403)
	expect(t, x.ler(t, nada, id, x.arroz, "1", nil), 403)
}

func TestContagemProdutoComVariacoesPedeAVariacao(t *testing.T) {
	h := setup(t)
	x := montarContagem(t, h, "Contagem Variacao")
	id := x.abrir(t, "Variações")
	r := x.c.do("POST", "/v1/produtos", produto(x.b, "Sabonete", map[string]any{"codigo": "SAB", "possui_variacoes": true,
		"variacoes": []map[string]any{
			{"variacao": "Coco", "estoque": []map[string]any{{"loja_id": x.b.loja, "atual": "3"}}},
			{"variacao": "Limão", "estoque": []map[string]any{{"loja_id": x.b.loja, "atual": "4"}}},
		}}))
	expect(t, r, 201)
	pai := r.M()["id"].(string)
	vs := r.M()["variacoes"].([]any)
	coco := vs[0].(map[string]any)["id"].(string)
	// o código do produto traz as variações; o pai não entra na contagem
	r = x.contador.do("GET", "/v1/contagens/"+id+"/produto?codigo=SAB", nil)
	expect(t, r, 200)
	var achados []map[string]any
	r.JSON(&achados)
	if len(achados) != 2 || achados[0]["variacao"] != "Coco" || achados[1]["variacao"] != "Limão" {
		t.Fatalf("variações: %s", r.Body)
	}
	expect(t, x.ler(t, x.contador, id, pai, "1", nil), 422)
	expect(t, x.ler(t, x.contador, id, coco, "2", nil), 201)
	if it := itemContado(t, x.detalhe(t, id), coco); it["saldo_bip"] != "3" || it["ajuste"] != "-1" || it["variacao"] != "Coco" {
		t.Fatalf("variação: %v", it)
	}
	// serviço e produto que não movimenta estoque não entram
	r = x.c.do("POST", "/v1/servicos", map[string]any{"nome": "Instalação", "custo": "10", "valor_venda": "50,00", "lojas": []map[string]any{{"loja_id": x.b.loja}}})
	expect(t, r, 201)
	expect(t, x.ler(t, x.contador, id, r.M()["id"].(string), "1", nil), 422)
}

func TestContagemCancelarNaoLancaNada(t *testing.T) {
	h := setup(t)
	x := montarContagem(t, h, "Contagem Cancela")
	id := x.abrir(t, "Cancelar")
	expect(t, x.ler(t, x.contador, id, x.arroz, "1", nil), 201)
	expect(t, x.c.do("POST", "/v1/contagens/"+id+"/cancelar", nil), 200)
	if saldo(t, x.c, x.b.loja, x.arroz) != "8" {
		t.Fatal("cancelar não mexe no estoque")
	}
	expect(t, x.ler(t, x.contador, id, x.arroz, "1", nil), 409)
	expect(t, x.c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{}), 409)
	var lista struct {
		Total int
		Items []map[string]any
	}
	x.c.do("GET", "/v1/contagens?status=cancelada", nil).JSON(&lista)
	if lista.Total != 1 || lista.Items[0]["status"] != "cancelada" {
		t.Fatalf("lista: %+v", lista)
	}
}

func TestContagemMCP(t *testing.T) {
	h := setup(t)
	x := montarContagem(t, h, "Contagem MCP")
	// só escrita: conta, mas não enxerga a proposta
	contador, _ := novoAgente(t, h, x.c, "Agente contador", "mcp:write")
	gerente, _ := novoAgente(t, h, x.c, "Agente gerente", "mcp:read", "mcp:write")
	r := gerente.chama("abrir_contagem", map[string]any{"nome": "Pelo agente"})
	if r.IsError {
		t.Fatalf("abrir_contagem: %s", textoMCP(r))
	}
	id := r.StructuredContent.(map[string]any)["id"].(string)

	for _, ferramenta := range []string{"listar_contagens_abertas", "minhas_leituras_contagem"} {
		args := map[string]any{}
		if ferramenta == "minhas_leituras_contagem" {
			args["contagem_id"] = id
		}
		if r := contador.chama(ferramenta, args); r.IsError {
			t.Fatalf("%s: %s", ferramenta, textoMCP(r))
		} else {
			semSaldo(t, ferramenta, []byte(textoMCP(r)))
		}
	}
	r = contador.chama("achar_produto_contagem", map[string]any{"contagem_id": id, "busca": "arroz"})
	if r.IsError || !strings.Contains(textoMCP(r), "Arroz") {
		t.Fatalf("achar_produto_contagem: %s", textoMCP(r))
	}
	semSaldo(t, "achar_produto_contagem", []byte(textoMCP(r)))
	chave := chaveC()
	r = contador.chama("registrar_leitura_contagem", map[string]any{"contagem_id": id, "item_id": x.arroz, "quantidade": "7", "chave": chave})
	if r.IsError || !strings.Contains(textoMCP(r), `"quantidade":"7"`) {
		t.Fatalf("registrar_leitura_contagem: %s", textoMCP(r))
	}
	semSaldo(t, "registrar_leitura_contagem", []byte(textoMCP(r)))
	r = contador.chama("registrar_leitura_contagem", map[string]any{"contagem_id": id, "item_id": x.arroz, "quantidade": "7", "chave": chave})
	if r.IsError || !strings.Contains(textoMCP(r), `"repetida":true`) {
		t.Fatalf("a mesma chave não duplica: %s", textoMCP(r))
	}
	// quem só escreve não vê a proposta nem a lista
	for _, ferramenta := range []string{"ver_contagem", "listar_contagens"} {
		args := map[string]any{}
		if ferramenta == "ver_contagem" {
			args["contagem_id"] = id
		}
		if r := contador.chama(ferramenta, args); !r.IsError || !strings.Contains(textoMCP(r), "permissão") {
			t.Fatalf("%s deveria recusar a chave que só conta: %s", ferramenta, textoMCP(r))
		}
	}
	// a chave de leitura e escrita vê a proposta (com o saldo) e fecha
	r = gerente.chama("ver_contagem", map[string]any{"contagem_id": id})
	if r.IsError || !strings.Contains(textoMCP(r), `"saldo_bip":"8"`) {
		t.Fatalf("ver_contagem: %s", textoMCP(r))
	}
	r = gerente.chama("fechar_contagem", map[string]any{"contagem_id": id})
	if r.IsError {
		t.Fatalf("fechar_contagem: %s", textoMCP(r))
	}
	if s := saldo(t, x.c, x.b.loja, x.arroz); s != "7" {
		t.Fatalf("saldo depois de fechar: %s", s)
	}
	if r := gerente.chama("desfazer_contagem", map[string]any{"contagem_id": id}); r.IsError {
		t.Fatalf("desfazer_contagem: %s", textoMCP(r))
	}
	if s := saldo(t, x.c, x.b.loja, x.arroz); s != "8" {
		t.Fatalf("saldo depois de desfazer: %s", s)
	}
	// diferença grande: o agente não aprova (nem existe ferramenta para isso) e o fechamento é recusado
	id2 := gerente.chama("abrir_contagem", map[string]any{"nome": "Grande"}).StructuredContent.(map[string]any)["id"].(string)
	expect(t, x.ler(t, x.contador, id2, x.arroz, "2", nil), 201)
	if r := gerente.chama("fechar_contagem", map[string]any{"contagem_id": id2}); !r.IsError || !strings.Contains(textoMCP(r), "aprovação do gerente") {
		t.Fatalf("fechar com diferença grande: %s", textoMCP(r))
	}
	lista, err := gerente.s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range lista.Tools {
		if strings.Contains(f.Name, "aprovar_diferenca") || strings.Contains(f.Name, "aprovar_contagem") {
			t.Fatalf("o MCP não pode aprovar: %s", f.Name)
		}
	}
	if s := saldo(t, x.c, x.b.loja, x.arroz); s != "8" {
		t.Fatalf("saldo: %s", s)
	}
}

// Tabelas novas: uma empresa não vê, nem mexe, nas contagens da outra, e o banco recusa linha cruzada (FK composta).
func TestIsolamentoContagens(t *testing.T) {
	h := setup(t)
	a := montarContagem(t, h, "Mercado Contagem A")
	b := montarContagem(t, h, "Mercado Contagem B")
	idA := a.abrir(t, "Contagem da A")
	expect(t, a.ler(t, a.contador, idA, a.arroz, "7", nil), 201)
	idB := b.abrir(t, "Contagem da B")

	expect(t, b.c.do("GET", "/v1/contagens/"+idA, nil), 404)
	expect(t, b.contador.do("GET", "/v1/contagens/"+idA+"/minhas", nil), 404)
	expect(t, b.ler(t, b.contador, idA, b.arroz, "1", nil), 404)
	expect(t, b.c.do("POST", "/v1/contagens/"+idA+"/fechar", map[string]any{}), 404)
	expect(t, b.c.do("POST", "/v1/contagens/"+idA+"/cancelar", nil), 404)
	expect(t, b.c.do("POST", "/v1/contagens/"+idA+"/recontagem", map[string]any{"item_ids": []string{a.arroz}}), 404)
	// o produto de A numa contagem de B é recusado
	expect(t, b.ler(t, b.contador, idB, a.arroz, "1", nil), 422)
	var lista struct{ Total int }
	b.c.do("GET", "/v1/contagens", nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("B vê só a sua: %d", lista.Total)
	}
	// o papel da aplicação, sem empresa, não enxerga nenhuma linha
	for _, tabela := range []string{"contagens", "contagem_leituras", "contagem_itens"} {
		var n int
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s sem empresa: %d %v", tabela, n, err)
		}
	}
	// a FK composta barra uma leitura com o tenant de B e a contagem de A
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO contagem_leituras (id, tenant_id, contagem_id, item_id, quantidade, lida_em, chave)
		SELECT gen_random_uuid(), (SELECT id FROM tenants WHERE nome = 'Mercado Contagem B'), $1, $2, 1, now(), 'x'`, idA, a.arroz)
	if err == nil {
		t.Fatal("a FK composta (tenant_id, contagem_id) tem de recusar contagem de outra empresa")
	}
	_, err = h.db.Sys.Exec(context.Background(), `INSERT INTO contagens (id, tenant_id, loja_id, numero, nome)
		SELECT gen_random_uuid(), (SELECT id FROM tenants WHERE nome = 'Mercado Contagem B'), $1, 99, 'x'`, a.b.loja)
	if err == nil {
		t.Fatal("a FK composta (tenant_id, loja_id) tem de recusar loja de outra empresa")
	}
}

func TestContagemRespeitaAsLojasDaPessoa(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Contagem Lojas")
	r := x.adminB.do("POST", "/v1/contagens", map[string]any{"nome": "Contagem da B"})
	expect(t, r, 201)
	idB := r.M()["id"].(string)
	b := base{loja: x.lojaB}
	_ = b
	ehProblema403(t, x.soA.do("GET", "/v1/contagens?loja_id="+x.lojaB, nil), "lista da B")
	ehProblema403(t, x.soA.do("GET", "/v1/contagens/abertas?loja_id="+x.lojaB, nil), "abertas da B")
	ehProblema403(t, x.soA.do("POST", "/v1/contagens", map[string]any{"nome": "Na B", "loja_id": x.lojaB}), "abrir na B")
	ehProblema403(t, x.soA.do("GET", "/v1/contagens/"+idB, nil), "ver a da B")
	ehProblema403(t, x.soA.do("GET", "/v1/contagens/"+idB+"/minhas", nil), "minhas da B")
	ehProblema403(t, x.soA.do("POST", "/v1/contagens/"+idB+"/fechar", map[string]any{}), "fechar a da B")
	ehProblema403(t, x.soA.do("POST", "/v1/contagens/"+idB+"/cancelar", nil), "cancelar a da B")
	expect(t, x.ambas.do("GET", "/v1/contagens/"+idB, nil), 200)
	expect(t, x.soA.do("POST", "/v1/contagens", map[string]any{"nome": "Na A"}), 201)
}
