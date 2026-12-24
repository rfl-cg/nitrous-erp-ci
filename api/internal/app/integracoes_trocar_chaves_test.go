package app_test

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/integracoes"
)

// Trocar as credenciais sem desconectar: só as da mesma conta; o teste usa o conjunto que vai ficar (o opcional não digitado
// continua o guardado), a recusa mantém o que havia e o token antigo de autorização não sobra para a renovação.

// serasaComOpcional é o conector falso com um campo opcional, que guarda o último conjunto testado.
type serasaComOpcional struct {
	serasaFalso
	visto integracoes.Credenciais
}

func (c *serasaComOpcional) Campos() []integracoes.Campo {
	return append(c.serasaFalso.Campos(), integracoes.Campo{Nome: "filial", Rotulo: "Filial"})
}

func (c *serasaComOpcional) Testar(ctx context.Context, cred integracoes.Credenciais, ambiente string) (integracoes.Teste, error) {
	c.visto = cred
	return c.serasaFalso.Testar(ctx, cred, ambiente)
}

func TestIntegracoesTrocarChavesSemDesconectar(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	fake := &serasaComOpcional{}
	h.app.Integracoes.Registrar(fake)
	a, _ := h.empresa("Integ Troca")
	const rota = "/v1/integracoes/provedores/serasa/conexoes"
	conectar := func(campos map[string]string) string {
		t.Helper()
		r := a.do("POST", rota, map[string]any{"campos": campos})
		expect(t, r, 200)
		return r.M()["id"].(string)
	}
	id := conectar(map[string]string{"usuario": "u1", "chave": "chave-1111", "filial": "f-77"})
	conectar(map[string]string{"usuario": "u2", "chave": "chave-2222"})
	trocar := "/v1/integracoes/conexoes/" + id + "/credenciais"
	conta := func() string {
		t.Helper()
		return textoSQL(t, h, `SELECT ext_conta_id FROM integracoes_conexoes WHERE id = $1`, id)
	}
	final := func() string {
		t.Helper()
		return textoSQL(t, h, `SELECT ultimos4 FROM integracoes_credenciais WHERE conexao_id = $1 AND campo = 'chave'`, id)
	}

	// chaves de outra conta (a de outra conexão da empresa ou uma nova): recusa e mantém as anteriores
	for _, usuario := range []string{"u2", "u9"} {
		r := a.do("PUT", trocar, map[string]any{"campos": map[string]string{"usuario": usuario, "chave": "chave-3333"}})
		expect(t, r, 409)
		if !strings.Contains(string(r.Body), "outra conta") || !strings.Contains(string(r.Body), "Desconectar") {
			t.Fatalf("a recusa diz o caminho: %s", r.Body)
		}
	}
	if conta() != "conta-u1" || final() != "1111" {
		t.Fatalf("a recusa não muda nada: conta %q, chave %q", conta(), final())
	}

	// o opcional deixado em branco continua o guardado e entra no teste
	r := a.do("PUT", trocar, map[string]any{"campos": map[string]string{"usuario": "u1", "chave": "chave-3333"}})
	expect(t, r, 200)
	if fake.visto["filial"] != "f-77" || r.M()["atencao"] != nil {
		t.Fatalf("o teste usa o opcional que vai continuar guardado: %q (%s)", fake.visto["filial"], r.Body)
	}

	// a conexão que tinha um token de autorização antigo passa a valer só pelas chaves (a linha copiada nem abre: não atrapalha a troca)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO integracoes_credenciais (tenant_id, conexao_id, campo, cifrado) SELECT tenant_id, conexao_id, 'refresh_token', cifrado FROM integracoes_credenciais WHERE conexao_id = $1 AND campo = 'chave'`, id); err != nil {
		t.Fatal(err)
	}
	expect(t, a.do("PUT", trocar, map[string]any{"campos": map[string]string{"usuario": "u1", "chave": "chave-4444"}}), 200)
	if conta() != "conta-u1" || final() != "4444" {
		t.Fatalf("a troca guarda a chave nova: conta %q, chave %q", conta(), final())
	}
	if n := contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE conexao_id = $1 AND campo = 'refresh_token'`, id); n != 0 {
		t.Fatalf("o token antigo não fica: %d", n)
	}

	// conexão sem a conta gravada: não há o que comparar, a resposta avisa e a conta passa a ser gravada
	if _, err := h.db.Sys.Exec(ctx, `UPDATE integracoes_conexoes SET ext_conta_id = '' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	r = a.do("PUT", trocar, map[string]any{"campos": map[string]string{"usuario": "u1", "chave": "chave-5555"}})
	expect(t, r, 200)
	if aviso, _ := r.M()["atencao"].(string); !strings.Contains(aviso, "mesma conta") || conta() != "conta-u1" {
		t.Fatalf("aviso de conta não conferida: %s (%q)", r.Body, conta())
	}
}

// Conexão sem a conta gravada (nenhum caminho de hoje cria, mas dado antigo pode ter): cobrança sem resultado na maquininha impede a
// troca, também com a conexão caída, e o que já foi pago não vai para conferência.
func TestIntegracoesTrocarChavesSemContaGravadaNaMaquininha(t *testing.T) {
	e, paga := prepararPoint(t, "MP Point Chaves")
	aberta := e.receber(t, nil)[0]
	e.agir(t, e.cobrarOk(t, paga), "pagar", "")
	id := e.cobrarOk(t, aberta)
	e.sql(t, `UPDATE integracoes_conexoes SET ext_conta_id = '' WHERE id = $1`, e.conn)
	trocar := func() resp {
		return e.c.do("PUT", "/v1/integracoes/conexoes/"+e.conn+"/credenciais", map[string]any{"campos": map[string]string{"access_token": "APP_USR-chave-nova"}})
	}
	for _, estado := range []string{"conectada", "reconectar"} {
		e.sql(t, `UPDATE integracoes_conexoes SET estado = $2 WHERE id = $1`, e.conn, estado)
		recusado(t, trocar(), "antes de trocar as credenciais")
	}
	if s, _ := e.linha(t, id); s != "aberta" {
		t.Fatal("a recusa não mexe na cobrança: " + s)
	}
	e.sql(t, `UPDATE integracoes_conexoes SET estado = 'conectada' WHERE id = $1`, e.conn)
	e.agir(t, id, "expirar", "")
	r := trocar()
	expect(t, r, 200)
	if a, _ := r.M()["atencao"].(string); !strings.Contains(a, "mesma conta") {
		t.Fatalf("a tela precisa avisar que não conferiu a conta: %s", r.Body)
	}
	if s := e.situacaoPoint(t, paga); s != "paga" {
		t.Fatal("o que já foi pago continua como estava: " + s)
	}
}
