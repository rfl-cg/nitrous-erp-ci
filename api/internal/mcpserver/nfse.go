package mcpserver

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
)

type ListarNotasServicoIn struct {
	Busca     string `json:"busca,omitempty" jsonschema:"tomador, CPF/CNPJ, número, natureza ou descrição do serviço"`
	De        string `json:"de,omitempty" jsonschema:"emissão inicial AAAA-MM-DD"`
	Ate       string `json:"ate,omitempty" jsonschema:"emissão final AAAA-MM-DD"`
	Situacao  string `json:"situacao,omitempty" jsonschema:"aberta, enviando, aprovada, reprovada, cancelada ou denegada"`
	ClienteID string `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cadastro tomador"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type OpcoesIBSCBSNFSeIn struct {
	NBS  string `json:"nbs" jsonschema:"NBS do serviço, 9 números"`
	Data string `json:"data,omitempty" jsonschema:"data de referência AAAA-MM-DD; vazio: hoje"`
}

type ListarAtividadesServicoIn struct {
	Busca  string `json:"busca,omitempty" jsonschema:"nome, código de tributação, CNAE ou descrição"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type AtualizarAtividadeServicoIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da atividade (listar_atividades_servico)"`
	notasservico.AtividadeServicoInput
}

type GerarNFSeDeVendaIn struct {
	PedidoID string `json:"pedido_id" jsonschema:"id (uuid) da venda (listar_vendas)"`
}

type AtualizarNotaServicoIn struct {
	ID   string                        `json:"id" jsonschema:"id (uuid) da nota de serviço (listar_notas_servico)"`
	Nota notasservico.NotaServicoInput `json:"nota" jsonschema:"a nota inteira: substitui todos os dados. Em nota.versao, envie o atualizado_em lido em ver_nota_servico para recusar alteração sobre uma nota que mudou"`
}

// ArquivoNFSeIn é um XML de NFS-e dado ao MCP.
type ArquivoNFSeIn struct {
	Nome string `json:"nome,omitempty" jsonschema:"nome do arquivo, apenas para o resultado"`
	XML  string `json:"xml" jsonschema:"conteúdo do XML da NFS-e (raiz NFSe, padrão nacional)"`
}

type ImportarXMLNFSeIn struct {
	Arquivos []ArquivoNFSeIn `json:"arquivos" maxItems:"200" jsonschema:"1 a 20 XMLs de NFS-e (juntos, até 3 MiB; para lotes maiores ou .zip use a API REST)"`
	Clientes *bool           `json:"clientes,omitempty" jsonschema:"cadastrar como cliente o tomador de uma NFS-e emitida que ainda não está cadastrado (padrão: true, como na importação de NF-e)"`
	Sentido  string          `json:"sentido,omitempty" jsonschema:"auto (padrão: decide pelo CNPJ da loja), tomada (serviço contratado) ou emitida (emitida pela loja em outro sistema)"`
}

type SubstituirNFSeIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da NFS-e aprovada a substituir (listar_notas_servico)"`
	notasservico.SubstituicaoInput
}

type EnviarNFSeEmailIn struct {
	ID        string `json:"id" jsonschema:"id da nota de serviço (NFS-e aprovada)"`
	Para      string `json:"para" jsonschema:"e-mail do destinatário (em geral o do tomador)"`
	Assunto   string `json:"assunto,omitempty" jsonschema:"assunto; vazio: padrão da empresa"`
	Mensagem  string `json:"mensagem,omitempty" jsonschema:"texto do e-mail; o link da consulta pública é acrescentado"`
	AnexarPDF *bool  `json:"anexar_pdf,omitempty" jsonschema:"anexar o PDF do DANFSe (padrão: true)"`
	AnexarXML *bool  `json:"anexar_xml,omitempty" jsonschema:"anexar o XML da NFS-e (padrão: true)"`
}

const maxXMLsMCPNFSe, maxBytesMCPNFSe = 20, 3 << 20

// CriarNotaServicoIn é a entrada de criar_nota_servico, com a chave de repetição (GRAVA-77).
type CriarNotaServicoIn struct {
	notasservico.NotaServicoInput
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

func addNFSe(b *builder, d Deps) {
	b.em(acesso.IAFiscal)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	fiscalReal := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true), OpenWorldHint: num.Ptr(true)}
	def(b, &mcp.Tool{Name: "listar_opcoes_ibscbs_nfse", Description: "Lista as combinações válidas de cIndOp (indicador da operação) e cClassTrib (classificação tributária) do IBS/CBS para um NBS na data (padrão: hoje), com a descrição e o local de incidência de cada uma. Quando há mais de uma (escolha_obrigatoria), a atividade de serviço armazena a escolha padrão (ibscbs_ind_op e ibscbs_class_trib) e cada nota pode alterá-la. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in OpcoesIBSCBSNFSeIn) (notasservico.OpcoesIBSCBS, error) {
			return d.NotasServico.OpcoesIBSCBS(ctx, in.NBS, in.Data)
		})
	def(b, &mcp.Tool{Name: "listar_notas_servico", Description: "Lista as notas de serviço (NFS-e, padrão nacional) da loja com número da DPS, número da NFS-e, tomador, valor e situação (aberta, enviando, aprovada, reprovada, cancelada, denegada). 25 por página.", Annotations: ro},
		func(ctx context.Context, in ListarNotasServicoIn) (notasservico.PaginaNotasServico, error) {
			return d.NotasServico.Listar(ctx, notasservico.FiltroNotasServico{Q: in.Busca, ClienteID: in.ClienteID, De: in.De, Ate: in.Ate, Situacao: in.Situacao, Page: in.Pagina, PerPage: 0})
		})
	def(b, &mcp.Tool{Name: "ver_nota_servico", Description: "Mostra a nota de serviço completa: tomador, serviço, valores, impostos, totais, avisos de pendências para emitir, chave de acesso e retorno da Sefin.", Annotations: ro},
		func(ctx context.Context, in IDIn) (notasservico.NotaServico, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notasservico.NotaServico{}, err
			}
			return d.NotasServico.Obter(ctx, id)
		})
	def(b, &mcp.Tool{Name: "calcular_nota_servico", Description: "Calcula os totais e impostos de uma NFS-e e lista as pendências para emitir, sem salvar nada. Aceita os mesmos campos de criar_nota_servico.", Annotations: ro},
		func(ctx context.Context, in notasservico.NotaServicoInput) (notasservico.NotaServico, error) {
			return d.NotasServico.Calcular(ctx, in)
		})
	def(b, &mcp.Tool{Name: "ver_nfse_do_recebimento", Description: "Informe o id de uma conta a receber: informa se ela já tem NFS-e (nota_id e situação) e a origem prevista da nota (venda ou avulso). Não cria nada; para criar o rascunho use emitir_nfse_de_recebimento. Exige consultar NFS-e e contas a receber.", Annotations: ro},
		func(ctx context.Context, in IDIn) (notasservico.NotaDoRecebimento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notasservico.NotaDoRecebimento{}, err
			}
			return d.NotasServico.NotaDoRecebimento(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_envios_nota_servico", Description: "Lista os envios por e-mail de uma NFS-e: destinatário, data, responsável e resultado.", Annotations: ro},
		func(ctx context.Context, in IDIn) (ItensOut[notas.EnvioNota], error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ItensOut[notas.EnvioNota]{}, err
			}
			l, err := d.NotasServico.Envios(ctx, id)
			return ItensOut[notas.EnvioNota]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_eventos_nota_servico", Description: "Mostra o histórico de uma NFS-e: criação, alterações, envio à Sefin, rejeição, aprovação e cancelamento, com o responsável e a data.", Annotations: ro},
		func(ctx context.Context, in IDIn) (ItensComAvisoOut[audit.Evento], error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ItensComAvisoOut[audit.Evento]{}, err
			}
			l, aviso, err := comAviso(ctx, func(ctx context.Context) ([]audit.Evento, error) { return d.NotasServico.Eventos(ctx, id) })
			return ItensComAvisoOut[audit.Evento]{Itens: l, AvisoTeto: aviso}, err
		})
	def(b, &mcp.Tool{Name: "baixar_danfse_pdf", Description: "Gera o DANFSe (documento auxiliar da NFS-e) em A4 e devolve o nome do arquivo e o PDF em base64. Requer permissão de consulta da nota e acesso à loja.", Annotations: ro},
		func(ctx context.Context, in IDIn) (danfePDFMCPOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return danfePDFMCPOut{}, err
			}
			pdf, nome, err := d.NotasServico.DANFSePDF(ctx, id)
			if err != nil {
				return danfePDFMCPOut{}, err
			}
			return danfePDFMCPOut{Nome: nome, PDFBase64: base64.StdEncoding.EncodeToString(pdf)}, nil
		})
	def(b, &mcp.Tool{Name: "listar_atividades_servico", Description: "Lista as atividades de serviço da empresa (código de tributação nacional e municipal, NBS, CNAE, alíquota de ISS e escolha do IBS/CBS), usadas em atividade_id das notas de serviço. Ativas primeiro.", Annotations: ro},
		func(ctx context.Context, in ListarAtividadesServicoIn) (httpapi.Page[notasservico.AtividadeServico], error) {
			return d.NotasServico.ListarAtividades(ctx, httpapi.ListParams{Q: in.Busca, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "ver_atividade_servico", Description: "Mostra uma atividade de serviço: códigos, NBS, CNAE, alíquota de ISS, escolha do IBS/CBS e se está ativa.", Annotations: ro},
		func(ctx context.Context, in IDIn) (notasservico.AtividadeServico, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notasservico.AtividadeServico{}, err
			}
			return d.NotasServico.ObterAtividade(ctx, id)
		})
	def(b, &mcp.Tool{Name: "criar_atividade_servico", Description: "Cadastra uma atividade de serviço (código de tributação, NBS, CNAE, alíquota de ISS e escolha do IBS/CBS) para usar em atividade_id das notas; não altera as que já existem. Define o que as notas novas calculam, por isso o pedido aguarda a aprovação de uma pessoa. Requer escopo mcp:write e a permissão de editar as opções auxiliares do fiscal.", Annotations: escrita},
		func(ctx context.Context, in notasservico.AtividadeServicoInput) (notasservico.AtividadeServico, error) {
			return d.NotasServico.SalvarAtividade(ctx, uuid.Nil, in)
		})
	// MCP-66: alterar e excluir sempre esperam uma pessoa, como o intermediador (MCP-64); a exclusão recusa rodar fora da fila.
	def(b, &mcp.Tool{Name: "atualizar_atividade_servico", Description: "Altera uma atividade de serviço (envie todos os dados: campo omitido fica vazio, e sem ativa a atividade volta a ficar ativa). Altera o cálculo das próximas notas que a utilizarem (código de tributação, ISS, IBS/CBS). Em versao, envie o atualizado_em lido em ver_atividade_servico. Requer escopo mcp:write e a permissão de editar as opções auxiliares do fiscal; só é executada após a aprovação de uma pessoa.", Annotations: escrita},
		func(ctx context.Context, in AtualizarAtividadeServicoIn) (notasservico.AtividadeServico, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return notasservico.AtividadeServico{}, err
			}
			return d.NotasServico.SalvarAtividade(ctx, id, in.AtividadeServicoInput)
		})
	def(b, &mcp.Tool{Name: "excluir_atividade_servico", Description: "Exclui uma atividade de serviço (recusa a que está em nota de serviço: nesse caso, desative com atualizar_atividade_servico). Requer escopo mcp:write e a permissão de editar as opções auxiliares do fiscal; só é executada após a aprovação de uma pessoa.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return ExcluidoOut{}, err
			}
			return excluirAux(in.ID, func(id uuid.UUID) error { return d.NotasServico.ExcluirAtividade(ctx, id) })
		})
	def(b, &mcp.Tool{Name: "gerar_nfse_de_venda", Description: "Cria o rascunho da NFS-e com os serviços de uma venda (não transmite nada); chamar novamente devolve a nota que já existe. Para enviar à Sefin use emitir_nfse. Requer escopo mcp:write e a permissão de criar NFS-e.", Annotations: escrita},
		func(ctx context.Context, in GerarNFSeDeVendaIn) (notasservico.NotaServico, error) {
			id, err := uid(in.PedidoID, "pedido_id")
			if err != nil {
				return notasservico.NotaServico{}, err
			}
			return d.NotasServico.GerarDeVenda(ctx, id)
		})
	def(b, &mcp.Tool{Name: "atualizar_nota_servico", Description: "Atualiza o rascunho (ou a NFS-e reprovada) substituindo todos os dados; nota já enviada não é alterada. Não transmite nada: verifique os avisos devolvidos antes de usar emitir_nfse. Requer escopo mcp:write e a permissão de editar NFS-e.", Annotations: escrita},
		func(ctx context.Context, in AtualizarNotaServicoIn) (notasservico.NotaServico, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return notasservico.NotaServico{}, err
			}
			return d.NotasServico.Atualizar(ctx, id, in.Nota)
		})
	def(b, &mcp.Tool{Name: "criar_nota_servico", Description: "Cria a nota de serviço em rascunho (não transmite nada). Informe valor_servicos, descricao e codigo_tributacao (6 números) ou atividade_id; o tomador pode vir de um cliente (tomador.pessoa_id). Confira os avisos devolvidos antes de emitir. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in CriarNotaServicoIn) (notasservico.NotaServico, error) {
			ctx, err := idempotencia.ComChave(ctx, "mcp:criar-nfse", in.IdempotencyKey, in.NotaServicoInput)
			if err != nil {
				return notasservico.NotaServico{}, err
			}
			return d.NotasServico.Criar(ctx, in.NotaServicoInput)
		})
	def(b, &mcp.Tool{Name: "emitir_nfse_de_recebimento", Description: "Cria o rascunho da NFS-e de uma conta a receber (não transmite nada): se o recebimento vem de uma venda com serviços, é o rascunho da venda; se é avulso, é aberto com o cliente, o valor, a descrição e a competência dele (o serviço é escolhido na nota). Chamar novamente devolve o mesmo rascunho. Para enviar à Sefin use emitir_nfse com o nota_id devolvido. Requer escopo mcp:write e as permissões de criar e emitir NFS-e e de ver contas a receber.", Annotations: escrita},
		func(ctx context.Context, in IDIn) (notasservico.NotaDoRecebimento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notasservico.NotaDoRecebimento{}, err
			}
			return d.NotasServico.EmitirDeRecebimento(ctx, id)
		})
	def(b, &mcp.Tool{Name: "emitir_nfse", Description: "Emite a NFS-e de uma nota de serviço pelo padrão nacional (Sefin). Efeito fiscal real quando o ambiente da loja é produção: confirme com o usuário antes. Devolve a nota com a situação final: aprovada, reprovada (com o motivo) ou enviando (resultado incerto: use consultar_nfse antes de reenviar). Numa nota substituta, emitir também CANCELA a nota original: o pedido sempre aguarda a aprovação de uma pessoa, que vê qual nota deixa de ser válida. Requer escopo mcp:write.", Annotations: fiscalReal},
		func(ctx context.Context, in IDIn) (notasservico.NotaServico, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notasservico.NotaServico{}, err
			}
			return d.NotasServico.Emitir(ctx, id)
		})
	def(b, &mcp.Tool{Name: "substituir_nfse", Description: "Cria o rascunho da NFS-e substituta de uma nota aprovada (padrão nacional), com o motivo da substituição; nada é transmitido à Sefin. Só é permitido se o administrador ativou a substituição na loja. Corrija o rascunho com atualizar_nota_servico e emita com emitir_nfse: ao autorizar, a Sefin cancela a nota original, por isso essa emissão também sempre espera a aprovação de uma pessoa. Requer escopo mcp:write e as permissões de emitir e criar NFS-e; sempre espera a aprovação de uma pessoa.", Annotations: escrita},
		func(ctx context.Context, in SubstituirNFSeIn) (notasservico.NotaServico, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return notasservico.NotaServico{}, err
			}
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return notasservico.NotaServico{}, err
			}
			return d.NotasServico.Substituir(ctx, id, in.SubstituicaoInput)
		})
	// A substituta cancela outra nota ao ser emitida: nunca é liberada pela classe, e o pedido diz qual nota deixa de valer.
	ajustarPedido(b, "emitir_nfse", func(ctx context.Context, in IDIn, x *aprovacaomcp.Escrita) error {
		id, err := uid(in.ID, "id")
		if err != nil {
			return err
		}
		cancela, err := d.NotasServico.CancelaAoEmitir(ctx, id)
		if err != nil {
			return err
		}
		if cancela != "" {
			x.Titulo, x.ExigeAprovacao = "Emitir a substituta e CANCELAR a "+cancela, true
		}
		return nil
	})
	def(b, &mcp.Tool{Name: "consultar_nfse", Description: "Consulta na Sefin Nacional a situação de uma NFS-e enviada: obtém a chave de uma nota que ficou 'enviando' sem resposta e atualiza a situação. Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{OpenWorldHint: num.Ptr(true), DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in IDIn) (notasservico.NotaServico, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notasservico.NotaServico{}, err
			}
			return d.NotasServico.Consultar(ctx, id)
		})
	def(b, &mcp.Tool{Name: "importar_xml_nfse", Description: "Importa XMLs de NFS-e do padrão nacional (até 20 e 3 MiB no total): serviço tomado é incluído em Notas de compras (tipo NFS-e) e nota emitida pela loja em outro sistema é incluída em Notas de serviços como aprovada. Idempotente pela chave de acesso: reenviar devolve «duplicada». Cada arquivo tem o seu resultado (importada, duplicada ou erro com o motivo) e a verificação da assinatura. Com clientes=true (padrão) cadastra o tomador ainda não cadastrado de uma NFS-e emitida; não lança contas a pagar nem cria fornecedores. Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in ImportarXMLNFSeIn) (notasservico.ImportacaoNFSeResultado, error) {
			if len(in.Arquivos) == 0 || len(in.Arquivos) > maxXMLsMCPNFSe {
				return notasservico.ImportacaoNFSeResultado{}, apperr.InvalidMsg("Envie de 1 a 20 XMLs.")
			}
			var arqs []notas.ArquivoXML
			total := 0
			for i, a := range in.Arquivos {
				total += len(a.XML)
				nome := a.Nome
				if nome == "" {
					nome = fmt.Sprintf("nfse-%d.xml", i+1)
				}
				arqs = append(arqs, notas.ArquivoXML{Nome: nome, Conteudo: []byte(a.XML)})
			}
			if total > maxBytesMCPNFSe {
				return notasservico.ImportacaoNFSeResultado{}, apperr.InvalidMsg("Os XMLs excedem 3 MiB no MCP: envie menos arquivos por vez ou use a API REST.")
			}
			return d.NotasServico.ImportarXMLNFSe(ctx, arqs, in.Sentido, notasservico.ImportacaoNFSeOpcoes{Clientes: in.Clientes == nil || *in.Clientes})
		})
	def(b, &mcp.Tool{Name: "enviar_nfse_email", Description: "Envia ao tomador, por e-mail, a NFS-e aprovada: link da consulta pública e, por padrão, o PDF do DANFSe e o XML. Mensagem real a um cliente: confirme o destinatário com o usuário antes. Cada envio fica registrado no histórico da nota (inclusive o reenvio). Apenas NFS-e aprovada. Requer escopo mcp:write. Sempre exige aprovação de uma pessoa, mesmo com a classe em «liberar».", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), OpenWorldHint: num.Ptr(true)}},
		func(ctx context.Context, in EnviarNFSeEmailIn) (notas.EnvioNota, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.EnvioNota{}, err
			}
			return d.NotasServico.EnviarEmail(ctx, id, notas.EnvioEmailInput{Para: in.Para, Assunto: in.Assunto, Mensagem: in.Mensagem, AnexarPDF: in.AnexarPDF, AnexarXML: in.AnexarXML})
		})
	def(b, &mcp.Tool{Name: "ver_nfse_recebida", Description: "Mostra uma NFS-e recebida (nota de compra do tipo NFS-e, serviço contratado): valor do serviço, retenções de ISS, IRRF, PIS, COFINS, CSLL e INSS, valor líquido a pagar ao prestador e a conta a pagar já lançada. Para listar as NFS-e recebidas use listar_notas_compras com tipo nfse. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in IDIn) (notasservico.NFSeRecebida, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notasservico.NFSeRecebida{}, err
			}
			return d.NotasServico.ObterNFSeRecebida(ctx, id)
		})
	def(b, &mcp.Tool{Name: "lancar_conta_pagar_nfse_recebida", Description: "Lança a conta a pagar de uma NFS-e recebida pelo mesmo service do Financeiro: valor líquido (retenções descontadas), prestador como fornecedor (localizado pelo CNPJ ou cadastrado). Informe vencimento, forma_pagamento_id, conta_bancaria_id e plano_conta_id. Uma única vez por nota. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in struct {
			IDIn
			notasservico.LancarContaPagarNFSeInput
		}) (notasservico.NFSeRecebida, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notasservico.NFSeRecebida{}, err
			}
			return d.NotasServico.LancarContaPagarNFSe(ctx, id, in.LancarContaPagarNFSeInput)
		})
}
