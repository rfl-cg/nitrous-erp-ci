package rotas

import (
	"bytes"
	"context"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/perms"
)

const (
	maxPontosMapa  = 3000 // acima disso o mapa pede filtro (o navegador desenha tudo)
	mesesCurvaMapa = 12
	ttlCurvaMapa   = 5 * time.Minute
	maxDiasAgendar = 365
)

// norm devolve a expressão SQL que normaliza um texto para comparar nomes de bairro e cidade (sem acento, caixa nem espaços nas pontas): o motor de busca (platform/busca).
func norm(col string) string { return busca.SemAcento("trim(" + col + ")") }

// cacheCurvaMapa guarda por alguns minutos a curva ABC de cada empresa: a conta varre as vendas de 12 meses e o mapa é refeito a cada filtro.
type cacheCurvaMapa struct {
	mu sync.Mutex
	m  map[string]curvaGuardada
}

type curvaGuardada struct {
	em     time.Time
	classe map[uuid.UUID]string
}

func (s *Service) classesABC(ctx context.Context, tx pgx.Tx, de, ate string) (map[uuid.UUID]string, error) {
	chave := authctx.Atual(ctx).TenantID.String() + "|" + de + "|" + ate
	c := &s.curvas
	c.mu.Lock()
	if g, ok := c.m[chave]; ok && time.Since(g.em) < ttlCurvaMapa {
		c.mu.Unlock()
		return g.classe, nil
	}
	c.mu.Unlock()
	classe, err := s.classesABCClientes(ctx, tx, de, ate)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.m == nil || len(c.m) > 500 {
		c.m = map[string]curvaGuardada{}
	}
	c.m[chave] = curvaGuardada{time.Now(), classe}
	c.mu.Unlock()
	return classe, nil
}

// MapaCarteira devolve os pontos do mapa da carteira. As coordenadas são as dos endereços dos clientes e das prospecções.
// Os filtros (região, curva, situação, rota de amanhã) rodam no SQL. A carteira é a da empresa (cliente não tem loja); as prospecções
// respeitam as lojas do usuário. Cliente sem vendedor não tem carteira nem rota: só entra na contagem «sem_vendedor».
func (s *Service) MapaCarteira(ctx context.Context, fl FiltroMapaCarteira) (MapaCarteira, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil { // 403 antes de validar o filtro
		return MapaCarteira{}, err
	}
	var vend *uuid.UUID
	if fl.VendedorID != "" {
		id, err := uuid.Parse(fl.VendedorID)
		if err != nil {
			return MapaCarteira{}, apperr.Invalid(map[string]string{"vendedor_id": "Vendedor inválido."})
		}
		vend = &id
	}
	hoje := br.DataEm(s.agora())
	amanha := fmtData(dataDe(hoje).AddDate(0, 0, 1))
	mesIni := hoje[:8] + "01"
	out := MapaCarteira{Hoje: hoje, Amanha: amanha, Clientes: []ClienteMapa{}, Prospeccoes: []ProspeccaoMapa{}, Buracos: []BuracoCobertura{}, Cidades: []string{}, Bairros: []string{}}
	cidade, bairro := strings.TrimSpace(fl.Cidade), strings.TrimSpace(fl.Bairro)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if vend, err = vendedorDaPositivacao(ctx, tx, vend); err != nil {
			return err
		}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		// a curva sai em todo ponto (selo no pino e na lista): é a do relatório «Curva ABC de clientes» dos últimos 12 meses
		curvas, err := s.classesABC(ctx, tx, fmtData(dataDe(mesIni).AddDate(0, -(mesesCurvaMapa-1), 0)), hoje)
		if err != nil {
			return err
		}
		var curvaIDs any // nil = sem filtro de curva
		if fl.Curva != "" {
			ids := []uuid.UUID{}
			for id, c := range curvas {
				if c == fl.Curva {
					ids = append(ids, id)
				}
			}
			curvaIDs = ids
		}
		cte := `WITH base AS (SELECT p.id, p.nome, coalesce(e.bairro, '') bairro, coalesce(e.cidade, '') cidade, f.id fid, f.nome fnome, a.lat::float8 lat, a.lng::float8 lng,
				CASE WHEN u.d IS NULL THEN NULL ELSE ($2::date - u.d)::int END dsc, coalesce(u.d >= $3::date, false) comprou,
				CASE WHEN v.d IS NULL THEN NULL ELSE ($2::date - v.d)::int END dsv,
				EXISTS (SELECT 1 FROM rotas_visita_paradas pa JOIN rotas_visita r ON r.id = pa.rota_id WHERE pa.pessoa_id = p.id AND r.data = $4::date AND r.cancelada_em IS NULL) amanha
			FROM pessoas p JOIN funcionarios f ON f.id = p.vendedor_id
			LEFT JOIN LATERAL (SELECT * FROM pessoa_enderecos x WHERE x.pessoa_id = p.id ORDER BY x.principal DESC, x.ordem LIMIT 1) e ON true
			LEFT JOIN cliente_ancoras a ON a.pessoa_id = p.id
			LEFT JOIN LATERAL (SELECT max(x.data_venda) AS d FROM pedidos x WHERE x.cliente_id = p.id AND x.etapa = 'venda' AND x.deleted_at IS NULL) u ON true
			LEFT JOIN LATERAL (SELECT max(x.dia) AS d FROM visitas x WHERE x.pessoa_id = p.id AND x.resultado NOT IN ('em_andamento', 'sem_checkout')) v ON true
			WHERE p.papel = 'cliente' AND p.deleted_at IS NULL AND p.ativo AND ($1::uuid IS NULL OR p.vendedor_id = $1)
			  AND ($5 = '' OR ` + norm("e.cidade") + " = $5)" + `
			  AND ($6 = '' OR ` + norm("e.bairro") + " = $6)" + `
			  AND ($7::uuid[] IS NULL OR p.id = ANY($7))),
			sit AS (SELECT base.*, CASE WHEN comprou THEN 'positivado' WHEN dsc > $11::int THEN 'em_risco' WHEN dsc IS NULL OR dsc > $9::int THEN 'sem_compra'
				WHEN dsv IS NULL OR dsv > $10::int THEN 'sem_visita' ELSE 'regular' END situacao FROM base WHERE (NOT $8::boolean OR amanha))
			`
		args := []any{vend, hoje, mesIni, amanha, normGo(cidade), normGo(bairro), curvaIDs, fl.RotaAmanha, fl.SemCompraDias, fl.SemVisitaDias, emRiscoDias}

		// totais: os clientes com ponto por situação, antes do filtro de situação, e os sem ponto
		tr, err := tx.Query(ctx, cte+`SELECT coalesce(situacao, ''), lat IS NULL, count(*)::int, count(*) FILTER (WHERE amanha)::int FROM sit GROUP BY 1, 2`, args...)
		if err != nil {
			return err
		}
		for tr.Next() {
			var sit string
			var semPonto bool
			var n, rota int
			if err := tr.Scan(&sit, &semPonto, &n, &rota); err != nil {
				tr.Close()
				return err
			}
			t := &out.Totais
			if semPonto {
				t.SemPonto += n
				continue
			}
			t.NaRotaAmanha += rota
			switch sit {
			case "positivado":
				t.Positivados += n
			case "em_risco":
				t.EmRisco += n
			case "sem_compra":
				t.SemCompra += n
			case "sem_visita":
				t.SemVisita += n
			default:
				t.Regulares += n
			}
		}
		tr.Close()
		if err := tr.Err(); err != nil {
			return err
		}

		rows, err := tx.Query(ctx, cte+`SELECT id, nome, bairro, cidade, fid, fnome, lat, lng, dsc, dsv, amanha, situacao FROM sit
			WHERE lat IS NOT NULL AND ($12 = '' OR situacao = $12) ORDER BY lower(nome), id LIMIT $13`, append(args, fl.Situacao, maxPontosMapa+1)...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var c ClienteMapa
			if err := rows.Scan(&c.ID, &c.Nome, &c.Bairro, &c.Cidade, &c.Vendedor.ID, &c.Vendedor.Nome, &c.Lat, &c.Lng, &c.DiasSemCompra, &c.DiasSemVisita, &c.NaRotaAmanha, &c.Situacao); err != nil {
				rows.Close()
				return err
			}
			if len(out.Clientes) >= maxPontosMapa {
				out.Truncado = true
				continue
			}
			c.Curva = curvas[c.ID]
			out.Clientes = append(out.Clientes, c)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		// opções dos filtros (a carteira do vendedor escolhido, sem os filtros de região) e quem está sem vendedor
		of, err := tx.Query(ctx, `SELECT DISTINCT coalesce(e.cidade, ''), coalesce(e.bairro, '') FROM pessoas p
			LEFT JOIN LATERAL (SELECT * FROM pessoa_enderecos x WHERE x.pessoa_id = p.id ORDER BY x.principal DESC, x.ordem LIMIT 1) e ON true
			WHERE p.papel = 'cliente' AND p.deleted_at IS NULL AND p.ativo AND p.vendedor_id IS NOT NULL AND ($1::uuid IS NULL OR p.vendedor_id = $1)`, vend)
		if err != nil {
			return err
		}
		cidades, bairros := map[string]bool{}, map[string]bool{}
		for of.Next() {
			var c, b string
			if err := of.Scan(&c, &b); err != nil {
				of.Close()
				return err
			}
			if c != "" {
				cidades[c] = true
			}
			if b != "" && (cidade == "" || normGo(c) == normGo(cidade)) {
				bairros[b] = true
			}
		}
		of.Close()
		if err := of.Err(); err != nil {
			return err
		}
		out.Cidades, out.Bairros = chavesOrdenadas(cidades), chavesOrdenadas(bairros)
		if vend == nil {
			if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM pessoas WHERE papel = 'cliente' AND deleted_at IS NULL AND ativo AND vendedor_id IS NULL`).Scan(&out.Totais.SemVendedor); err != nil {
				return err
			}
		}

		// prospecções abertas (como na tela de Prospecção: sem interesse e já convertidas ficam de fora), só das lojas do usuário
		const abertas = `NOT p.sem_interesse AND p.cliente_id IS NULL AND ($1::uuid IS NULL OR p.vendedor_id = $1) AND (NOT $3::boolean OR p.loja_id = ANY($4))`
		// PERM-06: o escopo «prospecção» da empresa vale também no mapa (sem regra o corte é nenhum, como sempre)
		predProsp, err := acesso.Escopo(ctx, tx, acesso.DomProspeccao, acesso.OpVer)
		if err != nil {
			return err
		}
		condProsp, argsProsp := predProsp.AnexarA([]any{vend, normGo(bairro), restrito, lojas, maxPontosMapa + 1}, "p")
		if condProsp != "" {
			condProsp = " AND " + condProsp
		}
		pr, err := tx.Query(ctx, `SELECT p.id, p.nome, p.bairro, p.porte, p.vendedor_id, coalesce(f.nome, ''), p.lat::float8, p.lng::float8
			FROM prospeccoes p LEFT JOIN funcionarios f ON f.id = p.vendedor_id
			WHERE `+abertas+` AND ($2 = '' OR `+norm("p.bairro")+` = $2)`+condProsp+`
			ORDER BY p.criado_em DESC, p.id LIMIT $5`, argsProsp...)
		if err != nil {
			return err
		}
		for pr.Next() {
			var x ProspeccaoMapa
			var vid *uuid.UUID
			var vnome string
			if err := pr.Scan(&x.ID, &x.Nome, &x.Bairro, &x.Porte, &vid, &vnome, &x.Lat, &x.Lng); err != nil {
				pr.Close()
				return err
			}
			if len(out.Prospeccoes) >= maxPontosMapa {
				out.Truncado = true
				continue
			}
			if vid != nil {
				x.Vendedor = &IDNome{ID: *vid, Nome: vnome}
			}
			out.Prospeccoes = append(out.Prospeccoes, x)
		}
		pr.Close()
		if err := pr.Err(); err != nil {
			return err
		}

		condBuraco, argsBuraco := predProsp.AnexarA([]any{vend, normGo(bairro), restrito, lojas}, "p")
		if condBuraco != "" {
			condBuraco = " AND " + condBuraco
		}
		// buracos de cobertura: bairro (sem acento, caixa nem espaços) com prospecção aberta e nenhum cliente da carteira (a do vendedor escolhido, se houver)
		bu, err := tx.Query(ctx, `SELECT min(p.bairro), count(*)::int, avg(p.lat)::float8, avg(p.lng)::float8
			FROM prospeccoes p
			WHERE `+abertas+` AND trim(p.bairro) <> '' AND ($2 = '' OR `+norm("p.bairro")+` = $2)`+condBuraco+`
			  AND NOT EXISTS (SELECT 1 FROM pessoas c JOIN pessoa_enderecos e ON e.pessoa_id = c.id
				WHERE c.papel = 'cliente' AND c.deleted_at IS NULL AND c.ativo AND c.vendedor_id IS NOT NULL AND ($1::uuid IS NULL OR c.vendedor_id = $1) AND `+norm("e.bairro")+` = `+norm("p.bairro")+`)
			GROUP BY `+norm("p.bairro")+` ORDER BY count(*) DESC, lower(min(p.bairro))`, argsBuraco...)
		if err != nil {
			return err
		}
		defer bu.Close()
		for bu.Next() {
			var b BuracoCobertura
			if err := bu.Scan(&b.Bairro, &b.Prospeccoes, &b.Lat, &b.Lng); err != nil {
				return err
			}
			out.Buracos = append(out.Buracos, b)
		}
		return bu.Err()
	})
	return out, err
}

// normGo é a mesma normalização de norm(), feita em Go (texto vazio continua vazio).
func normGo(s string) string { return busca.Norm(strings.TrimSpace(s)) }

func chavesOrdenadas(m map[string]bool) []string {
	l := make([]string, 0, len(m))
	for k := range m {
		l = append(l, k)
	}
	sort.Strings(l)
	return l
}

// AgendarDoMapa põe vários clientes na rota de um dia (a de cada vendedor da carteira), na melhor posição. Mesmas regras de AdicionarVisita:
// o vendedor agenda só a própria carteira (rotas.visitar); o gestor, a de qualquer um (rotas.editar). Quem já está na rota do dia não repete.
func (s *Service) AgendarDoMapa(ctx context.Context, in AgendarMapaInput) (AgendarMapaSaida, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil { // 403 antes de validar a data
		return AgendarMapaSaida{}, err
	}
	f := apperr.Fields{}
	dia := dataValida(f, "data", in.Data)
	if err := f.Err(); err != nil {
		return AgendarMapaSaida{}, err
	}
	hoje := br.DataEm(s.agora())
	if fmtData(dia) < hoje {
		return AgendarMapaSaida{}, apperr.Invalid(map[string]string{"data": "Escolha hoje ou um dia à frente."})
	}
	if fmtData(dia) > fmtData(dataDe(hoje).AddDate(0, 0, maxDiasAgendar)) {
		return AgendarMapaSaida{}, apperr.Invalid(map[string]string{"data": "Agende no máximo um ano à frente."})
	}
	out := AgendarMapaSaida{Data: in.Data, JaNaRota: []uuid.UUID{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja := authctx.Atual(ctx).LojaID
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		fl := apperr.Fields{}
		if err := confere(ctx, tx, fl, "cliente_ids", "clientes", in.ClienteIDs...); err != nil {
			return err
		}
		if err := fl.Err(); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, vendedor_id FROM pessoas WHERE id = ANY($1) ORDER BY array_position($1, id)`, in.ClienteIDs)
		if err != nil {
			return err
		}
		type par struct {
			cli  uuid.UUID
			vend *uuid.UUID
		}
		var pares []par
		for rows.Next() {
			var p par
			if err := rows.Scan(&p.cli, &p.vend); err != nil {
				rows.Close()
				return err
			}
			pares = append(pares, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		vistos := map[uuid.UUID]bool{}
		rotasTocadas := map[uuid.UUID][]uuid.UUID{}
		for _, p := range pares {
			if vistos[p.cli] {
				continue
			}
			vistos[p.cli] = true
			if p.vend == nil {
				return apperr.Invalid(map[string]string{"cliente_ids": "Há cliente sem vendedor na carteira: ele não tem rota."})
			}
			vid, _, err := alvoVendedor(ctx, tx, *p.vend, true)
			if err != nil {
				return err
			}
			var jaTem bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rotas_visita_paradas pa JOIN rotas_visita r ON r.id = pa.rota_id
				WHERE pa.pessoa_id = $1 AND r.vendedor_id = $2 AND r.loja_id = $3 AND r.data = $4::date AND r.cancelada_em IS NULL)`, p.cli, vid, loja, in.Data).Scan(&jaTem); err != nil {
				return err
			}
			if jaTem {
				out.JaNaRota = append(out.JaNaRota, p.cli)
				continue
			}
			rota, err := s.inserirVisita(ctx, tx, vid, loja, in.Data, p.cli, "melhor")
			if err != nil {
				return err
			}
			rotasTocadas[rota] = append(rotasTocadas[rota], p.cli)
			out.Agendados++
		}
		rotasOrdem := slices.SortedFunc(maps.Keys(rotasTocadas), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
		for _, rota := range rotasOrdem {
			clis := rotasTocadas[rota]
			if err := audit.Log(ctx, tx, "rota_visita", rota, "agendar_lote_mapa", map[string]any{"clientes": len(clis), "data": in.Data}); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}
