package liberacao

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/token"
)

// SAAS-03: a chave do bloqueio (plataforma_config «bloqueio_servicos»). Nasce desativada. Ativar exige a prévia conferida, o código do
// aplicativo autenticador e o motivo; desativar, só o motivo. As duas vão para a auditoria do console.

const (
	chaveBloqueio = "bloqueio_servicos"
	diasDeUso     = 30
	// CodigoPreviaMudou: a lista que o dono conferiu já não é a atual.
	CodigoPreviaMudou = "bloqueio-previa-mudou"
)

// ProvaDeCodigo confere o código de 6 dígitos do aplicativo autenticador de quem está logado (iam).
type ProvaDeCodigo interface {
	ProvarCodigoApp(ctx context.Context, codigo string) error
}

type configBloqueio struct {
	Ligado bool `json:"ligado"`
	Versao int  `json:"versao"`
}

// ServicoNoBloqueio é um serviço que a empresa deixaria de poder usar para criar, e quanto o usou nos últimos 30 dias.
type ServicoNoBloqueio struct {
	Codigo string `json:"codigo"`
	Nome   string `json:"nome"`
	Usos   int64  `json:"usos" doc:"Operações que usaram o serviço nos últimos 30 dias e seriam recusadas (0 = nenhum uso observado)"`
}

type EmpresaNoBloqueio struct {
	EmpresaID uuid.UUID           `json:"empresa_id"`
	Empresa   string              `json:"empresa"`
	Servicos  []ServicoNoBloqueio `json:"servicos"`
}

type EmpresaForaDoBloqueio struct {
	EmpresaID uuid.UUID `json:"empresa_id"`
	Empresa   string    `json:"empresa"`
	Motivo    string    `json:"motivo" enum:"teste,situacao,sem_limites,liberacao_manual"`
}

// PreviaBloqueio é o que o dono confere antes de ativar.
type PreviaBloqueio struct {
	Ativo    bool                    `json:"ativo"`
	Versao   string                  `json:"versao" doc:"Muda quando a chave ou a lista de empresas afetadas muda; devolva ao ativar"`
	Afetadas []EmpresaNoBloqueio     `json:"afetadas"`
	Isentas  []EmpresaForaDoBloqueio `json:"isentas"`
	Cobertas int                     `json:"cobertas" doc:"Empresas ativas com todos os serviços no plano ou liberados"`
	Desde    string                  `json:"desde" format:"date" doc:"Início da contagem de usos"`
}

type AtivarBloqueioEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
	Codigo string `json:"codigo" minLength:"6" maxLength:"12" doc:"Código do aplicativo autenticador"`
	Ciente bool   `json:"ciente" doc:"Confirma que a lista de empresas afetadas foi conferida"`
	Versao string `json:"versao" maxLength:"64" doc:"Versão da prévia conferida"`
}

type DesativarBloqueioEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

func lerConfigBloqueio(ctx context.Context, tx pgx.Tx, travar bool) (configBloqueio, error) {
	var c configBloqueio
	sql := `SELECT valor FROM plataforma_config WHERE chave = $1`
	if travar {
		sql += ` FOR UPDATE`
	}
	var cru string
	err := tx.QueryRow(ctx, sql, chaveBloqueio).Scan(&cru) // x:ok sql: texto fixo, com ou sem FOR UPDATE
	if errors.Is(err, pgx.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal([]byte(cru), &c)
}

// Previa diz quem o bloqueio alcançaria, pela mesma regra que o aplica.
func (s *Service) Previa(ctx context.Context) (PreviaBloqueio, error) {
	if _, err := s.console.Dono(ctx); err != nil {
		return PreviaBloqueio{}, err
	}
	return s.previa(ctx)
}

func (s *Service) previa(ctx context.Context) (PreviaBloqueio, error) {
	desde := br.DiaEmBrasilia(s.Agora()).AddDate(0, 0, -diasDeUso).Format(time.DateOnly)
	out := PreviaBloqueio{Afetadas: []EmpresaNoBloqueio{}, Isentas: []EmpresaForaDoBloqueio{}, Desde: desde}
	var cfg configBloqueio
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if cfg, err = lerConfigBloqueio(ctx, tx, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT codigo, nome, descricao, preco_mensal::text FROM plataforma_servicos WHERE ativo ORDER BY ordem, codigo`)
		if err != nil {
			return err
		}
		catalogo, err := pgx.CollectRows(rows, pgx.RowToStructByPos[servicoCatalogo])
		if err != nil {
			return err
		}
		usos := map[uuid.UUID]map[string]int64{}
		rows, err = tx.Query(ctx, `SELECT empresa_id, servico, sum(contagem)::bigint FROM plataforma_liberacao_observacoes WHERE dia >= $1::date GROUP BY 1, 2`, desde)
		if err != nil {
			return err
		}
		var empresa uuid.UUID
		var servico string
		var n int64
		if _, err := pgx.ForEachRow(rows, []any{&empresa, &servico, &n}, func() error {
			if usos[empresa] == nil {
				usos[empresa] = map[string]int64{}
			}
			usos[empresa][servico] = n
			return nil
		}); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT t.id, t.nome, t.situacao, c.todos_servicos, c.modulos, t.id IN (SELECT id FROM app_console_tenants_isentas()),
				coalesce((SELECT jsonb_agg(jsonb_build_object('servico', l.servico, 'origem', l.origem, 'ate', l.ate))
				          FROM plataforma_liberacoes l WHERE l.empresa_id = t.id AND l.revogado_em IS NULL), '[]'::jsonb)
			FROM app_console_tenants() t CROSS JOIN LATERAL app_contrato_empresa(t.id) c ORDER BY lower(t.nome), t.id`)
		if err != nil {
			return err
		}
		var nome string
		var e estado
		var liberacoes []byte
		_, err = pgx.ForEachRow(rows, []any{&empresa, &nome, &e.situacao, &e.todos, &e.modulos, &e.semLimites, &liberacoes}, func() error {
			e.liberacoes, e.catalogo = nil, catalogo
			if err := json.Unmarshal(liberacoes, &e.liberacoes); err != nil {
				return err
			}
			if motivo := s.isenta(e); motivo != "" {
				out.Isentas = append(out.Isentas, EmpresaForaDoBloqueio{EmpresaID: empresa, Empresa: nome, Motivo: motivo})
				return nil
			}
			fora := s.foraDoPlano(ctx, e)
			if len(fora) == 0 {
				out.Cobertas++
				return nil
			}
			a := EmpresaNoBloqueio{EmpresaID: empresa, Empresa: nome}
			for _, f := range fora {
				a.Servicos = append(a.Servicos, ServicoNoBloqueio{Codigo: f.Codigo, Nome: f.Nome, Usos: usos[empresa][f.Codigo]})
			}
			out.Afetadas = append(out.Afetadas, a)
			return nil
		})
		return err
	})
	if err != nil {
		return out, err
	}
	out.Ativo = cfg.Ligado
	out.Versao = versaoDaPrevia(cfg, out.Afetadas)
	return out, nil
}

// versaoDaPrevia resume a chave e quem seria afetado (a contagem de usos não entra: ela anda o tempo todo).
func versaoDaPrevia(cfg configBloqueio, afetadas []EmpresaNoBloqueio) string {
	type par struct {
		E uuid.UUID
		S []string
	}
	lista := make([]par, 0, len(afetadas))
	for _, a := range afetadas {
		p := par{E: a.EmpresaID}
		for _, s := range a.Servicos {
			p.S = append(p.S, s.Codigo)
		}
		lista = append(lista, p)
	}
	b, _ := json.Marshal(struct {
		C configBloqueio
		A []par
	}{cfg, lista})
	return token.HashHex(string(b))[:16]
}

// Ativar liga o bloqueio para todas as empresas que a prévia lista.
func (s *Service) Ativar(ctx context.Context, in AtivarBloqueioEntrada) (PreviaBloqueio, error) {
	d, err := s.console.Dono(ctx)
	if err != nil {
		return PreviaBloqueio{}, err
	}
	f := apperr.Fields{}
	motivo := plataforma.ExigirMotivo(f, in.Motivo)
	if !in.Ciente {
		f.Add("ciente", "Confirme que a lista de empresas afetadas foi conferida.")
	}
	if err := f.Err(); err != nil {
		return PreviaBloqueio{}, err
	}
	previa, err := s.previa(ctx)
	if err != nil {
		return PreviaBloqueio{}, err
	}
	if previa.Ativo {
		return PreviaBloqueio{}, apperr.Conflict("O bloqueio de serviços já está ativo.")
	}
	mudou := apperr.ConflictCode(CodigoPreviaMudou, "A lista de empresas afetadas mudou. Confira a lista atual e ative novamente.")
	if in.Versao != previa.Versao {
		return PreviaBloqueio{}, mudou
	}
	if s.Codigo == nil {
		return PreviaBloqueio{}, apperr.Indisponivel("Não foi possível conferir o código do aplicativo autenticador. Tente novamente.", time.Minute)
	}
	if err := s.Codigo.ProvarCodigoApp(ctx, in.Codigo); err != nil {
		return PreviaBloqueio{}, err
	}
	err = s.gravarBloqueio(ctx, d, true, motivo, map[string]any{"empresas_afetadas": len(previa.Afetadas)})
	if err != nil {
		return PreviaBloqueio{}, err
	}
	return s.previa(ctx)
}

// Desativar desliga o bloqueio na hora (neste processo; os demais em até 60 s).
func (s *Service) Desativar(ctx context.Context, in DesativarBloqueioEntrada) (PreviaBloqueio, error) {
	d, err := s.console.Dono(ctx)
	if err != nil {
		return PreviaBloqueio{}, err
	}
	f := apperr.Fields{}
	motivo := plataforma.ExigirMotivo(f, in.Motivo)
	if err := f.Err(); err != nil {
		return PreviaBloqueio{}, err
	}
	if err := s.gravarBloqueio(ctx, d, false, motivo, nil); err != nil {
		return PreviaBloqueio{}, err
	}
	return s.previa(ctx)
}

func (s *Service) gravarBloqueio(ctx context.Context, d plataforma.Dono, ligar bool, motivo string, dados map[string]any) error {
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, '{"ligado":false,"versao":0}') ON CONFLICT (chave) DO NOTHING`, chaveBloqueio); err != nil {
			return err
		}
		c, err := lerConfigBloqueio(ctx, tx, true)
		if err != nil {
			return err
		}
		if c.Ligado == ligar {
			if ligar {
				return apperr.Conflict("O bloqueio de serviços já está ativo.")
			}
			return apperr.Conflict("O bloqueio de serviços já está desativado.")
		}
		valor, err := json.Marshal(configBloqueio{Ligado: ligar, Versao: c.Versao + 1})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE plataforma_config SET valor = $2, atualizado_em = now() WHERE chave = $1`, chaveBloqueio, string(valor)); err != nil {
			return err
		}
		nome := "bloqueio_servicos.desativar"
		if ligar {
			nome = "bloqueio_servicos.ativar"
		}
		return s.console.AuditarTx(ctx, tx, d, plataforma.Acao{Nome: nome, AlvoTipo: "config", AlvoNome: "Bloqueio de serviços", Motivo: motivo, Dados: dados})
	})
	if err == nil {
		s.Invalidar()
	}
	return err
}
