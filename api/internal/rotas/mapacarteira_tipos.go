package rotas

import "github.com/google/uuid"

// CRM-G06: mapa da carteira. O supervisor (e o vendedor, na própria carteira) vê os clientes coloridos pela situação, as prospecções abertas e os
// buracos de cobertura, e agenda visitas em lote. Só endereços de clientes e de prospecções: nunca a posição de vendedor.

type FiltroMapaCarteira struct {
	VendedorID    string `query:"vendedor_id" doc:"Vazio: todos (rotas.ver); o vendedor sem rotas.ver só enxerga a própria carteira"`
	Cidade        string `query:"cidade" doc:"Região: a cidade do endereço principal do cliente"`
	Bairro        string `query:"bairro" doc:"Região: o bairro do endereço principal (vale também para as prospecções)"`
	Curva         string `query:"curva" enum:",A,B,C" doc:"Curva ABC de clientes dos últimos 12 meses (a mesma do relatório)"`
	Situacao      string `query:"situacao" enum:",positivado,sem_compra,em_risco,sem_visita,regular" doc:"Apenas os clientes nesta situação"`
	RotaAmanha    bool   `query:"rota_amanha" doc:"Apenas os clientes já incluídos na rota de amanhã de algum vendedor"`
	SemCompraDias int    `query:"sem_compra_dias" default:"45" minimum:"1" maximum:"3650"`
	SemVisitaDias int    `query:"sem_visita_dias" default:"30" minimum:"1" maximum:"3650"`
}

type ClienteMapa struct {
	ID            uuid.UUID `json:"id"`
	Nome          string    `json:"nome"`
	Bairro        string    `json:"bairro"`
	Cidade        string    `json:"cidade"`
	Vendedor      IDNome    `json:"vendedor"`
	Lat           float64   `json:"lat"`
	Lng           float64   `json:"lng"`
	Situacao      string    `json:"situacao" enum:"positivado,sem_compra,em_risco,sem_visita,regular" doc:"positivado: comprou no mês; em_risco: sem compra há mais de 60 dias; sem_compra: sem compra há mais de N dias (ou nunca); sem_visita: sem visita há mais de N dias; regular: o resto"`
	DiasSemCompra *int      `json:"dias_sem_compra"`
	DiasSemVisita *int      `json:"dias_sem_visita"`
	Curva         string    `json:"curva" enum:",A,B,C" doc:"Vazio: sem compra nos últimos 12 meses"`
	NaRotaAmanha  bool      `json:"na_rota_amanha"`
}

type ProspeccaoMapa struct {
	ID       uuid.UUID `json:"id"`
	Nome     string    `json:"nome"`
	Bairro   string    `json:"bairro"`
	Porte    string    `json:"porte" enum:"P,M,G"`
	Vendedor *IDNome   `json:"vendedor"`
	Lat      float64   `json:"lat"`
	Lng      float64   `json:"lng"`
}

type BuracoCobertura struct {
	Bairro      string  `json:"bairro"`
	Prospeccoes int     `json:"prospeccoes" doc:"Prospecções abertas neste bairro"`
	Lat         float64 `json:"lat" doc:"Centro das prospecções do bairro"`
	Lng         float64 `json:"lng"`
}

type TotaisMapaCarteira struct {
	Positivados  int `json:"positivados"`
	SemCompra    int `json:"sem_compra"`
	EmRisco      int `json:"em_risco"`
	SemVisita    int `json:"sem_visita"`
	Regulares    int `json:"regulares"`
	SemPonto     int `json:"sem_ponto" doc:"Clientes da carteira sem ponto no mapa (não aparecem; o gestor marca o ponto em Rotas de visita)"`
	NaRotaAmanha int `json:"na_rota_amanha"`
	SemVendedor  int `json:"sem_vendedor" doc:"Clientes ativos sem vendedor: não têm carteira nem rota, por isso não são exibidos no mapa (só com «todos os vendedores»)"`
}

type MapaCarteira struct {
	Hoje        string             `json:"hoje"`
	Amanha      string             `json:"amanha"`
	Clientes    []ClienteMapa      `json:"clientes"`
	Prospeccoes []ProspeccaoMapa   `json:"prospeccoes"`
	Buracos     []BuracoCobertura  `json:"buracos"`
	Totais      TotaisMapaCarteira `json:"totais" doc:"Contagem dos clientes com ponto, antes do filtro de situação"`
	Cidades     []string           `json:"cidades" doc:"Cidades da carteira, para o filtro"`
	Bairros     []string           `json:"bairros" doc:"Bairros da carteira (da cidade escolhida, se houver), para o filtro"`
	Truncado    bool               `json:"truncado" doc:"A carteira passou do limite de pontos: afunile pelos filtros"`
}

type AgendarMapaInput struct {
	Data       string      `json:"data" pattern:"^\\d{4}-\\d{2}-\\d{2}$" doc:"O dia da rota (de hoje a um ano à frente). Cada cliente vai para a rota do seu vendedor"`
	ClienteIDs []uuid.UUID `json:"cliente_ids" minItems:"1" maxItems:"100"`
}

type AgendarMapaSaida struct {
	Data      string      `json:"data"`
	Agendados int         `json:"agendados"`
	JaNaRota  []uuid.UUID `json:"ja_na_rota" doc:"Estavam na rota do dia: não foram repetidos"`
}
