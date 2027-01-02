package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// CD-37: novidades e pesquisa de satisfação dentro do ERP.

const motivoNovidade = "publicação combinada com o dono"

type cenarioNovidades struct {
	h      *harness
	dono   *client
	a, b   *client
	tA, tB uuid.UUID
}

func setupNovidades(t *testing.T) cenarioNovidades {
	t.Helper()
	h := setupNegocio(t)
	execSys(t, h, `TRUNCATE plataforma_novidades, plataforma_pesquisas CASCADE`)
	dono := donoComDuasEtapas(t, h)
	a, emailA := h.empresa("Novidade Empresa A")
	b, emailB := h.empresa("Novidade Empresa B")
	return cenarioNovidades{h: h, dono: dono, a: a, b: b, tA: tenantDe(t, h, emailA), tB: tenantDe(t, h, emailB)}
}

type novidadesLidasPelaEmpresa struct {
	Itens []struct {
		ID, Titulo, Texto string
		Lida              bool
	}
	NaoLidas int `json:"nao_lidas"`
}

func novidadesDe(t *testing.T, c *client) novidadesLidasPelaEmpresa {
	t.Helper()
	r := c.do("GET", "/v1/conta/novidades", nil)
	expect(t, r, http.StatusOK)
	var v novidadesLidasPelaEmpresa
	r.JSON(&v)
	return v
}

func (c cenarioNovidades) publicar(t *testing.T, titulo string, empresas ...uuid.UUID) string {
	t.Helper()
	corpo := map[string]any{"titulo": titulo, "texto": "Primeira linha.\nSegunda linha.", "alvo": "todas"}
	if len(empresas) > 0 {
		corpo["alvo"], corpo["empresas"] = "algumas", empresas
	}
	r := c.dono.do("POST", "/v1/plataforma/novidades", corpo)
	expect(t, r, http.StatusCreated)
	id := r.M()["id"].(string)
	expect(t, c.dono.do("POST", "/v1/plataforma/novidades/"+id+"/publicar", map[string]any{"motivo": motivoNovidade}), http.StatusOK)
	return id
}

func TestPlataformaNovidadesPublicarAlvoELeitura(t *testing.T) {
	c := setupNovidades(t)
	if v := novidadesDe(t, c.a); len(v.Itens) != 0 || v.NaoLidas != 0 {
		t.Fatalf("sem publicação o ERP não mostra nada: %+v", v)
	}
	rascunho := map[string]any{"titulo": "Novo relatório", "texto": "Texto do relatório.", "alvo": "todas"}
	expect(t, c.a.do("POST", "/v1/plataforma/novidades", rascunho), http.StatusNotFound) // só o dono
	expect(t, c.a.do("GET", "/v1/plataforma/novidades", nil), http.StatusNotFound)
	expect(t, c.dono.do("POST", "/v1/plataforma/novidades", map[string]any{"titulo": "Só A", "texto": "Texto.", "alvo": "algumas"}), http.StatusUnprocessableEntity)
	expect(t, c.dono.do("POST", "/v1/plataforma/novidades", map[string]any{"titulo": "Só A", "texto": "Texto.", "alvo": "algumas", "empresas": []string{uuid.NewString()}}), http.StatusUnprocessableEntity)

	r := c.dono.do("POST", "/v1/plataforma/novidades", rascunho)
	expect(t, r, http.StatusCreated)
	id := r.M()["id"].(string)
	expect(t, c.dono.do("PUT", "/v1/plataforma/novidades/"+id, map[string]any{"titulo": "Relatório novo", "texto": "Texto corrigido.", "alvo": "todas"}), http.StatusOK)
	if v := novidadesDe(t, c.a); len(v.Itens) != 0 {
		t.Fatalf("rascunho não aparece no ERP: %+v", v)
	}
	expect(t, c.a.do("POST", "/v1/conta/novidades/"+id+"/lida", nil), http.StatusNotFound)
	publicar := "/v1/plataforma/novidades/" + id + "/publicar"
	expect(t, c.dono.do("POST", publicar, map[string]any{"motivo": "curto"}), http.StatusUnprocessableEntity)
	expect(t, c.a.do("POST", publicar, map[string]any{"motivo": motivoNovidade}), http.StatusNotFound)
	expect(t, c.dono.do("POST", publicar, map[string]any{"motivo": motivoNovidade}), http.StatusOK)
	expect(t, c.dono.do("POST", publicar, map[string]any{"motivo": motivoNovidade}), http.StatusConflict)
	expect(t, c.dono.do("PUT", "/v1/plataforma/novidades/"+id, rascunho), http.StatusConflict) // publicada não muda

	soA := c.publicar(t, "Somente para a empresa A", c.tA)
	va, vb := novidadesDe(t, c.a), novidadesDe(t, c.b)
	if len(va.Itens) != 2 || va.NaoLidas != 2 || va.Itens[0].ID != soA || len(vb.Itens) != 1 || vb.Itens[0].Titulo != "Relatório novo" {
		t.Fatalf("alvo: A=%+v B=%+v", va, vb)
	}
	expect(t, c.b.do("POST", "/v1/conta/novidades/"+soA+"/lida", nil), http.StatusNotFound)
	expect(t, c.a.do("POST", "/v1/conta/novidades/"+id+"/lida", nil), http.StatusNoContent)
	expect(t, c.a.do("POST", "/v1/conta/novidades/"+id+"/lida", nil), http.StatusNoContent) // repetir não duplica
	if v := novidadesDe(t, c.a); v.NaoLidas != 1 {
		t.Fatalf("lida: %+v", v)
	}
	if v := novidadesDe(t, c.b); v.NaoLidas != 1 {
		t.Fatalf("a leitura de A não vale para B: %+v", v)
	}
	// teste vencido (somente leitura do plano): a pessoa continua lendo e marcando
	execSys(t, c.h, `UPDATE tenants SET situacao = 'teste', teste_ate = now() - interval '1 day' WHERE id = $1`, c.tB)
	expect(t, c.b.do("POST", "/v1/conta/novidades/"+id+"/lida", nil), http.StatusNoContent)

	expect(t, c.dono.do("POST", "/v1/plataforma/novidades/"+id+"/retirar", map[string]any{"motivo": motivoNovidade}), http.StatusOK)
	if v := novidadesDe(t, c.a); len(v.Itens) != 1 || v.Itens[0].ID != soA {
		t.Fatalf("retirada sai do ERP: %+v", v)
	}
	if n := contar(t, c.h, `SELECT count(*) FROM plataforma_auditoria WHERE acao IN ('novidade.publicar', 'novidade.retirar') AND motivo = $1`, motivoNovidade); n != 3 {
		t.Fatalf("auditoria: %d", n)
	}
}

// Cada pessoa tem a própria marca; a sessão de suporte não lê, não marca nem responde.
func TestPlataformaNovidadesSessaoDeSuporte(t *testing.T) {
	s := setupSuporte(t)
	execSys(t, s.h, `TRUNCATE plataforma_novidades, plataforma_pesquisas CASCADE`)
	c := cenarioNovidades{h: s.h, dono: s.dono}
	id := c.publicar(t, "Aviso geral")
	r := s.dono.do("POST", "/v1/plataforma/pesquisas", map[string]any{"pergunta": "Como está o sistema?", "alvo": "todas", "motivo": motivoNovidade})
	expect(t, r, http.StatusCreated)
	pesquisa := r.M()["id"].(string)
	s.ligar(t, "todas")
	s.permitir(t, true)
	sup := s.entrar(t)
	recusadoPeloSuporte(t, sup.do("GET", "/v1/conta/novidades", nil))
	recusadoPeloSuporte(t, sup.do("POST", "/v1/conta/novidades/"+id+"/lida", nil))
	recusadoPeloSuporte(t, sup.do("GET", "/v1/conta/pesquisa", nil))
	recusadoPeloSuporte(t, sup.do("POST", "/v1/conta/pesquisa/"+pesquisa, map[string]any{"acao": "responder", "nota": 10}))
	if n := contar(t, s.h, `SELECT (SELECT count(*) FROM novidades_lidas) + (SELECT count(*) FROM plataforma_pesquisas_respostas WHERE pesquisa_id = $1)`, pesquisa); n != 0 {
		t.Fatalf("o suporte gravou %d linha(s)", n)
	}
}

func TestIsolamentoNovidadesLidas(t *testing.T) {
	c := setupNovidades(t)
	id := c.publicar(t, "Para todas")
	expect(t, c.a.do("POST", "/v1/conta/novidades/"+id+"/lida", nil), http.StatusNoContent)
	for tenant, quer := range map[uuid.UUID]int{c.tA: 1, c.tB: 0} {
		txEmpresa(t, c.h, tenant, false, func(ctx context.Context, tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM novidades_lidas`).Scan(&n); err != nil {
				return err
			}
			if n != quer {
				t.Fatalf("empresa %s vê %d leituras, esperava %d", tenant, n, quer)
			}
			return nil
		})
	}
	// a leitura de B com a pessoa de A é recusada pela FK composta
	var pessoaDeA uuid.UUID
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE tenant_id = $1 LIMIT 1`, c.tA).Scan(&pessoaDeA); err != nil {
		t.Fatal(err)
	}
	_, err := c.h.db.Sys.Exec(context.Background(), `INSERT INTO novidades_lidas (tenant_id, novidade_id, user_id) VALUES ($1, $2, $3)`, c.tB, id, pessoaDeA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("esperava a recusa da FK composta, veio %v", err)
	}
}

func TestPlataformaPesquisaUmaAtivaUmaRespostaE90Dias(t *testing.T) {
	c := setupNovidades(t)
	pesquisaDe := func(cli *client) string {
		t.Helper()
		var v struct {
			Pesquisa *struct{ ID, Pergunta string }
		}
		r := cli.do("GET", "/v1/conta/pesquisa", nil)
		expect(t, r, http.StatusOK)
		r.JSON(&v)
		if v.Pesquisa == nil {
			return ""
		}
		return v.Pesquisa.ID
	}
	criar := func(corpo map[string]any) resp { return c.dono.do("POST", "/v1/plataforma/pesquisas", corpo) }
	nova := func(empresas ...uuid.UUID) string {
		t.Helper()
		corpo := map[string]any{"pergunta": "De 0 a 10, como está o sistema?", "alvo": "todas", "motivo": motivoNovidade}
		if len(empresas) > 0 {
			corpo["alvo"], corpo["empresas"] = "algumas", empresas
		}
		r := criar(corpo)
		expect(t, r, http.StatusCreated)
		return r.M()["id"].(string)
	}
	encerrar := func(id string) {
		t.Helper()
		expect(t, c.dono.do("POST", "/v1/plataforma/pesquisas/"+id+"/encerrar", map[string]any{"motivo": motivoNovidade}), http.StatusNoContent)
	}
	if pesquisaDe(c.a) != "" {
		t.Fatal("sem pesquisa publicada não há cartão")
	}
	expect(t, c.a.do("POST", "/v1/plataforma/pesquisas", map[string]any{"pergunta": "Teste?", "alvo": "todas", "motivo": motivoNovidade}), http.StatusNotFound)
	expect(t, criar(map[string]any{"pergunta": "Teste?", "alvo": "todas", "motivo": "curto"}), http.StatusUnprocessableEntity)

	primeira := nova(c.tA)
	expect(t, criar(map[string]any{"pergunta": "Outra?", "alvo": "todas", "motivo": motivoNovidade}), http.StatusConflict)
	if pesquisaDe(c.a) != primeira || pesquisaDe(c.b) != "" {
		t.Fatalf("alvo da pesquisa: A=%q B=%q", pesquisaDe(c.a), pesquisaDe(c.b))
	}
	rota := "/v1/conta/pesquisa/" + primeira
	expect(t, c.b.do("POST", rota, map[string]any{"acao": "responder", "nota": 1}), http.StatusConflict)
	expect(t, c.a.do("POST", rota, map[string]any{"acao": "exibida"}), http.StatusNoContent)
	expect(t, c.a.do("POST", rota, map[string]any{"acao": "exibida"}), http.StatusNoContent)
	if pesquisaDe(c.a) != primeira {
		t.Fatal("quem só viu continua com o mesmo pedido")
	}
	expect(t, c.a.do("POST", rota, map[string]any{"acao": "responder"}), http.StatusUnprocessableEntity)
	expect(t, c.a.do("POST", rota, map[string]any{"acao": "responder", "nota": 11}), http.StatusUnprocessableEntity)
	expect(t, c.a.do("POST", rota, map[string]any{"acao": "responder", "nota": 8, "comentario": strings.Repeat("a", 1001)}), http.StatusUnprocessableEntity)
	expect(t, c.a.do("POST", rota, map[string]any{"acao": "responder", "nota": 8, "comentario": "  Bom.  "}), http.StatusNoContent)
	expect(t, c.a.do("POST", rota, map[string]any{"acao": "responder", "nota": 0}), http.StatusConflict) // uma resposta por pessoa
	if pesquisaDe(c.a) != "" {
		t.Fatal("respondida não volta")
	}
	var resp1 struct {
		Pesquisa struct {
			Respostas, Dispensas int
			Media                *float64
		}
		Itens []struct {
			Empresa, Comentario string
			Nota                int
		}
	}
	c.dono.do("GET", "/v1/plataforma/pesquisas/"+primeira+"/respostas", nil).JSON(&resp1)
	if resp1.Pesquisa.Respostas != 1 || resp1.Pesquisa.Media == nil || *resp1.Pesquisa.Media != 8 || len(resp1.Itens) != 1 || resp1.Itens[0].Comentario != "Bom." || resp1.Itens[0].Empresa == "" {
		t.Fatalf("respostas: %+v", resp1)
	}
	expect(t, c.a.do("GET", "/v1/plataforma/pesquisas/"+primeira+"/respostas", nil), http.StatusNotFound)

	// a tabela da plataforma não é lida pela empresa: a função só devolve o que cabe a quem pergunta
	encerrar(primeira)
	expect(t, c.dono.do("POST", "/v1/plataforma/pesquisas/"+primeira+"/encerrar", map[string]any{"motivo": motivoNovidade}), http.StatusNotFound)
	segunda := nova()
	if pesquisaDe(c.a) != "" {
		t.Fatal("A já foi perguntada há menos de 90 dias")
	}
	if pesquisaDe(c.b) != segunda {
		t.Fatal("B nunca foi perguntada")
	}
	expect(t, c.b.do("POST", "/v1/conta/pesquisa/"+segunda, map[string]any{"acao": "dispensar"}), http.StatusNoContent)
	if pesquisaDe(c.b) != "" {
		t.Fatal("«Agora não» não volta")
	}
	execSys(t, c.h, `UPDATE plataforma_pesquisas_respostas SET pedida_em = now() - interval '91 days'`)
	if pesquisaDe(c.a) != segunda {
		t.Fatal("depois de 90 dias A volta a ser perguntada")
	}
	// chave de API não responde pesquisa nem lê novidade: só pessoas
	chave, _ := c.h.chaveMCP(t, c.a, "Agente das novidades", "mcp:read", "mcp:write")
	expect(t, (&client{h: c.h, token: chave}).do("GET", "/v1/conta/pesquisa", nil), http.StatusForbidden)
}
