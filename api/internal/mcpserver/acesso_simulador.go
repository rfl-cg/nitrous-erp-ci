package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/acesso"
)

type ExplicarMeuAcessoIn struct {
	Acao string `json:"acao,omitempty" jsonschema:"chave da ação a explicar (ex.: vendas.vendas.excluir). Vazio: lista tudo o que o usuário pode fazer hoje"`
}

// ExplicarMeuAcessoOut traz o que a pessoa pode (sem ação) ou a explicação de uma decisão (com ação).
type ExplicarMeuAcessoOut struct {
	Acesso     *iam.EuAcesso     `json:"acesso,omitempty"`
	Explicacao *iam.EuExplicacao `json:"explicacao,omitempty"`
}

type SimularAcessoIn struct {
	Canal            string   `json:"canal,omitempty" jsonschema:"web ou mcp"`
	App              string   `json:"app,omitempty" jsonschema:"web ou campo"`
	UsuarioID        string   `json:"usuario_id,omitempty" jsonschema:"id (uuid) do usuário avaliado; vazio: usuário hipotético com os grupos de «grupos»"`
	Grupos           []string `json:"grupos,omitempty" maxItems:"50" jsonschema:"ids (uuid) dos grupos adicionais (substitui os do usuário); omita para manter os atuais"`
	RascunhoPolitica bool     `json:"rascunho_politica,omitempty" jsonschema:"aplica o rascunho de política do usuário que conectou o agente"`
	Acao             string   `json:"acao" jsonschema:"chave da ação do catálogo, ex.: vendas.vendas.excluir"`
	IP               string   `json:"ip,omitempty" jsonschema:"endereço de origem a avaliar contra a lista de IPs da pessoa"`
}

// addAcessoSimulador (PERM-29, §22.2): o agente explica o acesso de quem o conectou e, só com config.grupos, simula. Ambas só leem e usam o
// mesmo service e o mesmo motor da API (P8); a simulação não cria aprovação, consumo nem aviso.
func addAcessoSimulador(b *builder, d Deps) {
	b.em(acesso.IANucleo)
	def(b, &mcp.Tool{Name: "explicar_meu_acesso", Description: "Explica o acesso do usuário que conectou o agente (o usuário conectado ou o dono da chave de API): sem «acao», lista o que ele pode fazer hoje e os limites; com «acao», explica por que pode ou não, e qual grupo define a regra. Somente leitura; não exige permissão.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ExplicarMeuAcessoIn) (ExplicarMeuAcessoOut, error) {
			if in.Acao == "" {
				a, err := d.IAM.EuAcesso(ctx)
				return ExplicarMeuAcessoOut{Acesso: &a}, err
			}
			e, err := d.IAM.EuExplicar(ctx, in.Acao)
			return ExplicarMeuAcessoOut{Explicacao: &e}, err
		})
	def(b, &mcp.Tool{Name: "simular_acesso", Description: "Simula se um usuário (ou um usuário hipotético com certos grupos, ou com o rascunho de política) poderia fazer uma ação, e explica o motivo, inclusive horário e IP. Não executa a ação, não cria aprovação nem consome limite. Somente leitura; exige a permissão de administrar grupos de acesso (config.grupos).", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in SimularAcessoIn) (iam.SimuladorResultado, error) {
			su := iam.SimuladorSujeito{RascunhoPolitica: in.RascunhoPolitica}
			u, err := uidPonteiro(in.UsuarioID, "usuario_id")
			if err != nil {
				return iam.SimuladorResultado{}, err
			}
			su.UsuarioID = u
			if in.Grupos != nil {
				if su.Grupos, err = uuidsDe("grupos", in.Grupos); err != nil {
					return iam.SimuladorResultado{}, err
				}
			}
			return d.IAM.Simular(ctx, iam.SimuladorEntrada{Sujeito: su, Acao: in.Acao, Contexto: iam.SimuladorContexto{IP: in.IP, Canal: in.Canal, App: in.App}})
		})
	def(b, &mcp.Tool{Name: "relatorio_piloto_acesso", Description: "Relatório do piloto de permissões (PERM-34): divergências do modo sombra em vendas e clientes por módulo, ação e motivo, por dia, e quantos dias seguidos a empresa está sem divergência inexplicada (meta: 7). Somente leitura; a sombra nunca altera o acesso dos usuários e a ativação depende de aprovação. Exige config.grupos.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in iam.PilotoRelatorioEntrada) (iam.PilotoRelatorio, error) {
			return d.IAM.RelatorioPiloto(ctx, in)
		})
}
