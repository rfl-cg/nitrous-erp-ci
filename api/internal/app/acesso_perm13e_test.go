package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
)

// Revisão do aprovacoes-2: o limite da delegação vale em toda chave que a API aceita, o «Aprovar até» olha o total do documento e o
// substituto usa o próprio máximo quando decide por conta própria.

// Tabela sobre o catálogo inteiro: a chave que a delegação aceita (201) é a mesma que os dois motores de limite aplicam; o resto é 422.
func TestAcessoPERM13eLimiteDaDelegacaoEmTodoOCatalogo(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Catalogo Delega")
	tenant := tenantDe(t, h, email)
	usuarioNoGrupo(t, h, c, "Recebecat", []string{"alcada.ver"})
	var de uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE tenant_id=$1 AND email=$2`, tenant, email).Scan(&de); err != nil {
		t.Fatal(err)
	}
	para := uuid.MustParse(usuarioDe(t, h, tenant, "recebecat"))
	modosPERM19(t, h, tenant, `{"*":"ativo","delegacao":"ativo"}`)
	acoes := []string{"vendas.vendas.criar", "financeiro.baixar", "estoque.ajustes.criar", "fiscal.compras.importar", "alcada.aprovar"}
	cobertos := []string{"vendas", "financeiro", "estoque", "fiscal", "alcada"}
	aceitas := 0
	for _, info := range acesso.CatalogoLimites() {
		t.Run(info.Chave, func(t *testing.T) {
			r := c.do("POST", "/v1/delegacoes", map[string]any{"de_usuario_id": de, "para_usuario_id": para, "acoes": acoes, "motivo": "férias",
				"fim": time.Now().Add(48 * time.Hour).Format(time.RFC3339), "limites": map[string]string{info.Chave: "1"}})
			aceita := info.Tipo == acesso.TipoLimiteNumero && info.Aplicada && slices.Contains(cobertos, acesso.ModuloDoLimite(info.Chave))
			if !aceita {
				expect(t, r, 422)
				return
			}
			expect(t, r, 201)
			aceitas++
			id := uuid.MustParse(r.M()["id"].(string))
			p := authctx.Principal{TenantID: tenant, UserID: para, Tipo: "usuario", AcessoModos: map[string]string{"*": "ativo"},
				Delegacao: &authctx.Delegacao{Vigentes: []authctx.DelegacaoVigente{{ID: id, DeID: de, Acoes: acoes, PermsDe: []string{"*"}, Limites: map[string]string{info.Chave: "1"}}}}}
			p.Delegacao.Marcar(acoes[0])
			txEmpresa(t, h, tenant, false, func(ctx context.Context, tx pgx.Tx) error {
				ctx = authctx.With(ctx, p)
				um := decimal.NewFromInt(1)
				doc, err := acesso.CarregarLimites(ctx, tx, p, uuid.Nil, []string{info.Chave}, time.Now())
				if err != nil {
					return err
				}
				if n, ok := doc.Numero(info.Chave); !ok || n.Livre == nil || !n.Livre.Equal(um) {
					t.Errorf("o motor dos documentos ignora o limite da delegação: %+v", n)
				}
				m, err := acesso.ResolverLimitesDaPessoa(ctx, tx, tenant, para, uuid.Nil, []string{info.Chave}, time.Now())
				if err != nil {
					return err
				}
				if n := m[info.Chave]; n.Livre == nil || !n.Livre.Equal(um) {
					t.Errorf("o limite em vigor ignora o limite da delegação: %+v", n)
				}
				return nil
			})
			expect(t, c.do("POST", "/v1/delegacoes/"+id.String()+"/revogar", nil), 204)
		})
	}
	if aceitas < 30 {
		t.Fatalf("poucas chaves aceitas, a tabela não provou nada: %d", aceitas)
	}
}

// Uma conta parcelada não passa do «Aprovar até» sendo aprovada parcela por parcela.
func TestAcessoPERM13eValorMaximoDoDocumentoParcelado(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Teto Parcelado")
	tenant := tenantDe(t, h, email)
	b := montarFin(t, c)
	a, _ := usuarioNoGrupo(t, h, c, "Parcelateto", []string{"alcada.aprovar", "alcada.ver"})
	aID := usuarioDe(t, h, tenant, "parcelateto")
	definirAlcada(t, c, "pagamento", "70,00", true, nil)
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "120,00", "parcelamento": map[string]any{"quantidade": 3}}))
	expect(t, r, 201)
	var parcelas []string
	for _, p := range r.M()["parcelas_grupo"].([]any) {
		parcelas = append(parcelas, p.(map[string]any)["id"].(string))
	}
	expect(t, limites8(c, "usuario", aID, linha8(limiteAprovar, "valor", "50", "")), 200)
	var primeiro string
	for _, id := range parcelas {
		ap := solicitar(t, c, "pagamento", id)
		if primeiro == "" {
			primeiro = ap
		}
		var sit struct {
			Aprovacao struct {
				PodeDecidir bool `json:"pode_decidir"`
			} `json:"aprovacao"`
		}
		a.do("GET", "/v1/aprovacoes/situacao?tipo=pagamento&alvo_id="+id, nil).JSON(&sit)
		if sit.Aprovacao.PodeDecidir {
			t.Fatalf("parcela de 40 de uma conta de 120 com máximo 50: %s", id)
		}
		expect(t, a.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 403)
		expect(t, a.do("POST", "/v1/aprovacoes/"+ap+"/rejeitar", map[string]any{"motivo": "não"}), 403)
	}
	// a fila diz por que não há botão e leva à conta; pedido sem tela própria (exportação) decide-se na própria fila
	var fila struct {
		Items []struct {
			AlvoID        string `json:"alvo_id"`
			Rota          string `json:"rota"`
			PodeDecidir   bool   `json:"pode_decidir"`
			AcimaDoMaximo bool   `json:"acima_do_maximo"`
		} `json:"items"`
	}
	a.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&fila)
	for _, x := range fila.Items {
		if x.PodeDecidir || !x.AcimaDoMaximo || x.Rota != "/financeiro/contas-a-pagar/"+x.AlvoID {
			t.Fatalf("linha da fila: %+v", x)
		}
	}
	if len(fila.Items) != 3 {
		t.Fatalf("fila: %d", len(fila.Items))
	}
	var rota string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT app_aprovacao_rota('exportacao',gen_random_uuid())`).Scan(&rota); err != nil || rota != "/configuracoes/aprovacoes-mcp" {
		t.Fatalf("rota da exportação: %q %v", rota, err)
	}
	expect(t, limites8(c, "usuario", aID, linha8(limiteAprovar, "valor", "120", "")), 200)
	expect(t, a.do("POST", "/v1/aprovacoes/"+primeiro+"/aprovar", map[string]any{}), 200)
}

// Quem substitui decide pelo próprio máximo quando tem autoridade própria; quando ela vem só de quem é coberto, vale o de quem é coberto.
func TestAcessoPERM13eValorMaximoDoSubstituto(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Teto Substituto")
	tenant := tenantDe(t, h, email)
	v := montarVendas(t, c)
	usuarioNoGrupo(t, h, c, "Titularteto", []string{"alcada.aprovar", "alcada.ver"})
	s, _ := usuarioNoGrupo(t, h, c, "Substiteto", []string{"alcada.aprovar", "alcada.ver"})
	tID, sID := usuarioDe(t, h, tenant, "titularteto"), usuarioDe(t, h, tenant, "substiteto")
	definirAlcada(t, c, "venda", "70,00", true, nil)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO aprovacao_substitutos(tenant_id,titular_id,usuario_id,tipo,inicio,fim) VALUES ($1,$2,$3,'venda',now()-interval '1 minute',now()+interval '1 hour')`, tenant, tID, sID); err != nil {
		t.Fatal(err)
	}
	pedir := func() string { return solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, v, "5", "", "78,00")) }
	aprovar := func(ap string, status int) {
		t.Helper()
		expect(t, s.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), status)
	}
	// autoridade própria (fluxo por permissão): o máximo do titular não encolhe o do substituto
	expect(t, limites8(c, "usuario", tID, linha8(limiteAprovar, "valor", "50", "")), 200)
	aprovar(pedir(), 200)
	// autoridade só do titular (o nível pede a pessoa dele): vale o máximo do titular, não o do substituto
	modosPERM19(t, h, tenant, `{"vendas":"ativo"}`)
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true, "fluxo": map[string]any{"niveis": []map[string]any{{"quem": "pessoa", "id": tID}}}}), 200)
	expect(t, limites8(c, "usuario", sID, linha8(limiteAprovar, "valor", "500", "")), 200)
	ap := pedir()
	aprovar(ap, 403)
	expect(t, limites8(c, "usuario", tID, linha8(limiteAprovar, "valor", "100", "")), 200)
	expect(t, limites8(c, "usuario", sID, linha8(limiteAprovar, "valor", "10", "")), 200)
	aprovar(ap, 200)
}

// O aviso da decisão sem documento próprio continua onde sempre foi; o do pedido leva à fila, onde se decide. A compra abre a gaveta com a caixa.
func TestAcessoPERM13eRotaDosAvisos(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Rota Aviso")
	a, _ := usuarioNoGrupo(t, h, c, "Rota Aprova", []string{"alcada.ver", "alcada.aprovar"})
	expect(t, c.do("POST", "/v1/clientes", clientePF("11144477735", "Cliente Rota", "Salvador")), 201)
	expect(t, c.do("PUT", "/v1/config/alcada/opcoes", map[string]any{"links_por_mensagem": false, "exportacao": map[string]any{"motivo_acima": 0, "aprovar_acima": 0, "marca": true}}), 200)
	modosPERM19(t, h, tenantDe(t, h, email), `{"cadastros":"ativo"}`)
	limpaEventos(t, h)
	expect(t, c.do("POST", "/v1/clientes/exportar/aprovacao", map[string]string{"motivo": "Conferência"}), 204)
	entregaTudo(t, h)
	if p := notifs(t, a, ""); p.Total != 1 || p.Items[0].Link != "/configuracoes/aprovacoes-mcp" {
		t.Fatalf("o pedido de exportação leva à fila: %+v", p.Items)
	}
	var lista struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	a.do("GET", "/v1/aprovacoes?tipo=exportacao&estado=pendente", nil).JSON(&lista)
	expect(t, a.do("POST", "/v1/aprovacoes/"+lista.Items[0].ID+"/aprovar", map[string]any{}), 200)
	entregaTudo(t, h)
	if p := notifs(t, c, ""); p.Total != 1 || p.Items[0].Link != "/relatorios" {
		t.Fatalf("a decisão da exportação leva aos relatórios: %+v", p.Items)
	}
}

// O assistente lê a situação sem contar como abertura de quem decide.
func TestAcessoPERM13eAssistenteNaoRegistraAbertura(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Abre Assistente")
	tenant := tenantDe(t, h, email)
	v := montarVendas(t, c)
	usuarioNoGrupo(t, h, c, "Assisteabre", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, c, "venda", "70,00", true, nil)
	alvo := orcamentoAlcadaVenda(t, c, v, "5", "", "78,00")
	ap := solicitar(t, c, "venda", alvo)
	p := authctx.Principal{TenantID: tenant, UserID: uuid.MustParse(usuarioDe(t, h, tenant, "assisteabre")), Tipo: "usuario", Canal: "ia", TodasLojas: true, Perms: []string{"alcada.aprovar", "alcada.ver"}}
	sit, err := aprovacao.NewService(h.api).Situacao(authctx.With(ctx, p), "venda", uuid.MustParse(alvo))
	if err != nil || sit.Aprovacao == nil || !sit.Aprovacao.PodeDecidir {
		t.Fatalf("situação pelo assistente: %+v %v", sit, err)
	}
	if n := contar(t, h, `SELECT count(*) FROM aprovacao_aberturas WHERE aprovacao_id=$1`, ap); n != 0 {
		t.Fatalf("o assistente registrou abertura: %d", n)
	}
}
