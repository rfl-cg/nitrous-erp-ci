package app_test

import (
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"testing"
)

// ONB-02: passos 6 a 9 do «Configurar o Nitrous»: sugestões por ramo, «feito» pelos dados, permissão de cada passo e o
// convite de funcionário pelo WhatsApp da empresa.

type onbSugestoes struct {
	Sugestoes struct {
		Formas       []string `json:"formas"`
		Grupos       []string `json:"grupos"`
		FormasPadrao bool     `json:"formas_padrao"`
	} `json:"sugestoes"`
}

func onbSug(t *testing.T, c *client) onbSugestoes {
	t.Helper()
	r := c.do("GET", "/v1/onboarding", nil)
	expect(t, r, 200)
	var s onbSugestoes
	r.JSON(&s)
	return s
}

func TestOnboardingSugestoesPorRamoEFormasPadrao(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Ramo")
	if s := onbSug(t, a).Sugestoes; len(s.Formas) != 0 || len(s.Grupos) != 0 || !s.FormasPadrao {
		t.Fatalf("sem ramo nada é sugerido: %+v", s)
	}
	expect(t, a.do("PUT", "/v1/onboarding/segmentos", map[string]any{"segmentos": []string{"atacado"}}), 200)
	s := onbSug(t, a).Sugestoes
	if !slices.Contains(s.Formas, "boleto") || !slices.Contains(s.Formas, "transferencia") || !slices.Contains(s.Grupos, "supervisor_vendas") {
		t.Fatalf("atacado: %+v", s)
	}
	// experimentar os dados de exemplo não conta como «já usei uma forma», nem carregados nem depois de removidos
	for _, acao := range []string{"carregar", "remover"} {
		expect(t, a.do("POST", "/v1/dados-exemplo/"+acao, nil), 200)
		if !onbSug(t, a).Sugestoes.FormasPadrao {
			t.Fatalf("depois de %s os dados de exemplo, as formas seguem as de fábrica", acao)
		}
	}
	// sugerir não muda nada: as formas da empresa seguem como estavam, até alguém mexer
	var formas []map[string]any
	a.do("GET", "/v1/financeiro/formas-pagamento", nil).JSON(&formas)
	if len(formas) == 0 {
		t.Fatal("a empresa nova vem com formas de pagamento")
	}
	f := formas[0]
	corpo := map[string]any{"versao": f["atualizado_em"], "ativo": false}
	for _, k := range []string{"nome", "tipo", "disponivel_em", "confirmacao_automatica", "max_parcelas", "intervalo_dias", "prazo_primeira_dias"} {
		corpo[k] = f[k]
	}
	expect(t, a.do("PUT", "/v1/financeiro/formas-pagamento/"+f["id"].(string), corpo), 200)
	if onbSug(t, a).Sugestoes.FormasPadrao {
		t.Fatal("depois que a empresa mexeu, as formas não são mais o padrão: a tela não pode remarcar sozinha")
	}
}

func TestOnboardingDiaADiaPelosDados(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Onb Dia")
	s := onbLer(t, a)
	for _, id := range []string{"dados", "receber", "notas", "equipe"} {
		if p := s.passo(t, id); p.Estado != "pendente" || !p.Permitido {
			t.Fatalf("%s no começo: %+v", id, p)
		}
	}
	feito := func(id string) {
		t.Helper()
		if p := onbLer(t, a).passo(t, id); p.Estado != "feito" || p.Origem != "dados" {
			t.Fatalf("%s pelos dados: %+v", id, p)
		}
	}
	tenant := tenantDe(t, h, email)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	exec(`INSERT INTO importacoes (id, tenant_id, entidade, arquivo, status) VALUES (gen_random_uuid(), $1, 'clientes', 'c.csv', 'mapeamento')`, tenant)
	if onbLer(t, a).passo(t, "dados").Estado != "pendente" {
		t.Fatal("importação não terminada não vale")
	}
	exec(`UPDATE importacoes SET status = 'concluida' WHERE tenant_id = $1`, tenant)
	feito("dados")

	expect(t, a.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Inter", "banco": "077 · Banco Inter", "modalidade": "pj", "integracao": "ofx",
		"saldo_inicial": "", "regra_cpf_cnpj": true, "regra_exata": true, "regra_aproximada": true, "regra_descricao": false, "ativo": true}), 201)
	feito("receber")

	exec(`UPDATE lojas SET cnpj = $2 WHERE tenant_id = $1`, tenant, cnpjLoja)
	const senha = "senha-a1-123"
	expect(t, a.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(certificadoA1(t, cnpjLoja, senha)), "senha": senha}), 200)
	feito("notas")

	gid := grupoID(t, a, "Vendedor")
	loja := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, convite(t, a, "Colega", "colega.onbdia@nitrous.test", gid, loja), 201)
	feito("equipe")

	// outra empresa não herda nada
	b, _ := h.empresa("Onb Dia B")
	for _, id := range []string{"dados", "receber", "notas", "equipe"} {
		if p := onbLer(t, b).passo(t, id); p.Estado != "pendente" {
			t.Fatalf("empresa B, %s: %+v", id, p)
		}
	}
}

// Cada passo pede a permissão do próprio service: sem ela aparece sem contar no progresso.
func TestOnboardingPermissaoDoPasso(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Perm")
	c, _ := usuarioNoGrupo(t, h, a, "Admin do financeiro", []string{"config.empresa", "financeiro.auxiliares.editar"})
	s := onbLer(t, c)
	if p := s.passo(t, "receber"); !p.Permitido || !p.Contado {
		t.Fatalf("receber: %+v", p)
	}
	for _, id := range []string{"notas", "equipe"} {
		if p := s.passo(t, id); p.Permitido {
			t.Fatalf("%s sem a permissão: %+v", id, p)
		}
	}
	if total := onbLer(t, a).Total; s.Total != total-2 {
		t.Fatalf("total: %d (dona %d)", s.Total, total)
	}
}

func TestOnboardingConvitePeloWhatsApp(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Zap")
	b, _ := h.empresa("Onb Zap Sem Canal")
	convidar := func(c *client, email, numero string) resp {
		t.Helper()
		return c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Colega Zap", "email": email, "lojas": []string{meDe(t, c)["loja_atual"].(map[string]any)["id"].(string)},
			"acesso": map[string]any{"permitir": true, "grupo_id": grupoID(t, c, "Vendedor"), "convidar": true, "convidar_whatsapp": numero}})
	}
	contar := func(sql string, args ...any) (n int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const email = "zap.onb@nitrous.test"
	usuarios := `SELECT count(*) FROM users WHERE lower(email) = $1`

	// sem canal ligado: recusa no campo e não cria ninguém
	r := convidar(a, email, "(71) 99999-0000")
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "acesso.convidar_whatsapp") || contar(usuarios, email) != 0 {
		t.Fatalf("sem canal: %s", r.Body)
	}
	expect(t, a.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "remetente": "5575900000000", "credenciais": map[string]string{"token": "segredo-do-bot-123"}}), 200)
	expect(t, convidar(a, email, "123"), 422)
	// o canal é da empresa: a outra não usa o dela
	expect(t, convidar(b, "outra.onb@nitrous.test", "(71) 99999-0000"), 422)

	h.app.MensageriaFake.Reiniciar()
	expect(t, convidar(a, email, "(71) 99999-0000"), 201)
	if _, err := h.app.Mensageria.Rodada(context.Background()); err != nil {
		t.Fatal(err)
	}
	var texto string
	for _, e := range h.app.MensageriaFake.Enviadas() {
		if e.Mensagem.Destino == "5571999990000" {
			texto = e.Mensagem.Texto
		}
	}
	m := reTokenRedefinicao.FindStringSubmatch(texto)
	if m == nil || strings.Contains(texto, email) {
		t.Fatalf("mensagem: %q", texto)
	}
	// o link não vai por e-mail, não vira conversa e não fica na auditoria
	if n := len(mensagensPara(h, email)); n != 0 {
		t.Fatalf("o convite pelo WhatsApp mandou %d e-mail(s)", n)
	}
	if n := contar(`SELECT count(*) FROM msg_conversa_msgs`); n != 0 {
		t.Fatalf("convite espelhado nas conversas: %d", n)
	}
	if n := contar(`SELECT count(*) FROM audit_log WHERE dados::text LIKE '%' || $1 || '%'`, m[1]); n != 0 {
		t.Fatal("o token foi para a auditoria")
	}
	expect(t, redefinir(h, m[1], "senha-do-colega-123"), 204)
	login(t, h, email, "senha-do-colega-123")
}
