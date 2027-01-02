package rotas

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/endereco"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// emRiscoDias: o cliente que já comprou e está há mais de 60 dias sem comprar é «carteira em risco» (o mesmo corte do N-03).
const emRiscoDias = 60

func dataValida(f apperr.Fields, campo, s string) time.Time {
	t, _ := br.ParseDataMsg(f, campo, strings.TrimSpace(s), br.MsgDataNoFormato)
	return t
}

// periodoEVendedor confere o filtro das listas de rotas e de visitas contestadas: as duas datas (já com o padrão de cada lista) e o
// vendedor, que é opcional (nil = todos). Os erros dos três campos voltam juntos.
func periodoEVendedor(de, ate, vendedorID string) (*uuid.UUID, error) {
	f := apperr.Fields{}
	dataValida(f, "de", de)
	dataValida(f, "ate", ate)
	var vend *uuid.UUID
	if vendedorID != "" {
		id, err := uuid.Parse(vendedorID)
		if err != nil {
			f.Add("vendedor_id", "Vendedor inválido.")
		}
		vend = &id
	}
	return vend, f.Err()
}

// ---------- Leitura ----------

type rotaBase struct {
	id, loja, vendedor uuid.UUID
	data, nome         string
	vendedorNome       string
	serie, cancelada   bool
	km                 *float64
	min                *int
}

const rotaCols = `r.id, r.loja_id, r.vendedor_id, r.data::text, r.nome, f.nome, r.serie_id IS NOT NULL, r.cancelada_em IS NOT NULL, r.km_previsto::float8, r.min_previsto`

func (b *rotaBase) scan(row pgx.Row) error {
	return row.Scan(&b.id, &b.loja, &b.vendedor, &b.data, &b.nome, &b.vendedorNome, &b.serie, &b.cancelada, &b.km, &b.min)
}

func (b rotaBase) resumo(c CumprimentoRota) RotaVisitaResumo {
	return RotaVisitaResumo{ID: b.id, LojaID: b.loja, Data: b.data, Nome: b.nome, Vendedor: IDNome{b.vendedor, b.vendedorNome}, Repete: b.serie, Cancelada: b.cancelada, Cumprimento: c}
}

// cumprimento é calculado na hora, a partir das visitas e dos pedidos (nenhum contador guardado).
func cumprimento(ctx context.Context, tx pgx.Tx, b rotaBase) (CumprimentoRota, error) {
	var c CumprimentoRota
	err := tx.QueryRow(ctx, `
		WITH vis AS (SELECT DISTINCT pessoa_id FROM visitas WHERE vendedor_id = $1 AND loja_id = $2 AND dia = $3 AND resultado <> 'sem_checkout' AND NOT (resultado = 'em_andamento' AND dia < (now() AT TIME ZONE 'America/Sao_Paulo')::date))
		SELECT (SELECT count(*) FROM rotas_visita_paradas WHERE rota_id = $4),
		       (SELECT count(*) FROM rotas_visita_paradas p WHERE p.rota_id = $4 AND p.pessoa_id IN (SELECT pessoa_id FROM vis)),
		       (SELECT count(*) FROM visitas WHERE vendedor_id = $1 AND loja_id = $2 AND dia = $3 AND status = 'contestada' AND revisao IS NULL),
		       (SELECT count(*) FROM pedidos pd WHERE pd.deleted_at IS NULL AND pd.vendedor_id = $1 AND pd.loja_id = $2
		          AND timezone('America/Sao_Paulo', pd.created_at)::date = $3 AND pd.cliente_id IN (SELECT pessoa_id FROM vis)),
		       (SELECT coalesce(sum(pd.total), 0)::text FROM pedidos pd WHERE pd.deleted_at IS NULL AND pd.vendedor_id = $1 AND pd.loja_id = $2
		          AND timezone('America/Sao_Paulo', pd.created_at)::date = $3 AND pd.cliente_id IN (SELECT pessoa_id FROM vis))`,
		b.vendedor, b.loja, b.data, b.id).Scan(&c.Paradas, &c.Visitadas, &c.Contestadas, &c.Pedidos, &c.Valor)
	return c, err
}

const paradaCols = `p.id, p.pessoa_id, pe.nome, coalesce(e.logradouro, '') || CASE WHEN coalesce(e.numero, '') <> '' THEN ', ' || e.numero ELSE '' END,
	coalesce(e.bairro, ''), coalesce(e.cidade, ''), coalesce(pe.celular, pe.telefone, ''), p.ordem, p.minutos,
	a.lat::float8, a.lng::float8, coalesce(a.origem, ''), coalesce(a.raio_m, $1),
	(SELECT max(x.data_venda)::text FROM pedidos x WHERE x.cliente_id = pe.id AND x.etapa = 'venda' AND x.deleted_at IS NULL),
	v.id, coalesce(v.status, ''), coalesce(v.resultado, ''),
	(SELECT count(*) FROM pedidos pd WHERE pd.deleted_at IS NULL AND pd.cliente_id = p.pessoa_id AND pd.vendedor_id = $2 AND pd.loja_id = $3 AND timezone('America/Sao_Paulo', pd.created_at)::date = $4::date AND v.id IS NOT NULL),
	(SELECT coalesce(sum(pd.total), 0)::text FROM pedidos pd WHERE pd.deleted_at IS NULL AND pd.cliente_id = p.pessoa_id AND pd.vendedor_id = $2 AND pd.loja_id = $3 AND timezone('America/Sao_Paulo', pd.created_at)::date = $4::date AND v.id IS NOT NULL),
	coalesce(fr.frequencia, ''), p.data_original::text, p.rolada_em IS NOT NULL, v.checkin_em, v.duracao_s, coalesce(v.curta, false), coalesce(v.aguarda_pedido, false)`

// lateralEnderecoClienteRota é o endereço principal (alias e) que as paradas e a lista de clientes da rota mostram: rua, número, bairro e cidade.
func lateralEnderecoClienteRota(pessoaCol string) string {
	return endereco.Lateral("e", pessoaCol, endereco.Logradouro, endereco.Numero, endereco.Bairro, endereco.Cidade)
}

var paradaFrom = `FROM rotas_visita_paradas p JOIN pessoas pe ON pe.id = p.pessoa_id
	` + lateralEnderecoClienteRota("pe.id") + `
	LEFT JOIN cliente_ancoras a ON a.pessoa_id = p.pessoa_id
	LEFT JOIN cliente_visita_frequencia fr ON fr.pessoa_id = p.pessoa_id
	LEFT JOIN LATERAL (SELECT id, status, resultado, checkin_em, duracao_s, curta, aguarda_pedido FROM visitas z WHERE z.vendedor_id = $2 AND z.loja_id = $3 AND z.dia = $4::date AND z.pessoa_id = p.pessoa_id AND z.resultado <> 'sem_checkout' ORDER BY z.checkin_em DESC LIMIT 1) v ON true`

func paradasDe(ctx context.Context, tx pgx.Tx, rota uuid.UUID, b rotaBase, raioPadrao int) ([]ParadaRotaVisita, error) {
	rows, err := tx.Query(ctx, `SELECT `+paradaCols+` `+paradaFrom+` WHERE p.rota_id = $5 ORDER BY p.ordem`, raioPadrao, b.vendedor, b.loja, b.data, rota)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ParadaRotaVisita{}
	for rows.Next() {
		var p ParadaRotaVisita
		var checkin *time.Time
		var dur *int
		if err := rows.Scan(&p.ID, &p.ClienteID, &p.Nome, &p.Endereco, &p.Bairro, &p.Cidade, &p.Telefone, &p.Ordem, &p.Minutos, &p.Lat, &p.Lng, &p.AncoraOrigem, &p.RaioM,
			&p.UltimaCompra, &p.VisitaID, &p.VisitaStatus, &p.Resultado, &p.Pedidos, &p.Valor,
			&p.Frequencia, &p.DataOriginal, &p.Rolada, &checkin, &dur, &p.Curta, &p.AguardaPedido); err != nil {
			return nil, err
		}
		completarParada(&p, b.data, checkin, dur)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// CRM de campo, fase 3: quantos alertas de oportunidade, execução e ruptura cada cliente da rota tem
	ids := make([]uuid.UUID, len(out))
	for i, p := range out {
		ids[i] = p.ClienteID
	}
	crm, err := crmDosClientes(ctx, tx, br.Hoje(), ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if c := crm[out[i].ClienteID]; c != nil {
			out[i].AlertasCRM = len(c.Alertas)
		}
	}
	return out, nil
}

func (s *Service) carregarRota(ctx context.Context, tx pgx.Tx, b rotaBase, raioPadrao int) (RotaVisita, error) {
	c, err := cumprimento(ctx, tx, b)
	if err != nil {
		return RotaVisita{}, err
	}
	out := RotaVisita{RotaVisitaResumo: b.resumo(c), KmPrevisto: b.km, MinPrevisto: b.min}
	if out.Paradas, err = paradasDe(ctx, tx, b.id, b, raioPadrao); err != nil {
		return out, err
	}
	out.Visitas, err = visitasWhere(ctx, tx, `v.vendedor_id = $1 AND v.loja_id = $2 AND v.dia = $3::date`, []any{b.vendedor, b.loja, b.data}, "v.checkin_em")
	return out, err
}

func (s *Service) rotaBase(ctx context.Context, tx pgx.Tx, id uuid.UUID) (rotaBase, error) {
	var b rotaBase
	err := b.scan(tx.QueryRow(ctx, `SELECT `+rotaCols+` FROM rotas_visita r JOIN funcionarios f ON f.id = r.vendedor_id WHERE r.id = $1`, id))
	if err == pgx.ErrNoRows {
		return b, apperr.NotFound("Rota")
	}
	if err != nil {
		return b, err
	}
	if err := perms.RequireLoja(ctx, tx, b.loja); err != nil {
		return b, err
	}
	// PERM-06: com o escopo «visitas» ativo, a rota de outro vendedor (fora da equipe) não é encontrada. Em modo compatível, nada muda.
	pred, err := acesso.EscopoDaConfiguracao(ctx, tx, acesso.DomVisitas, acesso.OpVer)
	if err != nil {
		return b, err
	}
	if ok, err := pred.Existe(ctx, tx, id); err != nil || !ok {
		if err == nil {
			err = apperr.NotFound("Rota")
		}
		return b, err
	}
	return b, nil
}

// ListarRotas devolve as rotas do período (padrão: hoje) na loja, com o cumprimento de cada uma.
func (s *Service) ListarRotas(ctx context.Context, fl FiltroRotas) ([]RotaVisitaResumo, error) {
	if err := perms.Require(ctx, PermVer+"|"+PermEditar); err != nil {
		return nil, err
	}
	de, ate := br.Hoje(), ""
	if fl.De != "" {
		de = fl.De
	}
	ate = de
	if fl.Ate != "" {
		ate = fl.Ate
	}
	vend, err := periodoEVendedor(de, ate, fl.VendedorID)
	if err != nil {
		return nil, err
	}
	out := []RotaVisitaResumo{}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		pred, err := acesso.EscopoDaConfiguracao(ctx, tx, acesso.DomVisitas, acesso.OpVer)
		if err != nil {
			return err
		}
		cond, args := pred.AnexarA([]any{loja, de, ate, vend}, "r")
		if cond != "" {
			cond = " AND " + cond
		}
		rows, err := tx.Query(ctx, `SELECT `+rotaCols+` FROM rotas_visita r JOIN funcionarios f ON f.id = r.vendedor_id
			WHERE r.loja_id = $1 AND r.data BETWEEN $2 AND $3 AND r.cancelada_em IS NULL AND ($4::uuid IS NULL OR r.vendedor_id = $4)`+cond+`
			ORDER BY r.data, f.nome LIMIT 501`, args...)
		if err != nil {
			return err
		}
		var bases []rotaBase
		for rows.Next() {
			var b rotaBase
			if err := b.scan(rows); err != nil {
				rows.Close()
				return err
			}
			bases = append(bases, b)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		bases = db.TetoLista(ctx, "rotas-visita", bases, 500)
		for _, b := range bases {
			c, err := cumprimento(ctx, tx, b)
			if err != nil {
				return err
			}
			out = append(out, b.resumo(c))
		}
		return nil
	})
	return out, err
}

func (s *Service) ObterRota(ctx context.Context, id uuid.UUID) (RotaVisita, error) {
	if err := perms.Require(ctx, PermVer+"|"+PermEditar); err != nil {
		return RotaVisita{}, err
	}
	var out RotaVisita
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		b, err := s.rotaBase(ctx, tx, id)
		if err != nil {
			return err
		}
		cfg, err := s.lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		out, err = s.carregarRota(ctx, tx, b, cfg.RaioPadraoM)
		return err
	})
	return out, err
}

// ---------- Montar ----------

func validarParadas(f apperr.Fields, ps []ParadaInput) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(ps))
	vistos := map[uuid.UUID]bool{}
	if len(ps) == 0 { // o MCP não passa pelo minItems do HTTP: sem isto a edição apagava todas as paradas
		f.Add("paradas", "Escolha ao menos um cliente para a rota.")
	}
	texto.CabeLista(f, "paradas", len(ps), texto.MaxParadasRota, "A lista de clientes da rota")
	for _, p := range ps {
		if vistos[p.ClienteID] {
			f.Add("paradas", "O mesmo cliente aparece duas vezes na rota.")
		}
		vistos[p.ClienteID] = true
		ids = append(ids, p.ClienteID)
	}
	return ids
}

func inserirParadas(ctx context.Context, tx pgx.Tx, rota uuid.UUID, ps []ParadaInput) error {
	for i, p := range ps {
		min := p.Minutos
		if min == 0 {
			min = 30
		}
		if _, err := tx.Exec(ctx, `INSERT INTO rotas_visita_paradas (tenant_id, rota_id, pessoa_id, ordem, minutos) VALUES (app_tenant(), $1, $2, $3, $4)`, rota, p.ClienteID, i+1, min); err != nil {
			return err
		}
	}
	return nil
}

// maxRepetirSemanas é o teto de repetir_semanas; a tag de RotaVisitaInput repete o número.
const maxRepetirSemanas = 12

// validarRepeticao confere repetir_semanas antes do laço que grava uma rota por semana (ROB-130): o MCP não lê a tag, e um número
// enorme virava milhões de gravações numa transação.
func validarRepeticao(f apperr.Fields, semanas int) {
	if semanas < 0 || semanas > maxRepetirSemanas {
		f.Add("repetir_semanas", fmt.Sprintf("Repita a rota por 0 a %d semanas.", maxRepetirSemanas))
	}
}

// CriarRota monta a rota de um vendedor para um dia. Com repetir_semanas, cria a mesma rota nos próximos dias iguais da semana.
func (s *Service) CriarRota(ctx context.Context, in RotaVisitaInput) (RotaCriada, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return RotaCriada{}, err
	}
	f := apperr.Fields{}
	data := dataValida(f, "data", in.Data)
	ids := validarParadas(f, in.Paradas)
	validarRepeticao(f, in.RepetirSemanas)
	if err := f.Err(); err != nil {
		return RotaCriada{}, err
	}
	out := RotaCriada{Repetidas: []string{}, Ignoradas: []string{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaAlvo(ctx, tx, num.Val(in.LojaID))
		if err != nil {
			return err
		}
		fl := apperr.Fields{}
		if err := confere(ctx, tx, fl, "loja_id", "lojas", loja); err != nil {
			return err
		}
		if err := confere(ctx, tx, fl, "vendedor_id", "funcionarios", in.VendedorID); err != nil {
			return err
		}
		if err := confere(ctx, tx, fl, "paradas", "clientes", ids...); err != nil {
			return err
		}
		if err := fl.Err(); err != nil {
			return err
		}
		var serie *uuid.UUID
		if in.RepetirSemanas > 0 {
			id := uuid.New()
			serie = &id
		}
		var principalID uuid.UUID
		for i := 0; i <= in.RepetirSemanas; i++ {
			dia := data.AddDate(0, 0, 7*i).Format("2006-01-02")
			var existe bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rotas_visita WHERE loja_id = $1 AND vendedor_id = $2 AND data = $3 AND cancelada_em IS NULL)`, loja, in.VendedorID, dia).Scan(&existe); err != nil {
				return err
			}
			if existe {
				if i == 0 {
					return apperr.Conflict("Este vendedor já tem uma rota neste dia. Abra a rota existente para alterar os clientes.")
				}
				out.Ignoradas = append(out.Ignoradas, dia)
				continue
			}
			id := uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(ctx, `INSERT INTO rotas_visita (id, tenant_id, loja_id, vendedor_id, data, nome, serie_id, km_previsto, min_previsto, criada_por)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)`, id, loja, in.VendedorID, dia, strings.TrimSpace(in.Nome), serie, in.KmPrevisto, in.MinPrevisto, num.UUIDOuNil(authctx.Atual(ctx).AtorID())); err != nil {
				return err
			}
			if err := inserirParadas(ctx, tx, id, in.Paradas); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "rota_visita", id, "criar", map[string]any{"data": dia, "vendedor_id": in.VendedorID, "paradas": len(in.Paradas)}); err != nil {
				return err
			}
			if i == 0 {
				principalID = id
			} else {
				out.Repetidas = append(out.Repetidas, dia)
			}
		}
		out.Rota, err = s.rotaCompleta(ctx, tx, principalID)
		return err
	})
	return out, err
}

func (s *Service) rotaCompleta(ctx context.Context, tx pgx.Tx, id uuid.UUID) (RotaVisita, error) {
	b, err := s.rotaBase(ctx, tx, id)
	if err != nil {
		return RotaVisita{}, err
	}
	cfg, err := s.lerConfig(ctx, tx)
	if err != nil {
		return RotaVisita{}, err
	}
	return s.carregarRota(ctx, tx, b, cfg.RaioPadraoM)
}

// EditarRota troca o nome e a lista de clientes (na ordem). Cliente que sai perde a parada; as visitas já feitas ficam.
func (s *Service) EditarRota(ctx context.Context, id uuid.UUID, in RotaVisitaEdicao) (RotaVisita, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return RotaVisita{}, err
	}
	f := apperr.Fields{}
	ids := validarParadas(f, in.Paradas)
	if err := f.Err(); err != nil {
		return RotaVisita{}, err
	}
	var out RotaVisita
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		b, err := s.rotaBase(ctx, tx, id)
		if err != nil {
			return err
		}
		if b.cancelada {
			return apperr.Conflict("Esta rota foi cancelada.")
		}
		fl := apperr.Fields{}
		if err := confere(ctx, tx, fl, "paradas", "clientes", ids...); err != nil {
			return err
		}
		if err := fl.Err(); err != nil {
			return err
		}
		// as paradas que saem: as visitas delas perdem só o vínculo com a parada
		if _, err := tx.Exec(ctx, `UPDATE visitas SET parada_id = NULL WHERE parada_id IN (SELECT id FROM rotas_visita_paradas WHERE rota_id = $1 AND NOT (pessoa_id = ANY($2)))`, id, ids); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM rotas_visita_paradas WHERE rota_id = $1 AND NOT (pessoa_id = ANY($2))`, id, ids); err != nil {
			return err
		}
		for i, p := range in.Paradas {
			min := p.Minutos
			if min == 0 {
				min = 30
			}
			if _, err := tx.Exec(ctx, `INSERT INTO rotas_visita_paradas (tenant_id, rota_id, pessoa_id, ordem, minutos) VALUES (app_tenant(), $1, $2, $3, $4)
				ON CONFLICT (rota_id, pessoa_id) DO UPDATE SET ordem = $3, minutos = $4`, id, p.ClienteID, i+1, min); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE rotas_visita SET nome = $2, km_previsto = $3, min_previsto = $4, updated_at = now() WHERE id = $1`, id, strings.TrimSpace(in.Nome), in.KmPrevisto, in.MinPrevisto); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "rota_visita", id, "editar", map[string]any{"paradas": len(in.Paradas)}); err != nil {
			return err
		}
		out, err = s.rotaCompleta(ctx, tx, id)
		return err
	})
	return out, err
}

// CancelarRota tira a rota da agenda do vendedor. Nada é apagado: as visitas que já aconteceram continuam no histórico.
func (s *Service) CancelarRota(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(perms.SemPlano(ctx), PermEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.rotaBase(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE rotas_visita SET cancelada_em = coalesce(cancelada_em, now()), updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		// prospecções encaminhadas a esta rota voltam a ficar só com o vendedor («Minhas»), prontas para outro encaminhamento
		if _, err := tx.Exec(ctx, `UPDATE prospeccoes SET rota_id = NULL WHERE rota_id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "rota_visita", id, "cancelar", nil)
	})
}

// ---------- Melhor ordem ----------

func (s *Service) SugerirOrdem(ctx context.Context, in SugerirOrdemInput) (OrdemSugerida, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return OrdemSugerida{}, err
	}
	out := OrdemSugerida{ClienteIDs: []uuid.UUID{}, SemPonto: []uuid.UUID{}}
	var pontos []Ponto
	var comPonto []uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		validarParadas(f, paradasDeIDs(in.ClienteIDs))
		if err := confere(ctx, tx, f, "cliente_ids", "clientes", in.ClienteIDs...); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		for _, id := range in.ClienteIDs {
			var lat, lng float64
			switch err := tx.QueryRow(ctx, `SELECT lat::float8, lng::float8 FROM cliente_ancoras WHERE pessoa_id = $1`, id).Scan(&lat, &lng); err {
			case nil:
				pontos = append(pontos, Ponto{lat, lng})
				comPonto = append(comPonto, id)
			case pgx.ErrNoRows:
				out.SemPonto = append(out.SemPonto, id)
			default:
				return err
			}
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if len(pontos) < 2 {
		out.ClienteIDs = append(comPonto, out.SemPonto...)
		out.SemPonto = []uuid.UUID{}
		out.Provedor = "proximidade"
		return out, nil
	}
	ident := make([]int, len(pontos))
	for i := range ident {
		ident[i] = i
	}
	out.KmAntes = distanciaDaOrdem(pontos, ident)
	o, err := s.mapas.Otimizar(ctx, pontos)
	if err != nil || len(o.Ordem) != len(pontos) {
		ordem, km, min := ordemPorProximidade(pontos)
		o = Otimizada{Ordem: ordem, Km: km, Minutos: min, Provedor: "proximidade"}
	}
	for _, i := range o.Ordem {
		out.ClienteIDs = append(out.ClienteIDs, comPonto[i])
	}
	out.ClienteIDs = append(out.ClienteIDs, out.SemPonto...)
	out.Km, out.Minutos, out.Provedor = o.Km, o.Minutos, o.Provedor
	return out, nil
}

func paradasDeIDs(ids []uuid.UUID) []ParadaInput {
	ps := make([]ParadaInput, len(ids))
	for i, id := range ids {
		ps[i].ClienteID = id
	}
	return ps
}

// ---------- Clientes para a rota ----------

func (s *Service) ClientesParaRota(ctx context.Context, fl FiltroClientesRota) (PaginaClientesRota, error) {
	if err := perms.Require(ctx, PermVer+"|"+PermEditar); err != nil {
		return PaginaClientesRota{}, err
	}
	var vend *uuid.UUID
	if fl.VendedorID != "" {
		id, err := uuid.Parse(fl.VendedorID)
		if err != nil {
			return PaginaClientesRota{}, apperr.Invalid(map[string]string{"vendedor_id": "Vendedor inválido."})
		}
		vend = &id
	}
	jan := db.NovaJanela(fl.Page, fl.PerPage, 50, 200)
	page, per := jan.Page, jan.Per
	hoje := br.Hoje()
	q := db.Contem(strings.ToLower(strings.TrimSpace(fl.Q)))
	out := PaginaClientesRota{Items: []ClienteParaRota{}, Page: page, PerPage: per, Bairros: []string{}, Cidades: []string{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		base := `FROM pessoas p
			` + lateralEnderecoClienteRota("p.id") + `
			LEFT JOIN cliente_ancoras a ON a.pessoa_id = p.id
			LEFT JOIN LATERAL (SELECT max(x.data_venda) AS d FROM pedidos x WHERE x.cliente_id = p.id AND x.etapa = 'venda' AND x.deleted_at IS NULL) u ON true
			WHERE p.papel = 'cliente' AND p.deleted_at IS NULL AND p.ativo AND ($1::uuid IS NULL OR p.vendedor_id = $1)`
		const filtros = ` AND ($2 = '%%' OR lower(p.nome) LIKE $2 OR lower(coalesce(p.razao_social, '')) LIKE $2 OR coalesce(p.documento, '') LIKE $2)
			AND ($3 = '' OR lower(coalesce(e.cidade, '')) = lower($3)) AND ($4 = '' OR lower(coalesce(e.bairro, '')) = lower($4))
			AND ($5::int = 0 OR u.d IS NULL OR u.d < $6::date - $5::int)
			AND (NOT $7::boolean OR (u.d IS NOT NULL AND u.d < $6::date - $8::int))`
		limite, argsJ := jan.SQLParam(9)
		rows, err := tx.Query(ctx, `SELECT p.id, p.nome, coalesce(e.logradouro, '') || CASE WHEN coalesce(e.numero, '') <> '' THEN ', ' || e.numero ELSE '' END, coalesce(e.bairro, ''), coalesce(e.cidade, ''),
			u.d::text, CASE WHEN u.d IS NULL THEN NULL ELSE ($6::date - u.d)::int END, coalesce(a.origem, ''), a.lat::float8, a.lng::float8, count(*) OVER ()
			`+base+filtros+` ORDER BY lower(p.nome), p.id`+limite, append([]any{vend, q, strings.TrimSpace(fl.Cidade), strings.TrimSpace(fl.Bairro), fl.SemCompraDias, hoje, fl.EmRisco, emRiscoDias}, argsJ...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c ClienteParaRota
			if err := rows.Scan(&c.ID, &c.Nome, &c.Endereco, &c.Bairro, &c.Cidade, &c.UltimaCompra, &c.DiasSemCompra, &c.AncoraOrigem, &c.Lat, &c.Lng, &out.Total); err != nil {
				return err
			}
			c.EmRisco = c.DiasSemCompra != nil && *c.DiasSemCompra > emRiscoDias
			out.Items = append(out.Items, c)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		for col, dst := range map[string]*[]string{"e.bairro": &out.Bairros, "e.cidade": &out.Cidades} {
			r2, err := tx.Query(ctx, `SELECT DISTINCT `+col+` `+base+` AND coalesce(`+col+`, '') <> '' ORDER BY 1 LIMIT 200`, vend)
			if err != nil {
				return err
			}
			l, err := pgx.CollectRows(r2, pgx.RowTo[string])
			if err != nil {
				return err
			}
			*dst = l
		}
		return nil
	})
	return out, err
}
