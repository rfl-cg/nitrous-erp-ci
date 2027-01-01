package entregas

// ENT-03: otimizar a rota da carga. A loja é a saída; cada parada vira um ponto no mapa (a porta guardada da última entrega, o ponto do
// cliente ou o endereço geocodificado uma vez, com o cache de `geocodificacoes` da LX-05); o OSRM escolhe a melhor ordem (plano B: vizinho
// mais próximo). A ordem nova entra pelo mesmo caminho da ordem manual, e cada parada guarda a chegada prevista. A ordem à mão continua valendo.

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/rotas"
)

// Mapas é o que as entregas pedem ao módulo de rotas (LX-05): *rotas.Service.
type Mapas interface {
	PontoDoEndereco(ctx context.Context, texto string) (rotas.Ponto, bool, error)
	PontoEmCache(ctx context.Context, texto string) (p rotas.Ponto, achou, tem bool, err error)
	OtimizarPontos(ctx context.Context, pontos []rotas.Ponto) rotas.Otimizada
	DadosDoMapa() (tilesURL, atribuicao string)
	PMTilesDoMapa() string // MAPA-01: arquivo PMTiles do mapa vetorial; vazio = peças raster
}

// ComMapas liga o serviço de mapas (sem ele, otimizar a rota responde que o recurso não está disponível).
func (s *Service) ComMapas(m Mapas) *Service {
	s.mapas = m
	return s
}

// minutosParado é o tempo contado em cada parada para a chegada prevista da seguinte.
const minutosParado = 5

type RotaCarga struct {
	Km          *float64  `json:"km" doc:"Distância total da rota. Vazio quando a ordem mudou manualmente depois de otimizar"`
	Minutos     *int      `json:"minutos" doc:"Tempo de direção, sem as paradas"`
	Aviso       string    `json:"aviso" doc:"Só na resposta de otimizar: pendências (endereços ainda sendo localizados, serviço de mapas indisponível)"`
	Provedor    string    `json:"provedor" enum:"osrm,valhalla,proximidade," doc:"osrm ou valhalla: rotas reais pelas ruas; proximidade: plano B, em linha reta"`
	OtimizadaEm time.Time `json:"otimizada_em"`
	OrigemLat   *float64  `json:"origem_lat" doc:"A loja, de origem da carga. Vazio: a loja não tem endereço no cadastro fiscal ou ele não foi encontrado"`
	OrigemLng   *float64  `json:"origem_lng"`
	SemPonto    int       `json:"sem_ponto" doc:"Paradas em aberto não encontradas no mapa (posicionadas no fim da rota)"`
}

// ---------- ordem ----------

// aplicarOrdem grava a ordem das paradas (todas, cada uma uma vez). Caminho único da ordem manual e da otimizada.
func aplicarOrdem(ctx context.Context, tx pgx.Tx, id uuid.UUID, ids []uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT id FROM entrega_paradas WHERE entrega_id = $1`, id)
	if err != nil {
		return err
	}
	atuais, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	if len(atuais) != len(ids) {
		return apperr.Invalid(map[string]string{"paradas": "Informe todas as paradas da carga, cada uma uma vez."})
	}
	conhecidas := map[uuid.UUID]bool{}
	for _, a := range atuais {
		conhecidas[a] = true
	}
	for _, p := range ids {
		if !conhecidas[p] {
			return apperr.Invalid(map[string]string{"paradas": "Informe todas as paradas da carga, cada uma uma vez."})
		}
		delete(conhecidas, p)
	}
	for i, p := range ids {
		if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET ordem = $2, updated_at = now() WHERE id = $1`, p, -(i + 1)); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE entrega_paradas SET ordem = -ordem WHERE entrega_id = $1`, id)
	return err
}

// invalidarCalculo apaga o que a ordem antiga previa (km, minutos e chegadas); os pontos das paradas ficam para o mapa.
func invalidarCalculo(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET eta_min = NULL, trecho_km = NULL WHERE entrega_id = $1`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE entregas SET rota_km = NULL, rota_min = NULL, rota_provedor = '' WHERE id = $1 AND rota_em IS NOT NULL`, id)
	return err
}

// ---------- otimizar ----------

type paradaRota struct {
	id         uuid.UUID
	status     string
	porta      *rotas.Ponto
	ancora     *rotas.Ponto
	guardado   *rotas.Ponto // ponto da última otimização (só vale para parada que não vai mais mudar)
	endereco   string       // texto para o serviço de mapas; vazio = sem endereço utilizável
	pontoAchou bool
	ponto      rotas.Ponto
}

// aberta: a parada ainda pode mudar de lugar. Entregue, não entregue e «cheguei» (o entregador já está lá) ficam fixas na frente.
func (p paradaRota) aberta() bool { return p.status == ParadaPendente || p.status == ParadaAdiada }

// maxBuscasNovas limita os endereços novos consultados ao serviço de mapas numa chamada (o público atende 1 por segundo).
const maxBuscasNovas = 25

func (s *Service) Otimizar(ctx context.Context, id uuid.UUID) (CargaEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.criar|vendas.entregas.editar"); err != nil {
		return CargaEntrega{}, err
	}
	if s.mapas == nil {
		return CargaEntrega{}, apperr.Conflict("Os mapas não estão disponíveis neste ambiente.")
	}
	// 1) lê a carga e os endereços (sem rede dentro da transação)
	var ps []paradaRota
	var statusCarga string
	var origemTxt string
	var loja uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := travarEntrega(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := podeOperar(ctx, tx, e.entregador); err != nil && !perms.Has(ctx, "vendas.entregas.criar") {
			return err
		}
		if e.status == StatusConcluida || e.status == StatusCancelada {
			return apperr.Conflict("Esta carga já foi encerrada.")
		}
		loja, statusCarga = e.loja, e.status
		rows, err := tx.Query(ctx, `SELECT pa.id, pa.status, p.endereco_entrega, coalesce(en.logradouro, ''), coalesce(en.numero, ''), coalesce(en.bairro, ''), coalesce(en.cidade, ''), coalesce(en.uf, ''),
				po.lat, po.lng, an.lat::float8, an.lng::float8, pa.rota_lat, pa.rota_lng
			FROM entrega_paradas pa JOIN pedidos p ON p.id = pa.pedido_id
			`+lateralEnderecoCadastro+`
			LEFT JOIN entrega_portas po ON po.pessoa_id = p.cliente_id LEFT JOIN cliente_ancoras an ON an.pessoa_id = p.cliente_id
			WHERE pa.entrega_id = $1 ORDER BY pa.ordem`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x paradaRota
			var endJSON []byte
			var lg, nu, ba, ci, uf string
			var pl, pg, al, ag, rl, rg *float64
			if err := rows.Scan(&x.id, &x.status, &endJSON, &lg, &nu, &ba, &ci, &uf, &pl, &pg, &al, &ag, &rl, &rg); err != nil {
				return err
			}
			end, sobrescreve := enderecoDaParada(endJSON, enderecoParada{Logradouro: lg, Numero: nu, Bairro: ba, Cidade: ci, UF: uf})
			lg, nu, ba, ci, uf = end.Logradouro, end.Numero, end.Bairro, end.Cidade, end.UF
			if pl != nil && pg != nil && !sobrescreve {
				x.porta = &rotas.Ponto{Lat: *pl, Lng: *pg}
			}
			if al != nil && ag != nil && !sobrescreve {
				x.ancora = &rotas.Ponto{Lat: *al, Lng: *ag}
			}
			x.endereco, _ = rotas.TextoEndereco(lg, nu, ba, ci, uf)
			if rl != nil && rg != nil {
				x.guardado = &rotas.Ponto{Lat: *rl, Lng: *rg}
			}
			ps = append(ps, x)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		var lg, nu, ba, ci, uf string
		err = tx.QueryRow(ctx, `SELECT logradouro, numero, bairro, cidade, uf FROM fiscal_lojas WHERE loja_id = $1`, loja).Scan(&lg, &nu, &ba, &ci, &uf)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		origemTxt, _ = rotas.TextoEndereco(lg, nu, ba, ci, uf)
		return nil
	})
	if err != nil {
		return CargaEntrega{}, err
	}

	// 2) acha os pontos (o cache evita repetir a consulta; o serviço público atende uma por segundo, então há um teto por chamada)
	buscas, faltam, falhas := 0, 0, 0
	achar := func(texto string) (rotas.Ponto, bool) {
		if texto == "" {
			return rotas.Ponto{}, false
		}
		if p, ok, tem, err := s.mapas.PontoEmCache(ctx, texto); err == nil && tem {
			return p, ok
		}
		if buscas >= maxBuscasNovas {
			faltam++
			return rotas.Ponto{}, false
		}
		buscas++
		p, ok, err := s.mapas.PontoDoEndereco(ctx, texto)
		if err != nil {
			falhas++
			return rotas.Ponto{}, false
		}
		return p, ok
	}
	var abertas []int
	for i := range ps {
		x := &ps[i]
		switch {
		case x.porta != nil:
			x.ponto, x.pontoAchou = *x.porta, true
		case x.ancora != nil:
			x.ponto, x.pontoAchou = *x.ancora, true
		case !x.aberta() && x.guardado != nil:
			x.ponto, x.pontoAchou = *x.guardado, true
		case x.aberta() || x.status != ParadaNaoEntregue:
			x.ponto, x.pontoAchou = achar(x.endereco)
		}
		if x.aberta() {
			abertas = append(abertas, i)
		}
	}
	if len(abertas) == 0 {
		return CargaEntrega{}, apperr.Conflict("Esta carga não tem paradas pendentes para otimizar.")
	}
	var loja0 *rotas.Ponto // a loja: pino do mapa e, sem entrega feita, a saída
	if p, ok := achar(origemTxt); ok {
		loja0 = &p
	}
	// em rota: a parte que já andou fica como está e a otimização parte da última parada já feita (ou onde o entregador está)
	inicio := loja0
	if statusCarga == StatusEmRota {
		for i := range ps {
			if !ps[i].aberta() && ps[i].pontoAchou && ps[i].status != ParadaNaoEntregue {
				p := ps[i].ponto
				inicio = &p
			}
		}
	}
	var locais []int // índices em ps das paradas abertas com ponto, na ordem atual
	for _, i := range abertas {
		if ps[i].pontoAchou {
			locais = append(locais, i)
		}
	}
	if len(locais) == 0 {
		if falhas > 0 {
			return CargaEntrega{}, apperr.Conflict("O serviço de mapas está indisponível. Tente novamente em instantes.")
		}
		if faltam > 0 {
			return CargaEntrega{}, apperr.Conflict(fmt.Sprintf("%d endereços ainda sendo localizados: otimize novamente.", faltam))
		}
		return CargaEntrega{}, apperr.Invalid(map[string]string{"paradas": "Nenhuma parada foi localizada no mapa. Confira o endereço dos clientes."})
	}
	var aviso string
	switch {
	case faltam > 0:
		aviso = fmt.Sprintf("%d %s ainda sendo localizados: otimize novamente para incluí-los.", faltam, ifelse(faltam == 1, "endereço", "endereços"))
	case falhas > 0:
		aviso = fmt.Sprintf("O serviço de mapas não respondeu para %d %s: otimize novamente em instantes.", falhas, ifelse(falhas == 1, "endereço", "endereços"))
	}

	// 3) a melhor ordem: parte do início (ou, sem ele, da primeira parada)
	var pontos []rotas.Ponto
	if inicio != nil {
		pontos = append(pontos, *inicio)
	}
	for _, i := range locais {
		pontos = append(pontos, ps[i].ponto)
	}
	res := s.mapas.OtimizarPontos(ctx, pontos)
	desloc := 0
	if inicio != nil {
		desloc = 1
	}
	novoLocais := make([]int, 0, len(locais))
	for _, k := range res.Ordem {
		if k >= desloc {
			novoLocais = append(novoLocais, locais[k-desloc])
		}
	}
	if len(novoLocais) != len(locais) {
		return CargaEntrega{}, apperr.Conflict("Não foi possível calcular a rota. Tente novamente.")
	}
	// chegadas previstas: pernas da rota (com início, a primeira parte dele; sem, a primeira parada é a saída)
	type previsto struct {
		eta *int // nil: o serviço não devolveu as pernas, a previsão fica vazia (NULL) em vez de zero
		km  *float64
	}
	prev := map[int]previsto{}
	trechos := res.Trechos
	if len(trechos) != len(res.Ordem)-1 {
		trechos = nil
	}
	acumulado, kmTotal := 0.0, 0.0
	for n, i := range novoLocais {
		var km, min float64
		leg := n - 1 + desloc // índice da perna que chega nesta parada
		if leg >= 0 && trechos != nil && leg < len(trechos) {
			km, min = trechos[leg].Km, trechos[leg].Minutos
		}
		acumulado += min
		kmTotal += km
		if trechos != nil {
			eta, kmParada := int(math.Round(acumulado))+n*minutosParado, math.Round(km*10)/10
			prev[i] = previsto{eta: &eta, km: &kmParada}
		}
	}
	kmTotal = math.Round(kmTotal*10) / 10
	minTotal := int(math.Round(acumulado))
	if trechos == nil { // sem pernas: usa os totais do serviço
		kmTotal, minTotal = res.Km, res.Minutos
	}

	// ordem final: o que já foi feito fica na frente, depois a rota nova, depois o que não tem ponto
	var ordem []uuid.UUID
	for _, x := range ps {
		if !x.aberta() {
			ordem = append(ordem, x.id)
		}
	}
	for _, i := range novoLocais {
		ordem = append(ordem, ps[i].id)
	}
	for _, i := range abertas {
		if !ps[i].pontoAchou {
			ordem = append(ordem, ps[i].id)
		}
	}

	var out CargaEntrega
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := travarEntrega(ctx, tx, id)
		if err != nil {
			return err
		}
		if e.status == StatusConcluida || e.status == StatusCancelada {
			return apperr.Conflict("Esta carga já foi encerrada.")
		}
		// a carga pode ter mudado enquanto os mapas respondiam (parada entregue, ordem mexida): então o cálculo não vale
		rows, err := tx.Query(ctx, `SELECT id, status FROM entrega_paradas WHERE entrega_id = $1 ORDER BY ordem`, id)
		if err != nil {
			return err
		}
		type linha struct {
			id     uuid.UUID
			status string
		}
		var agora []linha
		for rows.Next() {
			var l linha
			if err := rows.Scan(&l.id, &l.status); err != nil {
				rows.Close()
				return err
			}
			agora = append(agora, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(agora) != len(ps) {
			return apperr.Conflict("A carga mudou enquanto a rota era calculada. Tente novamente.")
		}
		mudouOrdem := false
		for i, x := range ps {
			if agora[i].id != x.id {
				mudouOrdem = true
			}
		}
		if mudouOrdem {
			return apperr.Conflict("A ordem mudou enquanto otimizava; tente novamente.")
		}
		for i, x := range ps {
			if agora[i].status != x.status {
				return apperr.Conflict("A carga mudou enquanto a rota era calculada. Tente novamente.")
			}
		}
		if err := aplicarOrdem(ctx, tx, id, ordem); err != nil {
			return err
		}
		// o que foi feito guarda o ponto que já tinha; só a previsão some
		if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET eta_min = NULL, trecho_km = NULL, updated_at = now() WHERE entrega_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET rota_lat = NULL, rota_lng = NULL WHERE entrega_id = $1 AND status IN ('pendente', 'adiada')`, id); err != nil {
			return err
		}
		for i, x := range ps {
			if !x.pontoAchou {
				continue
			}
			if x.aberta() {
				pv := prev[i]
				if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET rota_lat = $2, rota_lng = $3, eta_min = $4, trecho_km = $5 WHERE id = $1`, x.id, x.ponto.Lat, x.ponto.Lng, pv.eta, pv.km); err != nil {
					return err
				}
			} else if _, err := tx.Exec(ctx, `UPDATE entrega_paradas SET rota_lat = $2, rota_lng = $3 WHERE id = $1 AND rota_lat IS NULL`, x.id, x.ponto.Lat, x.ponto.Lng); err != nil {
				return err
			}
		}
		var oLat, oLng *float64
		if loja0 != nil {
			oLat, oLng = &loja0.Lat, &loja0.Lng
		}
		if _, err := tx.Exec(ctx, `UPDATE entregas SET rota_km = $2, rota_min = $3, rota_provedor = $4, rota_em = now(), origem_lat = $5, origem_lng = $6, updated_at = now() WHERE id = $1`,
			id, kmTotal, minTotal, res.Provedor, oLat, oLng); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "entrega", id, "rota_otimizada", map[string]any{"numero": e.numero, "km": kmTotal, "minutos": minTotal, "provedor": res.Provedor, "paradas": len(locais)}); err != nil {
			return err
		}
		out, err = carregarEntrega(ctx, tx, id)
		return err
	})
	if err == nil && out.Rota != nil {
		out.Rota.Aviso = aviso
	}
	return out, err
}
