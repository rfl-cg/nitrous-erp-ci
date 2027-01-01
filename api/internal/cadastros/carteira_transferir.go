package cadastros

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/perms"
)

// CRM-G02: «Transferir carteira». Move os clientes de um vendedor para outro (pelo mesmo caminho da ação em massa «trocar_vendedor»,
// trocarVendedorTx) e leva junto as oportunidades abertas deles e a parte da meta de valor do mês. A comissão dos pedidos já feitos
// FICA com quem vendeu (decisão do Rafael, 02/12): o pedido guarda o vendedor da venda e esta rotina nunca mexe em pedido.

// maxCarteiraLote é o teto de clientes de uma transferência; acima disso, o filtro precisa ser mais estreito.
const maxCarteiraLote = 5000

// semVendedor é o «sem vendedor» nos arrays de ids enviados ao banco (uuid[] com NULL é frágil; o SQL trata este valor como nulo).
var semVendedor = uuid.Nil

// FiltroTransferencia diz quais clientes entram. Sem «de_vendedor_id» e sem «cliente_ids», entram os clientes que estão sem vendedor.
type FiltroTransferencia struct {
	DeVendedorID *uuid.UUID  `json:"de_vendedor_id,omitempty" required:"false" doc:"Vendedor que cede a carteira. Vazio (e sem cliente_ids): os clientes que estão sem vendedor"`
	RegiaoID     *uuid.UUID  `json:"regiao_id,omitempty" required:"false" doc:"Só os clientes cujo endereço está nesta região (a região mais específica que cobre o endereço)"`
	UF           string      `json:"uf,omitempty" required:"false" doc:"Só os clientes do estado (sigla)"`
	Cidade       string      `json:"cidade,omitempty" required:"false" maxLength:"80" doc:"Só os clientes da cidade (sem diferença de acento ou caixa)"`
	Bairro       string      `json:"bairro,omitempty" required:"false" maxLength:"80" doc:"Só os clientes do bairro (sem diferença de acento ou caixa)"`
	ClienteIDs   []uuid.UUID `json:"cliente_ids,omitempty" required:"false" maxItems:"1000" doc:"Só estes clientes (os que não corresponderem aos outros filtros não são incluídos)"`
}

// PreviaTransferenciaIn é o pedido da prévia: o que mudaria, sem mudar nada.
type PreviaTransferenciaIn struct {
	FiltroTransferencia
	ParaVendedorID     uuid.UUID `json:"para_vendedor_id" doc:"Vendedor que recebe a carteira"`
	LevarOportunidades *bool     `json:"levar_oportunidades,omitempty" required:"false" doc:"As oportunidades abertas dos clientes passam junto (padrão: sim)"`
	LevarMeta          *bool     `json:"levar_meta,omitempty" required:"false" doc:"A parte da meta de valor do mês, proporcional aos clientes que saem, passa junto (padrão: sim)"`
}

// TransferirCarteiraIn é o pedido de transferência.
type TransferirCarteiraIn struct {
	PreviaTransferenciaIn
	Motivo string `json:"motivo,omitempty" required:"false" maxLength:"300" doc:"Motivo da transferência da carteira (registrado no histórico)"`
	Chave  string `json:"chave,omitempty" required:"false" maxLength:"80" doc:"Chave de idempotência: repetir a mesma chave devolve o lote que já foi feito, sem mover nada novamente. Vazio: o servidor gera uma"`
}

func (in PreviaTransferenciaIn) levarOportunidades() bool {
	return in.LevarOportunidades == nil || *in.LevarOportunidades
}
func (in PreviaTransferenciaIn) levarMeta() bool { return in.LevarMeta == nil || *in.LevarMeta }

// PreviaTransferencia é o que a transferência faria.
type PreviaTransferencia struct {
	Clientes      int      `json:"clientes" doc:"Clientes transferidos de vendedor"`
	Oportunidades int      `json:"oportunidades" doc:"Oportunidades abertas que passam junto"`
	MetaValor     string   `json:"meta_valor" doc:"Parte da meta de valor do mês que passa para o novo vendedor (reais)"`
	Amostra       []string `json:"amostra" doc:"Nomes dos primeiros clientes (até 10)"`
}

// LoteCarteira é uma transferência já feita (uma linha do histórico).
type LoteCarteira struct {
	ID             uuid.UUID       `json:"id"`
	Chave          string          `json:"chave"`
	DeVendedorID   *uuid.UUID      `json:"de_vendedor_id"`
	DeNome         string          `json:"de_nome" doc:"Vazio quando os clientes estavam sem vendedor"`
	ParaVendedorID uuid.UUID       `json:"para_vendedor_id"`
	ParaNome       string          `json:"para_nome"`
	Motivo         string          `json:"motivo"`
	Filtro         json.RawMessage `json:"filtro" doc:"O filtro e as opções usados"`
	Clientes       int             `json:"clientes"`
	Oportunidades  int             `json:"oportunidades"`
	MetaValor      string          `json:"meta_valor"`
	CriadaPor      string          `json:"criada_por"`
	CriadaEm       time.Time       `json:"criada_em"`
	Repetido       bool            `json:"repetido" doc:"true: a chave já tinha sido usada e este é o lote de antes; nenhum cliente foi movido nesta chamada"`
}

// MovimentoCarteira é um cliente movido por um lote.
type MovimentoCarteira struct {
	ID             uuid.UUID  `json:"id"`
	PessoaID       uuid.UUID  `json:"pessoa_id"`
	PessoaNome     string     `json:"pessoa_nome"`
	DeVendedorID   *uuid.UUID `json:"de_vendedor_id"`
	DeNome         string     `json:"de_nome"`
	ParaVendedorID *uuid.UUID `json:"para_vendedor_id"`
	ParaNome       string     `json:"para_nome"`
	Oportunidades  int        `json:"oportunidades"`
	CriadaEm       time.Time  `json:"criada_em"`
}

// tiposCarteira: o que `confere` valida na carteira (RLS ativo: só ids da empresa).
var tiposCarteira = db.Tipos{"funcionarios": db.Funcionarios, "clientes": db.Clientes}

type planoCarteira struct {
	ids         []uuid.UUID
	de          []uuid.UUID // vendedor de cada cliente antes (semVendedor = nenhum)
	nomes       []string
	porVendedor map[uuid.UUID]int // quantos saem de cada vendedor
}

var sqlAlvoCarteira = `SELECT p.id, p.nome, coalesce(p.vendedor_id, '00000000-0000-0000-0000-000000000000'::uuid), coalesce(e.cep,''), coalesce(e.bairro,''), coalesce(e.cidade,''), coalesce(e.uf,'')
	FROM pessoas p ` + endereco.Lateral("e", "p.id", endereco.CEP, endereco.Bairro, endereco.Cidade, endereco.UF) + `
	WHERE p.papel = 'cliente' AND p.deleted_at IS NULL
	AND ($1::uuid IS NULL OR p.vendedor_id = $1)
	AND (NOT $2::boolean OR p.vendedor_id IS NULL)
	AND (cardinality($3::uuid[]) = 0 OR p.id = ANY($3))
	AND ($4::text = '' OR ` + busca.SemAcento("e.cidade") + ` = $4)
	AND ($5::text = '' OR ` + busca.SemAcento("e.bairro") + ` = $5)
	AND ($6::text = '' OR upper(coalesce(e.uf,'')) = $6)
	AND p.vendedor_id IS DISTINCT FROM $7
	ORDER BY p.nome, p.id LIMIT $8`

const travaAlvoCarteira = ` FOR UPDATE OF p`

// montarPlano resolve quais clientes entram (e trava as linhas quando vai gravar). Confere que todos os ids são da empresa.
func (s *Service) montarPlano(ctx context.Context, tx pgx.Tx, in PreviaTransferenciaIn, travar bool) (*planoCarteira, error) {
	f := apperr.Fields{}
	if err := tiposCarteira.Conferir(ctx, tx, f, "para_vendedor_id", "funcionarios", "Vendedor inválido.", in.ParaVendedorID); err != nil {
		return nil, err
	}
	if in.DeVendedorID != nil {
		if err := tiposCarteira.Conferir(ctx, tx, f, "de_vendedor_id", "funcionarios", "Vendedor inválido.", *in.DeVendedorID); err != nil {
			return nil, err
		}
		if *in.DeVendedorID == in.ParaVendedorID {
			f.Add("para_vendedor_id", "O vendedor de destino precisa ser diferente do de origem.")
		}
	}
	if err := tiposCarteira.Conferir(ctx, tx, f, "cliente_ids", "clientes", "Cliente inválido ou excluído.", in.ClienteIDs...); err != nil {
		return nil, err
	}
	if err := f.Err(); err != nil {
		return nil, err
	}
	if err := confereFuncionariosAtivos(ctx, tx, "para_vendedor_id", in.ParaVendedorID); err != nil {
		return nil, err
	}
	var regiao *RegiaoCarteira
	var regioes []RegiaoCarteira
	limite := maxCarteiraLote + 1
	if in.RegiaoID != nil {
		todas, err := regioesTx(ctx, tx)
		if err != nil {
			return nil, err
		}
		for i := range todas {
			if todas[i].ID == *in.RegiaoID {
				regiao = &todas[i]
			}
		}
		if regiao == nil {
			return nil, apperr.NotFound("Região")
		}
		ativa := true
		regiao.Ativa = &ativa // filtrar por uma região desligada ainda vale: ela só deixou de receber cliente novo
		for _, r := range todas {
			if r.ID != regiao.ID {
				regioes = append(regioes, r)
			}
		}
		regioes = append(regioes, *regiao)
		limite = 200000 // o corte por região é feito aqui, depois da consulta
	}
	ids := in.ClienteIDs
	if ids == nil {
		ids = []uuid.UUID{}
	}
	semDono := in.DeVendedorID == nil && len(ids) == 0
	q := sqlAlvoCarteira
	if travar {
		q += travaAlvoCarteira
	}
	rows, err := tx.Query(ctx, q, in.DeVendedorID, semDono, ids, busca.Norm(in.Cidade), busca.Norm(in.Bairro), strings.ToUpper(strings.TrimSpace(in.UF)), in.ParaVendedorID, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plano := &planoCarteira{porVendedor: map[uuid.UUID]int{}}
	for rows.Next() {
		var id, de uuid.UUID
		var nome string
		var e endereco.Endereco
		if err := rows.Scan(&id, &nome, &de, &e.CEP, &e.Bairro, &e.Cidade, &e.UF); err != nil {
			return nil, err
		}
		if regiao != nil {
			if r := CasarRegiao(regioes, e); r == nil || r.ID != regiao.ID {
				continue
			}
		}
		plano.ids, plano.de, plano.nomes = append(plano.ids, id), append(plano.de, de), append(plano.nomes, nome)
		plano.porVendedor[de]++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(plano.ids) > maxCarteiraLote {
		return nil, apperr.InvalidMsg("Mais de 5000 clientes entram neste filtro. Escolha uma região, cidade ou bairro para dividir a transferência em partes.")
	}
	return plano, nil
}

// oportunidadesDoPlano acha (e, com aplicar, passa para o novo vendedor) as oportunidades ABERTAS dos clientes que hoje são do vendedor
// que cede. Oportunidade ganha, perdida ou de outro vendedor fica onde está. Devolve os ids movidos e a conta por cliente.
func oportunidadesDoPlano(ctx context.Context, tx pgx.Tx, plano *planoCarteira, para uuid.UUID, aplicar bool) (map[uuid.UUID]int, int, error) {
	const onde = ` e.id = o.etapa_id AND e.tipo = 'aberta' AND o.deleted_at IS NULL AND o.pessoa_id = m.pessoa_id
		AND m.de_id <> '00000000-0000-0000-0000-000000000000'::uuid AND o.vendedor_id = m.de_id`
	var rows pgx.Rows
	var err error
	if aplicar {
		rows, err = tx.Query(ctx, `UPDATE crm_oportunidades o SET vendedor_id = $3, updated_at = now() FROM crm_oport_etapas e, unnest($1::uuid[], $2::uuid[]) AS m(pessoa_id, de_id)
			WHERE`+onde+` RETURNING o.id, o.pessoa_id, m.de_id`, plano.ids, plano.de, para)
	} else {
		rows, err = tx.Query(ctx, `SELECT o.id, o.pessoa_id, m.de_id FROM crm_oportunidades o, crm_oport_etapas e, unnest($1::uuid[], $2::uuid[]) AS m(pessoa_id, de_id)
			WHERE`+onde, plano.ids, plano.de)
	}
	if err != nil {
		return nil, 0, err
	}
	type movida struct{ id, pessoa, de uuid.UUID }
	var movidas []movida
	for rows.Next() {
		var m movida
		if err := rows.Scan(&m.id, &m.pessoa, &m.de); err != nil {
			rows.Close()
			return nil, 0, err
		}
		movidas = append(movidas, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	porPessoa := map[uuid.UUID]int{}
	for _, m := range movidas {
		porPessoa[m.pessoa]++
		if aplicar {
			if err := audit.Log(ctx, tx, "crm_oportunidades", m.id, "transferir_carteira", map[string]any{"de": m.de, "para": para}); err != nil {
				return nil, 0, err
			}
		}
	}
	return porPessoa, len(movidas), nil
}

// metaDoPlano acha (e, com aplicar, passa) a parte da meta de valor do mês de cada vendedor que cede: o valor da meta vezes a fração
// da carteira que sai. Só a meta de valor (metas_venda) anda; positivação e mix (metas_campo) são percentuais e metas por quantidade.
func metaDoPlano(ctx context.Context, tx pgx.Tx, plano *planoCarteira, para uuid.UUID, aplicar bool) (decimal.Decimal, error) {
	total := decimal.Zero
	hoje := br.Hoje()
	// Ordem fixa (ROB-78): quem cede primeiro é sempre o mesmo, e as metas são travadas na mesma ordem em toda chamada.
	for _, de := range slices.SortedFunc(maps.Keys(plano.porVendedor), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) {
		saem := plano.porVendedor[de]
		if de == semVendedor {
			continue
		}
		q := `SELECT id, loja_id, valor::text FROM metas_venda WHERE vendedor_id = $1 AND mes = date_trunc('month', $2::date)::date ORDER BY loja_id`
		if aplicar {
			q += ` FOR UPDATE`
		}
		rows, err := tx.Query(ctx, q, de, hoje)
		if err != nil {
			return decimal.Zero, err
		}
		type meta struct {
			id, loja uuid.UUID
			valor    decimal.Decimal
		}
		var metas []meta
		for rows.Next() {
			var m meta
			var v string
			if err := rows.Scan(&m.id, &m.loja, &v); err != nil {
				rows.Close()
				return decimal.Zero, err
			}
			if m.valor, err = decimal.NewFromString(v); err != nil {
				rows.Close()
				return decimal.Zero, err
			}
			metas = append(metas, m)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return decimal.Zero, err
		}
		if len(metas) == 0 {
			continue
		}
		// o tamanho da carteira é contado DEPOIS de travar a meta: uma transferência do mesmo vendedor que ainda não terminou faz esta esperar,
		// e a conta vê a carteira e a meta já reduzidas por ela (duas transferências ao mesmo tempo não passam mais meta do que existe)
		var carteira int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pessoas WHERE papel = 'cliente' AND vendedor_id = $1 AND deleted_at IS NULL`, de).Scan(&carteira); err != nil {
			return decimal.Zero, err
		}
		if carteira == 0 {
			continue
		}
		if saem > carteira {
			saem = carteira
		}
		for _, m := range metas {
			mov := m.valor.Mul(decimal.NewFromInt(int64(saem))).DivRound(decimal.NewFromInt(int64(carteira)), 2)
			if !mov.IsPositive() {
				continue
			}
			total = total.Add(mov)
			if !aplicar {
				continue
			}
			if resto := m.valor.Sub(mov); resto.IsPositive() {
				_, err = tx.Exec(ctx, `UPDATE metas_venda SET valor = $2, updated_at = now() WHERE id = $1`, m.id, resto.StringFixed(2))
			} else {
				_, err = tx.Exec(ctx, `DELETE FROM metas_venda WHERE id = $1`, m.id)
			}
			if err != nil {
				return decimal.Zero, err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO metas_venda (id, tenant_id, loja_id, vendedor_id, mes, valor) VALUES (gen_random_uuid(), app_tenant(), $1, $2, date_trunc('month', $3::date)::date, $4)
				ON CONFLICT (tenant_id, loja_id, mes, vendedor_id) WHERE vendedor_id IS NOT NULL DO UPDATE SET valor = metas_venda.valor + EXCLUDED.valor, updated_at = now()`,
				m.loja, para, hoje, mov.StringFixed(2)); err != nil {
				return decimal.Zero, err
			}
		}
	}
	return total, nil
}

// PreviaTransferencia mostra o que «Transferir carteira» faria com o mesmo pedido, sem gravar nada.
func (s *Service) PreviaTransferencia(ctx context.Context, in PreviaTransferenciaIn) (PreviaTransferencia, error) {
	if err := perms.Require(ctx, PermCarteiraTransferir); err != nil {
		return PreviaTransferencia{}, err
	}
	out := PreviaTransferencia{Amostra: []string{}, MetaValor: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		plano, err := s.montarPlano(ctx, tx, in, false)
		if err != nil {
			return err
		}
		out.Clientes = len(plano.ids)
		out.Amostra = append(out.Amostra, plano.nomes[:min(10, len(plano.nomes))]...)
		if len(plano.ids) == 0 {
			return nil
		}
		if in.levarOportunidades() {
			if _, out.Oportunidades, err = oportunidadesDoPlano(ctx, tx, plano, in.ParaVendedorID, false); err != nil {
				return err
			}
		}
		if in.levarMeta() {
			meta, err := metaDoPlano(ctx, tx, plano, in.ParaVendedorID, false)
			if err != nil {
				return err
			}
			out.MetaValor = meta.StringFixed(2)
		}
		return nil
	})
	return out, err
}

const sqlLoteCarteira = `SELECT l.id, l.chave, l.de_vendedor_id, coalesce(d.nome,''), l.para_vendedor_id, coalesce(pv.nome,''), l.motivo, l.filtro, l.clientes, l.oportunidades,
	l.meta_valor::text, coalesce(u.nome,''), l.criada_em
	FROM carteira_lotes l LEFT JOIN funcionarios d ON d.id = l.de_vendedor_id JOIN funcionarios pv ON pv.id = l.para_vendedor_id LEFT JOIN users u ON u.id = l.criada_por`

func lerLotes(rows pgx.Rows) ([]LoteCarteira, error) {
	defer rows.Close()
	out := []LoteCarteira{}
	for rows.Next() {
		var l LoteCarteira
		if err := rows.Scan(&l.ID, &l.Chave, &l.DeVendedorID, &l.DeNome, &l.ParaVendedorID, &l.ParaNome, &l.Motivo, &l.Filtro, &l.Clientes, &l.Oportunidades, &l.MetaValor,
			&l.CriadaPor, &l.CriadaEm); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// TransferirCarteira faz a transferência, numa transação só: clientes, oportunidades abertas, meta do mês e o histórico (lote + um
// movimento por cliente). Repetir a mesma «chave» devolve o lote de antes sem mover nada.
func (s *Service) TransferirCarteira(ctx context.Context, in TransferirCarteiraIn) (LoteCarteira, error) {
	if err := perms.Require(ctx, PermCarteiraTransferir); err != nil {
		return LoteCarteira{}, err
	}
	if in.Chave == "" {
		in.Chave = uuid.NewString()
	}
	pr := authctx.Atual(ctx)
	var out LoteCarteira
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// duas chamadas com a mesma chave ao mesmo tempo esperam uma pela outra: a segunda acha o lote da primeira
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text || ':carteira:' || $1, 0))`, in.Chave); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, sqlLoteCarteira+` WHERE l.chave = $1`, in.Chave)
		if err != nil {
			return err
		}
		antigos, err := lerLotes(rows)
		if err != nil {
			return err
		}
		if len(antigos) > 0 {
			out = antigos[0]
			out.Repetido = true
			return nil
		}
		plano, err := s.montarPlano(ctx, tx, in.PreviaTransferenciaIn, true)
		if err != nil {
			return err
		}
		if len(plano.ids) == 0 {
			return apperr.InvalidMsg("Nenhum cliente corresponde a este filtro (ou já é do vendedor de destino).")
		}
		// a meta usa o tamanho da carteira ANTES da troca; por isso vem antes de mexer nos clientes
		var meta decimal.Decimal
		if in.levarMeta() {
			if meta, err = metaDoPlano(ctx, tx, plano, in.ParaVendedorID, true); err != nil {
				return err
			}
		}
		porPessoa, nOport := map[uuid.UUID]int{}, 0
		if in.levarOportunidades() {
			if porPessoa, nOport, err = oportunidadesDoPlano(ctx, tx, plano, in.ParaVendedorID, true); err != nil {
				return err
			}
		}
		para := in.ParaVendedorID
		feitos, err := trocarVendedorTx(ctx, tx, Cliente, plano.ids, &para, map[string]any{"carteira": true, "chave": in.Chave})
		if err != nil {
			return err
		}
		var criador *uuid.UUID
		if pr.UserID != uuid.Nil {
			criador = &pr.UserID
		}
		filtro, err := json.Marshal(map[string]any{"de_vendedor_id": in.DeVendedorID, "regiao_id": in.RegiaoID, "uf": in.UF, "cidade": in.Cidade, "bairro": in.Bairro,
			"clientes_escolhidos": len(in.ClienteIDs), "levar_oportunidades": in.levarOportunidades(), "levar_meta": in.levarMeta()})
		if err != nil {
			return err
		}
		lote := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO carteira_lotes (id, chave, de_vendedor_id, para_vendedor_id, motivo, filtro, clientes, oportunidades, meta_valor, criada_por)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			lote, in.Chave, in.DeVendedorID, in.ParaVendedorID, in.Motivo, filtro, len(feitos), nOport, meta.StringFixed(2), criador); err != nil {
			return err
		}
		oport := make([]int32, len(plano.ids))
		for i, id := range plano.ids {
			oport[i] = int32(porPessoa[id])
		}
		if _, err := tx.Exec(ctx, `INSERT INTO carteira_movimentos (lote_id, pessoa_id, de_vendedor_id, para_vendedor_id, motivo, oportunidades, criada_por)
			SELECT $1, u.pessoa_id, nullif(u.de_id, '00000000-0000-0000-0000-000000000000'::uuid), $2, $3, u.oport, $4
			FROM unnest($5::uuid[], $6::uuid[], $7::int[]) AS u(pessoa_id, de_id, oport)
			WHERE u.pessoa_id = ANY($8)`, lote, in.ParaVendedorID, in.Motivo, criador, plano.ids, plano.de, oport, feitos); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "carteira", lote, "transferir", map[string]any{"clientes": len(feitos), "oportunidades": nOport, "meta_valor": meta.StringFixed(2),
			"de_vendedor_id": in.DeVendedorID, "para_vendedor_id": in.ParaVendedorID, "motivo": in.Motivo}); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, sqlLoteCarteira+` WHERE l.id = $1`, lote)
		if err != nil {
			return err
		}
		lotes, err := lerLotes(rows)
		if err != nil {
			return err
		}
		out = lotes[0]
		return nil
	})
	return out, err
}

// FiltroLotes: histórico paginado das transferências, do mais recente para o mais antigo.
type FiltroLotes struct {
	Page    int
	PerPage int
}

// ListarLotes devolve o histórico de transferências de carteira.
func (s *Service) ListarLotes(ctx context.Context, f FiltroLotes) ([]LoteCarteira, int, error) {
	if err := perms.Require(ctx, PermCarteiraVer+"|"+PermCarteiraTransferir); err != nil {
		return nil, 0, err
	}
	jan := s.db.Janela(ctx, f.Page, f.PerPage, 0)
	var out []LoteCarteira
	total := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM carteira_lotes`).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, sqlLoteCarteira+` ORDER BY l.criada_em DESC, l.id`+jan.SQL())
		if err != nil {
			return err
		}
		out, err = lerLotes(rows)
		return err
	})
	return out, total, err
}

// MovimentosDoLote devolve os clientes movidos por um lote (paginado).
func (s *Service) MovimentosDoLote(ctx context.Context, lote uuid.UUID, f FiltroLotes) ([]MovimentoCarteira, int, error) {
	if err := perms.Require(ctx, PermCarteiraVer+"|"+PermCarteiraTransferir); err != nil {
		return nil, 0, err
	}
	jan := s.db.Janela(ctx, f.Page, f.PerPage, 0)
	out := []MovimentoCarteira{}
	total := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM carteira_lotes WHERE id = $1)`, lote).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			return apperr.NotFound("Lote")
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM carteira_movimentos WHERE lote_id = $1`, lote).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT m.id, m.pessoa_id, p.nome, m.de_vendedor_id, coalesce(d.nome,''), m.para_vendedor_id, coalesce(pv.nome,''), m.oportunidades, m.criada_em
			FROM carteira_movimentos m JOIN pessoas p ON p.id = m.pessoa_id LEFT JOIN funcionarios d ON d.id = m.de_vendedor_id LEFT JOIN funcionarios pv ON pv.id = m.para_vendedor_id
			WHERE m.lote_id = $1 ORDER BY p.nome, m.id`+jan.SQL(), lote)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m MovimentoCarteira
			if err := rows.Scan(&m.ID, &m.PessoaID, &m.PessoaNome, &m.DeVendedorID, &m.DeNome, &m.ParaVendedorID, &m.ParaNome, &m.Oportunidades, &m.CriadaEm); err != nil {
				return err
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	return out, total, err
}
