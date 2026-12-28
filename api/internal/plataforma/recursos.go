package plataforma

import (
	"context"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// ---------- Liberação de recursos por empresa (CD-16) ----------
// O dono liga um recurso em teste para todas as empresas, só para algumas, ou desliga. A tabela é da plataforma (plataforma_recursos,
// sem tenant_id); a empresa só descobre o que está ligado para ela por app_recursos_plataforma(), que usa a empresa da própria sessão.
// Nenhum recurso existente passa a depender destas chaves por conta própria: cada recurso novo consulta RecursoLigado(ctx, chave).

var reChaveRecurso = regexp.MustCompile(`^[a-z0-9-]{3,40}$`)

type EmpresaRef struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}

type RecursoPlataforma struct {
	Chave         string       `json:"chave"`
	Nome          string       `json:"nome"`
	Descricao     string       `json:"descricao"`
	Estado        string       `json:"estado" enum:"desligado,algumas,todas"`
	Empresas      []EmpresaRef `json:"empresas" doc:"As empresas liberadas (estado «algumas»)"`
	Alcance       int          `json:"alcance" doc:"Quantas empresas vivas (em teste ou ativas) têm o recurso"`
	AtualizadoEm  time.Time    `json:"atualizado_em"`
	AtualizadoPor string       `json:"atualizado_por"`
}

type RecursoEntrada struct {
	Nome      string   `json:"nome" minLength:"3" maxLength:"80"`
	Descricao string   `json:"descricao" maxLength:"300" required:"false"`
	Estado    string   `json:"estado" enum:"desligado,algumas,todas"`
	Empresas  []string `json:"empresas" required:"false" maxItems:"200" doc:"Aplica-se apenas com o estado «algumas»"`
	Motivo    string   `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) Recursos(ctx context.Context) ([]RecursoPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return nil, err
	}
	out := []RecursoPlataforma{}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		info, err := s.infoEmpresas(ctx, tx)
		if err != nil {
			return err
		}
		vivas := 0
		for _, e := range info {
			if e.viva() {
				vivas++
			}
		}
		rows, err := tx.Query(ctx, `SELECT chave, nome, descricao, estado, empresas, atualizado_em, atualizado_por FROM plataforma_recursos ORDER BY chave`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RecursoPlataforma
			var ids []uuid.UUID
			if err := rows.Scan(&r.Chave, &r.Nome, &r.Descricao, &r.Estado, &ids, &r.AtualizadoEm, &r.AtualizadoPor); err != nil {
				return err
			}
			r.Empresas = []EmpresaRef{}
			for _, id := range ids {
				if e, ok := info[id]; ok {
					r.Empresas = append(r.Empresas, EmpresaRef{ID: id, Nome: e.Nome})
					if e.viva() {
						r.Alcance++
					}
				}
			}
			if r.Estado == "todas" {
				r.Alcance = vivas
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	s.auditarLeitura(ctx, d, "recursos")
	return out, nil
}

// SalvarRecurso cria o recurso ou muda o estado dele. Tudo vai para a auditoria, com o antes e o depois.
func (s *Service) SalvarRecurso(ctx context.Context, chave string, in RecursoEntrada) (RecursoPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return RecursoPlataforma{}, err
	}
	in.Nome, in.Descricao = trim(in.Nome), trim(in.Descricao)
	erros := apperr.Fields{}
	if !reChaveRecurso.MatchString(chave) {
		return RecursoPlataforma{}, naoEncontrado()
	}
	if n := len([]rune(in.Nome)); n < 3 || n > 80 {
		erros["nome"] = "De 3 a 80 caracteres."
	}
	if len([]rune(in.Descricao)) > 300 {
		erros["descricao"] = "No máximo 300 caracteres."
	}
	in.Motivo = exigirMotivo(erros, in.Motivo)
	if in.Estado != "desligado" && in.Estado != "algumas" && in.Estado != "todas" {
		erros["estado"] = "Selecione desativado, algumas empresas ou todas."
	}
	var ids []uuid.UUID
	if in.Estado == "algumas" {
		for _, x := range in.Empresas {
			id, err := uuid.Parse(x)
			if err != nil {
				erros["empresas"] = "Empresa inválida."
				break
			}
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 && len(erros) == 0 {
			erros["empresas"] = "Escolha pelo menos uma empresa."
		}
	}
	if len(erros) > 0 {
		return RecursoPlataforma{}, apperr.Invalid(erros)
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		info, err := s.infoEmpresas(ctx, tx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if e, ok := info[id]; !ok || e.Situacao == "cancelada" {
				return apperr.Invalid(map[string]string{"empresas": "Uma das empresas não existe ou foi cancelada."})
			}
		}
		var antes struct {
			Estado   string
			Empresas []uuid.UUID
		}
		e := tx.QueryRow(ctx, `SELECT estado, empresas FROM plataforma_recursos WHERE chave = $1 FOR UPDATE`, chave).Scan(&antes.Estado, &antes.Empresas)
		novo := e == pgx.ErrNoRows
		if e != nil && !novo {
			return e
		}
		if novo {
			antes.Estado = "(novo)"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_recursos (chave, nome, descricao, estado, empresas, atualizado_por) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (chave) DO UPDATE SET nome = EXCLUDED.nome, descricao = EXCLUDED.descricao, estado = EXCLUDED.estado, empresas = EXCLUDED.empresas,
			atualizado_em = now(), atualizado_por = EXCLUDED.atualizado_por`, chave, in.Nome, in.Descricao, in.Estado, ids, d.Email); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "recurso.salvar", AlvoTipo: "recurso", AlvoNome: chave, Motivo: in.Motivo,
			Dados: map[string]any{"antes": antes.Estado, "depois": in.Estado, "empresas": len(ids), "empresas_antes": len(antes.Empresas)}})
	})
	if err != nil {
		return RecursoPlataforma{}, err
	}
	lista, err := s.Recursos(ctx)
	if err != nil {
		return RecursoPlataforma{}, err
	}
	for _, r := range lista {
		if r.Chave == chave {
			return r, nil
		}
	}
	return RecursoPlataforma{}, naoEncontrado()
}

// ---------- O lado da empresa ----------

type RecursosEmpresa struct {
	Ligados []string `json:"ligados" doc:"Chaves dos recursos em teste liberados para a empresa"`
}

// RecursosDaEmpresa devolve as chaves ligadas para a empresa da sessão. Qualquer pessoa logada, só da própria empresa.
func (s *Service) RecursosDaEmpresa(ctx context.Context) (RecursosEmpresa, error) {
	if p, ok := authctx.From(ctx); !ok || p.TenantID == uuid.Nil {
		return RecursosEmpresa{}, apperr.Forbidden("Sem empresa na sessão.")
	}
	out := RecursosEmpresa{Ligados: []string{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT chave FROM app_recursos_plataforma()`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				return err
			}
			out.Ligados = append(out.Ligados, c)
		}
		return rows.Err()
	})
	return out, err
}

// RecursoLigado diz se o recurso em teste está liberado para a empresa da sessão (falso na dúvida: recurso novo nasce desligado).
func (s *Service) RecursoLigado(ctx context.Context, chave string) bool {
	r, err := s.RecursosDaEmpresa(ctx)
	return err == nil && slices.Contains(r.Ligados, chave)
}
