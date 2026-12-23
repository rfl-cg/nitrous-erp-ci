package assistente

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
)

func ferrTeste(nome, desc string, mod acesso.ModuloIA, acao string) ai.ToolDef {
	acesso.RegistrarIA(acesso.EntradaIA{Tipo: acesso.IATipoFerramenta, Nome: nome, Modulo: mod, Acao: acao})
	return ai.ToolDef{
		Tool: ai.Tool{
			Name:        nome,
			Description: desc,
			Schema:      json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`),
		},
		ReadOnly: true,
		Run:      func(context.Context, json.RawMessage) (any, error) { return map[string]any{"ok": true}, nil },
	}
}

func catalogoSinteticoSobDemanda() []ai.ToolDef {
	var out []ai.ToolDef
	// Ferramentas reais dos módulos principais + volume extra para simular o catálogo completo do ERP.
	out = append(out,
		ferrTeste("buscar_clientes", "Busca clientes por nome, CPF/CNPJ ou cidade.", acesso.IACadastros, "cadastros.clientes.ver"),
		ferrTeste("ver_cliente", "Detalhes de um cliente específico.", acesso.IACadastros, "cadastros.clientes.ver"),
		ferrTeste("buscar_fornecedores", "Busca fornecedores cadastrados.", acesso.IACadastros, "cadastros.fornecedores.ver"),
		ferrTeste("buscar_produtos", "Busca produtos por nome, código, preço e saldo de estoque.", acesso.IAItens, "itens.produtos.ver"),
		ferrTeste("ver_produto", "Detalhes de um produto.", acesso.IAItens, "itens.produtos.ver"),
		ferrTeste("buscar_servicos", "Busca serviços cadastrados.", acesso.IAItens, "itens.servicos.ver"),
		ferrTeste("listar_vendas", "Lista vendas do período com totais.", acesso.IAVendas, "vendas.vendas.ver"),
		ferrTeste("ver_venda", "Detalhes de uma venda.", acesso.IAVendas, "vendas.vendas.ver"),
		ferrTeste("listar_orcamentos", "Lista orçamentos em aberto.", acesso.IAVendas, "vendas.orcamentos.ver"),
		ferrTeste("listar_orcamentos_para_retomar", "Orçamentos parados para retomar.", acesso.IAVendas, "vendas.orcamentos.ver"),
		ferrTeste("relatorio_comissoes", "Consulta o relatório de comissões de vendedores.", acesso.IAVendas, "vendas.comissoes.ver"),
		ferrTeste("listar_contas_a_receber", "Lista contas a receber.", acesso.IAFinanceiro, "financeiro.receber.ver"),
		ferrTeste("listar_contas_a_pagar", "Lista contas a pagar.", acesso.IAFinanceiro, "financeiro.pagar.ver"),
		ferrTeste("resumo_financeiro", "Resumo financeiro do mês e saldos bancários.", acesso.IAFinanceiro, "financeiro.relatorios.ver"),
		ferrTeste("consultar_dre", "Demonstração de resultado do exercício (DRE gerencial).", acesso.IAFinanceiro, "financeiro.relatorios.ver"),
		ferrTeste("consultar_fluxo_de_caixa", "Fluxo de caixa previsto e realizado.", acesso.IAFinanceiro, "financeiro.relatorios.ver"),
		ferrTeste("listar_boletos", "Lista boletos bancários emitidos e pagos.", acesso.IAFinanceiro, "financeiro.boletos.ver"),
		ferrTeste("listar_notas_fiscais", "Lista notas fiscais eletrônicas (NF-e e NFC-e).", acesso.IAFiscal, "fiscal.notas.ver"),
		ferrTeste("ver_nota_fiscal", "Detalhes de uma nota fiscal.", acesso.IAFiscal, "fiscal.notas.ver"),
		ferrTeste("listar_notas_servico", "Lista notas fiscais de serviço (NFS-e).", acesso.IAFiscal, "fiscal.nfse.ver"),
		ferrTeste("listar_notas_compras", "Lista notas fiscais de compras recebidas.", acesso.IAFiscal, "fiscal.compras.ver"),
		ferrTeste("listar_obrigacoes_fiscais", "Obrigações fiscais e entregas do período.", acesso.IAFiscal, "fiscal.notas.ver"),
		ferrTeste("listar_compras", "Lista pedidos de compra.", acesso.IAEstoque, "estoque.compras.ver"),
		ferrTeste("ver_compra", "Detalhes de uma compra.", acesso.IAEstoque, "estoque.compras.ver"),
		ferrTeste("listar_ajustes_estoque", "Lista ajustes de estoque.", acesso.IAEstoque, "estoque.ajustes.ver"),
		ferrTeste("listar_transferencias", "Lista transferências entre lojas.", acesso.IAEstoque, "estoque.transferencias.ver"),
		ferrTeste("sugestao_reposicao", "Sugestão de reposição de estoque baixo.", acesso.IAEstoque, "estoque.movimentacoes.ver"),
		ferrTeste("giro_estoque", "Análise de giro de estoque por produto.", acesso.IAEstoque, "estoque.movimentacoes.ver"),
		ferrTeste("agenda_de_hoje", "Compromissos e tarefas de hoje na agenda.", acesso.IACRM, "agenda.ver"),
		ferrTeste("listar_agenda", "Lista compromissos da agenda.", acesso.IACRM, "agenda.ver"),
		ferrTeste("painel_inicial", "Indicadores do painel inicial.", acesso.IARelatorios, "relatorios.vendas.ver"),
		ferrTeste("listar_lojas", "Lista lojas e filiais da empresa.", acesso.IASistema, "config.lojas"),
		ferrTeste("meu_perfil_ia", "Mostra o perfil de IA da pessoa.", acesso.IANucleo, acesso.AcaoSemPermissao),
	)
	for i := 0; i < 40; i++ {
		out = append(out, ferrTeste(
			fmt.Sprintf("consulta_extra_%02d", i),
			fmt.Sprintf("Consulta auxiliar número %02d para relatórios diversos.", i),
			acesso.IARelatorios,
			"relatorios.vendas.ver",
		))
	}
	return out
}

// IA-V2-01: conjunto núcleo ≤ 15 ferramentas, escolhido pela tela/módulo; busca encontra qualquer ferramenta permitida e nunca uma proibida.
func TestIAFerramentasSobDemanda(t *testing.T) {
	todas := catalogoSinteticoSobDemanda()

	t.Run("nucleo menor ou igual a 15 em qualquer rota e prioriza o modulo da tela", func(t *testing.T) {
		rotas := []struct {
			rota   string
			mod    acesso.ModuloIA
			espera string
		}{
			{"/", "", "painel_inicial"},
			{"/vendas", acesso.IAVendas, "ver_venda"},
			{"/orcamentos/123", acesso.IAVendas, "listar_orcamentos"},
			{"/financeiro/contas-a-pagar", acesso.IAFinanceiro, "consultar_dre"},
			{"/fiscal/nfe", acesso.IAFiscal, "listar_notas_fiscais"},
			{"/estoque/compras-produtos", acesso.IAEstoque, "listar_compras"},
			{"/agenda/tarefas", acesso.IACRM, "agenda_de_hoje"},
			{"/vendas/crm-campo", acesso.IACRM, "agenda_de_hoje"},
			{"/configuracoes/lojas", acesso.IASistema, "listar_lojas"},
		}
		for _, r := range rotas {
			if got := ModuloDaRota(r.rota); got != r.mod {
				t.Errorf("ModuloDaRota(%q) = %q, quero %q", r.rota, got, r.mod)
			}
			nucleo, adiadas := SelecionarNucleo(todas, &IAContexto{Rota: r.rota})
			if len(nucleo) > 15 || len(nucleo) > MaxNucleoFerramentas {
				t.Fatalf("rota %q: núcleo com %d ferramentas (máx 15)", r.rota, len(nucleo))
			}
			if len(nucleo)+len(adiadas) != len(todas) {
				t.Fatalf("rota %q: perdeu ferramenta (%d+%d != %d)", r.rota, len(nucleo), len(adiadas), len(todas))
			}
			if !slices.ContainsFunc(nucleo, func(d ai.ToolDef) bool { return d.Name == r.espera }) {
				t.Errorf("rota %q: esperava %q no núcleo", r.rota, r.espera)
			}
		}
	})

	t.Run("busca encontra qualquer ferramenta permitida por nome, assunto sem acento ou modulo", func(t *testing.T) {
		for _, alvo := range todas {
			achou := BuscarNoCatalogo(todas, alvo.Name, "", 5)
			if len(achou) == 0 || achou[0].Name != alvo.Name {
				t.Fatalf("busca pelo nome exato %q falhou: %v", alvo.Name, achou)
			}
		}
		// acento, plural e descrição em pt-BR
		casos := []struct {
			consulta, modulo, espera string
		}{
			{"comissões de vendedores", "", "relatorio_comissoes"},
			{"comissao", "vendas", "relatorio_comissoes"},
			{"notas fiscais de serviço", "", "listar_notas_servico"},
			{"boletos bancarios", "financeiro", "listar_boletos"},
			{"giro de estoque", "Estoque e compras", "giro_estoque"},
			{"", "fiscal", "listar_notas_fiscais"},
		}
		for _, c := range casos {
			achou := BuscarNoCatalogo(todas, c.consulta, c.modulo, maxResultadosBusca)
			if !slices.ContainsFunc(achou, func(d ai.ToolDef) bool { return d.Name == c.espera }) {
				t.Errorf("busca(%q, %q) não achou %q", c.consulta, c.modulo, c.espera)
			}
		}
	})

	t.Run("nunca encontra nem devolve ferramenta proibida por permissao", func(t *testing.T) {
		// Usuário com permissão só em vendas (sem fiscal nem financeiro).
		ctx := authctx.With(context.Background(), authctx.Principal{
			Perms: []string{"ia.usar", "vendas.vendas.ver", "vendas.orcamentos.ver", "vendas.comissoes.ver"},
		})
		permitidas := filtrarLeituraPermitida(ctx, todas, true)
		for _, d := range permitidas {
			if d.Name == "listar_contas_a_pagar" || d.Name == "listar_notas_fiscais" {
				t.Fatalf("ferramenta proibida vazou para o conjunto permitido: %s", d.Name)
			}
		}
		tools, _ := PrepararFerramentasSobDemanda(permitidas, &IAContexto{Rota: "/fiscal/nfe"}, ai.ProvedorDeepSeek)
		for _, d := range tools {
			if d.Name == "listar_notas_fiscais" || d.Name == "listar_contas_a_pagar" {
				t.Fatalf("ferramenta proibida entrou no núcleo: %s", d.Name)
			}
		}
		// Busca direta pelo nome exato ou pelo módulo proibido: nunca retorna nada proibido.
		busca := NovaFerramentaBusca(permitidas)
		for _, args := range []string{`{"consulta":"listar_notas_fiscais"}`, `{"consulta":"contas a pagar"}`, `{"modulo":"fiscal"}`, `{}`} {
			out, err := busca.Run(ctx, json.RawMessage(args))
			if err != nil {
				t.Fatal(err)
			}
			rd, ok := out.(ai.ResultadoDescoberta)
			if !ok {
				t.Fatalf("esperava ResultadoDescoberta, veio %T", out)
			}
			raw, _ := json.Marshal(rd.Saida)
			for _, proibida := range []string{"listar_notas_fiscais", "listar_contas_a_pagar", `"fiscal"`, `"financeiro"`} {
				if strings.Contains(string(raw), proibida) {
					t.Fatalf("busca(%s) vazou dado proibido (%s): %s", args, proibida, raw)
				}
			}
			for _, f := range rd.Ferramentas {
				if f.Name == "listar_notas_fiscais" || f.Name == "listar_contas_a_pagar" {
					t.Fatalf("busca(%s) ativou ferramenta proibida: %s", args, f.Name)
				}
			}
		}
		// Mas encontra a permitida de vendas!
		out, err := busca.Run(ctx, json.RawMessage(`{"consulta":"comissao"}`))
		if err != nil {
			t.Fatal(err)
		}
		rd := out.(ai.ResultadoDescoberta)
		if !slices.ContainsFunc(rd.Ferramentas, func(d ai.ToolDef) bool { return d.Name == "relatorio_comissoes" }) {
			t.Fatalf("deveria encontrar ferramenta permitida relatorio_comissoes: %+v", rd.Saida)
		}
	})

	t.Run("Anthropic marca DeferLoading nas adiadas e DeepSeek usa buscar_ferramentas", func(t *testing.T) {
		anth, buscaAnth := PrepararFerramentasSobDemanda(todas, &IAContexto{Rota: "/vendas"}, ai.ProvedorAnthropic)
		if buscaAnth {
			t.Fatal("Anthropic usa busca nativa, não buscar_ferramentas local")
		}
		naoAdiadas, adiadas := 0, 0
		for _, d := range anth {
			if d.DeferLoading {
				adiadas++
			} else {
				naoAdiadas++
			}
		}
		if naoAdiadas == 0 || naoAdiadas > 15 || adiadas == 0 || naoAdiadas+adiadas != len(todas) {
			t.Fatalf("Anthropic: naoAdiadas=%d adiadas=%d total=%d", naoAdiadas, adiadas, len(todas))
		}

		deep, buscaDeep := PrepararFerramentasSobDemanda(todas, &IAContexto{Rota: "/vendas"}, ai.ProvedorDeepSeek)
		if !buscaDeep {
			t.Fatal("DeepSeek deveria usar buscar_ferramentas local")
		}
		if len(deep) > 15 {
			t.Fatalf("DeepSeek mandou %d ferramentas de início (máx 15)", len(deep))
		}
		if !slices.ContainsFunc(deep, func(d ai.ToolDef) bool { return d.Name == NomeBuscaFerramentas }) {
			t.Fatal("faltou buscar_ferramentas na DeepSeek")
		}

		// EstimarEntrada reduz drasticamente tanto na DeepSeek quanto na Anthropic (defer_loading).
		toTools := func(ds []ai.ToolDef) []ai.Tool {
			ts := make([]ai.Tool, len(ds))
			for i, d := range ds {
				ts[i] = d.Tool
			}
			return ts
		}
		antes := EstimarEntrada(ai.Request{System: sistema, Tools: toTools(todas)})
		depoisDeep := EstimarEntrada(ai.Request{System: sistema + InstrucaoSobDemanda, Tools: toTools(deep)})
		depoisAnth := EstimarEntrada(ai.Request{System: sistema, Tools: toTools(anth)})
		if depoisDeep >= antes/2 || depoisAnth >= antes/2 {
			t.Fatalf("esperava redução >50%% na entrada estimada: antes=%d deep=%d anth=%d", antes, depoisDeep, depoisAnth)
		}
	})
}
