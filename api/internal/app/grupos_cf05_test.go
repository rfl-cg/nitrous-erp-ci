package app_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"

	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
)

func TestCF05Grupos(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("CF05")
	outra, _ := h.empresa("CF05 outra")
	r := admin.do("GET", "/v1/permissoes", nil)
	expect(t, r, 200)
	var catalogo []struct {
		Itens []struct {
			Chave string `json:"chave"`
		} `json:"itens"`
	}
	r.JSON(&catalogo)
	todas := []string{}
	for _, m := range catalogo {
		for _, p := range m.Itens {
			todas = append(todas, p.Chave)
		}
	}
	r = admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Completo", "permissoes": todas})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = admin.do("GET", "/v1/grupos-acesso/"+id, nil)
	expect(t, r, 200)
	if r.M()["criado_por"] == nil {
		t.Fatal("criador ausente")
	}
	expect(t, outra.do("GET", "/v1/grupos-acesso/"+id, nil), 404)
	expect(t, outra.do("PUT", "/v1/grupos-acesso/"+id, map[string]any{"nome": "Invadido", "permissoes": []string{}}), 404)
	expect(t, admin.do("PUT", "/v1/grupos-acesso/"+id, map[string]any{"nome": "Bloqueado", "permissoes": []string{}}), 200)
	r = admin.do("GET", "/v1/grupos-acesso/"+id, nil)
	expect(t, r, 200)
	if len(r.M()["permissoes"].([]any)) != 0 {
		t.Fatal("permissões não bloqueadas")
	}
	master := grupoID(t, admin, "Administração")
	expect(t, admin.do("PUT", "/v1/grupos-acesso/"+master, map[string]any{"nome": "Administração", "permissoes": []string{}}), 409)
	r = admin.do("GET", "/v1/grupos-acesso/"+master, nil)
	expect(t, r, 200)
	if len(r.M()["usuarios"].([]any)) == 0 {
		t.Fatal("administrador ausente")
	}
}

// O mesmo token acompanha a alteração; não exige sair e entrar novamente.
func TestCF05GrupoAtualizaSessaoExistente(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("CF05 sessão")
	usuario, _ := usuarioNoGrupo(t, h, admin, "Consulta CF05", []string{"cadastros.clientes.ver"})
	id := grupoID(t, admin, "Consulta CF05")
	expect(t, usuario.do("GET", "/v1/clientes", nil), 200)
	expect(t, admin.do("PUT", "/v1/grupos-acesso/"+id, map[string]any{"nome": "Consulta CF05", "permissoes": []string{}}), 200)
	expect(t, usuario.do("GET", "/v1/clientes", nil), 403)
	expect(t, admin.do("PUT", "/v1/grupos-acesso/"+id, map[string]any{"nome": "Consulta CF05", "permissoes": []string{"cadastros.clientes.ver"}}), 200)
	expect(t, usuario.do("GET", "/v1/clientes", nil), 200)
}

// O curinga "*" dá o que nenhuma chave do catálogo dá (todas as lojas). Salvar o grupo como a tela manda
// (curinga preservado) mantém o acesso; trocar o "*" pelas chaves do catálogo o perde.
func TestRevCF05ExpandirCuringaMudaAcesso(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("CF05 curinga")
	gerente, _ := usuarioNoGrupo(t, h, admin, "Gerente curinga", []string{"*"})
	id := grupoID(t, admin, "Gerente curinga")
	r := admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial B"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	n := 0
	cadastra := func() resp {
		n++
		return gerente.do("POST", "/v1/funcionarios", map[string]any{"nome": "Novo", "email": fmt.Sprintf("novo%d.cf05@nitrous.test", n), "lojas": []string{filial},
			"horario": map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}},
			"acesso":  map[string]any{"permitir": true, "grupo_id": id, "senha": "senha-do-grupo-123"}})
	}
	expect(t, cadastra(), 201)

	// corpo que a tela manda ao salvar o grupo (Liberar todas / renomear): o "*" continua
	expect(t, admin.do("PUT", "/v1/grupos-acesso/"+id, map[string]any{"nome": "Gerente curinga", "permissoes": []string{"*"}}), 200)
	expect(t, cadastra(), 201)

	// o corpo antigo, com o "*" expandido nas chaves do catálogo, tirava o acesso a lojas em que o gerente não está
	r = admin.do("GET", "/v1/permissoes", nil)
	expect(t, r, 200)
	var catalogo []struct {
		Itens []struct {
			Chave string `json:"chave"`
		} `json:"itens"`
	}
	r.JSON(&catalogo)
	todas := []string{}
	for _, m := range catalogo {
		for _, p := range m.Itens {
			todas = append(todas, p.Chave)
		}
	}
	expect(t, admin.do("PUT", "/v1/grupos-acesso/"+id, map[string]any{"nome": "Gerente curinga", "permissoes": todas}), 200)
	expect(t, cadastra(), 403)
}

// Falha do banco ao verificar a sessão (pool fechado, contexto cancelado) é erro do servidor, não "sessão expirada":
// o cliente não pode ser deslogado por uma oscilação.
func TestRevCF05FalhaDoBancoNaoDesloga(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("CF05 falha")
	expect(t, admin.do("GET", "/v1/auth/me", nil), 200)

	ctx, cancela := context.WithCancel(context.Background())
	cancela()
	_, err := h.app.IAM.Verify(ctx, admin.token)
	if err == nil {
		t.Fatal("esperava erro com o contexto cancelado")
	}
	if _, dominio := apperr.As(err); dominio {
		t.Fatalf("falha do banco virou erro de domínio (401): %v", err)
	}

	// mesma API, com o pool Sys fechado (banco indisponível para a leitura da sessão)
	urls := dbtest.Ambiente()
	quebrado, err := db.Open(context.Background(), urls.App, urls.Sys)
	if err != nil {
		t.Fatal(err)
	}
	quebrado.Sys.Close()
	a := app.New(config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, LimiteIPPorMin: 100000}, &db.DB{App: quebrado.App, Sys: quebrado.Sys})
	srv := httptest.NewServer(a.Router)
	t.Cleanup(func() { srv.Close(); quebrado.App.Close() })
	outro := &client{h: &harness{t: t, srv: srv, app: a, db: h.db}, token: admin.token}
	expect(t, outro.do("GET", "/v1/auth/me", nil), 503)
}
