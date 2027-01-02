package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/marketing"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
)

// MCP-54: Marketing passa à paridade por operação. As ferramentas daqui chamam o mesmo marketing.Service das rotas HTTP (permissões, loja
// da promoção e conferência de versão são as dele). Tudo que manda e-mail de verdade (enviar_promocao e o e-mail de teste) só passa pela
// fila de aprovação: o agente pede, uma pessoa aprova e só então o service roda. Ficam fora do agente, com o motivo em
// mcpparidade/dominios_test.go: as 9 rotas /publico/* (o token no endereço é a credencial do cliente final) e o envio de imagem (binário).

// PromocaoEmailIDIn é a entrada das ferramentas que agem sobre uma promoção por e-mail já criada.
type PromocaoEmailIDIn struct {
	ID uuid.UUID `json:"id" jsonschema:"id (uuid) da promoção por e-mail (listar_promocoes_email)"`
}

type AtualizarPromocaoEmailIn struct {
	ID uuid.UUID `json:"id" jsonschema:"id (uuid) da promoção por e-mail (listar_promocoes_email)"`
	marketing.SalvarCampanhaMarketing
}

type DuplicarPromocaoEmailIn struct {
	ID             uuid.UUID `json:"id" jsonschema:"id (uuid) da promoção por e-mail a copiar (listar_promocoes_email)"`
	SoQuemNaoAbriu bool      `json:"so_quem_nao_abriu" jsonschema:"true: a cópia é enviada apenas a quem não abriu a promoção original; false: o mesmo público"`
}

type PrevisaoPromocaoEmailIn struct {
	ID           uuid.UUID `json:"id" jsonschema:"id (uuid) da promoção por e-mail (listar_promocoes_email)"`
	AgendadaPara string    `json:"agendada_para,omitempty" jsonschema:"data e hora do envio a simular (RFC 3339, horário de Brasília); vazio: a data agendada da promoção ou agora"`
	Prioritaria  bool      `json:"prioritaria,omitempty" jsonschema:"true: simula o envio com prioridade na fila"`
}

type EnviarTestePromocaoEmailIn struct {
	ID     uuid.UUID `json:"id" jsonschema:"id (uuid) da promoção por e-mail (listar_promocoes_email)"`
	Emails []string  `json:"emails" minItems:"1" maxItems:"5" jsonschema:"endereços que recebem o e-mail de teste (de 1 a 5)"`
}

type ContarPublicoDaPromocaoIn struct {
	ID     uuid.UUID `json:"id" jsonschema:"id (uuid) da promoção por e-mail (listar_promocoes_email)"`
	Pagina int       `json:"pagina,omitempty" jsonschema:"página da amostra de clientes elegíveis (começa em 1)"`
}

type CampanhaMarketingIDIn struct {
	ID uuid.UUID `json:"id" jsonschema:"id (uuid) da campanha de marketing (listar_campanhas_marketing)"`
}

type SalvarCampanhaMarketingIn struct {
	ID *uuid.UUID `json:"id,omitempty" jsonschema:"id (uuid) da campanha de marketing; vazio: cadastrar uma nova"`
	marketing.CampanhaROIInput
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência, só no cadastro (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma campanha, sem cadastrar outra"`
}

type SelecionarCampanhaMarketingIn struct {
	Busca  string `json:"busca,omitempty" jsonschema:"texto da busca"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

// soPelaAprovacao é a trava de quem manda e-mail de verdade: a ferramenta só roda quando uma pessoa aprovou o pedido (o canal «aprovacao»
// é o do serviço de aprovação do MCP, P-01b). Nunca executa direto para o agente, mesmo com a classe em «liberar».
func soPelaAprovacao(ctx context.Context) error {
	if authctx.Atual(ctx).Canal != "aprovacao" {
		return apperr.Forbidden("A ação por agente exige aprovação humana.")
	}
	return nil
}

func addMarketingParidade(b *builder, s *marketing.Service) {
	b.em(acesso.IAMarketing)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}

	// Promoções por e-mail: leituras
	def(b, &mcp.Tool{Name: "ver_promocao_email", Description: "Mostra uma promoção por e-mail pelo id: nome, assunto, blocos do conteúdo, público, situação, data agendada e versão (para editar). O desempenho dos envios é relatorio_promocao. Exige marketing.promocoes.ver, marketing.promocoes.editar ou marketing.promocoes.enviar.", Annotations: ro},
		func(ctx context.Context, in PromocaoEmailIDIn) (marketing.CampanhaMarketing, error) {
			return s.Campanha(ctx, in.ID)
		})
	def(b, &mcp.Tool{Name: "resumo_promocoes_email", Description: "Mostra a cota de envio de promoções por e-mail: quantidade enviada hoje, o limite diário, quantidade na fila, o funil dos envios (público, enviados, entregues, abertos, cliques, descadastros) e a pausa do provedor, se houver. Exige marketing.promocoes.ver, marketing.promocoes.editar ou marketing.promocoes.enviar.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (marketing.ResumoPromocoesMarketing, error) {
			return s.ResumoPromocoes(ctx)
		})
	def(b, &mcp.Tool{Name: "previsao_promocao_email", Description: "Prevê, dia a dia, como os envios de uma promoção por e-mail se distribuem na fila (cota diária e outras promoções), para escolher a data; não grava nem envia nada. Exige marketing.promocoes.ver, marketing.promocoes.editar ou marketing.promocoes.enviar.", Annotations: ro},
		func(ctx context.Context, in PrevisaoPromocaoEmailIn) (ItensOut[marketing.DiaPrevisaoMarketing], error) {
			l, err := s.PrevisaoCampanha(ctx, in.ID, marketing.FiltrosPrevisaoMarketing{AgendadaPara: in.AgendadaPara, Prioritaria: in.Prioritaria})
			return ItensOut[marketing.DiaPrevisaoMarketing]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "contar_publico_da_promocao", Description: "Conta quantos clientes atendem ao público já salvo numa promoção por e-mail (com e-mail, com consentimento, fora do bloqueio, sem duplicados) e devolve uma amostra paginada; não salva nada. Para um público ainda não salvo use contar_publico_promocao. Exige marketing.promocoes.ver ou marketing.promocoes.editar.", Annotations: ro},
		func(ctx context.Context, in ContarPublicoDaPromocaoIn) (marketing.ContagemPublicoMarketing, error) {
			return s.ContarPublicoCampanha(ctx, in.ID, httpapi.ListParams{Page: in.Pagina})
		})

	// Promoções por e-mail: escritas que não mandam nada
	def(b, &mcp.Tool{Name: "atualizar_promocao_email", Annotations: escrita, Description: "Edita uma promoção por e-mail ainda em rascunho, substituindo os dados (nome, assunto, conteúdo, loja e público) e devolve a promoção. Envie a versão lida em ver_promocao_email: se a promoção mudou, a chamada é recusada. Não envia nada: o envio é enviar_promocao. Exige marketing.promocoes.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in AtualizarPromocaoEmailIn) (marketing.CampanhaMarketing, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return marketing.CampanhaMarketing{}, err
			}
			return s.SalvarCampanha(ctx, id, in.SalvarCampanhaMarketing)
		})
	def(b, &mcp.Tool{Name: "duplicar_promocao_email", Annotations: escrita, Description: "Copia uma promoção por e-mail para um novo rascunho (opcionalmente apenas para quem não abriu a original) e devolve o rascunho; não envia nada. Exige marketing.promocoes.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in DuplicarPromocaoEmailIn) (marketing.CampanhaMarketing, error) {
			return s.DuplicarCampanha(ctx, in.ID, marketing.DuplicarCampanhaMarketing{SoQuemNaoAbriu: in.SoQuemNaoAbriu})
		})
	def(b, &mcp.Tool{Name: "excluir_promocao_email", Annotations: destrutiva, Description: "Exclui uma promoção por e-mail que ainda é rascunho e não mudou desde a leitura; promoção já agendada ou enviada não se exclui (use cancelar_promocao_email). Não devolve dados. Exige marketing.promocoes.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in PromocaoEmailIDIn) (struct{}, error) {
			return struct{}{}, s.ExcluirCampanha(ctx, in.ID)
		})

	// Pausar e cancelar param ou desfazem um envio: não mandam nada (risco médio no catálogo, regra da classe).
	for _, a := range []struct{ acao, nome, descricao string }{
		{"pausar", "pausar_promocao_email", "Pausa o envio de uma promoção por e-mail agendada ou em andamento: nenhum novo destinatário recebe até retomar_promocao_email."},
		{"cancelar", "cancelar_promocao_email", "Cancela o envio de uma promoção por e-mail agendada, em andamento ou pausada: o que ainda não foi enviado não será enviado; ação irreversível."},
	} {
		def(b, &mcp.Tool{Name: a.nome, Annotations: destrutiva, Description: a.descricao + " Devolve a promoção com a nova situação; recusa se a situação atual não permite. Exige marketing.promocoes.enviar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
			func(ctx context.Context, in PromocaoEmailIDIn) (marketing.CampanhaMarketing, error) {
				return s.ControlarCampanha(ctx, in.ID, a.acao)
			})
	}

	// Retomar põe os envios que faltam de volta na fila: sai e-mail de verdade (a pausa pode ter sido de uma pessoa, para conter um erro), então
	// só roda depois da aprovação de uma pessoa, como enviar_promocao.
	if b.aprov != nil {
		def(b, &mcp.Tool{Name: "retomar_promocao_email", Annotations: destrutiva, Description: "Retoma o envio de uma promoção por e-mail que estava pausada: os envios pendentes voltam à fila e há envio real de e-mail. O agente apenas solicita e a retomada ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada. Devolve a promoção com a nova situação; recusa se a situação atual não permite. Exige marketing.promocoes.enviar."},
			func(ctx context.Context, in PromocaoEmailIDIn) (marketing.CampanhaMarketing, error) {
				if err := soPelaAprovacao(ctx); err != nil {
					return marketing.CampanhaMarketing{}, err
				}
				return s.ControlarCampanha(ctx, in.ID, "retomar")
			})
	}

	// E-mail de teste: sai e-mail de verdade, então só roda depois da aprovação de uma pessoa (como enviar_promocao).
	if b.aprov != nil {
		def(b, &mcp.Tool{Name: "enviar_teste_promocao_email", Annotations: destrutiva, Description: "Envia efetivamente um e-mail de teste de uma promoção por e-mail para até 5 endereços. Há envio de e-mail: o agente apenas solicita e o envio ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada. Não devolve dados. Exige marketing.promocoes.enviar."},
			func(ctx context.Context, in EnviarTestePromocaoEmailIn) (struct{}, error) {
				if err := soPelaAprovacao(ctx); err != nil {
					return struct{}{}, err
				}
				return struct{}{}, s.EnviarTesteCampanha(ctx, in.ID, marketing.EnviarTesteCampanhaMarketing{Emails: in.Emails})
			})
	}

	// Campanhas de marketing (o cadastro do ROI)
	def(b, &mcp.Tool{Name: "ver_campanha_marketing", Description: "Mostra uma campanha de marketing (a do ROI, não a promoção por e-mail) com o canal, o período, a promoção por e-mail vinculada, os custos e a versão (para editar). Os valores dos custos vinculados a lançamentos só são retornados se o usuário vê o financeiro. Exige marketing.campanhas.ver ou marketing.campanhas.editar.", Annotations: ro},
		func(ctx context.Context, in CampanhaMarketingIDIn) (marketing.CampanhaROIDetalhe, error) {
			return s.CampanhaROI(ctx, in.ID)
		})
	def(b, &mcp.Tool{Name: "selecionar_campanha_marketing", Description: "Lista apenas as campanhas de marketing ativas, para escolher a campanha de um pedido, com busca e paginação. Exige permissão de criar ou editar orçamento ou venda; para o cadastro inteiro use listar_campanhas_marketing.", Annotations: ro},
		func(ctx context.Context, in SelecionarCampanhaMarketingIn) (httpapi.Page[marketing.CampanhaROIResumo], error) {
			return s.CampanhasROI(ctx, marketing.FiltroCampanhasROI{ListParams: httpapi.ListParams{Q: in.Busca, Page: in.Pagina}}, true)
		})
	def(b, &mcp.Tool{Name: "salvar_campanha_marketing", Annotations: escrita, Description: "Cadastra uma campanha de marketing (sem id) ou edita a que já existe (com id e a versão lida em ver_campanha_marketing) e devolve a campanha com os custos; é o que alimenta o relatório consultar_roi. Exige marketing.campanhas.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in SalvarCampanhaMarketingIn) (marketing.CampanhaROIDetalhe, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return marketing.CampanhaROIDetalhe{}, err
			}
			if id == uuid.Nil {
				ctx, err = idempotencia.ComChave(ctx, "mcp:criar-campanha-roi", in.IdempotencyKey, in.CampanhaROIInput)
				if err != nil {
					return marketing.CampanhaROIDetalhe{}, err
				}
			}
			return s.SalvarCampanhaROI(ctx, id, in.CampanhaROIInput)
		})
}
