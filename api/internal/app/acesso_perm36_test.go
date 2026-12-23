package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/metricas"
)

func TestIsolamentoPerfilIAPERM36(t *testing.T) {
	x := novoP22(t, "Perfil A")
	_, email := x.h.empresa("Perfil B")
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO politica_ia(sujeito_tipo,sujeito_id) VALUES ('empresa',app_tenant())`)
		return err
	})
	txEmpresa(t, x.h, tenantDe(t, x.h, email), false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM politica_ia WHERE tenant_id=$1`, x.tenant).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal("perfil de outra empresa visível")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO politica_ia(tenant_id,sujeito_tipo,sujeito_id) VALUES ($1,'usuario',$1)`, x.tenant); err == nil {
			t.Fatal("gravou em outra empresa")
		}
		return nil
	})
}

func TestAcessoPERM41(t *testing.T) {
	x := novoP22(t, "Relatório IA")
	g1 := x.grupo(t, "Vendas IA", "papel", []string{"vendas.vendas.ver"}, nil)
	g2 := x.grupo(t, "Caixa IA", "papel", []string{"vendas.vendas.ver"}, nil)
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO ia_gastos(id,dia,origem,modelo,estado,custo_microusd,grupos) VALUES(gen_random_uuid(),'2026-01-02','assistente','fake','liquidado',42,ARRAY[$1::uuid,$2::uuid])`, g1, g2)
		return err
	})
	r := x.admin.do("GET", "/v1/ia/uso/relatorio?de=2026-01-01&ate=2026-01-31&agrupar=grupo", nil)
	expect(t, r, 200)
	if r.M()["total_microusd"] != float64(42) || len(r.M()["itens"].([]any)) != 2 || r.M()["itens"].([]any)[0].(map[string]any)["rotulo"] == g1 {
		t.Fatal(string(r.Body))
	}
	// o MCP «uso_ia» devolve o mesmo relatório agregado do HTTP (mesmo service)
	got, err := chamarMCP(x.h.sessaoMCP(t, x.admin), "uso_ia", map[string]any{"de": "2026-01-01", "ate": "2026-01-31", "agrupar": "grupo"})
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, x.admin, "/v1/ia/uso/relatorio?de=2026-01-01&ate=2026-01-31&agrupar=grupo"); !jsonIgual8(got, want) {
		t.Fatalf("uso_ia difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}
	// o MCP «meu_uso_ia» devolve o mesmo uso pessoal do HTTP (mesmo service; PERM-39)
	got, err = chamarMCP(x.h.sessaoMCP(t, x.admin), "meu_uso_ia", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, x.admin, "/v1/eu/ia/uso"); !jsonIgual8(got, want) {
		t.Fatalf("meu_uso_ia difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}
}

func TestIsolamentoRascunhoIAPERM42(t *testing.T) {
	x := novoP22(t, "IA grupo")
	b, email := x.h.empresa("IA outra")
	id := x.grupo(t, "Perfil vendas", "papel", []string{"vendas.vendas.ver"}, nil)
	path := "/v1/acesso/ia?sujeito_tipo=grupo&sujeito_id=" + id
	body := map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 30}
	expect(t, x.admin.do("PUT", path, body), 200)
	expect(t, x.admin.do("PUT", path, body), 409)
	expect(t, x.admin.do("GET", path, nil), 200)
	if r := b.do("GET", path, nil); r.Status != 422 && r.Status != 404 {
		t.Fatal(string(r.Body))
	}
	txEmpresa(t, x.h, tenantDe(t, x.h, email), false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM politica_ia_rascunhos`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal("outro tenant leu o rascunho")
		}
		return nil
	})
}

func TestAcessoPERM38Confirmacao(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(n int, _ map[string]any) string {
		if n == 1 {
			return respFerramenta("propor_criar_cliente", clientePJ("42407426000104", "Cliente Perfil"))
		}
		return respTexto("Confira o cartão.")
	}}
	novoAppIA(t, h, l)
	c, email := h.empresa("Confirmação por perfil")
	tenant := tenantDe(t, h, email)
	a := primeiraAcao(t, conversar(t, c, "Cadastre Cliente Perfil"))
	antes := contarClientesIA(c)
	txEmpresa(t, h, tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO politica_ia(sujeito_tipo,sujeito_id,modulos) VALUES('empresa',app_tenant(),ARRAY['vendas'])`)
		return err
	})
	x := p22{h: h, tenant: tenant}
	x.modo(t, `{"ia":"ativo"}`)
	path := "/v1/ia/acoes/" + a["id"].(string)
	expect(t, c.do("POST", path+"/confirmar", nil), 409)
	if contarClientesIA(c) != antes || c.do("GET", path, nil).M()["estado"] != "falhou" {
		t.Fatal("confirmação ignorou o perfil")
	}
}

func TestAcessoPERM36Publicacao(t *testing.T) {
	x := novoP22(t, "Publica IA")
	empresa := "/v1/acesso/ia?sujeito_tipo=empresa"
	rascunho := map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 30, "campos": map[string]string{}}
	expect(t, x.admin.do("PUT", empresa, rascunho), 200)
	e := x.admin.do("GET", empresa, nil)
	if e.M()["tem_rascunho"] != true || e.M()["publicado"] != false {
		t.Fatal(string(e.Body))
	}
	expect(t, x.admin.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 7}), 409)
	expect(t, x.admin.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 1}), 200)
	expect(t, x.admin.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 1}), 409)
	e = x.admin.do("GET", empresa, nil)
	if e.M()["publicado"] != true || e.M()["tem_rascunho"] != false {
		t.Fatal(string(e.Body))
	}
	var n int
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM politica_ia WHERE sujeito_tipo='empresa' AND modulos=ARRAY['vendas'] AND retencao_dias=30`).Scan(&n)
	})
	if n != 1 {
		t.Fatal("a publicação não gravou o perfil da empresa")
	}
	// quem publica não concede mais do que o próprio perfil de IA libera
	x.modo(t, `{"ia":"ativo"}`)
	g := x.grupo(t, "Financeiro IA", "papel", []string{"vendas.vendas.ver"}, nil)
	gp := "/v1/acesso/ia?sujeito_tipo=grupo&sujeito_id=" + g
	acima := map[string]any{"versao": 0, "herda": false, "modulos": []string{"financeiro"}, "propostas": []string{}, "dias": 0}
	expect(t, x.admin.do("PUT", gp, acima), 403)
	// teto só vale para grupo e o texto livre do catálogo é conferido
	expect(t, x.admin.do("PUT", empresa, map[string]any{"versao": 0, "herda": true, "modulos": []string{}, "propostas": []string{}, "dias": 0, "teto_dia": 5}), 422)
	expect(t, x.admin.do("PUT", gp, map[string]any{"versao": 0, "herda": true, "modulos": []string{"nao_existe"}, "propostas": []string{}, "dias": 0}), 422)
	ok := map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 0, "teto_dia": 3000000, "canais_negados": []string{"voz"}}
	expect(t, x.admin.do("PUT", gp, ok), 200)
	expect(t, x.admin.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=grupo&sujeito_id="+g, map[string]any{"versao": 1}), 200)
	// sem grupo, sem perfil: a linha sai junto
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM grupos_acesso WHERE id=$1`, g); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM politica_ia WHERE sujeito_id=$1`, g).Scan(&n)
	})
	if n != 0 {
		t.Fatal("perfil órfão depois de apagar o grupo")
	}
}

func TestAcessoPERM38PublicadoPelaTela(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(n int, _ map[string]any) string {
		if n == 1 {
			return respFerramenta("propor_criar_cliente", clientePJ("42407426000104", "Cliente Publicado"))
		}
		return respTexto("Confira o cartão.")
	}}
	novoAppIA(t, h, l)
	c, email := h.empresa("Publicação e confirmação")
	a := primeiraAcao(t, conversar(t, c, "Cadastre Cliente Publicado"))
	antes := contarClientesIA(c)
	x := p22{h: h, tenant: tenantDe(t, h, email)}
	x.modo(t, `{"ia":"ativo"}`)
	empresa := "/v1/acesso/ia?sujeito_tipo=empresa"
	expect(t, c.do("PUT", empresa, map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 0}), 200)
	expect(t, c.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 1}), 200)
	path := "/v1/ia/acoes/" + a["id"].(string)
	expect(t, c.do("POST", path+"/confirmar", nil), 409)
	if contarClientesIA(c) != antes {
		t.Fatal("o perfil publicado pela API não barrou a proposta de cadastro")
	}
}

func TestAcessoPERM38ValorAjusteComFrete(t *testing.T) {
	x := novoP22(t, "Proposta de ajuste")
	b := carregarBase(t, x.admin)
	r := x.admin.do("POST", "/v1/produtos", produto(b, "Arroz", nil))
	expect(t, r, 201)
	entrada := map[string]any{"tipo": "entrada", "frete": "3,00",
		"itens": []map[string]any{{"item_id": r.M()["id"], "quantidade": "5", "custo_unit": "  "}}}
	raw, err := json.Marshal(entrada)
	if err != nil {
		t.Fatal(err)
	}
	var proposta string
	txEmpresa(t, x.h, x.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		ctx = authctx.With(ctx, authctx.Principal{TenantID: x.tenant, LojaID: uuid.MustParse(b.loja)})
		v, err := estoque.ValorAjuste(ctx, tx, raw)
		proposta = v.StringFixed(2)
		return err
	})
	gravado := x.admin.do("POST", "/v1/ajustes-estoque", entrada)
	expect(t, gravado, 201)
	if total := gravado.M()["total"]; proposta != "63.00" || total != proposta {
		t.Fatalf("5 unidades a 12 mais 3 de frete: proposta %s, ajuste %v", proposta, total)
	}
}

// O perfil publicado com os canais em «Herdar» (lista vazia) não pode fechar todos os canais: a chamada de IA que ele libera tem de rodar
// (controle positivo) e só o canal bloqueado de verdade é barrado.
func TestAcessoPERM36CanaisPadraoLiberamAIA(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(n int, _ map[string]any) string {
		if n%2 == 1 {
			return respFerramenta("propor_criar_cliente", clientePJ("42407426000104", "Cliente Canal Padrão"))
		}
		return respTexto("Confira o cartão.")
	}}
	novoAppIA(t, h, l)
	c, email := h.empresa("Perfil com canais padrão")
	x := p22{h: h, admin: c, tenant: tenantDe(t, h, email)}
	x.modo(t, `{"ia":"ativo"}`)
	empresa := "/v1/acesso/ia?sujeito_tipo=empresa"
	publicar := func(rascunho map[string]any) {
		t.Helper()
		expect(t, c.do("PUT", empresa, rascunho), 200)
		expect(t, c.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 1}), 200)
	}
	publicar(map[string]any{"versao": 0, "herda": false, "modulos": []string{"cadastros"}, "propostas": []string{"cadastros.criar_cliente"}, "dias": 0})
	a := primeiraAcao(t, conversar(t, c, "Cadastre Cliente Canal Padrão"))
	antes := contarClientesIA(c)
	expect(t, c.do("POST", "/v1/ia/acoes/"+a["id"].(string)+"/confirmar", nil), 200)
	if contarClientesIA(c) != antes+1 {
		t.Fatal("o perfil publicado com os canais em Herdar barrou a IA que ele libera")
	}
	// bloquear o canal do app barra de verdade
	publicar(map[string]any{"versao": 0, "herda": false, "modulos": []string{"cadastros"}, "propostas": []string{"cadastros.criar_cliente"}, "dias": 0, "canais_negados": []string{"app"}})
	r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "Cadastre Cliente Bloqueado"})
	if r.Status != 409 || !strings.Contains(string(r.Body), "canal_ia_fora_do_perfil") {
		t.Fatalf("canal do app bloqueado: %d %s", r.Status, r.Body)
	}
}

// «Herdar» e tirar bloqueio abrem o que estava fechado: quem edita só abre o que o próprio perfil de IA tem.
func TestAcessoPERM36HerdarENaoEscalaPoder(t *testing.T) {
	x := novoP22(t, "Herdar sem escalar")
	empresa := "/v1/acesso/ia?sujeito_tipo=empresa"
	publicar := func(caminho string, rascunho map[string]any, esperado int) {
		t.Helper()
		expect(t, x.admin.do("PUT", caminho, rascunho), esperado)
		if esperado == 200 {
			expect(t, x.admin.do("POST", strings.Replace(caminho, "/acesso/ia?", "/acesso/ia/publicar?", 1), map[string]any{"versao": 1}), 200)
		}
	}
	// com o motor ainda em compatível, a empresa fecha o Financeiro (o perfil de quem edita ainda não vale)
	publicar(empresa, map[string]any{"versao": 0, "herda": true, "modulos": []string{}, "propostas": []string{}, "dias": 0, "modulos_negados": []string{"financeiro"}}, 200)
	x.modo(t, `{"ia":"ativo"}`)
	// agora quem edita não tem o Financeiro: tirar o bloqueio abriria o que ele não tem
	expect(t, x.admin.do("PUT", empresa, map[string]any{"versao": 0, "herda": true, "modulos": []string{}, "propostas": []string{}, "dias": 0}), 403)
	// manter o bloqueio e fechar mais um módulo é restringir: passa
	publicar(empresa, map[string]any{"versao": 0, "herda": true, "modulos": []string{}, "propostas": []string{}, "dias": 0, "modulos_negados": []string{"financeiro", "fiscal"}}, 200)

	// grupo com lista explícita: voltar para «Herdar» libera o resto, inclusive o Financeiro que o editor não tem
	g := x.grupo(t, "Vendas IA", "papel", []string{"vendas.vendas.ver"}, nil)
	gp := "/v1/acesso/ia?sujeito_tipo=grupo&sujeito_id=" + g
	publicar(gp, map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 0}, 200)
	expect(t, x.admin.do("PUT", gp, map[string]any{"versao": 0, "herda": true, "modulos": []string{}, "propostas": []string{}, "dias": 0}), 403)
	// «Herdar» fechando o que o editor não tem não abre nada a mais: passa
	publicar(gp, map[string]any{"versao": 0, "herda": true, "modulos": []string{}, "propostas": []string{}, "dias": 0, "modulos_negados": []string{"financeiro", "fiscal"}}, 200)
}

// O editor diz em que modo a IA por perfil está: o texto da tela depende disso (publicar não vale antes da ativação).
func TestAcessoPERM36EditorDizOModo(t *testing.T) {
	x := novoP22(t, "Modo do perfil de IA")
	modo := func() any {
		return x.admin.do("GET", "/v1/acesso/ia?sujeito_tipo=empresa", nil).M()["modo"]
	}
	if modo() != "compat" {
		t.Fatalf("modo padrão: %v", modo())
	}
	x.modo(t, `{"ia":"ativo"}`)
	if modo() != "ativo" {
		t.Fatalf("modo ativo: %v", modo())
	}
}

// Propostas sem dinheiro não esbarram no teto de proposta; as que movem dinheiro são conferidas pelo servidor (baixa pelo saldo).
func TestAcessoPERM38TetoDePropostaConfereDinheiroSoDeQuemTem(t *testing.T) {
	x := novoP22(t, "Teto de proposta")
	c := x.admin
	montarFin(t, c)
	expect(t, c.do("POST", "/v1/fornecedores", clientePJ("42407426000104", "Distribuidora Norte")), 201)
	expect(t, c.do("PUT", "/v1/acesso/ia?sujeito_tipo=empresa", map[string]any{"versao": 0, "herda": true, "modulos": []string{}, "propostas": []string{}, "dias": 0}), 200)
	expect(t, c.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 1}), 200)
	x.modo(t, `{"ia":"ativo"}`)
	// a tela de limites ainda não aceita ia.proposta_valor_max (a chave chega com as próximas etapas): o teto entra direto no banco
	tetoProposta := func(v int) {
		t.Helper()
		if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO limites(tenant_id,sujeito_tipo,sujeito_id,chave,papel_regra,teto) VALUES($1,'empresa',$1,'ia.proposta_valor_max','teto',$2)
			ON CONFLICT(tenant_id,sujeito_tipo,sujeito_id,chave,papel_regra) DO UPDATE SET teto=excluded.teto`, x.tenant, v); err != nil {
			t.Fatal(err)
		}
	}
	tetoProposta(100)

	// agenda não carrega dinheiro: o teto de R$ 100 não a recusa
	o := falarVivo(t, c, "me lembra de ligar para o Pedro amanhã às 9h")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	// uma conta de R$ 350,50 passa do teto: a proposta é recusada e nada fica registrado
	r := c.do("POST", "/v1/ia/pedido-vivo/comando", map[string]any{"texto": "lançar conta a pagar de 350,50 para Distribuidora Norte vence 10/12 referente a aluguel"})
	if r.Status != 200 || !strings.Contains(string(r.Body), "supera o limite de proposta") {
		t.Fatalf("conta acima do teto: %d %s", r.Status, r.Body)
	}
	// R$ 50,00 cabe; a baixa pelo saldo (R$ 50,00) também
	o = falarVivo(t, c, "lançar conta a pagar de 50,00 para Distribuidora Norte vence 10/12 referente a papel")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	o = falarVivo(t, c, "baixa a conta da Distribuidora")
	if cartaoAcaoDe(t, o)["acao"].(map[string]any)["ferramenta"] != "baixar_lancamento" {
		t.Fatalf("a baixa de R$ 50,00 cabe no teto: %v", o)
	}
	// com o teto em R$ 10 a mesma baixa passa do teto
	tetoProposta(10)
	r = c.do("POST", "/v1/ia/pedido-vivo/comando", map[string]any{"texto": "baixa a conta da Distribuidora"})
	if r.Status != 200 || !strings.Contains(string(r.Body), "supera o limite de proposta") {
		t.Fatalf("baixa acima do teto: %d %s", r.Status, r.Body)
	}
	// §28: a proposta passou, o teto baixou antes da confirmação: a recusa conta motivo="versao"
	tetoProposta(100)
	o = falarVivo(t, c, "lançar conta a pagar de 50,00 para Distribuidora Norte vence 10/12 referente a caneta")
	id := acaoIDDe(t, o)
	tetoProposta(10)
	expect(t, c.do("POST", "/v1/ia/acoes/"+id+"/confirmar", nil), 409)
	if saida := metricas.Coletar(); !strings.Contains(saida, `nitrous_ia_ferramenta_recusada_total{motivo="versao"`) {
		t.Fatalf("faltou motivo=versao na métrica:\n%s", saida)
	}
}
