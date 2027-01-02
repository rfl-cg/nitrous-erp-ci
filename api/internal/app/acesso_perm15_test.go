package app_test

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/token"
	"strings"
	"sync"
	"testing"
)

func TestIsolamentoAcessoPERM15(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Link Aprova")
	b, emB := h.empresa("Link Outra")
	x := montarVendas(t, c)
	a, _ := usuarioNoGrupo(t, h, c, "Link Pessoal", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, c, "venda", "70,00", true, nil)
	tenant := tenantDe(t, h, email)
	modosPERM19(t, h, tenant, `{"vendas":"ativo"}`)
	p := authctx.Principal{TenantID: tenant, Tipo: "usuario", Canal: "api", Perms: []string{"*"}, AcessoModos: map[string]string{"vendas": "ativo"}}
	var uid uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT u.id,v.id FROM users u JOIN users v ON v.tenant_id=u.tenant_id AND u.id<>v.id WHERE u.email=$1`, email).Scan(&p.UserID, &uid); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE alcada_regras SET fluxo=jsonb_build_object('canal','whatsapp','niveis',jsonb_build_array(jsonb_build_object('pessoa',$2::text))) WHERE tenant_id=$1`, tenant, uid.String()); err != nil {
		t.Fatal(err)
	}
	s := aprovacao.NewService(h.api)
	var segredo string
	s.Simular = func(canal string, dest uuid.UUID, msg string) error {
		if dest != uid || strings.Contains(msg, email) {
			t.Fatal("mensagem indevida")
		}
		if canal == "whatsapp" {
			return errors.New("sem rede")
		}
		if canal != "email" {
			t.Fatal(canal)
		}
		_, segredo, _ = strings.Cut(msg, "/a#")
		return nil
	}
	novo := func() uuid.UUID {
		id := orcamentoAlcadaVenda(t, c, x, "5", "", "78,00")
		ap, err := s.Solicitar(authctx.With(ctx, p), aprovacao.SolicitarAprovacaoInput{Tipo: "venda", AlvoID: uuid.MustParse(id)})
		if err != nil || len(segredo) != 22 {
			t.Fatalf("emissão: %v", err)
		}
		return ap.ID
	}
	ap := novo()
	path := "/v1/aprovacoes/link"
	body := map[string]any{"token": segredo, "acao": "aprovar"}
	if a.do("GET", path, nil).Status < 400 {
		t.Fatal("GET aceito")
	}
	expect(t, b.do("POST", path, body), 404)
	expect(t, c.do("POST", path, body), 404)
	expect(t, h.anon().do("POST", path, body), 401)
	tb := tenantDe(t, h, emB)
	txEmpresa(t, h, tb, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM aprovacao_links").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal(n)
		}
		return nil
	})
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO aprovacao_links(tenant_id,aprovacao_id,usuario_id,nivel,token_hash,expira_em) SELECT $1,$2,id,1,$3,now() FROM users WHERE email=$4`, tb, ap, token.Hash("outro"), emB); err == nil {
		t.Fatal("FK cruzada aceita")
	}
	var prontos sync.WaitGroup
	prontos.Add(2)
	inicio := make(chan struct{})
	resultados := make(chan int, 2)
	for range 2 {
		go func() {
			prontos.Done()
			<-inicio
			resultados <- a.do("POST", path, body).Status
		}()
	}
	prontos.Wait()
	close(inicio)
	r1, r2 := <-resultados, <-resultados
	if (r1 == 200) == (r2 == 200) {
		t.Fatalf("reuso: %d %d", r1, r2)
	}
	expect(t, a.do("POST", path, body), 404)
	ap = novo()
	body["token"] = segredo
	if _, err := h.db.Sys.Exec(ctx, `UPDATE aprovacao_links SET expira_em=now() WHERE aprovacao_id=$1`, ap); err != nil {
		t.Fatal(err)
	}
	expect(t, a.do("POST", path, body), 404)
}
