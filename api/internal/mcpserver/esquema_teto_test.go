package mcpserver

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"nitrous/api/internal/platform/texto"

	"github.com/google/jsonschema-go/jsonschema"
)

// SEG-40: a API HTTP recusa lista e texto acima do teto pelo esquema do Huma; o esquema do MCP também leva os tetos das tags
// (esquemaDe → tetosDasTags). Este teste percorre o esquema de entrada de TODA ferramenta registrada e reprova lista sem
// `maxItems`. Lista nova sem teto quebra aqui: ponha a tag `maxItems` com a constante de platform/texto/limites.go.

// listaSemTetoOk: lista de entrada que continua sem `maxItems`, com o motivo. Vazio hoje; entrada nova precisa justificar.
// A chave é «ferramenta|caminho do campo».
var listaSemTetoOk = map[string]string{}

// percorreListas chama f com o caminho de cada esquema de lista (type array) de s, entrando em objetos, itens e mapas.
func percorreListas(s *jsonschema.Schema, caminho string, visto map[*jsonschema.Schema]bool, f func(caminho string, lista *jsonschema.Schema)) {
	if s == nil || visto[s] {
		return
	}
	visto[s] = true
	defer delete(visto, s)
	if s.Type == "array" || slicesContem(s.Types, "array") {
		f(caminho, s)
	}
	for nome, p := range s.Properties {
		percorreListas(p, caminho+"."+nome, visto, f)
	}
	percorreListas(s.Items, caminho+"[]", visto, f)
	percorreListas(s.AdditionalProperties, caminho+"{}", visto, f)
	for _, alt := range [][]*jsonschema.Schema{s.AnyOf, s.OneOf, s.AllOf} {
		for _, a := range alt {
			percorreListas(a, caminho, visto, f)
		}
	}
}

func slicesContem(ss []string, v string) bool {
	for _, s := range ss {
		if s == v {
			return true
		}
	}
	return false
}

func TestEsquemaDeEntradaTemTetoNasListas(t *testing.T) {
	_, defs := Build(depsComTudo())
	var erros []string
	usadas := map[string]bool{}
	for _, d := range defs {
		in := &jsonschema.Schema{}
		if err := json.Unmarshal(d.Tool.Schema, in); err != nil {
			t.Fatalf("%s: esquema de entrada ilegível: %v", d.Tool.Name, err)
		}
		percorreListas(in, "", map[*jsonschema.Schema]bool{}, func(caminho string, lista *jsonschema.Schema) {
			if lista.MaxItems != nil {
				return
			}
			chave := d.Tool.Name + "|" + strings.TrimPrefix(caminho, ".")
			if _, ok := listaSemTetoOk[chave]; ok {
				usadas[chave] = true
				return
			}
			erros = append(erros, chave+": lista sem maxItems")
		})
	}
	sort.Strings(erros)
	for _, e := range erros {
		t.Error(e)
	}
	for chave := range listaSemTetoOk {
		if !usadas[chave] {
			t.Errorf("listaSemTetoOk tem %s, que não existe mais ou já tem teto", chave)
		}
	}
}

// tetoDasListasDoMCP: o maxItems de cada lista que é própria do MCP (o tipo de entrada mora em mcpserver), com a constante de
// platform/texto/limites.go de onde o número da tag veio. Quem sobe a constante precisa subir a tag (e este teste avisa); quem
// põe lista nova sem constante já cai no TestEsquemaDeEntradaTemTetoNasListas. Chave: «ferramenta|campo».
var tetoDasListasDoMCP = map[string]int{
	"acao_em_massa_cadastros|ids":                  texto.MaxIDsLote,
	"acao_em_massa_produtos|ids":                   texto.MaxIDsLote,
	"agrupar_orcamentos|ids":                       texto.MaxIDsLote,
	"agrupar_vendas|ids":                           texto.MaxIDsLote, // MCP-57
	"anotar_pedido|mencoes":                        texto.MaxDestinatarios,
	"enviar_pedidos|ids":                           texto.MaxIDsLote,
	"excluir_pedidos|ids":                          texto.MaxIDsLote,
	"atribuir_item_agenda|convidados":              texto.MaxDestinatarios,
	"conciliar_lote_extrato|linha_ids":             texto.MaxIDsLote,
	"consultar_metas|lojas":                        texto.MaxLojas,
	"consultar_painel|lojas":                       texto.MaxLojas,
	"consultar_painel|widgets":                     texto.MaxColunas,
	"contar_pacote_contador|loja_ids":              texto.MaxLojas,
	"criar_webhook|eventos":                        texto.MaxOpcoes,
	"definir_regras_venda_funcionario|formas":      texto.MaxOpcoes,
	"definir_regras_venda_funcionario|tabelas":     texto.MaxOpcoes,
	"editar_rota_visita|paradas":                   texto.MaxParadasRota,
	"enviar_cotacao|fornecedores":                  texto.MaxIDsLote,
	"enviar_pedido_whatsapp|modelo_variaveis":      texto.MaxVariaveisModelo,
	"excluir_compras|ids":                          texto.MaxIDsLote,
	"excluir_cotacoes|ids":                         texto.MaxIDsLote,
	"excluir_grades|ids":                           texto.MaxIDsLote,
	"faturar_pedido_canal|pedido_ids":              texto.MaxIDsLote,
	"fechar_comissoes|vendedor_ids":                texto.MaxIDsLote,
	"gerar_etiquetas_canais|pedido_ids":            texto.MaxIDsLote,
	"gerar_notas_em_lote|pedido_ids":               texto.MaxIDsLote,
	"gerar_pacote_contador|loja_ids":               texto.MaxLojas,
	"gerar_relatorio|colunas":                      texto.MaxColunas,
	"importar_xml_nfse|arquivos":                   texto.MaxLinhasFilho,
	"iniciar_migracao_gestaoclick_api|recursos":    texto.MaxOpcoes,
	"lista_separacao_canais|pedido_ids":            texto.MaxIDsLote,
	"montar_rota_visita|cliente_ids":               texto.MaxParadasRota,
	"ordenar_categorias_dre|ids":                   texto.MaxIDsLote,
	"ordenar_situacoes_compra|ids":                 texto.MaxIDsLote,
	"ordenar_situacoes_financeiro|ids":             texto.MaxIDsLote,
	"ordenar_situacoes_pedido|ids":                 texto.MaxIDsLote,
	"previa_migracao_gestaoclick_api|recursos":     texto.MaxOpcoes,
	"previa_publicar_anuncio|atributos":            texto.MaxLinhasFilho,
	"previa_publicar_anuncio|foto_ids":             texto.MaxLinhasFilho,
	"publicar_anuncio_canal|atributos":             texto.MaxLinhasFilho,
	"publicar_anuncio_canal|foto_ids":              texto.MaxLinhasFilho,
	"receber_transferencia|itens":                  texto.MaxIDsLote,
	"registrar_precos_concorrente|linhas":          texto.MaxIDsLote,
	"salvar_campo_extra|opcoes":                    texto.MaxOpcoes,
	"salvar_categoria_dre|conta_ids":               texto.MaxIDsLote,
	"salvar_grade|valores":                         texto.MaxOpcoes,
	"salvar_grupo_produtos|regras_fiscais":         texto.MaxLinhasFilho,
	"salvar_preferencias_notificacao|avisos":       texto.MaxOpcoes,
	"salvar_promocao|alvos":                        texto.MaxLinhasFilho,
	"salvar_promocao|lojas":                        texto.MaxLojas,
	"salvar_relatorio_personalizado|grupos":        texto.MaxIDsLote,
	"salvar_separacao_entrega|itens":               texto.MaxIDsLote,
	"salvar_situacao_compra|grupos_bloqueados":     texto.MaxIDsLote,
	"salvar_situacao_financeiro|grupos_bloqueados": texto.MaxIDsLote,
	"salvar_situacao_pedido|grupos_bloqueados":     texto.MaxIDsLote,
	"salvar_tabela_preco|lojas":                    texto.MaxLojas,
	"simular_acesso|grupos":                        texto.MaxGruposSimulacao,
	"simular_cupom|itens":                          texto.MaxIDsLote,
	"sugerir_ordem_rota_visita|cliente_ids":        texto.MaxParadasRota,
	"vincular_anuncio_canal|variacoes":             texto.MaxIDsLote,
}

func TestTetoDasListasDoMCPIgualAConstante(t *testing.T) {
	_, defs := Build(depsComTudo())
	achadas := map[string]bool{}
	for _, d := range defs {
		in := &jsonschema.Schema{}
		if err := json.Unmarshal(d.Tool.Schema, in); err != nil {
			t.Fatalf("%s: esquema de entrada ilegível: %v", d.Tool.Name, err)
		}
		for nome, p := range in.Properties {
			chave := d.Tool.Name + "|" + nome
			quer, ok := tetoDasListasDoMCP[chave]
			if !ok {
				continue
			}
			achadas[chave] = true
			if p.MaxItems == nil || *p.MaxItems != quer {
				t.Errorf("%s: maxItems da tag deveria ser %d (a constante de platform/texto)", chave, quer)
			}
		}
	}
	for chave := range tetoDasListasDoMCP {
		if !achadas[chave] {
			t.Errorf("tetoDasListasDoMCP tem %s, que não existe mais", chave)
		}
	}
}

// preparaEscrita (a ferramenta que grava passa pela aprovação) refaz o esquema com o argumento justificativa_pedido; os tetos têm
// de continuar nele, e a validação que roda antes de a escrita virar pedido recusa a lista grande e o texto longo.
func TestPreparaEscritaMantemOsTetos(t *testing.T) {
	type entrada struct {
		IDs   []string `json:"ids" maxItems:"2" minItems:"1"`
		Texto string   `json:"texto" minLength:"1" maxLength:"5"`
	}
	in, err := esquemaDe[entrada]()
	if err != nil {
		t.Fatal(err)
	}
	out, err := esquemaDe[struct{}]()
	if err != nil {
		t.Fatal(err)
	}
	entradaPreparada, _, validar, err := preparaEscrita(in, out)
	if err != nil {
		t.Fatal(err)
	}
	if p := entradaPreparada.Properties["ids"]; p.MaxItems == nil || *p.MaxItems != 2 || p.MinItems == nil || *p.MinItems != 1 {
		t.Errorf("ids perdeu maxItems/minItems no esquema de escrita: %+v", p)
	}
	if p := entradaPreparada.Properties["texto"]; p.MaxLength == nil || *p.MaxLength != 5 || p.MinLength == nil || *p.MinLength != 1 {
		t.Errorf("texto perdeu maxLength/minLength no esquema de escrita: %+v", p)
	}
	casos := map[string]bool{
		`{"ids":["a"],"texto":"abc"}`:                                  true,
		`{"ids":["a","b"],"texto":"ábcde","justificativa_pedido":"x"}`: true, // 5 caracteres (runas), não bytes
		`{"ids":["a","b","c"],"texto":"abc"}`:                          false,
		`{"ids":[],"texto":"abc"}`:                                     false,
		`{"ids":["a"],"texto":"abcdef"}`:                               false,
		`{"ids":["a"],"texto":""}`:                                     false,
	}
	for corpo, valido := range casos {
		if err := validar(json.RawMessage(corpo)); (err == nil) != valido {
			t.Errorf("%s: valido=%v, erro=%v", corpo, valido, err)
		}
	}
}
