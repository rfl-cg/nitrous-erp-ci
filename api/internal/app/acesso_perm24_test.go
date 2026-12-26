package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PERM-24 (docs/modulos/permissoes-v2.md §24.1): rascunho, impacto, publicação, versões e restauração da política de acesso. A prova de uma
// pessoa é a ação config.equipes.ver (rota GET /v1/equipes), com o módulo «config» em modo ativo.

func grupoDe24(t *testing.T, x p22, usuario string) string {
	t.Helper()
	r := x.admin.do("GET", "/v1/acesso/pessoas/"+usuario, nil)
	expect(t, r, 200)
	return r.M()["grupo_id"].(string)
}

func rascunho24(grupo, nome string, permissoes []string) map[string]any {
	return map[string]any{"grupos": []map[string]any{{"grupo_id": grupo, "nome": nome, "permissoes": permissoes}}}
}

func lista24(r resp, chave string) []any {
	l, _ := r.M()[chave].([]any)
	return l
}

// O rascunho não muda nada; o impacto bate com a visão efetiva depois de publicar; restaurar cria versão nova e preserva o histórico.
func TestAcessoPERM24RascunhoImpactoPublicarERestaurar(t *testing.T) {
	x := novoP22(t, "Perm24 Fluxo")
	x.modo(t, `{"config":"ativo"}`)
	u, uid := x.pessoa(t, "Vend24", []string{acao22})
	g := grupoDe24(t, x, uid)
	expect(t, u.do("GET", "/v1/equipes", nil), 200)

	// sem rascunho
	r := x.admin.do("GET", "/v1/acesso/politica/rascunho", nil)
	expect(t, r, 200)
	if r.M()["existe"] != false {
		t.Fatalf("não deveria haver rascunho: %s", r.Body)
	}

	// o rascunho tira a permissão: nada muda na hora
	r = x.admin.do("PUT", "/v1/acesso/politica/rascunho", rascunho24(g, "Vend24 sem equipes", []string{}))
	expect(t, r, 200)
	idRasc := r.M()["id"].(string)
	expect(t, u.do("GET", "/v1/equipes", nil), 200)
	if d := lista24(r, "diff"); len(d) != 1 {
		t.Fatalf("o rascunho deveria trazer o diff de 1 grupo: %s", r.Body)
	}

	// o impacto diz quem perde o quê (a mesma conta do simulador) e o resumo traz a frase
	r = x.admin.do("GET", "/v1/acesso/politica/rascunho/impacto", nil)
	expect(t, r, 200)
	var imp struct {
		Pessoas []struct {
			ID    string   `json:"id"`
			Ganha []string `json:"ganha"`
			Perde []string `json:"perde"`
		} `json:"pessoas"`
		Resumo   []string `json:"resumo"`
		Bloqueia bool     `json:"bloqueia"`
	}
	r.JSON(&imp)
	if len(imp.Pessoas) != 1 || imp.Pessoas[0].ID != uid || !slices.Equal(imp.Pessoas[0].Perde, []string{acao22}) || len(imp.Pessoas[0].Ganha) != 0 {
		t.Fatalf("impacto inesperado: %s", r.Body)
	}
	if !slices.Contains(imp.Resumo, "1 pessoa perde "+acao22) || imp.Bloqueia {
		t.Fatalf("resumo inesperado: %s", r.Body)
	}

	// publicar: o efeito é o previsto, a versão guarda o diff legível e o hash
	r = x.admin.do("POST", "/v1/acesso/politica/rascunhos/"+idRasc+"/publicar", map[string]any{"motivo": "Tirar equipes do vendedor"})
	expect(t, r, 200)
	var pub struct {
		Publicada bool `json:"publicada"`
		Versao    struct {
			Versao int64                       `json:"versao"`
			Hash   string                      `json:"hash"`
			Diff   []struct{ Linhas []string } `json:"diff"`
		} `json:"versao"`
	}
	r.JSON(&pub)
	if !pub.Publicada || pub.Versao.Versao != 1 || len(pub.Versao.Hash) != 64 || len(pub.Versao.Diff) != 1 || !strings.Contains(strings.Join(pub.Versao.Diff[0].Linhas, "|"), "− "+acao22) {
		t.Fatalf("publicação inesperada: %s", r.Body)
	}
	expect(t, u.do("GET", "/v1/equipes", nil), 403)
	if l := efetivo22(t, x.admin, uid, acao22); l["em_vigor"] != false {
		t.Fatalf("a visão efetiva não bate com o impacto previsto: %v", l)
	}
	if r = x.admin.do("GET", "/v1/acesso/politica/rascunho", nil); r.M()["existe"] != false {
		t.Fatalf("o rascunho publicado deveria sumir: %s", r.Body)
	}

	// versão 2: devolve a permissão; depois restaura a 1 (sem equipes): cria a 3 e as outras ficam como estavam
	expect(t, x.admin.do("PUT", "/v1/acesso/politica/rascunho", rascunho24(g, "Vend24", []string{acao22})), 200)
	r = x.admin.do("GET", "/v1/acesso/politica/rascunho", nil)
	expect(t, x.admin.do("POST", "/v1/acesso/politica/rascunhos/"+r.M()["id"].(string)+"/publicar", map[string]any{"motivo": "Devolver equipes"}), 200)
	expect(t, u.do("GET", "/v1/equipes", nil), 200)
	// restaurar a versão atual não muda nada
	expect(t, x.admin.do("POST", "/v1/acesso/politica/versoes/2/restaurar", map[string]any{"motivo": "Sem mudança"}), 409)
	r = x.admin.do("GET", "/v1/acesso/politica/versoes/1/impacto", nil)
	expect(t, r, 200)
	r.JSON(&imp)
	if len(imp.Pessoas) != 1 || !slices.Equal(imp.Pessoas[0].Perde, []string{acao22}) {
		t.Fatalf("o impacto da restauração deveria mostrar a perda: %s", r.Body)
	}
	r = x.admin.do("POST", "/v1/acesso/politica/versoes/1/restaurar", map[string]any{"motivo": "Voltar ao estado da versão 1"})
	expect(t, r, 200)
	r.JSON(&pub)
	if !pub.Publicada || pub.Versao.Versao != 3 {
		t.Fatalf("restaurar deveria criar a versão 3: %s", r.Body)
	}
	expect(t, u.do("GET", "/v1/equipes", nil), 403)
	r = x.admin.do("GET", "/v1/acesso/politica/versoes", nil)
	expect(t, r, 200)
	var vs []struct {
		Versao         int64  `json:"versao"`
		RestauraVersao *int64 `json:"restaura_versao"`
		Hash           string `json:"hash"`
	}
	r.JSON(&vs)
	if len(vs) != 3 || vs[0].Versao != 3 || vs[0].RestauraVersao == nil || *vs[0].RestauraVersao != 1 || vs[1].Hash == vs[2].Hash {
		t.Fatalf("o histórico deveria ter 3 versões, a 3 restaurando a 1: %s", r.Body)
	}
	expect(t, x.admin.do("GET", "/v1/acesso/politica/versoes/9", nil), 404)
}

// Grupo que mudou depois de entrar no rascunho recusa a publicação; quem não tem uma permissão não a escreve no rascunho.
func TestAcessoPERM24RascunhoDesatualizadoEEscalada(t *testing.T) {
	x := novoP22(t, "Perm24 Recusas")
	x.modo(t, `{"config":"ativo"}`)
	_, uid := x.pessoa(t, "Vend24b", []string{acao22})
	g := grupoDe24(t, x, uid)

	r := x.admin.do("PUT", "/v1/acesso/politica/rascunho", rascunho24(g, "Vend24b", []string{}))
	expect(t, r, 200)
	id := r.M()["id"].(string)
	// alguém edita o grupo pela tela de hoje (grava na hora)
	expect(t, x.admin.do("PUT", "/v1/grupos-acesso/"+g, map[string]any{"nome": "Vend24b renomeado", "permissoes": []string{acao22}}), 200)
	r = x.admin.do("GET", "/v1/acesso/politica/rascunho", nil)
	if d := lista24(r, "desatualizados"); len(d) != 1 {
		t.Fatalf("o rascunho deveria apontar o grupo desatualizado: %s", r.Body)
	}
	r = x.admin.do("POST", "/v1/acesso/politica/rascunhos/"+id+"/publicar", map[string]any{"motivo": "Tentativa por cima"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "rascunho_desatualizado") {
		t.Fatalf("o código do conflito deveria ser rascunho_desatualizado: %s", r.Body)
	}
	if n := contar(t, x.h, `SELECT count(*) FROM politica_versoes WHERE tenant_id = $1`, x.tenant); n != 0 {
		t.Fatalf("a recusa não pode deixar versão: %d", n)
	}

	// escalada: quem só administra grupos não escreve no rascunho o que não tem
	adm, _ := x.pessoa(t, "Adm24", []string{"config.grupos"})
	expect(t, adm.do("PUT", "/v1/acesso/politica/rascunho", rascunho24(g, "Vend24b", []string{"financeiro.*"})), 403)
	// ... nem publica o rascunho de outra pessoa sem a opção a quatro mãos
	expect(t, adm.do("POST", "/v1/acesso/politica/rascunhos/"+id+"/publicar", map[string]any{"motivo": "Não é meu"}), 403)
	// sem a permissão de administrar grupos, nada disso existe
	semPerm, _ := x.pessoa(t, "Sem24", []string{"config.equipes.ver"})
	expect(t, semPerm.do("GET", "/v1/acesso/politica/versoes", nil), 403)
	expect(t, semPerm.do("PUT", "/v1/acesso/politica/rascunho", rascunho24(g, "xx", []string{})), 403)
}

// Publicação a quatro mãos: o autor envia à revisão, outra pessoa que administra os grupos confirma; o autor não confirma o próprio rascunho.
func TestAcessoPERM24QuatroMaos(t *testing.T) {
	x := novoP22(t, "Perm24 Quatro Maos")
	x.modo(t, `{"config":"ativo"}`)
	u, uid := x.pessoa(t, "Vend24c", []string{acao22})
	g := grupoDe24(t, x, uid)
	adm, _ := x.pessoa(t, "Rev24", []string{"config.grupos", acao22})

	expect(t, x.admin.do("PUT", "/v1/acesso/politica/configuracao", map[string]any{"quatro_maos": true}), 200)
	r := x.admin.do("PUT", "/v1/acesso/politica/rascunho", rascunho24(g, "Vend24c", []string{}))
	expect(t, r, 200)
	id := r.M()["id"].(string)
	r = x.admin.do("POST", "/v1/acesso/politica/rascunhos/"+id+"/publicar", map[string]any{"motivo": "Pedido de revisão"})
	expect(t, r, 200)
	if r.M()["publicada"] != false || r.M()["estado"] != "aguardando_revisao" {
		t.Fatalf("deveria só ir à revisão: %s", r.Body)
	}
	expect(t, u.do("GET", "/v1/equipes", nil), 200)
	// o autor não publica o próprio rascunho; o revisor o enxerga e confirma
	expect(t, x.admin.do("POST", "/v1/acesso/politica/rascunhos/"+id+"/publicar", map[string]any{"motivo": "De novo"}), 403)
	var revs []map[string]any
	adm.do("GET", "/v1/acesso/politica/revisoes", nil).JSON(&revs)
	if len(revs) != 1 || revs[0]["id"] != id {
		t.Fatalf("o revisor deveria ver o rascunho do colega: %v", revs)
	}
	r = adm.do("POST", "/v1/acesso/politica/rascunhos/"+id+"/publicar", map[string]any{"motivo": "Revisado e confirmado"})
	expect(t, r, 200)
	if r.M()["publicada"] != true {
		t.Fatalf("o revisor deveria publicar: %s", r.Body)
	}
	expect(t, u.do("GET", "/v1/equipes", nil), 403)
	var revisor *string
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT (SELECT nome FROM users WHERE id = revisor_id) FROM politica_versoes WHERE tenant_id = $1 AND versao = 1`, x.tenant).Scan(&revisor); err != nil || revisor == nil {
		t.Fatalf("a versão deveria guardar o revisor: %v %v", revisor, err)
	}
	// restaurar também passa pelo revisor: vira o rascunho de quem pede
	r = x.admin.do("POST", "/v1/acesso/politica/versoes/1/restaurar", map[string]any{"motivo": "Nada a restaurar"})
	expect(t, r, 409) // a política em vigor já é a da versão 1
	// ligar a opção sem um segundo administrador é recusado
	y := novoP22(t, "Perm24 Um So")
	y.modo(t, `{"config":"ativo"}`)
	expect(t, y.admin.do("PUT", "/v1/acesso/politica/configuracao", map[string]any{"quatro_maos": true}), 409)
}

func TestIsolamentoAcessoPERM24(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	admA, emailA := h.empresa("PERM24 Iso A")
	admB, emailB := h.empresa("PERM24 Iso B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	var userA, userB uuid.UUID
	for _, e := range []struct {
		email string
		id    *uuid.UUID
	}{{emailA, &userA}, {emailB, &userB}} {
		if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, e.email).Scan(e.id); err != nil {
			t.Fatal(err)
		}
	}
	xa := p22{h: h, admin: admA, tenant: tenantA}
	_, uidA := xa.pessoa(t, "Iso24A", []string{acao22})
	gA := grupoDe24(t, xa, uidA)
	r := admA.do("PUT", "/v1/acesso/politica/rascunho", rascunho24(gA, "Iso24A", []string{}))
	expect(t, r, 200)
	rascA := r.M()["id"].(string)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO politica_versoes (tenant_id, versao, snapshot, diff, autor_id, hash) VALUES ($1, 1, '{}', '[]', $2, sha256('a'))`, tenantA, userA); err != nil {
		t.Fatal(err)
	}
	// pela API, a empresa B não enxerga nem age sobre o que é da A
	expect(t, admB.do("GET", "/v1/acesso/politica/versoes/1", nil), 404)
	expect(t, admB.do("POST", "/v1/acesso/politica/rascunhos/"+rascA+"/publicar", map[string]any{"motivo": "invasão"}), 404)
	expect(t, admB.do("GET", "/v1/acesso/politica/rascunhos/"+rascA, nil), 404)
	expect(t, admB.do("PUT", "/v1/acesso/politica/rascunho", rascunho24(gA, "grupo da A", []string{})), 422)
	var vs []any
	admB.do("GET", "/v1/acesso/politica/versoes", nil).JSON(&vs)
	if len(vs) != 0 {
		t.Fatalf("a B enxerga versões da A: %v", vs)
	}

	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		for _, tabela := range []string{"politica_versoes", "politica_rascunhos"} {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, tenantA).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("a empresa B enxerga %d linha(s) de %s da A", n, tabela)
			}
		}
		for _, sql := range []string{`UPDATE politica_rascunhos SET estado = 'aguardando_revisao' WHERE tenant_id = $1`, `DELETE FROM politica_rascunhos WHERE tenant_id = $1`} {
			if tag, err := tx.Exec(ctx, sql, tenantA); err != nil || tag.RowsAffected() != 0 {
				t.Errorf("B alterou a A: %s %v %v", sql, tag, err)
			}
		}
		return nil
	})
	recusa := func(oque, sql string, args ...any) {
		t.Helper()
		txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, sql, args...); err == nil {
				t.Errorf("deveria recusar: %s", oque)
			}
			return nil
		})
	}
	recusa("gravar rascunho na empresa A", `INSERT INTO politica_rascunhos (id, tenant_id, autor_id) VALUES (gen_random_uuid(), $1, $2)`, tenantA, userA)
	recusa("rascunho da B com autor da A", `INSERT INTO politica_rascunhos (id, tenant_id, autor_id) VALUES (gen_random_uuid(), $1, $2)`, tenantB, userA)
	recusa("gravar versão na empresa A", `INSERT INTO politica_versoes (tenant_id, versao, snapshot, diff, autor_id, hash) VALUES ($1, 2, '{}', '[]', $2, sha256('b'))`, tenantA, userB)
	recusa("versão da B restaurando versão da A", `INSERT INTO politica_versoes (tenant_id, versao, snapshot, diff, autor_id, hash, restaura_versao) VALUES ($1, 5, '{}', '[]', $2, sha256('c'), 1)`, tenantB, userB)
	recusa("editar o histórico", `UPDATE politica_versoes SET motivo = 'x'`)
	recusa("apagar o histórico", `DELETE FROM politica_versoes`)
}
