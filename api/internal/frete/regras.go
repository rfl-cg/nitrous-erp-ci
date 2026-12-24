package frete

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// FRT-02: cadastro das regras de frete próprio (Vendas › Opções auxiliares › Frete próprio). Mesmas permissões das outras opções
// auxiliares de vendas; HTTP e MCP chamam estes mesmos métodos.

const permVerRegras = "vendas.orcamentos.ver|vendas.vendas.ver|vendas.auxiliares.ver"

// RegraFrete é uma regra de frete próprio como a tela e o MCP a veem.
type RegraFrete struct {
	ID           uuid.UUID  `json:"id"`
	LojaID       *uuid.UUID `json:"loja_id" doc:"Loja de origem; vazio vale para todas as lojas"`
	Nome         string     `json:"nome"`
	Tipo         string     `json:"tipo" enum:"cep,cidade,bairro" doc:"cep = faixa de CEP; cidade = município pelo código IBGE; bairro = bairro de um município"`
	CEPDe        string     `json:"cep_de,omitempty" doc:"Só tipo cep: início da faixa (8 números)"`
	CEPAte       string     `json:"cep_ate,omitempty" doc:"Só tipo cep: fim da faixa (8 números)"`
	CidadeIBGE   string     `json:"cidade_ibge,omitempty" doc:"Tipos cidade e bairro: código IBGE do município (7 números)"`
	CidadeNome   string     `json:"cidade_nome,omitempty" readOnly:"true" doc:"Nome e UF do município, para a tela (ex.: Feira de Santana/BA)"`
	Bairro       string     `json:"bairro,omitempty" doc:"Só tipo bairro"`
	PesoAte      string     `json:"peso_ate,omitempty" doc:"Peso total máximo em kg para a regra valer; vazio = qualquer peso"`
	Valor        string     `json:"valor" doc:"Valor do frete (decimal, 2 casas)"`
	GratisAcima  string     `json:"gratis_acima,omitempty" doc:"Frete grátis quando o valor do pedido chega a este valor; vazio = nunca"`
	PrazoDias    int        `json:"prazo_dias" doc:"Prazo de entrega em dias úteis (0 = não informar)"`
	Ordem        int        `json:"ordem" doc:"Desempate entre regras igualmente específicas: a menor vale"`
	Ativo        bool       `json:"ativo"`
	AtualizadoEm time.Time  `json:"atualizado_em" readOnly:"true"`
}

type RegraFreteInput struct {
	edicao.Precondicao
	Nome        string     `json:"nome" minLength:"1" maxLength:"60" doc:"Nome da regra (aparece na cotação)"`
	Tipo        string     `json:"tipo" enum:"cep,cidade,bairro" doc:"Como a regra casa o destino: faixa de CEP, município (IBGE) ou bairro de um município. Valores: cep, cidade, bairro."`
	LojaID      *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Loja de origem; vazio vale para todas"`
	CEPDe       string     `json:"cep_de,omitempty" required:"false" maxLength:"9" doc:"Tipo cep: início da faixa (com ou sem hífen)"`
	CEPAte      string     `json:"cep_ate,omitempty" required:"false" maxLength:"9" doc:"Tipo cep: fim da faixa"`
	CidadeIBGE  string     `json:"cidade_ibge,omitempty" required:"false" maxLength:"7" doc:"Tipos cidade e bairro: código IBGE do município"`
	Bairro      string     `json:"bairro,omitempty" required:"false" maxLength:"80" doc:"Tipo bairro"`
	PesoAte     string     `json:"peso_ate,omitempty" required:"false" doc:"Peso total máximo em kg (vazio = qualquer peso)"`
	Valor       string     `json:"valor" doc:"Valor do frete"`
	GratisAcima string     `json:"gratis_acima,omitempty" required:"false" doc:"Frete grátis quando o pedido chega a este valor"`
	PrazoDias   int        `json:"prazo_dias,omitempty" required:"false" minimum:"0" maximum:"365" doc:"Prazo de entrega em dias"`
	Ordem       int        `json:"ordem,omitempty" required:"false" minimum:"0" maximum:"9999" doc:"Ordem de avaliação: a menor vale primeiro"`
	Ativo       *bool      `json:"ativo,omitempty" required:"false" doc:"Padrão: ativa"`
}

func (r regra) paraSaida() RegraFrete {
	out := RegraFrete{ID: r.ID, LojaID: r.LojaID, Nome: r.Nome, Tipo: r.Tipo, CEPDe: r.CEPDe, CEPAte: r.CEPAte, CidadeIBGE: r.CidadeIBGE, Bairro: r.Bairro,
		Valor: num.S2(r.Valor), PrazoDias: r.PrazoDias, Ordem: r.Ordem}
	if m, ok := ibge.PorCodigo(r.CidadeIBGE); ok {
		out.CidadeNome = m.Nome + "/" + m.UF
	}
	if r.PesoAte != nil {
		out.PesoAte = r.PesoAte.String()
	}
	if r.GratisAcima != nil {
		out.GratisAcima = num.S2(*r.GratisAcima)
	}
	return out
}

// ListarRegras devolve todas as regras da empresa (ativas e inativas), na ordem de desempate.
func (s *Service) ListarRegras(ctx context.Context) ([]RegraFrete, error) {
	if err := perms.Require(ctx, permVerRegras); err != nil {
		return nil, err
	}
	out := []RegraFrete{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+regraCols+`, ativo, updated_at FROM frete_regras WHERE (loja_id IS NULL OR NOT $1::boolean OR loja_id = ANY($2)) ORDER BY ordem, nome`, restrito, lojas)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r regra
			var peso, valor, gratis *string
			var ativo bool
			var at time.Time
			if err := rows.Scan(&r.ID, &r.LojaID, &r.Nome, &r.Tipo, &r.CEPDe, &r.CEPAte, &r.CidadeIBGE, &r.Bairro, &peso, &valor, &gratis, &r.PrazoDias, &r.Ordem, &ativo, &at); err != nil {
				return err
			}
			r.Valor, r.PesoAte, r.GratisAcima = decimal.RequireFromString(*valor), decPtr(peso), decPtr(gratis)
			o := r.paraSaida()
			o.Ativo, o.AtualizadoEm = ativo, at
			out = append(out, o)
		}
		return rows.Err()
	})
	return out, err
}

func decPtr(s *string) *decimal.Decimal {
	if s == nil {
		return nil
	}
	d := decimal.RequireFromString(*s)
	return &d
}

// SalvarRegra cria (id nulo) ou altera uma regra. Confere que a loja é da empresa e que os campos do tipo escolhido estão certos.
func (s *Service) SalvarRegra(ctx context.Context, id uuid.UUID, in RegraFreteInput) (RegraFrete, error) {
	acao := "vendas.auxiliares.editar"
	if id == uuid.Nil {
		acao = "vendas.auxiliares.criar"
	}
	if err := perms.Require(ctx, acao); err != nil {
		return RegraFrete{}, err
	}
	f := apperr.Fields{}
	r := regra{ID: id, LojaID: in.LojaID, Nome: strings.TrimSpace(in.Nome), Tipo: in.Tipo, PrazoDias: in.PrazoDias, Ordem: in.Ordem}
	if r.Nome == "" {
		f.Add("nome", "Informe o nome da regra.")
	}
	switch in.Tipo {
	case "cep":
		r.CEPDe, r.CEPAte = br.Digits(in.CEPDe), br.Digits(in.CEPAte)
		if len(r.CEPDe) != 8 {
			f.Add("cep_de", "Informe o CEP inicial com 8 números.")
		}
		if len(r.CEPAte) != 8 {
			f.Add("cep_ate", "Informe o CEP final com 8 números.")
		}
		if len(r.CEPDe) == 8 && len(r.CEPAte) == 8 && r.CEPDe > r.CEPAte {
			f.Add("cep_ate", "O CEP final não pode ser menor que o inicial.")
		}
	case "cidade", "bairro":
		r.CidadeIBGE = strings.TrimSpace(in.CidadeIBGE)
		if _, ok := ibge.PorCodigo(r.CidadeIBGE); !ok {
			f.Add("cidade_ibge", "Escolha uma cidade da lista.")
		}
		if in.Tipo == "bairro" {
			if r.Bairro = strings.TrimSpace(in.Bairro); r.Bairro == "" {
				f.Add("bairro", "Informe o bairro.")
			}
		}
	default:
		f.Add("tipo", "Use cep, cidade ou bairro.")
	}
	r.Valor = num.Moeda(f, "valor", in.Valor)
	if r.Valor.IsNegative() {
		f.Add("valor", "O valor não pode ser negativo.")
	}
	if strings.TrimSpace(in.PesoAte) != "" {
		p := num.Dec(f, "peso_ate", in.PesoAte)
		if !p.IsPositive() || p.Exponent() < -3 || p.GreaterThanOrEqual(decimal.NewFromInt(1_000_000_000)) {
			f.Add("peso_ate", "Informe um peso maior que zero, com até 3 casas (kg).")
		}
		r.PesoAte = &p
	}
	if strings.TrimSpace(in.GratisAcima) != "" {
		g := num.Moeda(f, "gratis_acima", in.GratisAcima)
		if !g.IsPositive() {
			f.Add("gratis_acima", "Informe um valor maior que zero ou deixe vazio.")
		}
		r.GratisAcima = &g
	}
	if err := f.Err(); err != nil {
		return RegraFrete{}, err
	}
	ativo := in.Ativo == nil || *in.Ativo
	var out RegraFrete
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if r.LojaID != nil {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM lojas WHERE id = $1`, *r.LojaID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
			}
			if err := perms.RequireLoja(ctx, tx, *r.LojaID); err != nil {
				return err
			}
		}
		var peso, gratis any
		if r.PesoAte != nil {
			peso = *r.PesoAte
		}
		if r.GratisAcima != nil {
			gratis = *r.GratisAcima
		}
		cepDe, cepAte, ibg, bairro := num.Nz(r.CEPDe), num.Nz(r.CEPAte), num.Nz(r.CidadeIBGE), num.Nz(r.Bairro)
		var at time.Time
		if id == uuid.Nil {
			r.ID = uuid.Must(uuid.NewV7())
			if r.Ordem == 0 {
				if err := tx.QueryRow(ctx, `SELECT coalesce(max(ordem), 0) + 1 FROM frete_regras`).Scan(&r.Ordem); err != nil {
					return err
				}
			}
			err := tx.QueryRow(ctx, `INSERT INTO frete_regras (id, tenant_id, loja_id, nome, tipo, cep_de, cep_ate, cidade_ibge, bairro, peso_ate, valor, gratis_acima, prazo_dias, ordem, ativo)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING updated_at`,
				r.ID, r.LojaID, r.Nome, r.Tipo, cepDe, cepAte, ibg, bairro, peso, r.Valor, gratis, r.PrazoDias, r.Ordem, ativo).Scan(&at)
			if err != nil {
				return erroRegra(err)
			}
		} else {
			var antiga *uuid.UUID
			var atual time.Time
			if err := tx.QueryRow(ctx, `SELECT loja_id, updated_at FROM frete_regras WHERE id = $1 FOR UPDATE`, id).Scan(&antiga, &atual); err != nil {
				if err == pgx.ErrNoRows {
					return apperr.NotFound("Regra de frete")
				}
				return err
			}
			if err := perms.RequireLojaOpcional(ctx, tx, antiga); err != nil {
				return err
			}
			if err := edicao.Conferir(in.Versao, atual); err != nil {
				return err
			}
			err := tx.QueryRow(ctx, `UPDATE frete_regras SET loja_id = $2, nome = $3, tipo = $4, cep_de = $5, cep_ate = $6, cidade_ibge = $7, bairro = $8, peso_ate = $9, valor = $10,
				gratis_acima = $11, prazo_dias = $12, ordem = $13, ativo = $14 WHERE id = $1 RETURNING updated_at`,
				id, r.LojaID, r.Nome, r.Tipo, cepDe, cepAte, ibg, bairro, peso, r.Valor, gratis, r.PrazoDias, r.Ordem, ativo).Scan(&at)
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Regra de frete")
			}
			if err != nil {
				return erroRegra(err)
			}
		}
		out = r.paraSaida()
		out.Ativo, out.AtualizadoEm = ativo, at
		return nil
	})
	return out, err
}

func erroRegra(err error) error {
	if db.Violou(err, db.PGCheck) {
		return apperr.InvalidMsg("Os dados da regra não conferem com o tipo escolhido.")
	}
	return err
}

// ExcluirRegra apaga a regra. Nada guarda referência a ela: a cotação só lê.
func (s *Service) ExcluirRegra(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "vendas.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja *uuid.UUID
		if err := tx.QueryRow(ctx, `DELETE FROM frete_regras WHERE id = $1 RETURNING loja_id`, id).Scan(&loja); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Regra de frete")
			}
			return err
		}
		return perms.RequireLojaOpcional(ctx, tx, loja)
	})
}
