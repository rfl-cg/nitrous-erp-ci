package mcpserver

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/canais"
	"nitrous/api/internal/concorrentes"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/rotas"
	"nitrous/api/internal/vendas"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SEG-49: a API HTTP recusa número fora de `minimum`/`maximum` pelo esquema do Huma; o esquema do MCP leva a mesma faixa
// (esquemaDe → tetosDasTags → faixaDasTags). Irmão de esquema_teto_test.go.

func semPonteiro(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// campoJSON acha, no tipo (atravessando ponteiro e lista), o campo com este nome no JSON.
func campoJSON(t reflect.Type, nome string) (reflect.StructField, bool) {
	t = semPonteiro(t)
	if t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		t = semPonteiro(t.Elem())
	}
	if t.Kind() != reflect.Struct {
		return reflect.StructField{}, false
	}
	for _, f := range reflect.VisibleFields(t) {
		if n, ok := nomeNoJSON(f); ok && n == nome {
			return f, true
		}
	}
	return reflect.StructField{}, false
}

// Percorre o TIPO de entrada de toda ferramenta (não o esquema gerado) e cobra no esquema cada faixa que a tag declara.
func TestEsquemaDeEntradaTemAsFaixasDasTags(t *testing.T) {
	b := construir(depsComTudo())
	conferidas := 0
	var percorre func(caminho string, ty reflect.Type, s *jsonschema.Schema, visto map[reflect.Type]bool)
	percorre = func(caminho string, ty reflect.Type, s *jsonschema.Schema, visto map[reflect.Type]bool) {
		ty = semPonteiro(ty)
		switch ty.Kind() {
		case reflect.Slice, reflect.Array:
			if s.Items != nil {
				percorre(caminho+"[]", ty.Elem(), s.Items, visto)
			}
		case reflect.Map:
			if s.AdditionalProperties != nil {
				percorre(caminho+"{}", ty.Elem(), s.AdditionalProperties, visto)
			}
		case reflect.Struct:
			if visto[ty] {
				return
			}
			visto[ty] = true
			defer delete(visto, ty)
			for nome, p := range s.Properties {
				f, ok := campoJSON(ty, nome)
				if !ok {
					continue
				}
				onde := caminho + "." + nome
				for _, tag := range []string{"exclusiveMinimum", "exclusiveMaximum", "multipleOf"} {
					if f.Tag.Get(tag) != "" {
						t.Errorf("%s: a tag %s não vai para o esquema do MCP: copie-a em faixaDasTags", onde, tag)
					}
				}
				alvo, tipo := p, semPonteiro(f.Type)
				if (tipo.Kind() == reflect.Slice || tipo.Kind() == reflect.Array) && p.Items != nil {
					alvo, tipo = p.Items, semPonteiro(tipo.Elem())
				}
				if k := tipo.Kind(); k >= reflect.Int && k <= reflect.Float64 {
					if v := f.Tag.Get("minimum"); v != "" {
						conferidas++
						if n, err := strconv.ParseFloat(v, 64); err != nil || alvo.Minimum == nil || *alvo.Minimum < n {
							t.Errorf("%s: falta minimum %s no esquema", onde, v)
						}
					}
					if v := f.Tag.Get("maximum"); v != "" {
						conferidas++
						if n, err := strconv.ParseFloat(v, 64); err != nil || alvo.Maximum == nil || *alvo.Maximum > n {
							t.Errorf("%s: falta maximum %s no esquema", onde, v)
						}
					}
				}
				percorre(onde, f.Type, p, visto)
			}
		}
	}
	for _, d := range b.defs {
		in := &jsonschema.Schema{}
		if err := json.Unmarshal(d.Tool.Schema, in); err != nil {
			t.Fatalf("%s: esquema de entrada ilegível: %v", d.Tool.Name, err)
		}
		percorre(d.Tool.Name, b.entradas[d.Tool.Name], in, map[reflect.Type]bool{})
	}
	if conferidas < 150 {
		t.Errorf("só %d faixas conferidas: o percurso deixou de achar os campos", conferidas)
	}
}

// Os tipos de entrada próprios do MCP repetem a faixa do tipo que a API HTTP recebe: se um lado mudar, o outro muda junto.
func TestFaixaDoMCPIgualAoHTTP(t *testing.T) {
	casos := []struct {
		ferramenta, caminho string
		http                reflect.Type
		campo               string
	}{
		{"salvar_config_contagem_ciclica", "freq_a_dias", reflect.TypeFor[estoque.CiclicaConfigInput](), "FreqADias"},
		{"salvar_config_contagem_ciclica", "freq_b_dias", reflect.TypeFor[estoque.CiclicaConfigInput](), "FreqBDias"},
		{"salvar_config_contagem_ciclica", "freq_c_dias", reflect.TypeFor[estoque.CiclicaConfigInput](), "FreqCDias"},
		{"salvar_config_contagem_ciclica", "divergencia_dias", reflect.TypeFor[estoque.CiclicaConfigInput](), "DivergenciaDias"},
		{"salvar_config_contagem_ciclica", "tamanho_rodada", reflect.TypeFor[estoque.CiclicaConfigInput](), "TamanhoRodada"},
		{"salvar_config_contagem_ciclica", "dia_semana", reflect.TypeFor[estoque.CiclicaConfigInput](), "DiaSemana"},
		{"sugestao_reposicao", "dias_media", reflect.TypeFor[estoque.FiltroReposicao](), "DiasMedia"},
		{"sugestao_reposicao", "dias_seguranca", reflect.TypeFor[estoque.FiltroReposicao](), "DiasSeguranca"},
		{"sugestao_reposicao", "prazo_padrao", reflect.TypeFor[estoque.FiltroReposicao](), "PrazoPadrao"},
		{"gerar_compras_reposicao", "dias_media", reflect.TypeFor[estoque.FiltroReposicao](), "DiasMedia"},
		{"gerar_compras_reposicao", "dias_seguranca", reflect.TypeFor[estoque.FiltroReposicao](), "DiasSeguranca"},
		{"gerar_compras_reposicao", "prazo_padrao", reflect.TypeFor[estoque.FiltroReposicao](), "PrazoPadrao"},
		{"montar_rota_visita", "repetir_semanas", reflect.TypeFor[rotas.RotaVisitaInput](), "RepetirSemanas"},
		{"editar_rota_visita", "km_previsto", reflect.TypeFor[rotas.RotaVisitaEdicao](), "KmPrevisto"},
		{"editar_rota_visita", "min_previsto", reflect.TypeFor[rotas.RotaVisitaEdicao](), "MinPrevisto"},
		{"editar_rota_visita", "paradas.minutos", reflect.TypeFor[rotas.ParadaInput](), "Minutos"},
		{"adiar_item_agenda", "minutos", reflect.TypeFor[agenda.AgendaSonecaInput](), "Minutos"},
		{"alterar_item_agenda", "lembrete_min", reflect.TypeFor[agenda.AgendaLembrete](), "AntesMin"},
		{"criar_compromisso", "lembrete_min", reflect.TypeFor[agenda.AgendaLembrete](), "AntesMin"},
		{"salvar_config_boleto", "dias_protesto", reflect.TypeFor[financeiro.BoletoConfigInput](), "DiasProtesto"},
		{"importar_extrato_inter", "dias", reflect.TypeFor[financeiro.BancoAPIExtratoInput](), "Dias"},
		{"criar_link_pagamento", "expira_horas", reflect.TypeFor[financeiro.MPLinkInput](), "ExpiraHoras"},
		{"emitir_pix_banco_api", "expiracao_segundos", reflect.TypeFor[financeiro.BancoAPIPixInput](), "ExpiraSeg"},
		{"salvar_promocao", "leve_n", reflect.TypeFor[itens.PromocaoInput](), "LeveN"},
		{"salvar_promocao", "pague_m", reflect.TypeFor[itens.PromocaoInput](), "PagueM"},
		{"salvar_promocao", "prioridade", reflect.TypeFor[itens.PromocaoInput](), "Prioridade"},
		{"salvar_regra_preco", "prioridade", reflect.TypeFor[itens.RegraPrecoInput](), "Prioridade"},
		{"salvar_cupom", "limite_usos", reflect.TypeFor[itens.CupomInput](), "LimiteUsos"},
		{"conciliar_lote_extrato", "limite", reflect.TypeFor[financeiro.ConciliarLoteInput](), "Limite"},
		{"registrar_precos_concorrente", "linhas.preco_centavos", reflect.TypeFor[concorrentes.MonitorLinha](), "PrecoCentavos"},
		{"registrar_precos_concorrente", "linhas.qtd", reflect.TypeFor[concorrentes.MonitorLinha](), "Qtd"},
		{"salvar_regras_anuncio_canal", "qtd_fixa", reflect.TypeFor[canais.RegrasAnuncioIn](), "QtdFixa"},
		{"publicar_anuncio_canal", "quantidade", reflect.TypeFor[canais.PublicarAnuncioIn](), "Quantidade"},
		{"salvar_numeracao_estoque", "cotacoes", reflect.TypeFor[estoque.Numeracao](), "Cotacoes"},
		{"salvar_numeracao_estoque", "compras", reflect.TypeFor[estoque.Numeracao](), "Compras"},
		{"salvar_numeracao_estoque", "ajustes", reflect.TypeFor[estoque.Numeracao](), "Ajustes"},
		{"salvar_numeracao_estoque", "transferencias", reflect.TypeFor[estoque.Numeracao](), "Transferencias"},
		{"salvar_numeracao_financeiro", "lancamentos", reflect.TypeFor[financeiro.FinNumeracao](), "Lancamentos"},
		{"salvar_numeracao_vendas", "orcamentos", reflect.TypeFor[vendas.NumeracaoVendas](), "Orcamentos"},
		{"salvar_numeracao_vendas", "vendas", reflect.TypeFor[vendas.NumeracaoVendas](), "Vendas"},
		{"acao_em_massa_produtos", "origem", reflect.TypeFor[itens.AcaoEmMassaItens](), "Origem"},
		{"definir_regras_venda_funcionario", "max_parcelas", reflect.TypeFor[cadastros.RegrasVenda](), "MaxParcelas"},
	}
	b := construir(depsComTudo())
	for _, c := range casos {
		quer, ok := c.http.FieldByName(c.campo)
		if !ok || quer.Tag.Get("minimum")+quer.Tag.Get("maximum") == "" {
			t.Errorf("%s.%s sumiu ou perdeu a faixa", c.http, c.campo)
			continue
		}
		ty := b.entradas[c.ferramenta]
		var f reflect.StructField
		for _, nome := range strings.Split(c.caminho, ".") {
			if ty == nil {
				break
			}
			if f, ok = campoJSON(ty, nome); !ok {
				break
			}
			ty = f.Type
		}
		if !ok {
			t.Errorf("%s|%s não existe", c.ferramenta, c.caminho)
			continue
		}
		for _, tag := range []string{"minimum", "maximum"} {
			if f.Tag.Get(tag) != quer.Tag.Get(tag) {
				t.Errorf("%s|%s: %s %q, a API HTTP tem %q (%s.%s)", c.ferramenta, c.caminho, tag, f.Tag.Get(tag), quer.Tag.Get(tag), c.http, c.campo)
			}
		}
	}
}

type entradaDeFaixa struct {
	N       int      `json:"n" minimum:"1" maximum:"3"`
	Ponteir *int     `json:"ponteiro,omitempty" minimum:"0" maximum:"365"`
	Decimal *float64 `json:"decimal,omitempty" minimum:"-90" maximum:"0.5"`
	Natural uint     `json:"natural,omitempty" minimum:"2"`
	Curto   int32    `json:"curto,omitempty" minimum:"2" maximum:"10"`
	Lista   []int    `json:"lista,omitempty" minimum:"1" maximum:"7"`
	Linhas  []struct {
		Q int `json:"q" minimum:"1"`
	} `json:"linhas,omitempty"`
	Livre int `json:"livre,omitempty"`
}

// A faixa vale para inteiro, decimal, ponteiro, lista e linha de lista, é mais apertada que a do tipo Go e continua no esquema
// que o preparaEscrita refaz; o que está fora é recusado antes de virar pedido.
func TestFaixaDasTagsNoEsquemaDeEscrita(t *testing.T) {
	in, err := esquemaDe[entradaDeFaixa]()
	if err != nil {
		t.Fatal(err)
	}
	out, err := esquemaDe[struct{}]()
	if err != nil {
		t.Fatal(err)
	}
	if p := in.Properties["livre"]; p.Minimum != nil || p.Maximum != nil {
		t.Errorf("campo sem tag ganhou faixa: %+v", p)
	}
	_, _, validar, err := preparaEscrita(in, out)
	if err != nil {
		t.Fatal(err)
	}
	casos := map[string]bool{
		`{"n":1}`: true, `{"n":3}`: true, `{"n":0}`: false, `{"n":4}`: false,
		`{"n":1,"ponteiro":null}`: true, `{"n":1,"ponteiro":0}`: true, `{"n":1,"ponteiro":366}`: false, `{"n":1,"ponteiro":-1}`: false,
		`{"n":1,"decimal":0.5}`: true, `{"n":1,"decimal":0.6}`: false, `{"n":1,"decimal":-90.1}`: false,
		`{"n":1,"natural":2}`: true, `{"n":1,"natural":1}`: false,
		`{"n":1,"curto":10}`: true, `{"n":1,"curto":1}`: false, `{"n":1,"curto":11}`: false,
		`{"n":1,"lista":[1,7]}`: true, `{"n":1,"lista":[8]}`: false,
		`{"n":1,"linhas":[{"q":1}]}`: true, `{"n":1,"linhas":[{"q":0}]}`: false,
	}
	for corpo, valido := range casos {
		if err := validar(json.RawMessage(corpo)); (err == nil) != valido {
			t.Errorf("%s: valido=%v, erro=%v", corpo, valido, err)
		}
	}
}

// O pedido que ficou pendente antes de um limite novo é recusado na aprovação, com a frase em português, sem chegar ao service.
func TestExecutarConfereOsLimitesDoPedidoPendente(t *testing.T) {
	chamadas := 0
	b := &builder{s: mcp.NewServer(&mcp.Implementation{Name: "teste", Version: "0"}, nil), aprov: &aprovacaomcp.Service{}, escritas: map[string]escritaMCP{}}
	def(b, &mcp.Tool{Name: "gravar_teste", Description: "teste"}, func(context.Context, struct {
		N      int `json:"n" maximum:"3"`
		Linhas []struct {
			Q int `json:"q" minimum:"1"`
		} `json:"linhas,omitempty"`
	}) (struct{}, error) {
		chamadas++
		return struct{}{}, nil
	})
	_, err := b.Executar(context.Background(), "gravar_teste", json.RawMessage(`{"n":4}`))
	e, ok := apperr.As(err)
	if !ok || e.Kind != apperr.KindInvalid || !strings.Contains(e.Msg, "limites atuais") || chamadas != 0 {
		t.Fatalf("fora do teto: erro=%v chamadas=%d", err, chamadas)
	}
	// Só o nome do campo: a frase em inglês do validador não chega a quem aprova.
	for corpo, campo := range map[string]string{`{"n":4}`: "«n»", `{"n":1,"linhas":[{"q":0}]}`: "«linhas.q»"} {
		_, err := b.Executar(context.Background(), "gravar_teste", json.RawMessage(corpo))
		if e, ok := apperr.As(err); !ok || !strings.HasSuffix(e.Msg, "Confira o campo "+campo+".") || strings.Contains(e.Msg, "validating") {
			t.Errorf("%s: %v", corpo, err)
		}
	}
	if _, err := b.Executar(context.Background(), "gravar_teste", json.RawMessage(`{"n":3}`)); err != nil || chamadas != 1 {
		t.Fatalf("dentro do teto: erro=%v chamadas=%d", err, chamadas)
	}
}
