package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// chamarOuRecusa chama a ferramenta; ferramenta que a chave não pode usar volta como erro de protocolo ou como resultado com erro, e o
// teste só quer saber se recusou.
func chamarOuRecusa(s *mcp.ClientSession, nome string, args map[string]any) (res *mcp.CallToolResult, recusou bool) {
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
	return res, err != nil || res == nil || res.IsError
}

// idsDe devolve os ids da lista que a ferramenta devolveu (a lista na raiz ou dentro de um objeto).
func idsDe(t *testing.T, res *mcp.CallToolResult) map[string]bool {
	t.Helper()
	if res == nil || res.IsError {
		t.Fatalf("a ferramenta falhou: %v", res)
	}
	texto := textoMCP(res)
	var lista []map[string]any
	if err := json.Unmarshal([]byte(texto), &lista); err != nil {
		var env map[string]json.RawMessage
		if err2 := json.Unmarshal([]byte(texto), &env); err2 != nil {
			t.Fatalf("resposta que não é lista: %v: %s", err, texto)
		}
		for _, v := range env {
			if json.Unmarshal(v, &lista) == nil && len(lista) > 0 {
				break
			}
		}
	}
	out := map[string]bool{}
	for _, l := range lista {
		if id, _ := l["id"].(string); id != "" {
			out[id] = true
		}
	}
	return out
}

func idsDaRota(t *testing.T, c *client, rota string) map[string]bool {
	t.Helper()
	var lista []map[string]any
	c.do("GET", rota, nil).JSON(&lista)
	out := map[string]bool{}
	for _, l := range lista {
		out[l["id"].(string)] = true
	}
	return out
}

func mesmosIds(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// MCP-49: criar_loja chama o mesmo CriarLoja da rota POST /lojas, sempre espera uma pessoa (mesmo com a classe em «liberar») e a chave só de
// leitura não cria; listar_lojas dá o mesmo conjunto de GET /lojas, sem cruzar empresas nem mostrar lojas fora do acesso de quem criou a chave.
func TestConfiguracoesMCP49CriarLojaEListarLojas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP49 Lojas")
	outra, _ := h.empresa("MCP49 Outra")
	regrasMCP(t, c, true, map[string]string{"sistema": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente lojas MCP49")
	leitura := h.sessaoMCPNome(t, c, "Leitura MCP49", "mcp:read")
	agOutra, _ := novoAgente(t, h, outra, "Agente outra MCP49")
	antes := idsDaRota(t, c, "/v1/lojas/gestao")

	// argumento inválido (nome curto) não abre pedido; a chave sem mcp:write também não cria
	if r := ag.chama("criar_loja", map[string]any{"nome": "A"}); !r.IsError {
		t.Fatalf("nome de 1 letra devia falhar: %s", textoMCP(r))
	}
	if r, recusou := chamarOuRecusa(leitura, "criar_loja", map[string]any{"nome": "Filial Leitura MCP49"}); !recusou {
		t.Fatalf("a chave só de leitura não pode criar loja: %s", textoMCP(r))
	}

	// mesmo com «sistema: liberar» o pedido fica pendente e nada é gravado antes da aprovação
	pedido := pendenteDe(t, ag.chama("criar_loja", map[string]any{"nome": "Filial Agente MCP49", "cnpj": "11222333000181"}))
	if meio := idsDaRota(t, c, "/v1/lojas/gestao"); !mesmosIds(antes, meio) {
		t.Fatalf("a loja foi criada antes da aprovação: antes=%d depois=%d", len(antes), len(meio))
	}

	// quem aprova executa o mesmo service da rota: a loja nasce ativa
	if saida := aprovarPedidoMCP(t, c, pedido); !strings.Contains(saida, "Filial Agente MCP49") {
		t.Fatalf("a aprovação não devolveu a loja criada: %s", saida)
	}
	depois := idsDaRota(t, c, "/v1/lojas/gestao")
	if len(depois) != len(antes)+1 {
		t.Fatalf("esperava uma loja a mais: antes=%d depois=%d", len(antes), len(depois))
	}
	var nova string
	for id := range depois {
		if !antes[id] {
			nova = id
		}
	}
	if !idsDaRota(t, c, "/v1/lojas")[nova] {
		t.Fatal("a loja nova devia aparecer (ativa) em GET /lojas")
	}

	// listar_lojas é o mesmo conjunto da rota e traz a loja nova; a outra empresa não a enxerga
	res, _ := chamarOuRecusa(leitura, "listar_lojas", map[string]any{})
	if got, want := idsDe(t, res), idsDaRota(t, c, "/v1/lojas"); !mesmosIds(got, want) || !got[nova] {
		t.Errorf("listar_lojas %v difere de GET /lojas %v", got, want)
	}
	res, _ = chamarOuRecusa(agOutra.s, "listar_lojas", map[string]any{})
	if got := idsDe(t, res); got[nova] || !mesmosIds(got, idsDaRota(t, outra, "/v1/lojas")) {
		t.Errorf("listar_lojas da outra empresa vazou ou difere da rota dela: %v", got)
	}

	// criar_loja na outra empresa cria só lá (o pedido e o service são da empresa da chave)
	pOutra := pendenteDe(t, agOutra.chama("criar_loja", map[string]any{"nome": "Filial Outra MCP49"}))
	aprovarPedidoMCP(t, outra, pOutra)
	if mesmosIds(idsDaRota(t, outra, "/v1/lojas/gestao"), antes) || !mesmosIds(idsDaRota(t, c, "/v1/lojas/gestao"), depois) {
		t.Error("a loja criada na outra empresa mexeu na lista da primeira")
	}
	// o pedido da outra empresa não se aprova pela primeira (isolamento do pedido)
	if cruzado := c.do("POST", "/v1/aprovacoes-mcp/"+pOutra+"/aprovar", map[string]any{}); cruzado.Status != 404 && cruzado.Status != 403 {
		t.Errorf("aprovar pedido de outra empresa: esperava 404 ou 403, veio %d %s", cruzado.Status, cruzado.Body)
	}
}

// MCP-49: a chave de quem só enxerga uma loja recebe só ela em listar_lojas (a mesma regra da rota), e criar_loja exige config.lojas de
// quem criou a chave: o pedido nem nasce quando a permissão falta.
func TestConfiguracoesMCP49ListarLojasRespeitaLojasDaChave(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP49 Restrita")
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Restrita MCP49"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	restrito := usuarioComLojas(t, h, c, "Restrito MCP49", []string{"config.chaves_api", "cadastros.clientes.ver"}, []string{filial})
	regrasMCP(t, c, true, map[string]string{"sistema": "pedir"})
	ag, _ := novoAgente(t, h, restrito, "Agente restrito MCP49")

	res, recusou := chamarOuRecusa(ag.s, "listar_lojas", map[string]any{})
	if recusou {
		t.Fatalf("listar_lojas: %s", textoMCP(res))
	}
	if got := idsDe(t, res); len(got) != 1 || !got[filial] || !mesmosIds(got, idsDaRota(t, restrito, "/v1/lojas")) {
		t.Errorf("a chave restrita devia ver só a filial %s: %v", filial, got)
	}

	// sem config.lojas a chave não abre pedido: a ferramenta responde o erro de permissão de sempre
	if r := ag.chama("criar_loja", map[string]any{"nome": "Filial Sem Permissao"}); !r.IsError || strings.Contains(textoMCP(r), "aguardando") {
		t.Errorf("sem config.lojas devia recusar sem abrir pedido: %s", textoMCP(r))
	}
}

// MCP-49: listar_permissoes é o catálogo estático de GET /permissoes (chave e nome por módulo), igual para qualquer chave e sem dado de
// pessoa nem de empresa: serve a quem usa sugerir_permissoes_grupo.
func TestConfiguracoesMCP49ListarPermissoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP49 Permissoes")
	leitura := h.sessaoMCPNome(t, c, "Leitura permissões MCP49", "mcp:read")
	res, recusou := chamarOuRecusa(leitura, "listar_permissoes", map[string]any{})
	if recusou {
		t.Fatalf("listar_permissoes: %s", textoMCP(res))
	}
	texto := textoMCP(res)
	for _, chave := range []string{"config.lojas", "vendas.vendas.criar"} {
		if !strings.Contains(texto, chave) {
			t.Errorf("o catálogo devia trazer %s", chave)
		}
	}
	rota := c.do("GET", "/v1/permissoes", nil)
	expect(t, rota, 200)
	var daRota []map[string]any
	rota.JSON(&daRota)
	var viaMCP []map[string]any
	if err := json.Unmarshal([]byte(texto), &viaMCP); err == nil && len(viaMCP) != len(daRota) {
		t.Errorf("módulos pelo MCP %d, pela rota %d", len(viaMCP), len(daRota))
	}
}
