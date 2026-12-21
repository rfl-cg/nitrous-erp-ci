package entregas

// ENT-02: «Montar cargas do dia». Sugere uma carga por veículo, agrupando as vendas elegíveis (os filtros da ENT-01) por região, e cria
// de uma vez as cargas que o gestor ajustou (arrastando vendas de uma carga para outra). Sem limite de capacidade e sem janela de horário.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/perms"
)

// maxVendasSugestao é var (e não const) só para o teste reduzir o teto.
var maxVendasSugestao = 1000

// TetoSugestaoParaTeste reduz o teto da sugestão e devolve a função que o restaura.
// Existe só para os testes (de outro pacote) exercitarem o corte sem criar 1000 vendas.
func TetoSugestaoParaTeste(n int) (restaura func()) {
	antes := maxVendasSugestao
	maxVendasSugestao = n
	return func() { maxVendasSugestao = antes }
}

type FiltroSugerirCargas struct {
	LojaID        string `query:"loja_id" doc:"Padrão: loja atual"`
	Q             string `query:"q" doc:"Número da venda ou nome do cliente"`
	HojeAtrasados bool   `query:"hoje_atrasados" doc:"Só as vendas com prazo de entrega hoje ou já vencido"`
	PrazoDe       string `query:"prazo_de" doc:"AAAA-MM-DD"`
	PrazoAte      string `query:"prazo_ate" doc:"AAAA-MM-DD"`
	SemPrazo      bool   `query:"sem_prazo"`
	VeiculoIDs    string `query:"veiculo_ids" doc:"Ids dos veículos a usar, separados por vírgula. Vazio: todos os veículos ativos"`
}

type ParadaSugerida struct {
	VendaElegivelEntrega
	Receber  bool `json:"receber" doc:"Sugestão: receber na porta quando há saldo em dinheiro ou Pix"`
	TemPonto bool `json:"tem_ponto" doc:"O cliente tem ponto guardado no mapa (a região veio dele; senão, do bairro e da cidade)"`
}

type CargaSugerida struct {
	VeiculoID        uuid.UUID        `json:"veiculo_id"`
	VeiculoPlaca     string           `json:"veiculo_placa"`
	VeiculoDescricao string           `json:"veiculo_descricao"`
	EntregadorID     *uuid.UUID       `json:"entregador_id" doc:"O entregador padrão do veículo. Vazio: escolher antes de criar"`
	EntregadorNome   string           `json:"entregador_nome"`
	Regioes          []string         `json:"regioes" doc:"Bairros (ou cidades) da carga, na ordem"`
	Paradas          []ParadaSugerida `json:"paradas"`
}

type CargasSugeridas struct {
	Cargas         []CargaSugerida `json:"cargas"`
	TotalVendas    int             `json:"total_vendas"`
	SemPonto       int             `json:"sem_ponto" doc:"Vendas agrupadas só pelo nome do bairro e da cidade (cliente sem ponto guardado)"`
	Veiculos       int             `json:"veiculos" doc:"Veículos considerados"`
	Truncado       bool            `json:"truncado" doc:"Verdadeiro quando há mais vendas elegíveis do que o teto da sugestão e só as primeiras entraram: refine os filtros (período, bairro) e peça de novo"`
	TotalElegiveis int             `json:"total_elegiveis" doc:"Total de vendas elegíveis para o filtro (maior que total_vendas quando truncado)"`
}

func (s *Service) veiculosDaSugestao(ctx context.Context, tx pgx.Tx, ids string) ([]VeiculoEntrega, error) {
	filtro := []uuid.UUID{} // vazio, não nulo: o SQL compara o tamanho
	for _, p := range strings.Split(ids, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		id, err := uuid.Parse(p)
		if err != nil {
			return nil, apperr.Invalid(map[string]string{"veiculo_ids": "Id de veículo inválido."})
		}
		filtro = append(filtro, id)
	}
	rows, err := tx.Query(ctx, `SELECT `+veiculoCols+veiculoFrom+` AND v.ativo AND (cardinality($1::uuid[]) = 0 OR v.id = ANY($1)) ORDER BY v.placa`, filtro)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VeiculoEntrega
	for rows.Next() {
		v, err := lerVeiculo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(filtro) > 0 && len(out) != len(filtro) {
		return nil, apperr.Invalid(map[string]string{"veiculo_ids": "Veículo não encontrado ou inativo."})
	}
	if len(out) == 0 {
		return nil, apperr.InvalidMsg("Cadastre ao menos um veículo ativo para montar as cargas do dia.")
	}
	return out, nil
}

// SugerirCargas agrupa as vendas elegíveis por região, uma carga por veículo (até o número de veículos escolhidos).
func (s *Service) SugerirCargas(ctx context.Context, fl FiltroSugerirCargas) (CargasSugeridas, error) {
	if err := perms.Require(ctx, "vendas.entregas.ver"); err != nil {
		return CargasSugeridas{}, err
	}
	var veics []VeiculoEntrega
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// a loja pedida vem antes dos veículos: loja sem acesso é 403 (S-04), não «cadastre um veículo»
		if _, err := perms.LojaDoFiltro(ctx, tx, fl.LojaID); err != nil {
			return err
		}
		var err error
		veics, err = s.veiculosDaSugestao(ctx, tx, fl.VeiculoIDs)
		return err
	}); err != nil {
		return CargasSugeridas{}, err
	}
	var vendas []VendaElegivelEntrega
	totalElegiveis := 0
	for pg := 1; len(vendas) < maxVendasSugestao; pg++ {
		const porPag = 200 // página fixa: Elegiveis calcula o deslocamento pela página e pelo tamanho; o excesso sobre o teto é cortado abaixo
		p, err := s.Elegiveis(ctx, FiltroElegiveis{Q: fl.Q, LojaID: fl.LojaID, HojeAtrasados: fl.HojeAtrasados, PrazoDe: fl.PrazoDe, PrazoAte: fl.PrazoAte, SemPrazo: fl.SemPrazo, Ordem: "bairro", Page: pg, PerPage: porPag})
		if err != nil {
			return CargasSugeridas{}, err
		}
		vendas = append(vendas, p.Items...)
		totalElegiveis = p.Total
		if len(p.Items) < porPag || len(vendas) >= p.Total {
			break
		}
	}
	if len(vendas) > maxVendasSugestao {
		vendas = vendas[:maxVendasSugestao]
	}
	pontos := map[uuid.UUID][2]float64{}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var clientes []uuid.UUID
		for _, v := range vendas {
			if v.ClienteID != nil {
				clientes = append(clientes, *v.ClienteID)
			}
		}
		// o ponto da porta da última entrega manda; depois o ponto do cliente no mapa (âncora)
		rows, err := tx.Query(ctx, `SELECT pessoa_id, lat, lng FROM (
				SELECT pessoa_id, lat, lng, 1 AS o FROM entrega_portas WHERE pessoa_id = ANY($1)
				UNION ALL SELECT pessoa_id, lat::float8, lng::float8, 2 FROM cliente_ancoras WHERE pessoa_id = ANY($1)) x ORDER BY o DESC`, clientes)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() { // do menos para o mais prioritário: o último a escrever vence
			var id uuid.UUID
			var lat, lng float64
			if err := rows.Scan(&id, &lat, &lng); err != nil {
				return err
			}
			pontos[id] = [2]float64{lat, lng}
		}
		return rows.Err()
	}); err != nil {
		return CargasSugeridas{}, err
	}
	cs := make([]Candidata, len(vendas))
	out := CargasSugeridas{Cargas: []CargaSugerida{}, TotalVendas: len(vendas), Veiculos: len(veics), TotalElegiveis: max(totalElegiveis, len(vendas)), Truncado: len(vendas) < totalElegiveis}
	tem := make([]bool, len(vendas))
	for i, v := range vendas {
		cs[i] = Candidata{Cidade: v.Cidade, Bairro: v.Bairro}
		if v.ClienteID != nil {
			if p, ok := pontos[*v.ClienteID]; ok {
				lat, lng := p[0], p[1]
				cs[i].Lat, cs[i].Lng, tem[i] = &lat, &lng, true
			}
		}
		if !tem[i] {
			out.SemPonto++
		}
	}
	for k, grupo := range AgruparRegioes(cs, len(veics)) {
		v := veics[k]
		c := CargaSugerida{VeiculoID: v.ID, VeiculoPlaca: v.Placa, VeiculoDescricao: v.Descricao, EntregadorID: v.EntregadorID, EntregadorNome: v.EntregadorNome, Regioes: []string{}, Paradas: []ParadaSugerida{}}
		sort.SliceStable(grupo, func(a, b int) bool { return grupo[a] < grupo[b] }) // a ordem da lista (já por bairro)
		visto := map[string]bool{}
		for _, i := range grupo {
			v := vendas[i]
			c.Paradas = append(c.Paradas, ParadaSugerida{VendaElegivelEntrega: v, Receber: decimal.RequireFromString(v.AReceberSugerido).IsPositive(), TemPonto: tem[i]})
			r := strings.TrimSpace(v.Bairro)
			if r == "" {
				r = strings.TrimSpace(v.Cidade)
			}
			if r != "" && !visto[r] {
				visto[r] = true
				c.Regioes = append(c.Regioes, r)
			}
		}
		out.Cargas = append(out.Cargas, c)
	}
	return out, nil
}

type CargaDoDiaInput struct {
	VeiculoID    *uuid.UUID           `json:"veiculo_id,omitempty" required:"false" doc:"Veículo da carga. Sem entregador informado, vale o entregador padrão dele"`
	EntregadorID *uuid.UUID           `json:"entregador_id,omitempty" required:"false" doc:"Funcionário que leva a carga. Vazio: o entregador padrão do veículo"`
	Observacao   string               `json:"observacao,omitempty" required:"false" maxLength:"500" doc:"Observações da carga, opcional"`
	Paradas      []ParadaEntregaInput `json:"paradas" minItems:"1" maxItems:"100" doc:"As vendas, na ordem da carga"`
}

type CargasDoDiaInput struct {
	LojaID *uuid.UUID        `json:"loja_id,omitempty" required:"false" doc:"Padrão: loja atual"`
	Cargas []CargaDoDiaInput `json:"cargas" minItems:"1" maxItems:"30" doc:"As cargas a criar, de uma vez (todas ou nenhuma)"`
}

type CargasCriadas struct {
	Cargas []CargaEntrega `json:"cargas"`
}

// prefixarCarga põe «cargas[n].» nos campos de um erro de validação, para a tela apontar a carga que falhou.
func prefixarCarga(err error, n int) error {
	e, ok := apperr.As(err)
	if !ok || len(e.Fields) == 0 {
		return err
	}
	campos := make(map[string]string, len(e.Fields))
	for k, v := range e.Fields {
		campos[fmt.Sprintf("cargas[%d].%s", n, k)] = v
	}
	return apperr.Invalid(campos)
}

// CriarCargasDoDia cria todas as cargas na mesma transação: se uma venda não puder entrar, nenhuma carga é criada.
func (s *Service) CriarCargasDoDia(ctx context.Context, in CargasDoDiaInput) (CargasCriadas, error) {
	if err := perms.Require(ctx, "vendas.entregas.criar"); err != nil {
		return CargasCriadas{}, err
	}
	out, _, err := idempotencia.Criar(ctx, s.db, func(tx pgx.Tx) (CargasCriadas, error) {
		f := apperr.Fields{}
		vistos := map[uuid.UUID]bool{}
		for i, c := range in.Cargas {
			for j, p := range c.Paradas {
				if vistos[p.PedidoID] {
					f.Add(fmt.Sprintf("cargas[%d].paradas[%d].pedido_id", i, j), "Venda repetida em mais de uma carga.")
				}
				vistos[p.PedidoID] = true
			}
		}
		if err := f.Err(); err != nil {
			return CargasCriadas{}, err
		}
		todas := make([]uuid.UUID, 0, len(vistos))
		for id := range vistos {
			todas = append(todas, id)
		}
		if err := travarPedidos(ctx, tx, todas); err != nil { // todas de uma vez, em ordem: sem espera cruzada entre montagens simultâneas
			return CargasCriadas{}, err
		}
		res := CargasCriadas{Cargas: []CargaEntrega{}}
		for i, c := range in.Cargas {
			ent := c.EntregadorID
			if ent == nil && c.VeiculoID != nil {
				var padrao *uuid.UUID
				if err := tx.QueryRow(ctx, `SELECT entregador_id FROM entrega_veiculos WHERE id = $1 AND deleted_at IS NULL`, *c.VeiculoID).Scan(&padrao); err != nil && err != pgx.ErrNoRows {
					return CargasCriadas{}, err
				}
				ent = padrao
			}
			if ent == nil {
				return CargasCriadas{}, apperr.Invalid(map[string]string{fmt.Sprintf("cargas[%d].entregador_id", i): "Escolha o entregador desta carga."})
			}
			carga, err := s.criarCarga(ctx, tx, CargaEntregaInput{EntregadorID: ent, LojaID: in.LojaID, VeiculoID: c.VeiculoID, Observacao: c.Observacao, Paradas: c.Paradas})
			if err != nil {
				return CargasCriadas{}, prefixarCarga(err, i)
			}
			res.Cargas = append(res.Cargas, carga)
		}
		ids := make([]string, len(res.Cargas))
		for i, c := range res.Cargas {
			ids[i] = c.ID.String()
		}
		if err := audit.Log(ctx, tx, "entrega", res.Cargas[0].ID, "cargas_do_dia", map[string]any{"cargas": ids}); err != nil {
			return CargasCriadas{}, err
		}
		return res, nil
	})
	return out, err
}
