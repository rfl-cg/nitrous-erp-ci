package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Revisão de segurança antes da produção. Estes testes reproduzem os achados da revisão:
// enquanto o achado existir, o teste falha.

// grupoID devolve o id do grupo de acesso pelo nome.
func grupoID(t *testing.T, c *client, nome string) string {
	t.Helper()
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	for _, g := range grupos {
		if g["nome"] == nome {
			return g["id"].(string)
		}
	}
	t.Fatalf("grupo %q não encontrado", nome)
	return ""
}

// usuarioNoGrupo cria um grupo com as permissões dadas e um funcionário com acesso nele; devolve o cliente logado.
func usuarioNoGrupo(t testing.TB, h *harness, admin *client, grupo string, permissoes []string) (*client, string) {
	t.Helper()
	r := admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": grupo, "permissoes": permissoes})
	expect(t, r, 201)
	gid := r.M()["id"].(string)
	var me map[string]any
	admin.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	email := fmt.Sprintf("%s%d@nitrous.test", strings.ToLower(strings.ReplaceAll(grupo, " ", "")), seq.Add(1))
	r = admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Usuário " + grupo, "email": email, "lojas": []string{loja},
		"horario": map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}},
		"acesso":  map[string]any{"permitir": true, "grupo_id": gid, "senha": "senha-do-grupo-123"}})
	expect(t, r, 201)
	return login(t, h, email, "senha-do-grupo-123"), loja
}

// Quem só tem "cadastros.funcionarios.*" não pode dar a si (ou a um laranja) o grupo Administração,
// nem trocar a senha do administrador. Hoje pode: vira administrador.
func TestPermFuncionariosNaoEscalaParaAdministracao(t *testing.T) {
	h := setup(t)
	admin, adminEmail := h.empresa("Seg Escalada")
	adm := grupoID(t, admin, "Administração")
	rh, loja := usuarioNoGrupo(t, h, admin, "RH", []string{"cadastros.funcionarios.ver", "cadastros.funcionarios.criar", "cadastros.funcionarios.editar"})

	// ponto de partida: o RH não gerencia chaves de API nem grupos
	expect(t, rh.do("GET", "/v1/chaves-api", nil), 403)

	// 1) cria um funcionário laranja no grupo Administração
	r := rh.do("POST", "/v1/funcionarios", map[string]any{"nome": "Laranja", "email": "laranja@nitrous.test", "lojas": []string{loja},
		"horario": map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}},
		"acesso":  map[string]any{"permitir": true, "grupo_id": adm, "senha": "laranja-123"}})
	if r.Status == 201 {
		lar := login(t, h, "laranja@nitrous.test", "laranja-123")
		t.Errorf("ESCALADA: usuário só com permissão de funcionários criou um login no grupo Administração (GET /v1/chaves-api pelo laranja: %d)",
			lar.do("GET", "/v1/chaves-api", nil).Status)
	}

	// 2) troca a senha do administrador pela ficha de funcionário dele
	var me map[string]any
	admin.do("GET", "/v1/auth/me", nil).JSON(&me)
	var ficha map[string]any
	rh.do("GET", "/v1/funcionarios/"+me["funcionario_id"].(string), nil).JSON(&ficha)
	for _, k := range []string{"id", "codigo", "criado_em", "atualizado_em", "codigo_gerente_definido"} {
		delete(ficha, k)
	}
	ficha["acesso"] = map[string]any{"permitir": true, "grupo_id": adm, "senha": "senha-tomada-123"}
	r = rh.do("PUT", "/v1/funcionarios/"+me["funcionario_id"].(string), ficha)
	if r.Status == 200 {
		if l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": adminEmail, "senha": "senha-tomada-123"}); l.Status == 200 {
			t.Errorf("TOMADA DE CONTA: usuário só com permissão de funcionários trocou a senha do administrador e entrou como ele")
		}
	}
}

// Uma chave de API não pode ter mais poder que o usuário que a criou (o OAuth já faz essa interseção).
// Hoje a chave recebe todas as permissões do escopo.
func TestPermChaveAPINaoExcedeQuemCriou(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Seg Chave")
	ti, _ := usuarioNoGrupo(t, h, admin, "TI", []string{"config.chaves_api"})

	expect(t, ti.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Direto"}), 403)

	s := h.sessaoMCP(t, ti, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "criar_cliente", Arguments: map[string]any{"tipo_pessoa": "PF", "nome": "Via chave do TI"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Errorf("ESCALADA: a chave criada por quem não pode criar clientes criou um cliente pelo MCP")
	}
	res, _ = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "buscar_clientes", Arguments: map[string]any{}})
	if res != nil && !res.IsError {
		t.Errorf("ESCALADA: a chave criada por quem não vê clientes lista clientes pelo MCP")
	}
}

// valorDoPattern devolve um texto que casa com os padrões (pattern) usados nos schemas da API; padrão novo cai em "1".
func valorDoPattern(p string) string {
	switch p {
	case `^\d{4}-\d{2}$`, `^(\d{4}-\d{2})?$`:
		return "2026-01"
	case `^\d{4}-\d{2}-\d{2}$`, `^(\d{4}-\d{2}-\d{2})?$`:
		return "2026-01-15"
	case `^\d{2}:\d{2}$`, `^([01][0-9]|2[0-3]):[0-5][0-9]$`:
		return "10:00"
	case `^f[0-9]{1,2}$`:
		return "f1"
	case `^[01]{336}$`:
		return strings.Repeat("0", 336)
	case `^[0-9]{6}$`:
		return "123456"
	case `^[0-9]{3}$`:
		return "341"
	case `^[a-z0-9_]{2,20}$`:
		return "aa"
	case `^[a-z][a-z0-9_]*$`:
		return "a"
	}
	return "1"
}

// valorDoSchema monta um valor mínimo e válido para o schema (campos obrigatórios, enum, formatos comuns). Serve à varredura de
// permissões: com corpo e parâmetros válidos, a validação do Huma passa e a resposta mostra se a permissão foi conferida.
func valorDoSchema(reg huma.Registry, sc *huma.Schema, prof int) any {
	return valorDoCampo(reg, sc, prof, "")
}

// varreduraFixos troca o valor gerado de campos por nome (ex.: loja_id da própria pessoa, para a checagem de loja não responder 403
// antes da de permissão). Vazio na varredura padrão; TestPermSemProvaRotas preenche e limpa.
var varreduraFixos = map[string]string{}

// varreduraOperacao é a operação que requisicaoDaRota está montando (a varredura é sequencial); fixoDe a usa para valores por rota,
// na forma "operationID:campo".
var varreduraOperacao string

// fixoDe devolve o valor fixo do campo: por rota ("relatorio-roi:tipo") ou geral; campos terminados em loja_id usam "loja_id".
func fixoDe(nome string) (string, bool) {
	if v, ok := varreduraFixos[varreduraOperacao+":"+nome]; ok {
		return v, true
	}
	if strings.HasSuffix(nome, "loja_id") {
		nome = "loja_id"
	}
	v, ok := varreduraFixos[nome]
	return v, ok
}

// ehUUID diz se o nome do campo indica um identificador: os campos uuid.UUID da API não declaram format uuid no schema.
func ehUUID(nome string) bool {
	return nome == "lojas" || nome == "paradas" || nome == "id" || strings.HasSuffix(nome, "_id") || strings.HasSuffix(nome, "_ids") || nome == "ids" || strings.HasPrefix(nome, "id_")
}

// valorDoCampo é valorDoSchema sabendo o nome do campo (ou da lista) que o contém.
func valorDoCampo(reg huma.Registry, sc *huma.Schema, prof int, nome string) any {
	if v, ok := fixoDe(nome); ok && sc != nil && sc.Type != "array" && sc.Type != "object" && len(sc.Enum) == 0 {
		return v
	}
	if sc == nil || prof > 10 { // $ref e listas aninhadas (cargas → paradas) contam dois níveis cada
		return nil
	}
	if sc.Ref != "" {
		return valorDoCampo(reg, reg.SchemaFromRef(sc.Ref), prof+1, nome)
	}
	if len(sc.Enum) > 0 {
		return sc.Enum[0]
	}
	if len(sc.OneOf) > 0 {
		return valorDoCampo(reg, sc.OneOf[0], prof+1, nome)
	}
	if len(sc.AnyOf) > 0 {
		return valorDoCampo(reg, sc.AnyOf[0], prof+1, nome)
	}
	switch sc.Type {
	case "object":
		m := map[string]any{}
		for _, prop := range sc.Required {
			if v := valorDoCampo(reg, sc.Properties[prop], prof+1, prop); v != nil {
				m[prop] = v
			}
		}
		return m
	case "array":
		n := 0
		if sc.MinItems != nil {
			n = int(*sc.MinItems)
		}
		out := make([]any, 0, n)
		for i := 0; i < n; i++ {
			out = append(out, valorDoCampo(reg, sc.Items, prof+1, nome))
		}
		return out
	case "integer", "number":
		if sc.Minimum != nil && *sc.Minimum > 1 {
			return *sc.Minimum
		}
		return 1
	case "boolean":
		return true
	case "string":
		switch sc.Format {
		case "uuid":
			return uuid.NewString()
		case "email":
			return "varredura@nitrous.test"
		case "date":
			return "2026-01-15"
		case "date-time":
			return "2026-01-15T10:00:00Z"
		case "uri", "url":
			return "https://exemplo.nitrous.test/x"
		}
		if sc.ContentEncoding == "base64" {
			return base64.StdEncoding.EncodeToString([]byte("a"))
		}
		// os ids (uuid.UUID) saem no OpenAPI como texto sem formato: um uuid é válido para eles e para qualquer texto que o caiba
		if ehUUID(nome) || (len(sc.Pattern) == 0 && (sc.MaxLength == nil || *sc.MaxLength >= 36) && (sc.MinLength == nil || *sc.MinLength <= 36)) {
			return uuid.NewString()
		}
		if sc.Pattern != "" {
			return valorDoPattern(sc.Pattern)
		}
		n := 1
		if sc.MinLength != nil && *sc.MinLength > 1 {
			n = int(*sc.MinLength)
		}
		// "1" e não "a": campos decimais e numéricos em texto desserializam; um texto qualquer também serve.
		return strings.Repeat("1", n)
	}
	return nil
}

// caminhoDaVarredura troca cada {parâmetro} do caminho por um id inexistente (uuid novo) ou, quando um uuid não cabe no esquema do
// parâmetro (enum, número ou maxLength menor, como {adquirente}, {numero} e {cstat}), por um valor válido do esquema: o 422 do Huma no caminho não
// pode esconder a checagem de permissão ou de loja que o service faz. Serve às varreduras de permissão e de loja.
func caminhoDaVarredura(reg huma.Registry, p string, op *huma.Operation) string {
	varreduraOperacao = op.OperationID
	return reParamVarredura.ReplaceAllStringFunc(p, func(m string) string {
		nome := strings.Trim(m, "{}")
		if v, ok := varreduraFixos[op.OperationID+":"+nome]; ok {
			return v
		}
		for _, pr := range op.Parameters {
			if pr.In != "path" || pr.Name != nome || pr.Schema == nil {
				continue
			}
			sc := pr.Schema
			if sc.Ref != "" {
				sc = reg.SchemaFromRef(sc.Ref)
			}
			if sc != nil && (len(sc.Enum) > 0 || sc.Type == "integer" || sc.Type == "number" || (sc.MaxLength != nil && *sc.MaxLength < 36)) {
				if v := valorDoSchema(reg, sc, 0); v != nil {
					return fmt.Sprint(v)
				}
			}
		}
		return uuid.NewString()
	})
}

var reParamVarredura = regexp.MustCompile(`\{[^}]+\}`)

// requisicaoDaRota monta a chamada de uma operação com ids novos, parâmetros obrigatórios e corpo válidos pelo schema
// (a base das varreduras de rotas: permissão, equivalência do motor de acesso e ação declarada).
func requisicaoDaRota(h *harness, doc *huma.OpenAPI, metodo, p string, oper *huma.Operation, token string) *http.Request {
	reg := doc.Components.Schemas
	caminho := caminhoDaVarredura(reg, p, oper)
	q := url.Values{}
	for _, pr := range oper.Parameters {
		if pr.In == "query" && pr.Required {
			if v := valorDoCampo(reg, pr.Schema, 0, pr.Name); v != nil {
				q.Set(pr.Name, fmt.Sprint(v))
			}
		}
	}
	alvo := h.srv.URL + "/v1" + caminho
	if len(q) > 0 {
		alvo += "?" + q.Encode()
	}
	var corpo []byte
	if metodo == "POST" || metodo == "PUT" || metodo == "PATCH" {
		corpo = []byte("{}")
		if oper.RequestBody != nil {
			if mt := oper.RequestBody.Content["application/json"]; mt != nil && mt.Schema != nil {
				if v := valorDoSchema(reg, mt.Schema, 0); v != nil {
					corpo, _ = json.Marshal(v)
				}
			}
		}
	}
	tipo := "application/json"
	if oper.RequestBody != nil && oper.RequestBody.Content["application/json"] == nil {
		if mt := oper.RequestBody.Content["multipart/form-data"]; mt != nil && mt.Schema != nil {
			corpo, tipo = corpoMultipart(reg, mt.Schema)
		}
	}
	req, _ := http.NewRequest(metodo, alvo, bytes.NewReader(corpo))
	req.Header.Set("Authorization", "Bearer "+token)
	if len(corpo) > 0 {
		req.Header.Set("Content-Type", tipo)
	}
	return req
}

// rotasLivres: rotas que respondem a qualquer pessoa logada, sem permissão (dados da própria sessão e catálogos). Usada pela varredura
// de permissão e pela de ações declaradas (TestAcessoRotasDeclaradas): rota «da própria pessoa» não tem ação a exigir.
var rotasLivres = map[string]bool{
	"me": true, "listar-lojas": true, "listar-grupos-acesso": true, "listar-permissoes": true, "listar-provedores-ia": true,
	"oauth-conexoes":           true, // só as do próprio usuário
	"estado-confirmacao-email": true, // só o estado do e-mail do próprio usuário
	"apagar-memoria-ia":        true, // só apaga a lembrança da própria pessoa (a de outra «não existe»: 404); ver memoria.go
	// conferidas na revisão: textos fixos, modelos de planilha, catálogos públicos e auxiliares usados por várias telas
	"listar-campos-extras": true, "consultar-ncm": true, "listar/tipos-contato": true, "listar/tipos-endereco": true, "consultar-municipios": true,
	"consultar-cfop": true, "consultar-cest": true, // tabelas oficiais públicas embutidas (Portal da NF-e e Convênio 142/18): sem dado de empresa
	"modelo-importacao-clientes": true, "modelo-importacao-fornecedores": true, "modelo-importacao-produtos": true, "modelo-importacao-servicos": true,
	"texto-whatsapp": true, "texto-whatsapp-os": true,
	"obter-config-gerais": true, // CF-04: registros por página e CPF/CNPJ repetido, lidos por todas as telas; salvar exige config.gerais
	"obter-logo-loja":     true, // TEST-01b: qualquer pessoa logada lê o logo da loja a que tem acesso (usado no Shell); outra loja responde 403 por perms.RequireLoja (provado em TestPermRotasComRecursoReal)
	"listar-relatorios":   true, // o catálogo já vem filtrado pela permissão: sem nenhuma, volta vazio
	"renovar-sessao":      true, "logout": true,
	// SES-01: aparelhos e sessões da própria conta (listar, encerrar uma, encerrar as outras); só enxergam e derrubam as sessões de quem pede. As de outra pessoa exigem usuarios.sessoes
	"listar-minhas-sessoes": true, "encerrar-minha-sessao": true, "encerrar-outras-sessoes": true,
	"minhas-passkeys-do-console": true, "remover-minhas-passkeys-do-console": true,
	// PERM-08: os limites de valor de quem pergunta (a chave de API vale os de quem a criou); nada de outra pessoa
	"meus-limites": true, "meus-campos-protegidos": true,
	// PERM-25: delegação temporária; a pessoa vê, cria e revoga as dela (o service confere dono, criador ou config.grupos)
	"listar-delegacoes": true, "listar-pessoas-delegacao": true, "criar-delegacao": true, "revogar-delegacao": true,
	"meu-historico-acesso": true, // PERM-27: o que a própria pessoa fez; o filtro é a pessoa do principal
	// Painel: o catálogo e os modelos já vêm filtrados pela permissão (sem nenhuma, tudo bloqueado ou vazio) e os layouts são só do próprio usuário
	"catalogo-painel": true, "modelos-painel": true, "inicial-painel": true, "listar-painel-layouts": true,
	// W-02, o sino: avisos e preferências são só da própria pessoa e já vêm filtrados pela permissão do tipo de aviso (sem nenhuma, tudo vazio)
	"listar-notificacoes": true, "contar-notificacoes-nao-lidas": true, "marcar-notificacoes-lidas": true, "ler-preferencias-notificacoes": true,
	"restaurar-preferencias-notificacoes": true, // só apaga as preferências da própria pessoa
	// RV-09: preferências de tela, só da própria pessoa (ler, salvar e voltar ao padrão)
	"ler-minhas-preferencias-ui": true, "salvar-minha-preferencia-ui": true, "restaurar-minha-preferencia-ui": true,
	// UX-04: alterar e apagar uma visão salva só vale para a dona (a de outra pessoa responde 404/403); listar e criar exigem ver a lista
	"salvar-visao-lista": true, "apagar-visao-lista": true,
	// YT-04: o estado e a ativação da verificação em duas etapas são só da própria conta (qualquer pessoa pode proteger a sua)
	"duas-etapas-estado": true, "duas-etapas-iniciar": true,
	// WA-01: enviar o código da própria conta e ver o próprio celular; nada de outra pessoa nem da empresa
	"duas-etapas-codigo-enviar": true, "celular-estado": true,
	// YT-09: o checklist de implantação já vem filtrado pela permissão de cada passo (sem nenhuma, a lista volta vazia)
	"implantacao-painel": true,
	// R-14: relatórios personalizados: a lista, as fontes e os grupos já vêm filtrados pela permissão de cada fonte (sem nenhuma, volta vazio)
	// CD-14: a faixa de avisos da plataforma e o canal de suporte («Reportar problema») valem para qualquer pessoa logada, sempre da própria empresa e do próprio usuário
	"listar-avisos-plataforma": true, "abrir-chamado-suporte": true, "listar-chamados-suporte": true,
	// CD-37: as novidades publicadas para a empresa e a pesquisa de satisfação: tudo só da própria pessoa (lida, resposta, «Agora não»)
	"listar-novidades": true, "marcar-novidade-lida": true, "obter-pesquisa-satisfacao-plataforma": true, "responder-pesquisa-satisfacao-plataforma": true,
	// CD-16: quais recursos em teste a plataforma liberou para a empresa da sessão (só chaves; nada de outra empresa)
	"listar-recursos-plataforma": true,
	// CD-46: a versão dos termos que a própria pessoa ainda não aceitou; o texto é da plataforma e vale para qualquer pessoa logada
	"termos-pendentes":                 true,
	"listar-relatorios-personalizados": true, "listar-fontes-personalizados": true, "listar-grupos-compartilhar-personalizados": true,
	// SEG-08: a varredura com corpo válido passou a enxergar estas, todas da própria pessoa ou já filtradas por widget/permissão
	"salvar-preferencias-notificacoes": true, // preferências do próprio sino
	"criar-painel-layout":              true, // layout é só do próprio usuário
	"dados-painel":                     true, // cada widget volta com status «proibido» sem a permissão dele
	"sugerir-integracao":               true, // «qualquer pessoa autenticada; até 10 por dia» (caixa de sugestões)
	// EMP-02: as empresas do grupo econômico em que a própria pessoa tem vínculo ativo (o seletor de empresa); nada de outra pessoa
	"listar-empresas-do-grupo": true,
	// YT-10: o andamento da configuração inicial; os passos da pessoa são só dela e os da empresa só dizem feito/pulado (marcar exige config.empresa)
	"ler-onboarding": true,
	// ONB-03: a foto da própria pessoa (só o funcionário ligado à conta dela); sem funcionário responde 404
	"enviar-minha-foto": true,
	// PERM-26: encerrar o próprio acesso de emergência (sem ele, 409) e explicar por que a própria pessoa pode ou não uma ação
	// (ação fora do catálogo, 422), o estado dela e o que a pessoa tem de acesso, e as lembranças do Assistente (listar-memoria-ia): tudo só enxerga a sessão de quem pede
	"encerrar-emergencia": true, "explicar-meu-acesso": true, "estado-emergencia": true, "obter-meu-acesso": true, "listar-memoria-ia": true,
	// EMP-04: o plano da própria empresa (prazo do teste, limites e uso): a faixa de aviso vale para qualquer pessoa logada
	"conta-plano": true,
	// SAAS-03: os serviços do plano da própria empresa (o menu marca para qualquer pessoa); vazio com o bloqueio desativado
	"conta-servicos": true,
	// FIN-02: diz à tela se o botão «Adicionar com IA» aparece; sem a permissão ia.usar responde só «indisponível» + uma dica fixa (nenhum dado da empresa).
	// O rascunho em si (rascunho-ia) confere ia.usar e financeiro.*.criar antes de validar o texto.
	"status-rascunho-ia": true,
	// da própria pessoa, mas a varredura chama com um id inventado (404) ou sem o que o service pede (422, 409): o service só mexe no que
	// é da sessão (aparelho de push, leitura do comunicado que a pessoa recebeu, vínculo do Telegram, troca de empresa do próprio grupo)
	"assinar-push-notificacoes": true, "ler-comunicado": true, "confirmar-comunicado": true, "telegram-conectar": true,
	// idem, e já devolvem 2xx: o aparelho de push, os comunicados recebidos e o Telegram são só da pessoa da sessão
	"cancelar-push-notificacoes": true, "ler-push-notificacoes": true, "listar-comunicados-recebidos": true,
	"telegram-estado": true, "telegram-desconectar": true, "telegram-preferencias": true,
}

// corpoMultipart monta um formulário multipart com os campos obrigatórios do schema (arquivos binários viram um arquivo pequeno).
func corpoMultipart(reg huma.Registry, sc *huma.Schema) ([]byte, string) {
	if sc.Ref != "" {
		sc = reg.SchemaFromRef(sc.Ref)
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, nome := range sc.Required {
		pr := sc.Properties[nome]
		if pr != nil && pr.Ref != "" {
			pr = reg.SchemaFromRef(pr.Ref)
		}
		if pr != nil && pr.Type == "array" && pr.Items != nil {
			pr = pr.Items
		}
		if pr != nil && pr.Format == "binary" {
			fw, _ := w.CreateFormFile(nome, "varredura.txt")
			_, _ = fw.Write([]byte("a"))
			continue
		}
		_ = w.WriteField(nome, fmt.Sprint(valorDoCampo(reg, pr, 0, nome)))
	}
	_ = w.Close()
	return buf.Bytes(), w.FormDataContentType()
}

// Varredura: um usuário logado num grupo sem nenhuma permissão chama todas as rotas autenticadas, com corpo e parâmetros
// VÁLIDOS (montados do schema do OpenAPI), para a validação do Huma não responder 422 antes da checagem de permissão.
//   - 403 prova que a permissão foi conferida;
//   - 2xx só é aceito nas rotas de "livres" (dados da própria sessão e catálogos);
//   - qualquer outra resposta (404, 409, 422...) não prova nada e só é aceita nas rotas de "semProva", uma lista explícita
//     (rotas de arquivo, de dono do recurso, que consultam o recurso antes etc.). Rota nova fora das duas listas reprova:
//     quem cria a rota decide se ela confere a permissão antes de validar ou se entra na lista, com o motivo.
func TestPermVarreduraRotasSemPermissao(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Seg Varredura")
	nada, _ := usuarioNoGrupo(t, h, admin, "Sem nada", []string{})
	prepararFixturesVarredura(t, h, admin)

	livres := rotasLivres
	semProva := map[string]bool{}
	for _, id := range semProvaIDs {
		semProva[id] = true
	}
	doc := h.app.API.OpenAPI()
	var abertas, novas []string
	var vistas, obsoletas []string
	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		item := doc.Paths[p]
		ops := []struct {
			m  string
			op *huma.Operation
		}{{"GET", item.Get}, {"POST", item.Post}, {"PUT", item.Put}, {"PATCH", item.Patch}, {"DELETE", item.Delete}}
		for _, x := range ops {
			oper := x.op
			if oper == nil || len(oper.Security) == 0 {
				continue
			}
			req := requisicaoDaRota(h, doc, x.m, p, oper, nada.token)
			r := nada.send(req)
			rotulo := fmt.Sprintf("%s %s (%s) -> %d", x.m, p, oper.OperationID, r.Status)
			switch {
			case livres[oper.OperationID]:
			case r.Status == 403:
			case r.Status >= 200 && r.Status < 300:
				abertas = append(abertas, rotulo)
			case !semProva[oper.OperationID]:
				novas = append(novas, fmt.Sprintf("%s %.160s", rotulo, r.Body)) // o corpo diz se o 422 veio do esquema ou do service
			}
			if r.Status != 403 {
				vistas = append(vistas, oper.OperationID)
			} else if semProva[oper.OperationID] {
				obsoletas = append(obsoletas, oper.OperationID)
			}
		}
	}
	sort.Strings(vistas)
	t.Logf("rotas que não responderam 403 (IDs):\n%s", strings.Join(vistas, "\n"))
	if len(abertas) > 0 {
		t.Errorf("rotas que respondem 2xx a quem não tem nenhuma permissão:\n  %s", strings.Join(abertas, "\n  "))
	}
	if len(obsoletas) > 0 {
		t.Errorf("estas rotas já respondem 403 e podem sair de semProvaIDs (a lista só encolhe): %s", strings.Join(obsoletas, ", "))
	}
	if len(novas) > 0 {
		t.Errorf("rotas que não responderam 403 (a permissão pode não ser conferida antes da validação); confira e, se for legítimo, acrescente a semProvaIDs:\n  %s", strings.Join(novas, "\n  "))
	}
}

// tabelasComTenantSQL lista as tabelas de negócio (as que têm a coluna tenant_id), com o alias c para pg_class.
// Compartilhado com os testes de arquitetura (arquitetura_banco_test.go).
const tabelasComTenantSQL = `FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p')`

// Toda tabela de negócio (com tenant_id) tem RLS ligado e a policy tenant_isolation padrão;
// o papel da aplicação não ignora RLS. Pega tabela nova que esqueceu a policy.
func TestIsolamentoCatalogoRLS(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	rows, err := h.db.Sys.Query(ctx, `
		SELECT c.relname,
		       c.relrowsecurity,
		       EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = c.oid AND p.polname = 'tenant_isolation'
		               AND pg_get_expr(p.polqual, p.polrelid) = '(tenant_id = app_tenant())'
		               AND pg_get_expr(p.polwithcheck, p.polrelid) = '(tenant_id = app_tenant())'),
		       (SELECT count(*) FROM pg_policy p WHERE p.polrelid = c.oid AND p.polname NOT LIKE 'sys\_%'
		               AND NOT (p.polname = 'escopo_rede' AND NOT p.polpermissive AND p.polcmd = 'r')) -- escopo de registro por rede (PERM-04): só restringe a leitura
		`+tabelasComTenantSQL+` ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var nome string
		var rls, pol bool
		var qtd int
		if err := rows.Scan(&nome, &rls, &pol, &qtd); err != nil {
			t.Fatal(err)
		}
		n++
		if !rls || !pol || qtd != 1 {
			t.Errorf("%s: rls=%v policy_padrao=%v policies=%d", nome, rls, pol, qtd)
		}
	}
	if n < 90 { // eram 112 antes da remoção do PDV e das OS (migration 0043)
		t.Fatalf("esperava mais de 90 tabelas com tenant_id, achei %d", n)
	}
	var bypass bool
	if err := h.db.App.QueryRow(ctx, `SELECT rolbypassrls OR rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&bypass); err != nil {
		t.Fatal(err)
	}
	if bypass {
		t.Error("o papel da aplicação ignora RLS")
	}
	// as policies sys_* (S-02) valem só para nitrous_sys: nunca para PUBLIC nem para o papel da aplicação
	var fora int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pg_policy p WHERE p.polname LIKE 'sys\_%'
		AND p.polroles <> ARRAY[(SELECT oid FROM pg_roles WHERE rolname = 'nitrous_sys')]`).Scan(&fora); err != nil || fora != 0 {
		t.Errorf("policies sys_* que não são só do nitrous_sys: %d (%v)", fora, err)
	}
}

// Login sem limite de tentativas: senha errada repetida nunca recebe 429 nem bloqueio temporário,
// e a senha certa entra logo depois. Cada tentativa num e-mail que existe roda o Argon2id (19 MiB).
func TestAuthLoginLimitaTentativas(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Seg Forca Bruta")
	limitado := false
	for i := 0; i < 30; i++ {
		r := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": fmt.Sprintf("chute-%02d-errado", i)})
		if r.Status == 429 {
			limitado = true
			break
		}
		if r.Status != 401 {
			t.Fatalf("tentativa %d: %d %s", i, r.Status, r.Body)
		}
	}
	if !limitado {
		r := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-forte-123"})
		t.Errorf("FORÇA BRUTA: 30 senhas erradas seguidas sem 429/bloqueio; a senha certa em seguida respondeu %d", r.Status)
	}
}

// semProvaDireta: tabelas com tenant_id que nenhuma TestIsolamento* nomeia, cada uma com o motivo.
// A lista só encolhe: se a tabela ganhar prova, o teste pede a saída dela daqui.
var semProvaDireta = map[string]string{}

// Pedaço de SQL: o n-ésimo id (1, 2, 3) que o preparo do pai devolveu em $2.
func paiID(n int) string { return fmt.Sprintf("(($2::text[])[%d])::uuid", n) }

// provasIsolamentoTabelas: a linha que a empresa A grava em tabelas que nenhuma outra TestIsolamento* nomeava.
// $1 é o id da empresa A. Quando a tabela tem pai (FK composta), pai grava o pai como A (via Sys, sem passar pela API)
// e devolve os ids em ARRAY[...]::text[], que entram no inserir como $2: assim a gravação da B é barrada pela policy
// da própria tabela, e não pela do pai. O alvo é o RLS de cada tabela.
var provasIsolamentoTabelas = []struct{ tabela, pai, inserir string }{
	{"tipos_endereco", "", `INSERT INTO tipos_endereco (id, tenant_id, nome) VALUES (gen_random_uuid(), $1, 'Prova isolamento')`},
	{"motivos_perda", "", `INSERT INTO motivos_perda (id, tenant_id, nome) VALUES (gen_random_uuid(), $1, 'Prova isolamento')`},
	{"motivos_perda_estoque", "", `INSERT INTO motivos_perda_estoque (id, tenant_id, nome) VALUES (gen_random_uuid(), $1, 'Prova isolamento')`},
	{"campos_extras", "", `INSERT INTO campos_extras (id, tenant_id, entidade, nome, tipo) VALUES (gen_random_uuid(), $1, 'cliente', 'Prova isolamento', 'texto')`},
	{"contadores", "", `INSERT INTO contadores (tenant_id, entidade, valor) VALUES ($1, 'prova_isolamento', 1)`},
	{"periodo_bloqueios", "", `INSERT INTO periodo_bloqueios (tenant_id, area, bloqueado_ate) VALUES ($1, 'vendas', '2026-01-31')`},
	{"monitor_config", "", `INSERT INTO monitor_config (tenant_id) VALUES ($1)`},
	{"monitor_gastos_ia", "", `INSERT INTO monitor_gastos_ia (tenant_id, envio_id, custo_microusd) VALUES ($1, gen_random_uuid(), 1)`},
	{"importacoes", "", `INSERT INTO importacoes (id, tenant_id, entidade, arquivo, status) VALUES (gen_random_uuid(), $1, 'clientes', 'prova.csv', 'mapeamento')`},
	{"importacao_mapeamentos", "", `INSERT INTO importacao_mapeamentos (tenant_id, entidade) VALUES ($1, 'prova_isolamento')`},
	{"contab_contas_apoio", "", `INSERT INTO contab_contas_apoio (id, tenant_id, chave, cod_cta) VALUES (gen_random_uuid(), $1, 'clientes', '1.1')`},
	{"contab_pendencias", "", `INSERT INTO contab_pendencias (id, tenant_id, competencia, tipo, titulo, criada_por_tipo) VALUES (gen_random_uuid(), $1, '2026-01-01', 'outro', 'Prova isolamento', 'empresa')`},
	{"api_keys", `SELECT ARRAY[id::text] FROM lojas WHERE tenant_id = $1 LIMIT 1`,
		`INSERT INTO api_keys (id, tenant_id, nome, prefixo, hash, escopos, loja_id) VALUES (gen_random_uuid(), $1, 'Prova', 'prova_' || gen_random_uuid()::text, 'x', '{}', ` + paiID(1) + `)`},
	{"user_lojas", `SELECT ARRAY[u.id::text, l.id::text] FROM (SELECT id FROM users WHERE tenant_id = $1 LIMIT 1) u, (SELECT id FROM lojas WHERE tenant_id = $1 LIMIT 1) l`,
		`INSERT INTO user_lojas (tenant_id, user_id, loja_id) VALUES ($1, ` + paiID(1) + `, ` + paiID(2) + `) ON CONFLICT DO NOTHING`},
	{"refresh_tokens", `SELECT ARRAY[u.id::text, l.id::text] FROM (SELECT id FROM users WHERE tenant_id = $1 LIMIT 1) u, (SELECT id FROM lojas WHERE tenant_id = $1 LIMIT 1) l`,
		`INSERT INTO refresh_tokens (id, tenant_id, user_id, token_hash, loja_id, expires_at) VALUES (gen_random_uuid(), $1, ` + paiID(1) + `, 'prova_' || gen_random_uuid()::text, ` + paiID(2) + `, now() + interval '1 day')`},
	{"pessoa_contatos", `INSERT INTO pessoas (id, tenant_id, papel, codigo, tipo_pessoa, nome) VALUES (gen_random_uuid(), $1, 'cliente', 9001, 'PF', 'Prova isolamento') RETURNING ARRAY[id::text]`,
		`INSERT INTO pessoa_contatos (id, tenant_id, pessoa_id, valor) VALUES (gen_random_uuid(), $1, ` + paiID(1) + `, 'prova@nitrous.test')`},
	{"pessoa_enderecos", `INSERT INTO pessoas (id, tenant_id, papel, codigo, tipo_pessoa, nome) VALUES (gen_random_uuid(), $1, 'cliente', 9002, 'PF', 'Prova enderecos') RETURNING ARRAY[id::text]`,
		`INSERT INTO pessoa_enderecos (id, tenant_id, pessoa_id) VALUES (gen_random_uuid(), $1, ` + paiID(1) + `)`},
	{"funcionario_lojas", `WITH f AS (INSERT INTO funcionarios (id, tenant_id, codigo, nome) VALUES (gen_random_uuid(), $1, 9001, 'Prova isolamento') RETURNING id)
		SELECT ARRAY[f.id::text, (SELECT id::text FROM lojas WHERE tenant_id = $1 LIMIT 1)] FROM f`,
		`INSERT INTO funcionario_lojas (tenant_id, funcionario_id, loja_id) VALUES ($1, ` + paiID(1) + `, ` + paiID(2) + `)`},
	{"contab_pendencia_msgs", `INSERT INTO contab_pendencias (id, tenant_id, competencia, tipo, titulo, criada_por_tipo) VALUES (gen_random_uuid(), $1, '2026-01-01', 'outro', 'Prova msgs', 'empresa') RETURNING ARRAY[id::text]`,
		`INSERT INTO contab_pendencia_msgs (id, tenant_id, pendencia_id, autor_tipo, texto) VALUES (gen_random_uuid(), $1, ` + paiID(1) + `, 'empresa', 'oi')`},
	{"contab_contrib_regras", `INSERT INTO plano_contas (id, tenant_id, codigo, nome, nivel, movimentacao) VALUES (gen_random_uuid(), $1, 'ISO.1', 'Prova', 1, 'pagamento') RETURNING ARRAY[id::text]`,
		`INSERT INTO contab_contrib_regras (id, tenant_id, plano_conta_id, nat_bc_cred) VALUES (gen_random_uuid(), $1, ` + paiID(1) + `, '01')`},
	{"contab_depara", `INSERT INTO plano_contas (id, tenant_id, codigo, nome, nivel, movimentacao) VALUES (gen_random_uuid(), $1, 'ISO.2', 'Prova', 1, 'pagamento') RETURNING ARRAY[id::text]`,
		`INSERT INTO contab_depara (id, tenant_id, origem, plano_conta_id, cod_cta) VALUES (gen_random_uuid(), $1, 'plano_conta', ` + paiID(1) + `, '1.2')`},
	{"monitor_envio_arquivos", `WITH e AS (INSERT INTO monitor_empresas (tenant_id, nome) VALUES ($1, 'Prova arquivos') RETURNING id),
		v AS (INSERT INTO monitor_envios (tenant_id, empresa_id, tipo) SELECT $1, id, 'manual' FROM e RETURNING id)
		SELECT ARRAY[v.id::text] FROM v`,
		`INSERT INTO monitor_envio_arquivos (tenant_id, envio_id, ordem, mime, tamanho, chave) VALUES ($1, ` + paiID(1) + `, 0, 'image/png', 1, 'prova')`},
	{"monitor_precos", `WITH e AS (INSERT INTO monitor_empresas (tenant_id, nome) VALUES ($1, 'Prova precos') RETURNING id),
		v AS (INSERT INTO monitor_envios (tenant_id, empresa_id, tipo) SELECT $1, id, 'manual' FROM e RETURNING id),
		p AS (INSERT INTO monitor_produtos (tenant_id, empresa_id, nome, nome_norm) SELECT $1, id, 'x', 'x' FROM e RETURNING id)
		SELECT ARRAY[e.id::text, v.id::text, p.id::text] FROM e, v, p`,
		`INSERT INTO monitor_precos (tenant_id, envio_id, empresa_id, produto_id, preco_centavos, preco_lido_centavos, origem, observado_em)
		VALUES ($1, ` + paiID(2) + `, ` + paiID(1) + `, ` + paiID(3) + `, 100, 100, 'manual', '2026-11-26')`},
}

// Toda tabela com tenant_id é nomeada (num literal de texto, dentro de uma função Test*Isolamento*, sem comentários)
// ou consta em provasIsolamentoTabelas (provada em TestIsolamentoTabelasSemRotaPropria) ou em semProvaDireta com o
// motivo. Este arquivo fica de fora do que se lê: a lista e o teste não provam a si mesmos. Pega tabela nova sem prova (regra 2).
func TestIsolamentoCadaTabelaTemProva(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	rows, err := h.db.Sys.Query(ctx, `SELECT c.relname `+tabelasComTenantSQL+` ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	var tabelas []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tabelas = append(tabelas, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	inicio := regexp.MustCompile(`(?m)^func Test\w*Isolamento\w*\(`)
	comentario := regexp.MustCompile(`(?m)(^|\s)//.*$`)
	literal := regexp.MustCompile("\"(?:\\\\.|[^\"\\\\\n])*\"|`[^`]*`")
	var literais []string
	err = filepath.WalkDir("..", func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, "_test.go") || filepath.Base(p) == "seguranca_revisao_test.go" {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := string(b)
		for _, m := range inicio.FindAllStringIndex(src, -1) {
			corpo := src[m[0]:]
			if fim := strings.Index(corpo, "\n}\n"); fim >= 0 {
				corpo = corpo[:fim]
			}
			literais = append(literais, literal.FindAllString(comentario.ReplaceAllString(corpo, ""), -1)...)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	texto := strings.Join(literais, "\n")
	provadas := map[string]bool{}
	for _, c := range provasIsolamentoTabelas {
		provadas[c.tabela] = true
	}
	var faltam, obsoletas []string
	for _, tb := range tabelas {
		re := regexp.MustCompile(`(^|[^\w/.-])` + regexp.QuoteMeta(tb) + `([^\w/.-]|$)`)
		achou := provadas[tb] || re.MatchString(texto)
		_, isenta := semProvaDireta[tb]
		switch {
		case !achou && !isenta:
			faltam = append(faltam, tb)
		case achou && isenta:
			obsoletas = append(obsoletas, tb)
		}
	}
	t.Logf("%d tabelas com tenant_id; %d provadas em TestIsolamentoTabelasSemRotaPropria; %d em semProvaDireta", len(tabelas), len(provasIsolamentoTabelas), len(semProvaDireta))
	if len(faltam) > 0 {
		t.Errorf("tabelas com tenant_id sem prova em TestIsolamento* (escreva a prova ou registre o motivo em semProvaDireta):\n  %s", strings.Join(faltam, "\n  "))
	}
	if len(obsoletas) > 0 {
		t.Errorf("já têm prova; saiam de semProvaDireta: %s", strings.Join(obsoletas, ", "))
	}
}

// A grava uma linha em cada tabela da lista: A a enxerga; B não lê, não altera, não apaga e não consegue
// gravar uma linha com o tenant_id da A (WITH CHECK da policy da própria tabela).
func TestIsolamentoTabelasSemRotaPropria(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	h.empresa("Prova Tab A")
	h.empresa("Prova Tab B")
	var tenantA uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM tenants WHERE nome = 'Prova Tab A'`).Scan(&tenantA); err != nil {
		t.Fatal(err)
	}
	for _, c := range provasIsolamentoTabelas {
		t.Run(c.tabela, func(t *testing.T) {
			args := []any{tenantA}
			if c.pai != "" {
				var ids []string
				if err := h.db.Sys.QueryRow(ctx, c.pai, tenantA).Scan(&ids); err != nil {
					t.Fatalf("preparo do pai na empresa A: %v", err)
				}
				args = append(args, ids)
			}
			if _, err := h.db.Sys.Exec(ctx, c.inserir, args...); err != nil {
				t.Fatalf("preparo da empresa A: %v", err)
			}
			// conta só as linhas da A: h.empresa já semeia linhas da própria B em algumas tabelas
			// (tipos_endereco, motivos_perda_estoque, contadores, user_lojas, refresh_tokens, funcionario_lojas)
			conta := func(empresa string) (n int) {
				err := h.comTenant(t, empresa, func(ctx context.Context, tx pgx.Tx) error {
					return tx.QueryRow(ctx, `SELECT count(*) FROM `+c.tabela+` WHERE tenant_id = $1`, tenantA).Scan(&n)
				})
				if err != nil {
					t.Fatal(err)
				}
				return n
			}
			if conta("Prova Tab A") == 0 {
				t.Fatal("a empresa A não enxerga a própria linha")
			}
			if n := conta("Prova Tab B"); n != 0 {
				t.Fatalf("VAZAMENTO: a empresa B leu %d linhas da A", n)
			}
			err := h.comTenant(t, "Prova Tab B", func(ctx context.Context, tx pgx.Tx) error {
				for _, sql := range []string{`UPDATE ` + c.tabela + ` SET tenant_id = tenant_id WHERE tenant_id = $1`, `DELETE FROM ` + c.tabela + ` WHERE tenant_id = $1`} {
					tag, err := tx.Exec(ctx, sql, tenantA)
					if err != nil {
						return err
					}
					if tag.RowsAffected() != 0 {
						t.Errorf("VAZAMENTO: B alterou %d linhas da A (%s)", tag.RowsAffected(), sql)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			// gravar como B com o tenant_id da A e o pai da A: só a policy da própria tabela pode barrar
			err = h.comTenant(t, "Prova Tab B", func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, c.inserir, args...)
				return err
			})
			if err == nil || !strings.Contains(err.Error(), "row-level security") || !strings.Contains(err.Error(), `"`+c.tabela+`"`) {
				t.Fatalf("VAZAMENTO: B gravou na A ou falhou por outro motivo: %v", err)
			}
		})
	}
}
