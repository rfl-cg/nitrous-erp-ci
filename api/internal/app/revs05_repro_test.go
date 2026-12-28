package app_test

import (
	"sort"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
)

// Revisão S-05: o link pedido antes de o administrador trocar o e-mail e a senha do usuário continua valendo.
func TestRevS05LinkSobreviveATrocaDeEmailESenha(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("RevS05 Troca")
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	vendedor := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			vendedor = g["id"].(string)
		}
	}
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	in := map[string]any{"nome": "Func Rev", "email": "antigo.revs05@nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": vendedor, "senha": "senha-inicial-1"}}
	r := c.do("POST", "/v1/funcionarios", in)
	expect(t, r, 201)
	fid := r.M()["id"].(string)

	// "atacante" com acesso à caixa antiga pede o link
	token := pedeELe(t, h, "antigo.revs05@nitrous.test", 1)

	// O administrador inicia a troca e o funcionário confirma o novo endereço.
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	in["email"] = "novo.revs05@nitrous.test"
	in["acesso"] = map[string]any{"permitir": true, "grupo_id": vendedor, "senha": "senha-do-admin-2"}
	expect(t, c.do("PUT", "/v1/funcionarios/"+fid, in), 200)
	_, link := mensagemE11(t, h, "novo.revs05@nitrous.test")
	expect(t, h.anon().do("POST", "/v1/auth/email/link", map[string]string{"token": link}), 204)
	expect(t, tentaLogin(h, "novo.revs05@nitrous.test", "senha-do-admin-2"), 200)

	// o link antigo ainda redefine a senha da conta (agora com o e-mail novo)
	r = redefinir(h, token, "senha-do-atacante-3")
	if r.Status == 204 {
		t.Errorf("BUG: link pedido antes da troca de e-mail/senha pelo administrador ainda vale (204)")
		expect(t, tentaLogin(h, "novo.revs05@nitrous.test", "senha-do-atacante-3"), 200)
	}
}

// Revisão S-05: tempo de resposta com e sem cadastro.
func TestRevS05Tempo(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteIPPorMin = 100000; c.LimiteEsqueciEmail = 100000 })
	_, email := h.empresa("RevS05 Tempo")
	medir := func(e string) []time.Duration {
		var ds []time.Duration
		for i := 0; i < 150; i++ {
			t0 := time.Now()
			expect(t, pedirLink(h, e), 200)
			ds = append(ds, time.Since(t0))
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		return ds
	}
	pedirLink(h, "aquece@nitrous.test")
	for rodada := 0; rodada < 2; rodada++ {
		sem := medir("ninguem.revs05@nitrous.test")
		com := medir(email)
		t.Logf("rodada %d: sem cadastro p10=%v p50=%v p90=%v | com cadastro p10=%v p50=%v p90=%v", rodada,
			sem[15], sem[75], sem[135], com[15], com[75], com[135])
	}
}
