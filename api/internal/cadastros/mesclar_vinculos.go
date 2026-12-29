package cadastros

// CAD-01: o mapa de tudo que aponta para `pessoas`. Mesclar dois cadastros religa estas tabelas numa transação. Tabela nova com
// FK (ou coluna pessoa_id) para pessoas TEM de entrar aqui: o teste TestMesclagemMapaCompleto varre o banco e reprova se faltar.

// PoliticaMescla diz o que a mesclagem faz com as linhas que apontam para o cadastro absorvido.
type PoliticaMescla string

const (
	// MesclaReligar passa todas as linhas para o cadastro que fica.
	MesclaReligar PoliticaMescla = "religar"
	// MesclaReligarSemConflito passa as linhas que não colidem com uma chave única; as que colidem ficam com o absorvido
	// (o cadastro que fica já tem a sua: vale a dele).
	MesclaReligarSemConflito PoliticaMescla = "religar_sem_conflito"
	// MesclaCopiar copia o que o cadastro que fica ainda não tem (etiquetas, contatos, endereços); o absorvido mantém os dele.
	MesclaCopiar PoliticaMescla = "copiar"
	// MesclaHistorico é registro só de inclusão (consentimentos): fica com o absorvido, e o estado final vai para um registro novo
	// no cadastro que fica.
	MesclaHistorico PoliticaMescla = "historico"
	// MesclaIgnorar é a própria tabela da mesclagem.
	MesclaIgnorar PoliticaMescla = "ignorar"
)

// VinculoPessoa é uma coluna que referencia pessoas.
type VinculoPessoa struct {
	Tabela   string
	Coluna   string
	Rotulo   string
	Politica PoliticaMescla
	// Colisao (só em MesclaReligarSemConflito) é a condição que impede de mover a linha t: usa $1 = cadastro que fica.
	Colisao string
}

// vinculosPessoa é o mapa. A ordem é a da tela do comparativo.
var vinculosPessoa = []VinculoPessoa{
	{"pedidos", "cliente_id", "Orçamentos e vendas (cliente)", MesclaReligar, ""},
	{"pedidos", "transportadora_id", "Orçamentos e vendas (transportadora)", MesclaReligar, ""},
	{"lancamentos", "pessoa_id", "Contas a pagar e a receber", MesclaReligar, ""},
	{"devolucoes", "cliente_id", "Devoluções de venda", MesclaReligar, ""},
	{"vales_compra", "cliente_id", "Vales-compra", MesclaReligar, ""},
	{"compras", "fornecedor_id", "Compras (fornecedor)", MesclaReligar, ""},
	{"compras", "transportadora_id", "Compras (transportadora)", MesclaReligar, ""},
	{"aprovacoes", "pessoa_id", "Pedidos de aprovação", MesclaReligar, ""},
	{"aprovacoes", "pessoa_antes_id", "Pedidos de aprovação de troca (quem saiu)", MesclaReligar, ""},
	{"aprovacao_propostas", "pessoa_id", "Alterações aguardando pedido de aprovação", MesclaReligar, ""},
	{"aprovacao_propostas", "pessoa_antes_id", "Alterações aguardando pedido de aprovação (quem sairia)", MesclaReligar, ""},
	{"devolucoes_compra", "fornecedor_id", "Devoluções de compra", MesclaReligar, ""},
	{"contas_fixas", "pessoa_id", "Contas fixas", MesclaReligar, ""},
	{"conciliacao_regras", "pessoa_id", "Regras de conciliação", MesclaReligar, ""},
	{"notas_fiscais", "destinatario_id", "Notas fiscais (destinatário; o XML emitido não é alterado)", MesclaReligar, ""},
	{"notas_servico", "tomador_id", "Notas de serviço (tomador; o XML emitido não é alterado)", MesclaReligar, ""},
	{"notas_compras", "fornecedor_id", "Notas de compra recebidas", MesclaReligar, ""},
	{"cobranca_envios", "pessoa_id", "Envios de cobrança", MesclaReligar, ""},
	{"cobranca_optout", "pessoa_id", "Pedido para não receber cobrança", MesclaReligarSemConflito,
		`NOT EXISTS (SELECT 1 FROM cobranca_optout x WHERE x.pessoa_id = $1)`},
	{"prospeccoes", "cliente_id", "Prospecções", MesclaReligar, ""},
	{"agenda_itens", "pessoa_id", "Agenda (retornos e compromissos)", MesclaReligar, ""},
	{"visitas", "pessoa_id", "Visitas de vendedor", MesclaReligar, ""},
	{"rotas_visita_paradas", "pessoa_id", "Paradas de rotas de visita", MesclaReligarSemConflito,
		`NOT EXISTS (SELECT 1 FROM rotas_visita_paradas x WHERE x.rota_id = t.rota_id AND x.pessoa_id = $1)`},
	{"cliente_ancoras", "pessoa_id", "Âncora de localização", MesclaReligarSemConflito,
		`NOT EXISTS (SELECT 1 FROM cliente_ancoras x WHERE x.pessoa_id = $1)`},
	{"entrega_portas", "pessoa_id", "Recebimento na porta (entregas)", MesclaReligarSemConflito,
		`NOT EXISTS (SELECT 1 FROM entrega_portas x WHERE x.pessoa_id = $1)`},
	{"item_fornecedores", "fornecedor_id", "Produtos do fornecedor", MesclaReligarSemConflito,
		`NOT EXISTS (SELECT 1 FROM item_fornecedores x WHERE x.item_id = t.item_id AND x.fornecedor_id = $1)`},
	{"cotacao_fornecedores", "fornecedor_id", "Cotações enviadas ao fornecedor", MesclaReligarSemConflito,
		`NOT EXISTS (SELECT 1 FROM cotacao_fornecedores x WHERE x.cotacao_id = t.cotacao_id AND x.fornecedor_id = $1)`},
	{"migracao_gc_historico", "pessoa_id", "Histórico da migração do GestãoClick", MesclaReligar, ""},
	{"ia_pedidos_vivos", "cliente_id", "Pedidos em andamento do assistente", MesclaReligar, ""},
	{"mk_bloqueios", "cliente_id", "Bloqueios de promoção por e-mail", MesclaReligar, ""},
	{"mk_envios", "cliente_id", "Promoções enviadas", MesclaReligar, ""},
	{"mk_jornada_disparos", "cliente_id", "Jornadas de marketing disparadas", MesclaReligarSemConflito,
		`NOT EXISTS (SELECT 1 FROM mk_jornada_disparos x WHERE x.jornada_id = t.jornada_id AND x.ocorrencia = t.ocorrencia AND x.cliente_id = $1)`},
	{"crm_cadencia_inscricoes", "pessoa_id", "Cadências (inscrições do cliente)", MesclaReligarSemConflito, // CRM-G04: uma inscrição ativa por cadência e cliente (índice único parcial)
		`(t.situacao <> 'ativa' OR t.oportunidade_id IS NOT NULL OR NOT EXISTS (SELECT 1 FROM crm_cadencia_inscricoes x WHERE x.cadencia_id = t.cadencia_id AND x.pessoa_id = $1 AND x.situacao = 'ativa' AND x.oportunidade_id IS NULL))`},
	{"cliente_portal_links", "pessoa_id", "Links do portal do cliente", MesclaReligar, ""},
	{"tabela_preco_regras", "cliente_id", "Regras de preço por cliente", MesclaReligar, ""},
	{"item_fornecedor_precos", "fornecedor_id", "Histórico de preço do fornecedor", MesclaReligar, ""},
	{"adiantamentos_fornecedor", "fornecedor_id", "Adiantamentos a fornecedor", MesclaReligar, ""},
	{"lista_espera_itens", "cliente_id", "Lista de espera de produtos", MesclaReligarSemConflito,
		`NOT (t.status = 'aberta' AND EXISTS (SELECT 1 FROM lista_espera_itens x WHERE x.cliente_id = $1 AND x.item_id = t.item_id AND x.loja_id = t.loja_id AND x.status = 'aberta'))`},
	{"cheques", "cliente_id", "Cheques recebidos", MesclaReligar, ""},
	{"msg_conversas", "pessoa_id", "Conversas de WhatsApp (caixa de entrada)", MesclaReligar, ""},
	// Tabelas que os outros ramos do lote 38 criaram depois do mapa (o teste TestMesclaMapaCompleto reprovou a falta):
	// FID-01: o livro de pontos é imutável (o papel da aplicação só insere): o extrato fica com o absorvido, como o da carteira.
	// FID-03: o saldo passa para o que fica por lançamentos novos (pontos.Transferir, em Mesclar)
	{"fidelidade_movimentos", "cliente_id", "Pontos de fidelidade (extrato imutável)", MesclaHistorico, ""},
	{"creditos_cliente", "cliente_id", "Créditos do cliente", MesclaReligar, ""},
	{"creditos_preautorizados", "cliente_id", "Crédito pré-autorizado do vendedor para o cliente", MesclaReligar, ""},
	{"pesquisas_satisfacao", "cliente_id", "Pesquisas de satisfação", MesclaReligar, ""},
	{"crm_oportunidades", "pessoa_id", "Oportunidades do CRM", MesclaReligar, ""},
	{"crm_execucoes", "pessoa_id", "Execuções de campo do CRM", MesclaReligar, ""},
	{"cartao_itens", "pessoa_id", "Lançamentos do cartão da empresa (fornecedor)", MesclaReligar, ""},
	{"cliente_visita_frequencia", "pessoa_id", "Frequência de visita combinada", MesclaReligarSemConflito,
		`NOT EXISTS (SELECT 1 FROM cliente_visita_frequencia x WHERE x.pessoa_id = $1)`},
	{"telegram_codigos", "pessoa_id", "Códigos de vínculo do Telegram", MesclaReligar, ""},
	{"telegram_vinculos", "pessoa_id", "Telegram do cliente (conversas vinculadas)", MesclaReligarSemConflito,
		`NOT (t.tipo = 'cliente' AND EXISTS (SELECT 1 FROM telegram_vinculos x WHERE x.tipo = 'cliente' AND x.pessoa_id = $1 AND x.bot = t.bot AND x.chat_id = t.chat_id))`},
	{"cliente_etiqueta_vinculos", "cliente_id", "Etiquetas", MesclaCopiar, ""},
	{"pessoa_contatos", "pessoa_id", "Contatos", MesclaCopiar, ""},
	{"pessoa_enderecos", "pessoa_id", "Endereços", MesclaCopiar, ""},
	{"cliente_consentimentos", "cliente_id", "Consentimento de promoção por e-mail (histórico)", MesclaHistorico, ""},
	{"msg_consentimentos", "pessoa_id", "Consentimento de WhatsApp e Telegram (histórico)", MesclaHistorico, ""},
	{"titular_solicitacoes", "pessoa_id", "Pedidos do titular (LGPD, histórico)", MesclaHistorico, ""},
	{"carteira_movimentos", "pessoa_id", "Histórico da carteira (transferências de vendedor, só inclusão)", MesclaHistorico, ""}, // CRM-G02: imutável, fica com o absorvido
	{"cadastro_mesclagens", "origem_id", "Mesclagens (origem)", MesclaIgnorar, ""},
	{"cadastro_mesclagens", "destino_id", "Mesclagens (destino)", MesclaIgnorar, ""},
	// DEMO-01: a marca de «dado de exemplo» fica onde está. O absorvido sai da mesclagem inativo e alterado (a remoção dos dados de
	// exemplo o deixa em paz e solta a marca); o que fica já foi alterado ou está em uso (só inativa). A marca nunca é motivo para mover linha.
	{"dados_exemplo", "pessoa_id", "Marca de dado de exemplo", MesclaIgnorar, ""},
	// motor-63: a forma falada do nome é derivada (gatilho em pessoas); cada registro fica com a sua.
	{"pessoas_som", "pessoa_id", "Índice da busca por som (derivado do nome)", MesclaIgnorar, ""},
}

// VinculosPessoa devolve o mapa de tabelas que apontam para pessoas (o teste de varredura do banco usa esta função).
func VinculosPessoa() []VinculoPessoa { return append([]VinculoPessoa(nil), vinculosPessoa...) }

// VinculoPolimorfico é uma tabela que guarda «tipo + id» em vez de uma FK (anexos, anotações, agenda, ids da migração). A mesclagem
// move as linhas cujo tipo é o do papel (ou «pessoa») e cujo id é o do absorvido. O teste TestMesclaMapaCompleto reprova tabela nova
// com entidade/entidade_id que não esteja aqui nem em semMesclagemPolimorfica.
type VinculoPolimorfico struct {
	Tabela string
	Coluna string // a que guarda o id
	Tipo   string // a que guarda o tipo
	Rotulo string
	// ValorTipo é o valor da coluna Tipo que designa este papel.
	ValorTipo func(p Papel) string
}

var vinculosPolimorficos = []VinculoPolimorfico{
	{"anexos", "entidade_id", "entidade", "Anexos", func(p Papel) string { return string(p) }},
	{"anotacoes", "entidade_id", "entidade", "Anotações", func(p Papel) string { return string(p) }},
	{"agenda_itens", "origem_id", "origem_tipo", "Agenda (itens criados a partir da ficha)", func(Papel) string { return "pessoa" }},
	{"migracao_gc_ids", "nitrous_id", "recurso", "Ids da migração do GestãoClick", func(p Papel) string { return p.Plural() }},
}

// VinculosPolimorficos devolve o mapa dos vínculos por tipo + id.
func VinculosPolimorficos() []VinculoPolimorfico {
	return append([]VinculoPolimorfico(nil), vinculosPolimorficos...)
}

// semMesclagemPolimorfica são tabelas com entidade/entidade_id que a mesclagem NÃO move, com o motivo.
var semMesclagemPolimorfica = map[string]string{
	"audit_log": "histórico de auditoria: fica com o cadastro a que se refere (a mesclagem grava eventos nos dois lados)",
}

// SemMesclagemPolimorfica devolve as tabelas com tipo + id que ficam de fora da mesclagem de propósito, com o motivo.
func SemMesclagemPolimorfica() map[string]string {
	out := map[string]string{}
	for k, v := range semMesclagemPolimorfica {
		out[k] = v
	}
	return out
}
