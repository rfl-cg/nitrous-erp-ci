package mcpparidade

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/platform/perms"
)

// Prefixos de ferramenta que, pelo nome, só leem. Quem começa assim e não tem ReadOnlyHint grava de verdade e precisa estar
// em leiturasQueGravam, com o motivo.
var prefixosDeLeitura = []string{"buscar_", "ver_", "listar_", "consultar_", "obter_", "opcoes_de_", "ler_", "contar_", "resumo_", "relatorio_", "status_", "sugerir_", "simular_", "calcular_", "previa_", "explicar_", "comparar_", "ranking_"}

var leiturasQueGravam = map[string]string{
	"consultar_cobranca_inter":    "consulta o boleto no banco e baixa o pagamento confirmado",
	"consultar_cobranca_itau":     "consulta o boleto no banco e baixa o pagamento confirmado",
	"consultar_cobranca_c6":       "consulta o boleto no banco e baixa o pagamento confirmado",
	"consultar_cobranca_bb":       "consulta o boleto no banco e baixa o pagamento confirmado",
	"consultar_cobranca_sicoob":   "consulta o boleto no banco e baixa o pagamento confirmado",
	"consultar_cobranca_bradesco": "consulta o boleto no banco e baixa o pagamento confirmado",
	"consultar_cobranca_sicredi":  "consulta o boleto no banco e baixa o pagamento confirmado",
	"consultar_nfe":               "consulta a SEFAZ e atualiza a situação da nota no sistema",
	"consultar_mdfe":              "consulta a SEFAZ e atualiza a situação do manifesto no sistema (confirma autorização e eventos perdidos)",
	"consultar_nfse":              "consulta a Sefin e atualiza a situação da nota no sistema",
	"consultar_compras_sefaz":     "baixa os documentos destinados ao CNPJ e grava as notas de compra",
	"consultar_pix_banco_api":     "consulta o Pix no banco e baixa o recebimento confirmado (MCP-59)",
	"consultar_link_pagamento":    "consulta o pagamento no Mercado Pago e baixa o recebimento confirmado (MCP-59)",
}

// Ferramentas que apagam, desfazem ou cancelam: DestructiveHint tem de ser verdadeiro.
var prefixosDestrutivos = []string{"excluir_", "desfazer_", "estornar_", "cancelar_", "desligar_"}

// destrutivasSemHint: nome destrutivo, mas o efeito é reversível ou só cancela o que ainda não aconteceu.
var destrutivasSemHint = map[string]string{
	"desligar_webhook":         "só pausa; religar é pela tela ou pela API",
	"excluir_alternativo_item": "só desfaz o vínculo entre dois itens; nenhum item é apagado e o vínculo se refaz com salvar_alternativo_item",
	"cancelar_rota_visita":     "só tira a rota da agenda do vendedor (cancelada_em); as visitas já feitas continuam no histórico e a rota não se perde (MCP-40)",
	"excluir_modelo_pedido":    "apaga só o atalho de itens e observações; os pedidos já criados a partir dele não mudam",
}

func temPrefixo(nome string, ps []string) bool {
	for _, p := range ps {
		if strings.HasPrefix(nome, p) {
			return true
		}
	}
	return false
}

func TestFerramentasDescricaoEAnotacoes(t *testing.T) {
	_, tools := montar(t)
	for _, tl := range tools {
		if len(strings.Fields(tl.Description)) < 4 || strings.EqualFold(strings.ReplaceAll(tl.Description, " ", "_"), tl.Name) {
			t.Errorf("%s: a descrição não explica a ferramenta (%q): diga o que faz, o que devolve e o que exige", tl.Name, tl.Description)
		}
		if tl.Annotations == nil {
			t.Errorf("%s: sem Annotations (ReadOnlyHint nas leituras, DestructiveHint nas escritas)", tl.Name)
			continue
		}
		somenteLeitura := tl.Annotations.ReadOnlyHint
		if !somenteLeitura && tl.Annotations.DestructiveHint == nil {
			t.Errorf("%s: grava e não diz se é destrutiva (DestructiveHint explícito)", tl.Name)
		}
		if somenteLeitura && tl.Annotations.DestructiveHint != nil && *tl.Annotations.DestructiveHint {
			t.Errorf("%s: não pode ser leitura e destrutiva", tl.Name)
		}
		if temPrefixo(tl.Name, prefixosDeLeitura) && !somenteLeitura && leiturasQueGravam[tl.Name] == "" {
			t.Errorf("%s: o nome é de leitura mas falta ReadOnlyHint (ou entre em leiturasQueGravam, com o motivo)", tl.Name)
		}
		if temPrefixo(tl.Name, prefixosDestrutivos) && destrutivasSemHint[tl.Name] == "" &&
			(somenteLeitura || tl.Annotations.DestructiveHint == nil || !*tl.Annotations.DestructiveHint) {
			t.Errorf("%s: o nome é de ação destrutiva e falta DestructiveHint=true (ou entre em destrutivasSemHint, com o motivo)", tl.Name)
		}
	}
	for nome := range leiturasQueGravam {
		achou := false
		for _, tl := range tools {
			achou = achou || tl.Name == nome
		}
		if !achou {
			t.Errorf("leiturasQueGravam tem %s, que não existe mais", nome)
		}
	}
}

// A escrita de agentes passa pela aprovação humana (P-01b): toda ferramenta que grava tem classe, risco e título no catálogo
// (escritas.go), e nenhuma entrada do catálogo sobra sem ferramenta. Leitura nunca entra no catálogo.
func TestFerramentasEscritasNoCatalogo(t *testing.T) {
	_, tools := montar(t)
	existe := map[string]bool{}
	classes := map[string]bool{}
	for _, c := range aprovacaomcp.Classes {
		classes[c.Chave] = true
	}
	escritas := 0
	for _, tl := range tools {
		existe[tl.Name] = true
		e, catalogada, isenta := mcpserver.EscritaCatalogada(tl.Name)
		if tl.Annotations != nil && tl.Annotations.ReadOnlyHint {
			if catalogada {
				t.Errorf("%s é leitura (ReadOnlyHint) e está no catálogo de escritas", tl.Name)
			}
			continue
		}
		escritas++
		if isenta {
			continue
		}
		if !catalogada {
			t.Errorf("%s grava e não está em catalogoEscritas (escritas.go): falta classe, risco e título", tl.Name)
			continue
		}
		if !classes[e.Classe] || e.Classe == aprovacaomcp.ClasseLeitura {
			t.Errorf("%s: classe %q inválida para uma escrita", tl.Name, e.Classe)
		}
		if e.Risco != aprovacaomcp.RiscoBaixo && e.Risco != aprovacaomcp.RiscoMedio && e.Risco != aprovacaomcp.RiscoAlto {
			t.Errorf("%s: risco %q inválido", tl.Name, e.Risco)
		}
		if strings.TrimSpace(e.Titulo) == "" {
			t.Errorf("%s: sem título na fila de aprovação", tl.Name)
		}
	}
	t.Logf("ferramentas: %d (leituras %d, escritas %d)", len(tools), len(tools)-escritas, escritas)
}

// Escopos da chave de API: mcp:read só leva permissões de leitura e mcp:write só de escrita; nenhuma permissão some do catálogo.
func TestEscoposDoMCPCoerentes(t *testing.T) {
	conhecidas := map[string]bool{}
	for _, m := range perms.Catalogo {
		for _, p := range m.Itens {
			conhecidas[p.Chave] = true
		}
	}
	// Leituras que não terminam em «.ver».
	leituraSemVer := map[string]bool{"config.eventos": true, "cadastros.privacidade": true} // privacidade só lista pedidos do titular (listar_solicitacoes_titular); relatório e anonimização exigem uma pessoa logada
	leitura := map[string]bool{}
	for _, p := range perms.Escopos["mcp:read"] {
		leitura[p] = true
		if !conhecidas[p] {
			t.Errorf("mcp:read: a permissão %s não existe em perms.Catalogo", p)
		}
		if !strings.HasSuffix(p, ".ver") && !leituraSemVer[p] {
			t.Errorf("mcp:read leva %s, que não parece de leitura (.ver): confira ou acrescente em leituraSemVer", p)
		}
	}
	for _, p := range perms.Escopos["mcp:write"] {
		if !conhecidas[p] {
			t.Errorf("mcp:write: a permissão %s não existe em perms.Catalogo", p)
		}
		if leitura[p] || strings.HasSuffix(p, ".ver") {
			t.Errorf("mcp:write leva %s, que é de leitura: ela pertence ao mcp:read", p)
		}
	}
}

// Documentação dos campos de entrada: cada propriedade da ferramenta MCP, em qualquer profundidade (objetos e itens de
// lista), tem descrição (a que o agente lê): `jsonschema:"..."` no campo ou, na falta, a tag `doc:"..."` (schemaOpts).
// Campo sem descrição reprova; não há lista de exceção.
func TestFerramentasCamposComDoc(t *testing.T) {
	_, tools := montar(t)
	total := 0
	for _, tl := range tools {
		b, _ := json.Marshal(tl.InputSchema)
		var raiz map[string]any
		_ = json.Unmarshal(b, &raiz)
		var campos []string
		total += camposSemDoc(raiz, "", &campos)
		if len(campos) > 0 {
			sort.Strings(campos)
			t.Errorf("%s: campos de entrada sem doc (jsonschema:\"...\"): %s", tl.Name, strings.Join(campos, ", "))
		}
	}
	t.Logf("campos de entrada conferidos (todos os níveis): %d", total)
}

// camposSemDoc anda pelo esquema JSON (propriedades, itens de lista, valores de mapa e anyOf/oneOf/allOf) e acumula o caminho de
// cada propriedade sem description (itens[].desconto). Devolve quantas propriedades conferiu.
func camposSemDoc(s map[string]any, caminho string, falta *[]string) int {
	n := 0
	if props, ok := s["properties"].(map[string]any); ok {
		for nome, v := range props {
			f, _ := v.(map[string]any)
			n++
			c := nome
			if caminho != "" {
				c = caminho + "." + nome
			}
			if d, _ := f["description"].(string); strings.TrimSpace(d) == "" {
				*falta = append(*falta, c)
			}
			n += camposSemDoc(f, c, falta)
		}
	}
	for _, k := range []string{"items", "additionalProperties"} {
		if f, ok := s[k].(map[string]any); ok {
			n += camposSemDoc(f, caminho+"[]", falta)
		}
	}
	for _, k := range []string{"anyOf", "oneOf", "allOf"} {
		if l, ok := s[k].([]any); ok {
			for _, v := range l {
				if f, ok := v.(map[string]any); ok {
					n += camposSemDoc(f, caminho, falta)
				}
			}
		}
	}
	return n
}

// Todo valor de um `enum:"..."` do campo de entrada aparece na descrição que o agente lê (o esquema do MCP não leva o enum).
func TestFerramentasEnumNaDescricao(t *testing.T) {
	montar(t)
	for _, f := range mcpserver.EnumsForaDaDescricao() {
		t.Errorf("enum fora da descrição (acrescente «Valores: ...» em jsonschema:\"...\" ou doc:\"...\"): %s", f)
	}
}
