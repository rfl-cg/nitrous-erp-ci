// Package entregas é o módulo de entregas (LX-07): o gestor escolhe vendas faturadas e monta a carga; o entregador separa a carga item a
// item, segue a rota e, em cada parada, registra chegada, entrega (com a prova), falha ou adiamento. O dinheiro e o Pix recebidos na porta
// baixam a conta a receber da venda no caixa do entregador (`financeiro`), e «entregue» muda a situação da venda pelo service de vendas
// (as automações da situação rodam como em qualquer troca). A venda em si nunca é alterada pela separação.
//
// Tudo é idempotente pelo estado: repetir a mesma chamada (a fila offline reenvia depois de uma resposta perdida) devolve o que já foi
// feito, sem baixar duas vezes nem repetir as automações.
package entregas

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

type Service struct {
	db        *db.DB
	vendas    *vendas.Service
	fin       *financeiro.Service
	mapas     Mapas               // ENT-03: opcional; sem ele não há otimização de rota
	mensagens *mensageria.Service // ENT-05: opcional; sem ele não há aviso ao cliente
}

func NewService(d *db.DB, v *vendas.Service, f *financeiro.Service) *Service {
	return &Service{db: d, vendas: v, fin: f}
}

const (
	StatusSeparando = "separando"
	StatusPronta    = "pronta"
	StatusEmRota    = "em_rota"
	StatusConcluida = "concluida"
	StatusCancelada = "cancelada"

	ParadaPendente    = "pendente"
	ParadaChegou      = "chegou"
	ParadaEntregue    = "entregue"
	ParadaNaoEntregue = "nao_entregue"
	ParadaAdiada      = "adiada"
)

// ---------- Tipos ----------

type CargaResumo struct {
	ID             uuid.UUID  `json:"id"`
	LojaID         uuid.UUID  `json:"loja_id"`
	LojaNome       string     `json:"loja_nome"`
	Numero         int64      `json:"numero"`
	EntregadorID   uuid.UUID  `json:"entregador_id"`
	EntregadorNome string     `json:"entregador_nome"`
	VeiculoID      *uuid.UUID `json:"veiculo_id" doc:"Veículo da carga (ENT-02), quando houver"`
	VeiculoPlaca   string     `json:"veiculo_placa"`
	Status         string     `json:"status" enum:"separando,pronta,em_rota,concluida,cancelada"`
	Paradas        int        `json:"paradas"`
	Entregues      int        `json:"entregues"`
	NaoEntregues   int        `json:"nao_entregues" doc:"Paradas que voltaram sem entrega"`
	AReceber       string     `json:"a_receber" doc:"Total a receber na entrega das paradas"`
	Recebido       string     `json:"recebido" doc:"Soma do que foi recebido na porta"`
	CriadaEm       time.Time  `json:"criada_em"`
	SaiuEm         *time.Time `json:"saiu_em"`
	ConcluidaEm    *time.Time `json:"concluida_em"`
	AtualizadaEm   time.Time  `json:"atualizada_em"`
}

type SeparacaoItemEntrega struct {
	ID           uuid.UUID `json:"id"`
	Linha        int       `json:"linha"`
	ItemID       uuid.UUID `json:"item_id"`
	Nome         string    `json:"nome"`
	Variacao     string    `json:"variacao"`
	CodigoBarras string    `json:"codigo_barras"`
	Unidade      string    `json:"unidade"`
	Quantidade   string    `json:"quantidade" doc:"A do pedido"`
	Separado     string    `json:"separado" doc:"O que foi para o carro"`
	Localizacao  string    `json:"localizacao,omitempty" required:"false" doc:"Localização no estoque (apenas com a chave ativada)"`
	// foto principal do produto (a variação sem foto usa a do pai)
	FotoID *uuid.UUID `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto (GET /campo/foto/{id})"`
}

type ParadaEntrega struct {
	ID               uuid.UUID              `json:"id"`
	PedidoID         uuid.UUID              `json:"pedido_id"`
	NumeroVenda      int64                  `json:"numero_venda"`
	Ordem            int                    `json:"ordem"`
	Status           string                 `json:"status" enum:"pendente,chegou,entregue,nao_entregue,adiada"`
	ClienteID        *uuid.UUID             `json:"cliente_id"`
	ClienteNome      string                 `json:"cliente_nome"`
	ClienteTelefone  string                 `json:"cliente_telefone" sensivel:"contato"`
	Endereco         string                 `json:"endereco" sensivel:"contato"`
	NavegarURL       string                 `json:"navegar_url" doc:"Abre o OpenStreetMap: no ponto salvo da porta, se houver, ou pela busca do endereço"`
	PortaLat         *float64               `json:"porta_lat" doc:"Ponto da porta salvo na última entrega"`
	PortaLng         *float64               `json:"porta_lng"`
	TotalVenda       string                 `json:"total_venda"`
	AReceber         string                 `json:"a_receber"`
	ValorRecebido    string                 `json:"valor_recebido"`
	FormaRecebimento string                 `json:"forma_recebimento" enum:"dinheiro,pix,cartao,nao_recebi,"`
	RecebeuNome      string                 `json:"recebeu_nome"`
	Motivo           string                 `json:"motivo"`
	Depois           string                 `json:"depois" enum:"tentar_hoje,voltar,"`
	ChegouEm         *time.Time             `json:"chegou_em"`
	ConcluidaEm      *time.Time             `json:"concluida_em"`
	Lat              *float64               `json:"lat" doc:"Onde o entregador estava ao concluir"`
	Lng              *float64               `json:"lng"`
	DistanciaM       *float64               `json:"distancia_m" doc:"Distância ao ponto salvo da porta, quando havia"`
	TemFoto          bool                   `json:"tem_foto"`
	TemAssinatura    bool                   `json:"tem_assinatura"`
	SituacaoOK       bool                   `json:"situacao_ok" doc:"Falso: a venda ainda não mudou de situação (veja pendencia); a entrega e a baixa já estão registradas"`
	Pendencia        string                 `json:"pendencia"`
	Itens            []SeparacaoItemEntrega `json:"itens"`
	RotaLat          *float64               `json:"rota_lat" doc:"Ponto da parada no mapa (armazenado ao otimizar a rota)"`
	RotaLng          *float64               `json:"rota_lng"`
	EtaMin           *int                   `json:"eta_min" doc:"Chegada prevista, em minutos desde a saída (direção mais 5 min parado em cada parada anterior). Vazio: rota não otimizada ou ordem mudada manualmente"`
	TrechoKm         *float64               `json:"trecho_km" doc:"Distância desde a parada anterior (ou desde a loja)"`
}

type CargaEntrega struct {
	CargaResumo
	Observacao     string          `json:"observacao"`
	ContaID        *uuid.UUID      `json:"conta_id" doc:"Caixa do entregador: a conta que recebe o dinheiro e o Pix da porta"`
	ConferidaPapel bool            `json:"conferida_papel"`
	SeparadaEm     *time.Time      `json:"separada_em"`
	Paradas        []ParadaEntrega `json:"paradas"`
	Rota           *RotaCarga      `json:"rota" doc:"Resumo da rota otimizada (ENT-03). Vazio enquanto ninguém otimizou"`
}

// ---------- Escolher vendas ----------

type FiltroElegiveis struct {
	Q             string `query:"q" doc:"Número da venda ou nome do cliente"`
	LojaID        string `query:"loja_id" doc:"Padrão: loja atual"`
	HojeAtrasados bool   `query:"hoje_atrasados" doc:"Só as vendas com prazo de entrega hoje ou já vencido (fuso de Brasília)"`
	PrazoDe       string `query:"prazo_de" doc:"AAAA-MM-DD: prazo de entrega a partir deste dia (inclusive)"`
	PrazoAte      string `query:"prazo_ate" doc:"AAAA-MM-DD: prazo de entrega até este dia (inclusive)"`
	SemPrazo      bool   `query:"sem_prazo" doc:"Só as vendas sem prazo de entrega"`
	Ordem         string `query:"ordem" enum:"numero,bairro,cidade,prazo," doc:"numero (padrão: mais novas primeiro), bairro, cidade (depois bairro) ou prazo (mais antigo primeiro)"`
	Page          int    `query:"page" default:"1" minimum:"1"`
	PerPage       int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

type VendaElegivelEntrega struct {
	PedidoID         uuid.UUID  `json:"pedido_id"`
	NumeroVenda      int64      `json:"numero_venda"`
	ClienteID        *uuid.UUID `json:"cliente_id"`
	ClienteNome      string     `json:"cliente_nome"`
	Bairro           string     `json:"bairro"`
	Cidade           string     `json:"cidade"`
	Total            string     `json:"total"`
	Itens            int        `json:"itens" doc:"Linhas de produto a separar"`
	Situacao         string     `json:"situacao"`
	Pagamento        string     `json:"pagamento" doc:"Resumo das parcelas em aberto (forma e valor)"`
	AReceberSugerido string     `json:"a_receber_sugerido" doc:"Saldo em aberto das parcelas em dinheiro ou Pix: o que se costuma receber na porta"`
	PrazoEntrega     string     `json:"prazo_entrega"`
	Atrasada         bool       `json:"atrasada" doc:"O prazo de entrega já passou (antes de hoje)"`
}

// PrazosElegiveis conta as vendas elegíveis por prazo, sem os filtros de data (só a busca e a loja), para os atalhos da tela.
type PrazosElegiveis struct {
	Hoje      int `json:"hoje"`
	Atrasadas int `json:"atrasadas"`
	Futuras   int `json:"futuras"`
	SemPrazo  int `json:"sem_prazo"`
}

type PaginaElegiveisEntrega struct {
	Items   []VendaElegivelEntrega `json:"items"`
	Total   int                    `json:"total"`
	Page    int                    `json:"page"`
	PerPage int                    `json:"per_page"`
	Prazos  PrazosElegiveis        `json:"prazos"`
}

// elegivelSQL: venda faturada (a situação lança estoque ou financeiro), ainda não entregue e fora de qualquer carga aberta.
const elegivelSQL = `p.etapa = 'venda' AND p.deleted_at IS NULL AND p.loja_id = $1
	AND (sv.lanca_estoque OR sv.lanca_financeiro)
	AND p.situacao_venda_id IS DISTINCT FROM (SELECT situacao_entregue_id FROM entrega_config WHERE tenant_id = app_tenant())
	AND NOT EXISTS (SELECT 1 FROM entrega_paradas pa JOIN entregas e ON e.id = pa.entrega_id
		WHERE pa.pedido_id = p.id AND e.status <> 'cancelada' AND pa.status IN ('pendente', 'chegou', 'adiada', 'entregue'))`

const saldoSQL = `(l.valor + l.juros - l.desconto - l.valor_pago)`

func parseDia(campo, v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	d, ok := br.DataISO(v)
	if !ok {
		return "", apperr.Invalid(map[string]string{campo: br.MsgDataCurta})
	}
	return d.Format("2006-01-02"), nil
}

func (s *Service) Elegiveis(ctx context.Context, fl FiltroElegiveis) (PaginaElegiveisEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.ver"); err != nil {
		return PaginaElegiveisEntrega{}, err
	}
	jan := db.NovaJanela(fl.Page, fl.PerPage, 50, 0)
	fl.Page, fl.PerPage = jan.Page, jan.Per
	de, err := parseDia("prazo_de", fl.PrazoDe)
	if err != nil {
		return PaginaElegiveisEntrega{}, err
	}
	ate, err := parseDia("prazo_ate", fl.PrazoAte)
	if err != nil {
		return PaginaElegiveisEntrega{}, err
	}
	if de != "" && ate != "" && de > ate {
		return PaginaElegiveisEntrega{}, apperr.Invalid(map[string]string{"prazo_ate": "A data final vem antes da inicial."})
	}
	hoje := br.Hoje()
	out := PaginaElegiveisEntrega{Items: []VendaElegivelEntrega{}, Page: fl.Page, PerPage: fl.PerPage}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		q := strings.TrimSpace(fl.Q)
		ps := db.NovasCondicoes().ComArgs(loja)
		arg := ps.Param
		busca := ""
		if q != "" {
			p := arg(db.Contem(strings.ToLower(q)))
			busca = ` AND (p.numero_venda::text = trim('%' FROM ` + p + `) OR lower(coalesce(c.razao_social, c.nome, '')) LIKE ` + p + `)`
		}
		semData := ` FROM pedidos p JOIN situacoes_pedido sv ON sv.id = p.situacao_venda_id LEFT JOIN pessoas c ON c.id = p.cliente_id WHERE ` + elegivelSQL + busca
		// contagem por prazo, antes dos filtros de data (os atalhos da tela mostram o que cada um traria)
		hojeP := arg(hoje)
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE p.prazo_entrega = `+hojeP+`::date), count(*) FILTER (WHERE p.prazo_entrega < `+hojeP+`::date),
			count(*) FILTER (WHERE p.prazo_entrega > `+hojeP+`::date), count(*) FILTER (WHERE p.prazo_entrega IS NULL)`+semData, ps.Args...).
			Scan(&out.Prazos.Hoje, &out.Prazos.Atrasadas, &out.Prazos.Futuras, &out.Prazos.SemPrazo); err != nil {
			return err
		}
		filtro := busca + ` AND ` + hojeP + `::date IS NOT NULL` // mantém o parâmetro em uso em todas as consultas
		if fl.HojeAtrasados {
			filtro += ` AND p.prazo_entrega <= ` + hojeP + `::date`
		}
		if de != "" {
			filtro += ` AND p.prazo_entrega >= ` + arg(de) + `::date`
		}
		if ate != "" {
			filtro += ` AND p.prazo_entrega <= ` + arg(ate) + `::date`
		}
		if fl.SemPrazo {
			filtro += ` AND p.prazo_entrega IS NULL`
		}
		from := ` FROM pedidos p JOIN situacoes_pedido sv ON sv.id = p.situacao_venda_id LEFT JOIN pessoas c ON c.id = p.cliente_id WHERE ` + elegivelSQL + filtro
		if err := tx.QueryRow(ctx, `SELECT count(*)`+from, ps.Args...).Scan(&out.Total); err != nil {
			return err
		}
		ordem := `p.numero_venda DESC`
		switch fl.Ordem {
		case "bairro":
			ordem = `lower(coalesce(e.bairro, '')), lower(coalesce(e.cidade, '')), p.prazo_entrega NULLS LAST, p.numero_venda`
		case "cidade":
			ordem = `lower(coalesce(e.cidade, '')), lower(coalesce(e.bairro, '')), p.prazo_entrega NULLS LAST, p.numero_venda`
		case "prazo":
			ordem = `p.prazo_entrega NULLS LAST, lower(coalesce(e.bairro, '')), p.numero_venda`
		}
		limite, argsJ := jan.SQLParam(ps.Proximo())
		ps.Args = append(ps.Args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT p.id, p.numero_venda, p.cliente_id, coalesce(c.razao_social, c.nome, ''), coalesce(e.bairro, ''), coalesce(e.cidade, ''), p.total, sv.nome,
			(SELECT count(*) FROM pedido_itens i WHERE i.pedido_id = p.id AND i.tipo = 'produto'),
			coalesce((SELECT string_agg(coalesce(f.nome, 'Parcela') || ' ' || to_char(`+saldoSQL+`, 'FM999G999G990D00'), ' · ' ORDER BY l.vencimento)
				FROM lancamentos l LEFT JOIN formas_pagamento f ON f.id = l.forma_pagamento_id
				WHERE l.origem = 'venda' AND l.origem_id = p.id AND l.tipo = 'receber' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND `+saldoSQL+` > 0), ''),
			coalesce((SELECT sum(`+saldoSQL+`) FROM lancamentos l JOIN formas_pagamento f ON f.id = l.forma_pagamento_id
				WHERE l.origem = 'venda' AND l.origem_id = p.id AND l.tipo = 'receber' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND `+saldoSQL+` > 0 AND f.tipo IN ('dinheiro', 'pix')), 0),
			p.prazo_entrega
			FROM pedidos p JOIN situacoes_pedido sv ON sv.id = p.situacao_venda_id LEFT JOIN pessoas c ON c.id = p.cliente_id
			`+lateralEnderecoLista+`
			WHERE `+elegivelSQL+filtro+` ORDER BY `+ordem+limite, ps.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v VendaElegivelEntrega
			var total, sugerido decimal.Decimal
			var prazo *time.Time
			var nv *int64
			if err := rows.Scan(&v.PedidoID, &nv, &v.ClienteID, &v.ClienteNome, &v.Bairro, &v.Cidade, &total, &v.Situacao, &v.Itens, &v.Pagamento, &sugerido, &prazo); err != nil {
				return err
			}
			if nv != nil {
				v.NumeroVenda = *nv
			}
			v.Total, v.AReceberSugerido = num.S2(total), num.S2(sugerido)
			if prazo != nil {
				v.PrazoEntrega = prazo.Format("2006-01-02")
				v.Atrasada = v.PrazoEntrega < hoje
			}
			out.Items = append(out.Items, v)
		}
		return rows.Err()
	})
	return out, err
}

// ---------- Montar a carga ----------

type ParadaEntregaInput struct {
	PedidoID uuid.UUID `json:"pedido_id" jsonschema:"id (uuid) da venda a entregar nesta parada"`
	Receber  bool      `json:"receber,omitempty" required:"false" doc:"Receber na porta o saldo em aberto da venda (dinheiro, Pix ou cartão)"`
}

type CargaEntregaInput struct {
	EntregadorID *uuid.UUID           `json:"entregador_id,omitempty" required:"false" doc:"Funcionário que leva a carga. Vazio: o funcionário do usuário conectado"`
	LojaID       *uuid.UUID           `json:"loja_id,omitempty" required:"false" doc:"Padrão: loja atual"`
	VeiculoID    *uuid.UUID           `json:"veiculo_id,omitempty" required:"false" doc:"Veículo da carga (ENT-02). Vazio: sem veículo"`
	Observacao   string               `json:"observacao,omitempty" required:"false" maxLength:"500" jsonschema:"observações da carga, opcional"`
	Paradas      []ParadaEntregaInput `json:"paradas" minItems:"1" maxItems:"100" doc:"As vendas, na ordem da rota"`
}

func (s *Service) Criar(ctx context.Context, in CargaEntregaInput) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.criar"); err != nil {
		return CargaEntrega{}, err
	}
	out, _, err := idempotencia.Criar(ctx, s.db, func(tx pgx.Tx) (CargaEntrega, error) {
		return s.criarCarga(ctx, tx, in)
	})
	return out, err
}

// criarCarga monta uma carga dentro da transação do chamador (a tela «Montar cargas do dia» cria várias de uma vez, todas ou nenhuma).
func (s *Service) criarCarga(ctx context.Context, tx pgx.Tx, in CargaEntregaInput) (CargaEntrega, error) {
	loja := uuid.Nil
	if in.LojaID != nil {
		loja = *in.LojaID
	}
	loja, err := perms.LojaAlvo(ctx, tx, loja)
	if err != nil {
		return CargaEntrega{}, err
	}
	f := apperr.Fields{}
	entregador := uuid.Nil
	if in.EntregadorID != nil {
		entregador = *in.EntregadorID
	} else if id, ok := meuFuncionario(ctx, tx); ok {
		entregador = id
	} else {
		f.Add("entregador_id", "Escolha o entregador.")
	}
	if entregador != uuid.Nil {
		var ativo bool
		err := tx.QueryRow(ctx, `SELECT ativo FROM funcionarios WHERE id = $1 AND deleted_at IS NULL`, entregador).Scan(&ativo)
		if err == pgx.ErrNoRows || (err == nil && !ativo) {
			f.Add("entregador_id", "Entregador não encontrado ou inativo.")
		} else if err != nil {
			return CargaEntrega{}, err
		}
	}
	if in.VeiculoID != nil {
		var ativo bool
		err := tx.QueryRow(ctx, `SELECT ativo FROM entrega_veiculos WHERE id = $1 AND deleted_at IS NULL`, *in.VeiculoID).Scan(&ativo)
		if err == pgx.ErrNoRows || (err == nil && !ativo) {
			f.Add("veiculo_id", "Veículo não encontrado ou inativo.")
		} else if err != nil {
			return CargaEntrega{}, err
		}
	}
	vistos := map[uuid.UUID]bool{}
	for i, p := range in.Paradas {
		if vistos[p.PedidoID] {
			f.Add(fmt.Sprintf("paradas[%d].pedido_id", i), "Venda repetida na carga.")
		}
		vistos[p.PedidoID] = true
	}
	if err := f.Err(); err != nil {
		return CargaEntrega{}, err
	}
	ids := make([]uuid.UUID, 0, len(in.Paradas))
	for _, par := range in.Paradas {
		ids = append(ids, par.PedidoID)
	}
	if err := travarPedidos(ctx, tx, ids); err != nil { // duas pessoas montando cargas com a mesma venda: a segunda espera e vê a venda já tomada
		return CargaEntrega{}, err
	}
	var conta *uuid.UUID
	err = tx.QueryRow(ctx, `SELECT conta_id FROM entrega_entregadores WHERE funcionario_id = $1`, entregador).Scan(&conta)
	if err != nil && err != pgx.ErrNoRows {
		return CargaEntrega{}, err
	}
	id := uuid.Must(uuid.NewV7())
	numero, err := db.NextCodigo(ctx, tx, "entrega:"+loja.String())
	if err != nil {
		return CargaEntrega{}, err
	}
	p := authctx.Atual(ctx)
	var criador any
	if a := p.AtorID(); a != uuid.Nil {
		criador = a
	}
	if _, err := tx.Exec(ctx, `INSERT INTO entregas (id, tenant_id, loja_id, numero, entregador_id, conta_id, observacao, criada_por, criada_por_nome, veiculo_id)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)`, id, loja, numero, entregador, conta, strings.TrimSpace(in.Observacao), criador, p.Nome, in.VeiculoID); err != nil {
		return CargaEntrega{}, err
	}
	for i, par := range in.Paradas {
		if err := s.adicionarParada(ctx, tx, f, i, id, loja, par, i+1, conta != nil); err != nil {
			return CargaEntrega{}, err
		}
	}
	if err := f.Err(); err != nil {
		return CargaEntrega{}, err
	}
	if err := audit.Log(ctx, tx, "entrega", id, "criada", map[string]any{"numero": numero, "paradas": len(in.Paradas), "entregador_id": entregador}); err != nil {
		return CargaEntrega{}, err
	}
	return carregarEntrega(ctx, tx, id)
}

// travarPedidos trava as vendas (em ordem de id, para duas montagens não se travarem uma à outra) até o fim da transação.
func travarPedidos(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT 1 FROM pedidos WHERE id = ANY($1) ORDER BY id FOR UPDATE`, ids)
	if err != nil {
		return err
	}
	rows.Close()
	return rows.Err()
}

func (s *Service) adicionarParada(ctx context.Context, tx pgx.Tx, f apperr.Fields, i int, entrega, loja uuid.UUID, par ParadaEntregaInput, ordem int, temCaixa bool) error {
	campo := fmt.Sprintf("paradas[%d].pedido_id", i)
	var livre bool
	err := tx.QueryRow(ctx, `SELECT true FROM pedidos p JOIN situacoes_pedido sv ON sv.id = p.situacao_venda_id WHERE p.id = $2 AND `+elegivelSQL, loja, par.PedidoID).Scan(&livre)
	if err == pgx.ErrNoRows {
		f.Add(campo, "Esta venda não está disponível para entrega: precisa estar faturada, nesta loja, e fora de outra carga.")
		return nil
	}
	if err != nil {
		return err
	}
	var saldo decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(`+saldoSQL+`), 0) FROM lancamentos l WHERE l.origem = 'venda' AND l.origem_id = $1 AND l.tipo = 'receber'
		AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND `+saldoSQL+` > 0`, par.PedidoID).Scan(&saldo); err != nil {
		return err
	}
	areceber := decimal.Zero
	if par.Receber {
		if !saldo.IsPositive() {
			f.Add(fmt.Sprintf("paradas[%d].receber", i), "Esta venda não tem saldo a receber.")
			return nil
		}
		if !temCaixa {
			f.Add("entregador_id", "O entregador não tem caixa definido. Selecione a conta dele em Entregas › Configurar antes de montar uma carga com recebimento.")
			return nil
		}
		areceber = saldo
	}
	paradaID := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO entrega_paradas (id, tenant_id, entrega_id, pedido_id, ordem, a_receber) VALUES ($1, app_tenant(), $2, $3, $4, $5)`,
		paradaID, entrega, par.PedidoID, ordem, areceber); err != nil {
		return err
	}
	// só produto se separa; a linha guarda o nome e o código de barras como estavam (a venda não é alterada depois)
	_, err = tx.Exec(ctx, `INSERT INTO entrega_separacao_itens (tenant_id, entrega_id, parada_id, pedido_id, linha, item_id, nome, variacao, codigo_barras, unidade, quantidade)
		SELECT app_tenant(), $1, $2, i.pedido_id, i.ordem, i.item_id, coalesce(pai.nome, it.nome), coalesce(it.variacao, ''), coalesce(it.codigo_barras, ''), i.unidade, i.quantidade
		FROM pedido_itens i JOIN itens it ON it.id = i.item_id LEFT JOIN itens pai ON pai.id = it.pai_id
		WHERE i.pedido_id = $3 AND i.tipo = 'produto' ORDER BY i.ordem`, entrega, paradaID, par.PedidoID)
	return err
}

// ---------- Leitura ----------

type FiltroCargasEntrega struct {
	LojaID       string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	EntregadorID string `query:"entregador_id"`
	Minhas       bool   `query:"minhas" doc:"Só as cargas do funcionário do usuário conectado"`
	Ativas       bool   `query:"ativas" doc:"Somente as não concluídas (separando, pronta ou em rota)"`
	Status       string `query:"status" enum:"separando,pronta,em_rota,concluida,cancelada,"`
	Dia          string `query:"dia" doc:"AAAA-MM-DD: cargas criadas, saídas ou com paradas concluídas nesse dia (fuso de Brasília). Vazio: qualquer dia"`
	Page         int    `query:"page" default:"1" minimum:"1"`
	PerPage      int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

type ResumoDiaEntregas struct {
	CargasNaRua   int    `json:"cargas_na_rua"`
	ParadasFeitas int    `json:"paradas_feitas"`
	ParadasTotal  int    `json:"paradas_total"`
	Recebido      string `json:"recebido"`
	Voltaram      int    `json:"voltaram"`
}

type PaginaCargasEntrega struct {
	Items   []CargaResumo     `json:"items"`
	Total   int               `json:"total"`
	Page    int               `json:"page"`
	PerPage int               `json:"per_page"`
	Resumo  ResumoDiaEntregas `json:"resumo" doc:"Cartões do topo, sobre tudo o que o filtro alcança (sem a paginação)"`
}

const resumoCols = `e.id, e.loja_id, l.nome, e.numero, e.entregador_id, coalesce(f.nome, ''), e.veiculo_id, coalesce(v.placa, ''), e.status,
	(SELECT count(*) FROM entrega_paradas x WHERE x.entrega_id = e.id),
	(SELECT count(*) FROM entrega_paradas x WHERE x.entrega_id = e.id AND x.status = 'entregue'),
	(SELECT count(*) FROM entrega_paradas x WHERE x.entrega_id = e.id AND x.status = 'nao_entregue'),
	(SELECT coalesce(sum(a_receber), 0) FROM entrega_paradas x WHERE x.entrega_id = e.id AND x.status <> 'nao_entregue'),
	(SELECT coalesce(sum(valor_recebido), 0) FROM entrega_paradas x WHERE x.entrega_id = e.id AND x.status = 'entregue'),
	e.created_at, e.saiu_em, e.concluida_em, e.updated_at`
const resumoFrom = ` FROM entregas e JOIN lojas l ON l.id = e.loja_id LEFT JOIN funcionarios f ON f.id = e.entregador_id LEFT JOIN entrega_veiculos v ON v.id = e.veiculo_id`

func lerResumo(r pgx.Row) (CargaResumo, error) {
	var x CargaResumo
	var areceber, recebido decimal.Decimal
	err := r.Scan(&x.ID, &x.LojaID, &x.LojaNome, &x.Numero, &x.EntregadorID, &x.EntregadorNome, &x.VeiculoID, &x.VeiculoPlaca, &x.Status, &x.Paradas, &x.Entregues, &x.NaoEntregues, &areceber, &recebido, &x.CriadaEm, &x.SaiuEm, &x.ConcluidaEm, &x.AtualizadaEm)
	x.AReceber, x.Recebido = num.S2(areceber), num.S2(recebido)
	return x, err
}

func (s *Service) Listar(ctx context.Context, fl FiltroCargasEntrega) (PaginaCargasEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.ver"); err != nil {
		return PaginaCargasEntrega{}, err
	}
	jan := db.NovaJanela(fl.Page, fl.PerPage, 50, 0)
	fl.Page, fl.PerPage = jan.Page, jan.Per
	out := PaginaCargasEntrega{Items: []CargaResumo{}, Page: fl.Page, PerPage: fl.PerPage}
	if fl.Minhas { // o aparelho do entregador sincroniza por aqui: aproveita para acertar a situação que falhou
		s.reprocessarPendentes(ctx, nil, true)
	}
	s.limparGPSAntigo(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var where []string
		ps := &db.Condicoes{}
		arg := ps.Param
		ids, filtrar, err := perms.FiltroLojas(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		if filtrar {
			where = append(where, "e.loja_id = ANY("+arg(ids)+")")
		}
		// PERM-06: a empresa que liga o escopo «entregas» limita a lista às cargas da pessoa ou da equipe dela. Hoje a lista não é restrita.
		pred, err := acesso.Escopo(ctx, tx, acesso.DomEntregas, acesso.OpVer)
		if err != nil {
			return err
		}
		if cond := pred.SQL("e", arg); cond != "" {
			where = append(where, cond)
		}
		if fl.Minhas {
			me, ok := meuFuncionario(ctx, tx)
			if !ok {
				me = uuid.Nil
			}
			where = append(where, "e.entregador_id = "+arg(me))
		}
		campos := apperr.Fields{}
		if id, ok := db.IDFiltro(campos, "entregador_id", fl.EntregadorID); ok {
			where = append(where, "e.entregador_id = "+arg(id))
		}
		if err := campos.Err(); err != nil {
			return err
		}
		if fl.Ativas {
			where = append(where, "e.status IN ('separando', 'pronta', 'em_rota')")
		}
		if fl.Status != "" {
			where = append(where, "e.status = "+arg(fl.Status))
		}
		if fl.Dia != "" {
			d, ok := br.DataISO(fl.Dia)
			if !ok {
				return apperr.Invalid(map[string]string{"dia": br.MsgDataCurta})
			}
			where = append(where, "("+cargaDoDiaSQL(arg(d.Format("2006-01-02")))+")")
		}
		w := ""
		if len(where) > 0 {
			w = " WHERE " + strings.Join(where, " AND ")
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)`+resumoFrom+w, ps.Args...).Scan(&out.Total); err != nil {
			return err
		}
		var recebido decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE e.status = 'em_rota'),
				coalesce(sum((SELECT count(*) FROM entrega_paradas x WHERE x.entrega_id = e.id AND x.status IN ('entregue', 'nao_entregue'))), 0),
				coalesce(sum((SELECT count(*) FROM entrega_paradas x WHERE x.entrega_id = e.id)), 0),
				coalesce(sum((SELECT coalesce(sum(valor_recebido), 0) FROM entrega_paradas x WHERE x.entrega_id = e.id AND x.status = 'entregue')), 0),
				coalesce(sum((SELECT count(*) FROM entrega_paradas x WHERE x.entrega_id = e.id AND x.status = 'nao_entregue')), 0)`+resumoFrom+w+
			ifelse(w == "", " WHERE", " AND")+` e.status <> 'cancelada'`, ps.Args...).Scan(&out.Resumo.CargasNaRua, &out.Resumo.ParadasFeitas, &out.Resumo.ParadasTotal, &recebido, &out.Resumo.Voltaram); err != nil {
			return err
		}
		out.Resumo.Recebido = num.S2(recebido)
		limite, argsJ := jan.SQLParam(ps.Proximo())
		ps.Args = append(ps.Args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT `+resumoCols+resumoFrom+w+` ORDER BY e.created_at DESC`+limite, ps.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, err := lerResumo(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, x)
		}
		return rows.Err()
	})
	return out, err
}

func ifelse(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}

func (s *Service) Obter(ctx context.Context, id uuid.UUID) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.ver"); err != nil {
		return CargaEntrega{}, err
	}
	s.reprocessarPendentes(ctx, []uuid.UUID{id}, false) // acerta sozinho a troca de situação que falhou antes
	var out CargaEntrega
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// o escopo esconde a carga de outra pessoa (404); a que acabou de ser criada é lida por carregarEntrega, sem este corte
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomEntregas, acesso.OpVer, id, "Entrega"); err != nil {
			return err
		}
		var err error
		out, err = carregarEntrega(ctx, tx, id)
		return err
	})
	return out, err
}

// carregarEntrega lê a carga com as paradas e a separação (o RLS confere a empresa; a loja é conferida aqui).
func carregarEntrega(ctx context.Context, tx pgx.Tx, id uuid.UUID) (CargaEntrega, error) {
	var e CargaEntrega
	var err error
	e.CargaResumo, err = lerResumo(tx.QueryRow(ctx, `SELECT `+resumoCols+resumoFrom+` WHERE e.id = $1`, id))
	if err == pgx.ErrNoRows {
		return e, apperr.NotFound("Entrega")
	}
	if err != nil {
		return e, err
	}
	if err := perms.RequireLoja(ctx, tx, e.LojaID); err != nil {
		return e, err
	}
	var rota RotaCarga
	var rotaEm *time.Time
	if err := tx.QueryRow(ctx, `SELECT observacao, conta_id, conferida_papel, separada_em, rota_km::float8, rota_min, rota_provedor, rota_em, origem_lat, origem_lng FROM entregas WHERE id = $1`, id).
		Scan(&e.Observacao, &e.ContaID, &e.ConferidaPapel, &e.SeparadaEm, &rota.Km, &rota.Minutos, &rota.Provedor, &rotaEm, &rota.OrigemLat, &rota.OrigemLng); err != nil {
		return e, err
	}
	if rotaEm != nil {
		rota.OtimizadaEm = *rotaEm
		e.Rota = &rota
	}
	rows, err := tx.Query(ctx, `SELECT pa.id, pa.pedido_id, coalesce(p.numero_venda, 0), pa.ordem, pa.status, p.cliente_id, coalesce(c.razao_social, c.nome, ''), coalesce(c.telefone, ''),
			p.endereco_entrega, coalesce(en.logradouro, ''), coalesce(en.numero, ''), coalesce(en.bairro, ''), coalesce(en.cidade, ''), coalesce(en.uf, ''), coalesce(en.cep, ''),
			p.total, pa.a_receber, pa.valor_recebido, pa.forma_recebimento, pa.recebeu_nome, pa.motivo, pa.depois, pa.chegou_em, pa.concluida_em, pa.lat, pa.lng, pa.distancia_m,
			(pr.foto IS NOT NULL), (pr.assinatura IS NOT NULL), pa.situacao_ok, pa.pendencia, po.lat, po.lng, pa.rota_lat, pa.rota_lng, pa.eta_min, pa.trecho_km::float8
		FROM entrega_paradas pa JOIN pedidos p ON p.id = pa.pedido_id LEFT JOIN pessoas c ON c.id = p.cliente_id
		`+lateralEnderecoCadastro+`
		LEFT JOIN entrega_provas pr ON pr.parada_id = pa.id LEFT JOIN entrega_portas po ON po.pessoa_id = p.cliente_id
		WHERE pa.entrega_id = $1 ORDER BY pa.ordem`, id)
	if err != nil {
		return e, err
	}
	e.Paradas = []ParadaEntrega{}
	for rows.Next() {
		var p ParadaEntrega
		var endJSON []byte
		var lg, nu, ba, ci, uf, cep string
		var total, areceber, recebido decimal.Decimal
		if err := rows.Scan(&p.ID, &p.PedidoID, &p.NumeroVenda, &p.Ordem, &p.Status, &p.ClienteID, &p.ClienteNome, &p.ClienteTelefone, &endJSON, &lg, &nu, &ba, &ci, &uf, &cep,
			&total, &areceber, &recebido, &p.FormaRecebimento, &p.RecebeuNome, &p.Motivo, &p.Depois, &p.ChegouEm, &p.ConcluidaEm, &p.Lat, &p.Lng, &p.DistanciaM,
			&p.TemFoto, &p.TemAssinatura, &p.SituacaoOK, &p.Pendencia, &p.PortaLat, &p.PortaLng, &p.RotaLat, &p.RotaLng, &p.EtaMin, &p.TrechoKm); err != nil {
			rows.Close()
			return e, err
		}
		end, _ := enderecoDaParada(endJSON, enderecoParada{Logradouro: lg, Numero: nu, Bairro: ba, Cidade: ci, UF: uf, CEP: cep})
		cep = end.CEP
		p.Endereco = montarEndereco(end.Logradouro, end.Numero, end.Bairro, end.Cidade, end.UF)
		p.NavegarURL = linkMapa(p.Endereco, cep, p.PortaLat, p.PortaLng)
		p.TotalVenda, p.AReceber, p.ValorRecebido = num.S2(total), num.S2(areceber), num.S2(recebido)
		p.Itens = []SeparacaoItemEntrega{}
		e.Paradas = append(e.Paradas, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return e, err
	}
	if e.Rota != nil {
		for _, p := range e.Paradas {
			if p.RotaLat == nil && p.Status != ParadaEntregue && p.Status != ParadaNaoEntregue {
				e.Rota.SemPonto++
			}
		}
	}
	pos := map[uuid.UUID]int{}
	for i, p := range e.Paradas {
		pos[p.ID] = i
	}
	irows, err := tx.Query(ctx, `SELECT parada_id, id, linha, item_id, nome, variacao, codigo_barras, unidade, quantidade, separado, app_localizacao_estoque(item_id), `+anexo.FotoItem("entrega_separacao_itens.item_id", "(SELECT i.pai_id FROM itens i WHERE i.id = entrega_separacao_itens.item_id)")+` FROM entrega_separacao_itens WHERE entrega_id = $1 ORDER BY linha`, id)
	if err != nil {
		return e, err
	}
	defer irows.Close()
	for irows.Next() {
		var pid uuid.UUID
		var it SeparacaoItemEntrega
		var q, sep decimal.Decimal
		if err := irows.Scan(&pid, &it.ID, &it.Linha, &it.ItemID, &it.Nome, &it.Variacao, &it.CodigoBarras, &it.Unidade, &q, &sep, &it.Localizacao, &it.FotoID); err != nil {
			return e, err
		}
		it.Quantidade, it.Separado = q.StringFixed(3), sep.StringFixed(3)
		if i, ok := pos[pid]; ok {
			e.Paradas[i].Itens = append(e.Paradas[i].Itens, it)
		}
	}
	return e, irows.Err()
}

// montarEndereco é o texto de endereço que o motorista lê: «rua número, bairro, cidade - UF». Parte vazia some, e o « - » só
// aparece quando há o que separar; sem rua, bairro e cidade (cadastro só com UF, comum na importação) o texto é só a UF («SP»),
// nunca « - SP». Com endereço completo a saída é a de sempre.
func montarEndereco(logradouro, numero, bairro, cidade, uf string) string {
	var partes []string
	rua := strings.TrimSpace(strings.TrimSpace(logradouro) + " " + strings.TrimSpace(numero))
	for _, p := range []string{rua, strings.TrimSpace(bairro), strings.TrimSpace(cidade)} {
		if p != "" {
			partes = append(partes, p)
		}
	}
	e := strings.Join(partes, ", ")
	uf = strings.TrimSpace(uf)
	switch {
	case uf == "":
		return e
	case e == "":
		return uf
	}
	return e + " - " + uf
}

// soUF diz se o texto é só a sigla de um estado («SP»): duas letras, nada mais. Busca de mapa com isso não acha lugar nenhum.
func soUF(s string) bool {
	r := []rune(strings.TrimSpace(s))
	return len(r) == 2 && unicode.IsLetter(r[0]) && unicode.IsLetter(r[1])
}

// linkMapa devolve um link do OpenStreetMap (mapa gratuito): o ponto da porta guardado ou a busca do endereço. Endereço vazio, ou
// só a UF sem CEP, não vira busca (não há o que procurar): devolve vazio.
func linkMapa(endereco, cep string, lat, lng *float64) string {
	if lat != nil && lng != nil {
		return fmt.Sprintf("https://www.openstreetmap.org/directions?to=%.6f%%2C%.6f", *lat, *lng)
	}
	q := strings.TrimSpace(endereco)
	if q == "" || (soUF(q) && strings.TrimSpace(cep) == "") {
		return ""
	}
	return "https://www.openstreetmap.org/search?query=" + url.QueryEscape(q+" "+cep)
}

// meuFuncionario devolve o funcionário ligado ao usuário logado.
func meuFuncionario(ctx context.Context, tx pgx.Tx) (uuid.UUID, bool) {
	p := authctx.Atual(ctx)
	if p.UserID == uuid.Nil {
		return uuid.Nil, false
	}
	// chave de API não tem UserID (o dono dela é o criador): continua sem funcionário aqui, como sempre
	id, ok, err := acesso.FuncionarioDoPrincipal(ctx, tx)
	if err != nil || !ok {
		return uuid.Nil, false
	}
	return id, true
}

// podeOperar: o entregador da carga, ou quem pode cancelar entregas (o gestor), mexe nela.
func podeOperar(ctx context.Context, tx pgx.Tx, entregador uuid.UUID) error {
	pred, err := acesso.Escopo(ctx, tx, acesso.DomEntregas, acesso.OpOperar)
	if err != nil {
		return err
	}
	if pred.PermiteFuncionario(entregador) {
		return nil
	}
	return apperr.Forbidden("Esta carga é de outro entregador.")
}

// distanciaM é a distância em metros entre dois pontos (haversine).
func distanciaM(lat1, lng1, lat2, lng2 float64) float64 {
	const r = 6371000.0
	rad := math.Pi / 180
	dLat, dLng := (lat2-lat1)*rad, (lng2-lng1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(a)))
}

func publicar(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, loja uuid.UUID, carga map[string]any) error {
	return eventos.PublicarNaLoja(ctx, tx, tipo, id, &loja, carga)
}

// limparGPSAntigo apaga, depois de 12 meses (mesma regra da LX-05), o ponto de GPS guardado nas paradas (chegada e entrega). O ponto da
// porta do cliente (`entrega_portas`) fica: é ele que leva o entregador ao endereço. Roda de carona na lista, no máximo uma vez por hora
// por empresa e processo, e só toca em linhas que ainda têm ponto.
var ultimaLimpezaGPS sync.Map // empresa -> instante (Unix) da última limpeza

func (s *Service) limparGPSAntigo(ctx context.Context) {
	t := authctx.Atual(ctx).TenantID
	agora := time.Now().Unix()
	if ant, ok := ultimaLimpezaGPS.Load(t); ok && agora-ant.(int64) < 3600 {
		return
	}
	ultimaLimpezaGPS.Store(t, agora)
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE entrega_paradas SET lat = NULL, lng = NULL, precisao_m = NULL, distancia_m = NULL
			WHERE lat IS NOT NULL AND coalesce(concluida_em, chegou_em, updated_at) < now() - interval '12 months'`)
		return err
	})
}
