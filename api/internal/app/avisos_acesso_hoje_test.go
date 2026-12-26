package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
)

// Quem recebe cada aviso (sino, push, WhatsApp, Telegram) e quem pode ser escolhido como destinatário usa o acesso de hoje da pessoa:
// ação desligada, grupo adicional e campo oculto. Em compat vale o grupo principal, como sempre.

// permsAmploAvisos libera todos os tipos de aviso do catálogo.
var permsAmploAvisos = []string{"cadastros.*", "itens.*", "estoque.*", "vendas.*", "financeiro.*", "fiscal.*", "relatorios.*", "config.*",
	"agenda.*", "alcada.*", "mcp.*", "ia.usar", "canais.*", "integracoes.*", "marketing.*", "conversas.responder"}

var permsNadaAvisos = []string{"cadastros.fornecedores.ver"}

var negadasAvisos = []string{"financeiro.pagar.ver", "financeiro.receber.ver", "fiscal.notas.ver", "fiscal.nfse.ver", "estoque.compras.ver", "ia.usar", "alcada.aprovar"}

type cenarioAvisoHoje struct {
	h      *harness
	x      cenarioLojas
	tenant uuid.UUID
	cl     map[string]*client
	id     map[string]uuid.UUID
}

func (c cenarioAvisoHoje) sql(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := c.h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// montarAvisoHoje: «amplo» (tudo pelo grupo), «nada», «negado» (amplo com ações a desligar), «extra» (nada, com o amplo como grupo
// adicional) e «campo» (amplo com custo e crédito a ocultar). As restrições existem desde já: em compat não valem.
func montarAvisoHoje(t *testing.T, nome string) cenarioAvisoHoje {
	t.Helper()
	h := setup(t)
	c := cenarioAvisoHoje{h: h, x: novoCenarioLojas(t, h, nome), cl: map[string]*client{}, id: map[string]uuid.UUID{}}
	for quem, perms := range map[string][]string{"amplo": permsAmploAvisos, "nada": permsNadaAvisos, "negado": permsAmploAvisos, "extra": permsNadaAvisos, "campo": permsAmploAvisos} {
		c.cl[quem] = usuarioComLojas(t, h, c.x.admin, nome+" "+quem, perms, []string{c.x.lojaA})
		c.id[quem], c.tenant = idDoEmail(t, h, emailDe(t, h, c.cl[quem]))
	}
	c.cl["admin"] = c.x.admin
	c.id["admin"] = uuid.MustParse(idDe(t, h, c.x.admin))
	c.sql(t, `INSERT INTO usuario_grupos (tenant_id, usuario_id, grupo_id) SELECT $1, $2, grupo_id FROM users WHERE id = $3`, c.tenant, c.id["extra"], c.id["amplo"])
	for _, a := range negadasAvisos {
		c.sql(t, `INSERT INTO usuario_ajustes (tenant_id, usuario_id, acao, efeito, motivo, por_id) VALUES ($1, $2, $3, 'desliga', 'teste', $2)`, c.tenant, c.id["negado"], a)
	}
	for _, classe := range []string{"custo", "credito"} {
		c.sql(t, `INSERT INTO politica_campos (tenant_id, sujeito_tipo, sujeito_id, classe, modo) VALUES ($1, 'usuario', $2, $3, 'ocultar')`, c.tenant, c.id["campo"], classe)
	}
	// todos os tipos ligados no sino (alguns nascem desligados)
	var chaves []string
	for _, a := range notificacoes.Avisos() {
		chaves = append(chaves, a.Chave)
	}
	c.sql(t, `INSERT INTO notificacao_preferencias (tenant_id, user_id, aviso, sino) SELECT u.tenant_id, u.id, a, true FROM users u, unnest($2::text[]) a WHERE u.tenant_id = $1
		ON CONFLICT (user_id, aviso) DO UPDATE SET sino = true`, c.tenant, chaves)
	return c
}

func (c cenarioAvisoHoje) ativar(t *testing.T) {
	t.Helper()
	camadasAtivas(t, c.h, c.id["amplo"])
	c.sql(t, `UPDATE users SET acesso_versao = acesso_versao + 1 WHERE tenant_id = $1`, c.tenant)
}

// esperado é a regra do grupo principal (a da main), com o que as camadas mudam quando ligadas.
func esperadoAviso(quem string, a notificacoes.TipoAviso, ativo bool) bool {
	grupo := map[string][]string{"admin": {"*"}, "amplo": permsAmploAvisos, "nada": permsNadaAvisos, "negado": permsAmploAvisos, "extra": permsNadaAvisos, "campo": permsAmploAvisos}[quem]
	p := authctx.Principal{Perms: grupo}
	if ativo {
		switch quem {
		case "extra":
			p.Perms = append(slices.Clone(permsNadaAvisos), permsAmploAvisos...)
		case "negado":
			p.PermsNega = slices.Sorted(slices.Values(negadasAvisos))
		case "campo":
			if a.Chave == notificacoes.CustoSubiu || a.Chave == notificacoes.CreditoEstourado {
				return false
			}
		}
	}
	if a.Permissao == "" {
		return true
	}
	return slices.ContainsFunc(strings.Split(a.Permissao, "|"), p.Can)
}

// conferirTipos confere, para cada tipo de aviso, os três caminhos que escolhem quem recebe: o aviso da empresa, a gravação para uma
// pessoa e a conferência antes de mandar por fora (WhatsApp).
func (c cenarioAvisoHoje) conferirTipos(t *testing.T, ativo bool) {
	t.Helper()
	for _, a := range notificacoes.Avisos() {
		empresa := uuid.New()
		individual, pode := map[string]bool{}, map[string]bool{}
		txEmpresa(t, c.h, c.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
			ctx = authctx.With(ctx, authctx.Principal{TenantID: c.tenant, Tipo: "sistema", Canal: "agendador"})
			if _, err := notificacoes.AvisarEmpresaTx(ctx, tx, notificacoes.NovoAviso{Tipo: a.Chave, EventoID: empresa, Titulo: "Empresa", Texto: "x", Link: "/"}); err != nil {
				return err
			}
			for quem, id := range c.id {
				var err error
				if individual[quem], err = notificacoes.GravarAvisoTx(ctx, tx, notificacoes.NovoAviso{Tipo: a.Chave, UserID: id, EventoID: uuid.New(), Titulo: "Pessoa", Texto: "x", Link: "/"}); err != nil {
					return err
				}
				if pode[quem], err = notificacoes.PodeReceberTx(ctx, tx, id, a.Chave, nil); err != nil {
					return err
				}
			}
			return nil
		})
		for quem, id := range c.id {
			quer := esperadoAviso(quem, a, ativo)
			daEmpresa := contar(t, c.h, `SELECT count(*) FROM notificacoes WHERE evento_id = $1 AND user_id = $2`, empresa, id) == 1
			if daEmpresa != quer || individual[quem] != quer || pode[quem] != quer {
				t.Errorf("%s / %s: empresa %v, pessoa %v, fora %v; esperado %v", a.Chave, quem, daEmpresa, individual[quem], pode[quem], quer)
			}
		}
	}
}

func TestAvisoHojeCompatIgualAoGrupoPrincipal(t *testing.T) {
	montarAvisoHoje(t, "Av59 Compat").conferirTipos(t, false)
}

func TestAvisoHojeComCamadas(t *testing.T) {
	c := montarAvisoHoje(t, "Av59 Ativo")
	c.ativar(t)
	c.conferirTipos(t, true)
}

// Aviso gravado antes de o campo ser oculto não aparece mais no sino da pessoa.
func TestAvisoHojeSinoEscondeCampoOculto(t *testing.T) {
	c := montarAvisoHoje(t, "Av59 Sino")
	c.conferirTipos(t, false)
	tem := func(quem, chave string) bool {
		for _, i := range notifs(t, c.cl[quem], "?per_page=200").Items {
			if i.Aviso == chave {
				return true
			}
		}
		return false
	}
	for _, aviso := range []string{notificacoes.CustoSubiu, notificacoes.CreditoEstourado} {
		if !tem("campo", aviso) {
			t.Fatalf("em compat %s aparece no sino", aviso)
		}
	}
	c.ativar(t)
	for _, aviso := range []string{notificacoes.CustoSubiu, notificacoes.CreditoEstourado} {
		if tem("campo", aviso) {
			t.Errorf("campo oculto: %s continua no sino", aviso)
		}
		if !tem("amplo", aviso) {
			t.Errorf("sem restrição: %s sumiu do sino", aviso)
		}
	}
}

// Pelo despachante de verdade: quem não pode não recebe o título e o texto no push; quem pode por um grupo adicional recebe.
func TestAvisoHojePush(t *testing.T) {
	c := montarAvisoHoje(t, "Av59 Push")
	f := c.h.app.PushFalso
	for quem, id := range c.id {
		c.sql(t, `INSERT INTO push_assinaturas (id, tenant_id, user_id, endpoint, p256dh, auth, categorias, rotulo)
			VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, '{financeiro,estoque}', 'teste')`, c.tenant, id, "https://push.nitrous.test/"+quem, p256dhValido, authValido)
	}
	rodada := func(tipo string, carga map[string]any) []string {
		limpaEventos(t, c.h)
		f.Limpar()
		publicaNaLoja(t, c.h, c.tenant, tipo, uuid.New(), &c.x.lojaA, carga)
		entregaTudo(t, c.h)
		var quem []string
		for _, e := range f.Enviados() {
			quem = append(quem, strings.TrimPrefix(e.Assinatura.Endpoint, "https://push.nitrous.test/"))
		}
		slices.Sort(quem)
		return quem
	}
	conta := map[string]any{"tipo": "pagar", "valor": "150.00", "vencimento": "2026-12-28", "numero": 7, "dias": 3}
	custo := map[string]any{"n": 2, "produto": "Produto teste", "alta_pct": "12"}
	confere := func(onde string, veio []string, quer ...string) {
		if !slices.Equal(veio, quer) {
			t.Errorf("%s: push para %v, esperado %v", onde, veio, quer)
		}
	}
	confere("compat, conta", rodada(eventos.LancamentoVencendo, conta), "admin", "amplo", "campo", "negado")
	confere("compat, custo", rodada(eventos.CustoSubiu, custo), "admin", "amplo", "campo", "negado")
	c.ativar(t)
	confere("camadas, conta", rodada(eventos.LancamentoVencendo, conta), "admin", "amplo", "campo", "extra")
	confere("camadas, custo", rodada(eventos.CustoSubiu, custo), "admin", "amplo", "extra", "negado")
}

// As listas de quem pode ser escolhido como destinatário (avisos por e-mail e resumo diário) usam o mesmo acesso.
func TestAvisoHojeDestinatarios(t *testing.T) {
	c := montarAvisoHoje(t, "Av59 Listas")
	admin := c.x.admin
	conferir := func(onde string, quer map[string]bool) {
		var avisos struct {
			Usuarios []struct {
				ID    uuid.UUID
				Tipos []string
			}
		}
		var resumo struct {
			Usuarios []struct {
				ID          uuid.UUID
				PodeReceber bool `json:"pode_receber"`
			}
		}
		r := admin.do("GET", "/v1/config/avisos-email", nil)
		expect(t, r, 200)
		r.JSON(&avisos)
		r = admin.do("GET", "/v1/ia/resumo/config", nil)
		expect(t, r, 200)
		r.JSON(&resumo)
		for quem, pode := range quer {
			var pagar, ia bool
			for _, u := range avisos.Usuarios {
				if u.ID == c.id[quem] {
					pagar = slices.Contains(u.Tipos, "pagar")
				}
			}
			for _, u := range resumo.Usuarios {
				if u.ID == c.id[quem] {
					ia = u.PodeReceber
				}
			}
			if pagar != pode || ia != pode {
				t.Errorf("%s, %s: avisos %v, resumo %v; esperado %v", onde, quem, pagar, ia, pode)
			}
			status := map[bool]int{true: 200, false: 422}[pode]
			if r := admin.do("PUT", "/v1/config/avisos-email", map[string]any{"avisos": []any{aviso("pagar", true, 10, c.id[quem].String())}}); r.Status != status {
				t.Errorf("%s, %s: salvar avisos %d %s", onde, quem, r.Status, r.Body)
			}
			corpo := map[string]any{"ativo": true, "hora": "08:00", "dias_semana": []int{1}, "tipos": []string{"pagar"}, "sino": true, "email": false, "destinatarios": []string{c.id[quem].String()}}
			if r := admin.do("PUT", "/v1/ia/resumo/config", corpo); r.Status != status {
				t.Errorf("%s, %s: salvar resumo %d %s", onde, quem, r.Status, r.Body)
			}
		}
	}
	conferir("compat", map[string]bool{"amplo": true, "nada": false, "negado": true, "extra": false, "campo": true})
	c.ativar(t)
	conferir("camadas", map[string]bool{"amplo": true, "nada": false, "negado": false, "extra": true, "campo": true})
}
