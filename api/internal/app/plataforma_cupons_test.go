package app_test

import (
	"context"
	"errors"
	"fmt"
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
	fixar := func(sql string, args ...any) {
		t.Helper()
		if _, err := c.h.db.Sys.Exec(context.Background(), sql, append([]any{empresa}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	estado := func() string {
		return c.texto(`SELECT situacao || '|' || plano || '|' || sem_limites::text || '|' || coalesce(to_char(teste_ate AT TIME ZONE 'America/Sao_Paulo', 'YYYY-MM-DD HH24:MI'), '-') FROM tenants WHERE id = $1`, empresa)
	}
	meiaNoite := func(dia string) string {
		d, _ := br.DataISOEm(dia, br.Fuso)
		return br.DataEm(br.FimDoDia(d)) + " 00:00"
	}

	// empresa ativa não recebe liberação, com data ou sem: continua como estava
	fixar(`UPDATE tenants SET situacao = 'ativa', sem_limites = true, plano = 'essencial', teste_ate = NULL WHERE id = $1`)
	comData := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "ate": diaRelogio(30), "publico": "todas"})
	semData := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "sem_prazo": true, "publico": "todas"})
	for _, l := range []map[string]any{comData, semData} {
		r := c.aplicar(l, empresa, codigoNovo(t, c.h, c.segredo))
		if r.Status != 422 || !strings.Contains(string(r.Body), "somente para empresa em teste") {
			t.Fatalf("liberação em empresa ativa: %d %s", r.Status, r.Body)
		}
	}
	if got := estado(); got != "ativa|essencial|true|-" {
		t.Fatalf("a ativa mudou: %s", got)
	}
	novas := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "SO-NOVAS", "um_por_cnpj": false})
	expect(t, c.aplicar(novas, empresa, ""), 409)
	teste := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "SO-TESTE", "publico": "todas", "um_por_cnpj": false})
	expect(t, c.aplicar(teste, empresa, ""), 422)
	comCNPJ := c.cupom(map[string]any{"tipo": "percentual", "percentual": "5", "meses": 2, "codigo": "PEDE-CNPJ", "publico": "todas"})
	expect(t, c.aplicar(comCNPJ, empresa, ""), 422)

	// em teste: a isenção de limites continua, as condições anteriores voltam na retirada e o fim vira somente consulta
	fim := diaRelogio(60)
	fixar(`UPDATE tenants SET situacao = 'teste', teste_ate = $2::date::timestamp AT TIME ZONE 'America/Sao_Paulo' WHERE id = $1`, diaRelogio(10))
	fixar(`INSERT INTO plataforma_contratos (empresa_id, plano, preco_mensal, max_usuarios, todos_servicos) VALUES ($1, 'essencial', 55.50, 7, true)`)
	contrato := func() string {
		return c.texto(`SELECT count(*)::text || '|' || coalesce(bool_or(a.congelado), false)::text || '|' || coalesce(max(a.preco_mensal)::text, '-') || '|' || coalesce(max(a.max_usuarios)::text, '-')
			FROM plataforma_contratos k CROSS JOIN LATERAL app_contrato_empresa(k.empresa_id) a WHERE k.empresa_id = $1`, empresa)
	}
	antes := contrato()
	if !strings.HasPrefix(antes, "1|true|55.50|7") {
		t.Fatalf("condições anteriores: %s", antes)
	}
	lib := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "ate": fim, "publico": "todas"})
	expect(t, c.aplicar(lib, empresa, ""), 422)
	expect(t, c.aplicar(lib, empresa, codigoNovo(t, c.h, c.segredo)), 200)
	if got := estado(); got != "teste|plus|true|"+meiaNoite(fim) {
		t.Fatalf("depois de liberar: %s", got)
	}
	if got := contrato(); !strings.HasPrefix(got, "1|false|") {
		t.Fatalf("a linha fica guardada e sem efeito no outro plano: %s", got)
	}
	expect(t, cli.do("POST", "/v1/chaves-api", map[string]any{"nome": "antes do prazo", "escopos": []string{"mcp:read"}}), 201)
	dia, _ := br.DataISOEm(fim, br.Fuso)
	c.relogio(br.FimDoDia(dia).Add(time.Second))
	r := cli.do("POST", "/v1/chaves-api", map[string]any{"nome": "depois do prazo", "escopos": []string{"mcp:read"}})
	if r.Status != 409 || !strings.Contains(string(r.Body), "somente consulta") {
		t.Fatalf("fim da liberação: %d %s", r.Status, r.Body)
	}
	c.h.app.Plataforma.Now = time.Now
	expect(t, c.aplicar(lib, empresa, codigoNovo(t, c.h, c.segredo)), 409) // uso único
	if got := c.retirarUltimoUso(empresa, lib); got["situacao_restaurada"] != true {
		t.Fatalf("retirada: %v", got)
	}
	if got := estado(); got != "teste|essencial|true|"+diaRelogio(10)+" 00:00" {
		t.Fatalf("depois de retirar: %s", got)
	}
	if got := contrato(); got != antes {
		t.Fatalf("preço e limites voltam: %s, quero %s", got, antes)
	}

	// o prazo nunca encurta
	fixar(`UPDATE tenants SET teste_ate = $2::date::timestamp AT TIME ZONE 'America/Sao_Paulo' WHERE id = $1`, diaRelogio(90))
	curta := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "ate": diaRelogio(2), "publico": "todas"})
	expect(t, c.aplicar(curta, empresa, codigoNovo(t, c.h, c.segredo)), 200)
	if got := estado(); got != "teste|plus|true|"+diaRelogio(90)+" 00:00" {
		t.Fatalf("liberação curta encurtou o teste: %s", got)
	}
	c.retirarUltimoUso(empresa, curta)
	// teste ampliado que não passa do prazo atual é recusado e não consome o uso
	menor := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 7, "codigo": "SETE-DIAS", "publico": "todas", "um_por_cnpj": false})
	r = c.aplicar(menor, empresa, "")
	if r.Status != 422 || !strings.Contains(string(r.Body), "não passa do período de teste atual") {
		t.Fatalf("teste menor: %d %s", r.Status, r.Body)
	}
	if got := c.texto(`SELECT count(*)::text FROM plataforma_cupom_usos WHERE cupom_id = $1`, menor["id"]); got != "0" {
		t.Fatalf("o uso foi consumido: %s", got)
	}

	// mudar o plano à mão continua apagando as condições anteriores; a empresa alterada depois do cupom fica como está
	outra := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "sem_prazo": true, "publico": "todas"})
	expect(t, c.aplicar(outra, empresa, codigoNovo(t, c.h, c.segredo)), 200)
	expect(t, c.dono.do("POST", "/v1/plataforma/empresas/"+empresa.String()+"/acoes", map[string]any{"acao": "mudar_plano", "plano": "pro", "motivo": "plano mudado no teste"}), 200)
	if got := contrato(); !strings.HasPrefix(got, "0|") {
		t.Fatalf("mudar o plano à mão apaga: %s", got)
	}
	if got := c.retirarUltimoUso(empresa, outra); got["situacao_restaurada"] != false {
		t.Fatalf("retirada depois de mudar: %v", got)
	}
	// a isenção já tinha caído com a mudança manual do plano; a retirada não a devolve
	if got := estado(); got != "ativa|pro|false|-" {
		t.Fatalf("não mexe no que mudou depois: %s", got)
	}
	if got := c.texto(`SELECT string_agg(DISTINCT acao, ',' ORDER BY acao) FROM plataforma_auditoria WHERE empresa_id = $1 AND acao LIKE 'cupom.%'`, empresa); got != "cupom.aplicar,cupom.retirar_beneficio" {
		t.Fatalf("auditoria: %s", got)
	}
}

func TestCuponsRetirarDoMaisNovoParaOMaisAntigo(t *testing.T) {
	c := setupCupons(t)
	_, email := c.h.empresa("Dois Testes")
	empresa := c.empresaDe(email)
	fim := func() string {
		return c.texto(`SELECT teste_ate::text FROM tenants WHERE id = $1`, empresa)
	}
	novo := func(codigo string, dias int) map[string]any {
		return c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": dias, "codigo": codigo, "publico": "todas", "um_por_cnpj": false, "acumulavel": true})
	}
	original := fim()
	primeiro, segundo := novo("PRIMEIRO", 40), novo("SEGUNDO", 80)
	expect(t, c.aplicar(primeiro, empresa, ""), 200)
	expect(t, c.aplicar(segundo, empresa, ""), 200)
	uso := c.texto(`SELECT id::text FROM plataforma_cupom_usos WHERE empresa_id = $1 AND cupom_id = $2`, empresa, primeiro["id"])
	r := c.dono.do("POST", "/v1/plataforma/cupons/usos/"+uso+"/retirar", map[string]any{"motivo": "fora de ordem"})
	if r.Status != 409 || !strings.Contains(string(r.Body), "SEGUNDO") {
		t.Fatalf("fora de ordem: %d %s", r.Status, r.Body)
	}
	c.retirarUltimoUso(empresa, segundo)
	c.retirarUltimoUso(empresa, primeiro)
	if got := fim(); got != original {
		t.Fatalf("o teste volta ao que era: %s, quero %s", got, original)
	}
}

func TestCuponsTipoDaLiberacaoNaoMuda(t *testing.T) {
	c := setupCupons(t)
	comum := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "BEMVINDO"})
	lib := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "sem_prazo": true})
	for _, caso := range []struct {
		cupom map[string]any
		corpo map[string]any
	}{
		{comum, map[string]any{"tipo": "liberacao", "plano": "plus", "sem_prazo": true, "codigo_autenticador": codigoNovo(t, c.h, c.segredo)}},
		{lib, map[string]any{"tipo": "teste_ampliado", "dias": 30}},
	} {
		caso.corpo["versao"], caso.corpo["motivo"] = 1, "troca de tipo no teste"
		r := c.dono.do("PUT", "/v1/plataforma/cupons/"+caso.cupom["id"].(string), caso.corpo)
		if r.Status != 422 || !strings.Contains(string(r.Body), "Crie um novo cupom") {
			t.Fatalf("troca de tipo: %d %s", r.Status, r.Body)
		}
	}
	// o banco também recusa
	if _, err := c.h.db.Sys.Exec(context.Background(), `UPDATE plataforma_cupons SET tipo = 'liberacao', max_usos = 1, plano = 'plus' WHERE codigo = 'BEMVINDO'`); err == nil {
		t.Fatal("o banco aceitou a troca de tipo")
	}
}

func TestCuponsTesteMenorNoCadastro(t *testing.T) {
	c := setupCupons(t)
	c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 7, "codigo": "SETE", "um_por_cnpj": false})
	id, _, err := c.resgatar("SETE", "pro", "mensal", "")
	if msg := erroNoCampo(t, err, "cupom"); !strings.Contains(msg, "não passa do período de teste atual") {
		t.Fatal(msg)
	}
	if got := c.texto(`SELECT (SELECT count(*) FROM tenants WHERE id = $1)::text || (SELECT count(*) FROM plataforma_cupom_usos)::text`, id); got != "00" {
		t.Fatalf("ficou empresa ou uso: %s", got)
	}
	// os mesmos 14 dias do teste padrão não são ganho: recusa no envio e na prévia, sem gastar o total nem o CNPJ
	igual := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 14, "codigo": "CATORZE", "max_usos": 1})
	_, _, err = c.resgatar("CATORZE", "pro", "mensal", "11.222.333/0001-81")
	if msg := erroNoCampo(t, err, "cupom"); !strings.Contains(msg, "não passa do período de teste atual") {
		t.Fatal(msg)
	}
	previa := c.h.anon().do("POST", "/v1/auth/cupom", map[string]any{"codigo": "CATORZE", "plano": "pro"})
	if previa.Status != 422 || !strings.Contains(string(previa.Body), "não passa do período de teste atual") {
		t.Fatalf("prévia de 14 dias: %d %s", previa.Status, previa.Body)
	}
	// a conta do banco recusa por conta própria, mesmo com horas a mais no relógio de quem chama
	err = c.h.api.AppTx(context.Background(), func(tx pgx.Tx) error {
		empresa := uuid.New()
		if _, e := tx.Exec(context.Background(), `SELECT set_config('app.tenant_id', $1, true)`, empresa.String()); e != nil {
			return e
		}
		if _, e := tx.Exec(context.Background(), `INSERT INTO tenants (id, nome, situacao, plano, teste_ate) VALUES ($1, 'Nova', 'teste', 'pro',
			((now() AT TIME ZONE 'America/Sao_Paulo')::date + 14)::timestamp AT TIME ZONE 'America/Sao_Paulo')`, empresa); e != nil {
			return e
		}
		var motivo string
		if e := tx.QueryRow(context.Background(), `SELECT app_cupom_resgatar('CATORZE', 'pro', 'mensal', '11222333000181',
			((now() AT TIME ZONE 'America/Sao_Paulo')::date::timestamp + interval '12 hours') AT TIME ZONE 'America/Sao_Paulo') ->> 'motivo'`).Scan(&motivo); e != nil {
			return e
		}
		if motivo != "teste_menor" {
			t.Fatalf("mesmo dia: %s", motivo)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.texto(`SELECT count(*)::text FROM plataforma_cupom_usos WHERE cupom_id = $1`, igual["id"]); got != "0" {
		t.Fatalf("o uso foi consumido: %s", got)
	}

	// liberação curta no cadastro mantém o teste padrão
	lib := c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "ate": diaRelogio(3)})
	id, _, err = c.resgatar(lib["codigo"].(string), "pro", "mensal", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.texto(`SELECT (round(extract(epoch FROM teste_ate - created_at) / 86400))::int::text FROM tenants WHERE id = $1`, id); got != "14" {
		t.Fatalf("dias de teste: %s", got)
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
		// o console usa o relógio real: a data esperada sai do banco. O fim é a meia-noite do dia seguinte.
		return c.texto(`SELECT ((now() AT TIME ZONE 'America/Sao_Paulo')::date + make_interval(months => $1) + interval '1 day')::date::text`, meses)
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
	usado := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "USADO-01", "um_por_cnpj": false, "valido_ate": diaRelogio(300), "parceiro": "Contabilidade Exemplo"})
	url := "/v1/plataforma/cupons/" + usado["id"].(string)
	corpo := func(versao int, mudar map[string]any) map[string]any {
		m := map[string]any{"tipo": "teste_ampliado", "dias": 30, "um_por_cnpj": false, "valido_ate": diaRelogio(300), "versao": versao, "motivo": "edição no teste"}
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
	expect(t, c.dono.do("POST", url+"/prorrogar", map[string]any{"motivo": "prorrogar para trás", "versao": 3, "valido_ate": diaRelogio(299)}), 422)
	r = c.dono.do("POST", url+"/prorrogar", map[string]any{"motivo": "prorrogado no teste", "versao": 3, "valido_ate": diaRelogio(330)})
	expect(t, r, 200)
	if r.M()["valido_ate"] != diaRelogio(330) {
		t.Fatalf("prorrogação: %s", r.Body)
	}
	expect(t, c.dono.do("POST", url+"/reativar", map[string]any{"motivo": "reativar o ativo", "versao": 4}), 409)
	expect(t, c.dono.do("POST", url+"/encerrar", map[string]any{"motivo": "encerrado no teste", "versao": 4}), 200)
	expect(t, c.dono.do("POST", url+"/reativar", map[string]any{"motivo": "reativar o fim", "versao": 5}), 409)
	// encerrar não retira o benefício
	if got := c.texto(`SELECT count(*)::text FROM plataforma_cupom_usos WHERE retirado_em IS NULL`); got != "1" {
		t.Fatalf("usos depois de encerrar: %s", got)
	}

	vencido := c.cupom(map[string]any{"tipo": "modulo_incluido", "servico": "fiscal", "ate": diaRelogio(5), "codigo": "DATA-ANTIGA", "um_por_cnpj": false})
	if _, err := c.h.db.Sys.Exec(context.Background(), `UPDATE plataforma_cupons SET ate = '2001-01-01' WHERE id = $1`, vencido["id"]); err != nil {
		t.Fatal(err)
	}
	expect(t, c.dono.do("PUT", "/v1/plataforma/cupons/"+vencido["id"].(string), map[string]any{"tipo": "modulo_incluido", "servico": "fiscal", "ate": "2001-01-01",
		"um_por_cnpj": false, "parceiro": "Parceiro novo", "versao": 1, "motivo": "edição no teste"}), 200)
	expect(t, c.dono.do("POST", "/v1/plataforma/cupons/"+vencido["id"].(string)+"/excluir", map[string]any{"motivo": "limpeza do teste", "versao": 2}), 204)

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

// O cadastro público de verdade resgata o cupom na transação que cria a empresa; o reenvio com a mesma chave não gasta outro uso.
func TestCuponsCadastroPublicoConsomeUmUsoSo(t *testing.T) {
	c := setupCupons(t)
	ligarEscolhaDePlano(t, c.h)
	cupom := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 60, "codigo": "CADASTRO-60", "um_por_cnpj": false})
	email, chave := emailDePlano("comcupom"), fmt.Sprintf("chave-cupom-publico-%d", seq.Add(1))
	extra := map[string]any{"plano": "essencial", "cupom": "cadastro-60"}
	expect(t, pedirCadastro(c.h, email, chave, extra), 200)
	expect(t, pedirCadastro(c.h, email, chave, extra), 200)
	if got := c.texto(`SELECT count(*)::text FROM plataforma_cupom_usos WHERE cupom_id = $1`, cupom["id"]); got != "1" {
		t.Fatalf("usos: %s", got)
	}
	if got := c.texto(`SELECT (round(extract(epoch FROM teste_ate - created_at) / 86400))::int::text FROM tenants WHERE id = $1`, c.empresaDe(email)); got != "60" {
		t.Fatalf("dias de teste: %s", got)
	}
}
