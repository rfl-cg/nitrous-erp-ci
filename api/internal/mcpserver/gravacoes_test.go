package mcpserver

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/itens"
)

// Campo que a ferramenta aceita e a leitura não devolve com esse nome: quem aprova não o vê como «antes». Só o que de fato
// não é dado do registro (ação, segredo, confirmação) ou que a leitura não traz fica aqui.
var foraDaLeitura = map[string][]string{
	"atualizar_venda":                {"codigo_gerente", "offline_conteudo", "offline_id", "recalcular_precos"},                 // segredo, ação e chave só da criação (rascunho de campo)
	"atualizar_orcamento":            {"codigo_gerente", "offline_conteudo", "offline_id", "recalcular_precos"},                 // idem
	"atualizar_lancamento":           {"baixa", "codigo_gerente", "data_pagamento", "orcamento_motivo", "pago", "parcelamento"}, // só na criação, ação ou segredo
	"salvar_conta_fixa":              {"gerar_agora"},                                                                           // ação
	"definir_situacao_venda_cliente": {"codigo_gerente"},                                                                        // segredo
	"salvar_tabela_preco":            {"base", "valor_fixo"},                                                                    // só na criação
	"atualizar_compra":               {"codigo_gerente", "comprovante_xml", "confirmar_fornecedor_em_espera"},                   // segredo, comprovante e confirmação
	"salvar_regra_conciliacao":       {"campos", "idempotency_key"},                                                             // versão no formato antigo e chave só da criação
	"salvar_campanha_marketing":      {"idempotency_key"},                                                                       // chave só da criação
	"definir_metas_vendedor":         {"limpar_valor"},                                                                          // ação
}

// saidaDeclarada: a leitura declara «any» (a resposta muda com os argumentos); confere pelo tipo do caminho usado aqui.
var saidaDeclarada = map[string]reflect.Type{"listar_alternativos_item": reflect.TypeFor[itens.AlternativosItem]()}

// campoNaLeitura são os de todo pedido: identificação e proteção contra edição simultânea, não dado do registro.
var campoNaLeitura = []string{"id", "versao"}

// registroNaSaida acha, no esquema de saída da leitura, o objeto que é o registro (o que tem a chave).
func registroNaSaida(s *jsonschema.Schema, chave string) *jsonschema.Schema {
	if s == nil {
		return nil
	}
	if _, ok := s.Properties[chave]; ok {
		return s
	}
	for _, k := range slices.Sorted(maps.Keys(s.Properties)) {
		if r := registroNaSaida(s.Properties[k], chave); r != nil {
			return r
		}
	}
	return registroNaSaida(s.Items, chave)
}

func (g gravacao) aceitaCampo(campos []aprovacaomcp.CampoAceito, caminho string) bool {
	raiz, resto, tem := strings.Cut(caminho, ".")
	i := slices.IndexFunc(campos, func(c aprovacaomcp.CampoAceito) bool { return c.Nome == raiz })
	return i >= 0 && (!tem || g.aceitaCampo(campos[i].Filhos, resto))
}

// Ferramenta que grava por cima tem a declaração do MCP-68 (ou o motivo de não ter), e a declaração bate com os esquemas:
// a leitura existe, e cada campo aceito aparece nela, é mantido pelo service ou está na lista de fora.
func TestGravacoesDeclaradas(t *testing.T) {
	b := construir(depsComTudo())
	for nome := range b.escritas {
		sobrescreve := slices.ContainsFunc([]string{"atualizar_", "salvar_", "editar_", "definir_"}, func(p string) bool { return strings.HasPrefix(nome, p) })
		_, declarada := gravacoes[nome]
		if motivo, fora := semGravacao[nome]; fora {
			if motivo == "" || declarada {
				t.Errorf("%s: semGravacao pede motivo e não convive com a declaração", nome)
			}
		} else if sobrescreve && !declarada {
			t.Errorf("%s grava por cima e não está em gravacoes nem em semGravacao (gravacoes.go)", nome)
		}
	}
	for nome, g := range gravacoes {
		esc, ok := b.escritas[nome]
		if !ok {
			t.Errorf("%s: declarada em gravacoes e não é uma ferramenta que grava", nome)
			continue
		}
		aceitos := camposDoRegistro(esc.entrada, g.Envelope)
		if len(aceitos) == 0 {
			t.Errorf("%s: envelope %q não existe na entrada", nome, g.Envelope)
			continue
		}
		existe := func(c string) bool {
			raiz, _, _ := strings.Cut(c, ".")
			for _, a := range aceitos {
				if a.Nome == raiz {
					return true
				}
			}
			return false
		}
		for _, c := range g.Mantem {
			if !existe(c) {
				t.Errorf("%s: Mantem cita %q, que a ferramenta não aceita", nome, c)
			}
		}
		for c := range g.Padrao {
			if !existe(c) {
				t.Errorf("%s: Padrao cita %q, que a ferramenta não aceita", nome, c)
			}
		}
		// um nome errado em SeTravado ou Herda não dá erro na tela: só volta o «(vazio)» falso
		for _, c := range g.SeTravado {
			if !g.aceitaCampo(aceitos, c) {
				t.Errorf("%s: SeTravado cita %q, que a ferramenta não aceita", nome, c)
			}
		}
		for c, h := range g.Herda {
			if !g.aceitaCampo(aceitos, c) || !g.aceitaCampo(aceitos, h.Com) {
				t.Errorf("%s: Herda cita %q ou %q, que a ferramenta não aceita", nome, c, h.Com)
			}
		}
		saida, ok := b.saidas[g.ler]
		if !ok {
			t.Errorf("%s: a leitura %s não existe", nome, g.ler)
			continue
		}
		var entrada jsonschema.Schema
		for _, d := range b.defs {
			if d.Tool.Name == g.ler {
				if err := json.Unmarshal(d.Tool.Schema, &entrada); err != nil {
					t.Fatal(err)
				}
			}
		}
		var repassados []string
		for _, a := range g.args {
			destino, origem, tem := strings.Cut(a, "=")
			if !tem {
				origem = destino
			}
			repassados = append(repassados, origem)
			if entrada.Properties[destino] == nil {
				t.Errorf("%s: a leitura %s não tem o argumento %s", nome, g.ler, destino)
			}
		}
		if tipo, ok := saidaDeclarada[g.ler]; ok {
			saida = tipo
		}
		out, err := jsonschema.ForType(saida, schemaOpts)
		if err != nil {
			t.Fatalf("%s: %v", g.ler, err)
		}
		if g.em != "" {
			if out = out.Properties[g.em]; out == nil {
				t.Errorf("%s: %s não devolve a lista %q", nome, g.ler, g.em)
				continue
			}
		}
		reg := out
		if g.chave != "" {
			if reg = registroNaSaida(out, g.chave); reg == nil {
				t.Errorf("%s: %s não devolve registro com %q", nome, g.ler, g.chave)
				continue
			}
		}
		var falta []string
		for _, c := range aceitos {
			chaveDoEstado := c.Nome
			if d, ok := g.De[c.Nome]; ok {
				chaveDoEstado, _, _ = strings.Cut(d, ".")
			}
			if reg.Properties[chaveDoEstado] == nil && !slices.Contains(campoNaLeitura, c.Nome) && !slices.Contains(g.Mantem, c.Nome) &&
				!slices.Contains(foraDaLeitura[nome], c.Nome) && c.Nome != g.de && c.Nome != g.chave && !slices.Contains(repassados, c.Nome) {
				falta = append(falta, c.Nome)
			}
		}
		if len(falta) > 0 {
			t.Errorf("%s: a leitura %s não devolve %v (De, Mantem ou foraDaLeitura)", nome, g.ler, falta)
		}
		for _, c := range foraDaLeitura[nome] {
			if reg.Properties[c] != nil {
				t.Errorf("%s: %q está em foraDaLeitura e a leitura o devolve", nome, c)
			}
		}
	}
}
