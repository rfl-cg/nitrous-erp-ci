package financeiro

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// FIN-08: orçamento de despesas. Valor orçado por categoria do plano de contas (conta de pagamento do último nível) e mês,
// geral (todas as lojas) ou de uma loja, com a ação ao estourar: só mostrar, avisar ou parar. O realizado vem do MESMO motor
// da DRE por competência (fatosLancamentos + repartir): rateio por conta, sem lançamento cancelado ou excluído e sem
// transferência. Sem orçamento cadastrado a categoria não tem limite e lançar continua exatamente como antes.
const (
	permOrcamentoVer     = "financeiro.orcamento.ver"
	permOrcamentoEditar  = "financeiro.orcamento.editar"
	permOrcamentoExcecao = "financeiro.orcamento.excecao"

	AcaoOrcMostrar = "mostrar"
	AcaoOrcAvisar  = "avisar"
	AcaoOrcParar   = "parar"

	CodigoOrcamentoEstourado = "orcamento_estourado"
	CodigoOrcamentoMotivo    = "orcamento_motivo_obrigatorio"
)

type OrcamentoDespesa struct {
	ID                uuid.UUID  `json:"id"`
	Ano               int        `json:"ano"`
	LojaID            *uuid.UUID `json:"loja_id" doc:"Vazio: orçamento geral, de todas as lojas"`
	LojaNome          string     `json:"loja_nome"`
	CategoriaID       uuid.UUID  `json:"categoria_id" doc:"Conta de pagamento do último nível do plano de contas"`
	CategoriaCodigo   string     `json:"categoria_codigo"`
	CategoriaNome     string     `json:"categoria_nome"`
	Acao              string     `json:"acao" enum:"mostrar,avisar,parar" doc:"O que fazer ao lançar uma conta a pagar que excede o orçado do mês: apenas exibir nos relatórios, avisar ou parar (exceto com a permissão de exceção)"`
	Observacao        string     `json:"observacao"`
	MesesCentavos     []int64    `json:"meses_centavos" doc:"Orçado de janeiro a dezembro, em centavos"`
	RealizadoCentavos []int64    `json:"realizado_centavos" readOnly:"true" doc:"Realizado de janeiro a dezembro, em centavos: contas a pagar pela competência, com o rateio por conta, sem canceladas"`
	AtualizadoEm      time.Time  `json:"atualizado_em"`
}

type OrcamentoDespesaLista struct {
	Ano   int                `json:"ano"`
	Itens []OrcamentoDespesa `json:"itens"`
}

type FiltroOrcamentoDespesa struct {
	Ano    int    `query:"ano" minimum:"2000" maximum:"2100" doc:"Padrão: o ano atual"`
	LojaID string `query:"loja_id" doc:"Vazio: todos os orçamentos do ano; 'geral' = só os de todas as lojas; ou o id de uma loja"`
}

type OrcamentoDespesaInput struct {
	edicao.Precondicao
	Ano           int        `json:"ano" minimum:"2000" maximum:"2100" doc:"Ano do orçamento"`
	LojaID        *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Vazio: orçamento geral, de todas as lojas"`
	CategoriaID   uuid.UUID  `json:"categoria_id" doc:"Conta de pagamento do último nível do plano de contas"`
	Acao          string     `json:"acao" enum:"mostrar,avisar,parar" doc:"Ação quando o orçado é excedido. Valores: mostrar, avisar, parar"`
	Observacao    string     `json:"observacao,omitempty" required:"false" maxLength:"500" doc:"Observação livre do orçamento"`
	MesesCentavos []int64    `json:"meses_centavos" minItems:"12" maxItems:"12" doc:"Orçado de janeiro a dezembro, em centavos (0 = sem limite naquele mês)"`
}

// OrcamentoAviso é um estouro: o gasto do mês na categoria, somado ao lançamento, passa do orçado.
type OrcamentoAviso struct {
	OrcamentoID     uuid.UUID `json:"orcamento_id"`
	Acao            string    `json:"acao" enum:"avisar,parar"`
	Ano             int       `json:"ano"`
	Mes             int       `json:"mes" minimum:"1" maximum:"12"`
	LojaNome        string    `json:"loja_nome" doc:"Vazio: orçamento geral"`
	CategoriaID     uuid.UUID `json:"categoria_id"`
	CategoriaCodigo string    `json:"categoria_codigo"`
	CategoriaNome   string    `json:"categoria_nome"`
	OrcadoCentavos  int64     `json:"orcado_centavos"`
	GastoCentavos   int64     `json:"gasto_centavos" doc:"Já gasto no mês, sem este lançamento"`
	NovoCentavos    int64     `json:"novo_centavos" doc:"O que este lançamento acrescenta ao mês"`
	Mensagem        string    `json:"mensagem"`
}

type OrcamentoVerificacao struct {
	Avisos      []OrcamentoAviso `json:"avisos"`
	Bloqueia    bool             `json:"bloqueia" doc:"Algum aviso é de 'parar': só é possível salvar com a permissão de exceção e o motivo"`
	PodeExcecao bool             `json:"pode_excecao" doc:"O usuário tem a permissão de exceção"`
}

type FiltroOrcamentoVerificar struct {
	CategoriaID string `query:"categoria_id"`
	Competencia string `query:"competencia" doc:"AAAA-MM-DD ou AAAA-MM. Vazio: hoje"`
	Valor       string `query:"valor" doc:"Total do lançamento (valor + juros - desconto)"`
	LojaID      string `query:"loja_id" doc:"Padrão: a loja ativa"`
	IgnorarID   string `query:"ignorar_id" doc:"Lançamento em edição: o gasto dele não conta duas vezes"`
}

// ---------- Leitura ----------

type mesesRealizado [12]decimal.Decimal

// realizadoAno soma, por categoria e mês de competência, o que as contas a pagar do ano gastaram (motor da DRE por competência).
// loja nil = todas as lojas; excluir (se informado) deixa um lançamento de fora, para quem o está editando.
func realizadoAno(ctx context.Context, tx pgx.Tx, ano, mesIni, mesFim int, loja *uuid.UUID, excluir uuid.UUID) (map[uuid.UUID]*mesesRealizado, error) {
	// FIN-04: a conta a pagar da fatura do cartão fica de fora (a despesa são os itens da fatura, somados abaixo pelo mês de cada compra), como na DRE
	where := `l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo = 'pagar' AND l.origem <> 'transferencia' AND l.origem <> '` + origemFatura + `' AND l.competencia >= $1 AND l.competencia <= $2`
	ini, fim := time.Date(ano, time.Month(mesIni), 1, 0, 0, 0, 0, time.UTC), time.Date(ano, time.Month(mesFim)+1, 0, 0, 0, 0, 0, time.UTC)
	c := db.NovasCondicoes().ComArgs(ini, fim) // só a janela de meses pedida
	if loja != nil {
		where += " AND l.loja_id = " + c.Param(*loja)
	}
	if excluir != uuid.Nil {
		where += " AND l.id <> " + c.Param(excluir)
	}
	fatos, err := fatosLancamentos(ctx, tx, `l.competencia`, `l.valor + l.juros - l.desconto`, where, c.Args)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]*mesesRealizado{}
	for _, ft := range fatos {
		mes := int(ft.data.Month()) - 1
		for i, parte := range repartir(ft.total, ft.pesos()) {
			cat := ft.linhas[i].plano
			if out[cat] == nil {
				out[cat] = &mesesRealizado{}
			}
			out[cat][mes] = out[cat][mes].Add(parte)
		}
	}
	// compras no cartão da empresa pelo mês de competência do item; o estorno abate (a conta da fatura não conta, ver acima)
	var lojas []uuid.UUID
	if loja != nil {
		lojas = []uuid.UUID{*loja}
	}
	cartao, err := fatosCartao(ctx, tx, true, ini, fim, lojas, loja != nil, "")
	if err != nil {
		return nil, err
	}
	for _, ft := range cartao {
		total := ft.total
		if ft.tipo == Receber {
			total = total.Neg()
		}
		cat := ft.linhas[0].plano
		if out[cat] == nil {
			out[cat] = &mesesRealizado{}
		}
		mes := int(ft.data.Month()) - 1
		out[cat][mes] = out[cat][mes].Add(total)
	}
	return out, nil
}

func centavos(d decimal.Decimal) int64 { return d.Mul(decimal.NewFromInt(100)).Round(0).IntPart() }

func (s *Service) ListarOrcamentoDespesas(ctx context.Context, fl FiltroOrcamentoDespesa) (OrcamentoDespesaLista, error) {
	if err := perms.Require(ctx, permOrcamentoVer); err != nil {
		return OrcamentoDespesaLista{}, err
	}
	var out OrcamentoDespesaLista
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		out, err = OrcamentosDoAno(ctx, tx, fl.Ano, fl.LojaID)
		return err
	})
	return out, err
}

// OrcamentosDoAno lê os orçamentos do ano com o realizado de cada um. Quem chama confere a permissão (a tela, o MCP e o
// relatório «Orçado × realizado» usam esta função). Quem tem acesso restrito a lojas só vê o geral e o das suas lojas.
func OrcamentosDoAno(ctx context.Context, tx pgx.Tx, ano int, lojaFiltro string) (OrcamentoDespesaLista, error) {
	if ano == 0 {
		ano = br.HojeData().Year()
	}
	out := OrcamentoDespesaLista{Ano: ano, Itens: []OrcamentoDespesa{}}
	c := db.NovasCondicoes("o.ano = $1").ComArgs(ano)
	switch lojaFiltro = strings.TrimSpace(lojaFiltro); lojaFiltro {
	case "":
	case "geral":
		c.Raw("o.loja_id IS NULL")
	default:
		id, err := uuid.Parse(lojaFiltro)
		if err != nil {
			return out, apperr.Invalid(map[string]string{"loja_id": "Use geral ou o id de uma loja."})
		}
		if err := perms.RequireLoja(ctx, tx, id); err != nil { // loja pedida sem acesso: 403 (S-04), não lista vazia
			return out, err
		}
		c.Add("o.loja_id = ?", id)
	}
	if lojas, restrito, err := perms.Restrito(ctx, tx); err != nil {
		return out, err
	} else if restrito {
		c.Add("(o.loja_id IS NULL OR o.loja_id = ANY(?))", lojas)
	}
	rows, err := tx.Query(ctx, `SELECT o.id, o.ano, o.loja_id, coalesce(l.nome, ''), o.categoria_id, p.codigo, p.nome, o.acao, o.observacao, o.updated_at
		FROM orcamentos_despesa o JOIN plano_contas p ON p.id = o.categoria_id LEFT JOIN lojas l ON l.id = o.loja_id
		WHERE `+strings.Join(c.Onde, " AND ")+` ORDER BY string_to_array(p.codigo, '.')::int[], coalesce(l.nome, '')`, c.Args...)
	if err != nil {
		return out, err
	}
	ids := []uuid.UUID{}
	for rows.Next() {
		var o OrcamentoDespesa
		if err := rows.Scan(&o.ID, &o.Ano, &o.LojaID, &o.LojaNome, &o.CategoriaID, &o.CategoriaCodigo, &o.CategoriaNome, &o.Acao, &o.Observacao, &o.AtualizadoEm); err != nil {
			rows.Close()
			return out, err
		}
		o.MesesCentavos, o.RealizadoCentavos = make([]int64, 12), make([]int64, 12)
		out.Itens = append(out.Itens, o)
		ids = append(ids, o.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(out.Itens) == 0 {
		return out, err
	}
	pos := map[uuid.UUID]int{}
	for i, o := range out.Itens {
		pos[o.ID] = i
	}
	mrows, err := tx.Query(ctx, `SELECT orcamento_id, mes, valor_centavos FROM orcamentos_despesa_meses WHERE orcamento_id = ANY($1)`, ids)
	if err != nil {
		return out, err
	}
	for mrows.Next() {
		var id uuid.UUID
		var mes int
		var v int64
		if err := mrows.Scan(&id, &mes, &v); err != nil {
			mrows.Close()
			return out, err
		}
		out.Itens[pos[id]].MesesCentavos[mes-1] = v
	}
	mrows.Close()
	if err := mrows.Err(); err != nil {
		return out, err
	}
	cache := map[uuid.UUID]map[uuid.UUID]*mesesRealizado{} // loja (Nil = todas) -> categoria -> meses
	for i, o := range out.Itens {
		k := uuid.Nil
		if o.LojaID != nil {
			k = *o.LojaID
		}
		real, ok := cache[k]
		if !ok {
			var loja *uuid.UUID
			if o.LojaID != nil {
				loja = o.LojaID
			}
			if real, err = realizadoAno(ctx, tx, ano, 1, 12, loja, uuid.Nil); err != nil {
				return out, err
			}
			cache[k] = real
		}
		if m := real[o.CategoriaID]; m != nil {
			for j := range m {
				out.Itens[i].RealizadoCentavos[j] = centavos(m[j])
			}
		}
	}
	return out, nil
}

// ---------- Gravação ----------

func (s *Service) SalvarOrcamentoDespesa(ctx context.Context, in OrcamentoDespesaInput) (OrcamentoDespesa, error) {
	if err := perms.Require(ctx, permOrcamentoEditar); err != nil {
		return OrcamentoDespesa{}, err
	}
	f := apperr.Fields{}
	if in.Ano < 2000 || in.Ano > 2100 {
		f.Add("ano", "Informe um ano entre 2000 e 2100.")
	}
	switch in.Acao {
	case AcaoOrcMostrar, AcaoOrcAvisar, AcaoOrcParar:
	default:
		f.Add("acao", "Use mostrar, avisar ou parar.")
	}
	if len(in.MesesCentavos) != 12 {
		f.Add("meses_centavos", "Informe os 12 meses.")
	}
	for _, v := range in.MesesCentavos {
		if v < 0 {
			f.Add("meses_centavos", "O orçado de um mês não pode ser negativo.")
			break
		}
	}
	in.Observacao = strings.TrimSpace(in.Observacao)
	if err := f.Err(); err != nil {
		return OrcamentoDespesa{}, err
	}
	var id uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if in.LojaID != nil {
			if err := confere(ctx, tx, f, "loja_id", "lojas", *in.LojaID); err != nil {
				return err
			}
		}
		if err := exigirEscritaDoOrcamento(ctx, tx, in.LojaID); err != nil {
			return err
		}
		if err := confere(ctx, tx, f, "categoria_id", "planos", in.CategoriaID); err != nil {
			return err
		}
		if f["categoria_id"] == "" {
			var mov string
			if err := tx.QueryRow(ctx, `SELECT movimentacao FROM plano_contas WHERE id = $1`, in.CategoriaID).Scan(&mov); err != nil {
				return err
			}
			if mov != "pagamento" {
				f.Add("categoria_id", "Escolha uma conta de pagamento (despesa).")
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		chave := fmt.Sprintf("%d:%v:%s", in.Ano, in.LojaID, in.CategoriaID)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text || ':orcdesp:' || $1::text, 0))`, chave); err != nil {
			return err
		}
		var atual time.Time
		err := tx.QueryRow(ctx, `SELECT id, updated_at FROM orcamentos_despesa WHERE ano = $1 AND loja_id IS NOT DISTINCT FROM $2 AND categoria_id = $3 FOR UPDATE`,
			in.Ano, in.LojaID, in.CategoriaID).Scan(&id, &atual)
		acao := "atualizado"
		switch {
		case err == pgx.ErrNoRows:
			if in.Versao != nil {
				return edicao.Conferir(in.Versao, time.Time{}) // o orçamento sumiu desde que a pessoa abriu a grade
			}
			id, acao = uuid.Must(uuid.NewV7()), "criado"
			if _, err := tx.Exec(ctx, `INSERT INTO orcamentos_despesa (id, tenant_id, ano, loja_id, categoria_id, acao, observacao) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
				id, in.Ano, in.LojaID, in.CategoriaID, in.Acao, in.Observacao); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if err := edicao.Conferir(in.Versao, atual); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE orcamentos_despesa SET acao = $2, observacao = $3, updated_at = clock_timestamp() WHERE id = $1`, id, in.Acao, in.Observacao); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM orcamentos_despesa_meses WHERE orcamento_id = $1`, id); err != nil {
			return err
		}
		for i, v := range in.MesesCentavos {
			if _, err := tx.Exec(ctx, `INSERT INTO orcamentos_despesa_meses (tenant_id, orcamento_id, mes, valor_centavos) VALUES (app_tenant(), $1, $2, $3)`, id, i+1, v); err != nil {
				return err
			}
		}
		var total int64
		for _, v := range in.MesesCentavos {
			total += v
		}
		return audit.Log(ctx, tx, "orcamento_despesa", id, acao, map[string]any{"ano": in.Ano, "categoria_id": in.CategoriaID, "loja_id": in.LojaID, "acao": in.Acao, "total_centavos": total})
	})
	if err != nil {
		return OrcamentoDespesa{}, err
	}
	var out OrcamentoDespesa
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := OrcamentosDoAno(ctx, tx, in.Ano, "")
		if err != nil {
			return err
		}
		for _, o := range l.Itens {
			if o.ID == id {
				out = o
				return nil
			}
		}
		return apperr.NotFound("Orçamento")
	})
	return out, err
}

func (s *Service) ExcluirOrcamentoDespesa(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, permOrcamentoEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ano int
		var loja *uuid.UUID
		if err := tx.QueryRow(ctx, `DELETE FROM orcamentos_despesa WHERE id = $1 RETURNING ano, loja_id`, id).Scan(&ano, &loja); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Orçamento")
			}
			return err
		}
		if err := exigirEscritaDoOrcamento(ctx, tx, loja); err != nil { // o erro desfaz o DELETE junto com a transação
			return err
		}
		return audit.Log(ctx, tx, "orcamento_despesa", id, "excluido", map[string]any{"ano": ano, "loja_id": loja})
	})
}

// exigirEscritaDoOrcamento confere quem grava ou exclui: o orçamento de uma loja pede acesso a ela; o geral, a todas.
func exigirEscritaDoOrcamento(ctx context.Context, tx pgx.Tx, loja *uuid.UUID) error {
	if loja != nil {
		return perms.RequireLoja(ctx, tx, *loja)
	}
	if _, restrito, err := perms.Restrito(ctx, tx); err != nil {
		return err
	} else if restrito {
		return apperr.Forbidden("O orçamento geral é só de quem acessa todas as lojas.")
	}
	return nil
}

// ---------- Conferência ao lançar ----------

// parteOrc é o quanto um lançamento acrescenta a uma categoria no mês de competência.
type parteOrc struct {
	categoria   uuid.UUID
	competencia time.Time
	valor       decimal.Decimal
}

// partesDoLancamento reparte o total do lançamento pelo rateio (ou pela conta única), como o realizado faz.
func partesDoLancamento(d dados, total decimal.Decimal) []parteOrc {
	if len(d.rateio) == 0 {
		return []parteOrc{{d.plano, d.competencia, total}}
	}
	pesos := make([]decimal.Decimal, len(d.rateio))
	for i, l := range d.rateio {
		pesos[i] = l.pct
	}
	out := make([]parteOrc, len(d.rateio))
	for i, v := range repartir(total, pesos) {
		out[i] = parteOrc{d.rateio[i].plano, d.competencia, v}
	}
	return out
}

// avaliarOrcamento devolve os estouros (orçamentos em «avisar» ou «parar») que os lançamentos causam na loja. Sem orçamento
// cadastrado para as categorias, não lê mais nada: o caminho do lançamento comum custa uma consulta.
func avaliarOrcamento(ctx context.Context, tx pgx.Tx, loja uuid.UUID, partes []parteOrc, excluir uuid.UUID, travar bool) ([]OrcamentoAviso, error) {
	type chave struct {
		ano, mes int
		cat      uuid.UUID
	}
	novo := map[chave]decimal.Decimal{}
	anos, cats := map[int]bool{}, map[uuid.UUID]bool{}
	for _, p := range partes {
		k := chave{p.competencia.Year(), int(p.competencia.Month()), p.categoria}
		novo[k] = novo[k].Add(p.valor)
		anos[k.ano], cats[p.categoria] = true, true
	}
	catIDs := make([]uuid.UUID, 0, len(cats))
	for c := range cats {
		catIDs = append(catIDs, c)
	}
	var avisos []OrcamentoAviso
	cache := map[string]map[uuid.UUID]*mesesRealizado{}
	for _, ano := range slices.Sorted(maps.Keys(anos)) { // ordem fixa: do ano mais antigo ao mais novo (ROB-79)
		rows, err := tx.Query(ctx, `SELECT o.id, o.loja_id, coalesce(l.nome, ''), o.categoria_id, p.codigo, p.nome, o.acao, m.mes, m.valor_centavos
			FROM orcamentos_despesa o JOIN orcamentos_despesa_meses m ON m.orcamento_id = o.id JOIN plano_contas p ON p.id = o.categoria_id LEFT JOIN lojas l ON l.id = o.loja_id
			WHERE o.ano = $1 AND o.categoria_id = ANY($2) AND (o.loja_id IS NULL OR o.loja_id = $3) AND o.acao <> 'mostrar' AND m.valor_centavos > 0`, ano, catIDs, loja)
		if err != nil {
			return nil, err
		}
		type linhaOrc struct {
			a    OrcamentoAviso
			loja *uuid.UUID
		}
		var linhas []linhaOrc
		for rows.Next() {
			var a OrcamentoAviso
			var lj *uuid.UUID
			if err := rows.Scan(&a.OrcamentoID, &lj, &a.LojaNome, &a.CategoriaID, &a.CategoriaCodigo, &a.CategoriaNome, &a.Acao, &a.Mes, &a.OrcadoCentavos); err != nil {
				rows.Close()
				return nil, err
			}
			a.Ano = ano
			linhas = append(linhas, linhaOrc{a, lj})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if travar { // FIN-08: dois lançamentos ao mesmo tempo na mesma categoria e mês não furam o «parar»: trava em ordem fixa antes de ler o realizado
			var chaves []string
			for _, l := range linhas {
				if _, ok := novo[chave{ano, l.a.Mes, l.a.CategoriaID}]; ok && l.a.Acao == AcaoOrcParar {
					chaves = append(chaves, fmt.Sprintf(":orcgasto:%s:%d:%d", l.a.CategoriaID, ano, l.a.Mes))
				}
			}
			sort.Strings(chaves)
			for i, k := range chaves {
				if i > 0 && chaves[i-1] == k {
					continue
				}
				if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text || $1::text, 0))`, k); err != nil {
					return nil, err
				}
			}
		}
		for _, l := range linhas {
			acrescimo, ok := novo[chave{ano, l.a.Mes, l.a.CategoriaID}]
			if !ok {
				continue
			}
			ck := fmt.Sprintf("%d:%d:%v", ano, l.a.Mes, l.loja)
			real, ok := cache[ck]
			if !ok {
				if real, err = realizadoAno(ctx, tx, ano, l.a.Mes, l.a.Mes, l.loja, excluir); err != nil {
					return nil, err
				}
				cache[ck] = real
			}
			var gasto int64
			if m := real[l.a.CategoriaID]; m != nil {
				gasto = centavos(m[l.a.Mes-1])
			}
			a := l.a
			a.GastoCentavos, a.NovoCentavos = gasto, centavos(acrescimo)
			if gasto+a.NovoCentavos <= a.OrcadoCentavos {
				continue
			}
			escopo := "todas as lojas"
			if a.LojaNome != "" {
				escopo = a.LojaNome
			}
			a.Mensagem = fmt.Sprintf("Orçamento de %s %s em %02d/%d (%s): já gasto R$ %s de R$ %s; com este lançamento chega a R$ %s.",
				a.CategoriaCodigo, a.CategoriaNome, a.Mes, a.Ano, escopo, moedaCentavos(gasto), moedaCentavos(a.OrcadoCentavos), moedaCentavos(gasto+a.NovoCentavos))
			avisos = append(avisos, a)
		}
	}
	sort.SliceStable(avisos, func(i, j int) bool { // «parar» primeiro
		return avisos[i].Acao == AcaoOrcParar && avisos[j].Acao != AcaoOrcParar
	})
	return avisos, nil
}

func moedaCentavos(c int64) string {
	return br.Moeda(decimal.New(c, -2).StringFixed(2))
}

// conferirOrcamento é a regra ao lançar ou editar uma conta a pagar. Avisar não impede nada (a tela mostra a faixa pela
// verificação). Parar impede, exceto com a permissão financeiro.orcamento.excecao e o motivo, que devolve os avisos para o
// chamador gravar na auditoria do lançamento.
func conferirOrcamento(ctx context.Context, tx pgx.Tx, loja uuid.UUID, partes []parteOrc, excluir uuid.UUID, motivo string) ([]OrcamentoAviso, error) {
	avisos, err := avaliarOrcamento(ctx, tx, loja, partes, excluir, true)
	if err != nil {
		return nil, err
	}
	var parar []OrcamentoAviso
	for _, a := range avisos {
		if a.Acao == AcaoOrcParar {
			parar = append(parar, a)
		}
	}
	if len(parar) == 0 {
		return nil, nil
	}
	if perms.Require(ctx, permOrcamentoExcecao) != nil {
		return nil, apperr.ConflictCode(CodigoOrcamentoEstourado, parar[0].Mensagem+" O orçamento está em «parar»: solicite a liberação a quem tem a permissão de exceção.")
	}
	if strings.TrimSpace(motivo) == "" {
		return nil, apperr.ConflictCode(CodigoOrcamentoMotivo, parar[0].Mensagem+" O orçamento está em «parar»: informe o motivo da exceção para salvar.")
	}
	return parar, nil
}

func registrarExcecaoOrcamento(ctx context.Context, tx pgx.Tx, lancamento uuid.UUID, avisos []OrcamentoAviso, motivo string) error {
	if len(avisos) == 0 {
		return nil
	}
	return audit.Log(ctx, tx, "lancamento", lancamento, "orcamento_excecao", map[string]any{"motivo": strings.TrimSpace(motivo), "avisos": avisos})
}

// VerificarOrcamento diz, antes de salvar, o que o lançamento faria com o orçamento da categoria (a faixa «já gasto X de Y»).
func (s *Service) VerificarOrcamento(ctx context.Context, fl FiltroOrcamentoVerificar) (OrcamentoVerificacao, error) {
	if err := perms.Require(ctx, "financeiro.pagar.criar|financeiro.pagar.editar|"+permOrcamentoVer); err != nil {
		return OrcamentoVerificacao{}, err
	}
	out := OrcamentoVerificacao{Avisos: []OrcamentoAviso{}, PodeExcecao: perms.Has(ctx, permOrcamentoExcecao)}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// a loja vem antes dos campos: loja sem acesso é 403 (S-04), qualquer que seja o resto do pedido
		loja, err := perms.LojaDoFiltro(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		f := apperr.Fields{}
		cat, err := uuid.Parse(fl.CategoriaID)
		if err != nil {
			f.Add("categoria_id", "Informe a conta do plano de contas.")
		}
		comp := br.HojeData()
		if c := strings.TrimSpace(fl.Competencia); c != "" {
			if len(c) == 7 {
				c += "-01"
			}
			if d := num.Data(f, "competencia", c, false); d != nil {
				comp = *d
			}
		}
		valor := decimal.Zero
		if strings.TrimSpace(fl.Valor) != "" {
			valor = num.Moeda(f, "valor", fl.Valor)
		}
		excluir := uuid.Nil
		if fl.IgnorarID != "" {
			if excluir, err = uuid.Parse(fl.IgnorarID); err != nil {
				f.Add("ignorar_id", "Identificador inválido.")
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		avisos, err := avaliarOrcamento(ctx, tx, loja, []parteOrc{{cat, comp, valor}}, excluir, false)
		if err != nil {
			return err
		}
		for _, a := range avisos {
			out.Bloqueia = out.Bloqueia || a.Acao == AcaoOrcParar
		}
		if avisos != nil {
			out.Avisos = avisos
		}
		return nil
	})
	return out, err
}

// partesQueCresceram devolve só as partes das categorias e meses em que o novo valor é maior que o antigo: editar a descrição
// (ou reduzir o valor) de um lançamento que já estourou o orçamento não pode ser barrado.
func partesQueCresceram(antes, novas []parteOrc) []parteOrc {
	type chave struct {
		cat uuid.UUID
		am  int
	}
	soma := func(ps []parteOrc) map[chave]decimal.Decimal {
		m := map[chave]decimal.Decimal{}
		for _, p := range ps {
			k := chave{p.categoria, anoMes(p.competencia)}
			m[k] = m[k].Add(p.valor)
		}
		return m
	}
	a, n := soma(antes), soma(novas)
	var out []parteOrc
	for _, p := range novas {
		if k := (chave{p.categoria, anoMes(p.competencia)}); n[k].GreaterThan(a[k]) {
			out = append(out, p)
		}
	}
	return out
}

// partesGravadas reconstrói como o lançamento já gravado se reparte entre as contas (rateio ou conta única).
func partesGravadas(ctx context.Context, tx pgx.Tx, id uuid.UUID, plano uuid.UUID, competencia time.Time, total decimal.Decimal) ([]parteOrc, error) {
	rows, err := tx.Query(ctx, `SELECT plano_conta_id, percentual FROM lancamento_rateios WHERE lancamento_id = $1 ORDER BY ordem`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var d dados
	d.plano, d.competencia = plano, competencia
	for rows.Next() {
		var l linhaRateio
		if err := rows.Scan(&l.plano, &l.pct); err != nil {
			return nil, err
		}
		d.rateio = append(d.rateio, l)
	}
	return partesDoLancamento(d, total), rows.Err()
}
