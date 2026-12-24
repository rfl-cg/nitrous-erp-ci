package app_test

import (
	"context"
	"testing"

	"nitrous/api/internal/integracoes"
)

// Trocar as credenciais sem desconectar: o teste usa o conjunto que vai ficar (o opcional não digitado continua o guardado), a falha
// mantém o que havia, a conta da conexão acompanha as chaves novas e o token antigo de autorização não sobra para a renovação.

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

	// chaves de uma conta que já está em outra conexão: recusa e mantém as anteriores
	expect(t, a.do("PUT", trocar, map[string]any{"campos": map[string]string{"usuario": "u2", "chave": "chave-3333"}}), 409)
	if conta() != "conta-u1" || final() != "1111" {
		t.Fatalf("a recusa não muda nada: conta %q, chave %q", conta(), final())
	}

	// o opcional deixado em branco continua o guardado e entra no teste
	expect(t, a.do("PUT", trocar, map[string]any{"campos": map[string]string{"usuario": "u1", "chave": "chave-3333"}}), 200)
	if fake.visto["filial"] != "f-77" {
		t.Fatalf("o teste usa o opcional que vai continuar guardado: %q", fake.visto["filial"])
	}

	// a conexão que tinha um token de autorização antigo passa a valer só pelas chaves (a linha copiada nem abre: não atrapalha a troca)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO integracoes_credenciais (tenant_id, conexao_id, campo, cifrado) SELECT tenant_id, conexao_id, 'refresh_token', cifrado FROM integracoes_credenciais WHERE conexao_id = $1 AND campo = 'chave'`, id); err != nil {
		t.Fatal(err)
	}
	expect(t, a.do("PUT", trocar, map[string]any{"campos": map[string]string{"usuario": "u3", "chave": "chave-4444"}}), 200)
	if conta() != "conta-u3" || final() != "4444" {
		t.Fatalf("a conta acompanha as chaves: conta %q, chave %q", conta(), final())
	}
	if n := contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE conexao_id = $1 AND campo = 'refresh_token'`, id); n != 0 {
		t.Fatalf("o token antigo não fica: %d", n)
	}
}
