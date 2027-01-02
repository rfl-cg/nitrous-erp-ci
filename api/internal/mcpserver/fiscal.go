package mcpserver

import (
	"context"
	"encoding/base64"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
)

type ListarNotasFiscaisIn struct {
	Modelo    int    `json:"modelo,omitempty" jsonschema:"55 para NF-e (padrão) ou 65 para NFC-e"`
	Busca     string `json:"busca,omitempty" jsonschema:"destinatário, CPF/CNPJ, natureza, número ou chave de acesso"`
	De        string `json:"de,omitempty" jsonschema:"emissão inicial AAAA-MM-DD"`
	Ate       string `json:"ate,omitempty" jsonschema:"emissão final AAAA-MM-DD"`
	Situacao  string `json:"situacao,omitempty" jsonschema:"rascunho, autorizada, cancelada, rejeitada, denegada ou inutilizada"`
	ClienteID string `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cadastro destinatário"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type ListarNotasComprasIn struct {
	Busca        string `json:"busca,omitempty" jsonschema:"chave, número ou fornecedor"`
	Situacao     string `json:"situacao,omitempty" jsonschema:"recebida, ciencia, confirmada, desconhecida ou nao_realizada"`
	Tipo         string `json:"tipo,omitempty" jsonschema:"nfe (produtos) ou nfse (serviços recebidos); vazio: todas"`
	FornecedorID string `json:"fornecedor_id,omitempty" jsonschema:"id (uuid) do fornecedor cadastrado"`
	De           string `json:"de,omitempty" jsonschema:"emissão inicial AAAA-MM-DD"`
	Ate          string `json:"ate,omitempty" jsonschema:"emissão final AAAA-MM-DD"`
	Pagina       int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

// CriarNotaFiscalIn é a entrada de criar_nota_fiscal, com a chave de repetição (GRAVA-77).
type CriarNotaFiscalIn struct {
	NotaModeloIn
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

// NotaModeloIn serve a quem calcula (calcular_nota_fiscal) e a quem grava o rascunho (criar_nota_fiscal).
type NotaModeloIn struct {
	Modelo int             `json:"modelo,omitempty" jsonschema:"55 para NF-e (padrão) ou 65 para NFC-e"`
	Nota   notas.NotaInput `json:"nota" jsonschema:"natureza_id (opcoes_fiscais), destinatário, itens (item_id e quantidade bastam) e pagamentos"`
}

type CancelarNFeIn struct {
	ID            string `json:"id" jsonschema:"id (uuid) da nota fiscal"`
	Justificativa string `json:"justificativa" jsonschema:"motivo do cancelamento, de 15 a 255 caracteres"`
}

type ConciliarNFeIn struct {
	ID   string `json:"id" jsonschema:"id (uuid) da nota fiscal que ficou aguardando conciliação (campo divergencia preenchido)"`
	Acao string `json:"acao" jsonschema:"desistir (única ação: abandona esta nota, que volta a rejeitada com outro número, e orienta cancelar a outra chave)"`
}

type OpcoesFiscaisIn struct {
	LojaID string `json:"loja_id,omitempty" jsonschema:"padrão: loja atual"`
}

type OpcoesFiscaisOut struct {
	Config          notas.FiscalConfig       `json:"config"`
	Naturezas       []notas.NaturezaOperacao `json:"naturezas"`
	Grupos          []notas.GrupoTributacao  `json:"grupos_tributacao"`
	Intermediadores []notas.Intermediador    `json:"intermediadores"`
	Recursos        notas.RecursosNFe        `json:"recursos"`
}

type danfePDFMCPOut struct {
	Nome      string `json:"nome"`
	PDFBase64 string `json:"pdf_base64" jsonschema:"Conteúdo do PDF codificado em base64"`
}

func addFiscal(b *builder, d Deps) {
	b.em(acesso.IAFiscal)
	def(b, &mcp.Tool{Name: "consultar_cadastro_sefaz", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: num.Ptr(true)}, Description: "Consulta o cadastro de ICMS pela UF do cliente, usando CNPJ ou IE e o certificado A1 da loja. Devolve sugestões de inscrição estadual, situação e indIEDest para confirmação; não altera o cliente."}, d.Fiscal.ConsultarCadastroSEFAZ)
	def(b, &mcp.Tool{Name: "diagnosticar_locais_nfe", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: num.Ptr(true)}, Description: "Consulta o cadastro de contribuintes (CCC) da UF de cada local de retirada e de entrega da NF-e e informa o que corrigir antes de emitir (CNPJ, IE ausente, inativa ou bloqueada; NT 2026.007). Não altera a nota."}, func(ctx context.Context, in struct {
		ID uuid.UUID `json:"id" jsonschema:"Id da NF-e (rascunho ou rejeitada)"`
	}) (notas.DiagnosticoLocais, error) {
		return d.Fiscal.DiagnosticarLocais(ctx, in.ID)
	})
	def(b, &mcp.Tool{Name: "checar_homologacao", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Pré-checagem BA da loja atual: A1/CSC/cadastro/permissões e status 107. Não emite documentos. Com loja_id, confere essa loja."}, func(ctx context.Context, in OpcoesFiscaisIn) (notas.ChecagemHomologacao, error) {
		return d.Fiscal.ChecarHomologacao(ctx, in.LojaID)
	})
	def(b, &mcp.Tool{Name: "rodar_homologacao", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Executa o roteiro fiscal BA na loja atual, somente tpAmb=2: NF-e, consulta, CC-e, cancelamento, NFC-e, cancelamento e distribuição (a BA dispensa a inutilização desde 11/11/2026). Consome a numeração normal; interrompe no primeiro erro e registra cada etapa. Usa o CNPJ alfanumérico de teste por padrão. somente_nfe ignora a NFC-e (loja sem CSC). Aceita CNPJ cadastrado e ativo ou CPF próprio ou autorizado."}, func(ctx context.Context, in notas.RodarHomologacaoInput) (notas.RoteiroHomologacao, error) {
		return d.Fiscal.RodarHomologacao(ctx, in)
	})
	def(b, &mcp.Tool{Name: "ver_homologacao", Description: "Mostra o último roteiro da loja atual, com os resultados e protocolos por passo.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ struct{}) (notas.EstadoHomologacao, error) {
		return d.Fiscal.ObterHomologacao(ctx)
	})
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	modelo := func(m int) int {
		if m != notas.NFCe {
			return notas.NFe
		}
		return m
	}
	def(b, &mcp.Tool{Name: "baixar_danfe_pdf", Description: "Gera o DANFE A4 da NF-e (55) ou o cupom NFC-e de 80 mm (65). Com compra=true, o id é de uma nota de compra (listar_notas_compras) e é gerado o DANFE do fornecedor, montado do XML. Devolve o nome do arquivo e o PDF em base64. Requer permissão de consulta da nota (na de compra, também a de notas de compras) e acesso à loja.", Annotations: ro},
		func(ctx context.Context, in struct {
			ID     string `json:"id" jsonschema:"ID da nota fiscal ou, com compra=true, da nota de compra"`
			Modelo int    `json:"modelo,omitempty" jsonschema:"55 para NF-e ou 65 para NFC-e; não se aplica à nota de compra"`
			Compra bool   `json:"compra,omitempty" jsonschema:"true imprime o DANFE de uma nota de compra (do fornecedor)"`
		}) (danfePDFMCPOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return danfePDFMCPOut{}, err
			}
			var arq notas.ArquivoDanfe
			if in.Compra {
				arq, err = d.Fiscal.DanfeCompraPDF(ctx, id)
			} else {
				arq, err = d.Fiscal.DanfePDF(ctx, in.Modelo, id)
			}
			if err != nil {
				return danfePDFMCPOut{}, err
			}
			return danfePDFMCPOut{Nome: arq.Nome, PDFBase64: base64.StdEncoding.EncodeToString(arq.Dados)}, nil
		})
	for _, f := range []struct {
		modelo          int
		nome, descricao string
	}{
		{notas.NFCe, "listar_contingencias_nfce", "Lista NFC-e offline pendentes da loja, com prazo de 24 horas e alerta a partir de 22 horas. Para transmitir, use emitir_nfe com modelo 65. Itens com duplicidade=true são a tentativa normal que a SEFAZ autorizou depois de substituída por contingência: a venda tem duas NFC-e autorizadas, que não devem ser transmitidas; essa original é cancelada por substituição (use cancelar_nfce_por_substituicao)."},
		{notas.NFe, "listar_contingencias_nfe", "Lista NF-e da loja que exigem ação depois de uma emissão pelo servidor reserva (SVC): a tentativa normal ainda sem conclusão (consulte-a com consultar_nfe; não a transmita) e, com duplicidade=true, a que a SEFAZ autorizou junto com a nota do servidor reserva: cancele a que não acompanhou a mercadoria."},
	} {
		def(b, &mcp.Tool{Name: f.nome, Description: f.descricao, Annotations: ro}, func(ctx context.Context, in ListarNotasFiscaisIn) (notas.FilaContingencia, error) {
			return d.Fiscal.Contingencias(ctx, f.modelo, notas.FiltroContingencias{Q: in.Busca, ClienteID: in.ClienteID, De: in.De, Ate: in.Ate, Situacao: in.Situacao, Page: in.Pagina, PerPage: 0})
		})
	}
	def(b, &mcp.Tool{Name: "listar_notas_fiscais", Description: "Lista NF-e (55) ou NFC-e (65) da loja com número, destinatário, natureza, valor e situação (rascunho, autorizada…); com_alerta marca a autorizada com alerta da SEFAZ (cStat 120). 25 por página. A emissão e o cancelamento têm ferramentas próprias (emitir_nfe, cancelar_nfe).", Annotations: ro},
		func(ctx context.Context, in ListarNotasFiscaisIn) (notas.PaginaNotasFiscais, error) {
			return d.Fiscal.Listar(ctx, modelo(in.Modelo), notas.FiltroNotas{Q: in.Busca, ClienteID: in.ClienteID, De: in.De, Ate: in.Ate, Situacao: in.Situacao, Page: in.Pagina, PerPage: 0})
		})
	def(b, &mcp.Tool{Name: "ver_nota_fiscal", Description: "Mostra a nota fiscal completa: destinatário, itens com CFOP, NCM e impostos calculados, transporte, pagamentos, totais, avisos pendentes e chave/protocolo quando emitida. Na nota autorizada com alerta da SEFAZ (cStat 120), com_alerta=true e alertas_sefaz traz os avisos (até 5); a situação continua autorizada.", Annotations: ro},
		func(ctx context.Context, in IDIn) (notas.NotaFiscal, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			return d.Fiscal.ObterPorID(ctx, id)
		})
	def(b, &mcp.Tool{Name: "ver_financeiro_da_nota", Description: "Informa se a nota fiscal já tem contas no financeiro: a nota avulsa lança as próprias (origem nota; saída a receber, entrada a pagar) e a de uma venda usa as contas da venda. Devolve origem e origem_id para filtrar as listas de contas (listar_contas_a_receber / listar_contas_a_pagar), a quantidade de contas e se é possível gerar. Gerar é feito pela tela: nenhuma ferramenta lança o financeiro da nota.", Annotations: ro},
		func(ctx context.Context, in IDIn) (notas.NotaFinanceiro, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.NotaFinanceiro{}, err
			}
			return d.Fiscal.FinanceiroDaNota(ctx, 0, id)
		})
	def(b, &mcp.Tool{Name: "calcular_nota_fiscal", Description: "Calcula os impostos e os totais de uma nota (ICMS, IPI, PIS, COFINS, ST, IBS/CBS informativo e, na loja do Simples em «emitir» a partir de 2027, o gTribSN) sem gravar nada. Use opcoes_fiscais para pegar o natureza_id. Cada item aceita atividade_sn (cAtivSN da NT 2026.005: 01, 02, 03, 04 ou 90; vazio: automática, com 90 sugerido em devolução, transferência, remessa e bonificação a partir de 2027) e devolve atividade_sn_nota, o código que vai ao XML.", Annotations: ro},
		func(ctx context.Context, in NotaModeloIn) (notas.NotaFiscal, error) {
			return d.Fiscal.Calcular(ctx, modelo(in.Modelo), in.Nota)
		})
	def(b, &mcp.Tool{Name: "explicar_ibscbs", Description: "Explica o cálculo do IBS e da CBS (Reforma Tributária) de um item com as regras e tabelas abertas da Receita Federal: alíquotas na data, redução, diferimento, memória de cálculo e fundamentação legal. Valida CST × cClassTrib × NCM/NBS e o tipo de documento. Em 2026 as alíquotas são as de teste (CBS 0,9% e IBS 0,1%). A partir de 2027 o PIS e a Cofins não existem mais e a alíquota deixada em branco é a oficial publicada (2027: CBS 10,4% e IBS 0,05% da UF + 0,05% do município; a CBS de 2028 ainda não foi publicada). Nada é gravado.", Annotations: ro},
		func(ctx context.Context, in notas.ExplicarIBSCBSInput) (notas.ExplicacaoIBSCBS, error) {
			return d.Fiscal.ExplicarIBSCBS(ctx, in)
		})
	def(b, &mcp.Tool{Name: "explicar_rejeicao_sefaz", Description: "Explica um código de rejeição (cStat) da SEFAZ para NF-e e NFC-e: causa em português, como corrigir no Nitrous, se é possível tentar novamente sem alterar nada e a fonte oficial (MOC 7.0). Abrange apenas as rejeições mais comuns: código fora do catálogo retorna com conhecida=false (use o texto original da SEFAZ em ver_nota_fiscal.motivo). A nota rejeitada de ver_nota_fiscal já inclui o mesmo em rejeicao.", Annotations: ro},
		func(ctx context.Context, in struct {
			CStat int `json:"cstat" minimum:"0" maximum:"999" doc:"Código de retorno (cStat) da SEFAZ, ex.: 204"`
		}) (notas.ResultadoRejeicaoSefaz, error) {
			return d.Fiscal.ExplicarRejeicao(ctx, in.CStat)
		})
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "gerar_nfe_devolucao", Description: "Gera ou recupera o rascunho ativo de NF-e de uma devolução registrada de venda ou compra. Não transmite à SEFAZ.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in struct {
			ID   string `json:"id" jsonschema:"ID da devolução"`
			Tipo string `json:"tipo" jsonschema:"venda ou compra"`
		}) (notas.NotaFiscal, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			return d.Fiscal.GerarDeDevolucao(ctx, notas.GerarNFeDevolucaoInput{ID: id, Tipo: in.Tipo})
		})
	def(b, &mcp.Tool{Name: "emitir_nfe", Description: "Emite a nota fiscal (NF-e 55 ou NFC-e 65) em rascunho ou rejeitada: assina com o certificado da loja e envia à SEFAZ. O retorno fiscal (autorizada, rejeitada ou denegada, com protocolo e motivo) é retornado na própria nota; erros de validação são retornados como erro e a nota permanece inalterada. Usa o ambiente configurado na loja (em produção a nota tem valor fiscal). Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in IDIn) (notas.NotaFiscal, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			n, err := d.Fiscal.ObterPorID(ctx, id)
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			return d.Fiscal.Emitir(ctx, n.Modelo, id)
		})
	def(b, &mcp.Tool{Name: "emitir_nfe_contingencia_svc", Description: "Emite uma NF-e (55) pelo servidor de contingência da SEFAZ (SVC-AN ou SVC-RS, NT 2013.007). Apenas quando a SEFAZ da UF não responde e a SVC está ativa; a empresa precisa ter vinculado a chave em Fiscal › Impostos e certificado › Configurações (desativada por padrão). Exige justificativa de 15 a 256 caracteres (incluída no XML e no DANFE) e confirmar=true. Se o envio normal foi feito sem resposta, a nota é emitida com outro número e a tentativa anterior fica pendente de conciliação. Nunca use por conta própria: confirme com o usuário. Requer escopo mcp:write e a permissão de emitir.", Annotations: escrita},
		func(ctx context.Context, in EmitirSVCIn) (notas.NotaFiscal, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			// como na emissão normal: a ferramenta devolve a nota, então quem pede precisa poder vê-la
			if _, err := d.Fiscal.ObterPorID(ctx, id); err != nil {
				return notas.NotaFiscal{}, err
			}
			return d.Fiscal.EmitirSVC(ctx, id, notas.EmissaoSVCInput{Justificativa: in.Justificativa, Confirmar: in.Confirmar})
		})
	def(b, &mcp.Tool{Name: "gerar_notas_em_lote", Description: "Gera e emite a NF-e (55) ou a NFC-e (65) de várias vendas de uma vez. A fila roda no servidor, uma venda por vez por loja (na ordem da numeração), pelos mesmos caminhos da nota avulsa; a falha de uma venda não interrompe as demais. Venda que já tem nota ativa é ignorada (sem duplicar). Devolve o lote imediatamente (status pendente/executando): acompanhe com ver_lote_notas. Com emitir=false, apenas cria os rascunhos. Usa o ambiente da loja (em produção cada nota tem valor fiscal): confirme com o usuário. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in GerarNotasLoteIn) (notas.LoteNotas, error) {
			ids := make([]uuid.UUID, 0, len(in.PedidoIDs))
			for _, raw := range in.PedidoIDs {
				id, err := uid(raw, "pedido_ids")
				if err != nil {
					return notas.LoteNotas{}, err
				}
				ids = append(ids, id)
			}
			return d.Fiscal.CriarLoteNotas(ctx, notas.LoteNotasInput{Modelo: in.Modelo, PedidoIDs: ids, Emitir: in.Emitir})
		})
	def(b, &mcp.Tool{Name: "ver_lote_notas", Description: "Mostra o andamento de um lote de emissão: situação, contagens e o resultado de cada venda (autorizada, gerada, rejeitada com o motivo, pulada, cancelada) com a nota de cada uma.", Annotations: ro},
		func(ctx context.Context, in IDIn) (notas.LoteNotas, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.LoteNotas{}, err
			}
			return d.Fiscal.ObterLoteNotas(ctx, id)
		})
	def(b, &mcp.Tool{Name: "cancelar_lote_notas", Description: "Cancela as vendas de um lote que ainda não foram processadas; a venda que está sendo enviada à SEFAZ termina. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (notas.LoteNotas, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.LoteNotas{}, err
			}
			return d.Fiscal.CancelarLoteNotas(ctx, id)
		})
	def(b, &mcp.Tool{Name: "repetir_lote_notas", Description: "Tenta novamente as vendas rejeitadas de um lote terminado (e as que um reinício deixou pendentes). Corrija a causa antes (o motivo está em ver_lote_notas). Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in IDIn) (notas.LoteNotas, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.LoteNotas{}, err
			}
			return d.Fiscal.RepetirLoteNotas(ctx, id)
		})
	def(b, &mcp.Tool{Name: "conferir_nota_antes_de_emitir", Description: "Verifica a nota (rascunho ou rejeitada) ANTES de emitir, sem salvar nada e sem comunicar com a SEFAZ: lista cada problema com o campo, a correção, o cStat que evita e a fonte oficial. gravidade erro = a SEFAZ sempre rejeita (a emissão é bloqueada); aviso = permite prosseguir. pode_emitir é verdadeiro quando não há erro. É a mesma verificação que a emissão faz automaticamente antes de assinar.", Annotations: ro},
		func(ctx context.Context, in IDIn) (notas.ConferenciaEmissao, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.ConferenciaEmissao{}, err
			}
			n, err := d.Fiscal.ObterPorID(ctx, id)
			if err != nil {
				return notas.ConferenciaEmissao{}, err
			}
			return d.Fiscal.ConferirAntesDeEmitir(ctx, n.Modelo, id)
		})
	def(b, &mcp.Tool{Name: "consultar_nfe", Description: "Consulta a situação da nota na SEFAZ pela chave de acesso (cStat, motivo e protocolo). Se a SEFAZ confirma uma autorização ou cancelamento que a nota ainda não registrava, a nota é atualizada (por isso exige escopo mcp:write e a permissão de emitir).", Annotations: escrita},
		func(ctx context.Context, in IDIn) (notas.ConsultaNota, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.ConsultaNota{}, err
			}
			n, err := d.Fiscal.ObterPorID(ctx, id)
			if err != nil {
				return notas.ConsultaNota{}, err
			}
			return d.Fiscal.Consultar(ctx, n.Modelo, id)
		})
	def(b, &mcp.Tool{Name: "emitir_mdfe", Description: "Emite o MDF-e (modelo 58, modal rodoviário) da carga de entrega: monta as NF-e autorizadas da carga por município de descarregamento, assina com o certificado da loja, valida pelo XSD oficial e transmite à SEFAZ. SOMENTE HOMOLOGAÇÃO nesta versão (sem valor fiscal). Informe a carga (entrega_id) e o veículo de tração (veiculo_id, do cadastro de veículos do MDF-e); o condutor padrão é o entregador da carga e o peso vem dos itens. Erros de validação são retornados como erro; a resposta da SEFAZ (autorizado ou rejeitado, com protocolo e motivo) é retornada no próprio manifesto. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in notas.MDFeEmitirInput) (notas.MDFeDocumento, error) {
			return d.Fiscal.EmitirMDFe(ctx, in)
		})
	def(b, &mcp.Tool{Name: "consultar_mdfe", Description: "Consulta o MDF-e na SEFAZ pela chave de acesso e ATUALIZA o manifesto no Nitrous: confirma a autorização cuja resposta se perdeu e registra encerramento ou cancelamento feitos fora do sistema (por isso salva e exige escopo mcp:write e a permissão de emitir MDF-e). Devolve o manifesto com as NF-e e os eventos. Para apenas listar o que está aberto na SEFAZ, use consultar_mdfe_nao_encerrados.", Annotations: escrita},
		func(ctx context.Context, in IDIn) (notas.MDFeDocumento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.MDFeDocumento{}, err
			}
			return d.Fiscal.ConsultarMDFe(ctx, id)
		})
	def(b, &mcp.Tool{Name: "consultar_mdfe_nao_encerrados", Description: "Consulta na SEFAZ os MDF-e do CNPJ da loja ainda não encerrados (MDFeConsNaoEnc) e reconhece os emitidos pelo Nitrous. Apenas alerta: não altera nada; o encerramento é feito pelo usuário (ação «Encerrar» do manifesto). A SEFAZ rejeita novos manifestos da mesma placa enquanto houver um aberto. Apenas homologação nesta versão.", Annotations: ro},
		func(ctx context.Context, in struct {
			LojaID string `json:"loja_id,omitempty" jsonschema:"ID da loja; vazio usa a loja atual"`
		}) (notas.MDFeNaoEncerrados, error) {
			return d.Fiscal.NaoEncerradosMDFe(ctx, in.LojaID)
		})
	def(b, &mcp.Tool{Name: "conciliar_nfe", Description: "Resolve uma nota aguardando por chave divergente (a SEFAZ já tem a numeração com OUTRA chave: ver_nota_fiscal exibe divergencia.chave_sefaz). Única ação disponível pelo MCP: desistir (adotar a outra chave só está disponível na tela, por sessão de usuário). A nota volta a rejeitada (editável), recebe o próximo número livre (o anterior fica consumido) e a resposta orienta cancelar a outra chave no emissor que a autorizou. Requer escopo mcp:write e a permissão de emitir.", Annotations: escrita},
		func(ctx context.Context, in ConciliarNFeIn) (notas.ResultadoConciliacao, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.ResultadoConciliacao{}, err
			}
			n, err := d.Fiscal.ObterPorID(ctx, id)
			if err != nil {
				return notas.ResultadoConciliacao{}, err
			}
			return d.Fiscal.Conciliar(ctx, n.Modelo, id, notas.ConciliacaoInput{Acao: in.Acao})
		})
	def(b, &mcp.Tool{Name: "cancelar_nfe", Description: "Cancela uma nota autorizada (evento de cancelamento enviado à SEFAZ; não pode ser desfeito). Exige justificativa de 15 a 255 caracteres e prazo (24 h por padrão). Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in CancelarNFeIn) (notas.NotaFiscal, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			n, err := d.Fiscal.ObterPorID(ctx, id)
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			return d.Fiscal.Cancelar(ctx, n.Modelo, id, in.Justificativa)
		})
	def(b, &mcp.Tool{Name: "listar_vinculos_pagamento_nota", Description: "Lista os eventos de vínculo de pagamento (110300, NT 2026.006) de uma nota autorizada, com a transação, o protocolo e o cancelamento (110001) de cada um. status pendente = a SEFAZ não confirmou a resposta (use conferir_vinculo_pagamento_nota).", Annotations: ro},
		func(ctx context.Context, in struct {
			ID string `json:"id" jsonschema:"id (uuid) da nota fiscal"`
		}) ([]notas.VinculoPagamentoEvento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return nil, err
			}
			n, err := d.Fiscal.ObterPorID(ctx, id)
			if err != nil {
				return nil, err
			}
			return d.Fiscal.VinculosPagamento(ctx, n.Modelo, id)
		})
	def(b, &mcp.Tool{Name: "vincular_pagamento_nota", Description: "Vincula uma transação de pagamento (listar_transacoes_pagamento) a uma nota já AUTORIZADA, enviando o evento 110300 à SEFAZ. Aplica-se apenas com «vincular_pagamento» ativado na loja (split payment, 2027). A transação não pode estar em outra nota. Requer aprovação humana e escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in struct {
			ID          string `json:"id" jsonschema:"id (uuid) da nota fiscal autorizada"`
			TransacaoID string `json:"transacao_id" jsonschema:"id (uuid) da transação de pagamento"`
		}) (notas.VinculoPagamentoEvento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.VinculoPagamentoEvento{}, err
			}
			tr, err := uid(in.TransacaoID, "transacao_id")
			if err != nil {
				return notas.VinculoPagamentoEvento{}, err
			}
			n, err := d.Fiscal.ObterPorID(ctx, id)
			if err != nil {
				return notas.VinculoPagamentoEvento{}, err
			}
			return d.Fiscal.VincularPagamento(ctx, n.Modelo, id, tr)
		})
	def(b, &mcp.Tool{Name: "cancelar_vinculo_pagamento_nota", Description: "Cancela UM vínculo de pagamento registrado (evento 110001 sobre o 110300), sem alterar os demais nem a nota. Use o id do vínculo de listar_vinculos_pagamento_nota. Requer aprovação humana e escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in struct {
			ID        string `json:"id" jsonschema:"id (uuid) da nota fiscal"`
			VinculoID string `json:"vinculo_id" jsonschema:"id (uuid) do vínculo (evento 110300) na lista da nota"`
		}) (notas.VinculoPagamentoEvento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.VinculoPagamentoEvento{}, err
			}
			vid, err := uid(in.VinculoID, "vinculo_id")
			if err != nil {
				return notas.VinculoPagamentoEvento{}, err
			}
			n, err := d.Fiscal.ObterPorID(ctx, id)
			if err != nil {
				return notas.VinculoPagamentoEvento{}, err
			}
			return d.Fiscal.CancelarVinculoPagamento(ctx, n.Modelo, id, vid)
		})
	def(b, &mcp.Tool{Name: "conferir_vinculo_pagamento_nota", Description: "Resolve um evento de vínculo (ou de cancelamento do vínculo) que ficou pendente por resposta perdida: consulta a nota na SEFAZ e registra o evento com o protocolo, ou o libera para novo envio se a SEFAZ não o tem. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in struct {
			ID        string `json:"id" jsonschema:"id (uuid) da nota fiscal"`
			VinculoID string `json:"vinculo_id" jsonschema:"id (uuid) do vínculo (evento 110300) pendente"`
		}) (notas.VinculoPagamentoEvento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.VinculoPagamentoEvento{}, err
			}
			vid, err := uid(in.VinculoID, "vinculo_id")
			if err != nil {
				return notas.VinculoPagamentoEvento{}, err
			}
			n, err := d.Fiscal.ObterPorID(ctx, id)
			if err != nil {
				return notas.VinculoPagamentoEvento{}, err
			}
			return d.Fiscal.ConferirVinculoPagamento(ctx, n.Modelo, id, vid)
		})
	def(b, &mcp.Tool{Name: "cancelar_nfce_por_substituicao", Description: "Envia o evento 110112 para cancelar a NFC-e original quando outra NFC-e autorizada em contingência offline cobriu a mesma operação. Requer aprovação humana.", Annotations: destrutiva},
		func(ctx context.Context, in struct {
			ID            string `json:"id" jsonschema:"id (uuid) da nota fiscal"`
			SubstitutaID  string `json:"substituta_id" jsonschema:"id (uuid) da nota fiscal substituta"`
			Justificativa string `json:"justificativa" jsonschema:"Motivo do cancelamento, de 15 a 255 caracteres"`
		}) (notas.NotaFiscal, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			substituta, err := uid(in.SubstitutaID, "substituta_id")
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			return d.Fiscal.CancelarPorSubstituicao(ctx, id, notas.CancelamentoSubstituicaoInput{SubstitutaID: substituta, Justificativa: in.Justificativa})
		})
	def(b, &mcp.Tool{Name: "manifestar_nota_compra", Description: "Envia manifestação do destinatário à SEFAZ. Confirmação, desconhecimento e operação não realizada são definitivos. Requer mcp:write.", Annotations: escrita}, func(ctx context.Context, in struct {
		ID            string `json:"id" jsonschema:"id (uuid) da nota de compra"`
		Tipo          string `json:"tipo" jsonschema:"Evento do destinatário; valores: ciencia (210210), confirmacao (210200), desconhecimento (210220), nao_realizada (210240). Envie o nome, não o código"`
		Justificativa string `json:"justificativa,omitempty" jsonschema:"Obrigatória (15 a 255 caracteres) na operação não realizada"`
	}) (notas.NotaCompra, error) {
		id, err := uid(in.ID, "id")
		if err != nil {
			return notas.NotaCompra{}, err
		}
		return d.Fiscal.Manifestar(ctx, id, notas.ManifestacaoInput{Tipo: in.Tipo, Justificativa: in.Justificativa})
	})
	def(b, &mcp.Tool{Name: "consultar_compras_sefaz", Description: "Consulta documentos destinados ao CNPJ da loja por NSU. Respeita a espera da SEFAZ. Requer mcp:write.", Annotations: escrita}, func(ctx context.Context, in struct{}) (notas.ResultadoDistribuicao, error) {
		return d.Fiscal.ConsultarComprasSEFAZ(ctx)
	})
	def(b, &mcp.Tool{Name: "consulta_automatica_compras", Description: "Situação da consulta automática das notas de compras da loja atual: se está ativada, o intervalo entre as consultas, a última execução, o resultado, a quantidade de falhas consecutivas (a terceira avisa no sino) e se a ciência automática está ativada. Ative ou desative em Fiscal › Impostos e certificado › Configurações.", Annotations: ro}, func(ctx context.Context, in struct{}) (notas.ConsultaAutomatica, error) {
		return d.Fiscal.ConsultaAutomaticaCompras(ctx)
	})
	def(b, &mcp.Tool{Name: "listar_notas_compras", Description: "Lista as notas de compras (XML de NF-e de fornecedores) com fornecedor, valor, manifestação do destinatário e a compra vinculada.", Annotations: ro},
		func(ctx context.Context, in ListarNotasComprasIn) (notas.PaginaNotasCompras, error) {
			return d.Fiscal.ListarNotasCompras(ctx, notas.FiltroNotasCompras{Q: in.Busca, PessoaID: in.FornecedorID, Situacao: in.Situacao, Tipo: in.Tipo, De: in.De, Ate: in.Ate, Page: in.Pagina, PerPage: 0})
		})
	def(b, &mcp.Tool{Name: "receber_xml_nota_compra", Description: "Recebe o nfeProc autorizado (protocolo com situação 100 ou 150) de uma NF-e de fornecedor e a coloca em Notas de compras. No MCP, o XML deve ter até 3 MiB e o corpo JSON-RPC até 4 MiB, incluindo escapes JSON. Pela API REST, o XML pode ter até 5 MiB. Idempotente pela chave de acesso: reenviar o mesmo XML devolve a nota existente (criada=false); a mesma chave com outro XML dá conflito. Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in ReceberXMLCompraIn) (notas.NotaCompraRecebida, error) {
			if len(in.XML) > 3<<20 {
				return notas.NotaCompraRecebida{}, apperr.InvalidMsg("O XML excede 3 MiB no MCP.")
			}
			return d.Fiscal.ReceberXMLNotaCompra(ctx, in.Nome, []byte(in.XML))
		})
	def(b, &mcp.Tool{Name: "obter_dados_empresa", Description: "Dados cadastrais da empresa por loja, incluindo inscrições ST apenas cadastrais.", Annotations: ro}, func(ctx context.Context, in OpcoesFiscaisIn) (notas.EmpresaDados, error) {
		loja, err := uidOpcional(in.LojaID, "loja_id")
		if err != nil {
			return notas.EmpresaDados{}, err
		}
		return d.Fiscal.ObterEmpresa(ctx, loja)
	})
	def(b, &mcp.Tool{Name: "opcoes_fiscais", Description: "Configuração fiscal da loja (regime, ambiente, série, opção de valor líquido, versão do QR da NFC-e, ID do token e presença de CSC por ambiente, trava do servidor e pendências; o CSC e o certificado nunca são devolvidos), naturezas de operação (com padrões da empresa e por loja) e grupos de tributação.", Annotations: ro},
		func(ctx context.Context, in OpcoesFiscaisIn) (OpcoesFiscaisOut, error) {
			var out OpcoesFiscaisOut
			var err error
			lp := httpapi.ListParams{Page: 1, PerPage: 500}
			var loja = in.LojaID
			lojaID, err := uidOpcional(loja, "loja_id")
			if err != nil {
				return out, err
			}
			cfg, err := d.Fiscal.ObterConfig(ctx, lojaID)
			if err != nil {
				return out, err
			}
			out.Config = cfg
			nat, err := d.Fiscal.ListarNaturezas(ctx, notas.FiltroNaturezas{ListParams: lp, LojaID: loja})
			if err != nil {
				return out, err
			}
			out.Naturezas = nat.Items
			gr, err := d.Fiscal.ListarGrupos(ctx, lp)
			if err != nil {
				return out, err
			}
			out.Grupos = gr.Items
			inter, err := d.Fiscal.ListarIntermediadores(ctx, lp)
			if err != nil {
				return out, err
			}
			out.Intermediadores = inter.Items
			out.Recursos, err = d.Fiscal.RecursosNFe(ctx)
			return out, err
		})
	def(b, &mcp.Tool{Name: "listar_intermediadores", Description: "Lista os intermediadores da transação cadastrados em Fiscal (marketplace, plataforma de delivery): nome, CNPJ e identificador no intermediador. Use o id em intermediador_id da nota fiscal com ind_intermed 1.", Annotations: ro},
		func(ctx context.Context, in struct {
			Busca  string `json:"busca,omitempty" jsonschema:"nome, CNPJ ou identificador"`
			Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
		}) (httpapi.Page[notas.Intermediador], error) {
			return d.Fiscal.ListarIntermediadores(ctx, httpapi.ListParams{Q: in.Busca, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "criar_intermediador", Description: "Cadastra um intermediador da transação (marketplace, plataforma de delivery) em Fiscal, para informar na NF-e e na NFC-e (grupo infIntermed). Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in notas.IntermediadorInput) (notas.Intermediador, error) {
			return d.Fiscal.SalvarIntermediador(ctx, uuid.Nil, in)
		})
	def(b, &mcp.Tool{Name: "listar_transacoes_pagamento", Description: "Lista as transações de pagamento (Pix dinâmico, boleto, TED) iniciadas antes da nota, que o grupo YC (vínculo de pagamento, NT 2026.006) inclui no XML da NF-e e da NFC-e. Use o id em transacao_id do pagamento da nota.", Annotations: ro},
		func(ctx context.Context, in struct {
			Busca    string `json:"busca,omitempty" jsonschema:"identificador da transação ou CNPJ do recebedor"`
			Situacao string `json:"situacao,omitempty" jsonschema:"livre (em nenhuma nota) ou vinculada; vazio: todas"`
			De       string `json:"de,omitempty" jsonschema:"criadas a partir do dia (AAAA-MM-DD)"`
			Ate      string `json:"ate,omitempty" jsonschema:"criadas até o dia (AAAA-MM-DD)"`
			Pagina   int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
		}) (httpapi.Page[notas.TransacaoPagamento], error) {
			return d.Fiscal.ListarTransacoesPagamento(ctx, notas.FiltroTransacoesPagamento{ListParams: httpapi.ListParams{Q: in.Busca, Page: in.Pagina}, Situacao: in.Situacao, De: in.De, Ate: in.Ate})
		})
	def(b, &mcp.Tool{Name: "criar_transacao_pagamento", Description: "Registra uma transação de pagamento iniciada antes da nota (Pix do banco por banco_api_pix_id, boleto, TED) com o identificador no prestador, o meio do IT 2026.001 e o recebedor, para vincular ao pagamento da nota (grupo YC). Cartão não é aceito. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in notas.TransacaoPagamentoInput) (notas.TransacaoPagamento, error) {
			return d.Fiscal.CriarTransacaoPagamento(ctx, in)
		})
	def(b, &mcp.Tool{Name: "salvar_simples_rtc", Description: "Atualiza o regime do IBS/CBS e a atividade do Simples para NF-e e NFC-e da loja, e o regime de lucro (presumido ou real) que decide as datas de IRPJ e CSLL do calendário de obrigações. Use opcoes_fiscais para consultar os valores atuais. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in struct {
			OpcoesFiscaisIn
			notas.SimplesRTCInput
		}) (notas.FiscalConfig, error) {
			//uid:ok campo opcional: vazio é aceito, malformado vira erro por campo com texto próprio
			loja, err := uuid.Parse(in.LojaID)
			if in.LojaID != "" && err != nil {
				return notas.FiscalConfig{}, apperr.Invalid(map[string]string{"loja_id": "Informe um identificador de loja válido."})
			}
			return d.Fiscal.SalvarSimplesRTC(ctx, loja, in.SimplesRTCInput)
		})
	def(b, &mcp.Tool{Name: "salvar_numeracao_producao", Description: "Salva a série em uso e o próximo número de PRODUÇÃO da NF-e e da NFC-e da loja (continuação do sistema anterior), sem alterar o ambiente. O número nunca fica abaixo do que a série já usou. Use opcoes_fiscais para consultar os valores atuais. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in struct {
			OpcoesFiscaisIn
			notas.NumeracaoProducaoInput
		}) (notas.FiscalConfig, error) {
			loja, err := uidOpcional(in.LojaID, "loja_id")
			if err != nil {
				return notas.FiscalConfig{}, err
			}
			return d.Fiscal.SalvarNumeracaoProducao(ctx, loja, in.NumeracaoProducaoInput)
		})
}

type ReceberXMLCompraIn struct {
	XML  string `json:"xml" jsonschema:"conteúdo do XML da NF-e autorizada (nfeProc) do fornecedor"`
	Nome string `json:"nome,omitempty" jsonschema:"nome do arquivo, apenas para o registro"`
}

// GerarNotasLoteIn é a entrada de gerar_notas_em_lote (ids como texto, como nas outras ferramentas).
// EmitirSVCIn pede a emissão de uma NF-e pelo servidor de contingência.
type EmitirSVCIn struct {
	ID            string `json:"id" jsonschema:"ID da NF-e em rascunho ou rejeitada"`
	Justificativa string `json:"justificativa" jsonschema:"motivo da contingência, de 15 a 256 caracteres"`
	Confirmar     bool   `json:"confirmar" jsonschema:"true apenas após o usuário confirmar a emissão pelo servidor reserva"`
}

type GerarNotasLoteIn struct {
	Modelo    int      `json:"modelo" jsonschema:"55 (NF-e) ou 65 (NFC-e)"`
	PedidoIDs []string `json:"pedido_ids" maxItems:"1000" jsonschema:"ids (uuid) das vendas, até 200"`
	Emitir    *bool    `json:"emitir,omitempty" jsonschema:"padrão true: gera e envia à SEFAZ; false: apenas cria os rascunhos"`
}
