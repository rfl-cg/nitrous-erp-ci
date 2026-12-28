package exportacao

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/segredo"
)

// coluna é uma coluna do CSV: o título, a expressão SQL que a calcula (já devolve texto, no formato do Brasil) e o que ela significa
// (vai para o dicionário do LEIAME).
type coluna struct{ titulo, expr, desc string }

func txt(titulo, expr, desc string) coluna {
	return coluna{titulo, "coalesce((" + expr + ")::text, '')", desc}
}

// num escreve o número com vírgula decimal, como as planilhas do cadastro e dos itens.
func num(titulo, expr, desc string) coluna {
	return coluna{titulo, "replace(coalesce((" + expr + ")::text, ''), '.', ',')", desc}
}

func dat(titulo, expr, desc string) coluna {
	return coluna{titulo, "coalesce(to_char(" + expr + ", 'DD/MM/YYYY'), '')", desc}
}

// dh escreve data e hora no horário de Brasília.
func dh(titulo, expr, desc string) coluna {
	return coluna{titulo, "coalesce(to_char((" + expr + ") AT TIME ZONE 'America/Sao_Paulo', 'DD/MM/YYYY HH24:MI'), '')", desc}
}

func sn(titulo, expr, desc string) coluna {
	return coluna{titulo, "CASE WHEN (" + expr + ") THEN 'Sim' ELSE 'Não' END", desc}
}

// entidade é um arquivo CSV montado direto do banco, linha a linha (sem juntar tudo na memória). As leituras rodam sob RLS: só a
// empresa de quem pediu.
type entidade struct {
	arquivo string // caminho dentro do ZIP
	desc    string // o que o arquivo traz (LEIAME)
	from    string
	where   string
	ordem   string
	colunas []coluna
}

func (e entidade) cabecalho() []string {
	h := make([]string, len(e.colunas))
	for i, c := range e.colunas {
		h[i] = c.titulo
	}
	return h
}

func (e entidade) sql() string {
	exprs := make([]string, len(e.colunas))
	for i, c := range e.colunas {
		exprs[i] = c.expr
	}
	q := "SELECT " + strings.Join(exprs, ", ") + " FROM " + e.from
	if e.where != "" {
		q += " WHERE " + e.where
	}
	return q + " ORDER BY " + e.ordem
}

// verificarSegredos recusa uma lista de colunas que encoste em senha, chave, token ou certificado: a lista é explícita, e este é o cinto
// de segurança contra alguém acrescentar uma coluna sensível sem perceber.
func verificarSegredos(es []entidade) error {
	for _, e := range es {
		for _, n := range append([]string{e.arquivo, e.from, e.where, e.ordem}, e.cabecalho()...) {
			if segredo.Sensivel(n) {
				return fmt.Errorf("exportação: %q parece conter um segredo (em %s)", n, e.arquivo)
			}
		}
		for _, c := range e.colunas {
			if segredo.Sensivel(c.expr) {
				return fmt.Errorf("exportação: a coluna %q de %s usa um campo sensível (%s)", c.titulo, e.arquivo, c.expr)
			}
		}
	}
	return nil
}

// resultado de um arquivo gravado, para o LEIAME.
type arquivoGravado struct {
	caminho string
	desc    string
	colunas []string
	linhas  int
	descCol map[string]string // descrição por título de coluna (as dos CSV montados aqui)
}

// escrever grava o CSV da entidade no ZIP, lendo do banco em fluxo.
func (s *Service) escrever(ctx context.Context, zw *zip.Writer, e entidade) (arquivoGravado, error) {
	out := arquivoGravado{caminho: e.arquivo, desc: e.desc, colunas: e.cabecalho(), descCol: map[string]string{}}
	for _, c := range e.colunas {
		out.descCol[c.titulo] = c.desc
	}
	w, err := s.novoArquivo(zw, e.arquivo)
	if err != nil {
		return out, err
	}
	csv := planilha.NovoCSV(w)
	if err := csv.Linha(out.colunas); err != nil {
		return out, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := db.Prazo(ctx, tx, prazoLeitura, prazoLeitura); err != nil { // tabela grande: não cabe nos 60 s padrão do banco
			return err
		}
		rows, err := tx.Query(ctx, e.sql())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			vals := make([]string, len(e.colunas))
			ptrs := make([]any, len(vals))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return err
			}
			if err := csv.Linha(vals); err != nil {
				return err
			}
			out.linhas++
		}
		return rows.Err()
	})
	if err != nil {
		return out, err
	}
	return out, csv.Fechar()
}

func (s *Service) novoArquivo(zw *zip.Writer, caminho string) (io.Writer, error) {
	return s.novoArquivoComo(zw, caminho, zip.Deflate)
}

// novoArquivoComo abre um arquivo no ZIP com o método dado. Os dois-pontos do nome viram «_» (o Windows não os aceita em nome de arquivo).
func (s *Service) novoArquivoComo(zw *zip.Writer, caminho string, metodo uint16) (io.Writer, error) {
	return zw.CreateHeader(&zip.FileHeader{Name: strings.ReplaceAll(caminho, ":", "_"), Method: metodo, Modified: s.agora()})
}

var jaComprimido = regexp.MustCompile(`(?i)\.(jpe?g|png|gif|webp|heic|pdf|zip|gz|7z|rar|mp3|mp4|mov|avi|docx|xlsx|pptx)$`)

// metodoPara guarda sem comprimir o que já vem comprimido (imagens, PDF, ZIP, áudio e vídeo): gastar CPU não diminui o arquivo.
func metodoPara(mime, nome string) uint16 {
	m := strings.ToLower(mime)
	if strings.HasPrefix(m, "image/") && m != "image/svg+xml" || strings.HasPrefix(m, "video/") || strings.HasPrefix(m, "audio/") || m == "application/pdf" || m == "application/zip" || m == "application/gzip" || jaComprimido.MatchString(nome) {
		return zip.Store
	}
	return zip.Deflate
}

// entidadesDaEmpresa é a lista explícita do que sai em CSV direto do banco. Clientes, fornecedores, transportadoras, produtos e serviços
// também saem pelas exportações que já existem nas telas (cadastros.ExportarCSVCompleto e itens.ExportarCSVCompleto), e as notas pelo
// montador do pacote do contador; os arquivos «dados-completos» trazem o que essas exportações não têm (documentos, fiscal, limite de
// crédito, consentimento…). Toda coluna das tabelas lidas está aqui ou em exclusoesRevisadas (um teste confere contra o esquema).
func entidadesDaEmpresa() []entidade {
	return []entidade{
		{arquivo: "cadastros/dados-completos.csv", desc: "Todos os dados dos cadastros de clientes, fornecedores e transportadoras (ativos e inativos), além dos exportados nos outros arquivos de cadastros.",
			from: "pessoas p LEFT JOIN funcionarios v ON v.id = p.vendedor_id LEFT JOIN condicoes_pagamento cp ON cp.id = p.condicao_pagamento_id", where: "p.deleted_at IS NULL", ordem: "p.papel, p.codigo",
			colunas: []coluna{
				txt("ID", "p.id", "Identificador do cadastro."), txt("Papel", "p.papel", "cliente, fornecedor ou transportadora."), txt("Código", "p.codigo", "Código do cadastro (o mesmo dos outros arquivos de cadastros)."),
				txt("Tipo de pessoa", "p.tipo_pessoa", "PF, PJ ou EX (exterior)."), sn("Ativo", "p.ativo", "Sim quando o cadastro está ativo."),
				txt("Nome / fantasia", "p.nome", "Nome ou nome fantasia."), txt("Razão social", "p.razao_social", "Razão social."), txt("CPF/CNPJ", "p.documento", "CPF, CNPJ ou documento do exterior."),
				sn("Documento exclusivo", "p.documento_exclusivo", "Sim quando só este cadastro pode ter o documento."), txt("RG", "p.rg", "RG."), dat("Data de nascimento", "p.data_nascimento", "Data de nascimento."),
				txt("Inscrição estadual", "p.ie", "Inscrição estadual."), sn("IE isento", "p.ie_isento", "Sim quando é isento de inscrição estadual."), txt("Tipo de contribuinte", "p.tipo_contribuinte", "Indicador de IE (1, 2 ou 9)."),
				txt("Inscrição municipal", "p.im", "Inscrição municipal."), txt("Suframa", "p.suframa", "Inscrição na Suframa."), sn("Órgão público", "p.orgao_publico", "Sim quando é órgão público."),
				txt("Responsável", "p.responsavel", "Pessoa de contato."), txt("E-mail", "p.email", "E-mail."), txt("Telefone", "p.telefone", "Telefone."), txt("Celular", "p.celular", "Celular."),
				txt("Fax", "p.fax", "Fax."), txt("Site", "p.site", "Site."), txt("País", "p.pais", "País."), txt("Vendedor", "v.nome", "Vendedor do cliente."),
				num("Limite de crédito", "p.limite_credito", "Limite de crédito, em reais."), sn("Permite exceder o limite", "p.permite_exceder_limite", "Sim quando as vendas podem passar do limite."),
				txt("Condição de pagamento padrão", "cp.nome", "Condição de pagamento do cadastro."), txt("Observações", "p.observacoes", "Observações."), txt("Aviso na venda", "p.aviso_venda", "Aviso mostrado ao vender."),
				txt("Campos extras", "p.campos_extras", "Campos personalizados da empresa (JSON)."),
				txt("Consentimento de e-mail promocional", "p.promo_email_consentimento", "Situação do consentimento para receber promoções por e-mail."),
				txt("Origem do consentimento", "p.promo_email_origem", "Origem do consentimento."), dh("Consentimento em", "p.promo_email_em", "Quando o consentimento mudou."),
				dh("Cadastrado em", "p.created_at", "Quando o cadastro foi criado."), dh("Atualizado em", "p.updated_at", "Última alteração."),
			}},
		{arquivo: "cadastros/enderecos.csv", desc: "Endereços de clientes, fornecedores e transportadoras (um cadastro pode ter vários).",
			from: "pessoa_enderecos e JOIN pessoas p ON p.id = e.pessoa_id LEFT JOIN tipos_endereco te ON te.id = e.tipo_endereco_id", where: "p.deleted_at IS NULL", ordem: "p.codigo, e.ordem",
			colunas: []coluna{
				txt("Código do cadastro", "p.codigo", "Código do cliente, fornecedor ou transportadora (igual ao dos arquivos de cadastros)."),
				txt("Nome do cadastro", "p.nome", "Nome do cadastro."), txt("Tipo do endereço", "te.nome", "Entrega, cobrança etc."),
				sn("Principal", "e.principal", "Sim quando é o endereço principal."), txt("Ordem", "e.ordem", "Posição na lista de endereços."),
				txt("CEP", "e.cep", "CEP."), txt("Logradouro", "e.logradouro", "Rua, avenida etc."), txt("Número", "e.numero", "Número."),
				txt("Complemento", "e.complemento", "Complemento."), txt("Bairro", "e.bairro", "Bairro."), txt("Cidade", "e.cidade", "Cidade."), txt("UF", "e.uf", "Estado (sigla)."),
				txt("Código IBGE", "e.codigo_ibge", "Código do município no IBGE."),
			}},
		{arquivo: "cadastros/contatos.csv", desc: "Contatos (pessoas e telefones) de clientes, fornecedores e transportadoras.",
			from: "pessoa_contatos c JOIN pessoas p ON p.id = c.pessoa_id LEFT JOIN tipos_contato tc ON tc.id = c.tipo_contato_id", where: "p.deleted_at IS NULL", ordem: "p.codigo, c.ordem",
			colunas: []coluna{
				txt("Código do cadastro", "p.codigo", "Código do cliente, fornecedor ou transportadora."),
				txt("Nome do cadastro", "p.nome", "Nome do cadastro."), txt("Tipo do contato", "tc.nome", "Tipo do contato."),
				txt("Contato", "c.nome", "Nome do contato."), txt("Valor", "c.valor", "Telefone, e-mail ou o dado do contato."),
				txt("Observação", "c.observacao", "Observação do contato."), txt("Ordem", "c.ordem", "Posição na lista de contatos."),
			}},
		{arquivo: "itens/dados-completos.csv", desc: "Todos os dados dos produtos e serviços (ativos e inativos), com os campos fiscais, de lote e de embalagem que as outras planilhas não contêm.",
			from:  "itens i LEFT JOIN grupos_produtos g ON g.id = i.grupo_id LEFT JOIN unidades u ON u.id = i.unidade_id LEFT JOIN unidades uc ON uc.id = i.unidade_compra_id LEFT JOIN itens pai ON pai.id = i.pai_id",
			where: "i.deleted_at IS NULL", ordem: "i.tipo, i.codigo, i.id",
			colunas: []coluna{
				txt("ID", "i.id", "Identificador do item."), txt("Tipo", "i.tipo", "produto ou servico."), txt("Código", "i.codigo", "Código do item."), txt("Código de barras", "i.codigo_barras", "Código de barras (EAN)."),
				txt("Nome", "i.nome", "Nome do item."), txt("Grupo", "g.nome", "Grupo do item."), txt("Unidade", "u.sigla", "Unidade de venda."), txt("Unidade de compra", "uc.sigla", "Unidade de compra."),
				num("Fator de compra", "i.fator_compra", "Quantas unidades de venda tem uma de compra."), sn("Ativo", "i.ativo", "Sim quando o item está ativo."),
				sn("Movimenta estoque", "i.movimenta_estoque", "Sim quando as vendas baixam o estoque."), sn("Emite nota", "i.emite_nota", "Sim quando o item entra em nota fiscal."),
				sn("Vendido separado", "i.vendido_separado", "Sim quando pode ser vendido separadamente."), sn("Possui variações", "i.possui_variacoes", "Sim quando o item tem variações (cor, tamanho…)."),
				sn("Possui composição", "i.possui_composicao", "Sim quando é um kit."), txt("Código do item principal", "pai.codigo", "Nas variações, o código do item de origem."),
				txt("Variação", "i.variacao", "Nome da variação."), num("Comissão (%)", "i.comissao_pct", "Comissão do vendedor."), num("Custo", "i.custo", "Custo, em reais."),
				num("Despesas acessórias", "i.despesas_acessorias", "Despesas acessórias, em reais."), num("Outras despesas", "i.outras_despesas", "Outras despesas, em reais."),
				num("Custo médio", "i.custo_medio", "Custo médio, em reais."), num("Valor de venda", "i.valor_venda", "Preço de venda, em reais."),
				num("Peso bruto (kg)", "i.peso_bruto", "Peso bruto."), num("Peso líquido (kg)", "i.peso_liquido", "Peso líquido."), num("Largura (cm)", "i.largura", "Largura."),
				num("Altura (cm)", "i.altura", "Altura."), num("Comprimento (cm)", "i.comprimento", "Comprimento."), txt("Descrição", "i.descricao", "Descrição."),
				txt("NCM", "i.ncm", "NCM."), txt("CEST", "i.cest", "CEST."), txt("Origem", "i.origem", "Origem da mercadoria (0 a 8)."), txt("Código de benefício fiscal", "i.cod_beneficio", "Código de benefício fiscal."),
				txt("FCI", "i.fci", "Número da FCI."), txt("Produto específico", "i.produto_especifico", "Regra fiscal específica: nao, medicamento, veiculo, arma ou combustivel."),
				txt("Regras fiscais", "i.regras_fiscais", "Regras fiscais do item (JSON)."), txt("Dados fiscais do serviço", "i.fiscal_servico", "Dados fiscais do serviço (JSON)."),
				txt("Campos extras", "i.campos_extras", "Campos personalizados da empresa (JSON)."), txt("Localização", "i.localizacao", "Localização do produto no estoque."), sn("Estoque próprio do kit", "i.estoque_proprio_kit", "Sim quando o kit tem estoque próprio."),
				txt("Aviso na venda", "i.aviso_venda", "Aviso mostrado ao vender."), sn("Controla lote", "i.controla_lote", "Sim quando controla lote e validade."),
				txt("Alerta de lote (dias)", "i.lote_alerta_dias", "Dias de antecedência do alerta de validade."), txt("Saída de lote", "i.lote_saida", "Regra de saída dos lotes."),
				txt("Venda de lote vencido", "i.lote_vencido", "Tratamento de lote vencido."), sn("Validade obrigatória", "i.lote_validade_obrigatoria", "Sim quando o lote exige validade."),
				dh("Cadastrado em", "i.created_at", "Quando o item foi criado."), dh("Atualizado em", "i.updated_at", "Última alteração."),
			}},
		{arquivo: "vendas/pedidos.csv", desc: "Orçamentos e vendas (o pedido é um só documento: a etapa diz se ainda é orçamento ou já foi convertido em venda).",
			from: "pedidos p LEFT JOIN lojas l ON l.id = p.loja_id LEFT JOIN pessoas c ON c.id = p.cliente_id LEFT JOIN funcionarios v ON v.id = p.vendedor_id LEFT JOIN pessoas t ON t.id = p.transportadora_id" +
				" LEFT JOIN situacoes_pedido so ON so.id = p.situacao_orcamento_id LEFT JOIN situacoes_pedido sv ON sv.id = p.situacao_venda_id LEFT JOIN canais_venda cv ON cv.id = p.canal_id" +
				" LEFT JOIN centros_custo cc ON cc.id = p.centro_custo_id LEFT JOIN motivos_perda mp ON mp.id = p.motivo_perda_id LEFT JOIN condicoes_pagamento cp ON cp.id = p.condicao_pagamento_id",
			where: "p.deleted_at IS NULL", ordem: "p.created_at, p.id",
			colunas: []coluna{
				txt("ID", "p.id", "Identificador do pedido; vincula este arquivo aos itens e às parcelas."),
				txt("Etapa", "p.etapa", "orcamento ou venda."), txt("Tipo", "p.tipo", "Tipo do pedido."), txt("Origem", "p.canal_origem", "normal ou canal (pedido vindo de um canal de venda)."),
				txt("Número do orçamento", "p.numero_orcamento", "Número do orçamento (vazio se nunca foi orçamento)."),
				txt("Número da venda", "p.numero_venda", "Número da venda (vazio se ainda é orçamento)."),
				txt("Loja", "l.nome", "Loja do pedido."),
				txt("Código do cliente", "c.codigo", "Código do cliente (arquivo cadastros/clientes.csv)."), txt("Cliente", "c.nome", "Nome do cliente."),
				txt("Vendedor", "v.nome", "Vendedor."), txt("Transportadora", "t.nome", "Transportadora."), txt("Canal de venda", "cv.nome", "Canal de venda."), txt("Centro de custo", "cc.nome", "Centro de custo."),
				txt("Situação do orçamento", "so.nome", "Situação do orçamento."), txt("Situação da venda", "sv.nome", "Situação da venda."), txt("Motivo da perda", "mp.nome", "Motivo, quando o orçamento foi perdido."),
				dat("Data do orçamento", "p.data_orcamento", "Data do orçamento."), dat("Data da venda", "p.data_venda", "Data da venda."),
				txt("Validade", "p.validade", "Validade do orçamento, como digitada."), dat("Validade até", "p.validade_ate", "Até quando o orçamento vale."), dat("Prazo de entrega", "p.prazo_entrega", "Prazo de entrega."),
				txt("Aos cuidados de", "p.aos_cuidados", "Aos cuidados de."), txt("Introdução", "p.introducao", "Texto de introdução do orçamento."),
				txt("Endereço de entrega", "p.endereco_entrega", "Endereço de entrega (JSON)."),
				num("Total dos produtos", "p.total_produtos", "Soma dos produtos, em reais."), num("Total dos serviços", "p.total_servicos", "Soma dos serviços, em reais."),
				num("Frete", "p.frete", "Frete, em reais."), num("Desconto", "p.desconto", "Desconto (em reais ou em %, conforme o tipo)."),
				txt("Tipo do desconto", "p.desconto_tipo", "valor ou percentual."), num("Total", "p.total", "Total do pedido, em reais."), sn("Exibir total", "p.exibir_total", "Sim quando o total aparece no documento do cliente."),
				txt("Condição de pagamento", "p.condicao", "Condição de pagamento escolhida, por extenso."), txt("Condição cadastrada", "cp.nome", "Condição de pagamento cadastrada usada no pedido."),
				txt("Observações", "p.observacoes", "Observações do pedido."), txt("Observações internas", "p.observacoes_internas", "Observações internas (não aparecem para o cliente)."),
				txt("Campos extras", "p.campos_extras", "Campos personalizados da empresa (JSON)."), sn("Estoque lançado", "p.estoque_lancado", "Sim quando a venda já baixou o estoque."),
				txt("ID do pedido de origem", "p.copia_de", "Quando o pedido é cópia de outro."), dh("Convertido em venda em", "p.convertido_em", "Data em que o orçamento foi convertido em venda."),
				dh("Cadastrado em", "p.created_at", "Quando o pedido foi criado."), dh("Atualizado em", "p.updated_at", "Última alteração."),
			}},
		{arquivo: "vendas/pedido-itens.csv", desc: "Itens (produtos e serviços) de cada pedido.",
			from: "pedido_itens i JOIN pedidos p ON p.id = i.pedido_id LEFT JOIN itens it ON it.id = i.item_id LEFT JOIN tabelas_preco tp ON tp.id = i.tabela_id", where: "p.deleted_at IS NULL", ordem: "p.created_at, p.id, i.ordem",
			colunas: []coluna{
				txt("ID do pedido", "i.pedido_id", "Identificador do pedido (coluna ID de vendas/pedidos.csv)."),
				txt("Número da venda", "p.numero_venda", "Número da venda do pedido."), txt("Número do orçamento", "p.numero_orcamento", "Número do orçamento do pedido."),
				txt("Ordem", "i.ordem", "Posição do item no pedido."),
				txt("Código do item", "it.codigo", "Código do item (arquivos itens/*.csv)."), txt("Item", "it.nome", "Nome do item."),
				txt("Tipo", "i.tipo", "produto ou servico."), txt("Detalhes", "i.detalhes", "Detalhes digitados no pedido."),
				num("Quantidade", "i.quantidade", "Quantidade."), txt("Unidade", "i.unidade", "Unidade de medida."), txt("Tabela de preço", "tp.nome", "Tabela de preço usada."),
				num("Valor unitário", "i.valor_unit", "Valor unitário, em reais."), num("Desconto", "i.desconto", "Desconto do item."),
				txt("Tipo do desconto", "i.desconto_tipo", "valor ou percentual."), num("Subtotal", "i.subtotal", "Subtotal do item, em reais."),
				num("Custo unitário", "i.custo_unit", "Custo unitário no momento da venda, em reais."), txt("Lotes", "i.lotes", "Lotes usados na venda (JSON)."),
				txt("Embalagem", "i.embalagem_sigla", "Embalagem vendida (sigla)."), num("Fator da embalagem", "i.embalagem_fator", "Unidades em cada embalagem."),
				num("Quantidade de embalagens", "i.embalagem_qtd", "Quantidade em embalagens."), num("Valor da embalagem", "i.embalagem_valor", "Valor de cada embalagem, em reais."),
			}},
		{arquivo: "vendas/pedido-parcelas.csv", desc: "Parcelas (formas de pagamento) de cada pedido.",
			from: "pedido_parcelas a JOIN pedidos p ON p.id = a.pedido_id LEFT JOIN formas_pagamento f ON f.id = a.forma_id LEFT JOIN plano_contas pl ON pl.id = a.plano_conta_id", where: "p.deleted_at IS NULL", ordem: "p.created_at, p.id, a.numero",
			colunas: []coluna{
				txt("ID do pedido", "a.pedido_id", "Identificador do pedido (coluna ID de vendas/pedidos.csv)."),
				txt("Número da venda", "p.numero_venda", "Número da venda do pedido."),
				txt("Parcela", "a.numero", "Número da parcela."), dat("Vencimento", "a.vencimento", "Vencimento."),
				num("Valor", "a.valor", "Valor da parcela, em reais."), txt("Forma de pagamento", "f.nome", "Forma de pagamento."),
				txt("Observação", "a.observacao", "Observação da parcela."), num("Desconto por antecipação (%)", "a.desconto_pct", "Desconto para quem paga até a data abaixo."),
				dat("Desconto vale até", "a.desconto_ate", "Data limite do desconto por antecipação."),
				txt("Plano de contas", "pl.nome", "Conta do plano escolhida na parcela; vazio: «Vendas de produtos»."),
			}},
		{arquivo: "financeiro/lancamentos.csv", desc: "Contas a pagar e a receber (lançamentos), com a situação de cada uma.",
			from: "lancamentos l LEFT JOIN lojas lo ON lo.id = l.loja_id LEFT JOIN pessoas p ON p.id = l.pessoa_id LEFT JOIN funcionarios fu ON fu.id = l.funcionario_id LEFT JOIN plano_contas pc ON pc.id = l.plano_conta_id" +
				" LEFT JOIN centros_custo cc ON cc.id = l.centro_custo_id LEFT JOIN formas_pagamento f ON f.id = l.forma_pagamento_id LEFT JOIN contas_bancarias cb ON cb.id = l.conta_bancaria_id" +
				" LEFT JOIN situacoes_financeiro s ON s.id = l.situacao_id",
			where: "l.deleted_at IS NULL", ordem: "l.created_at, l.id",
			colunas: []coluna{
				txt("ID", "l.id", "Identificador do lançamento; vincula este arquivo às baixas."),
				txt("Número", "l.numero", "Número do lançamento."), txt("Tipo", "l.tipo", "pagar ou receber."), txt("Loja", "lo.nome", "Loja."),
				txt("Descrição", "l.descricao", "Descrição."), txt("Cliente ou fornecedor", "p.nome", "Cadastro vinculado ao lançamento."), txt("Funcionário", "fu.nome", "Funcionário vinculado (comissão, adiantamento…)."),
				txt("Plano de contas", "pc.nome", "Conta do plano de contas."), txt("Centro de custo", "cc.nome", "Centro de custo."),
				txt("Forma de pagamento", "f.nome", "Forma de pagamento."), txt("Conta bancária", "cb.nome", "Conta bancária."), txt("Situação", "s.nome", "Situação do lançamento."),
				dat("Competência", "l.competencia", "Mês de competência."), dat("Vencimento", "l.vencimento", "Vencimento."),
				num("Valor", "l.valor", "Valor, em reais."), num("Desconto", "l.desconto", "Desconto, em reais."), num("Juros", "l.juros", "Juros, em reais."),
				num("Valor pago", "l.valor_pago", "Valor já pago, em reais."), dat("Data da baixa", "l.data_baixa", "Data da última baixa."),
				txt("Parcela", "l.parcela", "Número da parcela."), txt("Parcelas", "l.parcelas", "Total de parcelas."), txt("ID do grupo de parcelas", "l.grupo_id", "Une as parcelas do mesmo parcelamento."),
				txt("Origem", "l.origem", "Origem do lançamento (venda, compra, manual…)."), txt("ID da origem", "l.origem_id", "Documento de origem (pedido, compra…)."),
				txt("ID da conta fixa", "l.conta_fixa_id", "Conta fixa que gerou o lançamento."), txt("ID da transferência", "l.transferencia_id", "Transferência entre contas que gerou o lançamento."),
				txt("NF-e", "l.nfe", "NF-e vinculada."), txt("NFS-e", "l.nfse", "NFS-e vinculada."), txt("Observação", "l.observacao", "Observação."),
				txt("Campos extras", "l.campos_extras", "Campos personalizados da empresa (JSON)."), num("Desconto por antecipação (%)", "l.desconto_antecip_pct", "Desconto para quem paga até a data abaixo."),
				dat("Desconto vale até", "l.desconto_antecip_ate", "Data limite do desconto por antecipação."),
				dh("Cancelado em", "l.cancelado_em", "Data do cancelamento (vazio se está ativo)."), dh("Cadastrado em", "l.created_at", "Quando foi criado."), dh("Atualizado em", "l.updated_at", "Última alteração."),
			}},
		{arquivo: "financeiro/baixas.csv", desc: "Baixas (pagamentos e recebimentos) dos lançamentos.",
			from:  "lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id LEFT JOIN formas_pagamento f ON f.id = b.forma_id LEFT JOIN contas_bancarias cb ON cb.id = b.conta_id",
			where: "l.deleted_at IS NULL", ordem: "b.data, b.created_at, b.id",
			colunas: []coluna{
				txt("ID", "b.id", "Identificador da baixa."),
				txt("ID do lançamento", "b.lancamento_id", "Identificador do lançamento (coluna ID de financeiro/lancamentos.csv)."),
				txt("Número do lançamento", "l.numero", "Número do lançamento."), txt("Tipo", "l.tipo", "pagar ou receber."),
				dat("Data", "b.data", "Data da baixa."), num("Valor", "b.valor", "Valor baixado, em reais."), num("Juros", "b.juros", "Juros, em reais."),
				num("Multa", "b.multa", "Multa, em reais."), num("Desconto", "b.desconto", "Desconto, em reais."), num("Tarifa", "b.tarifa", "Tarifa, em reais."),
				txt("Forma de pagamento", "f.nome", "Forma de pagamento."), txt("Conta bancária", "cb.nome", "Conta bancária."),
				txt("Observação", "b.observacao", "Observação."), txt("Responsável", "b.ator_nome", "Quem fez a baixa."), sn("Automática", "b.automatica", "Sim quando a baixa teve origem em uma integração (boleto, Pix, extrato)."),
				dh("Estornada em", "b.estornada_em", "Data do estorno (vazio se a baixa é válida)."), txt("Estornada por", "b.estornada_por", "Quem estornou."), dh("Registrada em", "b.created_at", "Quando foi registrada."),
			}},
		{arquivo: "estoque/saldos.csv", desc: "Saldo atual de cada produto em cada loja, com o estoque mínimo e o máximo.",
			from: "item_lojas s JOIN itens it ON it.id = s.item_id JOIN lojas l ON l.id = s.loja_id", where: "it.deleted_at IS NULL", ordem: "l.nome, it.nome, it.id",
			colunas: []coluna{
				txt("Loja", "l.nome", "Loja."), txt("Código do item", "it.codigo", "Código do item."), txt("Item", "it.nome", "Nome do item."),
				num("Saldo atual", "s.atual", "Quantidade em estoque hoje."), num("Estoque mínimo", "s.minimo", "Estoque mínimo."), num("Estoque máximo", "s.maximo", "Estoque máximo."),
				num("Custo médio na loja", "s.custo_medio", "Custo médio do item nesta loja, em reais."), dh("Atualizado em", "s.updated_at", "Última alteração do saldo."),
			}},
		{arquivo: "estoque/movimentos.csv", desc: "Histórico de todas as movimentações de estoque (entradas, saídas, ajustes, transferências).",
			from: "estoque_movimentos m LEFT JOIN lojas l ON l.id = m.loja_id LEFT JOIN itens it ON it.id = m.item_id", ordem: "m.created_at, m.id",
			colunas: []coluna{
				txt("ID", "m.id", "Identificador da movimentação."), dh("Data", "m.created_at", "Quando a movimentação aconteceu."), txt("Loja", "l.nome", "Loja."),
				txt("Código do item", "it.codigo", "Código do item."), txt("Item", "it.nome", "Nome do item."),
				txt("Tipo", "m.tipo", "Tipo da movimentação."), num("Quantidade", "m.quantidade", "Quantidade movimentada (negativa = saída)."),
				num("Saldo depois", "m.saldo_apos", "Saldo do item na loja logo depois da movimentação."), num("Custo unitário", "m.custo_unit", "Custo unitário, em reais."),
				txt("Origem", "m.origem", "Origem da movimentação (venda, compra, ajuste…)."), txt("ID da origem", "m.origem_id", "Documento de origem."), txt("Número da origem", "m.origem_numero", "Número do documento de origem."),
				txt("Entidade", "m.entidade", "Tipo do documento de origem."), txt("Descrição", "m.descricao", "Descrição."), txt("Responsável", "m.ator_nome", "Quem fez."),
			}},
	}
}
