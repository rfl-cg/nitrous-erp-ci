package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
)

// CAMPO-04: o segundo «Concluir» da mesma execução só passa quando manda o mesmo conteúdo (reenvio da fila sem sinal).
// Conteúdo diferente é recusado com 409 e o que já foi concluído continua como estava.
func TestMiudos58ExecucaoConcluidaNaoAceitaOutroConteudo(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Miudos 58 Exec")
	camp, it := campanhaExec(t, c)
	exec := uuid.NewString()
	entrada := func(nota string, resp []map[string]any) map[string]any {
		agora := time.Now().UTC().Format(time.RFC3339Nano)
		return map[string]any{"id": exec, "campanha_id": camp, "cliente_id": c.clientes[0], "status": "concluida",
			"iniciada_em": agora, "concluida_em": agora, "respostas": resp, "nota": nota}
	}
	expect(t, c.vend.do("POST", "/v1/campo/execucoes", entrada("Prateleira vazia", respostasExec(it, "Ponta de gôndola da campanha"))), 200)

	// o mesmo conteúdo, com outra hora, outra ordem, o preço escrito de outro jeito e espaços nas pontas
	igual := respostasExec(it, "Ponta de gôndola da campanha")
	igual[2]["valor_num"] = "14.9"
	slices.Reverse(igual)
	r := c.vend.do("POST", "/v1/campo/execucoes", entrada("  Prateleira vazia ", igual))
	expect(t, r, 200)
	if r.M()["status"] != "concluida" || len(r.M()["respostas"].([]any)) != 5 {
		t.Fatalf("reenvio igual: %s", r.Body)
	}

	outroPreco := respostasExec(it, "Ponta de gôndola da campanha")
	outroPreco[2]["valor_num"] = "15,90"
	for nome, corpo := range map[string]map[string]any{
		"preço":            entrada("Prateleira vazia", outroPreco),
		"presença":         entrada("Prateleira vazia", respostasExec(it, "Material de ponto de venda")),
		"resposta a menos": entrada("Prateleira vazia", respostasExec(it, "Ponta de gôndola da campanha")[1:]),
		"nota":             entrada("Outra observação", respostasExec(it, "Ponta de gôndola da campanha")),
	} {
		r := c.vend.do("POST", "/v1/campo/execucoes", corpo)
		if r.Status != 409 || !strings.Contains(string(r.Body), "já foi concluída") {
			t.Fatalf("%s: esperava 409, veio %d %s", nome, r.Status, r.Body)
		}
	}
	g := c.vend.do("GET", "/v1/crm-campo/execucoes/"+exec, nil)
	expect(t, g, 200)
	if g.M()["nota"] != "Prateleira vazia" || g.M()["ausentes"] != float64(1) || !strings.Contains(string(g.Body), "14.90") {
		t.Fatalf("o que estava concluído mudou: %s", g.Body)
	}
}

// campo-54: o aparelho não recebe o alvo (id e preço fixo) de produto que o vendedor restrito não vê.
func TestMiudos58RegrasDoCampoSoComAlvosVisiveis(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Alvos Campo")
	c := k.dono
	semSaldo := produto(k.x.b, "Guardado sem saldo", nil)
	semSaldo["lojas"] = []map[string]any{{"loja_id": k.x.b.loja, "minimo": "0", "maximo": "10", "atual": "0"}}
	r := c.do("POST", "/v1/produtos", semSaldo)
	expect(t, r, 201)
	oculto := r.M()["id"].(string)

	alvos := func(ids ...string) []map[string]any {
		var out []map[string]any
		for _, id := range ids {
			out = append(out, map[string]any{"item_id": id, "quantidade": "1"})
		}
		return out
	}
	criar := func(nome, tipo, valor string, prioridade int, a []map[string]any) {
		expect(t, c.do("POST", "/v1/promocoes", map[string]any{"nome": nome, "tipo": tipo, "escopo": "item", "valor": valor, "prioridade": prioridade, "alvos": a}), 201)
	}
	criar("Só oculto", "preco_fixo", "3,33", 1, alvos(oculto))
	criar("Misto", "preco_fixo", "4,44", 2, alvos(k.x.arroz, oculto, k.x.coco))
	criar("Kit", "combo", "20,00", 3, alvos(k.x.copo, oculto))

	regras := func(cl *client) (map[string][]string, string) {
		t.Helper()
		r := cl.do("GET", "/v1/campo/regras", nil)
		expect(t, r, 200)
		var out struct {
			Promocoes []struct {
				Nome  string
				Alvos []struct {
					ItemID  string `json:"item_id"`
					GrupoID string `json:"grupo_id"`
					Qtd     string
				}
			}
		}
		r.JSON(&out)
		m := map[string][]string{}
		for _, p := range out.Promocoes {
			m[p.Nome] = []string{}
			for _, a := range p.Alvos {
				m[p.Nome] = append(m[p.Nome], a.ItemID)
			}
			slices.Sort(m[p.Nome])
		}
		return m, string(r.Body)
	}
	quer := func(ids ...string) []string { slices.Sort(ids); return ids }

	vend, corpo := regras(k.vendedor)
	if strings.Contains(corpo, oculto) || strings.Contains(corpo, "3.33") {
		t.Fatalf("o vendedor recebeu o produto que não vê: %s", corpo)
	}
	if _, tem := vend["Só oculto"]; tem {
		t.Fatalf("promoção só de produto oculto: %v", vend)
	}
	if got := vend["Misto"]; !slices.Equal(got, quer(k.x.arroz, k.x.coco)) {
		t.Fatalf("misto: %v", got)
	}
	// o combo fica com o lugar do componente vazio: continua sem fechar no aparelho, como hoje
	if got := vend["Kit"]; !slices.Equal(got, quer(k.x.copo, "")) {
		t.Fatalf("combo: %v", got)
	}
	// quem vê o catálogo inteiro recebe como está no cadastro
	dono, _ := regras(c)
	if !slices.Equal(dono["Só oculto"], []string{oculto}) || !slices.Equal(dono["Misto"], quer(k.x.arroz, oculto, k.x.coco)) {
		t.Fatalf("dono: %v", dono)
	}
	// com o filtro de estoque desligado, o vendedor vê tudo e recebe tudo
	expect(t, c.do("PUT", "/v1/campo/config", map[string]any{"filtrar_estoque": false, "grupos_sem_estoque": []string{}}), 200)
	if vend, _ := regras(k.vendedor); !slices.Equal(vend["Só oculto"], []string{oculto}) {
		t.Fatalf("sem filtro: %v", vend)
	}
}

// estoque-54: o histórico guarda a loja da compra que escolheu os produtos, e a compra fora do escopo responde igual à inexistente.
func TestMiudos58ReajustePorCompra(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Reajuste Compra 58")
	c := x.c
	compra := x.comprar(t, x.emAberto)
	numero := int(c.do("GET", "/v1/compras-produtos/"+compra, nil).M()["numero"].(float64))
	regra := regraReaj("percentual", "10", []string{"preco"}, "nenhum")
	expect(t, c.do("POST", "/v1/produtos", produto(x.b, "Com preço", map[string]any{"precos": []map[string]any{{"tabela_id": x.b.tabela, "valor": "20"}}})), 201)

	// sem loja no filtro, vale a loja atual: ela fica gravada no histórico
	r := c.do("POST", "/v1/reajustes-preco", map[string]any{"descricao": "Pela compra", "filtro": map[string]any{"compra_numero": numero}, "regra": regra})
	expect(t, r, 201)
	var loja, lojaFiltro *string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT filtro->>'compra_loja_id', filtro->>'loja_id' FROM reajustes_preco WHERE descricao = 'Pela compra'`).Scan(&loja, &lojaFiltro); err != nil {
		t.Fatal(err)
	}
	if loja == nil || *loja != x.b.loja || lojaFiltro != nil {
		t.Fatalf("loja da compra no histórico: %v (filtro.loja_id %v)", loja, lojaFiltro)
	}

	// quem só vê as próprias compras: a de outra pessoa responde como a que não existe
	comprador := usuarioCom(t, h, c, "Comprador 58", "comprador.58@nitrous.test", []string{"itens.produtos.ver", "itens.produtos.editar", "estoque.compras.ver"})
	var tenant, uid uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id, id FROM users WHERE email = 'comprador.58@nitrous.test'`).Scan(&tenant, &uid); err != nil {
		t.Fatal(err)
	}
	h.sysExec(t, `INSERT INTO escopos_registro (tenant_id, sujeito_tipo, sujeito_id, dominio, operacao, nivel, papel_regra) VALUES ($1, 'usuario', $2, 'compras', '*', 'proprio', 'concede')`, tenant, uid)
	h.sysExec(t, `UPDATE acesso_config SET modo = '{"estoque":"ativo"}'::jsonb WHERE tenant_id = $1`, tenant)
	pede := func(n int) resp {
		return comprador.do("POST", "/v1/reajustes-preco/previa", map[string]any{"filtro": map[string]any{"compra_numero": n}, "regra": regra})
	}
	alheia, nada := pede(numero), pede(999)
	expect(t, alheia, 422)
	expect(t, nada, 422)
	semNumero := func(r resp) string {
		s := strings.NewReplacer("999", "N", "nº "+itoa(numero)+" ", "nº N ").Replace(string(r.Body))
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatal(err)
		}
		delete(m, "instance")
		delete(m, "request_id")
		out, _ := json.Marshal(m)
		return string(out)
	}
	if semNumero(alheia) != semNumero(nada) {
		t.Fatalf("respostas diferentes:\n%s\n%s", alheia.Body, nada.Body)
	}
}

// nota-54: «Ajustar total» fica na auditoria, com quem fez e os totais de antes e depois.
func TestMiudos58AjusteDoTotalAuditado(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Mercado Ajuste Auditado")
	x := montarFiscal(t, c)
	corpo := func(extra map[string]any) map[string]any {
		m := map[string]any{"natureza_id": x.natureza["Venda de mercadoria"], "destinatario": destCompleto, "emissao": "2026-12-01T10:00",
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "10,00"}}}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	auditoria := func(id, acao string) (ator string, dados map[string]any) {
		t.Helper()
		var bruto []byte
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(u.email, ''), a.dados FROM audit_log a LEFT JOIN users u ON u.id = a.ator_id
			WHERE a.entidade = 'nota_fiscal' AND a.entidade_id = $1 AND a.acao = $2 ORDER BY a.created_at DESC, a.id DESC LIMIT 1`, uuid.MustParse(id), acao).Scan(&ator, &bruto); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(bruto, &dados); err != nil {
			t.Fatal(err)
		}
		return ator, dados
	}
	total := func(dados map[string]any, lado, campo string) any {
		a, _ := dados["totais"].(map[string]any)
		m, _ := a[lado].(map[string]any)
		return m[campo]
	}

	// criada já com o ajuste (API e MCP)
	r := c.do("POST", "/v1/fiscal/nfe", corpo(map[string]any{"ajuste_total": map[string]any{"frete": "2,00"}}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	ator, dados := auditoria(id, "criada")
	if ator != email || total(dados, "antes", "frete") != "0.00" || total(dados, "depois", "frete") != "2.00" || total(dados, "antes", "total") != "10.00" || total(dados, "depois", "total") != "12.00" {
		t.Fatalf("criada: %q %v", ator, dados)
	}

	// edição que muda os totais (é o que a tela faz depois do «Ajustar total»: grava as linhas já rateadas)
	v := r.M()
	up := corpo(map[string]any{"versao": v["atualizado_em"]})
	up["itens"] = []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "10,00", "desconto": "1,00"}}
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, up), 200)
	ator, dados = auditoria(id, "atualizada")
	if ator != email || total(dados, "antes", "total") != "12.00" || total(dados, "depois", "total") != "9.00" || total(dados, "antes", "frete") != "2.00" || total(dados, "depois", "desconto") != "1.00" {
		t.Fatalf("atualizada: %q %v", ator, dados)
	}

	// edição que não mexe nos totais não inventa ajuste
	g := c.do("GET", "/v1/fiscal/nfe/"+id, nil).M()
	up["versao"], up["info_complementar"] = g["atualizado_em"], "Entrega à tarde"
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, up), 200)
	if _, dados = auditoria(id, "atualizada"); dados["totais"] != nil || dados["ajuste_total"] != nil {
		t.Fatalf("sem mudança de total: %v", dados)
	}
}

// nota-54: a tabela de ações diz o que o DANFE de fornecedor exige de verdade (as duas permissões).
func TestMiudos58DanfeDeFornecedorDeclaraAsDuas(t *testing.T) {
	h := setup(t)
	for _, op := range h.app.API.OpenAPI().Paths {
		if op.Get != nil && op.Get.OperationID == "danfe-pdf-nota-compra" {
			if m, _ := op.Get.Metadata[acesso.MetaAcao].(string); m != "fiscal.compras.ver&fiscal.notas.ver" {
				t.Fatalf("declaração da rota: %q", m)
			}
			return
		}
	}
	t.Fatal("rota danfe-pdf-nota-compra não encontrada")
}

// AG-13b: entre a fila e o envio, o lembrete por WhatsApp confere de novo a pessoa e o número; o que mudou é descartado com o motivo.
func TestMiudos58LembreteWhatsAppReconfereNoEnvio(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Agenda Reconfere", 0)
	c := x.c
	prefsWhatsApp(t, c, true)
	gravarCelular(t, h, x.tenant, true)
	n := 0
	enfileirar := func() {
		t.Helper()
		n++
		agendarComSino(t, c, "Compromisso "+itoa(n), time.Duration(20+n)*time.Minute)
		rodarAgenda(t, h)
		if got := zapsDaAgenda(t, h); got != n {
			t.Fatalf("fila: %d, esperava %d", got, n)
		}
		x.fake.Reiniciar()
	}
	descartado := func(motivo string) {
		t.Helper()
		x.rodar(t)
		if env := x.fake.Enviadas(); len(env) != 0 {
			t.Fatalf("não devia enviar (%s): %+v", motivo, env)
		}
		var estado, erro string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT estado, coalesce(erro, '') FROM msg_outbox WHERE origem = 'agenda' ORDER BY created_at DESC, id DESC LIMIT 1`).Scan(&estado, &erro); err != nil {
			t.Fatal(err)
		}
		if estado != "bloqueada" || !strings.Contains(erro, motivo) {
			t.Fatalf("estado %q, motivo %q, esperava %q", estado, erro, motivo)
		}
	}

	// o número trocou depois de entrar na fila
	enfileirar()
	h.sysExec(t, `UPDATE usuario_celular SET numero = '+5575977776666' WHERE tenant_id = $1`, x.tenant)
	descartado("número")

	// o número voltou, mas ainda sem confirmação
	gravarCelular(t, h, x.tenant, true)
	enfileirar()
	gravarCelular(t, h, x.tenant, false)
	descartado("número")

	// a pessoa foi desativada
	gravarCelular(t, h, x.tenant, true)
	enfileirar()
	h.sysExec(t, `UPDATE users SET ativo = false WHERE tenant_id = $1`, x.tenant)
	descartado("desativada")

	// nada mudou: sai normalmente
	h.sysExec(t, `UPDATE users SET ativo = true WHERE tenant_id = $1`, x.tenant)
	enfileirar()
	x.rodar(t)
	if env := x.fake.Enviadas(); len(env) != 1 || env[0].Mensagem.Destino != "5575988887777" {
		t.Fatalf("sem mudança devia enviar: %+v", env)
	}
}

// fichas-54: a lista de quem pode ser citado continua respeitando as lojas depois de ler todo mundo de uma vez.
func TestMiudos58MencionaveisPorLoja(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mencoes Lojas")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial das citações"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	vende := []string{"vendas.orcamentos.ver"}
	_, daLoja := funcionarioComAcesso(t, h, c, "Vende Matriz", vende, []string{x.b.loja})
	_, daFilial := funcionarioComAcesso(t, h, c, "Vende Filial", vende, []string{filial})
	_, dasDuas := funcionarioComAcesso(t, h, c, "Vende Duas", vende, []string{filial, x.b.loja})
	usuario := func(funcionario string) string {
		t.Helper()
		var id uuid.UUID
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT user_id FROM funcionarios WHERE id = $1`, uuid.MustParse(funcionario)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id.String()
	}
	r = c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	orc := r.M()["id"].(string)

	var lista []struct{ ID, Nome string }
	r = c.do("GET", "/v1/anotacoes/mencionaveis?entidade=pedido&id="+orc, nil)
	expect(t, r, 200)
	r.JSON(&lista)
	var ids, nomes []string
	for _, p := range lista {
		ids, nomes = append(ids, p.ID), append(nomes, p.Nome)
	}
	if !slices.Contains(ids, usuario(daLoja)) || !slices.Contains(ids, usuario(dasDuas)) || slices.Contains(ids, usuario(daFilial)) || len(ids) != 2 {
		t.Fatalf("mencionáveis: %v", nomes)
	}
	if !slices.IsSorted(nomes) {
		t.Fatalf("ordem por nome: %v", nomes)
	}
	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/anotacoes", map[string]any{"texto": "Olhem", "mencoes": []string{usuario(daLoja), usuario(daFilial), usuario(dasDuas)}}), 201)
	if n := contar(t, h, `SELECT count(*) FROM notificacoes WHERE aviso = 'mencao' AND user_id = $1`, uuid.MustParse(usuario(daFilial))); n != 0 {
		t.Fatalf("quem não abre o registro foi avisado: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM notificacoes WHERE aviso = 'mencao' AND user_id IN ($1, $2)`, uuid.MustParse(usuario(daLoja)), uuid.MustParse(usuario(dasDuas))); n != 2 {
		t.Fatalf("quem abre devia ser avisado: %d", n)
	}
}
