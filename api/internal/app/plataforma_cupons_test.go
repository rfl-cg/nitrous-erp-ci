package app_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

// SAAS-05: cupons do Nitrous. O cadastro de empresa nova (SAAS-04) chama iam.Cupom dentro da transação que cria a empresa; aqui a empresa é
// criada do mesmo jeito, na mesma transação, para provar o resgate sem depender da tela de cadastro.

type cuponsTeste struct {
	h       *harness
	dono    *client
	segredo string
}

func setupCupons(t *testing.T) *cuponsTeste {
	t.Helper()
	h := setupConsole(t)
	limpar := func() {
		if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_cupom_usos, plataforma_cupons;
			UPDATE plataforma_planos SET preco_mensal = NULL WHERE codigo IN ('essencial', 'pro', 'plus')`); err != nil {
			t.Fatal(err)
		}
	}
	limpar()
	t.Cleanup(limpar)
	dono := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	seg, _ := ligarDuasEtapas(t, h, dono)
	return &cuponsTeste{h: h, dono: dono, segredo: seg}
}

func (c *cuponsTeste) preco(plano, valor string) {
	c.h.t.Helper()
	if _, err := c.h.db.Sys.Exec(context.Background(), `UPDATE plataforma_planos SET preco_mensal = $2::numeric WHERE codigo = $1`, plano, valor); err != nil {
		c.h.t.Fatal(err)
	}
}

// cupom cria pelo console e devolve a resposta.
func (c *cuponsTeste) cupom(corpo map[string]any) map[string]any {
	c.h.t.Helper()
	if _, ok := corpo["motivo"]; !ok {
		corpo["motivo"] = "cupom criado no teste"
	}
	if corpo["tipo"] == "liberacao" && corpo["codigo_autenticador"] == nil {
		corpo["codigo_autenticador"] = codigoNovo(c.h.t.(*testing.T), c.h, c.segredo)
	}
	r := c.dono.do("POST", "/v1/plataforma/cupons", corpo)
	expect(c.h.t, r, 201)
	return r.M()
}

func (c *cuponsTeste) relogio(quando time.Time) {
	c.h.app.Plataforma.Now = func() time.Time { return quando }
}

// resgatar cria uma empresa nova e resgata o cupom na mesma transação, como o cadastro. Erro = nem a empresa existe.
func (c *cuponsTeste) resgatar(codigo, plano, ciclo, cnpj string) (uuid.UUID, iam.BeneficioCupom, error) {
	id := uuid.New()
	var b iam.BeneficioCupom
	ctx := context.Background()
	err := c.h.api.AppTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tenants (id, nome, situacao, plano, teste_ate) VALUES ($1, 'Nova', 'teste', $2, now() + interval '14 days')`, id, plano); err != nil {
			return err
		}
		var err error
		b, err = c.h.app.IAM.Cupons().Resgatar(ctx, tx, codigo, plano, ciclo, cnpj)
		return err
	})
	return id, b, err
}

func (c *cuponsTeste) texto(sql string, args ...any) string {
	c.h.t.Helper()
	var s string
	if err := c.h.db.Sys.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		c.h.t.Fatal(err)
	}
	return s
}

// erroNoCampo confere que o erro é de validação no campo e devolve a mensagem.
func erroNoCampo(t *testing.T, err error, campo string) string {
	t.Helper()
	var e *apperr.Error
	if !errors.As(err, &e) || e.Fields[campo] == "" {
		t.Fatalf("esperava erro no campo %s, veio %v", campo, err)
	}
	return e.Fields[campo]
}

func TestCuponsCriarEConferirAsRegras(t *testing.T) {
	c := setupCupons(t)
	outra, _ := c.h.empresa("Outra")
	expect(t, outra.do("GET", "/v1/plataforma/cupons", nil), 404)
	expect(t, outra.do("POST", "/v1/plataforma/cupons", map[string]any{"tipo": "teste_ampliado", "dias": 30, "motivo": "não sou o dono"}), 404)
	expect(t, c.h.anon().do("GET", "/v1/plataforma/cupons", nil), 401)

	campo := func(corpo map[string]any, nome string) {
		t.Helper()
		if _, ok := corpo["motivo"]; !ok {
			corpo["motivo"] = "cupom criado no teste"
		}
		r := c.dono.do("POST", "/v1/plataforma/cupons", corpo)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), `"body.`+nome+`"`) && !strings.Contains(string(r.Body), `"`+nome+`"`) {
			t.Fatalf("esperava o campo %s: %s", nome, r.Body)
		}
	}
	campo(map[string]any{"tipo": "teste_ampliado", "dias": 30, "motivo": "curto"}, "motivo")
	campo(map[string]any{"tipo": "percentual", "percentual": "101", "meses": 3}, "percentual")
	campo(map[string]any{"tipo": "percentual", "percentual": "10"}, "meses")
	campo(map[string]any{"tipo": "valor", "valor": "0", "meses": 3}, "valor")
	campo(map[string]any{"tipo": "teste_ampliado"}, "dias")
	campo(map[string]any{"tipo": "modulo_incluido", "servico": "nao_existe", "meses": 3}, "servico")
	campo(map[string]any{"tipo": "liberacao", "plano": "plus"}, "ate")
	campo(map[string]any{"tipo": "liberacao", "plano": "plus", "sem_prazo": true, "codigo": "ESCOLHIDO-1234"}, "codigo")
	campo(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "a b!"}, "codigo")
	campo(map[string]any{"tipo": "teste_ampliado", "dias": 30, "valido_ate": "2001-01-01"}, "valido_ate")
	campo(map[string]any{"tipo": "teste_ampliado", "dias": 30, "planos": []string{"fantasma"}}, "planos")

	// sorteado, em maiúsculas, sem letras que se confundem; escolhido normalizado e único
	sorteado := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 60})
	if cod := sorteado["codigo"].(string); len(cod) != 9 || strings.ContainsAny(cod, "ILO01") || cod != strings.ToUpper(cod) {
		t.Fatalf("código sorteado: %q", cod)
	}
	if !strings.HasSuffix(sorteado["link"].(string), "/cadastro#cupom="+sorteado["codigo"].(string)) || sorteado["descricao"] != "Período de teste de 60 dias" ||
		sorteado["um_por_cnpj"] != true || sorteado["publico"] != "novas" || sorteado["situacao"] != "ativo" {
		t.Fatalf("cupom criado: %v", sorteado)
	}
	escolhido := c.cupom(map[string]any{"tipo": "percentual", "percentual": "20", "meses": 3, "codigo": " bem vindo20 "})
	if escolhido["codigo"] != "BEMVINDO20" || escolhido["descricao"] != "20% de desconto na mensalidade por 3 meses" {
		t.Fatalf("cupom escolhido: %v", escolhido)
	}
	campo(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "BEMVINDO20"}, "codigo")

	// liberação: sem o autenticador não cria; com ele, uso único e 12 caracteres; o mesmo código do autenticador não vale duas vezes
	campo(map[string]any{"tipo": "liberacao", "plano": "plus", "sem_prazo": true}, "codigo_autenticador")
	codigo := codigoNovo(t, c.h, c.segredo)
	lib := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "sem_prazo": true, "max_usos": 500, "codigo_autenticador": codigo})
	if len(strings.ReplaceAll(lib["codigo"].(string), "-", "")) != 12 || lib["max_usos"] != float64(1) || lib["um_por_cnpj"] != false {
		t.Fatalf("liberação: %v", lib)
	}
	r := c.dono.do("POST", "/v1/plataforma/cupons", map[string]any{"tipo": "liberacao", "plano": "plus", "sem_prazo": true, "motivo": "reuso do código", "codigo_autenticador": codigo})
	if r.Status < 400 {
		t.Fatalf("o código do autenticador foi aceito de novo: %d %s", r.Status, r.Body)
	}
	if got := c.texto(`SELECT count(*)::text FROM plataforma_cupons WHERE tipo = 'liberacao'`); got != "1" {
		t.Fatalf("liberações criadas: %s", got)
	}
	if got := c.texto(`SELECT string_agg(DISTINCT acao, ',') FROM plataforma_auditoria WHERE alvo_tipo = 'cupom'`); got != "cupom.criar" {
		t.Fatalf("auditoria: %s", got)
	}
}

func TestCuponsPreviaDaAMesmaRespostaELimitaOsErros(t *testing.T) {
	c := setupCupons(t)
	c.preco("pro", "100")
	c.cupom(map[string]any{"tipo": "percentual", "percentual": "10", "meses": 3, "codigo": "VALE-PRO", "planos": []string{"pro"}})
	pausado := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "PAUSADO1"})
	expect(t, c.dono.do("POST", "/v1/plataforma/cupons/"+pausado["id"].(string)+"/pausar", map[string]any{"motivo": "pausado no teste", "versao": 1}), 200)
	c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "ESGOTADO", "max_usos": 1, "um_por_cnpj": false})
	if _, _, err := c.resgatar("ESGOTADO", "pro", "mensal", ""); err != nil {
		t.Fatal(err)
	}
	c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "DEPOIS01", "valido_de": diaRelogio(30)})

	anonimo := c.h.anon()
	previa := func(codigo, plano, ciclo string) resp {
		return anonimo.do("POST", "/v1/auth/cupom", map[string]any{"codigo": codigo, "plano": plano, "ciclo": ciclo})
	}
	ok := previa(" vale-pro ", "pro", "mensal")
	expect(t, ok, 200)
	m := ok.M()
	if m["desconto"] != "10.00" || m["vale_na_cobranca"] != true || m["id"] != nil {
		t.Fatalf("prévia: %s", ok.Body)
	}
	if r := previa("VALE-PRO", "pro", "anual"); r.Status != 422 || !strings.Contains(string(r.Body), "somente para o ciclo mensal") {
		t.Fatalf("anual: %d %s", r.Status, r.Body)
	}
	var respostas []string
	for _, x := range [][2]string{{"NAO-EXISTE", "pro"}, {"PAUSADO1", "pro"}, {"ESGOTADO", "pro"}, {"VALE-PRO", "plus"}, {"DEPOIS01", "pro"}} {
		r := previa(x[0], x[1], "mensal")
		expect(t, r, 422)
		p := r.M()
		delete(p, "instance")
		delete(p, "request_id")
		erros, _ := p["errors"].([]any)
		if len(erros) != 1 {
			t.Fatalf("%s: %s", x[0], r.Body)
		}
		respostas = append(respostas, erros[0].(map[string]any)["message"].(string))
	}
	for _, m := range respostas {
		if m != iam.CupomRecusado {
			t.Fatalf("respostas diferentes: %v", respostas)
		}
	}
	// cinco erros: o sexto é 429, mesmo com um código certo
	r := previa("VALE-PRO", "pro", "mensal")
	if r.Status != http.StatusTooManyRequests || r.Header.Get("Retry-After") == "" {
		t.Fatalf("depois de cinco erros: %d %s", r.Status, r.Body)
	}
}

func TestCuponsUltimoUsoDisputado(t *testing.T) {
	c := setupCupons(t)
	for _, caso := range []struct{ limite, cadastros int }{{1, 2}, {5, 20}} {
		codigo := "DISPUTA-" + strings.Repeat("X", caso.limite)
		c.cupom(map[string]any{"tipo": "modulo_incluido", "servico": "fiscal", "meses": 6, "codigo": codigo, "max_usos": caso.limite, "um_por_cnpj": false})
		var mu sync.Mutex
		var ganharam []uuid.UUID
		var perderam []uuid.UUID
		var wg sync.WaitGroup
		for range caso.cadastros {
			wg.Add(1)
			go func() {
				defer wg.Done()
				id, _, err := c.resgatar(codigo, "pro", "mensal", "")
				mu.Lock()
				defer mu.Unlock()
				var e *apperr.Error
				switch {
				case err == nil:
					ganharam = append(ganharam, id)
				case errors.As(err, &e) && e.Fields["cupom"] == iam.CupomRecusado:
					perderam = append(perderam, id)
				default:
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		if len(ganharam) != caso.limite || len(perderam) != caso.cadastros-caso.limite {
			t.Fatalf("%d cadastros com limite %d: %d ganharam", caso.cadastros, caso.limite, len(ganharam))
		}
		if got := c.texto(`SELECT count(*)::text FROM plataforma_cupom_usos u JOIN plataforma_cupons k ON k.id = u.cupom_id WHERE k.codigo = $1`, codigo); got != itoa(caso.limite) {
			t.Fatalf("usos gravados: %s", got)
		}
		for _, id := range perderam {
			if got := c.texto(`SELECT (SELECT count(*) FROM tenants WHERE id = $1)::text || (SELECT count(*) FROM plataforma_liberacoes WHERE empresa_id = $1)::text`, id); got != "00" {
				t.Fatalf("quem perdeu ficou com empresa ou benefício: %s", got)
			}
		}
	}
}

func TestCuponsUmPorCNPJ(t *testing.T) {
	c := setupCupons(t)
	c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 45, "codigo": "UM-CNPJ"})
	_, _, err := c.resgatar("UM-CNPJ", "pro", "mensal", "")
	erroNoCampo(t, err, "cnpj")
	if _, _, err := c.resgatar("um-cnpj", "pro", "mensal", "11.222.333/0001-81"); err != nil {
		t.Fatal(err)
	}
	_, _, err = c.resgatar("UM-CNPJ", "pro", "mensal", "11222333000181")
	erroNoCampo(t, err, "cnpj")
	// a prévia não conta que o CNPJ já usou: é a resposta de sempre
	r := c.h.anon().do("POST", "/v1/auth/cupom", map[string]any{"codigo": "UM-CNPJ", "plano": "pro", "cnpj": "11.222.333/0001-81"})
	if r.Status != 422 || !strings.Contains(string(r.Body), iam.CupomRecusado) {
		t.Fatalf("prévia com CNPJ usado: %d %s", r.Status, r.Body)
	}
	// só espaços = sem cupom: nada é gravado
	if _, b, err := c.resgatar("   ", "pro", "mensal", ""); err != nil || b.ID != uuid.Nil {
		t.Fatalf("sem cupom: %v %v", b, err)
	}
	c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 45, "codigo": "SEM-LIMITE-CNPJ", "um_por_cnpj": false})
	for range 2 {
		if _, _, err := c.resgatar("SEM-LIMITE-CNPJ", "pro", "mensal", ""); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCuponsDatasNoHorarioDeBrasilia(t *testing.T) {
	c := setupCupons(t)
	c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "ATE-MARCO", "valido_ate": "2031-03-10", "um_por_cnpj": false})
	c.cupom(map[string]any{"tipo": "modulo_incluido", "servico": "fiscal", "meses": 1, "codigo": "UM-MES", "um_por_cnpj": false})

	c.relogio(time.Date(2031, 3, 10, 23, 59, 59, 0, br.Fuso))
	if _, _, err := c.resgatar("ATE-MARCO", "pro", "mensal", ""); err != nil {
		t.Fatalf("o último segundo vale: %v", err)
	}
	c.relogio(time.Date(2031, 3, 11, 0, 0, 0, 0, br.Fuso))
	_, _, err := c.resgatar("ATE-MARCO", "pro", "mensal", "")
	erroNoCampo(t, err, "cupom")

	for _, caso := range []struct{ inicio, fim, vence string }{
		{"2031-01-31", "2031-02-28", "2031-03-01 00:00"},
		{"2032-01-31", "2032-02-29", "2032-03-01 00:00"},
		{"2032-02-29", "2032-03-29", "2032-03-30 00:00"},
	} {
		dia, _ := br.DataISOEm(caso.inicio, br.Fuso)
		c.relogio(dia.Add(22 * time.Hour)) // já é o dia seguinte em UTC
		id, b, err := c.resgatar("UM-MES", "pro", "mensal", "")
		if err != nil || b.Ate != caso.fim {
			t.Fatalf("%s + 1 mês: %v %v", caso.inicio, b.Ate, err)
		}
		got := c.texto(`SELECT to_char(ate AT TIME ZONE 'America/Sao_Paulo', 'YYYY-MM-DD HH24:MI') FROM plataforma_liberacoes WHERE empresa_id = $1 AND origem = 'cupom'`, id)
		if got != caso.vence {
			t.Fatalf("vencimento da liberação de %s: %s", caso.inicio, got)
		}
	}
}

func TestCuponsValoresELiberacaoNoCadastro(t *testing.T) {
	c := setupCupons(t)
	c.preco("pro", "149.90")
	c.cupom(map[string]any{"tipo": "percentual", "percentual": "33.333", "meses": 3, "codigo": "TERCO", "um_por_cnpj": false})
	c.cupom(map[string]any{"tipo": "valor", "valor": "500", "sem_prazo": true, "codigo": "QUINHENTOS", "um_por_cnpj": false})
	c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 60, "codigo": "SESSENTA", "um_por_cnpj": false})

	id, b, err := c.resgatar("TERCO", "pro", "mensal", "")
	if err != nil || b.Desconto != "49.97" || !b.NaCobranca {
		t.Fatalf("33,333%% de 149,90: %+v %v", b, err)
	}
	// só registra: a empresa continua em teste, no plano escolhido
	if got := c.texto(`SELECT t.situacao || '|' || t.plano || '|' || (u.beneficio ->> 'desconto') || '|' || u.origem FROM tenants t JOIN plataforma_cupom_usos u ON u.empresa_id = t.id WHERE t.id = $1`, id); got != "teste|pro|49.97|cadastro" {
		t.Fatalf("uso: %s", got)
	}
	if _, b, err = c.resgatar("QUINHENTOS", "pro", "mensal", ""); err != nil || b.Desconto != "149.90" {
		t.Fatalf("desconto não passa do preço: %+v %v", b, err)
	}
	if _, b, err = c.resgatar("TERCO", "essencial", "mensal", ""); err != nil || b.Desconto != "" {
		t.Fatalf("plano sem preço não tem valor de desconto: %+v %v", b, err)
	}
	_, _, err = c.resgatar("TERCO", "pro", "anual", "")
	erroNoCampo(t, err, "cupom")

	id, _, err = c.resgatar("SESSENTA", "pro", "mensal", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.texto(`SELECT (round(extract(epoch FROM teste_ate - created_at) / 86400))::int::text FROM tenants WHERE id = $1`, id); got != "60" {
		t.Fatalf("dias de teste: %s", got)
	}

	ate := diaRelogio(90)
	lib := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "ate": ate})
	id, b, err = c.resgatar(lib["codigo"].(string), "essencial", "anual", "")
	if err != nil || b.Plano != "plus" {
		t.Fatalf("liberação no cadastro: %+v %v", b, err)
	}
	dia, _ := br.DataISOEm(ate, br.Fuso)
	got := c.texto(`SELECT situacao || '|' || plano || '|' || to_char(teste_ate AT TIME ZONE 'America/Sao_Paulo', 'YYYY-MM-DD HH24:MI') FROM tenants WHERE id = $1`, id)
	if quer := "teste|plus|" + br.DataEm(br.FimDoDia(dia)) + " 00:00"; got != quer {
		t.Fatalf("liberação com data: %s, quero %s", got, quer)
	}
	semFim := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "sem_prazo": true})
	id, _, err = c.resgatar(semFim["codigo"].(string), "essencial", "mensal", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.texto(`SELECT situacao || '|' || plano || '|' || (teste_ate IS NULL)::text FROM tenants WHERE id = $1`, id); got != "ativa|plus|true" {
		t.Fatalf("liberação sem prazo: %s", got)
	}
	_, _, err = c.resgatar(semFim["codigo"].(string), "essencial", "mensal", "")
	erroNoCampo(t, err, "cupom")

	// empresa que já existia antes da transação não resgata como nova
	ctx := context.Background()
	err = c.h.api.AppTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
			return err
		}
		_, err := c.h.app.IAM.Cupons().Resgatar(ctx, tx, "SESSENTA", "pro", "mensal", "")
		return err
	})
	erroNoCampo(t, err, "cupom")

	// pausar entre a prévia e o resgate
	p := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 20, "codigo": "PAUSAR-DEPOIS", "um_por_cnpj": false})
	expect(t, c.h.anon().do("POST", "/v1/auth/cupom", map[string]any{"codigo": "PAUSAR-DEPOIS", "plano": "pro"}), 200)
	expect(t, c.dono.do("POST", "/v1/plataforma/cupons/"+p["id"].(string)+"/pausar", map[string]any{"motivo": "pausado no teste", "versao": 1}), 200)
	_, _, err = c.resgatar("PAUSAR-DEPOIS", "pro", "mensal", "")
	erroNoCampo(t, err, "cupom")
}

// empresaDe devolve o id da empresa do e-mail.
func (c *cuponsTeste) empresaDe(email string) uuid.UUID {
	c.h.t.Helper()
	return uuid.MustParse(c.texto(`SELECT tenant_id::text FROM users WHERE email = $1`, email))
}

func (c *cuponsTeste) aplicar(cupom map[string]any, empresa uuid.UUID, codigoAut string) resp {
	return c.dono.do("POST", "/v1/plataforma/cupons/"+cupom["id"].(string)+"/aplicar",
		map[string]any{"empresa_id": empresa, "motivo": "aplicado no teste", "codigo_autenticador": codigoAut})
}

func (c *cuponsTeste) retirarUltimoUso(empresa uuid.UUID, cupom map[string]any) map[string]any {
	c.h.t.Helper()
	uso := c.texto(`SELECT id::text FROM plataforma_cupom_usos WHERE empresa_id = $1 AND cupom_id = $2`, empresa, cupom["id"])
	r := c.dono.do("POST", "/v1/plataforma/cupons/usos/"+uso+"/retirar", map[string]any{"motivo": "retirado no teste"})
	expect(c.h.t, r, 200)
	return r.M()
}

func TestCuponsAplicarAEmpresaExistenteERetirar(t *testing.T) {
	c := setupCupons(t)
	cli, email := c.h.empresa("Ja Cliente")
	empresa := c.empresaDe(email)
	if _, err := c.h.db.Sys.Exec(context.Background(), `UPDATE tenants SET situacao = 'ativa', sem_limites = true, plano = 'essencial', teste_ate = NULL WHERE id = $1`, empresa); err != nil {
		t.Fatal(err)
	}
	estado := func() string {
		return c.texto(`SELECT situacao || '|' || plano || '|' || sem_limites::text || '|' || (teste_ate IS NULL)::text FROM tenants WHERE id = $1`, empresa)
	}

	novas := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "SO-NOVAS", "um_por_cnpj": false})
	expect(t, c.aplicar(novas, empresa, ""), 409)
	teste := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "SO-TESTE", "publico": "todas", "um_por_cnpj": false})
	expect(t, c.aplicar(teste, empresa, ""), 422)
	comCNPJ := c.cupom(map[string]any{"tipo": "percentual", "percentual": "5", "meses": 2, "codigo": "PEDE-CNPJ", "publico": "todas"})
	expect(t, c.aplicar(comCNPJ, empresa, ""), 422)

	// liberação: sem o autenticador não aplica; com ele, mantém a isenção de limites e volta ao que era ao retirar
	ate := diaRelogio(30)
	lib := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "ate": ate, "publico": "todas"})
	expect(t, c.aplicar(lib, empresa, ""), 422)
	codigo := codigoNovo(t, c.h, c.segredo)
	expect(t, c.aplicar(lib, empresa, codigo), 200)
	if got := estado(); got != "teste|plus|true|false" {
		t.Fatalf("depois de liberar: %s", got)
	}
	// o prazo vira somente consulta pela guarda que já existia
	expect(t, cli.do("POST", "/v1/chaves-api", map[string]any{"nome": "antes do prazo", "escopos": []string{"mcp:read"}}), 201)
	fim, _ := br.DataISOEm(ate, br.Fuso)
	c.relogio(br.FimDoDia(fim).Add(time.Second))
	r := cli.do("POST", "/v1/chaves-api", map[string]any{"nome": "depois do prazo", "escopos": []string{"mcp:read"}})
	if r.Status != 409 || !strings.Contains(string(r.Body), "somente consulta") {
		t.Fatalf("fim da liberação: %d %s", r.Status, r.Body)
	}
	c.h.app.Plataforma.Now = time.Now
	expect(t, c.aplicar(lib, empresa, codigoNovo(t, c.h, c.segredo)), 409) // uso único
	if got := c.retirarUltimoUso(empresa, lib); got["situacao_restaurada"] != true {
		t.Fatalf("retirada: %v", got)
	}
	if got := estado(); got != "ativa|essencial|true|true" {
		t.Fatalf("depois de retirar: %s", got)
	}

	// empresa alterada depois do cupom continua como está
	outra := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "sem_prazo": true, "publico": "todas"})
	expect(t, c.aplicar(outra, empresa, codigoNovo(t, c.h, c.segredo)), 200)
	if _, err := c.h.db.Sys.Exec(context.Background(), `UPDATE tenants SET plano = 'pro' WHERE id = $1`, empresa); err != nil {
		t.Fatal(err)
	}
	if got := c.retirarUltimoUso(empresa, outra); got["situacao_restaurada"] != false {
		t.Fatalf("retirada depois de mudar: %v", got)
	}
	if got := estado(); got != "ativa|pro|true|true" {
		t.Fatalf("não mexe no que mudou depois: %s", got)
	}
	if got := c.texto(`SELECT string_agg(DISTINCT acao, ',' ORDER BY acao) FROM plataforma_auditoria WHERE empresa_id = $1`, empresa); got != "cupom.aplicar,cupom.retirar_beneficio" {
		t.Fatalf("auditoria: %s", got)
	}
}

func TestCuponsDoisDoMesmoServicoEAcumulo(t *testing.T) {
	c := setupCupons(t)
	_, email := c.h.empresa("Dois Cupons")
	empresa := c.empresaDe(email)
	liberacao := func() string {
		return c.texto(`SELECT coalesce(string_agg(coalesce(to_char(ate AT TIME ZONE 'America/Sao_Paulo', 'YYYY-MM-DD'), 'sem prazo'), ','), 'nenhuma')
			FROM plataforma_liberacoes WHERE empresa_id = $1 AND origem = 'cupom' AND revogado_em IS NULL`, empresa)
	}
	dia := func(meses int) string {
		hoje, _ := br.DataISO(br.DataEm(relogioFixo(t)))
		return br.SomarMeses(hoje, meses).AddDate(0, 0, 1).Format(br.LayoutData) // o fim é a meia-noite do dia seguinte
	}
	novo := func(codigo string, meses int, acumula bool) map[string]any {
		return c.cupom(map[string]any{"tipo": "modulo_incluido", "servico": "fiscal", "meses": meses, "codigo": codigo, "publico": "todas", "um_por_cnpj": false, "acumulavel": acumula})
	}
	// uma liberação de cupom vencida e não retirada continua «em aberto» na tabela: o cupom a substitui, sem erro
	if _, err := c.h.db.Sys.Exec(context.Background(), `INSERT INTO plataforma_liberacoes (id, empresa_id, servico, origem, ate, motivo)
		VALUES (gen_random_uuid(), $1, 'fiscal', 'cupom', '2001-01-01', 'vencida do teste')`, empresa); err != nil {
		t.Fatal(err)
	}
	curto, longo := novo("FISCAL-3", 3, true), novo("FISCAL-9", 9, true)
	expect(t, c.aplicar(curto, empresa, ""), 200)
	expect(t, c.aplicar(longo, empresa, ""), 200) // segundo cupom do mesmo serviço: estende a mesma liberação
	if got := liberacao(); got != dia(9) {
		t.Fatalf("liberação estendida: %s, quero %s", got, dia(9))
	}
	expect(t, c.aplicar(curto, empresa, ""), 422) // o mesmo cupom duas vezes
	c.retirarUltimoUso(empresa, longo)
	if got := liberacao(); got != dia(3) {
		t.Fatalf("sobra o que o primeiro cupom dá: %s", got)
	}
	c.retirarUltimoUso(empresa, curto)
	if got := liberacao(); got != "nenhuma" {
		t.Fatalf("sem cupom não sobra liberação: %s", got)
	}

	sozinho, outro := novo("SOZINHO", 2, false), novo("OUTRO", 2, true)
	expect(t, c.aplicar(sozinho, empresa, ""), 200)
	r := c.aplicar(outro, empresa, "")
	if r.Status != 422 || !strings.Contains(string(r.Body), "não permite acumular") {
		t.Fatalf("acúmulo: %d %s", r.Status, r.Body)
	}
}

func TestCuponsEditarPausarExcluirEListar(t *testing.T) {
	c := setupCupons(t)
	usado := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "USADO-01", "um_por_cnpj": false, "valido_ate": "2031-01-01", "parceiro": "Contabilidade Exemplo"})
	url := "/v1/plataforma/cupons/" + usado["id"].(string)
	corpo := func(versao int, mudar map[string]any) map[string]any {
		m := map[string]any{"tipo": "teste_ampliado", "dias": 30, "um_por_cnpj": false, "valido_ate": "2031-01-01", "versao": versao, "motivo": "edição no teste"}
		for k, v := range mudar {
			m[k] = v
		}
		return m
	}
	r := c.dono.do("PUT", url, corpo(1, map[string]any{"dias": 45}))
	expect(t, r, 200)                                    // antes do primeiro uso o benefício muda
	expect(t, c.dono.do("PUT", url, corpo(1, nil)), 409) // outra aba, versão antiga
	expect(t, c.dono.do("PUT", url, corpo(2, map[string]any{"codigo": "OUTRO-NOME"})), 422)
	if _, _, err := c.resgatar("USADO-01", "pro", "mensal", ""); err != nil {
		t.Fatal(err)
	}
	expect(t, c.dono.do("PUT", url, corpo(2, map[string]any{"dias": 90})), 422)
	expect(t, c.dono.do("PUT", url, corpo(2, map[string]any{"dias": 45, "max_usos": 10, "parceiro": "Outro parceiro"})), 200)
	expect(t, c.dono.do("POST", url+"/excluir", map[string]any{"motivo": "excluir o usado", "versao": 3}), 409)
	expect(t, c.dono.do("POST", url+"/prorrogar", map[string]any{"motivo": "prorrogar para trás", "versao": 3, "valido_ate": "2030-12-31"}), 422)
	r = c.dono.do("POST", url+"/prorrogar", map[string]any{"motivo": "prorrogado no teste", "versao": 3, "valido_ate": "2031-02-01"})
	expect(t, r, 200)
	if r.M()["valido_ate"] != "2031-02-01" {
		t.Fatalf("prorrogação: %s", r.Body)
	}
	expect(t, c.dono.do("POST", url+"/reativar", map[string]any{"motivo": "reativar o ativo", "versao": 4}), 409)
	expect(t, c.dono.do("POST", url+"/encerrar", map[string]any{"motivo": "encerrado no teste", "versao": 4}), 200)
	expect(t, c.dono.do("POST", url+"/reativar", map[string]any{"motivo": "reativar o fim", "versao": 5}), 409)
	// encerrar não retira o benefício
	if got := c.texto(`SELECT count(*)::text FROM plataforma_cupom_usos WHERE retirado_em IS NULL`); got != "1" {
		t.Fatalf("usos depois de encerrar: %s", got)
	}

	novo := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "NUNCA-USADO"})
	var lista struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	for filtro, quer := range map[string]string{"": "NUNCA-USADO,USADO-01", "situacao=ativos": "NUNCA-USADO", "situacao=encerrados": "USADO-01",
		"q=outro%20parc": "USADO-01", "sort=codigo&order=asc": "NUNCA-USADO,USADO-01", "per_page=1&page=2": "USADO-01"} {
		r := c.dono.do("GET", "/v1/plataforma/cupons?"+filtro, nil)
		expect(t, r, 200)
		r.JSON(&lista)
		var cods []string
		for _, i := range lista.Items {
			cods = append(cods, i["codigo"].(string))
		}
		if got := strings.Join(cods, ","); got != quer {
			t.Fatalf("filtro %q: %s, quero %s", filtro, got, quer)
		}
	}
	r = c.dono.do("GET", url+"/usos", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if lista.Total != 1 || lista.Items[0]["empresa"] != "Nova" || lista.Items[0]["origem"] != "cadastro" {
		t.Fatalf("usos: %s", r.Body)
	}
	r = c.dono.do("GET", "/v1/plataforma/cupons/resumo", nil)
	expect(t, r, 200)
	if m := r.M(); m["ativos"] != float64(1) || m["empresas_com_cupom"] != float64(1) || m["liberadas_sem_pagamento"] != float64(0) {
		t.Fatalf("resumo: %s", r.Body)
	}
	expect(t, c.dono.do("POST", "/v1/plataforma/cupons/"+novo["id"].(string)+"/excluir", map[string]any{"motivo": "nunca foi usado", "versao": 1}), 204)
	expect(t, c.dono.do("GET", "/v1/plataforma/cupons/"+novo["id"].(string)+"/usos", nil), 404)
}
