package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/rotas"
)

// CRM-G04: cadências de contato. Leitura e escrita chamam o mesmo service da API. Sem telefone nem endereço do contato; o passo de mensagem
// só mostra se o envio é oferecido (consentimento) e o texto proposto. Nada sai por aqui: quem confirma o envio é o vendedor, na tela.

type ListarCadenciasIn struct {
	Q     string `json:"q,omitempty" jsonschema:"parte do nome da cadência"`
	Ativa string `json:"ativa,omitempty" jsonschema:"sim ou nao (padrão: todas)"`
}

type ListarInscricoesCadenciaIn struct {
	Situacao       string `json:"situacao,omitempty" jsonschema:"ativa (padrão), concluida, parada ou todas"`
	CadenciaID     string `json:"cadencia_id,omitempty" jsonschema:"id (uuid) da cadência"`
	ClienteID      string `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente"`
	ProspeccaoID   string `json:"prospeccao_id,omitempty" jsonschema:"id (uuid) da prospecção"`
	OportunidadeID string `json:"oportunidade_id,omitempty" jsonschema:"id (uuid) da oportunidade"`
	VendedorID     string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor (o vendedor sem rotas.ver vê só as dele)"`
}

type InscreverEmCadenciaIn struct {
	CadenciaID     string `json:"cadencia_id" jsonschema:"id (uuid) da cadência (veja listar_cadencias)"`
	ClienteID      string `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente da carteira. Informe só um destino: cliente, prospecção ou oportunidade"`
	ProspeccaoID   string `json:"prospeccao_id,omitempty" jsonschema:"id (uuid) da prospecção"`
	OportunidadeID string `json:"oportunidade_id,omitempty" jsonschema:"id (uuid) da oportunidade aberta; a cadência para quando ela for ganha ou perdida"`
	VendedorID     string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor (padrão: o dono da chave ou o dono do destino; outro exige rotas.editar)"`
	Inicio         string `json:"inicio,omitempty" jsonschema:"AAAA-MM-DD, o D+0 (padrão: hoje)"`
}

func addCadencias(b *builder, d Deps) {
	b.em(acesso.IACRM)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_cadencias", Description: "Os modelos de cadência de contato (sequências como «cliente novo»: ligar no D+0, WhatsApp no D+2, visita no D+7, pós-venda no D+15), com os passos e quantas inscrições ativas cada um tem. Cada passo vira item da Agenda do vendedor; o passo de mensagem só propõe o envio (nada sai sozinho). Exige rotas.visitar, rotas.ver ou rotas.editar.", Annotations: ro},
		func(ctx context.Context, in ListarCadenciasIn) (rotas.PaginaCadencias, error) {
			return d.Rotas.ListarCadencias(ctx, rotas.FiltroCadencias{Q: in.Q, Ativa: in.Ativa, Page: 1, PerPage: 200})
		})
	def(b, &mcp.Tool{Name: "listar_inscricoes_cadencia", Description: "As inscrições em cadência (cliente, prospecção ou oportunidade), com o passo que falta, o dia dele e, no passo de mensagem, se o envio é oferecido (há consentimento do contato). Sem telefone. O vendedor (rotas.visitar) vê só as dele; rotas.ver vê todas.", Annotations: ro},
		func(ctx context.Context, in ListarInscricoesCadenciaIn) (rotas.PaginaInscricoes, error) {
			return d.Rotas.ListarInscricoes(ctx, rotas.FiltroInscricoes{Situacao: in.Situacao, CadenciaID: in.CadenciaID, ClienteID: in.ClienteID, ProspeccaoID: in.ProspeccaoID,
				OportunidadeID: in.OportunidadeID, VendedorID: in.VendedorID, Page: 1, PerPage: 200})
		})
	def(b, &mcp.Tool{Name: "inscrever_em_cadencia", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}, Description: "Aplica uma cadência a um cliente da carteira, a uma prospecção ou a uma oportunidade aberta: os passos aparecem na Agenda do vendedor nos dias do modelo. Repetir devolve a inscrição ativa que já existe. Não envia mensagem: o passo de WhatsApp só é oferecido com consentimento do contato e só sai quando o vendedor confirma na tela. Exige rotas.visitar (a própria carteira) ou rotas.editar; o agente só pede e a inscrição nasce quando uma pessoa aprova."},
		func(ctx context.Context, in InscreverEmCadenciaIn) (rotas.InscricaoCadencia, error) {
			cad, err := uid(in.CadenciaID, "cadencia_id")
			if err != nil {
				return rotas.InscricaoCadencia{}, err
			}
			e := rotas.InscreverInput{CadenciaID: cad, Inicio: in.Inicio}
			if e.ClienteID, err = uidPonteiro(in.ClienteID, "cliente_id"); err != nil {
				return rotas.InscricaoCadencia{}, err
			}
			if e.ProspeccaoID, err = uidPonteiro(in.ProspeccaoID, "prospeccao_id"); err != nil {
				return rotas.InscricaoCadencia{}, err
			}
			if e.OportunidadeID, err = uidPonteiro(in.OportunidadeID, "oportunidade_id"); err != nil {
				return rotas.InscricaoCadencia{}, err
			}
			if e.VendedorID, err = uidPonteiro(in.VendedorID, "vendedor_id"); err != nil {
				return rotas.InscricaoCadencia{}, err
			}
			return d.Rotas.Inscrever(ctx, e)
		})
}
