package mcpserver

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
)

// MCP-59: Financeiro (bancos, boletos e conciliação) passa à paridade por operação. As ferramentas daqui chamam o mesmo financeiro.Service das rotas
// HTTP (permissão, loja, período fechado e conferência de versão são as dele; a chave Pix das contas e o que mais o service esconde de quem não tem a
// permissão continuam escondidos, porque nenhuma ferramenta monta o JSON por conta própria). Dinheiro e banco: excluir extrato e desfazer linha só passam
// pela fila de aprovação (exigeAprovacao). Ficam fora do agente, com o motivo em mcpparidade/dominios_test.go: a conexão com o banco (credencial e
// certificado), os avisos de /publico, os arquivos (remessa, PDF, OFX e retorno) e o que exige permissão fora do escopo mcp:write (API do banco: ver e
// configurar; repasses do Mercado Pago). Cancelar, protestar, conferir, remessa e retorno de boleto entram pela fila de aprovação (boletos_fila.go, MCP-61).

type BoletoIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do boleto (listar_boletos)"`
}

type RecebimentosParaBoletoIn struct {
	Busca  string `json:"busca,omitempty" jsonschema:"descrição, cliente ou número do lançamento"`
	LojaID string `json:"loja_id,omitempty" jsonschema:"vazio: a loja da chave; todas = todas as lojas; ou o id (uuid) de uma loja"`
	De     string `json:"de,omitempty" jsonschema:"vencimento inicial AAAA-MM-DD"`
	Ate    string `json:"ate,omitempty" jsonschema:"vencimento final AAAA-MM-DD"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type PaginaLojaIn struct {
	LojaID string `json:"loja_id,omitempty" jsonschema:"vazio: a loja da chave; todas = todas as lojas; ou o id (uuid) de uma loja"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type RemessaBoletoIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da remessa (listar_remessas_boleto)"`
}

type RetornoBoletoIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do retorno (listar_retornos_boleto)"`
}

type ConfigBoletoIn struct {
	FormaPagamentoID string `json:"forma_pagamento_id" jsonschema:"id (uuid) da forma de pagamento que emite boleto"`
}

type SalvarConfigBoletoIn struct {
	FormaPagamentoID string     `json:"forma_pagamento_id" jsonschema:"id (uuid) da forma de pagamento que emite boleto"`
	ContaBancariaID  string     `json:"conta_bancaria_id" jsonschema:"id (uuid) da conta bancária que recebe os boletos (agência e conta saem dela)"`
	Banco            string     `json:"banco" jsonschema:"código do banco com 3 dígitos (001, 237, 341…)"`
	Formato          string     `json:"formato" jsonschema:"cnab240, cnab400 ou api (api = boleto com Pix pela API do banco, sem carteira nem convênio)"`
	Carteira         string     `json:"carteira" maxLength:"10" jsonschema:"carteira de cobrança (até 10 caracteres)"`
	Variacao         string     `json:"variacao,omitempty" maxLength:"10" jsonschema:"variação da carteira (até 10 caracteres)"`
	Convenio         string     `json:"convenio,omitempty" maxLength:"20" jsonschema:"convênio ou código do cedente no banco (até 20 caracteres)"`
	Especie          string     `json:"especie,omitempty" jsonschema:"espécie do título: DM, DS, NP ou RC; vazio: a padrão do banco"`
	Aceite           bool       `json:"aceite,omitempty" jsonschema:"marca o boleto como aceito"`
	DiasProtesto     int        `json:"dias_protesto,omitempty" minimum:"0" maximum:"99" jsonschema:"dias corridos de vencido até o protesto (0 a 99); 0 = sem protesto automático"`
	Instrucao1       string     `json:"instrucao1,omitempty" maxLength:"40" jsonschema:"primeira instrução impressa no boleto (até 40 caracteres)"`
	Instrucao2       string     `json:"instrucao2,omitempty" maxLength:"40" jsonschema:"segunda instrução impressa no boleto (até 40 caracteres)"`
	Versao           *time.Time `json:"versao,omitempty" jsonschema:"na edição, o atualizado_em lido em ver_config_boleto: recusa alteração sobre uma configuração que mudou"`
}

type ExtratoPorIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do extrato bancário (listar_extratos_bancarios)"`
}

type LinhaExtratoIn struct {
	ExtratoID string `json:"extrato_id" jsonschema:"id (uuid) do extrato bancário (listar_extratos_bancarios)"`
	LinhaID   string `json:"linha_id" jsonschema:"id (uuid) da linha do extrato (extrato_bancario_pendente)"`
}

type CandidatosLinhaExtratoIn struct {
	ExtratoID string `json:"extrato_id" jsonschema:"id (uuid) do extrato bancário (listar_extratos_bancarios)"`
	LinhaID   string `json:"linha_id" jsonschema:"id (uuid) da linha do extrato (extrato_bancario_pendente)"`
	Busca     string `json:"busca,omitempty" jsonschema:"descrição, nome ou número do lançamento"`
	Agrupar   bool   `json:"agrupar,omitempty" jsonschema:"true = só lançamentos em aberto, de qualquer valor (para dividir a linha em vários lançamentos)"`
}

type ConciliarLinhaExtratoIn struct {
	ExtratoID           string `json:"extrato_id" jsonschema:"id (uuid) do extrato bancário (listar_extratos_bancarios)"`
	LinhaID             string `json:"linha_id" jsonschema:"id (uuid) da linha do extrato (extrato_bancario_pendente)"`
	LancamentoID        string `json:"lancamento_id" jsonschema:"id (uuid) do lançamento em aberto que a linha paga: entrada do banco casa com conta a receber, saída com conta a pagar (candidatos_linha_extrato)"`
	BaixaID             string `json:"baixa_id,omitempty" jsonschema:"id (uuid) de uma baixa que já existe: vincula a linha a ela sem nova baixa; vazio: registra a baixa com a data e o valor do banco"`
	Regra               string `json:"regra,omitempty" jsonschema:"regra da sugestão aceita, registrada na linha: cpf_cnpj, exata, aproximada, descricao ou manual (vazio: manual)"`
	ConfirmarMaquininha bool   `json:"confirmar_cobranca_na_maquininha,omitempty" jsonschema:"true para prosseguir mesmo havendo cobrança na maquininha; apenas após a confirmação do usuário"`
}

type CriarLancamentoLinhaExtratoIn struct {
	ExtratoID        string `json:"extrato_id" jsonschema:"id (uuid) do extrato bancário (listar_extratos_bancarios)"`
	LinhaID          string `json:"linha_id" jsonschema:"id (uuid) da linha do extrato (extrato_bancario_pendente)"`
	PlanoContaID     string `json:"plano_conta_id" jsonschema:"id (uuid) da conta do plano de pagamento (linha de saída) ou de recebimento (linha de entrada)"`
	FormaPagamentoID string `json:"forma_pagamento_id" jsonschema:"id (uuid) da forma de pagamento do lançamento"`
	Descricao        string `json:"descricao,omitempty" maxLength:"200" jsonschema:"descrição do lançamento (até 200 caracteres); vazio: o texto do banco"`
	CentroCustoID    string `json:"centro_custo_id,omitempty" jsonschema:"id (uuid) do centro de custo; vazio: nenhum"`
	PessoaID         string `json:"pessoa_id,omitempty" jsonschema:"id (uuid) do cliente, fornecedor ou transportadora; vazio: nenhum"`
	FuncionarioID    string `json:"funcionario_id,omitempty" jsonschema:"id (uuid) do funcionário; vazio: nenhum"`
	Observacao       string `json:"observacao,omitempty" maxLength:"2000" jsonschema:"observação do lançamento (até 2000 caracteres)"`
}

type DividirLinhaExtratoItemIn struct {
	LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) do lançamento em aberto que recebe parte da linha"`
	Valor        string `json:"valor,omitempty" jsonschema:"quanto da linha do banco vai para este lançamento, em reais; vazio: todo o saldo dele"`
}

type DividirLinhaExtratoIn struct {
	ExtratoID           string                      `json:"extrato_id" jsonschema:"id (uuid) do extrato bancário (listar_extratos_bancarios)"`
	LinhaID             string                      `json:"linha_id" jsonschema:"id (uuid) da linha do extrato (extrato_bancario_pendente)"`
	Itens               []DividirLinhaExtratoItemIn `json:"itens" minItems:"2" maxItems:"100" jsonschema:"os lançamentos em aberto que a linha paga (de 2 a 100), todos do mesmo lado (a receber para entrada, a pagar para saída)"`
	Tolerancia          string                      `json:"tolerancia,omitempty" jsonschema:"diferença aceita entre a soma e o valor do banco, em reais; vazio: 0,00 (a soma precisa conferir); a diferença é lançada como desconto ou juros"`
	ConfirmarMaquininha bool                        `json:"confirmar_cobranca_na_maquininha,omitempty" jsonschema:"true para prosseguir mesmo havendo cobrança na maquininha; apenas após a confirmação do usuário"`
}

type OrdenarRegrasConciliacaoIn struct {
	IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"200" jsonschema:"ids (uuid) de todas as regras visíveis (listar_regras_conciliacao), na ordem de aplicação: prevalece a primeira que corresponder"`
}

type RegraConciliacaoIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da regra de conciliação (listar_regras_conciliacao)"`
}

type LancamentoPixBancoIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da conta a receber (listar_contas_a_receber)"`
}

type EmitirPixBancoAPIIn struct {
	LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da conta a receber em aberto: o Pix é gerado com o saldo dela (a forma de pagamento precisa estar conectada ao banco pela API)"`
	Expiracao    int    `json:"expiracao_segundos,omitempty" minimum:"60" maximum:"2678400" jsonschema:"validade do QR em segundos (60 a 2678400); vazio: 24 horas"`
}

type PixBancoAPIIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da cobrança Pix (listar_pix_banco_api)"`
}

type LinkPagamentoIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do link de pagamento (listar_links_pagamento)"`
}

func addBancosParidade(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	s := d.Financeiro

	// Boletos: leituras
	def(b, &mcp.Tool{Name: "eventos_boleto", Description: "Histórico de um boleto (geração, remessa, retorno, pagamento, cancelamento, protesto), do mais novo ao mais antigo. Exige financeiro.boletos.ver.", Annotations: ro},
		func(ctx context.Context, in BoletoIDIn) (ItensComAvisoOut[audit.Evento], error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ItensComAvisoOut[audit.Evento]{}, err
			}
			l, aviso, err := comAviso(ctx, func(ctx context.Context) ([]audit.Evento, error) { return s.EventosBoleto(ctx, id) })
			return ItensComAvisoOut[audit.Evento]{Itens: l, AvisoTeto: aviso}, err
		})
	def(b, &mcp.Tool{Name: "listar_bancos_boleto", Description: "Lista os bancos compatíveis com remessa e retorno de boleto (CNAB 240 e 400) e o que cada layout já cobre, com o código de 3 dígitos que salvar_config_boleto pede. Exige financeiro.boletos.ver ou financeiro.auxiliares.ver.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[financeiro.BoletoBanco], error) {
			l, err := s.BoletoBancos(ctx)
			return ItensOut[financeiro.BoletoBanco]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_recebimentos_para_boleto", Description: "Lista as contas a receber que podem virar boleto: forma de pagamento que emite boleto, em aberto e ainda sem boleto ativo. Os ids são usados em emitir_boleto_<banco>. Exige financeiro.boletos.criar ou financeiro.boletos.ver.", Annotations: ro},
		func(ctx context.Context, in RecebimentosParaBoletoIn) (financeiro.PaginaBoletoElegiveis, error) {
			return s.ElegiveisBoleto(ctx, financeiro.FiltroBoletoElegiveis{Q: in.Busca, LojaID: in.LojaID, De: in.De, Ate: in.Ate, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "listar_remessas_boleto", Description: "Lista as remessas de boleto geradas (arquivo CNAB enviado ao banco), da mais recente à mais antiga, 25 por página. O arquivo só pode ser baixado pela tela. Exige financeiro.boletos.exportar ou financeiro.boletos.ver.", Annotations: ro},
		func(ctx context.Context, in PaginaLojaIn) (financeiro.PaginaBoletoRemessas, error) {
			return s.ListarRemessas(ctx, in.Pagina, 0, in.LojaID)
		})
	def(b, &mcp.Tool{Name: "ver_remessa_boleto", Description: "Mostra uma remessa de boleto e os boletos que entraram nela, com a ocorrência de cada um. Exige financeiro.boletos.exportar ou financeiro.boletos.ver.", Annotations: ro},
		func(ctx context.Context, in RemessaBoletoIn) (financeiro.BoletoRemessaDetalhe, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.BoletoRemessaDetalhe{}, err
			}
			return s.ObterRemessa(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_retornos_boleto", Description: "Lista os arquivos de retorno de boleto importados (um por conferência), do mais novo ao mais antigo, 25 por página. Exige financeiro.boletos.importar ou financeiro.boletos.ver.", Annotations: ro},
		func(ctx context.Context, in PaginaLojaIn) (financeiro.PaginaBoletoRetornos, error) {
			return s.ListarRetornos(ctx, in.Pagina, 0, in.LojaID)
		})
	def(b, &mcp.Tool{Name: "ver_retorno_boleto", Description: "Mostra a conferência de um retorno de boleto, boleto a boleto: o que o banco informou, o saldo do lançamento, a diferença e a ação sugerida (baixar, só atualizar ou conferir). Não realiza nenhuma baixa. Exige financeiro.boletos.importar ou financeiro.boletos.ver.", Annotations: ro},
		func(ctx context.Context, in RetornoBoletoIn) (financeiro.BoletoRetorno, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.BoletoRetorno{}, err
			}
			return s.ObterRetorno(ctx, id)
		})
	def(b, &mcp.Tool{Name: "ver_config_boleto", Description: "Mostra a configuração do boleto de uma forma de pagamento: conta que recebe, banco, formato (CNAB 240, CNAB 400 ou API), carteira, convênio, espécie, protesto e instruções, e a versão (atualizado_em) para editar. Exige financeiro.boletos.ver ou financeiro.auxiliares.ver.", Annotations: ro},
		func(ctx context.Context, in ConfigBoletoIn) (financeiro.BoletoConfig, error) {
			id, err := uid(in.FormaPagamentoID, "forma_pagamento_id")
			if err != nil {
				return financeiro.BoletoConfig{}, err
			}
			return s.ObterBoletoConfig(ctx, id)
		})

	// Boletos: escrita (a emissão, a consulta e a baixa pelo banco são emitir_boleto_<banco> e consultar_cobranca_<banco>, de boletos.go)
	def(b, &mcp.Tool{Name: "salvar_config_boleto", Annotations: escrita, Description: "Configura o boleto de uma forma de pagamento (conta que recebe, banco, formato, carteira, convênio, espécie, protesto e instruções) e devolve a configuração. Os boletos novos usam o que está salvo; os já emitidos não são alterados. Envie a versão lida em ver_config_boleto para não sobrescrever alteração de outro usuário. Exige financeiro.auxiliares.editar e ver boletos ou opções auxiliares; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in SalvarConfigBoletoIn) (financeiro.BoletoConfig, error) {
			forma, err := uid(in.FormaPagamentoID, "forma_pagamento_id")
			if err != nil {
				return financeiro.BoletoConfig{}, err
			}
			conta, err := uid(in.ContaBancariaID, "conta_bancaria_id")
			if err != nil {
				return financeiro.BoletoConfig{}, err
			}
			return s.SalvarBoletoConfig(ctx, forma, financeiro.BoletoConfigInput{Precondicao: edicao.Precondicao{Versao: in.Versao}, ContaBancariaID: conta, Banco: in.Banco,
				Formato: in.Formato, Carteira: in.Carteira, Variacao: in.Variacao, Convenio: in.Convenio, Especie: in.Especie, Aceite: in.Aceite, DiasProtesto: in.DiasProtesto,
				Instrucao1: in.Instrucao1, Instrucao2: in.Instrucao2})
		})

	// Pix dinâmico pela API do banco
	def(b, &mcp.Tool{Name: "listar_pix_banco_api", Description: "Lista as cobranças Pix dinâmicas (QR) geradas pela API do banco para uma conta a receber, com situação, valor, validade e o Pix copia e cola. Exige financeiro.receber.ver.", Annotations: ro},
		func(ctx context.Context, in LancamentoPixBancoIn) (ItensOut[financeiro.BancoAPIPix], error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ItensOut[financeiro.BancoAPIPix]{}, err
			}
			l, err := s.ListarPixAPI(ctx, id)
			return ItensOut[financeiro.BancoAPIPix]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "emitir_pix_banco_api", Annotations: escrita, Description: "Cria no banco uma cobrança Pix dinâmica (QR) para o saldo de uma conta a receber e devolve o Pix copia e cola. A forma de pagamento precisa estar conectada ao banco pela API. Cria a cobrança no banco, mas não envia nada ao cliente (para o e-mail use enviar_pix_conta_a_receber). Exige financeiro.receber.ver e criar ou editar contas a receber; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in EmitirPixBancoAPIIn) (financeiro.BancoAPIPix, error) {
			id, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return financeiro.BancoAPIPix{}, err
			}
			return s.EmitirPixAPI(ctx, financeiro.BancoAPIPixInput{LancamentoID: id, ExpiraSeg: in.Expiracao})
		})
	def(b, &mcp.Tool{Name: "consultar_pix_banco_api", Annotations: escrita, Description: "Consulta no banco uma cobrança Pix dinâmica e atualiza o Nitrous: se o banco confirma o pagamento e o valor confere, baixa o recebimento (valor diferente fica na conferência). Salva alterações. Exige financeiro.baixar e financeiro.receber.ver; pela chave de API (mcp:write) gera um pedido de aprovação humana."},
		func(ctx context.Context, in PixBancoAPIIn) (financeiro.BancoAPIPix, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.BancoAPIPix{}, err
			}
			return s.ConsultarPixAPI(ctx, id)
		})

	// Extratos e conciliação: leituras
	def(b, &mcp.Tool{Name: "ver_extrato_bancario", Description: "Mostra um extrato bancário importado: conta, período, saldos, arquivo de origem e quantas linhas estão conciliadas, ignoradas e pendentes. As linhas estão em extrato_bancario_pendente. Exige ver contas a pagar ou a receber.", Annotations: ro},
		func(ctx context.Context, in ExtratoPorIDIn) (financeiro.ExtratoBancario, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ExtratoBancario{}, err
			}
			return s.ObterExtrato(ctx, id)
		})
	def(b, &mcp.Tool{Name: "candidatos_linha_extrato", Description: "Lista os lançamentos que podem corresponder a uma linha do extrato, do valor mais próximo ao mais distante. Com agrupar=true, retorna apenas os em aberto, de qualquer valor (para dividir_linha_extrato). Não salva nada. Exige ver contas a pagar ou a receber.", Annotations: ro},
		func(ctx context.Context, in CandidatosLinhaExtratoIn) (ItensOut[financeiro.CandidatoConciliacao], error) {
			ext, err := uid(in.ExtratoID, "extrato_id")
			if err != nil {
				return ItensOut[financeiro.CandidatoConciliacao]{}, err
			}
			linha, err := uid(in.LinhaID, "linha_id")
			if err != nil {
				return ItensOut[financeiro.CandidatoConciliacao]{}, err
			}
			l, err := s.Candidatos(ctx, ext, linha, in.Busca, in.Agrupar)
			return ItensOut[financeiro.CandidatoConciliacao]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_lotes_conciliacao", Description: "Lista os lotes de conciliação de um extrato (os do conciliar_lote_extrato e os automáticos), do mais novo ao mais antigo, com quantas linhas, quantas baixas e o total de cada um; o id serve a desfazer_lote_conciliacao. Exige ver contas a pagar ou a receber.", Annotations: ro},
		func(ctx context.Context, in ExtratoPorIDIn) (ItensOut[financeiro.LoteConciliacao], error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ItensOut[financeiro.LoteConciliacao]{}, err
			}
			l, err := s.ListarLotes(ctx, id)
			return ItensOut[financeiro.LoteConciliacao]{Itens: l}, err
		})

	// Extratos e conciliação: escritas
	def(b, &mcp.Tool{Name: "conciliar_linha_extrato", Annotations: escrita, Description: "Concilia uma linha pendente do extrato com um lançamento em aberto: dá a baixa nele com a data e o valor do banco, na conta do extrato, ou vincula a linha a uma baixa que já existe (baixa_id). Entrada do banco casa com conta a receber e saída com conta a pagar. Devolve a linha. Para várias linhas de uma vez use conciliar_lote_extrato. Exige financeiro.baixar e ver o lado do lançamento; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in ConciliarLinhaExtratoIn) (financeiro.ExtratoLinhaBancaria, error) {
			ext, err := uid(in.ExtratoID, "extrato_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			linha, err := uid(in.LinhaID, "linha_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			lanc, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			baixa, err := uidPonteiro(in.BaixaID, "baixa_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			return s.ConciliarLinha(ctx, ext, linha, financeiro.ConciliarLinhaInput{LancamentoID: lanc, BaixaID: baixa, Regra: in.Regra, ConfirmarMaquininha: in.ConfirmarMaquininha})
		})
	def(b, &mcp.Tool{Name: "criar_lancamento_linha_extrato", Annotations: escrita, Description: "Cria o lançamento a partir de uma linha pendente do extrato (valor, data e texto do banco) e já o baixa na conta do extrato: conta a receber para entrada, conta a pagar para saída. Devolve a linha. Exige financeiro.baixar e criar contas do lado da linha; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in CriarLancamentoLinhaExtratoIn) (financeiro.ExtratoLinhaBancaria, error) {
			ext, err := uid(in.ExtratoID, "extrato_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			linha, err := uid(in.LinhaID, "linha_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			plano, err := uid(in.PlanoContaID, "plano_conta_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			forma, err := uid(in.FormaPagamentoID, "forma_pagamento_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			centro, err := uidPonteiro(in.CentroCustoID, "centro_custo_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			pessoa, err := uidPonteiro(in.PessoaID, "pessoa_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			func_, err := uidPonteiro(in.FuncionarioID, "funcionario_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			return s.CriarLancamentoDaLinha(ctx, ext, linha, financeiro.CriarLancamentoLinhaInput{Descricao: in.Descricao, PlanoContaID: plano, CentroCustoID: centro,
				FormaPagamentoID: forma, PessoaID: pessoa, FuncionarioID: func_, Observacao: in.Observacao})
		})
	def(b, &mcp.Tool{Name: "dividir_linha_extrato", Annotations: escrita, Description: "Concilia uma linha pendente do extrato com vários lançamentos em aberto (a maquininha liquida 8 vendas num crédito): cada um recebe a sua baixa, com a data do banco, e a soma precisa fechar com o valor da linha (ou ficar dentro da tolerância). Devolve a linha. Exige financeiro.baixar e ver o lado dos lançamentos; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in DividirLinhaExtratoIn) (financeiro.ExtratoLinhaBancaria, error) {
			ext, err := uid(in.ExtratoID, "extrato_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			linha, err := uid(in.LinhaID, "linha_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			itens := make([]financeiro.AgruparItemInput, 0, len(in.Itens))
			for _, it := range in.Itens {
				lanc, err := uid(it.LancamentoID, "lancamento_id")
				if err != nil {
					return financeiro.ExtratoLinhaBancaria{}, err
				}
				itens = append(itens, financeiro.AgruparItemInput{LancamentoID: lanc, Valor: it.Valor})
			}
			return s.AgruparLinha(ctx, ext, linha, financeiro.AgruparLinhaInput{Itens: itens, Tolerancia: in.Tolerancia, ConfirmarMaquininha: in.ConfirmarMaquininha})
		})
	def(b, &mcp.Tool{Name: "ignorar_linha_extrato", Annotations: escrita, Description: "Ignora uma linha pendente do extrato (tarifa que não precisa de lançamento, saldo anterior…): ela sai da fila de pendentes e é possível desfazer com desfazer_linha_extrato. Devolve a linha. Exige financeiro.baixar e ver o lado da linha; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in LinhaExtratoIn) (financeiro.ExtratoLinhaBancaria, error) {
			ext, err := uid(in.ExtratoID, "extrato_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			linha, err := uid(in.LinhaID, "linha_id")
			if err != nil {
				return financeiro.ExtratoLinhaBancaria{}, err
			}
			return s.IgnorarLinha(ctx, ext, linha)
		})
	def(b, &mcp.Tool{Name: "excluir_regra_conciliacao", Annotations: destrutiva, Description: "Exclui uma regra salva da conciliação bancária: ela deixa de valer nas próximas importações, e as linhas que ela já resolveu continuam conciliadas. Não devolve dados. Exige financeiro.baixar e ver contas a pagar ou a receber; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in RegraConciliacaoIDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := s.ExcluirRegraConciliacao(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: id.String()}, nil
		})
	def(b, &mcp.Tool{Name: "ordenar_regras_conciliacao", Annotations: escrita, Description: "Define a ordem de prioridade das regras salvas da conciliação bancária (a primeira que casa vence): envie todas as regras visíveis, na ordem desejada, e a lista volta já ordenada. Exige financeiro.baixar e ver contas a pagar ou a receber; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in OrdenarRegrasConciliacaoIn) (ItensOut[financeiro.RegraConciliacao], error) {
			l, err := s.OrdenarRegrasConciliacao(ctx, financeiro.OrdenarRegrasInput{IDs: in.IDs})
			return ItensOut[financeiro.RegraConciliacao]{Itens: l}, err
		})

	// Excluir o extrato e desfazer a conciliação de uma linha (estornam baixas e apagam histórico de dinheiro): só pela aprovação de uma pessoa, mesmo com a classe
	// em «liberar» (exigeAprovacao no catálogo); a ferramenta recusa fora do canal da aprovação (soPelaAprovacao), como excluir_pedidos e conciliar_repasse_canal.
	if b.aprov != nil {
		def(b, &mcp.Tool{Name: "excluir_extrato_bancario", Annotations: destrutiva, Description: "Exclui um extrato importado e as linhas dele (apenas sem nenhuma linha conciliada; desfaça as linhas antes). Não exclui lançamentos nem baixas. Não é possível desfazer: reimporte o arquivo. Só é executada após a aprovação de uma pessoa, mesmo com a classe liberada. Exige financeiro.baixar e ver contas a pagar ou a receber."},
			func(ctx context.Context, in ExtratoPorIDIn) (ExcluidoOut, error) {
				if err := soPelaAprovacao(ctx); err != nil {
					return ExcluidoOut{}, err
				}
				id, err := uid(in.ID, "id")
				if err != nil {
					return ExcluidoOut{}, err
				}
				if err := s.ExcluirExtrato(ctx, id); err != nil {
					return ExcluidoOut{}, err
				}
				return ExcluidoOut{Excluido: true, ID: id.String()}, nil
			})
		def(b, &mcp.Tool{Name: "desfazer_linha_extrato", Annotations: destrutiva, Description: "Desfaz a conciliação de uma linha do extrato: a linha volta a ficar pendente, a baixa que a conciliação criou é estornada e o lançamento criado a partir da linha é cancelado (uma linha ignorada apenas volta para a fila). Recusa baixa de período fechado. Devolve a linha. Só é executada após a aprovação de uma pessoa, mesmo com a classe liberada. Exige financeiro.baixar e ver o lado da linha."},
			func(ctx context.Context, in LinhaExtratoIn) (financeiro.ExtratoLinhaBancaria, error) {
				if err := soPelaAprovacao(ctx); err != nil {
					return financeiro.ExtratoLinhaBancaria{}, err
				}
				ext, err := uid(in.ExtratoID, "extrato_id")
				if err != nil {
					return financeiro.ExtratoLinhaBancaria{}, err
				}
				linha, err := uid(in.LinhaID, "linha_id")
				if err != nil {
					return financeiro.ExtratoLinhaBancaria{}, err
				}
				return s.DesfazerLinha(ctx, ext, linha)
			})
	}

	// Mercado Pago (criar o link, ver o link e listar os links são criar_link_pagamento, status_link_pagamento e listar_links_pagamento, de mercadopago.go)
	def(b, &mcp.Tool{Name: "estado_mercado_pago", Description: "Mostra o estado da conexão com o Mercado Pago (conectado ou não, ambiente) e a conta bancária escolhida para os repasses. Nenhuma credencial ou token aparece. Exige integracoes.ver.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (financeiro.MPEstado, error) {
			return s.EstadoMP(ctx)
		})
	def(b, &mcp.Tool{Name: "cancelar_link_pagamento", Annotations: destrutiva, Description: "Cancela um link de pagamento do Mercado Pago ainda ativo: ele deixa de ser válido no Nitrous (o Mercado Pago não cancela a preferência: se alguém pagar depois, o pagamento vai para a conferência em vez de baixar). Devolve o link. Exige integracoes.mercadopago.cobrar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in LinkPagamentoIn) (financeiro.MPLink, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.MPLink{}, err
			}
			return s.CancelarLinkMP(ctx, id)
		})
	def(b, &mcp.Tool{Name: "consultar_link_pagamento", Annotations: escrita, Description: "Consulta o pagamento de um link do Mercado Pago e atualiza o Nitrous: se foi pago e o valor confere, baixa o recebimento; valor diferente ou reembolso vão para a conferência. Salva alterações. Exige financeiro.baixar e financeiro.receber.ver; pela chave de API (mcp:write) gera um pedido de aprovação humana."},
		func(ctx context.Context, in LinkPagamentoIn) (financeiro.MPLink, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.MPLink{}, err
			}
			return s.ConsultarLinkMP(ctx, id)
		})
}
