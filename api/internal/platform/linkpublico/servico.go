package linkpublico

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// PermValidade é quem muda os prazos (Configurações › Dados da empresa).
const PermValidade = "config.empresa"

// Proprio é o documento que guarda o link nas próprias colunas (o pacote do contador): o motor só chama.
type Proprio interface {
	Estado(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Estado, error)
	Gerar(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Estado, error)
	Cancelar(ctx context.Context, tx pgx.Tx, id uuid.UUID) error
}

// Conferido é o documento depois de o módulo conferir permissão, loja e escopo de quem pediu.
type Conferido struct {
	ID         uuid.UUID // o que o link abre
	Entidade   string    // entidade e id da auditoria
	EntidadeID uuid.UUID
	URL        func(token string) string
	Proprio    Proprio // nil = o motor guarda o link
}

// Alvo é um tipo de documento com link: o módulo registra as rotas e diz quem pode.
type Alvo struct {
	Nome    string // identificador na rota e na ferramenta MCP: orcamento, venda, nfe…
	Caminho string // sem /link no fim; com {id} e, na cotação, {fornecedor_id}
	Rotulo  string // «orçamento», «cotação»…
	Tag     string
	Tipo    TipoLink
	// SemGerar marca o que só se cancela (mídia de promoção).
	SemGerar bool
	// Conferir aplica a permissão de ver (escrita falso) ou a de quem envia o link, a loja e o escopo do registro.
	Conferir func(ctx context.Context, tx pgx.Tx, id, sub uuid.UUID, escrita bool) (Conferido, error)
}

// LinkPublico é a situação do link de um documento.
type LinkPublico struct {
	Link     string `json:"link" doc:"Endereço público; vazio quando cancelado, sem link ou quando só é exibido na geração (pacote do contador)"`
	ValeAte  string `json:"vale_ate" doc:"Último dia em que o link abre (AAAA-MM-DD); vazio sem validade"`
	Situacao string `json:"situacao" enum:"ativo,vencido,cancelado,sem_link"`
}

// Servico é o ponto único de ver, gerar, cancelar e configurar a validade dos links (HTTP e MCP).
type Servico struct {
	db    *db.DB
	motor *Motor
	alvos []Alvo
}

func NovoServico(d *db.DB, m *Motor) *Servico { return &Servico{db: d, motor: m} }

// Registrar acrescenta um tipo de documento (na montagem do servidor).
func (s *Servico) Registrar(a ...Alvo) { s.alvos = append(s.alvos, a...) }

func (s *Servico) alvo(nome string) (Alvo, error) {
	for _, a := range s.alvos {
		if a.Nome == nome {
			return a, nil
		}
	}
	return Alvo{}, apperr.InvalidMsg("tipo: informe um destes: orcamento, venda, nfe, nfce, nfse, cotacao_fornecedor, pacote_contador ou campanha")
}

func saida(c Conferido, e Estado, semLink bool) LinkPublico {
	out := LinkPublico{Situacao: "ativo", ValeAte: e.ValeAte()}
	switch {
	case e.Cancelado:
		out.Situacao = "cancelado"
		return out
	case e.Vencido:
		out.Situacao = "vencido"
	case semLink:
		out.Situacao = "sem_link"
	}
	if e.Token != "" && c.URL != nil {
		out.Link = c.URL(e.Token)
	}
	return out
}

func (s *Servico) estado(ctx context.Context, tx pgx.Tx, a Alvo, c Conferido) (Estado, bool, error) {
	if c.Proprio != nil {
		e, err := c.Proprio.Estado(ctx, tx, c.ID)
		return e, e.Vence == nil, err
	}
	e, err := s.motor.Estado(ctx, tx, a.Tipo, c.ID)
	// a mídia de promoção não tem um link a mostrar: sem cancelamento, está ativa
	return e, a.Tipo != Promocao && e.Token == "", err
}

// Ver devolve a situação do link do documento.
func (s *Servico) Ver(ctx context.Context, nome string, id, sub uuid.UUID) (LinkPublico, error) {
	a, err := s.alvo(nome)
	if err != nil {
		return LinkPublico{}, err
	}
	var out LinkPublico
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := a.Conferir(ctx, tx, id, sub, false)
		if err != nil {
			return err
		}
		e, sem, err := s.estado(ctx, tx, a, c)
		out = saida(c, e, sem)
		return err
	})
	return out, err
}

// Gerar cria um link novo: o anterior para de abrir na hora.
func (s *Servico) Gerar(ctx context.Context, nome string, id, sub uuid.UUID) (LinkPublico, error) {
	a, err := s.alvo(nome)
	if err != nil {
		return LinkPublico{}, err
	}
	if a.SemGerar {
		return LinkPublico{}, apperr.Conflict("Os links desta promoção são enviados na própria mensagem: não há link a gerar, apenas cancelar.")
	}
	var out LinkPublico
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// SAAS-03: gerar o link de uma nota já emitida é enviá-la ao cliente, o que o plano não barra.
		c, err := a.Conferir(perms.SemPlanoSe(ctx, a.Tipo == Nota || a.Tipo == NFSe), tx, id, sub, true)
		if err != nil {
			return err
		}
		var e Estado
		if c.Proprio != nil {
			e, err = c.Proprio.Gerar(ctx, tx, c.ID)
		} else {
			if _, err = s.motor.Gerar(ctx, tx, a.Tipo, c.ID); err == nil {
				e, err = s.motor.Estado(ctx, tx, a.Tipo, c.ID)
			}
		}
		if err != nil {
			return err
		}
		out = saida(c, e, false)
		return audit.Log(ctx, tx, c.Entidade, c.EntidadeID, "link_gerado", map[string]any{"vale_ate": out.ValeAte})
	})
	return out, err
}

// Cancelar faz o link parar de abrir na hora.
func (s *Servico) Cancelar(ctx context.Context, nome string, id, sub uuid.UUID) (LinkPublico, error) {
	a, err := s.alvo(nome)
	if err != nil {
		return LinkPublico{}, err
	}
	var out LinkPublico
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := a.Conferir(perms.SemPlano(ctx), tx, id, sub, true) // SAAS-03: revogar o link nunca depende do plano
		if err != nil {
			return err
		}
		if c.Proprio != nil {
			err = c.Proprio.Cancelar(ctx, tx, c.ID)
		} else {
			err = s.motor.Cancelar(ctx, tx, a.Tipo, c.ID)
		}
		if err != nil {
			return err
		}
		e, sem, err := s.estado(ctx, tx, a, c)
		if err != nil {
			return err
		}
		out = saida(c, e, sem)
		return audit.Log(ctx, tx, c.Entidade, c.EntidadeID, "link_cancelado", nil)
	})
	return out, err
}

// ValidadeLinks são os dias de validade por tipo, contados do último envio.
type ValidadeLinks struct {
	Pedido   int `json:"pedido" jsonschema:"orçamento e venda: dias de 7 a 365" minimum:"7" maximum:"365" doc:"Orçamento e venda (nunca antes da validade do orçamento)"`
	Nota     int `json:"nota" jsonschema:"DANFE e DANFSe: dias de 7 a 1825" minimum:"7" maximum:"1825" doc:"DANFE e DANFSe pelo link direto"`
	Cotacao  int `json:"cotacao" jsonschema:"cotação do fornecedor: dias de 7 a 365" minimum:"7" maximum:"365" doc:"Cotação do fornecedor sem prazo de resposta"`
	Pacote   int `json:"pacote" jsonschema:"pacote do contador: dias de 7 a 365" minimum:"7" maximum:"365" doc:"Pacote do contador"`
	Promocao int `json:"promocao" jsonschema:"promoções: dias de 7 a 365" minimum:"7" maximum:"365" doc:"Imagens e «ver no navegador» das promoções"`
}

type campoValidade struct {
	tipo  TipoLink
	nome  string
	valor *int
	max   int
}

func (v *ValidadeLinks) campos() []campoValidade {
	return []campoValidade{{Pedido, "pedido", &v.Pedido, 365}, {Nota, "nota", &v.Nota, 1825}, {Cotacao, "cotacao", &v.Cotacao, 365},
		{Pacote, "pacote", &v.Pacote, 365}, {Promocao, "promocao", &v.Promocao, 365}}
}

func validades(ctx context.Context, tx pgx.Tx) (ValidadeLinks, error) {
	var v ValidadeLinks
	for _, c := range v.campos() {
		d, err := Dias(ctx, tx, c.tipo)
		if err != nil {
			return v, err
		}
		*c.valor = d
	}
	return v, nil
}

// Validades lê os prazos da empresa.
func (s *Servico) Validades(ctx context.Context) (ValidadeLinks, error) {
	var out ValidadeLinks
	if err := perms.Require(ctx, PermValidade); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { out, err = validades(ctx, tx); return })
	return out, err
}

// SalvarValidades grava os prazos. Valem para os próximos envios: os links já enviados mantêm a data que têm.
func (s *Servico) SalvarValidades(ctx context.Context, in ValidadeLinks) (ValidadeLinks, error) {
	if err := perms.Require(ctx, PermValidade); err != nil {
		return ValidadeLinks{}, err
	}
	f := apperr.Fields{}
	for _, c := range in.campos() {
		if *c.valor < 7 || *c.valor > c.max {
			f.Add(c.nome, fmt.Sprintf("Informe de 7 a %d dias.", c.max))
		}
	}
	if err := f.Err(); err != nil {
		return ValidadeLinks{}, err
	}
	var out ValidadeLinks
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		antes, err := validades(ctx, tx)
		if err != nil {
			return err
		}
		for _, c := range in.campos() {
			if _, err := tx.Exec(ctx, `INSERT INTO links_publicos_validade (tenant_id, tipo, dias) VALUES (app_tenant(), $1, $2)
				ON CONFLICT (tenant_id, tipo) DO UPDATE SET dias = EXCLUDED.dias, updated_at = now()`, string(c.tipo), *c.valor); err != nil {
				return err
			}
		}
		if out, err = validades(ctx, tx); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "empresa", authctx.Atual(ctx).TenantID, "validade_links_alterada", map[string]any{"de": antes, "para": out})
	})
	return out, err
}
