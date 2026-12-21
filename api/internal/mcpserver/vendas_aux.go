package mcpserver

import (
	"cmp"
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/vendas"
)

type ListarSituacoesPedidoIn struct {
	Etapa string `json:"etapa,omitempty" jsonschema:"orcamento ou venda; vazio = as duas"`
}

type SalvarSituacaoPedidoIn struct {
	edicao.Precondicao
	ID               string      `json:"id,omitempty" jsonschema:"id (uuid) da situação a editar; vazio = criar uma nova. Na edição, o campo não enviado continua como está"`
	Etapa            string      `json:"etapa" jsonschema:"orcamento ou venda (a etapa de uma situação existente não muda)"`
	Nome             string      `json:"nome" jsonschema:"nome da situação (até 40 caracteres)"`
	Cor              string      `json:"cor" jsonschema:"cinza, azul, verde, amarelo, laranja, vermelho ou roxo"`
	Padrao           *bool       `json:"padrao,omitempty" jsonschema:"torna esta a situação sugerida em todo documento novo da etapa (na criação, o padrão é não)"`
	PermiteEdicao    *bool       `json:"permite_edicao,omitempty" jsonschema:"se falso, o documento fica travado nesta situação (na criação, o padrão é editável)"`
	ExibirListagem   *bool       `json:"exibir_listagem,omitempty" jsonschema:"se falso, os documentos nesta situação somem da lista (na criação, o padrão é aparecer)"`
	ExibirLink       *bool       `json:"exibir_link,omitempty" jsonschema:"mostra a situação na página do cliente (na criação, o padrão é mostrar)"`
	LancaEstoque     *bool       `json:"lanca_estoque,omitempty" jsonschema:"só vendas: baixa o estoque ao entrar nesta situação (não muda se a situação já tem pedidos)"`
	LancaFinanceiro  *bool       `json:"lanca_financeiro,omitempty" jsonschema:"só vendas: as parcelas viram contas a receber ao entrar nesta situação"`
	ReservaEstoque   *bool       `json:"reserva_estoque,omitempty" jsonschema:"o documento nesta situação reserva o estoque, nas lojas que ligaram a reserva (não muda se a situação já tem pedidos)"`
	Cancela          *bool       `json:"cancela,omitempty" jsonschema:"marca a situação como de cancelamento: ao entrar nela a venda devolve estoque, cupom e reserva e o documento não pode mais ser assinado (não muda se a situação já tem pedidos)"`
	NotaProduto      string      `json:"nota_produto,omitempty" jsonschema:"só vendas: nao (padrão na criação), gerar ou emitir a nota de produto"`
	NotaServico      string      `json:"nota_servico,omitempty" jsonschema:"só vendas: nao (padrão na criação), gerar ou emitir a nota de serviço"`
	EnviarMensagem   *bool       `json:"enviar_mensagem,omitempty" jsonschema:"envia a mensagem por e-mail ao cliente quando o documento entra nesta situação"`
	MensagemID       *string     `json:"mensagem_id,omitempty" jsonschema:"id (uuid) da mensagem a enviar (listar_mensagens_venda); nenhuma = voltar à mensagem padrão"`
	Assinatura       *bool       `json:"assinatura,omitempty" jsonschema:"oferece aceite eletrônico no link do cliente"`
	SugereVendaID    *string     `json:"sugere_venda_id,omitempty" jsonschema:"só orçamentos: ao entrar aqui, sugere gerar a venda nesta situação de venda (id); nenhuma = não sugerir"`
	GruposBloqueados []uuid.UUID `json:"grupos_bloqueados,omitempty" maxItems:"1000" jsonschema:"ids dos grupos de usuários que não podem trocar a situação de um documento que esteja nela; lista vazia libera todos"`
}

// entradaSituacaoPedido é o que o service grava; atual nil = situação nova (valem os padrões dele).
func entradaSituacaoPedido(in SalvarSituacaoPedidoIn, atual *vendas.SituacaoPedido) (vendas.SituacaoPedidoInput, error) {
	var out vendas.SituacaoPedidoInput
	if atual != nil {
		a := *atual
		out = vendas.SituacaoPedidoInput{Padrao: a.Padrao, PermiteEdicao: &a.PermiteEdicao, ExibirListagem: &a.ExibirListagem,
			ExibirLink: &a.ExibirLink, LancaEstoque: a.LancaEstoque, LancaFinanceiro: a.LancaFinanceiro, NotaProduto: a.NotaProduto,
			NotaServico: a.NotaServico, EnviarMensagem: a.EnviarMensagem, MensagemID: a.MensagemID, Assinatura: a.Assinatura,
			ReservaEstoque: a.ReservaEstoque, SugereVendaID: a.SugereVendaID, GruposBloqueados: a.GruposBloqueados, Cancela: a.Cancela}
		out.Versao = &a.AtualizadoEm
	}
	out.Versao = cmp.Or(in.Versao, out.Versao)
	out.Nome, out.Cor, out.SoSeNaoEmUso = in.Nome, in.Cor, true
	out.PermiteEdicao = cmp.Or(in.PermiteEdicao, out.PermiteEdicao)
	out.ExibirListagem = cmp.Or(in.ExibirListagem, out.ExibirListagem)
	out.ExibirLink = cmp.Or(in.ExibirLink, out.ExibirLink)
	out.NotaProduto = cmp.Or(in.NotaProduto, out.NotaProduto)
	out.NotaServico = cmp.Or(in.NotaServico, out.NotaServico)
	veio(&out.Padrao, in.Padrao)
	veio(&out.LancaEstoque, in.LancaEstoque)
	veio(&out.LancaFinanceiro, in.LancaFinanceiro)
	veio(&out.ReservaEstoque, in.ReservaEstoque)
	veio(&out.Cancela, in.Cancela)
	veio(&out.EnviarMensagem, in.EnviarMensagem)
	veio(&out.Assinatura, in.Assinatura)
	if in.GruposBloqueados != nil {
		out.GruposBloqueados = in.GruposBloqueados
	}
	if err := veioReferencia(&out.MensagemID, in.MensagemID, "mensagem_id"); err != nil {
		return out, err
	}
	return out, veioReferencia(&out.SugereVendaID, in.SugereVendaID, "sugere_venda_id")
}

type ExcluirSituacaoPedidoIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da situação (listar_situacoes_pedido)"`
}

type OrdenarSituacoesPedidoIn struct {
	Etapa   string               `json:"etapa" jsonschema:"orcamento ou venda"`
	IDs     []uuid.UUID          `json:"ids" maxItems:"1000" jsonschema:"ids de todas as situações da etapa, na nova ordem (listar_situacoes_pedido)"`
	Ordens  map[string]int       `json:"ordens,omitempty" jsonschema:"opcional: mapa id -> ordem lida, para recusar se a lista mudou"`
	Versoes map[string]time.Time `json:"versoes,omitempty" jsonschema:"opcional: mapa id -> atualizado_em lido, para recusar se a lista mudou"`
}

type SalvarCanalVendaIn struct {
	edicao.Precondicao
	ID     string `json:"id,omitempty" jsonschema:"id (uuid) do canal a editar; vazio = criar um novo"`
	Nome   string `json:"nome" jsonschema:"nome do canal de venda (até 60 caracteres)"`
	Padrao bool   `json:"padrao,omitempty" jsonschema:"torna este o canal sugerido em toda venda nova"`
}

type SalvarFormaPagamentoIn struct {
	edicao.Precondicao
	ID    string `json:"id,omitempty" jsonschema:"id (uuid) da forma a editar; vazio = criar uma nova"`
	Nome  string `json:"nome" jsonschema:"nome da forma de pagamento (até 60 caracteres)"`
	Tipo  string `json:"tipo" jsonschema:"dinheiro, pix, cartao_credito, cartao_debito, boleto, transferencia, cheque, vale ou outro"`
	Ativo *bool  `json:"ativo,omitempty" jsonschema:"se pode ser escolhida em vendas; vazio = ativa"`
}

type ListarMensagensVendaIn struct {
	Modelo string `json:"modelo,omitempty" jsonschema:"orcamento ou venda; vazio = as duas"`
}

type SalvarMensagemVendaIn struct {
	edicao.Precondicao
	ID         string `json:"id,omitempty" jsonschema:"id (uuid) da mensagem a editar; vazio = criar uma nova"`
	Modelo     string `json:"modelo" jsonschema:"orcamento ou venda"`
	Assunto    string `json:"assunto" jsonschema:"assunto do e-mail (até 80 caracteres)"`
	CorpoEmail string `json:"corpo_email" jsonschema:"texto do e-mail; tags: [nome_cliente], [data], [valor_total], [codigo], [nome_empresa], [situacao], [link], [vendedor]"`
	CorpoSMS   string `json:"corpo_sms,omitempty" jsonschema:"texto do SMS (até 120 caracteres)"`
	Padrao     bool   `json:"padrao,omitempty" jsonschema:"torna esta a mensagem padrão do modelo"`
}

type TextoWhatsappOut struct {
	Texto string `json:"texto"`
}

type SalvarMotivoPerdaIn struct {
	edicao.Precondicao
	ID   string `json:"id,omitempty" jsonschema:"id (uuid) do motivo a editar; vazio = criar um novo"`
	Nome string `json:"nome" jsonschema:"motivo de perda de orçamento (até 60 caracteres)"`
}

type SalvarConfigVendasIn struct {
	edicao.Precondicao
	Config vendas.ConfigVendasEntrada `json:"config" jsonschema:"as configurações de vendas completas (o que obter_config_vendas devolve); a gravação substitui tudo, menos retomar_ativo, retomar_dias_sem_resposta e retomar_antecedencia_dias: se omitidos, mantêm o valor atual"`
}

type SalvarNumeracaoVendasIn struct {
	edicao.Precondicao
	Orcamentos int64 `json:"orcamentos" minimum:"0" jsonschema:"último número de orçamento usado na loja (o próximo é este mais um)"`
	Vendas     int64 `json:"vendas" minimum:"0" jsonschema:"último número de venda usado na loja"`
}

// addVendasAux: opções auxiliares de Vendas (MCP-04): situações de orçamento e de venda (com as automações de estoque, financeiro,
// nota e mensagem), canais de venda, formas de pagamento, mensagens, motivos de perda, configurações e numeração. O mesmo
// vendas.Service das rotas HTTP: permissões, conferência de versão e recusas de exclusão (situação em uso, padrão) são as dele.
func addVendasAux(b *builder, d Deps) {
	b.em(acesso.IAVendas)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	v := d.Vendas

	def(b, &mcp.Tool{Name: "listar_situacoes_pedido", Description: "Lista as situações de orçamento e de venda, na ordem da tela, com o que cada uma automatiza (baixa de estoque, contas a receber, nota, mensagem ao cliente), se cancela a venda (campo cancela), a cor, a padrão, os grupos bloqueados e quantos documentos usam cada uma.", Annotations: ro},
		func(ctx context.Context, in ListarSituacoesPedidoIn) (ItensOut[vendas.SituacaoPedido], error) {
			l, err := v.ListarSituacoes(ctx, in.Etapa)
			return ItensOut[vendas.SituacaoPedido]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_situacao_pedido", Description: "ALTO RISCO, sempre pede aprovação humana: cria (sem id) ou edita uma situação de orçamento ou de venda. Como esses flags valem na hora para os pedidos existentes, em situação que já tem pedidos esta ferramenta recusa mudar lanca_estoque, lanca_financeiro, reserva_estoque, cancela, nota_produto, nota_servico e permite_edicao (mude pela tela ou crie uma situação nova); nome, cor, ordem, mensagem e demais campos podem ser editados. Na edição, o campo não enviado continua como está (envie false para desligar); envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarSituacaoPedidoIn) (vendas.SituacaoPedido, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return vendas.SituacaoPedido{}, err
			}
			atual, err := gravada(id, func() ([]vendas.SituacaoPedido, error) { return v.ListarSituacoes(ctx, in.Etapa) },
				func(s vendas.SituacaoPedido) bool { return s.ID == id })
			if err != nil {
				return vendas.SituacaoPedido{}, err
			}
			entrada, err := entradaSituacaoPedido(in, atual)
			if err != nil {
				return vendas.SituacaoPedido{}, err
			}
			return v.SalvarSituacao(ctx, in.Etapa, id, entrada)
		})
	def(b, &mcp.Tool{Name: "excluir_situacao_pedido", Description: "ALTO RISCO, sempre pede aprovação humana: exclui uma situação de orçamento ou de venda. Recusa a padrão e as que têm documentos (mude a situação deles antes). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in ExcluirSituacaoPedidoIn) (ExcluidoOut, error) {
			return excluirAux(in.ID, func(id uuid.UUID) error { return v.ExcluirSituacao(ctx, id) })
		})
	def(b, &mcp.Tool{Name: "ordenar_situacoes_pedido", Description: "Define a ordem das situações de uma etapa: envie os ids de todas, na nova ordem. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in OrdenarSituacoesPedidoIn) (ItensOut[vendas.SituacaoPedido], error) {
			l, err := v.OrdenarSituacoes(ctx, in.Etapa, in.IDs, edicao.PrecondicaoColecao{Ordens: in.Ordens, Versoes: in.Versoes})
			return ItensOut[vendas.SituacaoPedido]{Itens: l}, err
		})

	def(b, &mcp.Tool{Name: "listar_canais_venda", Description: "Lista os canais de venda da empresa (balcão, internet, telefone…), com o padrão e atualizado_em.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[vendas.CanalVenda], error) {
			l, err := v.ListarCanais(ctx)
			return ItensOut[vendas.CanalVenda]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_canal_venda", Description: "Cria (sem id) ou edita um canal de venda: nome e se é o padrão. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarCanalVendaIn) (vendas.CanalVenda, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return vendas.CanalVenda{}, err
			}
			return v.SalvarCanal(ctx, id, vendas.CanalVendaInput{Precondicao: in.Precondicao, Nome: in.Nome, Padrao: in.Padrao})
		})
	def(b, &mcp.Tool{Name: "excluir_canal_venda", Description: "Exclui um canal de venda (recusa se há orçamentos ou vendas nele). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			return excluirAux(in.ID, func(id uuid.UUID) error { return v.ExcluirCanal(ctx, id) })
		})

	def(b, &mcp.Tool{Name: "listar_formas_pagamento", Description: "Lista as formas de pagamento das vendas (dinheiro, pix, cartão, boleto…), com tipo, ativo e atualizado_em.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[vendas.FormaPagamento], error) {
			l, err := v.ListarFormas(ctx)
			return ItensOut[vendas.FormaPagamento]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_forma_pagamento", Description: "Cria (sem id) ou edita uma forma de pagamento: nome, tipo e ativo. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarFormaPagamentoIn) (vendas.FormaPagamento, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return vendas.FormaPagamento{}, err
			}
			return v.SalvarForma(ctx, id, vendas.FormaPagamentoInput{Precondicao: in.Precondicao, Nome: in.Nome, Tipo: in.Tipo, Ativo: in.Ativo})
		})
	def(b, &mcp.Tool{Name: "excluir_forma_pagamento", Description: "Exclui uma forma de pagamento (recusa se está em parcelas, lançamentos, boletos ou regras de conciliação: desative em vez de excluir). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			return excluirAux(in.ID, func(id uuid.UUID) error { return v.ExcluirForma(ctx, id) })
		})

	def(b, &mcp.Tool{Name: "listar_mensagens_venda", Description: "Lista as mensagens (e-mail e SMS) de orçamento e de venda, com as tags e a padrão de cada modelo.", Annotations: ro},
		func(ctx context.Context, in ListarMensagensVendaIn) (ItensOut[vendas.MensagemVenda], error) {
			l, err := v.ListarMensagens(ctx, in.Modelo)
			return ItensOut[vendas.MensagemVenda]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_mensagem_venda", Description: "Cria (sem id) ou edita uma mensagem de orçamento ou de venda: modelo, assunto, corpo do e-mail, SMS e padrão. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarMensagemVendaIn) (vendas.MensagemVenda, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return vendas.MensagemVenda{}, err
			}
			return v.SalvarMensagem(ctx, id, vendas.MensagemVendaInput{Precondicao: in.Precondicao, Modelo: in.Modelo, Assunto: in.Assunto,
				CorpoEmail: in.CorpoEmail, CorpoSMS: in.CorpoSMS, Padrao: in.Padrao})
		})
	def(b, &mcp.Tool{Name: "excluir_mensagem_venda", Description: "Exclui uma mensagem de venda (recusa a padrão). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			return excluirAux(in.ID, func(id uuid.UUID) error { return v.ExcluirMensagem(ctx, id) })
		})
	def(b, &mcp.Tool{Name: "texto_whatsapp_venda", Description: "Texto fixo do WhatsApp enviado ao cliente quando a situação do pedido manda mensagem (com as tags da mensagem de venda).", Annotations: ro},
		func(_ context.Context, _ struct{}) (TextoWhatsappOut, error) {
			return TextoWhatsappOut{Texto: vendas.TextoWhatsApp()}, nil
		})

	def(b, &mcp.Tool{Name: "listar_motivos_perda", Description: "Lista os motivos de perda de orçamento, com quantos orçamentos usam cada um.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[vendas.MotivoPerda], error) {
			l, err := v.ListarMotivosPerda(ctx)
			return ItensOut[vendas.MotivoPerda]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_motivo_perda", Description: "Cria (sem id) ou edita um motivo de perda de orçamento. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarMotivoPerdaIn) (vendas.MotivoPerda, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return vendas.MotivoPerda{}, err
			}
			return v.SalvarMotivoPerda(ctx, id, vendas.MotivoPerdaInput{Precondicao: in.Precondicao, Nome: in.Nome})
		})
	def(b, &mcp.Tool{Name: "excluir_motivo_perda", Description: "Exclui um motivo de perda (recusa se há orçamentos com ele). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			return excluirAux(in.ID, func(id uuid.UUID) error { return v.ExcluirMotivoPerda(ctx, id) })
		})

	def(b, &mcp.Tool{Name: "obter_config_vendas", Description: "Configurações de orçamentos e vendas: venda sem estoque (a mesma regra de estoque negativo do Estoque), venda sem pagamento, textos padrão, formato e colunas de impressão, validade do orçamento e venda abaixo do custo.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (vendas.ConfigVendas, error) {
			return v.ObterConfig(ctx)
		})
	def(b, &mcp.Tool{Name: "salvar_config_vendas", Description: "Salva as configurações de vendas (substitui tudo: parta do que obter_config_vendas devolve). Envie versao (atualizado_em) para recusar alteração sobre uma configuração que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarConfigVendasIn) (vendas.ConfigVendas, error) {
			return v.SalvarConfig(ctx, in.Config, in.Versao)
		})
	def(b, &mcp.Tool{Name: "obter_numeracao_vendas", Description: "Último número usado de orçamentos e de vendas na loja da chave.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (vendas.NumeracaoVendas, error) {
			return v.ObterNumeracao(ctx)
		})
	def(b, &mcp.Tool{Name: "salvar_numeracao_vendas", Description: "Define o último número usado de orçamentos e de vendas na loja da chave (o próximo é este mais um; não pode andar para trás de um número já usado). Envie versao (atualizado_em) para recusar alteração sobre uma numeração que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarNumeracaoVendasIn) (vendas.NumeracaoVendas, error) {
			return v.SalvarNumeracao(ctx, vendas.NumeracaoVendas{Precondicao: in.Precondicao, Orcamentos: in.Orcamentos, Vendas: in.Vendas})
		})
}
