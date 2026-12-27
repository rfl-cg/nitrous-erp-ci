package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/seguranca"
)

// PERM-26 (docs/modulos/permissoes-v2.md §19): acesso de emergência. Nunca silenciosa (alerta fixo, trilha em cada requisição), só do dono e de
// quem ele marcou, com o motivo e o aplicativo autenticador, nunca para chave de API, vencimento e revisão de outra pessoa.

func idPessoa26(t *testing.T, c *client) uuid.UUID {
	t.Helper()
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	return uuid.MustParse(me["user_id"].(string))
}

func TestAcessoPERM26Emergencia(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	t.Cleanup(func() { acessolog.UsarBanco(nil) })
	acessolog.UsarBanco(h.api)
	avanca := relogioDe(h)
	dono, email := h.empresa("Emergencia Loja")
	tenant := tenantDe(t, h, email)
	// a pessoa comum tem só config.seguranca (para provar a revisão própria recusada) e nada de config.grupos
	comum, _ := usuarioNoGrupo(t, h, dono, "Pessoa Emergencia", []string{"cadastros.clientes.ver", "config.seguranca"})
	idComum := idPessoa26(t, comum)
	motivo := "O gerente está sem celular e a política travou as vendas da loja"
	valido := map[string]any{"motivo": motivo, "codigo": "000000"}

	// sem estar marcada, a pessoa não entra; com o motivo curto, 422
	expect(t, comum.do("POST", "/v1/acesso/emergencia", valido), 403)
	expect(t, dono.do("POST", "/v1/acesso/emergencia", map[string]any{"motivo": "curto", "codigo": "123456"}), 422)
	// o dono sem a verificação em duas etapas por aplicativo não entra (sem 2FA não há emergência)
	if r := dono.do("POST", "/v1/acesso/emergencia", map[string]any{"motivo": motivo, "codigo": "123456"}); r.Status != 403 {
		t.Fatalf("sem 2FA devia recusar: %d %s", r.Status, r.Body)
	}
	// só o dono marca quem pode (no máximo 3); a pessoa comum não
	expect(t, comum.do("PUT", "/v1/acesso/emergencia/config", map[string]any{"duracao_min": 15, "pessoas": []string{idComum.String()}}), 403)
	expect(t, dono.do("PUT", "/v1/acesso/emergencia/config", map[string]any{"duracao_min": 14, "pessoas": []string{}}), 422)
	expect(t, dono.do("PUT", "/v1/acesso/emergencia/config", map[string]any{"duracao_min": 15, "pessoas": []string{idPessoa26(t, dono).String()}}), 422) // o dono não se marca
	expect(t, dono.do("PUT", "/v1/acesso/emergencia/config", map[string]any{"duracao_min": 15, "pessoas": []string{idComum.String()}}), 200)

	// a empresa desliga todos os alertas e o sino/e-mail: o alerta da emergência sai mesmo assim
	tipos := dono.do("GET", "/v1/config/seguranca", nil).M()["tipos"].([]any)
	var chaves []string
	for _, x := range tipos {
		chave := x.(map[string]any)["chave"].(string)
		if chave == "emergencia_ativada" {
			t.Fatal("o alerta da emergência não pode aparecer na configuração")
		}
		chaves = append(chaves, chave)
	}
	expect(t, dono.do("PUT", "/v1/config/seguranca", map[string]any{"desligados": chaves, "sino": false, "email": false, "destinatarios": []string{}}), 200)
	expect(t, dono.do("PUT", "/v1/config/seguranca", map[string]any{"desligados": []string{"emergencia_ativada"}, "sino": true, "email": true, "destinatarios": []string{}}), 422)

	// a pessoa liga o aplicativo; sem o código certo não entra, com ele entra
	seg, _ := ligarDuasEtapas(t, h, comum)
	avanca(1)
	expect(t, comum.do("GET", "/v1/grupos-acesso", nil), 403)
	expect(t, comum.do("POST", "/v1/acesso/emergencia", map[string]any{"motivo": motivo, "codigo": "000000"}), 422)
	avanca(1)
	r := comum.do("POST", "/v1/acesso/emergencia", map[string]any{"motivo": motivo, "codigo": codigoAgora(t, h, seg)})
	expect(t, r, 201)
	idEmerg := r.M()["id"].(string)
	// Sem gravação síncrona nem mesmo uma leitura em emergência passa.
	acessolog.UsarBanco(nil)
	expect(t, comum.do("GET", "/v1/grupos-acesso", nil), 503)
	acessolog.UsarBanco(h.api)
	// em emergência: libera o que a política negava, o /auth/me mostra o fim e uma segunda entrada é recusada
	expect(t, comum.do("GET", "/v1/grupos-acesso", nil), 200)
	me := comum.do("GET", "/v1/auth/me", nil).M()
	if me["emergencia_ate"] == nil || len(me["permissoes"].([]any)) != 1 || me["permissoes"].([]any)[0] != "*" {
		t.Fatalf("o /auth/me devia mostrar a emergência e o «*»: %v", me)
	}
	avanca(1)
	expect(t, comum.do("POST", "/v1/acesso/emergencia", map[string]any{"motivo": motivo, "codigo": codigoAgora(t, h, seg)}), 409)
	// nunca silenciosa: alerta fixo e uma linha da trilha por requisição, todas com emergencia = true
	if n := contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE tipo = 'emergencia_ativada' AND tenant_id = $1`, tenant); n != 1 {
		t.Fatalf("o alerta de emergência devia sair mesmo com os alertas desligados: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM acesso_log WHERE tenant_id = $1 AND usuario_id = $2 AND emergencia AND evento = 'emergencia' AND dominio = 'grupos-acesso'`, tenant, idComum); n < 1 {
		t.Fatalf("a requisição em emergência não entrou na trilha: %d", n)
	}
	// o dono (outra pessoa) vê a emergência, o motivo e a revisão pendente só depois de encerrada
	lista := dono.do("GET", "/v1/acesso/emergencia", nil)
	expect(t, lista, 200)
	if lista.M()["total"].(float64) != 1 {
		t.Fatalf("lista: %s", lista.Body)
	}
	expect(t, dono.do("POST", "/v1/acesso/emergencia/"+idEmerg+"/revisao", map[string]any{"revisao": "Conferi o que foi feito e está tudo certo"}), 409) // ainda em andamento

	// encerra: volta a recusar, o relatório conta as requisições, a revisão fica pendente
	enc := comum.do("POST", "/v1/acesso/emergencia/encerrar", nil)
	expect(t, enc, 200)
	rel := enc.M()["relatorio"].(map[string]any)
	if rel["requisicoes"].(float64) < 1 || enc.M()["revisao_pendente"] != true {
		t.Fatalf("relatório/revisão: %s", enc.Body)
	}
	expect(t, comum.do("GET", "/v1/grupos-acesso", nil), 403)
	expect(t, comum.do("POST", "/v1/acesso/emergencia/encerrar", nil), 409)
	if n := contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE tipo = 'emergencia_encerrada' AND tenant_id = $1`, tenant); n != 1 {
		t.Fatalf("o alerta de fim: %d", n)
	}
	// revisão: quem usou não revisa; outra pessoa revisa uma vez
	expect(t, comum.do("POST", "/v1/acesso/emergencia/"+idEmerg+"/revisao", map[string]any{"revisao": "Eu mesmo conferi tudo e está certo"}), 403)
	expect(t, dono.do("POST", "/v1/acesso/emergencia/"+idEmerg+"/revisao", map[string]any{"revisao": "curta"}), 422)
	expect(t, dono.do("POST", "/v1/acesso/emergencia/"+idEmerg+"/revisao", map[string]any{"revisao": "Conferi o que foi feito e está tudo certo"}), 200)
	expect(t, dono.do("POST", "/v1/acesso/emergencia/"+idEmerg+"/revisao", map[string]any{"revisao": "Conferi o que foi feito e está tudo certo"}), 409)
	if p := dono.do("GET", "/v1/acesso/emergencia?pendentes=true", nil); p.M()["total"].(float64) != 0 {
		t.Fatalf("depois da revisão não há pendente: %s", p.Body)
	}

	// vencimento: vale por relógio na hora; a rotina fecha, avisa e depois cobra a revisão atrasada
	avanca(1)
	expect(t, comum.do("POST", "/v1/acesso/emergencia", map[string]any{"motivo": motivo, "codigo": codigoAgora(t, h, seg)}), 201)
	expect(t, comum.do("GET", "/v1/grupos-acesso", nil), 200)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE users SET emergencia_ate = now() - interval '1 minute' WHERE id = $1`, idComum); err != nil {
		t.Fatal(err)
	}
	expect(t, comum.do("GET", "/v1/grupos-acesso", nil), 403)
	enc2, cob, err := h.app.Seguranca.RodarEmergencias(ctx)
	if err != nil || enc2 != 1 || cob != 0 {
		t.Fatalf("rotina: encerradas=%d cobradas=%d err=%v", enc2, cob, err)
	}
	if n := contar(t, h, `SELECT count(*) FROM acesso_emergencia WHERE tenant_id = $1 AND encerrado_por = 'prazo'`, tenant); n != 1 {
		t.Fatalf("a emergência vencida devia fechar por prazo: %d", n)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_emergencia SET revisar_ate = now() - interval '1 hour' WHERE tenant_id = $1 AND revisado_em IS NULL`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, cob, err = h.app.Seguranca.RodarEmergencias(ctx); err != nil || cob != 1 {
		t.Fatalf("a revisão atrasada devia ser cobrada: cobradas=%d err=%v", cob, err)
	}
	if n := contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE tipo = 'emergencia_sem_revisao' AND tenant_id = $1`, tenant); n != 1 {
		t.Fatalf("alerta de revisão atrasada: %d", n)
	}
	// a trilha continua íntegra com todas as linhas de emergência
	if v := verificar27(t, h, tenant, time.Now().Add(-time.Hour), time.Now().Add(time.Hour)); !v.Integro {
		t.Fatalf("a cadeia quebrou: %+v", v)
	}
}

// Chave de API e agente nunca entram em emergência (invariante 3 do §5.6): o service recusa quem não é a pessoa na tela.
func TestAcessoPERM26SoAPessoaNaTela(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Emergencia Chave")
	tenant := tenantDe(t, h, email)
	for _, p := range []authctx.Principal{
		{TenantID: tenant, UserID: uuid.New(), Tipo: "chave_api", Canal: "api", Perms: []string{"*"}},
		{TenantID: tenant, UserID: uuid.New(), Tipo: "oauth", Canal: "mcp", Perms: []string{"*"}},
		{TenantID: tenant, UserID: uuid.New(), Tipo: "usuario", Canal: "mcp", Perms: []string{"*"}},
	} {
		ctx := authctx.With(context.Background(), p)
		if _, err := h.app.Seguranca.IniciarEmergencia(ctx, seguranca.EmergenciaIniciarIn{Motivo: "Preciso agir agora porque a política travou tudo", Codigo: "123456"}); err == nil {
			t.Errorf("%s/%s entrou em emergência", p.Tipo, p.Canal)
		}
	}
}

// Isolamento: a empresa B não lê nem grava o acesso de emergência nem a configuração da A, e a FK composta recusa a pessoa de outra empresa.
func TestIsolamentoAcessoEmergencia(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	adminA, emailA := h.empresa("Emerg Iso A")
	_, emailB := h.empresa("Emerg Iso B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	idA := idPessoa26(t, adminA)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO acesso_emergencia (id, tenant_id, usuario_id, motivo, fim_previsto, revisar_ate) VALUES (gen_random_uuid(), $1, $2, 'Motivo de teste com mais de vinte letras', now() + interval '1 hour', now() + interval '7 days')`, tenantA, idA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO acesso_emergencia_config (tenant_id, duracao_min) VALUES ($1, 30)`, tenantA); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		for _, tabela := range []string{"acesso_emergencia", "acesso_emergencia_config"} {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("a empresa B enxerga %d linha(s) de %s da A", n, tabela)
			}
		}
		for _, sql := range []string{
			`INSERT INTO acesso_emergencia (id, tenant_id, usuario_id, motivo, fim_previsto, revisar_ate) VALUES (gen_random_uuid(), '` + tenantA.String() + `', '` + idA.String() + `', 'Motivo de teste com mais de vinte letras', now() + interval '1 hour', now() + interval '7 days')`,
			`INSERT INTO acesso_emergencia (id, tenant_id, usuario_id, motivo, fim_previsto, revisar_ate) VALUES (gen_random_uuid(), '` + tenantB.String() + `', '` + idA.String() + `', 'Motivo de teste com mais de vinte letras', now() + interval '1 hour', now() + interval '7 days')`,
			`INSERT INTO acesso_emergencia_config (tenant_id, duracao_min) VALUES ('` + tenantA.String() + `', 90)`,
		} {
			if _, err := tx.Exec(ctx, `SAVEPOINT s`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, sql); err == nil {
				t.Errorf("a empresa B gravou na A (ou usou a pessoa dela): %s", sql)
			}
			if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`); err != nil {
				return err
			}
		}
		return nil
	})
}
