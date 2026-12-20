package app_test

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/perms"
)

// derrubaSessao: rotas que podem revogar a sessão de quem chama (sair, trocar senha, 2FA, revogar). Rodam por último, para
// não invalidar o token do usuário "com tudo" no meio da prova.
func derrubaSessao(id string) bool {
	for _, k := range []string{"logout", "senha", "sessao", "sessoes", "duas-etapas", "revogar", "excluir-conta", "desligar"} {
		if strings.Contains(id, k) {
			return true
		}
	}
	return false
}

// TestPermSemProvaRotas fecha SEG-08/09 (TEST-01): prova os dois lados da permissão em toda rota autenticada que responde 403 a
// quem não tem nenhuma. Usa a mesma montagem de requisição da varredura (requisicaoDaRota) e dois usuários não administradores: um
// grupo sem nenhuma permissão e um grupo com TODAS as do catálogo.
//   - sem permissão: 403 (já é a regra da varredura);
//   - com todas: uma resposta que NÃO seja 403, 401 (sessão inválida), 429 (limite de taxa) nem 5xx, que não provam nada.
//
// Divisão com a varredura: rota que NÃO responde 403 sem permissão é da varredura (livres ou semProvaIDs, com motivo); rota que
// responde 403 é daqui. Quem sai de semProvaIDs passa a responder 403 e entra aqui sozinho: não há rota entre os dois testes.
func TestPermSemProvaRotas(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Seg Prova")
	nada, lojaNada := usuarioNoGrupo(t, h, admin, "Sem nada", []string{})
	// valores que a varredura não adivinha: a loja da própria pessoa (a checagem de loja não responde 403 antes da de permissão) e
	// escolhas de texto livre que o service valida antes de conferir a permissão (tipo, fonte)
	for k, v := range map[string]string{
		"loja_id": lojaNada, "obter-dados-empresa:id": lojaNada, "salvar-cobranca-loja:id": lojaNada,
		"relatorio-roi:tipo": "campanhas", "enviar-lote-migracao:tipo": "pessoas", "fonte": "clientes",
	} {
		varreduraFixos[k] = v
	}
	t.Cleanup(func() {
		for k := range varreduraFixos {
			delete(varreduraFixos, k)
		}
	})
	var todas []string
	for _, m := range perms.Catalogo {
		for _, p := range m.Itens {
			todas = append(todas, p.Chave)
		}
	}
	tudo, _ := usuarioNoGrupo(t, h, admin, "Com tudo", todas)

	doc := h.app.API.OpenAPI()
	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	type rota struct {
		m, p string
		op   *huma.Operation
	}
	var rotas []rota
	existentes := map[string]bool{}
	for _, p := range paths {
		item := doc.Paths[p]
		for _, x := range []struct {
			m  string
			op *huma.Operation
		}{{"GET", item.Get}, {"POST", item.Post}, {"PUT", item.Put}, {"PATCH", item.Patch}, {"DELETE", item.Delete}} {
			if x.op == nil {
				continue
			}
			existentes[x.op.OperationID] = true
			if len(x.op.Security) > 0 {
				rotas = append(rotas, rota{x.m, p, x.op})
			}
		}
	}
	// as que podem derrubar a sessão por último (ordem estável)
	sort.SliceStable(rotas, func(i, j int) bool {
		return !derrubaSessao(rotas[i].op.OperationID) && derrubaSessao(rotas[j].op.OperationID)
	})

	var semProva, falhas, inconclusivas []string
	var velhasExcecao []string
	for _, r := range rotas {
		rn := nada.send(requisicaoDaRota(h, doc, r.m, r.p, r.op, nada.token))
		if rn.Status != 403 {
			continue // livres e semProvaIDs: coberto por TestPermVarreduraRotasSemPermissao
		}
		rt := tudo.send(requisicaoDaRota(h, doc, r.m, r.p, r.op, tudo.token))
		rotulo := fmt.Sprintf("%s %s (%s) -> %d", r.m, r.p, r.op.OperationID, rt.Status)
		corpo := strings.TrimSpace(string(rt.Body))
		corpo = corpo[:min(120, len(corpo))]
		switch {
		case rt.Status == 401 || rt.Status == 429:
			falhas = append(falhas, rotulo+": não prova nada (sessão ou limite de taxa): "+corpo)
		case rt.Status >= 500:
			falhas = append(falhas, rotulo+": erro do servidor com a permissão: "+corpo)
		case rt.Status != 403:
			// provada: 403 sem a permissão e outra resposta com ela; se a rota ainda constava da lista de exceções, a entrada ficou velha
			if _, ok := motivosExigeMaisQueTodas[r.op.OperationID]; ok {
				velhasExcecao = append(velhasExcecao, r.op.OperationID)
			}
		default:
			if motivo, ok := exigeMaisQueTodas(r.op.OperationID); ok {
				semProva = append(semProva, rotulo+": "+motivo)
			} else {
				inconclusivas = append(inconclusivas, rotulo+": "+corpo)
			}
		}
	}
	// o token do usuário "com tudo" continua valendo: nenhuma rota da prova derrubou a sessão
	expect(t, tudo.do("GET", "/v1/auth/me", nil), http.StatusOK)
	t.Logf("rotas que respondem 403 também a quem tem todas as permissões (motivo conferido):\n  %s", strings.Join(semProva, "\n  "))
	if len(falhas) > 0 {
		t.Errorf("a prova com todas as permissões não vale nestas rotas:\n  %s", strings.Join(falhas, "\n  "))
	}
	if len(inconclusivas) > 0 {
		t.Errorf("estas rotas respondem 403 até a quem tem TODAS as permissões do catálogo: a permissão não está no catálogo ou a rota está inalcançável. Confira e, se for legítimo, acrescente a exigeMaisQueTodas com o motivo:\n  %s", strings.Join(inconclusivas, "\n  "))
	}
	// guarda: a lista de exceções só encolhe: a rota que passou a responder (não-403) a quem tem todas as permissões, ou que saiu da
	// API, reprova em vez de ficar como desculpa velha
	if len(velhasExcecao) > 0 {
		t.Errorf("exigeMaisQueTodas tem rotas que já respondem a quem tem todas as permissões: tire as entradas: %s", strings.Join(velhasExcecao, ", "))
	}
	for id := range motivosExigeMaisQueTodas {
		if !existentes[id] {
			t.Errorf("exigeMaisQueTodas tem %q, que não é uma operação da API", id)
		}
	}
	// guarda: todo id de semProvaIDs é uma operação que existe (um erro de digitação deixaria a rota fora dos dois testes)
	for _, id := range semProvaIDs {
		if !existentes[id] {
			t.Errorf("semProvaIDs tem %q, que não é uma operação da API", id)
		}
	}
}

// Quem tem só "itens.servicos.importar" importa serviços (a permissão não existia no catálogo: só administrador importava).
func TestPermImportarServicosPorGrupo(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Seg Importar Servicos")
	com, _ := usuarioNoGrupo(t, h, admin, "Importa servicos", []string{"itens.servicos.importar"})
	sem, _ := usuarioNoGrupo(t, h, admin, "Sem importar servicos", []string{"itens.servicos.ver"})
	csv := []byte("nome;preco\nServico de teste;10,00\n")
	expect(t, sem.upload("/v1/servicos/importacoes", "servicos.csv", csv), 403)
	if r := com.upload("/v1/servicos/importacoes", "servicos.csv", csv); r.Status == 403 {
		t.Fatalf("itens.servicos.importar devia liberar a importação: %d %s", r.Status, r.Body)
	}
	expect(t, sem.do("GET", "/v1/servicos/importacoes", nil), 403)
	if r := com.do("GET", "/v1/servicos/importacoes", nil); r.Status == 403 {
		t.Fatalf("itens.servicos.importar devia liberar o histórico: %d %s", r.Status, r.Body)
	}
}

// exigeMaisQueTodas: rotas que respondem 403 mesmo a um grupo com todas as permissões do catálogo, com o motivo conferido.
func exigeMaisQueTodas(id string) (string, bool) {
	if strings.HasPrefix(id, "contador-") {
		return "portal do contador: só conta de contador", true
	}
	m, ok := motivosExigeMaisQueTodas[id]
	return m, ok
}

var motivosExigeMaisQueTodas = map[string]string{
	"vendedores-prospeccao":                 "só administrador (grupo Administração), não uma permissão de catálogo",
	"apagar-prospeccao":                     "só administrador",
	"encaminhar-prospeccao":                 "só administrador",
	"definir-alcada":                        "só quem tem acesso a todas as lojas",
	"listar-sugestoes-integracao":           "administração do produto (dono da plataforma)",
	"encerrar-primeiro-acesso":              "só quem criou a empresa",
	"trocar-email-confirmacao":              "regra fixa: o e-mail muda na ficha de funcionário",
	"obter-dados-empresa":                   "a loja do caminho é aleatória: sem acesso à loja vem antes da permissão",
	"salvar-cobranca-loja":                  "a loja do caminho é aleatória: sem acesso à loja vem antes da permissão",
	"trocar-empresa":                        "só quem tem vínculo ativo no grupo econômico com a empresa de destino",
	"salvar-config-leads":                   "só administrador (grupo Administração)",
	"gerar-link-leads":                      "só administrador (grupo Administração)",
	"publicar-comunicado":                   "com acesso a poucas lojas só publica para as suas: o grupo «com tudo» não tem a loja do caminho/corpo",
	"situacao-exportacao-empresa":           "só quem administra a empresa, entrando pelo navegador",
	"pedir-exportacao-empresa":              "só quem administra a empresa, entrando pelo navegador",
	"ver-exportacao-empresa":                "só quem administra a empresa, entrando pelo navegador",
	"autorizar-download-exportacao-empresa": "só quem administra a empresa, entrando pelo navegador",
	"confiar-meu-aparelho":                  "só o administrador confia em um aparelho",
	"salvar-orcamento-despesas":             "só quem acessa todas as lojas",
	"gestao-grupo-economico":                "só o administrador da empresa",
	"convidar-para-grupo":                   "só o administrador da empresa",
	"aceitar-convite-de-grupo":              "só o administrador da empresa",
	"criar-empresa-no-grupo":                "só o administrador da empresa",
	"criar-transferencia":                   "a loja do corpo é aleatória: sem acesso à loja vem antes da permissão",
	"revogar-vinculo-de-grupo":              "só o administrador da empresa",
}
