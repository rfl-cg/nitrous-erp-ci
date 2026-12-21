package app_test

import (
	"strings"
	"testing"
)

// Revisão independente da S-01: caminhos que ainda mexem no acesso de um usuário mais forte
// (ou dão acesso que quem pede não tem) sem passar pela regra "ninguém dá permissão que não tem".

func fichaDoAdmin(t *testing.T, admin, rh *client) (string, map[string]any) {
	t.Helper()
	var me map[string]any
	admin.do("GET", "/v1/auth/me", nil).JSON(&me)
	fid := me["funcionario_id"].(string)
	var ficha map[string]any
	r := rh.do("GET", "/v1/funcionarios/"+fid, nil)
	expect(t, r, 200)
	r.JSON(&ficha)
	for _, k := range []string{"id", "codigo", "criado_em", "atualizado_em", "codigo_gerente_definido"} {
		delete(ficha, k)
	}
	if ac, ok := ficha["acesso"].(map[string]any); ok {
		delete(ac, "senha")
	}
	return fid, ficha
}

// RH (só cadastros.funcionarios.*) exclui a ficha do administrador: o service desativa o usuário dele
// sem conferir PodeConceder. A empresa perde o único administrador.
func TestRevS01RHNaoDesativaAdminPelaExclusao(t *testing.T) {
	h := setup(t)
	admin, adminEmail := h.empresa("Rev Exclui Admin")
	rh, _ := usuarioNoGrupo(t, h, admin, "RH", []string{"cadastros.funcionarios.ver", "cadastros.funcionarios.criar", "cadastros.funcionarios.editar", "cadastros.funcionarios.excluir"})
	fid, _ := fichaDoAdmin(t, admin, rh)

	r := rh.do("DELETE", "/v1/funcionarios/"+fid, nil)
	if r.Status != 403 {
		t.Errorf("RH excluiu a ficha do administrador: status %d (esperava 403)", r.Status)
	}
	if r := tentaLogin(h, adminEmail, "senha-forte-123"); r.Status != 200 {
		t.Errorf("o administrador ficou sem acesso: login %d %s", r.Status, r.Body)
	}
}

// RH troca o horário de acesso do administrador para um minuto por dia, em nenhum dia: o login e as sessões
// do administrador passam a ser recusados (checarAcesso), sem 403.
func TestRevS01RHNaoTrancaAdminPeloHorario(t *testing.T) {
	h := setup(t)
	admin, adminEmail := h.empresa("Rev Horario Admin")
	rh, _ := usuarioNoGrupo(t, h, admin, "RH", []string{"cadastros.funcionarios.ver", "cadastros.funcionarios.editar"})
	fid, ficha := fichaDoAdmin(t, admin, rh)

	ficha["horario"] = map[string]any{"entrada": "00:00", "inicio_almoco": "00:00", "fim_almoco": "00:00", "saida": "00:01", "dias": []int{}}
	r := rh.do("PUT", "/v1/funcionarios/"+fid, ficha)
	if r.Status != 403 {
		t.Errorf("RH mudou o horário de acesso do administrador: status %d (esperava 403)", r.Status)
	}
	if r := tentaLogin(h, adminEmail, "senha-forte-123"); r.Status != 200 {
		t.Errorf("o administrador ficou trancado fora: login %d %s", r.Status, r.Body)
	}
}

// Quem edita funcionários se coloca numa loja a que não tem acesso (a própria ficha passa por PodeConceder
// das próprias permissões, e as lojas não são conferidas contra as de quem pede).
func TestRevS01FuncionarioNaoSeDaLojaQueNaoTem(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Rev Loja")
	r := admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Restrita"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)

	rh, loja := usuarioNoGrupo(t, h, admin, "RH", []string{"cadastros.funcionarios.ver", "cadastros.funcionarios.editar"})
	var me map[string]any
	rh.do("GET", "/v1/auth/me", nil).JSON(&me)
	fid := me["funcionario_id"].(string)
	email := me["email"]
	var ficha map[string]any
	r = rh.do("GET", "/v1/funcionarios/"+fid, nil)
	expect(t, r, 200)
	r.JSON(&ficha)
	for _, k := range []string{"id", "codigo", "criado_em", "atualizado_em", "codigo_gerente_definido"} {
		delete(ficha, k)
	}
	if ac, ok := ficha["acesso"].(map[string]any); ok {
		delete(ac, "senha")
	}
	ficha["lojas"] = []string{loja, filial}
	r = rh.do("PUT", "/v1/funcionarios/"+fid, ficha)
	if r.Status == 200 {
		t.Errorf("o RH se deu acesso à filial que não tinha (status 200)")
		lr := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-do-grupo-123", "loja_id": filial})
		t.Logf("login do RH na filial: %d", lr.Status)
	}
}

// O filtro por nome de campo (senha, token, CSC...) do 422 não tinha caso próprio: a senha com tipo errado
// sai em body.senha (não em "body"), e só o regexp a esconde.
func TestRevS01Erro422EscondeCampoSecretoComTipoErrado(t *testing.T) {
	h := setup(t)
	r := requisicaoJSON(t, h, "POST", "/v1/auth/login", `{"email":"a@nitrous.test","senha":["minha-senha-secreta-1"]}`, nil)
	expect(t, r, 422)
	if strings.Contains(string(r.Body), "minha-senha-secreta-1") {
		t.Errorf("o 422 ecoou a senha: %s", r.Body)
	}
}
