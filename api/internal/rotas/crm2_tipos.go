package rotas

import (
	"time"

	"github.com/google/uuid"
)

// CRM de campo, fase 2 (vender mais): sugestão de pedido, metas e ranking, painel do supervisor.
// Mesmas permissões da fase 1 (rotas.visitar, rotas.ver, rotas.editar); definir metas usa vendas.metas.editar, como Vendas › Metas.

// ---- Sugestão de pedido ----

type SugestaoItem struct {
	ItemID     uuid.UUID  `json:"item_id" doc:"Item conforme incluído no pedido (a variação, quando houver)"`
	PaiID      uuid.UUID  `json:"pai_id" doc:"O produto no catálogo (o próprio item quando não é variação)"`
	GrupoID    *uuid.UUID `json:"grupo_id" doc:"Grupo do produto no catálogo (vale para a promoção por grupo)"`
	Nome       string     `json:"nome"`
	PaiCodigo  string     `json:"pai_codigo" doc:"Código do produto no catálogo (para achá-lo no catálogo do aparelho)"`
	Unidade    string     `json:"unidade"`
	Origem     string     `json:"origem" enum:"costuma_levar,faltou,parecidos" doc:"costuma_levar: no prazo do ciclo do item; faltou: costumava levar e não constou no último pedido; parecidos: clientes semelhantes levam e este não"`
	Motivo     string     `json:"motivo" doc:"Por que o item está na lista, em uma frase"`
	Quantidade string     `json:"quantidade" doc:"Quantidade sugerida, já limitada pelo saldo da loja"`
	Preco      string     `json:"preco" doc:"Preço de venda do cadastro, apenas como referência (o pedido usa a tabela do cliente)"`
	Saldo      *string    `json:"saldo" doc:"Saldo na loja; vazio quando o item não controla estoque"`
	SemEstoque bool       `json:"sem_estoque" doc:"Sem saldo na loja: aparece na lista, mas não vem marcado"`
	Limitado   bool       `json:"limitado_pelo_estoque" doc:"A quantidade foi reduzida ao saldo da loja"`
	UltimaVez  *string    `json:"ultima_vez" doc:"Última vez que o cliente levou"`
	FotoID     *uuid.UUID `json:"foto_id" doc:"Foto principal do item (a variação sem foto usa a do produto)"`
}

type TotaisSugestao struct {
	Todas        int `json:"todas"`
	CostumaLevar int `json:"costuma_levar"`
	Faltou       int `json:"faltou"`
	Parecidos    int `json:"parecidos"`
}

type SugestaoPedido struct {
	ClienteID     uuid.UUID      `json:"cliente_id"`
	Nome          string         `json:"nome"`
	Compras       int            `json:"compras" doc:"Pedidos do cliente nos últimos 180 dias que entraram na conta"`
	Parecidos     int            `json:"parecidos" doc:"Clientes parecidos (mesma cidade, com compra nos últimos 90 dias) usados na comparação"`
	Totais        TotaisSugestao `json:"totais"`
	Itens         []SugestaoItem `json:"itens"`
	GeradoEm      time.Time      `json:"gerado_em"`
	LojaSemSaldo  bool           `json:"loja_sem_saldo" doc:"A conta não tem loja atual: o saldo não foi conferido"`
	FiltroOrigem  string         `json:"filtro_origem"`
	TotalSugerido string         `json:"total_sugerido" doc:"Soma de quantidade × preço dos itens que vêm marcados"`
}

type FiltroSugestao struct {
	ClienteID uuid.UUID `path:"cliente_id"`
	Origem    string    `query:"origem" enum:",costuma_levar,faltou,parecidos" doc:"Apenas uma origem. Vazio: todas"`
}

// ---- Metas e ranking ----

type MetaProgresso struct {
	Tipo      string  `json:"tipo" enum:"valor,positivacao,mix,novos"`
	Rotulo    string  `json:"rotulo"`
	Meta      *string `json:"meta" doc:"Valor da meta (R$, clientes ou linhas); vazio: sem meta"`
	Realizado string  `json:"realizado"`
	Pct       int     `json:"pct" doc:"Realizado sobre a meta, em %"`
	Situacao  string  `json:"situacao" enum:"sem_meta,atingida,no_ritmo,abaixo"`
	Base      *int    `json:"base" doc:"Positivação: tamanho da carteira"`
}

type DetalheMetas struct {
	Valor            string          `json:"valor" doc:"Vendido no mês (já abatidas as devoluções), em reais"`
	Metas            []MetaProgresso `json:"metas"`
	Carteira         int             `json:"carteira"`
	ComissaoPrevista *string         `json:"comissao_prevista" doc:"Comissão do mês até hoje mais os bônus já conquistados. Vazio sem permissão de comissões" sensivel:"comissao"`
	ComissaoSeBater  *string         `json:"comissao_se_bater" doc:"Projeção considerando o fechamento do mês com as metas de valor e de positivação atingidas (e o mix, se houver)" sensivel:"comissao"`
	BonusConquistado string          `json:"bonus_conquistado"`
}

type LinhaRanking struct {
	Posicao    int           `json:"posicao"`
	VendedorID uuid.UUID     `json:"vendedor_id"`
	Nome       string        `json:"nome"`
	Voce       bool          `json:"voce"`
	PctVendas  *int          `json:"pct_vendas" doc:"Vendido sobre a meta de valor, em %; vazio: sem meta de valor"`
	Detalhe    *DetalheMetas `json:"detalhe" doc:"Valores, metas e comissão: apenas a linha do próprio vendedor e, para o gestor, todas. Os colegas aparecem apenas com a posição e o percentual"`
}

type EquipeMetas struct {
	Meta        string  `json:"meta"`
	Realizado   string  `json:"realizado"`
	Pct         *int    `json:"pct"`
	Positivados int     `json:"positivados"`
	Carteira    int     `json:"carteira"`
	Comissao    *string `json:"comissao_prevista" sensivel:"comissao"`
}

type MetasRanking struct {
	Mes          string         `json:"mes" doc:"AAAA-MM"`
	DiasMes      int            `json:"dias_mes"`
	DiasPassados int            `json:"dias_passados"`
	EsperadoPct  int            `json:"esperado_pct" doc:"Onde a venda deveria estar hoje, em % da meta (ritmo linear do mês)"`
	Gestor       bool           `json:"gestor" doc:"O usuário vê os números de todos os vendedores"`
	Voce         *uuid.UUID     `json:"voce" doc:"Vendedor do usuário conectado, quando a conta está vinculada a um funcionário"`
	Ranking      []LinhaRanking `json:"ranking"`
	Equipe       *EquipeMetas   `json:"equipe" doc:"Apenas o gestor"`
	DiasUteis    []string       `json:"dias_uteis,omitempty" required:"false" doc:"No mês atual: os dias úteis de hoje até o fim do mês (exceto fins de semana e feriados nacionais e da UF da loja), para calcular o valor necessário por dia"`
}

type FiltroMetasRanking struct {
	Mes string `query:"mes" doc:"AAAA-MM. Padrão: o mês atual"`
}

type MetasVendedorInput struct {
	Mes            string     `json:"mes" pattern:"^\\d{4}-\\d{2}$" doc:"AAAA-MM"`
	Valor          string     `json:"valor,omitempty" required:"false" maxLength:"20" doc:"Meta de vendas em reais (ex.: 60000,00). Omitido = mantém a meta de valor atual; zero explícito remove"`
	LimparValor    bool       `json:"limpar_valor,omitempty" required:"false" doc:"Remove a meta de valor do vendedor no mês"`
	LojaID         *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Loja da meta de valor (padrão: a loja atual)"`
	PositivacaoPct *int       `json:"positivacao_pct,omitempty" required:"false" minimum:"1" maximum:"100" doc:"% da carteira que precisa comprar no mês"`
	MixLinhas      *int       `json:"mix_linhas,omitempty" required:"false" minimum:"1" maximum:"200" doc:"Grupos de produtos diferentes vendidos no mês"`
	ClientesNovos  *int       `json:"clientes_novos,omitempty" required:"false" minimum:"0" maximum:"1000" doc:"Clientes novos na carteira no mês"`
	BonusMix       string     `json:"bonus_mix,omitempty" required:"false" maxLength:"20" doc:"Valor em reais somado à comissão ao atingir o mix"`
	BonusMeta      string     `json:"bonus_meta,omitempty" required:"false" maxLength:"20" doc:"Valor em reais somado à comissão ao atingir o valor e a positivação"`
}

type SugestaoMetas struct {
	MesesBase      int     `json:"meses_base" doc:"Meses fechados com venda usados na conta (até 3)"`
	Valor          *string `json:"valor" doc:"Média das vendas mais 10%, arredondada para cima em centenas"`
	PositivacaoPct *int    `json:"positivacao_pct"`
	MixLinhas      *int    `json:"mix_linhas"`
	ClientesNovos  *int    `json:"clientes_novos"`
}

type MetasVendedor struct {
	Vendedor       IDNome        `json:"vendedor"`
	Mes            string        `json:"mes"`
	LojaID         *uuid.UUID    `json:"loja_id"`
	Valor          *string       `json:"valor"`
	PositivacaoPct *int          `json:"positivacao_pct"`
	MixLinhas      *int          `json:"mix_linhas"`
	ClientesNovos  *int          `json:"clientes_novos"`
	BonusMix       string        `json:"bonus_mix"`
	BonusMeta      string        `json:"bonus_meta"`
	Sugestao       SugestaoMetas `json:"sugestao"`
}

type CopiarMetasCampoInput struct {
	De   string `json:"de" pattern:"^\\d{4}-\\d{2}$" doc:"Mês de origem (AAAA-MM)"`
	Para string `json:"para" pattern:"^\\d{4}-\\d{2}$" doc:"Mês de destino (AAAA-MM). O que já existe nele não é alterado"`
}

type MetasCampoCopiadas struct {
	Copiadas int `json:"copiadas" doc:"Vendedores que receberam alguma meta"`
}

// ---- Painel do supervisor ----

type KpisPainel struct {
	VisitasFeitas     int    `json:"visitas_feitas"`
	VisitasPlanejadas int    `json:"visitas_planejadas"`
	VisitasPct        int    `json:"visitas_pct"`
	EmAndamento       int    `json:"em_andamento"`
	Pedidos           int    `json:"pedidos"`
	PedidosValor      string `json:"pedidos_valor"`
	Ticket            string `json:"ticket"`
	Contestadas       int    `json:"contestadas" doc:"Visitas fora do local, com GPS impreciso ou sem GPS (marcadas para revisão, nunca bloqueiam)"`
	Curtas            int    `json:"curtas"`
	SemCheckout       int    `json:"sem_checkout"`
}

type VendedorPainel struct {
	Vendedor      IDNome  `json:"vendedor"`
	Planejadas    int     `json:"planejadas"`
	Feitas        int     `json:"feitas"`
	EmAndamento   int     `json:"em_andamento"`
	Contestadas   int     `json:"contestadas"`
	Curtas        int     `json:"curtas"`
	SemCheckout   int     `json:"sem_checkout"`
	Pedidos       int     `json:"pedidos"`
	PedidosValor  string  `json:"pedidos_valor"`
	EmVisita      *string `json:"em_visita" doc:"Cliente da visita em andamento"`
	EmVisitaMin   *int    `json:"em_visita_min" doc:"Há quantos minutos o check-in foi feito (apenas com visita em andamento)"`
	UltimoCheckin *string `json:"ultimo_checkin" doc:"Hora do último check-in do dia"`
}

type PontoPainel struct {
	ID         string    `json:"id" doc:"Id da visita, ou da parada quando ainda pendente"`
	VendedorID uuid.UUID `json:"vendedor_id"`
	Vendedor   string    `json:"vendedor"`
	Cliente    string    `json:"cliente"`
	Estado     string    `json:"estado" enum:"feita,em_andamento,contestada,pendente"`
	Hora       *string   `json:"hora" doc:"Hora do check-in"`
	Lat        float64   `json:"lat" doc:"Apenas o ponto do check-in (ou o do cliente, nas pendentes). Nunca o trajeto"`
	Lng        float64   `json:"lng"`
	Curta      bool      `json:"curta"`
}

type AlertaPainel struct {
	Tipo       string    `json:"tipo" enum:"contestada,curta,sem_checkout"`
	VisitaID   uuid.UUID `json:"visita_id"`
	Vendedor   string    `json:"vendedor"`
	VendedorID uuid.UUID `json:"vendedor_id"`
	Cliente    string    `json:"cliente"`
	Texto      string    `json:"texto"`
}

type PedidoPainel struct {
	PedidoID uuid.UUID `json:"pedido_id"`
	Numero   int64     `json:"numero"`
	Cliente  string    `json:"cliente"`
	Vendedor string    `json:"vendedor"`
	Hora     string    `json:"hora"`
	Itens    int       `json:"itens"`
	Total    string    `json:"total"`
}

type PainelSupervisor struct {
	Data           string            `json:"data"`
	Kpis           KpisPainel        `json:"kpis"`
	VisitaCurtaMin int               `json:"visita_curta_min"`
	Vendedores     []VendedorPainel  `json:"vendedores"`
	Pontos         []PontoPainel     `json:"pontos"`
	Alertas        []AlertaPainel    `json:"alertas"`
	Pedidos        []PedidoPainel    `json:"pedidos"`
	Positivacao    ResumoPositivacao `json:"positivacao" doc:"Positivação e cobertura do mês até a data"`
	Ranking        MetasRanking      `json:"ranking" doc:"O ranking de metas do mês (visão do gestor)"`
}

type FiltroPainel struct {
	Data string `query:"data" doc:"AAAA-MM-DD. Padrão: hoje"`
}
