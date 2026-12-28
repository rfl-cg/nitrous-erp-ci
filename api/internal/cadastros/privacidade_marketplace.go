package cadastros

// CAD-02 (revisão H1): dados do comprador dos marketplaces. Chegam por pedido → mkt_pedidos (pedido_id) → pacote (mensagens) →
// comprador_ext_id (perguntas). O teste TestPrivacidadeCompradorCompleto reprova coluna nova com «comprador»/«buyer» sem tratamento.

const (
	// pedidosDaPessoa: os pedidos do cliente ($1).
	pedidosDaPessoa = `(SELECT id FROM pedidos WHERE cliente_id = $1)`
	// mktPedidosDaPessoa: os pedidos de marketplace da pessoa.
	mktPedidosDaPessoa = `pedido_id IN ` + pedidosDaPessoa
	// mktMensagensDaPessoa: as mensagens dos pacotes dos pedidos da pessoa.
	mktMensagensDaPessoa = `(conta_id, ext_pack_id) IN (SELECT conta_id, ext_pack_id FROM mkt_pedidos WHERE ` + mktPedidosDaPessoa + ` AND ext_pack_id <> '')`
	// mktPerguntasDaPessoa: as perguntas feitas pelo mesmo comprador (id externo das mensagens ou apelido do pedido).
	mktPerguntasDaPessoa = `((conta_id, comprador_ext_id) IN (SELECT conta_id, comprador_ext_id FROM mkt_mensagens WHERE ` + mktMensagensDaPessoa + ` AND comprador_ext_id <> '')
		OR (conta_id, comprador) IN (SELECT conta_id, comprador_apelido FROM mkt_pedidos WHERE ` + mktPedidosDaPessoa + ` AND comprador_apelido <> ''))`
)

type tratamentoMarketplace struct {
	Chave, Rotulo, Tabela, Filtro, Colunas, Ordem string
	// Anonimizar roda na ordem desta lista (perguntas e mensagens antes dos pedidos, porque o filtro delas usa os pedidos).
	Anonimizar string
}

var tratamentosMarketplace = []tratamentoMarketplace{
	{Chave: "mkt_perguntas.comprador", Rotulo: "Perguntas de compradores em marketplaces", Tabela: "mkt_perguntas", Filtro: mktPerguntasDaPessoa,
		Colunas: `comprador, comprador_ext_id, texto, resposta, estado, criada_canal_em`, Ordem: `t.criada_canal_em DESC`,
		Anonimizar: `UPDATE mkt_perguntas SET comprador = '` + MarcadorAnonimo + `', comprador_ext_id = 'anon-' || id::text, texto = '` + MarcadorAnonimo + `', resposta = CASE WHEN resposta = '' THEN '' ELSE '` + MarcadorAnonimo + `' END WHERE ` + mktPerguntasDaPessoa},
	{Chave: "mkt_mensagens.comprador", Rotulo: "Mensagens de compradores em marketplaces", Tabela: "mkt_mensagens", Filtro: mktMensagensDaPessoa,
		Colunas: `comprador, comprador_ext_id, sentido, texto, em`, Ordem: `t.em DESC`,
		Anonimizar: `UPDATE mkt_mensagens SET comprador = '` + MarcadorAnonimo + `', comprador_ext_id = 'anon-' || id::text, texto = '` + MarcadorAnonimo + `' WHERE ` + mktMensagensDaPessoa},
	{Chave: "mkt_pedidos.comprador_apelido", Rotulo: "Pedidos de marketplace (apelido do comprador)", Tabela: "mkt_pedidos", Filtro: mktPedidosDaPessoa,
		Colunas: `ext_pedido_id, status_canal, comprador_apelido, criado_canal_em, bruto`, Ordem: `t.criado_canal_em DESC`,
		Anonimizar: `UPDATE mkt_pedidos SET comprador_apelido = '` + MarcadorAnonimo + `' WHERE ` + mktPedidosDaPessoa},
}

// ColunasCompradorTratadas são as colunas «comprador*» tratadas no relatório e na anonimização (o teste de varredura usa).
func ColunasCompradorTratadas() map[string]bool {
	return map[string]bool{"mkt_pedidos.comprador_apelido": true, "mkt_perguntas.comprador": true, "mkt_perguntas.comprador_ext_id": true,
		"mkt_mensagens.comprador": true, "mkt_mensagens.comprador_ext_id": true}
}

// naoIncluidoNoRelatorio diz o que o relatório deixa de fora de propósito, e por quê.
var naoIncluidoNoRelatorio = []string{
	"XML das notas fiscais: já traz os mesmos dados no próprio documento fiscal, que a empresa entrega em separado.",
	"Registros de acesso, IP e segurança: protegem a conta de quem usa o sistema e não são cadastro do titular.",
	"Cópias de segurança (backup): têm retenção própria e são renovadas automaticamente; o titular não é restaurado a partir delas.",
	"Mensagens enviadas para telefone que também é de outro cadastro ativo: pertencem aos dois e não são vinculadas somente a este titular.",
	"Perguntas de marketplace de um comprador que nunca trocou mensagem nem comprou: não há como vincular ao cadastro.",
	"Textos livres digitados por usuários em descrições de contas e observações internas de pedidos: podem citar o titular, mas não são identificáveis por busca.",
}
