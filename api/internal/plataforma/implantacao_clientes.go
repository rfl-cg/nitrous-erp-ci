package plataforma

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
)

// ---------- Implantação guiada (CD-39) ----------
// Em que passo cada empresa em teste ou ativa parou. Os passos e os critérios são os do checklist do ERP (painel), lidos empresa a
// empresa: aqui só chega «feito» ou «não feito», nunca o dado. A ajuda dada é anotada no histórico de contatos (CD-38).

// PassoDeImplantacao é um passo do checklist do ERP, como o console o mostra.
type PassoDeImplantacao struct {
	ID     string `json:"id"`
	Titulo string `json:"titulo"`
	Feito  bool   `json:"feito"`
}

// PassosDaImplantacao lê os passos de uma empresa; app.go liga ao painel do ERP.
type PassosDaImplantacao func(ctx context.Context, empresa uuid.UUID) ([]PassoDeImplantacao, error)

// ComImplantacao liga o checklist do ERP.
func (s *Service) ComImplantacao(f PassosDaImplantacao) *Service {
	s.passos = f
	return s
}

type ClienteEmImplantacao struct {
	EmpresaID       uuid.UUID            `json:"empresa_id"`
	Empresa         string               `json:"empresa"`
	Situacao        string               `json:"situacao" enum:"teste,ativa"`
	CriadaEm        time.Time            `json:"criada_em"`
	Feitos          int                  `json:"feitos"`
	Total           int                  `json:"total"`
	ParouEm         string               `json:"parou_em,omitempty" doc:"Título do primeiro passo pendente; vazio com tudo feito"`
	ParouEmID       string               `json:"parou_em_id,omitempty"`
	Passos          []PassoDeImplantacao `json:"passos"`
	UltimoContatoEm *time.Time           `json:"ultimo_contato_em,omitempty"`
}

type EtapaDaImplantacao struct {
	ID       string `json:"id"`
	Titulo   string `json:"titulo"`
	Empresas int    `json:"empresas" doc:"Empresas paradas neste passo"`
}

type ImplantacaoDosClientes struct {
	Items   []ClienteEmImplantacao `json:"items"`
	Total   int                    `json:"total"`
	Page    int                    `json:"page"`
	PerPage int                    `json:"per_page"`
	// Pendentes e Concluidas contam todas as empresas, antes dos filtros.
	Pendentes  int                  `json:"pendentes"`
	Concluidas int                  `json:"concluidas"`
	Paradas    []EtapaDaImplantacao `json:"paradas" doc:"Passos em que há empresa parada, na ordem da implantação"`
}

type FiltroImplantacao struct {
	httpapi.ListParams
	Filtro  string `query:"filtro" enum:"pendentes,concluidas,todas" default:"pendentes"`
	Passo   string `query:"passo" doc:"Só as empresas paradas neste passo"`
	Empresa string `query:"empresa" format:"uuid" doc:"Só esta empresa"`
}

// ImplantacaoDosClientes lista as empresas pela mais recente, com o passo em que cada uma parou.
func (s *Service) ImplantacaoDosClientes(ctx context.Context, f FiltroImplantacao) (ImplantacaoDosClientes, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ImplantacaoDosClientes{}, err
	}
	var soEmpresa uuid.UUID
	if f.Empresa != "" {
		if soEmpresa, err = uuid.Parse(f.Empresa); err != nil {
			return ImplantacaoDosClientes{}, apperr.Invalid(map[string]string{"empresa": "Empresa inválida."})
		}
	}
	if s.passos == nil {
		return ImplantacaoDosClientes{}, apperr.Conflict("O checklist de implantação não está disponível neste servidor.")
	}
	var todas []ClienteEmImplantacao
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT t.id, t.nome, t.situacao, t.created_at, c.ultimo FROM app_console_tenants() t
			LEFT JOIN (SELECT empresa_id, max(criado_em) AS ultimo FROM plataforma_contatos GROUP BY empresa_id) c ON c.empresa_id = t.id
			WHERE t.situacao IN ('teste', 'ativa')`)
		if err != nil {
			return err
		}
		todas, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (c ClienteEmImplantacao, err error) {
			return c, r.Scan(&c.EmpresaID, &c.Empresa, &c.Situacao, &c.CriadaEm, &c.UltimoContatoEm)
		})
		return err
	})
	if err != nil {
		return ImplantacaoDosClientes{}, err
	}
	// uma leitura por empresa, na transação dela (RLS)
	for i := range todas {
		c := &todas[i]
		if c.Passos, err = s.passos(ctx, c.EmpresaID); err != nil {
			return ImplantacaoDosClientes{}, err
		}
		c.Total = len(c.Passos)
		for _, p := range c.Passos {
			if p.Feito {
				c.Feitos++
			} else if c.ParouEmID == "" {
				c.ParouEmID, c.ParouEm = p.ID, p.Titulo
			}
		}
	}
	j := db.NovaJanela(f.Page, f.PerPage, 25, 0)
	out := ImplantacaoDosClientes{Items: []ClienteEmImplantacao{}, Page: j.Page, PerPage: j.Per, Paradas: []EtapaDaImplantacao{}}
	paradas := map[string]int{}
	for _, c := range todas {
		if c.ParouEmID == "" {
			out.Concluidas++
		} else {
			out.Pendentes++
			paradas[c.ParouEmID]++
		}
	}
	if len(todas) > 0 {
		for _, p := range todas[0].Passos {
			if n := paradas[p.ID]; n > 0 {
				out.Paradas = append(out.Paradas, EtapaDaImplantacao{ID: p.ID, Titulo: p.Titulo, Empresas: n})
			}
		}
	}
	termo := busca.Norm(trim(f.Q))
	var lista []ClienteEmImplantacao
	for _, c := range todas {
		// uma empresa pedida pelo endereço aparece em qualquer situação da implantação
		if soEmpresa != uuid.Nil {
			if c.EmpresaID == soEmpresa {
				lista = append(lista, c)
			}
			continue
		}
		if (f.Filtro == "concluidas" && c.ParouEmID != "") || (f.Filtro != "concluidas" && f.Filtro != "todas" && c.ParouEmID == "") ||
			(f.Passo != "" && c.ParouEmID != f.Passo) || (termo != "" && !strings.Contains(busca.Norm(c.Empresa), termo)) {
			continue
		}
		lista = append(lista, c)
	}
	slices.SortFunc(lista, func(a, b ClienteEmImplantacao) int {
		return cmp.Or(b.CriadaEm.Compare(a.CriadaEm), cmp.Compare(a.EmpresaID.String(), b.EmpresaID.String()))
	})
	out.Total = len(lista)
	if de := j.Offset(); de < len(lista) {
		//janela:ok o passo é calculado empresa a empresa, então a página sai da lista pronta; são as empresas em teste ou ativas
		out.Items = lista[de:min(de+out.PerPage, len(lista))] //texto:ok fatia de ClienteEmImplantacao (ROB-33b: não é texto)
	}
	s.auditarLeitura(ctx, d, "implantacao")
	return out, nil
}
