package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
)

// SAAS-04: escolha do plano no cadastro. A chave e o catálogo são da plataforma (valem para o banco inteiro): cada teste devolve tudo
// ao estado de antes (desligada, sem preço, todos os serviços).

func catalogoParaCadastro(t *testing.T, h *harness) {
	t.Helper()
	limpar := func() {
		execSys(t, h, `DELETE FROM plataforma_config WHERE chave = 'cadastro_planos'`)
		execSys(t, h, `UPDATE plataforma_planos SET preco_mensal = NULL, preco_anual = NULL, visivel_cadastro = true, ativo = true, destaque = false, todos_servicos = true, modulos = '{}'`)
		execSys(t, h, `UPDATE plataforma_servicos SET preco_mensal = NULL, ativo = true`)
	}
	limpar()
	t.Cleanup(limpar)
}

func ligarEscolhaDePlano(t *testing.T, h *harness) {
	t.Helper()
	catalogoParaCadastro(t, h)
	execSys(t, h, `INSERT INTO plataforma_config (chave, valor) VALUES ('cadastro_planos', '1')`)
	execSys(t, h, `UPDATE plataforma_planos SET preco_mensal = 99.90, preco_anual = 999, destaque = true, todos_servicos = false WHERE codigo = 'essencial'`)
	execSys(t, h, `UPDATE plataforma_planos SET preco_mensal = 249 WHERE codigo = 'pro'`)
	execSys(t, h, `UPDATE plataforma_planos SET visivel_cadastro = false WHERE codigo = 'plus'`)
	execSys(t, h, `UPDATE plataforma_servicos SET preco_mensal = 49.005 WHERE codigo = 'fiscal'`)
	execSys(t, h, `UPDATE plataforma_servicos SET preco_mensal = 69 WHERE codigo = 'contabilidade_sped'`)
	execSys(t, h, `UPDATE plataforma_servicos SET ativo = false WHERE codigo = 'agenda_equipe'`)
}

func emailDePlano(nome string) string {
	return fmt.Sprintf("%s-%d@nitrous.test", nome, seq.Add(1))
}

func pedirCadastro(h *harness, email, chave string, extra map[string]any) resp {
	corpo := map[string]any{"empresa": "Loja do Plano", "nome": "Admin", "email": email, "senha": "senha-forte-123"}
	for k, v := range extra {
		corpo[k] = v
	}
	if chave == "" {
		return h.anon().do("POST", "/v1/auth/cadastro?modo=token", corpo)
	}
	return h.anon().doChave("POST", "/v1/auth/cadastro?modo=token", chave, corpo)
}

const (
	empresasDoEmail = `SELECT count(*) FROM users WHERE lower(email) = lower($1)`
	pedidosDoEmail  = `SELECT count(*) FROM plataforma_assinatura_pedidos p JOIN users u ON u.tenant_id = p.empresa_id WHERE u.email = $1`
	chavesDoEmail   = `SELECT count(*) FROM plataforma_cadastros c JOIN users u ON u.id = c.user_id WHERE u.email = $1`
)

func TestCadastroPlanoDesligadoIgnoraTudo(t *testing.T) {
	h := setup(t)
	catalogoParaCadastro(t, h)

	var opcoes map[string]any
	h.anon().do("GET", "/v1/auth/opcoes", nil).JSON(&opcoes)
	if _, tem := opcoes["escolha_de_plano"]; tem {
		t.Fatalf("desligada não aparece nas opções: %v", opcoes)
	}
	expect(t, h.anon().do("GET", "/v1/auth/planos", nil), 404)

	email := emailDePlano("desligado")
	r := pedirCadastro(h, email, "chave-desligada-0001", map[string]any{"plano": "pro", "ciclo": "bienal", "servicos": []string{"nada"}, "cupom": "QUALQUER"})
	expect(t, r, 200)
	if _, tem := r.M()["assinatura"]; tem {
		t.Fatalf("sem assinatura na resposta: %s", r.Body)
	}
	if n := contarSys(t, h, `SELECT count(*) FROM tenants t JOIN users u ON u.tenant_id = t.id WHERE u.email = $1 AND t.plano = 'essencial' AND t.situacao = 'teste'`, email); n != 1 {
		t.Fatalf("empresa como sempre: %d", n)
	}
	// a primeira loja criada no cadastro entra nos registros, em nome de quem se cadastrou (CON-69A)
	if n := contarSys(t, h, `SELECT count(*) FROM audit_log a JOIN users u ON u.tenant_id = a.tenant_id AND u.id = a.ator_id
		WHERE u.email = $1 AND a.entidade = 'loja' AND a.acao = 'criada'`, email); n != 1 {
		t.Fatalf("loja do cadastro nos registros: %d", n)
	}
	if contarSys(t, h, pedidosDoEmail, email) != 0 || contarSys(t, h, chavesDoEmail, email) != 0 {
		t.Fatal("desligada não grava pedido nem chave")
	}
	// e o reenvio responde como sempre
	expect(t, pedirCadastro(h, email, "chave-desligada-0001", nil), 422)
	// desligada, o cabeçalho é ignorado por inteiro: tamanho errado também
	expect(t, pedirCadastro(h, emailDePlano("chavecurta"), "curta", nil), 200)
}

func TestCadastroPlanoCatalogoPublico(t *testing.T) {
	h := setup(t)
	ligarEscolhaDePlano(t, h)
	execSys(t, h, `UPDATE plataforma_planos SET ativo = false WHERE codigo = 'pro'`)

	var opcoes struct {
		Escolha bool `json:"escolha_de_plano"`
	}
	h.anon().do("GET", "/v1/auth/opcoes", nil).JSON(&opcoes)
	if !opcoes.Escolha {
		t.Fatal("ligada deve aparecer nas opções")
	}
	r := h.anon().do("GET", "/v1/auth/planos", nil)
	expect(t, r, 200)
	if r.Header.Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("cache: %q", r.Header.Get("Cache-Control"))
	}
	var c struct {
		Planos []struct {
			Codigo      string
			PrecoMensal string `json:"preco_mensal"`
			PrecoAnual  string `json:"preco_anual"`
			Servicos    []string
			Destaque    bool
		}
		Servicos []struct {
			Codigo      string
			PrecoMensal string `json:"preco_mensal"`
			Depende     []string
		}
		TesteDias int `json:"teste_dias"`
	}
	r.JSON(&c)
	if len(c.Planos) != 1 || c.Planos[0].Codigo != "essencial" || c.Planos[0].PrecoMensal != "99.90" || c.Planos[0].PrecoAnual != "999.00" || !c.Planos[0].Destaque || len(c.Planos[0].Servicos) != 0 || c.TesteDias < 1 {
		t.Fatalf("planos: %s", r.Body)
	}
	codigos := []string{}
	for _, s := range c.Servicos {
		codigos = append(codigos, s.Codigo)
		if s.Codigo == "fiscal" && s.PrecoMensal != "49.01" {
			t.Fatalf("meio centavo sobe: %s", s.PrecoMensal)
		}
		if s.Codigo == "contabilidade_sped" && !slices.Equal(s.Depende, []string{"fiscal"}) {
			t.Fatalf("dependência: %v", s.Depende)
		}
	}
	if slices.Contains(codigos, "agenda_equipe") {
		t.Fatal("serviço arquivado não é público")
	}
	for _, campo := range []string{"empresas", "contratos_antigos", "ativo", "visivel_cadastro", "max_ia_brl_mes"} {
		if strings.Contains(string(r.Body), `"`+campo+`"`) {
			t.Fatalf("campo interno na resposta pública: %s", campo)
		}
	}
}

type respostaDoPlano struct {
	Assinatura struct {
		Plano         string
		Ciclo         string
		Servicos      []string
		ValorPlano    *string `json:"valor_plano"`
		ValorServicos *string `json:"valor_servicos"`
		Total         *string
	}
}

func txt(p *string) string {
	if p == nil {
		return "-"
	}
	return *p
}

func TestCadastroPlanoEscolhaValoresEDependencia(t *testing.T) {
	h := setup(t)
	ligarEscolhaDePlano(t, h)
	casos := []struct {
		nome                           string
		extra                          map[string]any
		servicos                       []string
		valorPlano, valorServ, total   string
		plano                          string
		precoPlanoGravado, precoServGr string
	}{
		{"mensal", map[string]any{"plano": "essencial", "servicos": []string{"contabilidade_sped"}}, []string{"fiscal", "contabilidade_sped"}, "99.90", "118.01", "217.91", "essencial", "99.90", "118.01"},
		{"anual", map[string]any{"plano": "essencial", "ciclo": "anual", "servicos": []string{"fiscal"}}, []string{"fiscal"}, "999.00", "49.01", "-", "essencial", "999.00", "49.01"},
		{"incluso", map[string]any{"plano": "pro", "servicos": []string{"fiscal"}}, []string{}, "249.00", "0.00", "249.00", "pro", "249.00", "0.00"},
		{"sem preço anual", map[string]any{"plano": "pro", "ciclo": "anual"}, []string{}, "-", "0.00", "-", "pro", "-", "0.00"},
		{"serviço sem preço", map[string]any{"plano": "essencial", "servicos": []string{"marketing"}}, []string{"marketing"}, "99.90", "-", "-", "essencial", "99.90", "-"},
	}
	for _, c := range casos {
		email := emailDePlano("valor")
		r := pedirCadastro(h, email, "", c.extra)
		expect(t, r, 200)
		var got respostaDoPlano
		r.JSON(&got)
		a := got.Assinatura
		if a.Plano != c.plano || !slices.Equal(a.Servicos, c.servicos) || txt(a.ValorPlano) != c.valorPlano || txt(a.ValorServicos) != c.valorServ || txt(a.Total) != c.total {
			t.Fatalf("%s: %s", c.nome, r.Body)
		}
		n := contarSys(t, h, `SELECT count(*) FROM plataforma_assinatura_pedidos p JOIN tenants t ON t.id = p.empresa_id JOIN users u ON u.tenant_id = t.id
			WHERE u.email = $1 AND t.plano = $2 AND p.plano = $2 AND p.servicos = $3 AND coalesce(p.preco_plano::text, '-') = $4 AND coalesce(p.preco_servicos::text, '-') = $5`,
			email, c.plano, c.servicos, c.precoPlanoGravado, c.precoServGr)
		if n != 1 {
			t.Fatalf("%s: pedido gravado", c.nome)
		}
	}
}

func TestCadastroPlanoRecusas(t *testing.T) {
	h := setup(t)
	ligarEscolhaDePlano(t, h)
	// o plano é arquivado entre a tela e o envio (o catálogo guardado por um minuto não vale para o cadastro)
	expect(t, h.anon().do("GET", "/v1/auth/planos", nil), 200)
	execSys(t, h, `UPDATE plataforma_planos SET ativo = false WHERE codigo = 'pro'`)
	for campo, extra := range map[string]map[string]any{
		"plano":    {"plano": "pro"},
		"ciclo":    {"plano": "essencial", "ciclo": "bienal"},
		"servicos": {"plano": "essencial", "servicos": []string{"agenda_equipe"}},
		"cupom":    {"plano": "essencial", "cupom": "INEXISTENTE"},
	} {
		email := emailDePlano("recusa")
		r := pedirCadastro(h, email, "", extra)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "body."+campo) {
			t.Fatalf("%s: %s", campo, r.Body)
		}
		if contarSys(t, h, empresasDoEmail, email) != 0 {
			t.Fatalf("%s: a empresa não pode nascer", campo)
		}
	}
	for _, extra := range []map[string]any{{"plano": "plus"}, {"plano": "nao_existe"}, {"cupom": "SEMPLANO"}, {"servicos": []string{"fiscal"}}} {
		r := pedirCadastro(h, emailDePlano("recusa"), "", extra)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "body.plano") {
			t.Fatalf("%v: %s", extra, r.Body)
		}
	}
	// ligada e sem plano: o cadastro de sempre (é o formulário de reserva da tela)
	email := emailDePlano("semplano")
	expect(t, pedirCadastro(h, email, "", nil), 200)
	if contarSys(t, h, pedidosDoEmail, email) != 0 {
		t.Fatal("sem plano não há pedido")
	}
}

func TestCadastroRepetidoDevolveAContaCriada(t *testing.T) {
	h := setup(t)
	ligarEscolhaDePlano(t, h)
	email, chave := emailDePlano("repetido"), fmt.Sprintf("chave-repetida-%d", seq.Add(1))
	extra := map[string]any{"plano": "essencial"}

	primeiro := pedirCadastro(h, email, chave, extra)
	expect(t, primeiro, 200)
	r := pedirCadastro(h, email, chave, extra)
	expect(t, r, 200)
	// o reenvio traz o mesmo plano do primeiro envio: sem ele a tela avisaria que o plano não foi registrado
	if primeiro.M()["assinatura"] == nil || fmt.Sprint(r.M()["assinatura"]) != fmt.Sprint(primeiro.M()["assinatura"]) {
		t.Fatalf("plano no reenvio:\n%s\n%s", primeiro.Body, r.Body)
	}
	if r.M()["access_token"] == nil && r.M()["confirmacao_email"] == nil {
		t.Fatalf("o reenvio devolve a sessão: %s", r.Body)
	}
	if contarSys(t, h, empresasDoEmail, email) != 1 || contarSys(t, h, pedidosDoEmail, email) != 1 {
		t.Fatal("o reenvio não cria outra empresa")
	}

	// senha errada com chave válida: a mesma resposta de quem não manda chave
	errada := map[string]any{"senha": "outra-senha-123"}
	com, sem := pedirCadastro(h, email, chave, errada), pedirCadastro(h, email, "", errada)
	expect(t, com, 422)
	expect(t, sem, 422)
	if com.M()["detail"] != sem.M()["detail"] || fmt.Sprint(com.M()["errors"]) != fmt.Sprint(sem.M()["errors"]) {
		t.Fatalf("a chave não pode revelar nada:\n%s\n%s", com.Body, sem.Body)
	}
	// mesma chave e senha, outro conteúdo: recusa em palavras claras, sem devolver a primeira conta em silêncio
	// CON-70C: a recusa não deixa sessão aberta em «Sessões ativas»
	sessoes := `SELECT count(*) FROM refresh_tokens r JOIN users u ON u.id = r.user_id WHERE u.email = $1 AND r.revoked_at IS NULL`
	abertas := contarSys(t, h, sessoes, email)
	r = pedirCadastro(h, email, chave, map[string]any{"plano": "pro"})
	expect(t, r, 409)
	if n := contarSys(t, h, sessoes, email); n != abertas {
		t.Fatalf("o reenvio recusado deixou sessão aberta: %d, eram %d", n, abertas)
	}
	if !strings.Contains(string(r.Body), "outros dados") || contarSys(t, h, pedidosDoEmail, email) != 1 {
		t.Fatalf("outro conteúdo: %s", r.Body)
	}
	// mesma chave, outro e-mail: cadastro comum
	outro := emailDePlano("outro")
	expect(t, pedirCadastro(h, outro, chave, extra), 200)
	if contarSys(t, h, empresasDoEmail, outro) != 1 {
		t.Fatal("outro e-mail cria a própria conta")
	}
	// depois de 48 horas a chave não vale
	execSys(t, h, `UPDATE plataforma_cadastros SET criado_em = criado_em - interval '49 hours' WHERE user_id IN (SELECT id FROM users WHERE email = $1)`, email)
	expect(t, pedirCadastro(h, email, chave, extra), 422)
	// a retenção apaga só o que passou das 48 horas
	if _, err := registroRetencao(t, h).Rodar(context.Background(), "cadastros-repetidos"); err != nil {
		t.Fatal(err)
	}
	if contarSys(t, h, chavesDoEmail, email) != 0 || contarSys(t, h, chavesDoEmail, outro) != 0 {
		t.Fatal("a chave vencida sai; o outro e-mail não gravou chave repetida")
	}
}

func TestCadastroRepetidoAoMesmoTempoCriaUmaEmpresa(t *testing.T) {
	h := setup(t)
	ligarEscolhaDePlano(t, h)
	email, chave := emailDePlano("corrida"), fmt.Sprintf("chave-corrida-%d", seq.Add(1))
	var wg sync.WaitGroup
	respostas := make([]resp, 2)
	for i := range respostas {
		wg.Add(1)
		go func() {
			defer wg.Done()
			respostas[i] = pedirCadastro(h, email, chave, map[string]any{"plano": "essencial"})
		}()
	}
	wg.Wait()
	for _, r := range respostas {
		expect(t, r, 200)
	}
	if contarSys(t, h, empresasDoEmail, email) != 1 || contarSys(t, h, pedidosDoEmail, email) != 1 {
		t.Fatal("dois envios iguais = uma empresa")
	}
}

func TestCadastroPlanoAtivacaoPeloDono(t *testing.T) {
	h := setupConsole(t)
	catalogoParaCadastro(t, h)
	dono := donoComDuasEtapas(t, h)
	loja, _ := h.empresa("Loja Comum")
	ligar := func(c *client, ligado bool, motivo string) resp {
		return c.do("PUT", "/v1/plataforma/cadastro-planos", map[string]any{"ligado": ligado, "motivo": motivo})
	}
	expect(t, loja.do("GET", "/v1/plataforma/cadastro-planos", nil), 404)
	expect(t, ligar(loja, true, "motivo com tamanho suficiente"), 404)
	expect(t, ligar(dono, true, "curto"), 422)
	expect(t, ligar(dono, true, "Publicar a escolha de plano"), 409) // nenhum plano com preço

	execSys(t, h, `UPDATE plataforma_planos SET preco_mensal = 129 WHERE codigo = 'essencial'`)
	r := ligar(dono, true, "Publicar a escolha de plano")
	expect(t, r, 200)
	if r.M()["ligado"] != true || r.M()["planos_prontos"] != float64(1) {
		t.Fatalf("estado: %s", r.Body)
	}
	expect(t, h.anon().do("GET", "/v1/auth/planos", nil), 200)
	if contarSys(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'config.cadastro_planos'`) != 1 {
		t.Fatal("auditoria")
	}
	expect(t, ligar(dono, false, "Suspender a escolha de plano"), 200)
	expect(t, h.anon().do("GET", "/v1/auth/planos", nil), 404)
}

// O CNPJ com caractere proibido não pode chegar ao resgate do cupom: br.Doc devolveria o texto como veio e a regra de um uso por
// CNPJ seria contornada.
func TestCadastroPlanoRecusaCNPJComCaractereProibido(t *testing.T) {
	h := setup(t)
	ligarEscolhaDePlano(t, h)
	email := emailDePlano("cnpjproibido")
	r := pedirCadastro(h, email, "", map[string]any{"plano": "essencial", "cnpj": "11.222.333/0001-81*", "cupom": "QUALQUER"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "CNPJ inválido.") || contarSys(t, h, empresasDoEmail, email) != 0 {
		t.Fatalf("CNPJ recusado antes do cupom: %s", r.Body)
	}
}

// Com a escolha de plano ativada, nenhuma gravação tira do cadastro o último plano visível com preço.
func TestCadastroPlanoUltimoPlanoProtegido(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	catalogoParaCadastro(t, h)
	dono, codigo := donoDoCatalogo(t, h)
	motivo := "ajuste do catálogo para o teste"
	salvar := func(preco string, extra map[string]any) resp {
		return dono.do("PUT", "/v1/plataforma/planos/unico", planoCorpo("Único", motivo, 9, preco, extra))
	}
	custos := func(preco float64) resp {
		return dono.do("PUT", "/v1/plataforma/custos", map[string]any{"motivo": motivo,
			"config": map[string]any{"fixos": []any{}, "usd_brl": 5, "gb_brl": 0, "mensagem_brl": 0, "planos_brl": map[string]any{"unico": preco}}})
	}
	expect(t, salvar("100", nil), 200) // o único com preço, e fora dos cadastros novos: só a proteção pode recusar
	expect(t, dono.do("PUT", "/v1/plataforma/cadastro-planos", map[string]any{"ligado": true, "motivo": motivo}), 200)

	inativo := planoCorpo("Único", motivo, 9, "100", nil)
	inativo["ativo"] = false
	for nome, r := range map[string]resp{
		"arquivar":            dono.do("POST", "/v1/plataforma/planos/unico/arquivar", map[string]any{"motivo": motivo}),
		"excluir":             dono.do("POST", "/v1/plataforma/planos/unico/excluir", map[string]any{"codigo": codigo(), "motivo": motivo}),
		"desativar":           dono.do("PUT", "/v1/plataforma/planos/unico", inativo),
		"ocultar":             salvar("100", map[string]any{"visivel_cadastro": false}),
		"retirar o preço":     salvar("", nil),
		"retirar em «Custos»": custos(0),
	} {
		if r.Status != 409 || !strings.Contains(string(r.Body), "último plano") {
			t.Errorf("%s: %d %s", nome, r.Status, r.Body)
		}
	}
	if contarSys(t, h, `SELECT count(*) FROM plataforma_planos WHERE codigo = 'unico' AND ativo AND visivel_cadastro AND preco_mensal = 100`) != 1 {
		t.Fatal("o plano mudou apesar da recusa")
	}
	// alteração que mantém o plano no cadastro, e a saída depois de desativar a escolha, seguem permitidas
	expect(t, salvar("120", nil), 200)
	expect(t, dono.do("PUT", "/v1/plataforma/cadastro-planos", map[string]any{"ligado": false, "motivo": motivo}), 200)
	expect(t, dono.do("POST", "/v1/plataforma/planos/unico/arquivar", map[string]any{"motivo": motivo}), 200)
}
