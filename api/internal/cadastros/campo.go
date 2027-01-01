package cadastros

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/sincronia"
)

// Clientes no Modo vendedor sem sinal (VC-08): a lista que vai para o aparelho (delta, como o catálogo do VC-01) e o cadastro feito
// offline, que na sincronização confere o CPF/CNPJ antes de criar. Nenhuma regra nova de cadastro: o que cria é o `Criar` de sempre.

// FiltroClientesCampo é a consulta do cache de clientes. Segue o mesmo protocolo do catálogo (VC-01): ordem estável por
// (atualizado_em, id), páginas por cursor (`apos`) até um corte fixo (`ate`), e um `sincronizado_em` que não pula quem confirma depois.
type FiltroClientesCampo struct {
	VendedorID string `query:"vendedor_id" doc:"Só a carteira deste vendedor (funcionário). Vazio traz todos os clientes ativos"`
	Desde      string `query:"desde" doc:"Delta: só o que mudou depois deste instante (RFC 3339, o sincronizado_em da sincronização anterior). Os clientes que saíram (excluídos, inativos, fora da carteira) são informados em removidos"`
	Apos       string `query:"apos" doc:"O proximo da página anterior (vazio na primeira)"`
	Ate        string `query:"ate" doc:"O ate da primeira página, repetido nas seguintes (vazio na primeira)"`
	PerPage    int    `query:"per_page" default:"500" minimum:"1" maximum:"1000"`
}

// CampoCliente é o cliente como o campo o guarda no aparelho: só o necessário para escolher e conferir (nada de crédito nem de situação financeira, que mudam toda hora).
type CampoCliente struct {
	ID                 uuid.UUID  `json:"id"`
	Codigo             int64      `json:"codigo"`
	TipoPessoa         string     `json:"tipo_pessoa"`
	Nome               string     `json:"nome"`
	RazaoSocial        string     `json:"razao_social"`
	Documento          string     `json:"documento" sensivel:"pessoal"`
	DocumentoFormatado string     `json:"documento_formatado" sensivel:"pessoal"`
	Telefone           string     `json:"telefone" sensivel:"contato"`
	Celular            string     `json:"celular" sensivel:"contato"`
	Bairro             string     `json:"bairro"`
	Cidade             string     `json:"cidade"`
	UF                 string     `json:"uf"`
	VendedorID         *uuid.UUID `json:"vendedor_id"`
	CriadoEm           time.Time  `json:"criado_em"`
	AtualizadoEm       time.Time  `json:"atualizado_em"`
}

type ClientesCampo struct {
	Items          []CampoCliente `json:"items"`
	Total          int            `json:"total" doc:"Só na primeira página"`
	PerPage        int            `json:"per_page"`
	Removidos      []uuid.UUID    `json:"removidos" doc:"Só no delta e só na primeira página: clientes que mudaram e não aparecem mais (excluídos, inativos, fora da carteira)"`
	SincronizadoEm time.Time      `json:"sincronizado_em" doc:"Use como desde na próxima sincronização: o menor entre agora e o início da transação aberta mais antiga do banco, menos uma folga; um cliente pode vir novamente"`
	Ate            string         `json:"ate" doc:"O corte desta rodada; envie o mesmo valor em ate nas páginas seguintes"`
	Proximo        string         `json:"proximo" doc:"Cursor da próxima página (em apos); vazio na última"`
}

// ObterClientesCampo devolve os clientes para o cache do aparelho. A carteira (`vendedor_id`) é a única restrição: os clientes são da empresa, não da loja.
func (s *Service) ObterClientesCampo(ctx context.Context, f FiltroClientesCampo) (ClientesCampo, error) {
	if err := perms.Require(ctx, Cliente.perm("ver")); err != nil {
		return ClientesCampo{}, err
	}
	var desde *time.Time
	if f.Desde != "" {
		t, err := time.Parse(time.RFC3339, f.Desde)
		if err != nil {
			return ClientesCampo{}, apperr.Invalid(map[string]string{"desde": "Use data e hora no formato AAAA-MM-DDTHH:MM:SSZ."})
		}
		desde = &t
	}
	var vendedor *uuid.UUID
	if f.VendedorID != "" {
		id, err := uuid.Parse(f.VendedorID)
		if err != nil {
			return ClientesCampo{}, apperr.Invalid(map[string]string{"vendedor_id": "Identificador inválido."})
		}
		vendedor = &id
	}
	campos := apperr.Fields{}
	cur := sincronia.LerCursor(true, f.Ate, f.Apos, campos)
	if err := campos.Err(); err != nil {
		return ClientesCampo{}, err
	}
	per := f.PerPage
	if per <= 0 || per > 1000 {
		per = 500
	}
	out := ClientesCampo{Items: []CampoCliente{}, Removidos: []uuid.UUID{}, PerPage: per}
	// $1 = carteira (nulo = todos), $2 = desde (nulo = tudo), $3 = corte (ate)
	const visivel = `p.papel = 'cliente' AND p.deleted_at IS NULL AND p.ativo AND ($1::uuid IS NULL OR p.vendedor_id IS NOT DISTINCT FROM $1)`
	const novo = `($2::timestamptz IS NULL OR p.updated_at > $2) AND p.updated_at <= $3`
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if out.SincronizadoEm, err = sincronia.InstanteSeguro(ctx, s.db, tx); err != nil {
			return err
		}
		if out.Ate, err = cur.FixarCorte(ctx, tx); err != nil {
			return err
		}
		// PERM-05: o escopo de registro da pessoa (só a carteira dela, ou da equipe) entra na vista; quem sai dela vira «removido» na rodada
		// seguinte. Cada consulta tem a sua quantidade de argumentos: o escopo usa os números depois dos que ela já tem.
		pred, err := acesso.Escopo(ctx, tx, acesso.DomClientes, acesso.OpVer)
		if err != nil {
			return err
		}
		// comEscopo acrescenta o escopo à condição de visibilidade, numerado depois dos argumentos da consulta.
		comEscopo := func(args []any) (string, []any) {
			sql, args := pred.AnexarA(args, "p")
			if sql == "" {
				return visivel, args
			}
			return visivel + " AND " + sql, args
		}
		if cur.Primeira {
			vis, args := comEscopo([]any{vendedor, desde, cur.Ate})
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM pessoas p WHERE `+vis+` AND `+novo, args...).Scan(&out.Total); err != nil {
				return err
			}
		}
		vis, args := comEscopo([]any{vendedor, desde, cur.Ate, nullTime(cur), cur.AposID, per + 1})
		rows, err := tx.Query(ctx, `SELECT p.id, p.codigo, p.tipo_pessoa, p.nome, coalesce(p.razao_social,''), coalesce(p.documento,''), coalesce(p.telefone,''), coalesce(p.celular,''),
			coalesce(e.bairro,''), coalesce(e.cidade,''), coalesce(e.uf,''), p.vendedor_id, p.created_at, p.updated_at
			FROM pessoas p
			`+endereco.Lateral("e", "p.id", endereco.Bairro, endereco.Cidade, endereco.UF)+`
			WHERE `+vis+` AND `+novo+` AND ($4::timestamptz IS NULL OR (p.updated_at, p.id) > ($4, $5::uuid))
			ORDER BY p.updated_at, p.id LIMIT $6`, args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CampoCliente, error) {
			var c CampoCliente
			err := r.Scan(&c.ID, &c.Codigo, &c.TipoPessoa, &c.Nome, &c.RazaoSocial, &c.Documento, &c.Telefone, &c.Celular, &c.Bairro, &c.Cidade, &c.UF, &c.VendedorID, &c.CriadoEm, &c.AtualizadoEm)
			c.DocumentoFormatado = br.FormatDoc(c.Documento)
			return c, err
		})
		if err != nil {
			return err
		}
		if len(out.Items) > per {
			out.Items = out.Items[:per]
			ult := out.Items[per-1]
			out.Proximo = sincronia.Proximo(ult.AtualizadoEm, ult.ID)
		}
		// quem saiu da vista (só na primeira página: é uma lista curta e vale para a rodada toda)
		if desde == nil || !cur.Primeira {
			return nil
		}
		vis, args = comEscopo([]any{vendedor, desde, cur.Ate})
		rows, err = tx.Query(ctx, `SELECT p.id FROM pessoas p WHERE p.papel = 'cliente' AND `+novo+` AND NOT (`+vis+`) ORDER BY p.id`, args...)
		if err != nil {
			return err
		}
		out.Removidos, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if out.Items == nil {
		out.Items = []CampoCliente{}
	}
	if out.Removidos == nil {
		out.Removidos = []uuid.UUID{}
	}
	return out, err
}

// nullTime é o instante do cursor `apos`, ou nulo na primeira página.
func nullTime(c sincronia.Cursor) *time.Time {
	if c.Primeira {
		return nil
	}
	return &c.AposTs
}

// ClienteCampoInput é o cadastro feito sem sinal, no formato do cadastro de cliente.
type ClienteCampoInput struct {
	PessoaInput
	CriarMesmoAssim bool `json:"criar_mesmo_assim,omitempty" required:"false" doc:"O vendedor viu o cadastro existente com o mesmo documento e quer criar outro. Só vale se a empresa permite documento repetido (Configurações gerais)"`
}

// ClienteCampoResultado diz o que a sincronização fez: criou o cliente ou achou um com o mesmo CPF/CNPJ (e então não criou nada).
type ClienteCampoResultado struct {
	Criado              bool          `json:"criado"`
	Cliente             *PessoaResumo `json:"cliente,omitempty" required:"false" doc:"O cliente criado"`
	Existente           *PessoaResumo `json:"existente,omitempty" required:"false" doc:"O cliente que já tinha este CPF/CNPJ; nada foi criado"`
	PodeCriarMesmoAssim bool          `json:"pode_criar_mesmo_assim" doc:"Só quando há existente: a empresa aceita documento repetido, então é possível criar outro com criar_mesmo_assim"`
}

// existentePorDocumento acha o cliente ativo ou não, mas não excluído, que já tem este CPF/CNPJ, e diz se a empresa bloqueia repetição.
// Roda na transação de quem chama: a conferência e a criação ficam no mesmo commit (e na mesma resposta guardada da idempotência).
func existentePorDocumento(ctx context.Context, tx pgx.Tx, doc string) (achado *PessoaResumo, bloquear bool, err error) {
	if err = tx.QueryRow(ctx, `SELECT coalesce((SELECT bloquear_documento_repetido FROM tenant_config),true)`).Scan(&bloquear); err != nil {
		return
	}
	rows, err := tx.Query(ctx, `SELECT p.id, p.codigo, p.tipo_pessoa, p.ativo, p.nome, coalesce(p.razao_social,''), coalesce(p.documento,''), '',
		coalesce(p.telefone,''), coalesce(p.celular,''), coalesce(p.email,''), coalesce(e.cidade,''), coalesce(e.uf,''), p.vendedor_id, coalesce(v.nome,''), p.created_at
		FROM pessoas p
		`+endereco.Lateral("e", "p.id", endereco.Cidade, endereco.UF)+`
		LEFT JOIN funcionarios v ON v.id = p.vendedor_id
		WHERE p.papel = 'cliente' AND p.documento = $1 AND p.deleted_at IS NULL ORDER BY p.created_at LIMIT 1`, doc)
	if err != nil {
		return
	}
	achados, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PessoaResumo, error) {
		var p PessoaResumo
		err := r.Scan(&p.ID, &p.Codigo, &p.TipoPessoa, &p.Ativo, &p.Nome, &p.RazaoSocial, &p.Documento, &p.Situacao, &p.Telefone, &p.Celular, &p.Email, &p.Cidade, &p.UF, &p.VendedorID, &p.VendedorNome, &p.CriadoEm)
		p.DocumentoFormatado = br.FormatDoc(p.Documento)
		return p, err
	})
	if err == nil && len(achados) > 0 {
		achado = &achados[0]
	}
	return
}

// CadastrarClienteCampo cria o cliente que o vendedor cadastrou sem sinal. Antes confere o CPF/CNPJ: se já existe, devolve o cadastro
// existente em vez de criar (a decisão é do vendedor, na tela). Com `criar_mesmo_assim` e a empresa aceitando repetição, cria; o resto
// (validação, número, histórico) é o `criarTx` de sempre.
//
// É idempotente (W-04): conferência, criação e resposta guardada saem numa transação só (`idempotencia.Criar`). A repetição com a mesma
// `Idempotency-Key` devolve a mesma resposta, inclusive a do cadastro existente, sem criar outro cliente. As permissões vêm antes (403 vence 422).
func (s *Service) CadastrarClienteCampo(ctx context.Context, in ClienteCampoInput) (ClienteCampoResultado, error) {
	if err := perms.Require(ctx, Cliente.perm("criar")); err != nil {
		return ClienteCampoResultado{}, err
	}
	if err := perms.Require(ctx, Cliente.perm("ver")); err != nil {
		return ClienteCampoResultado{}, err
	}
	doc := documentoDoCadastro(in.TipoPessoa, in.Documento) // ROB-132: a mesma forma que o cadastro grava
	if in.TipoPessoa == "PF" && br.CPFComLetra(in.Documento) {
		doc = "" // ROB-138: não procura um CPF que ninguém digitou; a validação do cadastro recusa
	}
	pr := authctx.Atual(ctx)
	out, _, err := idempotencia.Criar(ctx, s.db, func(tx pgx.Tx) (ClienteCampoResultado, error) {
		var out ClienteCampoResultado
		if doc != "" {
			achado, bloquear, err := existentePorDocumento(ctx, tx, doc)
			if err != nil {
				return out, err
			}
			if achado != nil && !(in.CriarMesmoAssim && !bloquear) {
				// PERM-05: o cadastro existente só é mostrado a quem o alcança; senão a duplicidade é recusada sem expor o dado de outra carteira.
				if dentro, err := acesso.FiltrarRegistros(ctx, tx, acesso.DomClientes, acesso.OpVer, []uuid.UUID{achado.ID}); err != nil {
					return out, err
				} else if len(dentro) == 0 {
					return out, apperr.Invalid(map[string]string{"documento": "Já existe um cliente com este documento."})
				}
				out.Existente = achado
				out.PodeCriarMesmoAssim = !bloquear
				return out, nil
			}
		}
		id, err := criarTx(ctx, tx, s, Cliente, in.PessoaInput, pr)
		if err != nil {
			return out, err
		}
		p, err := obter(ctx, tx, Cliente, id, false)
		if err != nil {
			return out, err
		}
		out.Criado = true
		out.Cliente = &PessoaResumo{ID: p.ID, Codigo: p.Codigo, TipoPessoa: p.TipoPessoa, Ativo: p.Ativo == nil || *p.Ativo, Nome: p.Nome, RazaoSocial: p.RazaoSocial, Documento: p.Documento,
			DocumentoFormatado: p.DocumentoFormatado, Situacao: p.Situacao, Telefone: p.Telefone, Celular: p.Celular, Email: p.Email, VendedorID: p.VendedorID, VendedorNome: p.VendedorNome, CriadoEm: p.CriadoEm}
		for _, e := range p.Enderecos {
			if e.Principal || out.Cliente.Cidade == "" {
				out.Cliente.Cidade, out.Cliente.UF = e.Cidade, e.UF
			}
		}
		return out, nil
	})
	return out, err
}

// CriarClienteNaTransacao permite que a conversão de uma prospecção grave
// o cadastro e seu vínculo no mesmo commit.
func (s *Service) CriarClienteNaTransacao(ctx context.Context, tx pgx.Tx, in PessoaInput) (uuid.UUID, error) {
	if err := perms.Require(ctx, Cliente.perm("criar")); err != nil {
		return uuid.Nil, err
	}
	pr := authctx.Atual(ctx)
	return criarTx(ctx, tx, s, Cliente, in, pr)
}
