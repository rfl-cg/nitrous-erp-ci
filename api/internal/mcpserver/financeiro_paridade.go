package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
)

// MCP-55: Financeiro (contas e relatórios) passa à paridade por operação. As ferramentas daqui chamam o mesmo financeiro.Service das rotas HTTP
// (permissões do lado pagar/receber, período fechado, loja e conferência de versão são as dele). O Pix da cobrança manda e-mail de verdade ao
// cliente, então só passa pela fila de aprovação (soPelaAprovacao), como enviar_documento_lancamento. Ficam fora do agente, com o motivo em
// mcpparidade/dominios_test.go, as seis operações de importação de planilha (arquivo com mapeamento de colunas feito na tela) e a exclusão do cheque
// (financeiro.cheques.excluir fica fora do escopo mcp:write: o ato é de uma pessoa).

type LancamentoPorIDIn struct {
	Tipo string `json:"tipo" jsonschema:"pagar (conta a pagar) ou receber (conta a receber)"`
	ID   string `json:"id" jsonschema:"id (uuid) da conta a pagar ou a receber (listar_contas_a_pagar ou listar_contas_a_receber)"`
}

type AtualizarLancamentoIn struct {
	Tipo   string                     `json:"tipo" jsonschema:"pagar (conta a pagar) ou receber (conta a receber)"`
	ID     string                     `json:"id" jsonschema:"id (uuid) da conta a pagar ou a receber (listar_contas_a_pagar ou listar_contas_a_receber)"`
	Campos financeiro.LancamentoInput `json:"campos" jsonschema:"dados completos do lançamento (substitui os atuais): parta do que ver_lancamento devolveu e use as opções do financeiro para os ids; envie a versão lida"`
}

type CancelarConfirmacaoLancamentoIn struct {
	Tipo    string `json:"tipo" jsonschema:"pagar ou receber"`
	ID      string `json:"id" jsonschema:"id (uuid) da conta a pagar ou a receber"`
	BaixaID string `json:"baixa_id,omitempty" jsonschema:"id (uuid) da baixa a estornar (ver_lancamento lista as baixas); vazio: todas as baixas ativas"`
}

type ExcluirLancamentosIn struct {
	Tipo string      `json:"tipo" jsonschema:"pagar ou receber"`
	IDs  []uuid.UUID `json:"ids" minItems:"1" maxItems:"500" jsonschema:"ids (uuid) dos lançamentos a excluir, de 1 a 500; todos do mesmo lado (pagar ou receber)"`
}

type BaixarLancamentosEmMassaIn struct {
	Tipo                string      `json:"tipo" jsonschema:"pagar ou receber"`
	IDs                 []uuid.UUID `json:"ids" minItems:"1" maxItems:"500" jsonschema:"ids (uuid) dos lançamentos a quitar, de 1 a 500; todos do mesmo lado (pagar ou receber)"`
	Data                string      `json:"data,omitempty" jsonschema:"dia da baixa AAAA-MM-DD; vazio: hoje"`
	FormaPagamentoID    string      `json:"forma_pagamento_id,omitempty" jsonschema:"id (uuid) da forma de pagamento; vazio: a de cada lançamento"`
	ContaBancariaID     string      `json:"conta_bancaria_id,omitempty" jsonschema:"id (uuid) da conta bancária; vazio: a de cada lançamento"`
	IdempotencyKey      string      `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
	ConfirmarMaquininha bool        `json:"confirmar_cobranca_na_maquininha,omitempty" jsonschema:"true para baixar mesmo havendo cobrança na maquininha; apenas após a confirmação do usuário"`
}

type AnotarLancamentoIn struct {
	Tipo    string      `json:"tipo" jsonschema:"pagar ou receber"`
	ID      string      `json:"id" jsonschema:"id (uuid) da conta a pagar ou a receber"`
	Texto   string      `json:"texto" minLength:"1" maxLength:"2000" jsonschema:"texto da anotação (até 2000 caracteres)"`
	Mencoes []uuid.UUID `json:"mencoes,omitempty" maxItems:"200" jsonschema:"ids (uuid) dos usuários mencionados (até 200); vazio: ninguém"`
}

type EnviarPixContaReceberIn struct {
	ID   string `json:"id" jsonschema:"id (uuid) da conta a receber em aberto cujo saldo é incluído no Pix (listar_contas_a_receber)"`
	Para string `json:"para,omitempty" jsonschema:"e-mail do destinatário (até 200 caracteres); vazio: o e-mail do cliente do lançamento"`
}

type VerificarOrcamentoDespesasIn struct {
	CategoriaID string `json:"categoria_id" jsonschema:"id (uuid) da categoria (conta de pagamento do plano de contas)"`
	Competencia string `json:"competencia,omitempty" jsonschema:"AAAA-MM-DD ou AAAA-MM; vazio: hoje"`
	Valor       string `json:"valor,omitempty" jsonschema:"total do lançamento a conferir (valor + juros - desconto), em reais"`
	LojaID      string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja; vazio: a loja da chave"`
	IgnorarID   string `json:"ignorar_id,omitempty" jsonschema:"id (uuid) do lançamento em edição: o gasto dele não conta duas vezes"`
}

type OrcamentoDespesaIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do orçamento de despesas (consultar_orcamento_despesas)"`
}

type SaldoAdiantamentosFornecedorIn struct {
	FornecedorID string `json:"fornecedor_id" jsonschema:"id (uuid) do fornecedor"`
}

type AdiantamentoIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do adiantamento (consultar_adiantamentos_fornecedor)"`
}

type AbaterAdiantamentoFornecedorIn struct {
	ID     string                             `json:"id" jsonschema:"id (uuid) da conta a pagar em aberto que o adiantamento abate"`
	Campos financeiro.AbaterAdiantamentoInput `json:"campos" jsonschema:"quanto abater (vazio: o valor máximo possível), qual adiantamento usar (vazio: os mais antigos primeiro) e a data"`
}

type RegistrarChequeIn struct {
	LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da parcela a receber que o cheque paga (a loja do cheque é a da parcela)"`
	ClienteID    string `json:"cliente_id" jsonschema:"id (uuid) do cliente que entregou o cheque"`
	Numero       string `json:"numero" jsonschema:"número do cheque (até 20 caracteres)"`
	Banco        string `json:"banco" jsonschema:"código ou nome do banco (até 60 caracteres)"`
	Agencia      string `json:"agencia,omitempty" jsonschema:"agência (até 20 caracteres)"`
	Conta        string `json:"conta,omitempty" jsonschema:"conta do emitente (até 30 caracteres)"`
	Emitente     string `json:"emitente" jsonschema:"emitente do cheque, que pode não ser o cliente (até 120 caracteres)"`
	Valor        string `json:"valor" jsonschema:"valor do cheque em reais; não excede o saldo da parcela"`
	BomPara      string `json:"bom_para" jsonschema:"data combinada para depositar AAAA-MM-DD"`
}

type CarteiraChequesIn struct {
	LojaID string `json:"loja_id,omitempty" jsonschema:"vazio: a loja da chave; todas = todas as lojas; ou o id (uuid) de uma loja"`
}

type ChequePorIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do cheque (listar_cheques)"`
}

type CompensarChequeIn struct {
	ID                  string `json:"id" jsonschema:"id (uuid) do cheque depositado (listar_cheques)"`
	Data                string `json:"data,omitempty" jsonschema:"dia em que o banco compensou AAAA-MM-DD; vazio: hoje"`
	ConfirmarMaquininha bool   `json:"confirmar_cobranca_na_maquininha,omitempty" jsonschema:"true para seguir mesmo havendo cobrança na maquininha; apenas após a confirmação do usuário"`
}

type RepassarChequeIn struct {
	ID           string `json:"id" jsonschema:"id (uuid) do cheque em carteira (listar_cheques)"`
	LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da conta a pagar do fornecedor que o cheque quita (o valor do cheque não excede o saldo dela)"`
	Data         string `json:"data,omitempty" jsonschema:"dia do repasse AAAA-MM-DD; vazio: hoje"`
}

func addFinanceiroParidade(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	s := d.Financeiro
	// idLanc lê o par «tipo e id» das ferramentas que agem sobre um lançamento.
	idLanc := func(in LancamentoPorIDIn) (uuid.UUID, error) { return uid(in.ID, "id") }

	// Contas a pagar e a receber: leituras
	def(b, &mcp.Tool{Name: "ver_lancamento", Description: "Mostra uma conta a pagar ou a receber pelo id, com as baixas (e o id de cada uma), o rateio, as parcelas e a versão (atualizado_em) para editar. Exige ver o lado do lançamento (pagar ou receber).", Annotations: ro},
		func(ctx context.Context, in LancamentoPorIDIn) (financeiro.Lancamento, error) {
			id, err := idLanc(in)
			if err != nil {
				return financeiro.Lancamento{}, err
			}
			return s.Obter(ctx, in.Tipo, id)
		})
	def(b, &mcp.Tool{Name: "listar_anotacoes_lancamento", Description: "Lista as anotações da equipe de uma conta a pagar ou a receber (texto, autor, menções e data), da mais antiga à mais recente. Exige ver o lado do lançamento.", Annotations: ro},
		func(ctx context.Context, in LancamentoPorIDIn) (ItensOut[financeiro.LancamentoAnotacao], error) {
			id, err := idLanc(in)
			if err != nil {
				return ItensOut[financeiro.LancamentoAnotacao]{}, err
			}
			l, err := s.Anotacoes(ctx, in.Tipo, id)
			return ItensOut[financeiro.LancamentoAnotacao]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "eventos_lancamento", Description: "Histórico de uma conta a pagar ou a receber (criação, edições, baixas, estornos, cancelamento, envios), do mais novo ao mais antigo. Exige ver o lado do lançamento.", Annotations: ro},
		func(ctx context.Context, in LancamentoPorIDIn) (ItensComAvisoOut[audit.Evento], error) {
			id, err := idLanc(in)
			if err != nil {
				return ItensComAvisoOut[audit.Evento]{}, err
			}
			l, aviso, err := comAviso(ctx, func(ctx context.Context) ([]audit.Evento, error) { return s.Eventos(ctx, in.Tipo, id) })
			return ItensComAvisoOut[audit.Evento]{Itens: l, AvisoTeto: aviso}, err
		})

	// Contas a pagar e a receber: escritas
	def(b, &mcp.Tool{Name: "atualizar_lancamento", Annotations: escrita, Description: "Edita uma conta a pagar ou a receber, substituindo os dados (parta do retorno de ver_lancamento) e devolve o lançamento. Recusa se houve alteração desde a leitura, se o período está fechado ou se a alteração contradiz uma baixa. Exige editar o lado do lançamento; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in AtualizarLancamentoIn) (financeiro.Lancamento, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return financeiro.Lancamento{}, err
			}
			return s.Atualizar(ctx, in.Tipo, id, in.Campos)
		})
	def(b, &mcp.Tool{Name: "cancelar_lancamento", Annotations: destrutiva, Description: "Cancela uma conta a pagar ou a receber: ela sai dos totais, mas não é excluída. Permitido apenas sem baixa ativa (estorne antes com cancelar_confirmacao_lancamento) e sem boleto ativo, e recusa período fechado. Devolve o lançamento. Exige editar o lado do lançamento; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in LancamentoPorIDIn) (financeiro.Lancamento, error) {
			id, err := idLanc(in)
			if err != nil {
				return financeiro.Lancamento{}, err
			}
			return s.Cancelar(ctx, in.Tipo, id)
		})
	def(b, &mcp.Tool{Name: "cancelar_confirmacao_lancamento", Annotations: destrutiva, Description: "Cancela a confirmação de uma conta a pagar ou a receber: estorna a baixa (todas as ativas ou só a de baixa_id) e o lançamento volta a ficar em aberto, com a baixa anterior na trilha. Recusa baixa de período fechado e a que veio da conciliação de cartões. Devolve o lançamento. Exige financeiro.baixar e ver o lado do lançamento; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in CancelarConfirmacaoLancamentoIn) (financeiro.Lancamento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.Lancamento{}, err
			}
			baixa, err := uidPonteiro(in.BaixaID, "baixa_id")
			if err != nil {
				return financeiro.Lancamento{}, err
			}
			return s.EstornarBaixas(ctx, in.Tipo, id, baixa)
		})
	def(b, &mcp.Tool{Name: "excluir_lancamentos", Annotations: destrutiva, Description: "Exclui contas a pagar ou a receber de uma vez (de 1 a 500), todas do mesmo lado. Recusa as que têm baixa ativa, as de venda, compra ou transferência e o lote inteiro se uma delas for recusada; não é possível desfazer. Devolve quantas foram excluídas. Exige excluir o lado do lançamento; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in ExcluirLancamentosIn) (financeiro.LancamentosAfetados, error) {
			n, err := s.Excluir(ctx, in.Tipo, in.IDs)
			return financeiro.LancamentosAfetados{Afetados: n}, err
		})
	def(b, &mcp.Tool{Name: "baixar_lancamentos_em_massa", Annotations: escrita, Description: "Dá baixa no saldo inteiro de várias contas a pagar ou a receber de uma vez (até 500), com a data, a forma e a conta informadas (ou as de cada lançamento). Os já quitados ou cancelados são ignorados. Devolve quantos foram baixados e quantos ignorados. Para baixa parcial ou com juros use baixar_lancamento. Exige financeiro.baixar e ver o lado do lançamento; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in BaixarLancamentosEmMassaIn) (financeiro.LancamentoLoteResultado, error) {
			forma, err := uidPonteiro(in.FormaPagamentoID, "forma_pagamento_id")
			if err != nil {
				return financeiro.LancamentoLoteResultado{}, err
			}
			conta, err := uidPonteiro(in.ContaBancariaID, "conta_bancaria_id")
			if err != nil {
				return financeiro.LancamentoLoteResultado{}, err
			}
			campos := financeiro.LancamentoBaixaLoteInput{IDs: in.IDs, Data: in.Data, FormaPagamentoID: forma, ContaBancariaID: conta, ConfirmarMaquininha: in.ConfirmarMaquininha}
			ctx, err = idempotencia.ComChave(ctx, "mcp:baixar-lote-"+in.Tipo, in.IdempotencyKey, campos)
			if err != nil {
				return financeiro.LancamentoLoteResultado{}, err
			}
			return s.BaixarLote(ctx, in.Tipo, campos)
		})
	def(b, &mcp.Tool{Name: "anotar_lancamento", Annotations: escrita, Description: "Acrescenta uma anotação da equipe numa conta a pagar ou a receber (texto de até 2000 caracteres, com menções opcionais) e devolve a anotação. Não muda valores nem situação e não envia mensagem. Exige ver o lado do lançamento; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in AnotarLancamentoIn) (financeiro.LancamentoAnotacao, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.LancamentoAnotacao{}, err
			}
			return s.Anotar(ctx, in.Tipo, id, financeiro.LancamentoAnotacaoInput{Texto: in.Texto, Mencoes: in.Mencoes})
		})

	// O Pix da cobrança manda e-mail de verdade ao cliente: só roda depois da aprovação de uma pessoa, mesmo com a classe liberada.
	if b.aprov != nil {
		def(b, &mcp.Tool{Name: "enviar_pix_conta_a_receber", Annotations: escrita, Description: "Envia efetivamente ao cliente, por e-mail, o Pix copia e cola com o saldo de uma conta a receber (modelo de e-mail «pix»); o envio entra no histórico (envios_lancamento). Para apenas gerar o código, use gerar_pix. Há envio de e-mail: o agente apenas solicita e o envio ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada. Devolve o destinatário e se o e-mail foi enviado. Exige cobrar ou editar contas a receber, no pedido e no envio."},
			func(ctx context.Context, in EnviarPixContaReceberIn) (financeiro.EnvioPix, error) {
				if err := soPelaAprovacao(ctx); err != nil {
					return financeiro.EnvioPix{}, err
				}
				id, err := uid(in.ID, "id")
				if err != nil {
					return financeiro.EnvioPix{}, err
				}
				return s.EnviarPix(ctx, id, financeiro.EnvioPixInput{Para: in.Para})
			})
	}

	// Orçamento de despesas
	def(b, &mcp.Tool{Name: "verificar_orcamento_despesas", Description: "Verifica o efeito de uma conta a pagar no orçamento de despesas da categoria no mês: valor já gasto, limite, saldo e a ação ao exceder (mostrar, avisar ou parar). Não salva nada. Exige ver o orçamento ou criar ou editar contas a pagar.", Annotations: ro},
		func(ctx context.Context, in VerificarOrcamentoDespesasIn) (financeiro.OrcamentoVerificacao, error) {
			return s.VerificarOrcamento(ctx, financeiro.FiltroOrcamentoVerificar{CategoriaID: in.CategoriaID, Competencia: in.Competencia, Valor: in.Valor, LojaID: in.LojaID, IgnorarID: in.IgnorarID})
		})
	def(b, &mcp.Tool{Name: "excluir_orcamento_despesas", Annotations: destrutiva, Description: "Exclui o orçamento de despesas de uma categoria (a categoria volta a não ter limite); não exclui lançamentos. Não devolve dados. Exige financeiro.orcamento.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in OrcamentoDespesaIDIn) (struct{}, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return struct{}{}, err
			}
			return struct{}{}, s.ExcluirOrcamentoDespesa(ctx, id)
		})

	// Adiantamentos a fornecedor
	def(b, &mcp.Tool{Name: "saldo_adiantamentos_fornecedor", Description: "Mostra o crédito disponível de adiantamentos de um fornecedor para abater contas a pagar e a quantidade de adiantamentos que o compõem. Exige ver contas a pagar.", Annotations: ro},
		func(ctx context.Context, in SaldoAdiantamentosFornecedorIn) (financeiro.SaldoAdiantamentoFornecedor, error) {
			id, err := uid(in.FornecedorID, "fornecedor_id")
			if err != nil {
				return financeiro.SaldoAdiantamentoFornecedor{}, err
			}
			return s.SaldoAdiantamentos(ctx, id)
		})
	def(b, &mcp.Tool{Name: "ver_adiantamento_fornecedor", Description: "Mostra um adiantamento pago a fornecedor pelo id: valor, saldo, conta de saída do valor e os abatimentos já feitos em contas a pagar. Exige ver contas a pagar.", Annotations: ro},
		func(ctx context.Context, in AdiantamentoIDIn) (financeiro.Adiantamento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.Adiantamento{}, err
			}
			return s.ObterAdiantamento(ctx, id)
		})
	def(b, &mcp.Tool{Name: "estornar_adiantamento_fornecedor", Annotations: destrutiva, Description: "Estorna um adiantamento a fornecedor: o valor retorna à conta bancária e o crédito é removido. Permitido apenas se nenhum abatimento o tiver utilizado. Devolve o adiantamento estornado. Exige as mesmas permissões de registrar o adiantamento (criar contas a pagar e baixar); exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in AdiantamentoIDIn) (financeiro.Adiantamento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.Adiantamento{}, err
			}
			return s.EstornarAdiantamento(ctx, id)
		})
	def(b, &mcp.Tool{Name: "abater_adiantamento_fornecedor", Annotations: escrita, Description: "Abate o crédito de adiantamento do fornecedor no saldo de uma conta a pagar, sem nova saída de dinheiro, e devolve a conta. Sem valor abate o que couber (o menor entre o saldo da conta e o crédito); sem adiantamento_id usa os mais antigos primeiro. Exige financeiro.baixar e ver contas a pagar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in AbaterAdiantamentoFornecedorIn) (financeiro.Lancamento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.Lancamento{}, err
			}
			return s.AbaterAdiantamento(ctx, id, in.Campos)
		})

	// Cheques recebidos
	def(b, &mcp.Tool{Name: "ver_cheque", Description: "Mostra um cheque recebido pelo id: cliente, banco, número, emitente, valor, bom para, estado, a parcela que ele paga e o histórico de depósito, compensação, devolução ou repasse. Exige ver cheques.", Annotations: ro},
		func(ctx context.Context, in ChequePorIDIn) (financeiro.ChequeRecebido, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ChequeRecebido{}, err
			}
			return s.ObterCheque(ctx, id)
		})
	def(b, &mcp.Tool{Name: "carteira_cheques", Description: "Mostra os cheques em carteira agrupados pelo dia do bom para, com a quantidade e o valor de cada dia e o total. Para a lista completa por estado use listar_cheques. Exige ver cheques.", Annotations: ro},
		func(ctx context.Context, in CarteiraChequesIn) (financeiro.ChequeCarteira, error) {
			return s.CarteiraDeCheques(ctx, in.LojaID)
		})
	def(b, &mcp.Tool{Name: "registrar_cheque", Annotations: escrita, Description: "Registra um cheque recebido (pré-datado) vinculado à parcela a receber que ele quita, com cliente, número, banco, emitente, valor (limitado ao saldo da parcela) e bom para. O cheque entra em carteira; a parcela só é baixada na compensação. Devolve o cheque. Exige criar cheques; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in RegistrarChequeIn) (financeiro.ChequeRecebido, error) {
			lanc, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return financeiro.ChequeRecebido{}, err
			}
			cliente, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return financeiro.ChequeRecebido{}, err
			}
			return s.CriarCheque(ctx, financeiro.ChequeInput{LancamentoID: lanc, ClienteID: cliente, Numero: in.Numero, Banco: in.Banco, Agencia: in.Agencia, Conta: in.Conta,
				Emitente: in.Emitente, Valor: in.Valor, BomPara: in.BomPara})
		})
	def(b, &mcp.Tool{Name: "compensar_cheque", Annotations: escrita, Description: "Registra a compensação de um cheque depositado: o banco compensou e a parcela é baixada pelo caminho de sempre, na conta onde ele foi depositado. Devolve o cheque. Exige editar cheques e financeiro.baixar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in CompensarChequeIn) (financeiro.ChequeRecebido, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ChequeRecebido{}, err
			}
			return s.CompensarCheque(ctx, id, financeiro.ChequeCompensarInput{Data: in.Data, ConfirmarMaquininha: in.ConfirmarMaquininha})
		})
	def(b, &mcp.Tool{Name: "reapresentar_cheque", Annotations: escrita, Description: "Reapresenta um cheque devolvido: ele volta à carteira para ser depositado novamente (apenas após a primeira devolução). Devolve o cheque. Exige editar cheques e financeiro.baixar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in ChequePorIDIn) (financeiro.ChequeRecebido, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ChequeRecebido{}, err
			}
			return s.ReapresentarCheque(ctx, id)
		})
	def(b, &mcp.Tool{Name: "repassar_cheque", Annotations: escrita, Description: "Repassa um cheque em carteira a um fornecedor, quitando uma conta a pagar dele com o valor do cheque (o cheque é transferido; nenhum valor passa pelo banco). Devolve o cheque. Exige editar cheques e financeiro.baixar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in RepassarChequeIn) (financeiro.ChequeRecebido, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ChequeRecebido{}, err
			}
			lanc, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return financeiro.ChequeRecebido{}, err
			}
			return s.RepassarCheque(ctx, id, financeiro.ChequeRepassarInput{LancamentoID: lanc, Data: in.Data})
		})
}
