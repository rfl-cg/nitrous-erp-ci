package cadastros

import "maps"

// CAD-02: direitos do titular (LGPD). Para cada tabela do mapa de pessoas (mesclar_vinculos.go) este arquivo diz o que entra no
// «Relatório de dados» e o que a anonimização faz. O teste TestPrivacidadeMapaCompleto reprova vínculo novo sem tratamento aqui.

// MarcadorAnonimo substitui os dados pessoais de quem foi anonimizado.
const MarcadorAnonimo = "[anonimizado]"

type tratamentoPrivacidade struct {
	// Colunas é a lista do SELECT do relatório (expressões com apelido, alias t da tabela). Vazio: o relatório só conta as linhas.
	Colunas string
	Ordem   string
	// Anonimizar é o SQL que tira os dados pessoais da tabela ($1 = id da pessoa). Vazio quando Manter diz por que fica.
	Anonimizar string
	// Manter é o motivo de as linhas ficarem como estão (guarda legal, prova ou só ligação sem dado pessoal).
	Manter string
}

const (
	manterFiscal   = "Documento fiscal ou financeiro: guarda de 5 anos (CTN, art. 195 e 173); o XML emitido não é alterado."
	manterLigacao  = "Apenas vincula o registro ao cadastro, que passa a ter marcadores; não armazena dado pessoal."
	manterProva    = "Histórico só de inclusão: prova do consentimento e da revogação (LGPD, art. 8º, §2º)."
	manterSuprime  = "Lista de supressão: o e-mail continua bloqueado para nunca mais receber promoção."
	manterRegravar = "Regravado com marcadores junto com o cadastro."
	manterTitulo   = "Título financeiro (cheque, preço combinado): guarda de 5 anos com a conta à qual está vinculado; o XML emitido não é alterado."
)

var tratamentosPrivacidade = map[string]tratamentoPrivacidade{
	"pedidos.cliente_id": {Colunas: `coalesce(numero_venda, numero_orcamento) AS numero, etapa, coalesce(data_venda, data_orcamento) AS data, total, endereco_entrega, aos_cuidados, observacoes`,
		Ordem: `t.created_at DESC`,
		// LINK-01: o link público do documento é cancelado (quem já estava cancelado continua) e a coluna fica sem token
		// (o UPDATE de pedidos fica por último: é ele que conta os documentos tratados)
		Anonimizar: `WITH l AS (UPDATE links_publicos SET revogado_em = coalesce(revogado_em, clock_timestamp()), token_hash = NULL, token_cifrado = NULL
			WHERE pedido_id IN (SELECT id FROM pedidos WHERE cliente_id = $1))
			UPDATE pedidos SET aos_cuidados = NULL, endereco_entrega = NULL, observacoes = NULL, observacoes_internas = NULL, token = NULL WHERE cliente_id = $1`},
	"pedidos.transportadora_id":       {Manter: manterLigacao},
	"lancamentos.pessoa_id":           {Colunas: `numero, tipo, descricao, vencimento, valor, valor_pago, data_baixa, observacao`, Ordem: `t.vencimento DESC`, Anonimizar: `UPDATE lancamentos SET observacao = NULL WHERE pessoa_id = $1`},
	"devolucoes.cliente_id":           {Colunas: `codigo, tipo, valor, situacao, observacao, created_at`, Ordem: `t.created_at DESC`, Anonimizar: `UPDATE devolucoes SET observacao = NULL WHERE cliente_id = $1`},
	"vales_compra.cliente_id":         {Colunas: `codigo, valor_inicial, saldo, origem, ativo, created_at`, Ordem: `t.created_at DESC`, Anonimizar: `UPDATE vales_compra SET observacao = NULL WHERE cliente_id = $1`},
	"compras.fornecedor_id":           {Manter: manterFiscal},
	"compras.transportadora_id":       {Manter: manterFiscal},
	"devolucoes_compra.fornecedor_id": {Manter: manterFiscal},
	"contas_fixas.pessoa_id":          {Manter: manterLigacao},
	"conciliacao_regras.pessoa_id":    {Manter: manterLigacao},
	"notas_fiscais.destinatario_id":   {Colunas: `modelo, serie, numero, status, emissao, chave, total`, Ordem: `t.emissao DESC`, Manter: manterFiscal},
	"notas_servico.tomador_id":        {Colunas: `serie, numero, status, emissao, valor_servicos, total_liquido`, Ordem: `t.emissao DESC`, Manter: manterFiscal},
	"notas_compras.fornecedor_id":     {Colunas: `numero, serie, emissao, valor_total, chave`, Ordem: `t.emissao DESC`, Manter: manterFiscal},
	"cobranca_envios.pessoa_id": {Colunas: `canal, status, destinatario, assunto, vencimento, criado_em`, Ordem: `t.criado_em DESC`,
		Anonimizar: `UPDATE cobranca_envios SET destinatario = '` + MarcadorAnonimo + `', assunto = '' WHERE pessoa_id = $1`},
	"cobranca_optout.pessoa_id": {Manter: "Pedido do titular de não receber cobrança: continua valendo."},
	"prospeccoes.cliente_id": {Colunas: `nome, telefone, email, endereco, bairro, cidade, uf, mensagem, ramo, cnpj, origem, criado_em`, Ordem: `t.criado_em DESC`,
		Anonimizar: `UPDATE prospeccoes SET nome = '` + MarcadorAnonimo + `', telefone = '', email = '', endereco = '', bairro = '', cidade = '', uf = '', mensagem = '', cnpj = '', foto = '\x'::bytea, lat = 0, lng = 0, cliente_id = NULL WHERE cliente_id = $1`},
	"agenda_itens.pessoa_id": {Colunas: `tipo, titulo, descricao, local, inicio`, Ordem: `t.inicio DESC`,
		Anonimizar: `UPDATE agenda_itens SET titulo = 'Compromisso (cadastro anonimizado)', descricao = '', local = '' WHERE pessoa_id = $1 OR (origem_tipo = 'pessoa' AND origem_id = $1)`},
	"visitas.pessoa_id": {Colunas: `dia, status, motivo, resultado, justificativa, lat, lng`, Ordem: `t.dia DESC`,
		Anonimizar: `UPDATE visitas SET lat = NULL, lng = NULL, foto_key = NULL, justificativa = '' WHERE pessoa_id = $1`},
	"rotas_visita_paradas.pessoa_id":  {Manter: manterLigacao},
	"cliente_ancoras.pessoa_id":       {Colunas: `lat, lng, origem, updated_at`, Anonimizar: `DELETE FROM cliente_ancoras WHERE pessoa_id = $1`},
	"entrega_portas.pessoa_id":        {Colunas: `lat, lng, atualizado_em`, Anonimizar: `DELETE FROM entrega_portas WHERE pessoa_id = $1`},
	"item_fornecedores.fornecedor_id": {Manter: manterLigacao},
	"cotacao_fornecedores.fornecedor_id": {Colunas: `email, celular, enviado_em, respondido_em`, Ordem: `t.enviado_em DESC NULLS LAST`,
		Anonimizar: `UPDATE cotacao_fornecedores SET email = '', celular = NULL WHERE fornecedor_id = $1`},
	"migracao_gc_historico.pessoa_id": {Colunas: `tipo, numero, data, valor_total, situacao`, Ordem: `t.created_at DESC`,
		Anonimizar: `UPDATE migracao_gc_historico SET pessoa_nome = '` + MarcadorAnonimo + `', descricao = '', dados = '{}'::jsonb WHERE pessoa_id = $1`},
	"ia_pedidos_vivos.cliente_id": {Manter: manterLigacao},
	"mk_bloqueios.cliente_id":     {Colunas: `email_normalizado AS email, motivo, criado_em`, Manter: manterSuprime},
	"mk_envios.cliente_id": {Colunas: `email, situacao, enviado_em, aberto_em, clicado_em`, Ordem: `t.enviado_em DESC NULLS LAST`,
		Anonimizar: `UPDATE mk_envios SET email = id::text || '@removido.invalid', html = '', situacao = CASE WHEN situacao = 'fila' THEN 'recusado' ELSE situacao END WHERE cliente_id = $1`},
	"mk_jornada_disparos.cliente_id":       {Manter: manterLigacao},
	"cliente_etiqueta_vinculos.cliente_id": {Colunas: `(SELECT nome FROM cliente_etiquetas e WHERE e.id = t.etiqueta_id) AS etiqueta`, Manter: "Etiqueta de organização: não é dado pessoal."},
	"pessoa_contatos.pessoa_id":            {Colunas: `nome, valor, observacao`, Ordem: `t.ordem`, Manter: manterRegravar},
	"pessoa_enderecos.pessoa_id":           {Colunas: `cep, logradouro, numero, complemento, bairro, cidade, uf`, Ordem: `t.ordem`, Manter: manterRegravar},
	"cliente_consentimentos.cliente_id":    {Colunas: `canal, acao, origem, detalhe, criado_em`, Ordem: `t.criado_em`, Manter: manterProva},
	"msg_consentimentos.pessoa_id":         {Colunas: `canal_tipo AS canal, contato, situacao, origem, registrado_em`, Ordem: `t.registrado_em`, Manter: manterProva},
	"cliente_portal_links.pessoa_id": {Colunas: `canal, destino, escopo, expira_em, ultimo_acesso_em, revogado_em, created_at`, Ordem: `t.created_at DESC`,
		Anonimizar: `UPDATE cliente_portal_links SET destino = '', revogado_em = coalesce(revogado_em, now()) WHERE pessoa_id = $1`},
	"tabela_preco_regras.cliente_id":       {Colunas: `escopo, tipo_ajuste, valor, inicio, fim, ativo`, Ordem: `t.created_at DESC`, Manter: manterLigacao},
	"item_fornecedor_precos.fornecedor_id": {Colunas: `preco_antigo, preco_novo, valido_de, valido_ate, origem, em`, Ordem: `t.em DESC`, Manter: manterLigacao},
	"adiantamentos_fornecedor.fornecedor_id": {Colunas: `data, valor, saldo, observacao, estornado_em`, Ordem: `t.data DESC`,
		Anonimizar: `UPDATE adiantamentos_fornecedor SET observacao = NULL WHERE fornecedor_id = $1`},
	"lista_espera_itens.cliente_id": {Colunas: `quantidade, status, observacao, created_at`, Ordem: `t.created_at DESC`,
		Anonimizar: `UPDATE lista_espera_itens SET observacao = '', status = CASE WHEN status = 'aberta' THEN 'cancelada' ELSE status END, updated_at = now() WHERE cliente_id = $1`},
	"cheques.cliente_id":            {Colunas: `numero, banco, agencia, conta, emitente, valor, bom_para, status`, Ordem: `t.bom_para DESC`, Manter: manterTitulo},
	"msg_conversas.pessoa_id":       {Colunas: `contato, nome, previa, criado_em`, Ordem: `t.criado_em DESC`, Anonimizar: sqlAnonimizarConversas(`pessoa_id = $1`)},
	"carteira_movimentos.pessoa_id": {Colunas: `oportunidades, criada_em`, Ordem: `t.criada_em DESC`, Manter: manterLigacao}, // CRM-G02: histórico imutável de quem era o vendedor
	// Vínculos que os outros ramos do lote 38 criaram depois do mapa (o teste TestPrivacidadeMapaCompleto reprovou a falta):
	"crm_cadencia_inscricoes.pessoa_id": {Colunas: `situacao, iniciada_em, passo_atual, motivo_parada, criada_em`, Ordem: `t.criada_em DESC`, Manter: manterLigacao},
	"fidelidade_movimentos.cliente_id": {Colunas: `tipo, motivo, pontos, expira_em, created_at`, Ordem: `t.created_at DESC`,
		Manter: "Livro de pontos só de inclusão (o papel da aplicação não altera nem exclui); sem dado pessoal além da ligação ao cadastro."},
	"creditos_preautorizados.cliente_id": {Colunas: `valor, validade, motivo, criado_em, revogado_em`, Ordem: `t.criado_em DESC`,
		Anonimizar: `UPDATE creditos_preautorizados SET motivo = '' WHERE cliente_id = $1`},
	"creditos_cliente.cliente_id": {Colunas: `origem, valor, data, observacao, cancelado_em, created_at`, Ordem: `t.created_at DESC`,
		Anonimizar: `UPDATE creditos_cliente SET observacao = NULL WHERE cliente_id = $1`},
	"pesquisas_satisfacao.cliente_id": {Colunas: `estado, nota, comentario, respondida_em, created_at`, Ordem: `t.created_at DESC`,
		Anonimizar: `UPDATE pesquisas_satisfacao SET comentario = '' WHERE cliente_id = $1`},
	"crm_oportunidades.pessoa_id": {Colunas: `titulo, valor, proxima_acao, observacoes, perda_obs, created_at`, Ordem: `t.created_at DESC`,
		Anonimizar: `UPDATE crm_oportunidades SET titulo = 'Oportunidade (cadastro anonimizado)', proxima_acao = '', observacoes = '', perda_obs = '', campos_extras = '{}'::jsonb WHERE pessoa_id = $1`},
	"crm_execucoes.pessoa_id": {Colunas: `status, iniciada_em, concluida_em, nota, created_at`, Ordem: `t.created_at DESC`,
		Anonimizar: `UPDATE crm_execucoes SET nota = '' WHERE pessoa_id = $1`},
	"cartao_itens.pessoa_id": {Colunas: `data, natureza, descricao, valor, parcela, parcelas`, Ordem: `t.data DESC`, Manter: manterFiscal},
	"cliente_visita_frequencia.pessoa_id": {Colunas: `frequencia, dia_semana, sugerida, updated_at`,
		Anonimizar: `DELETE FROM cliente_visita_frequencia WHERE pessoa_id = $1`},
	"telegram_codigos.pessoa_id": {Colunas: `bot, tipo, criado_em, expira_em, usado_em`, Ordem: `t.criado_em DESC`,
		Anonimizar: `DELETE FROM telegram_codigos WHERE pessoa_id = $1`},
	"telegram_vinculos.pessoa_id": {Colunas: `bot, username, modo, vinculado_em, ultimo_uso_em`, Ordem: `t.vinculado_em DESC`,
		Anonimizar: `DELETE FROM telegram_vinculos WHERE pessoa_id = $1`},
	"cadastro_mesclagens.origem_id":  {Manter: "Registro da mesclagem (só códigos)."},
	"cadastro_mesclagens.destino_id": {Manter: "Registro da mesclagem (só códigos)."},
	"pessoas_som.pessoa_id":          {Manter: "Índice da busca por som: o gatilho o refaz com o marcador quando o nome é anonimizado."},
	"dados_exemplo.pessoa_id":        {Manter: "Marca interna de dado de exemplo (só códigos)."},
	"titular_solicitacoes.pessoa_id": {Manter: "Registro dos pedidos do titular (prova de que o prazo foi cumprido)."},
}

func init() { maps.Copy(tratamentosPrivacidade, tratamentosDeAprovacao) }

// TratamentoPrivacidadeDe diz se o vínculo tem tratamento (o teste de varredura usa).
func TratamentoPrivacidadeDe(tabela, coluna string) (ok bool) {
	t, ok := tratamentosPrivacidade[tabela+"."+coluna]
	return ok && (t.Anonimizar != "" || t.Manter != "")
}
