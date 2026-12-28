package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/painel"
	"nitrous/api/internal/platform/acesso"
)

type ListarWidgetsPainelOut struct {
	Widgets []painel.PainelWidgetInfo `json:"widgets"`
}

type ConsultarPainelWidget struct {
	Tipo   string            `json:"tipo" jsonschema:"tipo do widget, como em listar_widgets_painel (ex.: kpi_faturamento)"`
	Opcoes map[string]string `json:"opcoes,omitempty" jsonschema:"opções do widget (ex.: topo, metrica, grafico)"`
}

type ConsultarPainelIn struct {
	De       string                  `json:"de,omitempty" jsonschema:"início do período (AAAA-MM-DD); padrão: o mês atual"`
	Ate      string                  `json:"ate,omitempty" jsonschema:"fim do período (AAAA-MM-DD)"`
	Comparar string                  `json:"comparar,omitempty" jsonschema:"nenhum, anterior (mesmos dias antes) ou ano_passado"`
	Lojas    []string                `json:"lojas,omitempty" maxItems:"200" jsonschema:"ids das lojas; vazio: todas as lojas permitidas"`
	Widgets  []ConsultarPainelWidget `json:"widgets" maxItems:"100" jsonschema:"widgets a calcular"`
}

type ConsultarPainelOut struct {
	Resultados map[string]painel.PainelResultado `json:"resultados" jsonschema:"por widget (a chave é o tipo; tipo repetido ganha sufixo _2, _3…)"`
}

func addPainel(b *builder, d Deps) {
	b.em(acesso.IARelatorios)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_widgets_painel", Description: "Lista os widgets do painel (indicadores e gráficos) com formato, opções e a permissão ausente nos que a chave não pode ver.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ListarWidgetsPainelOut, error) {
			l, err := d.Painel.Catalogo(ctx)
			return ListarWidgetsPainelOut{Widgets: l}, err
		})
	def(b, &mcp.Tool{Name: "consultar_painel", Description: "Calcula widgets do painel (faturamento, ticket médio, a receber, fluxo de caixa, produtos que mais vendem, funil…) para um período e lojas, com comparação opcional. Mesmos números da tela do painel e dos relatórios. Custo, lucro e margem só são retornados a quem tem permissão. Widgets de vendas por chave somente de leitura (mcp:read) retornam com status proibido, pois a chave não vê as vendas de todos: use a tela ou uma sessão OAuth.", Annotations: ro},
		func(ctx context.Context, in ConsultarPainelIn) (ConsultarPainelOut, error) {
			pedido := painel.PainelDadosEntrada{De: in.De, Ate: in.Ate, Comparar: in.Comparar, Lojas: in.Lojas}
			vistos := map[string]int{}
			for _, w := range in.Widgets {
				vistos[w.Tipo]++
				uid := w.Tipo
				if n := vistos[w.Tipo]; n > 1 {
					uid = fmt.Sprintf("%s_%d", w.Tipo, n)
				}
				pedido.Widgets = append(pedido.Widgets, painel.PainelWidgetPedido{UID: uid, Tipo: w.Tipo, Opcoes: w.Opcoes})
			}
			r, err := d.Painel.Dados(ctx, pedido)
			return ConsultarPainelOut{Resultados: r}, err
		})
	def(b, &mcp.Tool{Name: "modelos_painel", Description: "Lista os modelos de painel por perfil (dono, gerente, vendedor, financeiro), com os widgets de cada um; os que a chave não pode ver não são incluídos e entram na contagem de ocultos.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (painel.PainelModelos, error) { return d.Painel.Modelos(ctx) })
	def(b, &mcp.Tool{Name: "painel_inicial", Description: "Mostra o que o painel abre para a pessoa dona da chave: o layout padrão dela ou, sem ele, o modelo do perfil.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (painel.PainelInicial, error) { return d.Painel.Inicial(ctx) })
	def(b, &mcp.Tool{Name: "implantacao_painel", Description: "Checklist de implantação da empresa (dados da empresa, lojas, certificado, plano de contas, formas de pagamento, primeiros produtos, clientes e venda): apenas as etapas que o grupo da chave pode executar, quantas estão concluídas e a tela de cada uma.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (painel.PainelImplantacao, error) {
			return d.Painel.Implantacao(ctx)
		})
}

type ConsultarMetasIn struct {
	Mes   string   `json:"mes,omitempty" jsonschema:"mês (AAAA-MM); padrão: o mês atual (mês futuro mostra o atual)"`
	Lojas []string `json:"lojas,omitempty" maxItems:"200" jsonschema:"ids das lojas; vazio: todas as lojas permitidas"`
}

func addMetas(b *builder, d Deps) {
	b.em(acesso.IAVendas)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "consultar_metas", Description: "Progresso das metas de venda do mês: meta, realizado, % da meta, ritmo esperado hoje, valor necessário por dia e (com permissão) a comissão, por empresa, loja e vendedor. Mesmos números do widget Metas do painel. Quem não vê todos os vendedores recebe apenas as próprias linhas. Exige vendas.metas.ver.", Annotations: ro},
		func(ctx context.Context, in ConsultarMetasIn) (painel.PainelMetas, error) {
			return d.Painel.Metas(ctx, painel.MetasEntrada{Mes: in.Mes, Lojas: in.Lojas})
		})
}
