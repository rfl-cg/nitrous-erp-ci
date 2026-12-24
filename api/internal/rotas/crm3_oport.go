package rotas

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- Etapas do funil ----------

// gestorCRM: quem lê (ou edita) as rotas de todos. O vendedor comum só enxerga o que é dele. Sem escopo configurado vale o de sempre
// (rotas.ver ou rotas.editar); com o módulo «rotas» ativo vale o nível da empresa para a carteira do CRM (PERM-06): «loja» ou mais vê tudo,
// «proprio», «equipe» e «nada» ficam no que é do próprio funcionário (a «equipe» do funil ainda vale como «proprio»; veja PENDENCIAS.md).
// Na dúvida (erro ao ler a regra) não é gestor: falha fechada.
func gestorCRM(ctx context.Context, tx pgx.Tx) bool {
	n, ok, err := acesso.NivelEfetivo(ctx, tx, acesso.DomCarteiraCRM, acesso.OpVer)
	return err == nil && ok && n >= acesso.NivelLoja
}

// GarantirEtapas cria as quatro etapas padrão na primeira vez que a empresa usa o funil (idempotente; a consulta não muda nada depois).
func GarantirEtapas(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `INSERT INTO crm_oport_etapas (nome, tipo, ordem, cor, probabilidade)
		SELECT v.* FROM (VALUES ('Proposta','aberta',1,'info',30), ('Negociação','aberta',2,'warning',60), ('Ganho','ganha',3,'success',100), ('Perdido','perdida',4,'danger',0)) AS v(nome, tipo, ordem, cor, probabilidade)
		WHERE NOT EXISTS (SELECT 1 FROM crm_oport_etapas) ON CONFLICT DO NOTHING`)
	return err
}

const ordemEtapa = `CASE e.tipo WHEN 'aberta' THEN 0 WHEN 'ganha' THEN 1 ELSE 2 END, e.ordem, e.nome`

func (s *Service) etapasComTotais(ctx context.Context, tx pgx.Tx, vend *uuid.UUID) ([]EtapaOport, error) {
	if err := GarantirEtapas(ctx, tx); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT e.id, e.nome, e.tipo, e.ordem, e.cor, e.probabilidade, e.ativa,
			count(o.id)::int, coalesce(sum(o.valor), 0)::text, e.campos_exigidos, e.checklist
		FROM crm_oport_etapas e
		LEFT JOIN crm_oportunidades o ON o.etapa_id = e.id AND o.deleted_at IS NULL AND ($1::uuid IS NULL OR o.vendedor_id = $1)
			AND (e.tipo = 'aberta' OR coalesce(o.ganha_em, o.perdida_em) >= now() - interval '90 days')
		GROUP BY e.id ORDER BY `+ordemEtapa, vend)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EtapaOport{}
	for rows.Next() {
		var e EtapaOport
		if err := rows.Scan(&e.ID, &e.Nome, &e.Tipo, &e.Ordem, &e.Cor, &e.Probabilidade, &e.Ativa, &e.Quantidade, &e.Valor, &e.CamposExigidos, &e.Checklist); err != nil {
			return nil, err
		}
		e.garantirListas()
		out = append(out, e)
	}
	return out, rows.Err()
}

// EtapasOport lista as etapas do funil com a quantidade e o valor de cada uma.
func (s *Service) EtapasOport(ctx context.Context) ([]EtapaOport, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return nil, err
	}
	var out []EtapaOport
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var vend *uuid.UUID
		if !gestorCRM(ctx, tx) {
			own, _, e := vendedorDoPrincipal(ctx, tx)
			if e != nil {
				return e
			}
			vend = &own
		}
		out, err = s.etapasComTotais(ctx, tx, vend)
		return err
	})
	return out, err
}

func (e *EtapaOport) garantirListas() {
	if e.Checklist == nil {
		e.Checklist = []ItemExigencia{}
	}
	if e.CamposExigidos == nil {
		e.CamposExigidos = []uuid.UUID{}
	}
}

func etapaPorID(ctx context.Context, tx pgx.Tx, id uuid.UUID) (EtapaOport, error) {
	var e EtapaOport
	err := tx.QueryRow(ctx, `SELECT id, nome, tipo, ordem, cor, probabilidade, ativa, campos_exigidos, checklist FROM crm_oport_etapas WHERE id = $1`, id).Scan(&e.ID, &e.Nome, &e.Tipo, &e.Ordem, &e.Cor, &e.Probabilidade, &e.Ativa, &e.CamposExigidos, &e.Checklist)
	if err == pgx.ErrNoRows {
		return e, apperr.NotFound("Etapa")
	}
	e.garantirListas()
	return e, err
}

func (in EtapaOportInput) validar(f apperr.Fields) string {
	nome := strings.TrimSpace(in.Nome)
	if nome == "" {
		f.Add("nome", "Informe o nome da etapa.")
	}
	return nome
}

// exigencias confere os campos exigidos (precisam ser campos personalizados da oportunidade, da empresa) e limpa o checklist.
// Devolve nil quando a entrada não fala delas (não muda).
func (in EtapaOportInput) exigencias(ctx context.Context, tx pgx.Tx, f apperr.Fields) (campos []uuid.UUID, lista []ItemExigencia, err error) {
	if in.CamposExigidos != nil {
		campos = in.CamposExigidos
		if !texto.CabeLista(f, "campos_exigidos", len(campos), texto.MaxColunas, "A lista de campos exigidos") {
			return
		}
		if err = db.ConferirIds(ctx, tx, f, "campos_exigidos", camposDaOportunidade, "Escolha só campos personalizados da oportunidade.", campos...); err != nil {
			return
		}
	}
	if in.Checklist != nil {
		lista = []ItemExigencia{}
		vistos := map[string]bool{}
		for _, it := range in.Checklist {
			it.Texto = strings.TrimSpace(it.Texto)
			if len([]rune(it.Texto)) > 80 {
				f.Add("checklist", "Cada item do checklist tem até 80 caracteres.")
			} else if it.Texto != "" {
				if it.ID == "" || vistos[it.ID] {
					it.ID = uuid.NewString()
				}
				vistos[it.ID] = true
				lista = append(lista, it)
			}
		}
	}
	return
}

var camposDaOportunidade = db.RegistrarEntidade("campos_oportunidade", "campos_extras", "entidade = 'oportunidade'")

// CriarEtapaOport cria uma etapa aberta do funil (só rotas.editar).
func (s *Service) CriarEtapaOport(ctx context.Context, in EtapaOportInput) (EtapaOport, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return EtapaOport{}, err
	}
	f := apperr.Fields{}
	nome := in.validar(f)
	if err := f.Err(); err != nil {
		return EtapaOport{}, err
	}
	var out EtapaOport
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := GarantirEtapas(ctx, tx); err != nil {
			return err
		}
		cor, prob := "info", 50
		if in.Cor != "" {
			cor = in.Cor
		}
		if in.Probabilidade != nil {
			prob = *in.Probabilidade
		}
		var id uuid.UUID
		ordem := 0
		if in.Ordem != nil {
			ordem = *in.Ordem
		} else if err := tx.QueryRow(ctx, `SELECT coalesce(max(ordem), 0) + 1 FROM crm_oport_etapas WHERE tipo = 'aberta'`).Scan(&ordem); err != nil {
			return err
		}
		campos, lista, err := in.exigencias(ctx, tx, f)
		if err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if campos == nil {
			campos = []uuid.UUID{}
		}
		if lista == nil {
			lista = []ItemExigencia{}
		}
		err = tx.QueryRow(ctx, `INSERT INTO crm_oport_etapas (nome, tipo, ordem, cor, probabilidade, campos_exigidos, checklist) VALUES ($1, 'aberta', $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING RETURNING id`, nome, ordem, cor, prob, campos, lista).Scan(&id)
		if err == pgx.ErrNoRows {
			return apperr.Invalid(map[string]string{"nome": "Já existe uma etapa com este nome."})
		}
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "crm_oport_etapas", id, "criar", map[string]any{"nome": nome}); err != nil {
			return err
		}
		out, err = etapaPorID(ctx, tx, id)
		return err
	})
	return out, err
}

// SalvarEtapaOport muda nome, cor, probabilidade, posição ou situação de uma etapa. «ganha» e «perdida» podem ser renomeadas e recoloridas,
// mas nunca desativadas.
func (s *Service) SalvarEtapaOport(ctx context.Context, id uuid.UUID, in EtapaOportInput) (EtapaOport, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return EtapaOport{}, err
	}
	f := apperr.Fields{}
	nome := in.validar(f)
	if err := f.Err(); err != nil {
		return EtapaOport{}, err
	}
	var out EtapaOport
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := etapaPorID(ctx, tx, id)
		if err != nil {
			return err
		}
		if in.Ativa != nil && !*in.Ativa && atual.Tipo != "aberta" {
			return apperr.InvalidMsg("As etapas «ganha» e «perdida» não podem ser desativadas.")
		}
		if in.Ativa != nil && !*in.Ativa {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM crm_oportunidades WHERE etapa_id = $1 AND deleted_at IS NULL`, id).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return apperr.InvalidMsg("A etapa ainda tem oportunidades. Mova-as antes de desativar.")
			}
		}
		cor, prob, ordem, ativa := atual.Cor, atual.Probabilidade, atual.Ordem, atual.Ativa
		if in.Cor != "" {
			cor = in.Cor
		}
		if in.Probabilidade != nil {
			prob = *in.Probabilidade
		}
		if in.Ordem != nil {
			ordem = *in.Ordem
		}
		if in.Ativa != nil {
			ativa = *in.Ativa
		}
		campos, lista, err := in.exigencias(ctx, tx, f)
		if err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if campos == nil {
			campos = atual.CamposExigidos
		}
		if lista == nil {
			lista = atual.Checklist
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_oport_etapas SET nome = $2, cor = $3, probabilidade = $4, ordem = $5, ativa = $6, campos_exigidos = $7, checklist = $8 WHERE id = $1`, id, nome, cor, prob, ordem, ativa, campos, lista); err != nil {
			return db.UnicaEmCampo(err, "nome", "Já existe uma etapa com este nome.", "crm_oport_etapas_tenant_id_nome_key")
		}
		if err := audit.Log(ctx, tx, "crm_oport_etapas", id, "editar", map[string]any{"nome": nome, "ativa": ativa}); err != nil {
			return err
		}
		out, err = etapaPorID(ctx, tx, id)
		return err
	})
	return out, err
}

// ApagarEtapaOport apaga uma etapa aberta sem oportunidades.
func (s *Service) ApagarEtapaOport(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := etapaPorID(ctx, tx, id)
		if err != nil {
			return err
		}
		if e.Tipo != "aberta" {
			return apperr.InvalidMsg("As etapas «ganha» e «perdida» não podem ser apagadas.")
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM crm_oportunidades WHERE etapa_id = $1) + (SELECT count(*) FROM crm_oport_historico WHERE etapa_id = $1)`, id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return apperr.InvalidMsg("A etapa ainda tem oportunidades. Mova-as antes de apagar (ou desative a etapa).")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM crm_oport_etapas WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "crm_oport_etapas", id, "apagar", map[string]any{"nome": e.Nome})
	})
}

// ---------- Oportunidades ----------

const oportCols = `o.id, o.titulo, o.pessoa_id, p.nome, coalesce(en.cidade, ''), o.vendedor_id, f.nome, o.etapa_id, e.nome, e.tipo, o.valor::text,
	coalesce(o.probabilidade, e.probabilidade)::int, o.previsao::text, o.proxima_acao, o.proxima_acao_em::text,
	coalesce(e.tipo = 'aberta' AND coalesce(o.proxima_acao_em, o.previsao) < (now() AT TIME ZONE 'America/Sao_Paulo')::date, false),
	o.observacoes, o.motivo_perda_id, coalesce(m.nome, ''), o.perda_obs, o.retomar_em::text, o.pedido_id, coalesce(pd.numero_venda, pd.numero_orcamento),
	o.ganha_em, o.perdida_em, o.created_at, o.updated_at, o.campos_extras`

var oportFrom = ` FROM crm_oportunidades o
	JOIN pessoas p ON p.id = o.pessoa_id JOIN funcionarios f ON f.id = o.vendedor_id JOIN crm_oport_etapas e ON e.id = o.etapa_id
	LEFT JOIN motivos_perda m ON m.id = o.motivo_perda_id LEFT JOIN pedidos pd ON pd.id = o.pedido_id
	` + endereco.Lateral("en", "p.id", endereco.Cidade)

// scanOport lê as colunas de oportCols; «extra» recebe colunas a mais pedidas depois delas (ex.: o total da lista).
func scanOport(r pgx.Row, extra ...any) (Oportunidade, error) {
	var o Oportunidade
	err := r.Scan(append([]any{&o.ID, &o.Titulo, &o.ClienteID, &o.Cliente, &o.Cidade, &o.VendedorID, &o.Vendedor, &o.EtapaID, &o.Etapa, &o.EtapaTipo, &o.Valor,
		&o.Probabilidade, &o.Previsao, &o.ProximaAcao, &o.ProximaAcaoEm, &o.ProximaVencida,
		&o.Observacoes, &o.MotivoPerdaID, &o.MotivoPerda, &o.PerdaObs, &o.RetomarEm, &o.PedidoID, &o.PedidoNumero,
		&o.GanhaEm, &o.PerdidaEm, &o.CriadaEm, &o.AtualizadaEm, &o.CamposExtras}, extra...)...)
	if o.CamposExtras == nil {
		o.CamposExtras = map[string]any{}
	}
	return o, err
}

// oportDoVendedor devolve a oportunidade se quem pede pode vê-la (o vendedor comum só enxerga as próprias).
func oportPorID(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Oportunidade, error) {
	o, err := scanOport(tx.QueryRow(ctx, `SELECT `+oportCols+oportFrom+` WHERE o.id = $1 AND o.deleted_at IS NULL`, id))
	if err == pgx.ErrNoRows {
		return o, apperr.NotFound("Oportunidade")
	}
	if err != nil {
		return o, err
	}
	if !gestorCRM(ctx, tx) {
		own, _, err := vendedorDoPrincipal(ctx, tx)
		if err != nil {
			return o, err
		}
		if o.VendedorID != own {
			return o, apperr.NotFound("Oportunidade")
		}
	}
	return o, nil
}

// podeMexer: o dono da oportunidade (rotas.visitar) ou quem tem rotas.editar.
func podeMexer(ctx context.Context, tx pgx.Tx, o Oportunidade) error {
	if perms.Has(ctx, PermEditar) {
		return nil
	}
	if perms.Has(ctx, PermVisitar) {
		if own, _, err := vendedorDoPrincipal(ctx, tx); err == nil && own == o.VendedorID {
			return nil
		}
	}
	return apperr.Forbidden("Só o vendedor da oportunidade (ou quem edita as rotas) pode mudá-la.")
}

func (s *Service) ListarOportunidades(ctx context.Context, fl FiltroOportunidades) (PaginaOportunidades, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return PaginaOportunidades{}, err
	}
	f := apperr.Fields{}
	uid := func(campo, v string) *uuid.UUID {
		if v == "" {
			return nil
		}
		id, err := uuid.Parse(v)
		if err != nil {
			f.Add(campo, "Identificador inválido.")
			return nil
		}
		return &id
	}
	vend, cli, etapa := uid("vendedor_id", fl.VendedorID), uid("cliente_id", fl.ClienteID), uid("etapa_id", fl.EtapaID)
	db.OpcaoFiltro(f, "situacao", fl.Situacao, "abertas", "fechadas", "todas")
	if err := f.Err(); err != nil {
		return PaginaOportunidades{}, err
	}
	jan := db.NovaJanela(fl.Page, fl.PerPage, 100, 200)
	out := PaginaOportunidades{Items: []Oportunidade{}, Page: jan.Page, PerPage: jan.Per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := GarantirEtapas(ctx, tx); err != nil {
			return err
		}
		if !gestorCRM(ctx, tx) {
			own, _, err := vendedorDoPrincipal(ctx, tx)
			if err != nil {
				return err
			}
			vend = &own
		}
		docExtras, err := cadastros.FiltroExtras(ctx, tx, "oportunidade", fl.Campo)
		if err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(6)
		rows, err := tx.Query(ctx, `SELECT `+oportCols+`, count(*) OVER ()`+oportFrom+`
			WHERE o.deleted_at IS NULL AND ($1::uuid IS NULL OR o.vendedor_id = $1) AND ($2::uuid IS NULL OR o.pessoa_id = $2) AND ($3::uuid IS NULL OR o.etapa_id = $3)
			  AND ($4 = '' OR lower(o.titulo) LIKE $4 OR lower(p.nome) LIKE $4) AND ($8::jsonb IS NULL OR o.campos_extras @> $8::jsonb)
			  AND (CASE $5 WHEN 'abertas' THEN e.tipo = 'aberta' WHEN 'fechadas' THEN e.tipo <> 'aberta' AND coalesce(o.ganha_em, o.perdida_em) >= now() - interval '90 days'
			       ELSE (e.tipo = 'aberta' OR coalesce(o.ganha_em, o.perdida_em) >= now() - interval '90 days') END)
			ORDER BY `+ordemEtapa+`, coalesce(o.proxima_acao_em, o.previsao) NULLS LAST, o.created_at DESC, o.id`+limite,
			append([]any{vend, cli, etapa, like(fl.Q), fl.Situacao}, append(argsJ, docExtras)...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			o, err := scanOport(rows, &out.Total)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, o)
		}
		return rows.Err()
	})
	return out, err
}

func like(q string) string {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return ""
	}
	return db.Contem(q)
}

func (s *Service) VerOportunidade(ctx context.Context, id uuid.UUID) (Oportunidade, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return Oportunidade{}, err
	}
	var out Oportunidade
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		out, err = oportPorID(ctx, tx, id)
		return err
	})
	return out, err
}

// ResumoOportunidades: os números do alto da tela (em aberto, ganho no mês, taxa de ganho) e o total de cada etapa.
func (s *Service) ResumoOportunidades(ctx context.Context, vendedor string) (ResumoOportunidades, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return ResumoOportunidades{}, err
	}
	var vend *uuid.UUID
	if vendedor != "" {
		id, err := uuid.Parse(vendedor)
		if err != nil {
			return ResumoOportunidades{}, apperr.Invalid(map[string]string{"vendedor_id": "Identificador inválido."})
		}
		vend = &id
	}
	out := ResumoOportunidades{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if !gestorCRM(ctx, tx) {
			own, _, e := vendedorDoPrincipal(ctx, tx)
			if e != nil {
				return e
			}
			vend = &own
		}
		if out.Etapas, err = s.etapasComTotais(ctx, tx, vend); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT
				count(*) FILTER (WHERE e.tipo = 'aberta')::int,
				coalesce(sum(o.valor) FILTER (WHERE e.tipo = 'aberta'), 0)::text,
				coalesce(sum(o.valor * coalesce(o.probabilidade, e.probabilidade) / 100) FILTER (WHERE e.tipo = 'aberta'), 0)::numeric(14,2)::text,
				count(*) FILTER (WHERE e.tipo = 'ganha' AND date_trunc('month', o.ganha_em AT TIME ZONE 'America/Sao_Paulo') = date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo'))::int,
				coalesce(sum(o.valor) FILTER (WHERE e.tipo = 'ganha' AND date_trunc('month', o.ganha_em AT TIME ZONE 'America/Sao_Paulo') = date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo')), 0)::text,
				count(*) FILTER (WHERE e.tipo = 'ganha' AND o.ganha_em >= now() - interval '90 days')::int,
				count(*) FILTER (WHERE e.tipo = 'perdida' AND o.perdida_em >= now() - interval '90 days')::int,
				count(*) FILTER (WHERE e.tipo = 'aberta' AND coalesce(o.proxima_acao_em, o.previsao) < (now() AT TIME ZONE 'America/Sao_Paulo')::date)::int
			FROM crm_oportunidades o JOIN crm_oport_etapas e ON e.id = o.etapa_id WHERE o.deleted_at IS NULL AND ($1::uuid IS NULL OR o.vendedor_id = $1)`, vend).
			Scan(&out.EmAbertoQtd, &out.EmAberto, &out.Ponderado, &out.GanhoMesQtd, &out.GanhoMes, &out.Ganhas, &out.Perdidas, &out.ProximaVencida)
	})
	if out.Ganhas+out.Perdidas > 0 {
		out.TaxaGanhoPct = pct(out.Ganhas, out.Ganhas+out.Perdidas)
	}
	return out, err
}

// vendedorDaOportunidade resolve o vendedor de uma oportunidade nova.
func vendedorDaOportunidade(ctx context.Context, tx pgx.Tx, informado *uuid.UUID, cliente uuid.UUID) (uuid.UUID, error) {
	if informado != nil {
		id, _, err := alvoVendedor(ctx, tx, *informado, true)
		return id, err
	}
	if perms.Has(ctx, PermVisitar) {
		if id, _, err := vendedorDoPrincipal(ctx, tx); err == nil {
			return id, nil
		}
	}
	var vid *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT vendedor_id FROM pessoas WHERE id = $1`, cliente).Scan(&vid); err != nil {
		return uuid.Nil, err
	}
	if vid == nil {
		return uuid.Nil, apperr.Invalid(map[string]string{"vendedor_id": "O cliente não tem vendedor na carteira. Informe o vendedor da oportunidade."})
	}
	if !perms.Has(ctx, PermEditar) {
		return uuid.Nil, apperr.Forbidden("Criar oportunidade para o vendedor do cliente exige editar as rotas.")
	}
	return *vid, nil
}

func (in OportunidadeInput) valores(f apperr.Fields) (valor decimal.Decimal, prev, prox *time.Time, titulo string) {
	titulo = strings.TrimSpace(in.Titulo)
	if titulo == "" {
		f.Add("titulo", "Informe o título da oportunidade.")
	}
	valor = num.Moeda(f, "valor", in.Valor)
	if valor.IsNegative() {
		f.Add("valor", "O valor não pode ser negativo.")
	}
	if in.Previsao != nil {
		prev = num.Data(f, "previsao", *in.Previsao, false)
	}
	if in.ProximaAcaoEm != nil {
		prox = num.Data(f, "proxima_acao_em", *in.ProximaAcaoEm, false)
	}
	return
}

func (s *Service) CriarOportunidade(ctx context.Context, in OportunidadeInput) (Oportunidade, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil {
		return Oportunidade{}, err
	}
	f := apperr.Fields{}
	valor, prev, prox, titulo := in.valores(f)
	if err := f.Err(); err != nil {
		return Oportunidade{}, err
	}
	var out Oportunidade
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := clienteDoVendedor(ctx, tx, in.ClienteID, false); err != nil {
			return err
		}
		if err := confere(ctx, tx, f, "cliente_id", "clientes", in.ClienteID); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		vend, err := vendedorDaOportunidade(ctx, tx, in.VendedorID, in.ClienteID)
		if err != nil {
			return err
		}
		if err := GarantirEtapas(ctx, tx); err != nil {
			return err
		}
		var etapa uuid.UUID
		var etapaObj EtapaOport
		if in.EtapaID != nil {
			e, err := etapaPorID(ctx, tx, *in.EtapaID)
			if err != nil {
				return err
			}
			if e.Tipo != "aberta" || !e.Ativa {
				return apperr.Invalid(map[string]string{"etapa_id": "Escolha uma etapa aberta e ativa."})
			}
			etapa, etapaObj = e.ID, e
		} else if err := tx.QueryRow(ctx, `SELECT id FROM crm_oport_etapas e WHERE e.tipo = 'aberta' AND e.ativa ORDER BY e.ordem, e.nome LIMIT 1`).Scan(&etapa); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.InvalidMsg("O funil não tem etapa aberta ativa. Peça ao supervisor para ativar uma.")
			}
			return err
		}
		if etapaObj.ID == uuid.Nil { // etapa padrão (a primeira): também pode ser exigente
			if etapaObj, err = etapaPorID(ctx, tx, etapa); err != nil {
				return err
			}
		}
		extras := in.CamposExtras
		if extras == nil {
			extras = map[string]any{}
		}
		// ao abrir, «obrigatório» vale para todos os campos; a etapa exigente confere os dela e o checklist
		if err := cadastros.ValidarExtras(ctx, tx, "oportunidade", extras, nil, f); err != nil {
			return err
		}
		if err := exigenciasDaEtapa(ctx, tx, etapaObj, extras, in.Checklist, f); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO crm_oportunidades (titulo, pessoa_id, vendedor_id, etapa_id, valor, probabilidade, previsao, proxima_acao, proxima_acao_em, observacoes, created_by, campos_extras)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id`,
			titulo, in.ClienteID, vend, etapa, valor, in.Probabilidade, prev, strings.TrimSpace(in.ProximaAcao), prox, strings.TrimSpace(in.Observacoes), num.UUIDOuNil(authctx.Atual(ctx).AtorID()), extras).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO crm_oport_historico (oportunidade_id, etapa_id) VALUES ($1, $2)`, id, etapa); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "crm_oportunidades", id, "criar", map[string]any{"titulo": titulo, "cliente_id": in.ClienteID, "valor": num.S2(valor)}); err != nil {
			return err
		}
		if err := registrarCumprimento(ctx, tx, id, etapaObj, extras, in.Checklist); err != nil {
			return err
		}
		out, err = oportPorID(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) SalvarOportunidade(ctx context.Context, id uuid.UUID, in OportunidadeInput) (Oportunidade, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil {
		return Oportunidade{}, err
	}
	f := apperr.Fields{}
	valor, prev, prox, titulo := in.valores(f)
	if err := f.Err(); err != nil {
		return Oportunidade{}, err
	}
	var out Oportunidade
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		o, err := oportPorID(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := podeMexer(ctx, tx, o); err != nil {
			return err
		}
		if o.EtapaTipo != "aberta" {
			return apperr.InvalidMsg("A oportunidade já foi fechada. Reabra-a movendo para uma etapa aberta.")
		}
		if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Oportunidade", `SELECT updated_at FROM crm_oportunidades WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		extras := o.CamposExtras
		if in.CamposExtras != nil {
			extras = in.CamposExtras
		}
		// formato de tudo; «obrigatório» só no campo tocado (oportunidade antiga continua editável quando um campo passa a ser obrigatório)
		tocado := func(k string) bool { _, ok := in.CamposExtras[k]; return ok }
		if err := cadastros.ValidarExtrasSe(ctx, tx, "oportunidade", extras, o.CamposExtras, f, tocado); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_oportunidades SET titulo = $2, valor = $3, probabilidade = $4, previsao = $5, proxima_acao = $6, proxima_acao_em = $7, observacoes = $8, campos_extras = $9, updated_at = now() WHERE id = $1`,
			id, titulo, valor, in.Probabilidade, prev, strings.TrimSpace(in.ProximaAcao), prox, strings.TrimSpace(in.Observacoes), extras); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "crm_oportunidades", id, "editar", map[string]any{"titulo": titulo, "valor": num.S2(valor)}); err != nil {
			return err
		}
		out, err = oportPorID(ctx, tx, id)
		return err
	})
	return out, err
}

// AlterarOportunidade grava por cima da oportunidade como ela está: `muda` recebe o registro atual e devolve o que gravar (para quem
// manda só o que mudou, como o agente). A permissão de gravar é conferida antes de ler. Se o registro mudar entre a leitura e a
// gravação (ou desde a `Versao` que quem pede leu), a gravação é recusada com 409 em vez de apagar a alteração alheia.
func (s *Service) AlterarOportunidade(ctx context.Context, id uuid.UUID, muda func(Oportunidade) OportunidadeInput) (Oportunidade, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil {
		return Oportunidade{}, err
	}
	atual, err := s.VerOportunidade(ctx, id)
	if err != nil {
		return Oportunidade{}, err
	}
	in := muda(atual)
	if in.Versao == nil {
		in.Versao = &atual.AtualizadaEm
	}
	return s.SalvarOportunidade(ctx, id, in)
}

// MoverOportunidade muda de etapa. Perder pede o motivo (da lista dos orçamentos) ou a observação; ganhar aceita o pedido que nasceu dela.
func (s *Service) MoverOportunidade(ctx context.Context, id uuid.UUID, in MoverOportunidadeInput) (Oportunidade, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil {
		return Oportunidade{}, err
	}
	var out Oportunidade
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		o, err := oportPorID(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := podeMexer(ctx, tx, o); err != nil {
			return err
		}
		e, err := etapaPorID(ctx, tx, in.EtapaID)
		if err != nil {
			return err
		}
		if e.ID == o.EtapaID { // mesma etapa: nada muda (não zera ganha_em nem perdida_em)
			out = o
			return nil
		}
		if !e.Ativa {
			return apperr.Invalid(map[string]string{"etapa_id": "Esta etapa está desativada."})
		}
		f := apperr.Fields{}
		// Etapa exigente: os campos exigidos preenchidos (os que vierem junto são gravados) e o checklist confirmado.
		extras := map[string]any{}
		for k, v := range o.CamposExtras {
			extras[k] = v
		}
		for k, v := range in.CamposExtras {
			extras[k] = v
		}
		tocado := func(k string) bool { _, ok := in.CamposExtras[k]; return ok }
		if err := cadastros.ValidarExtrasSe(ctx, tx, "oportunidade", extras, o.CamposExtras, f, tocado); err != nil {
			return err
		}
		if err := exigenciasDaEtapa(ctx, tx, e, extras, in.Checklist, f); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_oportunidades SET campos_extras = $2 WHERE id = $1`, id, extras); err != nil {
			return err
		}
		switch e.Tipo {
		case "perdida":
			obs := strings.TrimSpace(in.PerdaObs)
			if in.MotivoPerdaID == nil && obs == "" {
				f.Add("motivo_perda_id", "Informe o motivo da perda.")
			}
			if in.MotivoPerdaID != nil {
				var n int
				if err := tx.QueryRow(ctx, `SELECT count(*) FROM motivos_perda WHERE id = $1`, *in.MotivoPerdaID).Scan(&n); err != nil {
					return err
				}
				if n == 0 {
					f.Add("motivo_perda_id", "Motivo de perda não encontrado.")
				}
			}
			var retomar *time.Time
			if in.RetomarEm != nil {
				retomar = num.Data(f, "retomar_em", *in.RetomarEm, false)
			}
			if err := f.Err(); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE crm_oportunidades SET etapa_id = $2, motivo_perda_id = $3, perda_obs = $4, retomar_em = $5, perdida_em = now(), ganha_em = NULL, updated_at = now() WHERE id = $1`,
				id, e.ID, in.MotivoPerdaID, obs, retomar)
		case "ganha":
			if in.PedidoID != nil {
				if err := pedidoDoCliente(ctx, tx, f, *in.PedidoID, o.ClienteID, o.VendedorID); err != nil {
					return err
				}
				if err := f.Err(); err != nil {
					return err
				}
			}
			_, err = tx.Exec(ctx, `UPDATE crm_oportunidades SET etapa_id = $2, ganha_em = now(), perdida_em = NULL, motivo_perda_id = NULL, perda_obs = '', retomar_em = NULL,
				pedido_id = coalesce($3, pedido_id), updated_at = now() WHERE id = $1`, id, e.ID, in.PedidoID)
		default:
			_, err = tx.Exec(ctx, `UPDATE crm_oportunidades SET etapa_id = $2, ganha_em = NULL, perdida_em = NULL, motivo_perda_id = NULL, perda_obs = '', retomar_em = NULL, updated_at = now() WHERE id = $1`, id, e.ID)
		}
		if err != nil {
			return err
		}
		// histórico de etapas (CRM-G09): fecha a passagem aberta e abre a da etapa nova, na mesma transação
		if _, err := tx.Exec(ctx, `UPDATE crm_oport_historico SET saiu_em = now() WHERE oportunidade_id = $1 AND saiu_em IS NULL`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO crm_oport_historico (oportunidade_id, etapa_id) VALUES ($1, $2)`, id, e.ID); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "crm_oportunidades", id, "mover", map[string]any{"de": o.Etapa, "para": e.Nome}); err != nil {
			return err
		}
		if err := registrarCumprimento(ctx, tx, id, e, extras, in.Checklist); err != nil {
			return err
		}
		out, err = oportPorID(ctx, tx, id)
		return err
	})
	return out, err
}

// exigenciasDaEtapa confere o que a etapa pede para a oportunidade entrar: campos preenchidos e itens do checklist confirmados.
// Diz o que falta com o nome do campo e do item (vale também para o MCP e para o celular).
func exigenciasDaEtapa(ctx context.Context, tx pgx.Tx, e EtapaOport, extras map[string]any, confirmados []string, f apperr.Fields) error {
	if len(e.CamposExigidos) > 0 {
		defs, err := cadastros.ExtrasDe(ctx, tx, "oportunidade")
		if err != nil {
			return err
		}
		for _, d := range defs {
			if !slices.Contains(e.CamposExigidos, d.ID) {
				continue
			}
			if v, ok := extras[d.ID.String()]; !ok || v == nil || fmt.Sprint(v) == "" {
				f.Add("campos_extras."+d.ID.String(), "Para entrar em «"+e.Nome+"», preencha «"+d.Nome+"».")
			}
		}
	}
	if len(e.Checklist) > 0 {
		feitos := map[string]bool{}
		for _, c := range confirmados {
			feitos[strings.TrimSpace(c)] = true
		}
		var faltam []string
		for _, it := range e.Checklist {
			if !feitos[it.ID] {
				faltam = append(faltam, "«"+it.Texto+"»")
			}
		}
		if len(faltam) > 0 {
			f.Add("checklist", "Para entrar em «"+e.Nome+"», confirme o checklist: "+strings.Join(faltam, ", ")+".")
		}
	}
	return nil
}

// registrarCumprimento guarda, na oportunidade e na auditoria, o que foi cumprido ao entrar numa etapa exigente: os ids do checklist
// confirmados e os valores dos campos exigidos. Etapa sem exigência não registra nada.
func registrarCumprimento(ctx context.Context, tx pgx.Tx, id uuid.UUID, e EtapaOport, extras map[string]any, confirmados []string) error {
	if len(e.CamposExigidos) == 0 && len(e.Checklist) == 0 {
		return nil
	}
	feitos := []string{}
	for _, it := range e.Checklist {
		if slices.Contains(confirmados, it.ID) {
			feitos = append(feitos, it.ID)
		}
	}
	campos := map[string]any{}
	for _, c := range e.CamposExigidos {
		if v, ok := extras[c.String()]; ok {
			campos[c.String()] = v
		}
	}
	reg := map[string]any{"etapa_id": e.ID, "etapa": e.Nome, "em": time.Now().UTC().Format(time.RFC3339), "checklist": feitos, "campos": campos}
	if _, err := tx.Exec(ctx, `UPDATE crm_oportunidades SET exigencias_cumpridas = exigencias_cumpridas || $2::jsonb WHERE id = $1`, id, []map[string]any{reg}); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "crm_oportunidades", id, "exigencias", map[string]any{"etapa": e.Nome, "checklist_confirmado": feitos, "campos": campos})
}

// pedidoDoCliente confere que o pedido é do mesmo cliente e, para quem não edita as rotas, do mesmo vendedor da oportunidade
// (ninguém liga à própria oportunidade o pedido de um colega).
func pedidoDoCliente(ctx context.Context, tx pgx.Tx, f apperr.Fields, pedido, cliente, vendedor uuid.UUID) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM pedidos WHERE id = $1 AND cliente_id = $2 AND deleted_at IS NULL AND ($4::boolean OR vendedor_id = $3)`, pedido, cliente, vendedor, perms.Has(ctx, PermEditar)).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		f.Add("pedido_id", "O pedido não existe, não é deste cliente ou não é do vendedor da oportunidade.")
	}
	return nil
}

// VincularPedidoOportunidade liga à oportunidade ganha o orçamento ou a venda que nasceu dela («Gerar pedido»). O pedido é o do fluxo de
// sempre; a oportunidade só guarda a ligação.
func (s *Service) VincularPedidoOportunidade(ctx context.Context, id uuid.UUID, in VincularPedidoInput) (Oportunidade, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil {
		return Oportunidade{}, err
	}
	var out Oportunidade
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		o, err := oportPorID(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := podeMexer(ctx, tx, o); err != nil {
			return err
		}
		if o.EtapaTipo != "ganha" {
			return apperr.InvalidMsg("Só a oportunidade ganha recebe o pedido.")
		}
		f := apperr.Fields{}
		if err := pedidoDoCliente(ctx, tx, f, in.PedidoID, o.ClienteID, o.VendedorID); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_oportunidades SET pedido_id = $2, updated_at = now() WHERE id = $1`, id, in.PedidoID); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "crm_oportunidades", id, "vincular_pedido", map[string]any{"pedido_id": in.PedidoID}); err != nil {
			return err
		}
		out, err = oportPorID(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) ApagarOportunidade(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		o, err := oportPorID(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := podeMexer(ctx, tx, o); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_oportunidades SET deleted_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "crm_oportunidades", id, "apagar", map[string]any{"titulo": o.Titulo})
	})
}

// MotivosPerdaCRM devolve a lista «Motivos de perda» dos orçamentos (a mesma da empresa), para o vendedor escolher ao perder uma oportunidade
// sem precisar da permissão das opções auxiliares de Vendas.
func (s *Service) MotivosPerdaCRM(ctx context.Context) ([]IDNome, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return nil, err
	}
	out := []IDNome{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome FROM motivos_perda ORDER BY lower(nome), id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x IDNome
			if err := rows.Scan(&x.ID, &x.Nome); err != nil {
				return err
			}
			out = append(out, x)
		}
		return rows.Err()
	})
	return out, err
}

// EscopoVendedorCRM diz de quem são os números do funil: nil para quem vê o CRM de todos (rotas.ver ou rotas.editar), o
// próprio funcionário para o vendedor comum. Os relatórios e o Painel do funil usam esta mesma regra (CRM-G09).
func EscopoVendedorCRM(ctx context.Context, tx pgx.Tx) (*uuid.UUID, error) {
	if gestorCRM(ctx, tx) {
		return nil, nil
	}
	own, _, err := vendedorDoPrincipal(ctx, tx)
	if err != nil {
		return nil, err
	}
	return &own, nil
}
