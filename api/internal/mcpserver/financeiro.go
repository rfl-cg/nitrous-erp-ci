package mcpserver

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
)

type ListarLancamentosIn struct {
	Busca    string `json:"busca,omitempty" jsonschema:"descrição, nome da pessoa, nº do lançamento ou NF-e"`
	PessoaID string `json:"pessoa_id,omitempty" jsonschema:"id (uuid) do cliente (a receber) ou fornecedor (a pagar)"`
	Status   string `json:"status,omitempty" jsonschema:"em_aberto, parcial, atrasado, confirmado (pago/recebido), cancelado, vencem_hoje ou a_vencer"`
	De       string `json:"de,omitempty" jsonschema:"vencimento inicial AAAA-MM-DD"`
	Ate      string `json:"ate,omitempty" jsonschema:"vencimento final AAAA-MM-DD"`
	Origem   string `json:"origem,omitempty" jsonschema:"venda, compra, manual, transferencia, conta_fixa, devolucao ou devolucao_compra"`
	OrigemID string `json:"origem_id,omitempty" jsonschema:"id (uuid) da venda ou compra: apenas os lançamentos daquele documento (ignora o período se de/ate estiverem vazios)"`
	Pagina   int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	CampoID  string `json:"campo_extra,omitempty" jsonschema:"id do campo extra de lançamento para filtrar (veja listar_campos_extras)"`
	CampoVal string `json:"valor_extra,omitempty" jsonschema:"valor do campo extra (contém)"`
}

type LerCodigoBarrasIn struct {
	Codigo string `json:"codigo" jsonschema:"código de barras (44 dígitos) ou linha digitável (47 ou 48 dígitos), com ou sem pontos e espaços"`
}

type ListarAnexosLancamentoIn struct {
	LancamentoID string `json:"lancamento_id" jsonschema:"id do lançamento a pagar ou a receber"`
}

type AnexosLancamentoOut struct {
	Itens []cadastros.Anexo `json:"itens" jsonschema:"arquivos anexados (nome, tipo, tamanho, data); o conteúdo só pode ser baixado pela tela ou pela API autenticada"`
}

type DocumentoReciboIn struct {
	Tipo   string `json:"tipo" jsonschema:"pagar ou receber"`
	ID     string `json:"id" jsonschema:"id (uuid) da conta a pagar ou a receber"`
	Modelo string `json:"modelo,omitempty" jsonschema:"recibo (padrão, apenas lançamento quitado) ou fatura (apenas conta a receber)"`
}

type EnviarDocumentoLancamentoIn struct {
	Tipo   string `json:"tipo" jsonschema:"pagar ou receber"`
	ID     string `json:"id" jsonschema:"id (uuid) da conta a pagar ou a receber"`
	Modelo string `json:"modelo,omitempty" jsonschema:"recibo (padrão, apenas de lançamento quitado) ou fatura (apenas a receber)"`
	Para   string `json:"para,omitempty" jsonschema:"e-mail do destinatário; vazio: o e-mail do cliente do lançamento"`
}

type EnviosLancamentoIn struct {
	Tipo string `json:"tipo" jsonschema:"pagar ou receber"`
	ID   string `json:"id" jsonschema:"id (uuid) da conta a pagar ou a receber"`
}

type EnviosLancamentoOut struct {
	Itens []financeiro.EnvioLancamento `json:"itens" jsonschema:"envios do mais novo para o mais antigo"`
}

type ListarFaturasCartaoIn struct {
	CartaoID string `json:"cartao_id,omitempty" jsonschema:"apenas as faturas deste cartão"`
	Status   string `json:"status,omitempty" jsonschema:"aberta, fechada ou paga (vazio: todas)"`
	FaturaID string `json:"fatura_id,omitempty" jsonschema:"uma fatura, com os itens"`
}

type ListarFaturasCartaoOut struct {
	Cartoes []financeiro.CartaoEmpresa `json:"cartoes"`
	Faturas []financeiro.FaturaCartao  `json:"faturas"`
}

type ResumoFinanceiroIn struct {
	De  string `json:"de,omitempty" jsonschema:"vencimento inicial AAAA-MM-DD (padrão: início do mês)"`
	Ate string `json:"ate,omitempty" jsonschema:"vencimento final AAAA-MM-DD (padrão: fim do mês)"`
}

type ListarExtratosIn struct {
	ContaID  string `json:"conta_id,omitempty" jsonschema:"id (uuid) da conta bancária"`
	Situacao string `json:"situacao,omitempty" jsonschema:"andamento (há linhas pendentes) ou concluida; vazio: todos"`
	Pagina   int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type ExtratoPendenteIn struct {
	ExtratoID string `json:"extrato_id" jsonschema:"id (uuid) do extrato (de listar_extratos_bancarios)"`
	Situacao  string `json:"situacao,omitempty" jsonschema:"pendente (padrão), conciliada, ignorada ou todas"`
	Busca     string `json:"busca,omitempty" jsonschema:"texto do banco, documento ou valor"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type ListarRegrasConciliacaoIn struct {
	ContaID string `json:"conta_id,omitempty" jsonschema:"apenas as regras aplicáveis a esta conta bancária (inclui as de todas as contas)"`
}

type SalvarRegraConciliacaoIn struct {
	Campos              edicao.Precondicao `json:"campos,omitempty" jsonschema:"objeto com versao: envie o atualizado_em lido no GET para evitar sobrescrever alterações de outra pessoa (409 se mudou). Sem o campo, mantém o comportamento anterior"`
	ID                  string             `json:"id,omitempty" jsonschema:"id (uuid) da regra a alterar (de listar_regras_conciliacao). Vazio: cria uma regra nova (vai para o fim da fila de prioridade)"`
	Nome                string             `json:"nome" jsonschema:"nome da regra, como aparece na lista"`
	ContaID             string             `json:"conta_id,omitempty" jsonschema:"conta bancária da regra. Vazio: todas as contas"`
	Ativa               *bool              `json:"ativa,omitempty" jsonschema:"false pausa a regra (padrão: ativa)"`
	Texto               string             `json:"texto,omitempty" jsonschema:"a descrição do banco contém este texto (sem diferenciar maiúsculas e acentos)"`
	Sentido             string             `json:"sentido,omitempty" jsonschema:"entrada, saida ou ambos (a ação criar exige entrada ou saida)"`
	ValorMin            string             `json:"valor_min,omitempty" jsonschema:"valor mínimo da linha, sem o sinal + ou −, em reais (vírgula também é aceita; no máximo 2 casas)"`
	ValorMax            string             `json:"valor_max,omitempty" jsonschema:"valor máximo da linha, sem o sinal + ou −, em reais (vírgula também é aceita; no máximo 2 casas)"`
	Tolerancia          string             `json:"tolerancia,omitempty" jsonschema:"diferença aceita entre o valor do banco e o saldo do lançamento em aberto (ação baixar), em reais (vírgula também é aceita; no máximo 2 casas)"`
	Acao                string             `json:"acao" jsonschema:"criar (cria o lançamento da linha já baixado: exige plano_conta_id e forma_pagamento_id) ou baixar (baixa o lançamento em aberto de valor igual, dentro da tolerância)"`
	PlanoContaID        string             `json:"plano_conta_id,omitempty" jsonschema:"Obrigatório na ação criar. Conta do último nível, de pagamento (a pagar) ou recebimento (a receber)"`
	CentroCustoID       string             `json:"centro_custo_id,omitempty" jsonschema:"id (uuid) do centro de custo; vazio: nenhum"`
	FormaPagamentoID    string             `json:"forma_pagamento_id,omitempty" jsonschema:"Obrigatório na ação criar. Precisa estar disponível para pagar e receber"`
	PessoaID            string             `json:"pessoa_id,omitempty" jsonschema:"Fornecedor, cliente ou transportadora"`
	DescricaoLancamento string             `json:"descricao_lancamento,omitempty" jsonschema:"descrição do lançamento criado (vazio: o texto do banco)"`
	Automatica          bool               `json:"automatica,omitempty" jsonschema:"aplica automaticamente na importação do extrato (desativada: apenas propõe)"`
	IdempotencyKey      string             `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência na criação (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma regra, sem criar outra"`
}

type ConciliarLoteExtratoIn struct {
	ExtratoID string   `json:"extrato_id" jsonschema:"id (uuid) do extrato (de listar_extratos_bancarios)"`
	LinhaIDs  []string `json:"linha_ids,omitempty" maxItems:"1000" jsonschema:"linhas a aceitar (a proposta de cada uma, vista em extrato_bancario_pendente). Vazio com limite = todas as pendentes dentro do limite"`
	Limite    int      `json:"limite,omitempty" minimum:"1" maximum:"100" jsonschema:"aceita as pendentes com confiança (pontos) igual ou maior que este número, de 1 a 100"`
	Parcial   bool     `json:"parcial,omitempty" jsonschema:"false (padrão): uma falha desfaz o lote inteiro e é relatada. true: concilia as que dão certo"`
	Confirmar bool     `json:"confirmar,omitempty" jsonschema:"false (padrão): apenas simula e exibe o resultado, sem salvar. true: salva o lote (dá baixa nos lançamentos e cria os definidos pelas regras)"`
}

type DesfazerLoteIn struct {
	ExtratoID string `json:"extrato_id" jsonschema:"id (uuid) do extrato importado (listar_extratos_bancarios)"`
	LoteID    string `json:"lote_id" jsonschema:"id (uuid) do lote (devolvido por conciliar_lote_extrato)"`
}

type ConsultarDREIn struct {
	De                   string `json:"de,omitempty" jsonschema:"mês inicial AAAA-MM (padrão: dois meses antes do atual)"`
	Ate                  string `json:"ate,omitempty" jsonschema:"mês final AAAA-MM (padrão: o mês atual)"`
	BuscarPor            string `json:"buscar_por,omitempty" jsonschema:"movimentacao (padrão, pela data da baixa) ou competencia"`
	Situacao             string `json:"situacao,omitempty" jsonschema:"em_aberto, em_atraso ou pago (padrão: todas)"`
	CentroCustoID        string `json:"centro_custo_id,omitempty" jsonschema:"id (uuid) do centro de custo; vazio: todos"`
	CategoriaID          string `json:"categoria_id,omitempty" jsonschema:"apenas uma linha ou grupo da DRE"`
	OcultarTransferencia bool   `json:"ocultar_transferencias,omitempty" jsonschema:"true exclui as transferências entre contas"`
	TodasLojas           bool   `json:"todas_as_lojas,omitempty" jsonschema:"true soma todas as lojas (padrão: a loja atual)"`
}

func (in ConsultarDREIn) filtro() financeiro.FiltroDRE {
	fl := financeiro.FiltroDRE{BuscarPor: in.BuscarPor, De: in.De, Ate: in.Ate, Situacao: in.Situacao, CentroCustoID: in.CentroCustoID, CategoriaID: in.CategoriaID, ExibirTransferencias: !in.OcultarTransferencia}
	if in.TodasLojas {
		fl.LojaID = "todas"
	}
	return fl
}

type LancamentosDREIn struct {
	ConsultarDREIn
	Linha     string `json:"linha,omitempty" jsonschema:"id (uuid) da categoria da linha, como vem em consultar_dre; vazio: o resultado inteiro"`
	Proprias  bool   `json:"proprias,omitempty" jsonschema:"com o id de um grupo: apenas a linha de outras contas vinculadas ao grupo (sintetica)"`
	Fora      bool   `json:"fora,omitempty" jsonschema:"true lista o que está fora da DRE"`
	Mes       string `json:"mes,omitempty" jsonschema:"coluna AAAA-MM; vazio: o total do período"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPagina int    `json:"por_pagina,omitempty" jsonschema:"itens por página (até 500)"`
}

type FluxoCaixaIn struct {
	Relatorio       string `json:"relatorio,omitempty" jsonschema:"saldo, resumo, diario, estatisticas (padrão) ou demonstrativo. Os totais do período vêm em todos."`
	De              string `json:"de,omitempty" jsonschema:"vencimento inicial AAAA-MM-DD (padrão: início do mês)"`
	Ate             string `json:"ate,omitempty" jsonschema:"vencimento final AAAA-MM-DD (padrão: fim do mês)"`
	ContaBancariaID string `json:"conta_bancaria_id,omitempty" jsonschema:"id (uuid) da conta bancária; vazio: todas"`
	CentroCustoID   string `json:"centro_custo_id,omitempty" jsonschema:"id (uuid) do centro de custo; vazio: todos"`
	PlanoContaID    string `json:"plano_conta_id,omitempty" jsonschema:"id (uuid) da conta do plano de contas; vazio: todas"`
	SaldoAnterior   bool   `json:"incluir_saldo_anterior,omitempty" jsonschema:"true soma ao saldo o que as contas tinham antes do período"`
	TodasLojas      bool   `json:"todas_as_lojas,omitempty" jsonschema:"true soma todas as lojas (padrão: a loja atual)"`
}

type GerarPixIn struct {
	LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da conta a receber em aberto: o QR é gerado com o saldo dela"`
	ContaID      string `json:"conta_id,omitempty" jsonschema:"conta bancária que recebe (precisa ter chave Pix). Vazio: a do lançamento ou a primeira da loja com chave"`
}

type CriarLancamentoIn struct {
	Tipo           string                     `json:"tipo" jsonschema:"pagar (conta a pagar) ou receber (conta a receber)"`
	Campos         financeiro.LancamentoInput `json:"campos" jsonschema:"dados do lançamento: use as opções do financeiro (planos de contas, formas e contas bancárias) para pegar os ids"`
	IdempotencyKey string                     `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

type RascunhoLancamentoIn struct {
	Tipo   string                    `json:"tipo" jsonschema:"pagar, receber ou fixa (conta fixa a pagar)"`
	Campos financeiro.RascunhoCampos `json:"campos" jsonschema:"o que a frase do usuário disse, em texto: descrição, valor dito, data dita («ontem», «sexta passada»), nomes de fornecedor, plano, conta, forma e loja"`
}

type BaixarLancamentoIn struct {
	Tipo           string                          `json:"tipo" jsonschema:"pagar ou receber"`
	ID             string                          `json:"id" jsonschema:"id (uuid) da conta a pagar ou a receber"`
	Campos         financeiro.LancamentoBaixaInput `json:"campos" jsonschema:"dados da baixa; sem valor, baixa o saldo todo"`
	IdempotencyKey string                          `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

type DuplicarLancamentoIn struct {
	Tipo   string                             `json:"tipo" jsonschema:"pagar ou receber"`
	ID     string                             `json:"id" jsonschema:"id (uuid) da conta a pagar ou a receber a copiar"`
	Campos financeiro.LancamentoDuplicarInput `json:"campos" jsonschema:"campos alterados na cópia: vencimento (AAAA-MM-DD) e, opcionalmente, a competência. A cópia sai em aberto, sem baixas"`
}

type AjustarLancamentosIn struct {
	Tipo   string                               `json:"tipo" jsonschema:"pagar ou receber"`
	Campos financeiro.LancamentoAjusteLoteInput `json:"campos" jsonschema:"ids (até 500) e o que ajustar: plano_conta_id, centro_custo_id (ou limpar_centro_custo), vencimento, situacao_id"`
}

func addFinanceiro(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	filtro := func(in ListarLancamentosIn) financeiro.FiltroLancamentos {
		return financeiro.FiltroLancamentos{Q: in.Busca, PessoaID: in.PessoaID, Origem: in.Origem, OrigemID: in.OrigemID, Status: in.Status, De: in.De, Ate: in.Ate, Page: in.Pagina, PerPage: 0, CampoExtra: in.CampoID, ValorExtra: in.CampoVal}
	}
	def(b, &mcp.Tool{Name: "listar_contas_a_receber", Description: "Lista as contas a receber da loja (vencimento, cliente, forma, situação e valor), com os cartões de resumo do período: total, vencidos, vencem hoje, a vencer e recebidos. 25 por página, por vencimento.", Annotations: ro},
		func(ctx context.Context, in ListarLancamentosIn) (financeiro.PaginaLancamentos, error) {
			return d.Financeiro.Listar(ctx, financeiro.Receber, filtro(in))
		})
	def(b, &mcp.Tool{Name: "listar_contas_a_pagar", Description: "Lista as contas a pagar da loja (vencimento, fornecedor, forma, situação e valor), com os cartões de resumo do período: total, vencidos, vencem hoje, a vencer e pagos. 25 por página, por vencimento.", Annotations: ro},
		func(ctx context.Context, in ListarLancamentosIn) (financeiro.PaginaLancamentos, error) {
			return d.Financeiro.Listar(ctx, financeiro.Pagar, filtro(in))
		})
	def(b, &mcp.Tool{Name: "ler_codigo_barras_boleto", Description: "Lê o código de barras (44 dígitos) ou a linha digitável (47 de banco, 48 de convênio/arrecadação) de um boleto e confere os dígitos verificadores. Devolve o tipo, o banco (ou segmento), o vencimento e o valor, para preencher uma conta a pagar. Não salva nada.", Annotations: ro},
		func(ctx context.Context, in LerCodigoBarrasIn) (financeiro.CodigoBarrasLido, error) {
			return d.Financeiro.LerCodigoBarras(ctx, financeiro.CodigoBarrasInput{Codigo: in.Codigo})
		})
	if d.Cadastros != nil {
		def(b, &mcp.Tool{Name: "listar_anexos_lancamento", Description: "Lista os anexos (PDF e imagens: comprovantes, boletos, notas) de um lançamento a pagar ou a receber. Exige ver o lado do lançamento (pagar ou receber).", Annotations: ro},
			func(ctx context.Context, in ListarAnexosLancamentoIn) (AnexosLancamentoOut, error) {
				//uid:ok texto próprio: «<campo> inválido.» com ponto final
				id, err := uuid.Parse(in.LancamentoID)
				if err != nil {
					return AnexosLancamentoOut{}, apperr.InvalidMsg("lancamento_id inválido.")
				}
				itens, err := d.Cadastros.ListarAnexos(ctx, "lancamento", id)
				return AnexosLancamentoOut{Itens: itens}, err
			})
	}
	def(b, &mcp.Tool{Name: "documento_recibo", Description: "Dados do recibo (lançamento a pagar ou a receber já quitado: valor, valor por extenso, forma, conta, data e responsável pela baixa) ou da fatura (modelo=fatura, só a receber, com o texto padrão das configurações financeiras). Somente leitura; exige ver o lado do lançamento. O período financeiro fechado não bloqueia.", Annotations: ro},
		func(ctx context.Context, in DocumentoReciboIn) (financeiro.DocumentoLancamento, error) {
			//uid:ok texto próprio: «<campo> inválido.» com ponto final
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return financeiro.DocumentoLancamento{}, apperr.InvalidMsg("id inválido.")
			}
			modelo := in.Modelo
			if modelo == "" {
				modelo = financeiro.DocRecibo
			}
			return d.Financeiro.Documento(ctx, in.Tipo, id, modelo)
		})
	def(b, &mcp.Tool{Name: "enviar_documento_lancamento", Description: "Envia por e-mail ao cliente (ou fornecedor), em PDF, o recibo (lançamento já quitado, a pagar ou a receber) ou a fatura (modelo=fatura, apenas a receber). Destinatário vazio: o e-mail do cadastro. O envio entra no histórico (envios_lancamento). Exige editar o lado do lançamento. Requer escopo mcp:write. Sempre exige aprovação de uma pessoa, mesmo com a classe em «liberar».", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in EnviarDocumentoLancamentoIn) (financeiro.EnvioDocumento, error) {
			//uid:ok texto próprio: «<campo> inválido.» com ponto final
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return financeiro.EnvioDocumento{}, apperr.InvalidMsg("id inválido.")
			}
			modelo := in.Modelo
			if modelo == "" {
				modelo = financeiro.DocRecibo
			}
			return d.Financeiro.EnviarDocumento(ctx, in.Tipo, id, modelo, financeiro.EnvioDocumentoInput{Para: in.Para})
		})
	def(b, &mcp.Tool{Name: "envios_lancamento", Description: "Histórico de envios (e-mail) de um lançamento a pagar ou a receber: data, canal, destinatário (mascarado sem a permissão de editar), documento (recibo, fatura, boleto, pix), estado (enviado, falhou) e o erro. Somente leitura; exige ver o lado do lançamento.", Annotations: ro},
		func(ctx context.Context, in EnviosLancamentoIn) (EnviosLancamentoOut, error) {
			//uid:ok texto próprio: «<campo> inválido.» com ponto final
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return EnviosLancamentoOut{}, apperr.InvalidMsg("id inválido.")
			}
			itens, err := d.Financeiro.Envios(ctx, in.Tipo, id)
			return EnviosLancamentoOut{Itens: itens}, err
		})
	def(b, &mcp.Tool{Name: "listar_faturas_cartao", Description: "Lista as faturas dos cartões de crédito da empresa (aberta, fechada ou paga): cartão, mês, fechamento, vencimento, total e a conta a pagar gerada. Com a fatura em fatura_id, retorna também os itens (compras e estornos, com parcela n/N). Inclui o limite usado e disponível de cada cartão.", Annotations: ro},
		func(ctx context.Context, in ListarFaturasCartaoIn) (ListarFaturasCartaoOut, error) {
			var out ListarFaturasCartaoOut
			var err error
			if out.Cartoes, err = d.Financeiro.ListarCartoes(ctx); err != nil {
				return out, err
			}
			if in.FaturaID != "" {
				id, err := uid(in.FaturaID, "fatura_id")
				if err != nil {
					return out, err
				}
				f, err := d.Financeiro.ObterFatura(ctx, id)
				out.Faturas = []financeiro.FaturaCartao{f}
				return out, err
			}
			l, err := d.Financeiro.ListarFaturas(ctx, in.CartaoID, in.Status)
			out.Faturas = l.Items
			return out, err
		})
	def(b, &mcp.Tool{Name: "resumo_financeiro", Description: "Resumo do período (por vencimento) na loja: o que há a receber e a pagar (total, quitado, em aberto, vencido), o resultado previsto e o saldo de cada conta bancária.", Annotations: ro},
		func(ctx context.Context, in ResumoFinanceiroIn) (financeiro.ResumoFinanceiro, error) {
			return d.Financeiro.Resumo(ctx, in.De, in.Ate)
		})
	def(b, &mcp.Tool{Name: "listar_extratos_bancarios", Description: "Lista os extratos bancários (OFX) importados para conciliação: conta, período, saldo final e quantas linhas estão conciliadas, ignoradas e pendentes. Situação 'andamento' = ainda há linha pendente.", Annotations: ro},
		func(ctx context.Context, in ListarExtratosIn) (financeiro.PaginaExtratos, error) {
			return d.Financeiro.ListarExtratos(ctx, financeiro.FiltroExtratos{ContaID: in.ContaID, Situacao: in.Situacao, Page: in.Pagina, PerPage: 0})
		})
	def(b, &mcp.Tool{Name: "extrato_bancario_pendente", Description: "Mostra as linhas de um extrato bancário ainda pendentes de conciliação (data, valor — positivo: entrada, negativo: saída —, texto do banco), cada uma com a melhor sugestão de lançamento a pagar/receber pelas regras de conciliação da conta (CPF/CNPJ, exata, aproximada ±5 dias, descrição). Cada linha traz também a proposta (regra salva, regra da conta ou tolerância) com a confiança, que conciliar_lote_extrato aceita. A conciliação em si é feita na tela ou por conciliar_lote_extrato. 50 por página.", Annotations: ro},
		func(ctx context.Context, in ExtratoPendenteIn) (financeiro.PaginaExtratoLinhas, error) {
			//uid:ok devolve fmt.Errorf (erro comum, não apperr); trocar mudaria o tipo da resposta (regra 11)
			id, err := uuid.Parse(in.ExtratoID)
			if err != nil {
				return financeiro.PaginaExtratoLinhas{}, fmt.Errorf("extrato_id inválido")
			}
			sit := in.Situacao
			switch sit {
			case "", "pendente":
				sit = "pendente"
			case "todas":
				sit = ""
			}
			return d.Financeiro.ListarLinhasExtrato(ctx, id, financeiro.FiltroExtratoLinhas{Situacao: sit, Q: in.Busca, Page: in.Pagina, PerPage: 50})
		})
	def(b, &mcp.Tool{Name: "listar_regras_conciliacao", Description: "Lista as regras salvas da conciliação bancária (OE-14), na ordem de aplicação: texto da descrição, faixa de valor, sentido, ação (criar lançamento ou baixar em aberto), categoria e se é aplicada automaticamente na importação.", Annotations: ro},
		func(ctx context.Context, in ListarRegrasConciliacaoIn) ([]financeiro.RegraConciliacao, error) {
			return d.Financeiro.ListarRegrasConciliacao(ctx, in.ContaID)
		})
	escritaFin := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "salvar_regra_conciliacao", Description: "Cria (sem id) ou altera (com id) uma regra salva da conciliação bancária. Exige a permissão de baixar; pela chave de API (mcp:write) gera um pedido de aprovação humana, conforme as regras do MCP da empresa. Regras com ação criar precisam de sentido entrada ou saida, categoria e forma de pagamento.", Annotations: escritaFin},
		func(ctx context.Context, in SalvarRegraConciliacaoIn) (financeiro.RegraConciliacao, error) {
			r, err := regraDe(in)
			if err != nil {
				return financeiro.RegraConciliacao{}, err
			}
			if in.ID == "" {
				ctx, err = idempotencia.ComChave(ctx, "mcp:criar-regra-conciliacao", in.IdempotencyKey, r)
				if err != nil {
					return financeiro.RegraConciliacao{}, err
				}
				return d.Financeiro.CriarRegraConciliacao(ctx, r)
			}
			//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return financeiro.RegraConciliacao{}, apperr.Invalid(map[string]string{"id": "Id inválido."})
			}
			if _, err := uidDeRegistro(id); err != nil { // MCP-70
				return financeiro.RegraConciliacao{}, err
			}
			return d.Financeiro.AtualizarRegraConciliacao(ctx, id, r)
		})
	def(b, &mcp.Tool{Name: "conciliar_lote_extrato", Description: "Concilia várias linhas de um extrato bancário de uma vez, numa transação só: aceita a proposta de cada linha (regra salva, regra da conta ou tolerância; consulte as propostas em extrato_bancario_pendente). Por padrão, apenas SIMULA e exibe o resultado previsto, com as recusas (período fechado, lançamento já quitado…); com confirmar=true, salva. Uma falha desfaz o lote inteiro, exceto com parcial=true. Exige a permissão de baixar; pela chave de API (mcp:write) gera um pedido de aprovação humana, conforme as regras do MCP da empresa. Aplicam-se o fechamento do financeiro e o acesso às lojas.", Annotations: escritaFin},
		func(ctx context.Context, in ConciliarLoteExtratoIn) (financeiro.ResultadoLote, error) {
			//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
			ext, err := uuid.Parse(in.ExtratoID)
			if err != nil {
				return financeiro.ResultadoLote{}, apperr.Invalid(map[string]string{"extrato_id": "Id inválido."})
			}
			ids := make([]uuid.UUID, 0, len(in.LinhaIDs))
			for _, s := range in.LinhaIDs {
				//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
				id, err := uuid.Parse(s)
				if err != nil {
					return financeiro.ResultadoLote{}, apperr.Invalid(map[string]string{"linha_ids": "Há um id de linha inválido."})
				}
				ids = append(ids, id)
			}
			return d.Financeiro.ConciliarLote(ctx, ext, financeiro.ConciliarLoteInput{LinhaIDs: ids, Limite: in.Limite, Parcial: in.Parcial, Simular: !in.Confirmar})
		})
	// MCP-61: desfazer o lote estorna baixas e cancela lançamentos: só pela fila de aprovação (exigeAprovacao), como desfazer_linha_extrato; sem a fila a ferramenta não existe.
	if b.aprov != nil {
		def(b, &mcp.Tool{Name: "desfazer_lote_conciliacao", Description: "Desfaz um lote de conciliação inteiro (tudo ou nada): estorna as baixas do lote e cancela os lançamentos que ele criou. Recusa se alguma baixa estiver em período fechado. Exige a permissão de baixar; estorna valores, por isso só é executada após a aprovação de uma pessoa, mesmo com a classe liberada.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}},
			func(ctx context.Context, in DesfazerLoteIn) (financeiro.ResultadoLote, error) {
				if err := soPelaAprovacao(ctx); err != nil {
					return financeiro.ResultadoLote{}, err
				}
				//uid:ok dois ids lidos juntos (err1/err2) com um erro por campo só (lote_id)
				ext, err1 := uuid.Parse(in.ExtratoID)
				lote, err2 := uuid.Parse(in.LoteID) //uid:ok dois ids lidos juntos (err1/err2) com um erro por campo só (lote_id)
				if err1 != nil || err2 != nil {
					return financeiro.ResultadoLote{}, apperr.Invalid(map[string]string{"lote_id": "Id inválido."})
				}
				return d.Financeiro.DesfazerLote(ctx, ext, lote)
			})
	}
	def(b, &mcp.Tool{Name: "consultar_dre", Description: "DRE gerencial por mês (receita bruta, deduções, receita líquida, custos, despesas, lucro operacional, financeiras, outras e lucro/prejuízo). Receita positiva, despesa negativa. Pela data de movimentação (baixa, padrão) ou pela competência.", Annotations: ro},
		func(ctx context.Context, in ConsultarDREIn) (financeiro.DRE, error) {
			return d.Financeiro.DRE(ctx, in.filtro())
		})
	def(b, &mcp.Tool{Name: "consultar_lancamentos_dre", Description: "Os lançamentos por trás de um valor da DRE (linha e mês), com os mesmos filtros de consultar_dre; a soma é a da célula.", Annotations: ro},
		func(ctx context.Context, in LancamentosDREIn) (financeiro.DRELancamentos, error) {
			return d.Financeiro.DRELancamentos(ctx, financeiro.FiltroDRELancamentos{FiltroDRE: in.filtro(), Linha: in.Linha, Proprias: in.Proprias, Fora: in.Fora, Mes: in.Mes, Page: in.Pagina, PerPage: in.PorPagina})
		})
	def(b, &mcp.Tool{Name: "consultar_fluxo_de_caixa", Description: "Fluxo de caixa de um período (por vencimento): recebimentos, pagamentos, o que já foi quitado, saldo e saldo previsto, mais a aba pedida (saldo, resumo, diário, estatísticas por mês e por conta, ou demonstrativo por plano de contas).", Annotations: ro},
		func(ctx context.Context, in FluxoCaixaIn) (financeiro.FluxoCaixa, error) {
			fl := financeiro.FiltroFluxo{Relatorio: in.Relatorio, De: in.De, Ate: in.Ate, ContaBancariaID: in.ContaBancariaID, CentroCustoID: in.CentroCustoID, PlanoContaID: in.PlanoContaID, IncluirSaldoAnterior: in.SaldoAnterior}
			if fl.Relatorio == "" {
				fl.Relatorio = "estatisticas"
			}
			if in.TodasLojas {
				fl.LojaID = "todas"
			}
			return d.Financeiro.Fluxo(ctx, fl)
		})
	def(b, &mcp.Tool{Name: "gerar_pix", Description: "Gera o Pix copia e cola (BR Code estático, da chave Pix de uma conta da empresa) para receber o saldo de uma conta a receber (lancamento_id). Não há confirmação automática: o recebimento é conferido no extrato e baixado depois. Devolve o código copia e cola, o valor, a conta e a chave mascarada.", Annotations: ro},
		func(ctx context.Context, in GerarPixIn) (financeiro.PixCobranca, error) {
			p := financeiro.PixInput{SemHistorico: true} // ferramenta só leitura: não grava histórico
			//uid:ok id opcional: malformado só vira erro se o texto não for vazio, e o erro é por campo
			if id, err := uuid.Parse(in.LancamentoID); err == nil {
				p.LancamentoID = &id
			} else if in.LancamentoID != "" {
				return financeiro.PixCobranca{}, apperr.Invalid(map[string]string{"lancamento_id": "Id inválido."})
			}
			//uid:ok id opcional: malformado só vira erro se o texto não for vazio, e o erro é por campo
			if id, err := uuid.Parse(in.ContaID); err == nil {
				p.ContaID = &id
			} else if in.ContaID != "" {
				return financeiro.PixCobranca{}, apperr.Invalid(map[string]string{"conta_id": "Id inválido."})
			}
			return d.Financeiro.GerarPix(ctx, p)
		})
	def(b, &mcp.Tool{Name: "rascunho_lancamento", Description: "Monta o rascunho de uma conta a pagar, a receber ou fixa a partir da frase do usuário («paguei 350 de luz da loja 2 ontem»): resolve valor, data relativa e os cadastros por nome (fornecedor, plano, conta, forma, loja) e devolve o formulário pré-preenchido com as dúvidas (várias opções) e avisos. Somente leitura: NÃO salva nada (mas exige a permissão de criar a conta, do escopo mcp:write da chave). Para salvar, apresente o rascunho ao usuário e use criar_lancamento apenas após a confirmação.", Annotations: ro},
		func(ctx context.Context, in RascunhoLancamentoIn) (financeiro.RascunhoLancamento, error) {
			return d.Financeiro.ResolverRascunho(ctx, in.Tipo, in.Campos)
		})
	// Escrita do financeiro (P-01b): só chega a executar depois da aprovação de uma pessoa (padrão da empresa).
	def(b, &mcp.Tool{Name: "criar_lancamento", Description: "Cria uma conta a pagar ou a receber (com parcelas, se informadas). Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao).", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in CriarLancamentoIn) (financeiro.Lancamento, error) {
			ctx, err := idempotencia.ComChave(ctx, "mcp:criar-lancamento-"+in.Tipo, in.IdempotencyKey, in.Campos)
			if err != nil {
				return financeiro.Lancamento{}, err
			}
			return d.Financeiro.Criar(ctx, in.Tipo, in.Campos)
		})
	def(b, &mcp.Tool{Name: "baixar_lancamento", Description: "Dá baixa (pagamento ou recebimento) numa conta a pagar ou a receber. Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao).", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in BaixarLancamentoIn) (financeiro.Lancamento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.Lancamento{}, err
			}
			ctx, err = idempotencia.ComChave(ctx, "mcp:baixar-lancamento-"+in.Tipo+"-"+in.ID, in.IdempotencyKey, in.Campos)
			if err != nil {
				return financeiro.Lancamento{}, err
			}
			return d.Financeiro.Baixar(ctx, in.Tipo, id, in.Campos)
		})
	def(b, &mcp.Tool{Name: "duplicar_lancamento", Description: "Copia uma conta a pagar ou a receber (sem baixas, em aberto), com outro vencimento se informado. Não copia lançamento de venda, compra, nota ou transferência. Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao).", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in DuplicarLancamentoIn) (financeiro.Lancamento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.Lancamento{}, err
			}
			return d.Financeiro.Duplicar(ctx, in.Tipo, id, in.Campos)
		})
	def(b, &mcp.Tool{Name: "ajustar_lancamentos_em_massa", Description: "Ajusta vários lançamentos de uma vez: categoria (plano de contas), centro de custo, vencimento e/ou situação. Cada lançamento é verificado individualmente (permissão do lado, período fechado, situação que bloqueia, documento de origem, boleto ativo) e o resultado informa as recusas e os motivos; não altera valores, por isso a alçada de pagamento continua se aplicando na baixa. Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao).", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in AjustarLancamentosIn) (financeiro.LancamentoAjusteResultado, error) {
			return d.Financeiro.AjustarLote(ctx, in.Tipo, in.Campos)
		})
	addBoletos(b, d)
	addOrcamentoDespesas(b, d)
	addAdiantamentos(b, d)
	addCreditoCliente(b, d)
	addCheques(b, d)
	addFinanceiroParidade(b, d) // MCP-55
	addBancosParidade(b, d)     // MCP-59
	addBoletosFila(b, d)        // MCP-61
	addExtratoPessoa(b, d)
}

// regraDe converte a entrada do MCP (ids em texto) na entrada do service.
func regraDe(in SalvarRegraConciliacaoIn) (financeiro.RegraConciliacaoInput, error) {
	f := apperr.Fields{}
	id := func(campo, v string) *uuid.UUID {
		if v == "" {
			return nil
		}
		//uid:ok o id vazio vira nil e o erro entra no acumulador de erros por campo (f.Add), não é retorno direto
		u, err := uuid.Parse(v)
		if err != nil {
			f.Add(campo, "Id inválido.")
			return nil
		}
		return &u
	}
	r := financeiro.RegraConciliacaoInput{Precondicao: in.Campos, Nome: in.Nome, ContaID: id("conta_id", in.ContaID), Ativa: in.Ativa, Texto: in.Texto, Sentido: in.Sentido, ValorMin: in.ValorMin, ValorMax: in.ValorMax,
		Tolerancia: in.Tolerancia, Acao: in.Acao, PlanoContaID: id("plano_conta_id", in.PlanoContaID), CentroCustoID: id("centro_custo_id", in.CentroCustoID),
		FormaPagamentoID: id("forma_pagamento_id", in.FormaPagamentoID), PessoaID: id("pessoa_id", in.PessoaID), DescricaoLancamento: in.DescricaoLancamento, Automatica: in.Automatica}
	return r, f.Err()
}
