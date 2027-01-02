package relatorios

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Conta da venda por item (VC-03): a mesma conta do LX-02 antes de existir o pedido, para o vendedor em campo.
//
//	sai do preço = preço × Σ% sobre o preço + (preço − custo) × Σ% sobre o agregado
//	sobra        = preço − custo − sai do preço
//	preço para a margem m = custo × (1 − Σ%agregado) ÷ (1 − Σ%preço − Σ%agregado − m)   (m = 0 é o mínimo sem prejuízo)
//
// precoParaMargem é a única definição dessa conta: a «Conta da venda» do pedido (mínimo sem prejuízo) e esta
// simulação chamam a mesma função. A comissão entra como mais uma linha de percentual sobre o preço.

var cem = decimal.NewFromInt(100)

// precoParaMargem é o preço unitário que deixa a sobra em `margem`% do preço. pp = Σ% sobre o preço (comissão incluída),
// pa = Σ% sobre o valor agregado. Sem custo, ou com percentuais que não deixam sobra possível, devolve ok=false.
func precoParaMargem(custo, pp, pa, margem decimal.Decimal) (decimal.Decimal, bool) {
	den := decimal.NewFromInt(1).Sub(pp.Div(cem)).Sub(pa.Div(cem)).Sub(margem.Div(cem))
	if !den.IsPositive() || !custo.IsPositive() {
		return decimal.Zero, false
	}
	return custo.Mul(decimal.NewFromInt(1).Sub(pa.Div(cem))).Div(den), true
}

// somaPercentuais separa o que incide sobre o preço do que incide só sobre o valor agregado.
func somaPercentuais(ps []AliquotaLoja) (pp, pa decimal.Decimal) {
	for _, a := range ps {
		p := num.DecOuZero(a.Percentual)
		if a.Base == "agregado" {
			pa = pa.Add(p)
		} else {
			pp = pp.Add(p)
		}
	}
	return pp, pa
}

type SimulacaoEntrada struct {
	ItemID         *uuid.UUID     `json:"item_id,omitempty" required:"false" doc:"Item (ou variação) cujo custo será usado. Sem item, informe o custo (calculadora)"`
	Custo          string         `json:"custo,omitempty" required:"false" doc:"Custo unitário digitado; aplica-se apenas sem item_id" jsonschema:"Custo unitário digitado; aplica-se apenas sem item_id (vírgula também é aceita; até 4 casas)"`
	Preco          string         `json:"preco,omitempty" required:"false" doc:"Preço unitário a testar. Sem ele, são retornados apenas o mínimo e o preço da margem" jsonschema:"Preço unitário a testar. Sem ele, são retornados apenas o mínimo e o preço da margem (vírgula também é aceita; no máximo 2 casas)"`
	MargemDesejada string         `json:"margem_desejada,omitempty" required:"false" doc:"% da margem que o vendedor quer; devolve o preço que a entrega"`
	LojaID         string         `json:"loja_id,omitempty" required:"false" doc:"Padrão: loja atual"`
	PerfilID       *uuid.UUID     `json:"perfil_id,omitempty" required:"false" doc:"Perfil salvo de percentuais; sem perfil e sem percentuais, valem as alíquotas da loja e a comissão"`
	Percentuais    []AliquotaLoja `json:"percentuais,omitempty" required:"false" maxItems:"6" doc:"Percentuais apenas desta simulação (não são salvos); têm prioridade sobre o perfil"`
}

type SimulacaoConta struct {
	Origem           string              `json:"origem" enum:"loja,perfil,manual" doc:"De onde vieram os percentuais"`
	PerfilNome       string              `json:"perfil_nome,omitempty" required:"false"`
	Custo            string              `json:"custo" doc:"Custo unitário usado na conta" sensivel:"custo"`
	Preco            string              `json:"preco,omitempty" required:"false"`
	Percentuais      []ContaVendaImposto `json:"percentuais" doc:"Cada percentual com o valor em reais sobre o preço testado"`
	TotalPct         string              `json:"total_pct" doc:"Σ% deduzido do preço (comissão incluída), na base do preço testado"`
	Sai              string              `json:"sai,omitempty" required:"false" doc:"Valor em R$ deduzido do preço testado"`
	SaiPct           string              `json:"sai_pct,omitempty" required:"false" doc:"% deduzido do preço testado"`
	Sobra            string              `json:"sobra,omitempty" required:"false" doc:"Preço − custo − deduções; negativa é prejuízo"`
	Margem           string              `json:"margem,omitempty" required:"false" doc:"Margem em % do preço testado" sensivel:"custo"`
	Prejuizo         bool                `json:"prejuizo"`
	MinimoSemPrej    string              `json:"minimo_sem_prejuizo,omitempty" required:"false" doc:"Menor preço unitário com margem zero"`
	MargemDesejada   string              `json:"margem_desejada,omitempty" required:"false"`
	PrecoComMargem   string              `json:"preco_com_margem,omitempty" required:"false" doc:"Preço unitário que entrega a margem desejada"`
	Selos            []string            `json:"selos" doc:"sem_custo"`
	ComissaoDaPessoa string              `json:"comissao_pct" doc:"Comissão (item ou vendedor) já somada nos percentuais, 0 se nenhuma" sensivel:"comissao"`
}

// SimularItem calcula a conta de um item a um preço, sem pedido. Mesma permissão da Conta da venda.
func (s *Service) SimularItem(ctx context.Context, in SimulacaoEntrada) (SimulacaoConta, error) {
	out := SimulacaoConta{Percentuais: []ContaVendaImposto{}, Selos: []string{}}
	if err := perms.Require(ctx, "vendas.orcamentos.ver|vendas.vendas.ver"); err != nil {
		return out, err
	}
	if err := perms.Require(ctx, PermCustos); err != nil {
		return out, err
	}
	p := authctx.Atual(ctx)
	f := apperr.Fields{}
	var preco, margem, custo decimal.Decimal
	temPreco := strings.TrimSpace(in.Preco) != ""
	if temPreco {
		preco = num.Dec(f, "preco", in.Preco)
		if !preco.IsPositive() {
			f.Add("preco", num.MsgPrecoPositivo)
		}
	}
	temMargem := strings.TrimSpace(in.MargemDesejada) != ""
	if temMargem {
		margem = num.Dec(f, "margem_desejada", in.MargemDesejada)
		if margem.IsNegative() || margem.GreaterThanOrEqual(decimal.NewFromInt(90)) {
			f.Add("margem_desejada", "Use uma margem de 0 a 90%.")
		}
	}
	if in.ItemID == nil {
		custo = num.Dec(f, "custo", in.Custo)
		if custo.IsNegative() {
			f.Add("custo", "O custo não pode ser negativo.")
		}
	}
	var manual []AliquotaLoja
	if len(in.Percentuais) > 0 {
		var err error
		if manual, _, err = validarAliquotas(in.Percentuais); err != nil {
			return out, err
		}
	}
	if err := f.Err(); err != nil {
		return out, err
	}

	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, in.LojaID)
		if err != nil {
			return err
		}
		// as duas leituras de comissao_pct do funcionário do usuário (não o id) ficam aqui: por isso não usam db.FuncionarioDoUsuario
		var comissao decimal.Decimal
		tipo := "produto"
		if in.ItemID != nil {
			err := tx.QueryRow(ctx, `SELECT i.tipo, i.custo + i.despesas_acessorias + i.outras_despesas,
				coalesce(i.comissao_pct, (SELECT fu.comissao_pct FROM funcionarios fu WHERE fu.user_id = $2 LIMIT 1), 0)
				FROM itens i WHERE i.id = $1 AND i.deleted_at IS NULL`, *in.ItemID, p.UserID).Scan(&tipo, &custo, &comissao)
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Item")
			}
			if err != nil {
				return err
			}
		} else if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT fu.comissao_pct FROM funcionarios fu WHERE fu.user_id = $1 LIMIT 1), 0)`, p.UserID).Scan(&comissao); err != nil {
			return err
		}

		var lista []AliquotaLoja
		switch {
		case manual != nil:
			out.Origem, lista = "manual", manual
		case in.PerfilID != nil:
			var nome string
			var raw []byte
			err := tx.QueryRow(ctx, `SELECT nome, itens FROM campo_perfis_percentuais WHERE id = $1 AND user_id = $2`, *in.PerfilID, p.UserID).Scan(&nome, &raw)
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Perfil de percentuais")
			}
			if err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &lista); err != nil {
				return err
			}
			out.Origem, out.PerfilNome = "perfil", nome
		default:
			if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
			if lista, err = lerAliquotas(ctx, tx, loja); err != nil {
				return err
			}
			if comissao.IsPositive() {
				lista = append(lista, AliquotaLoja{Nome: "Comissão", Percentual: comissao.StringFixed(2), Base: "preco"})
			}
			out.Origem = "loja"
		}
		if out.Origem == "loja" {
			out.ComissaoDaPessoa = comissao.StringFixed(2)
		} else {
			out.ComissaoDaPessoa = "0.00"
		}
		out.Custo = custo.Round(4).StringFixed(2)
		if tipo == "produto" && !custo.IsPositive() {
			out.Selos = append(out.Selos, "sem_custo")
		}
		pp, pa := somaPercentuais(lista)
		agregado := preco.Sub(custo)
		if agregado.IsNegative() {
			agregado = decimal.Zero
		}
		for _, a := range lista {
			pc := num.DecOuZero(a.Percentual)
			base := preco
			if a.Base == "agregado" {
				base = agregado
			}
			out.Percentuais = append(out.Percentuais, ContaVendaImposto{Nome: a.Nome, Percentual: pc.StringFixed(2), Base: a.Base, Valor: base.Mul(pc).Div(cem).Round(2).StringFixed(2)})
		}
		out.TotalPct = pp.Add(pa).StringFixed(2)
		if min, ok := precoParaMargem(custo, pp, pa, decimal.Zero); ok {
			out.MinimoSemPrej = min.RoundCeil(2).StringFixed(2)
		}
		if temMargem {
			out.MargemDesejada = margem.StringFixed(2)
			if v, ok := precoParaMargem(custo, pp, pa, margem); ok {
				out.PrecoComMargem = v.RoundCeil(2).StringFixed(2)
			}
		}
		if temPreco {
			out.Preco = preco.StringFixed(2)
			sai := decimal.Zero
			for _, pi := range out.Percentuais {
				v := num.DecOuZero(pi.Valor)
				sai = sai.Add(v)
			}
			sobra := preco.Sub(custo).Sub(sai)
			out.Sai, out.Sobra, out.Prejuizo = num.S2(sai), num.S2(sobra), sobra.IsNegative()
			out.SaiPct, out.Margem = pctDe(sai, preco), pctDe(sobra, preco)
		}
		return nil
	})
	return out, err
}

// ---------- Perfis salvos de percentuais (por pessoa) ----------

// maxPerfis limita os perfis de cada pessoa (a lista cabe numa linha de «chips» no celular).
const maxPerfis = 20

type PerfilPercentuais struct {
	AtualizadoEm time.Time      `json:"atualizado_em"`
	ID           uuid.UUID      `json:"id"`
	Nome         string         `json:"nome"`
	Itens        []AliquotaLoja `json:"itens"`
	Total        string         `json:"total" doc:"Soma dos percentuais"`
}

type PerfilPercentuaisEntrada struct {
	edicao.Precondicao
	Nome  string         `json:"nome" minLength:"1" maxLength:"40"`
	Itens []AliquotaLoja `json:"itens" maxItems:"6"`
}

func exigirPerfis(ctx context.Context) (authctx.Principal, error) {
	if err := perms.Require(ctx, PermCustos); err != nil {
		return authctx.Principal{}, err
	}
	p, err := perms.Principal(ctx)
	if err != nil {
		return p, err
	}
	if p.UserID == uuid.Nil {
		return p, apperr.Forbidden("Os perfis de percentuais são exclusivos de usuários conectados.")
	}
	return p, nil
}

func lerPerfil(r pgx.CollectableRow) (PerfilPercentuais, error) {
	var x PerfilPercentuais
	var raw []byte
	if err := r.Scan(&x.ID, &x.Nome, &raw, &x.AtualizadoEm); err != nil {
		return x, err
	}
	if err := json.Unmarshal(raw, &x.Itens); err != nil {
		return x, err
	}
	if x.Itens == nil {
		x.Itens = []AliquotaLoja{}
	}
	x.Total = totalAliquotas(x.Itens).StringFixed(2)
	return x, nil
}

func (s *Service) ListarPerfis(ctx context.Context) ([]PerfilPercentuais, error) {
	p, err := exigirPerfis(ctx)
	if err != nil {
		return nil, err
	}
	out := []PerfilPercentuais{}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, itens, updated_at FROM campo_perfis_percentuais WHERE user_id = $1 ORDER BY lower(nome), id`, p.UserID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, lerPerfil)
		if out == nil {
			out = []PerfilPercentuais{}
		}
		return err
	})
	return out, err
}

// SalvarPerfil cria o perfil da pessoa; com o mesmo nome (sem diferenciar maiúsculas), troca os percentuais.
func (s *Service) SalvarPerfil(ctx context.Context, in PerfilPercentuaisEntrada) (PerfilPercentuais, error) {
	p, err := exigirPerfis(ctx)
	if err != nil {
		return PerfilPercentuais{}, err
	}
	nome := strings.TrimSpace(in.Nome)
	f := apperr.Fields{}
	if nome == "" || len([]rune(nome)) > 40 {
		f.Add("nome", "Informe o nome do perfil (até 40 caracteres).")
	}
	itens, _, verr := validarAliquotas(in.Itens)
	if verr != nil {
		return PerfilPercentuais{}, verr
	}
	if err := f.Err(); err != nil {
		return PerfilPercentuais{}, err
	}
	raw, err := json.Marshal(itens)
	if err != nil {
		return PerfilPercentuais{}, err
	}
	var out PerfilPercentuais
	err = s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT id, nome, itens FROM campo_perfis_percentuais WHERE user_id = $1`, p.UserID)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "perfil_percentuais", out.ID, "salvo", nil)
			}
		}()
		// dois salvamentos simultâneos da mesma pessoa não passam do limite
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "campo_perfis_percentuais:"+p.UserID.String()); err != nil {
			return err
		}
		var existente uuid.UUID
		var atual time.Time
		err = tx.QueryRow(ctx, `SELECT id, updated_at FROM campo_perfis_percentuais WHERE user_id = $1 AND lower(nome) = lower($2) FOR UPDATE`, p.UserID, nome).Scan(&existente, &atual)
		switch {
		case err == nil:
			if err := edicao.Conferir(in.Versao, atual); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE campo_perfis_percentuais SET nome = $2, itens = $3, updated_at = greatest(clock_timestamp(), updated_at + interval '1 microsecond') WHERE id = $1`, existente, nome, raw); err != nil {
				return err
			}
		case err == pgx.ErrNoRows:
			if err := edicao.Conferir(in.Versao, time.Unix(0, 0).UTC()); err != nil {
				return err
			}
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM campo_perfis_percentuais WHERE user_id = $1`, p.UserID).Scan(&n); err != nil {
				return err
			}
			if n >= maxPerfis {
				return apperr.Conflict(fmt.Sprintf("Você já tem %d perfis. Exclua um deles para salvar outro.", maxPerfis))
			}
			existente = uuid.New()
			if _, err := tx.Exec(ctx, `INSERT INTO campo_perfis_percentuais (id, tenant_id, user_id, nome, itens) VALUES ($1, app_tenant(), $2, $3, $4)`, existente, p.UserID, nome, raw); err != nil {
				return err
			}
		default:
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, nome, itens, updated_at FROM campo_perfis_percentuais WHERE id = $1`, existente)
		if err != nil {
			return err
		}
		out, err = pgx.CollectOneRow(rows, lerPerfil)
		return err
	})
	return out, err
}

func (s *Service) ApagarPerfil(ctx context.Context, id uuid.UUID) error {
	p, err := exigirPerfis(ctx)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "perfil_percentuais", id, "excluido", nil)
			}
		}()
		tag, err := tx.Exec(ctx, `DELETE FROM campo_perfis_percentuais WHERE id = $1 AND user_id = $2`, id, p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Perfil de percentuais")
		}
		return nil
	})
}
